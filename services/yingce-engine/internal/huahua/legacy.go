package huahua

// HC-20 · 旧版画布数据迁移（三）：接口。工具箱的画布宿主（EmbeddedYingceCanvasHost）据此提示“一键迁移”。
//
//	GET  /api/huahua/legacy-data           发现的旧数据、迁移进度、上次结果；prompt=true 时宿主弹出提示
//	POST /api/huahua/legacy-data/migrate   后台开始迁移，立即返回
//	POST /api/huahua/legacy-data/dismiss   不再提示（以后仍可再调用 migrate）

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/gofrs/flock"
	"gorm.io/gorm"
)

const LegacyDataPath = "/api/huahua/legacy-data"

// legacyState 是迁移的运行时状态。
type legacyState struct {
	mu         sync.Mutex
	configured bool
	dataDir    string
	candidates []string

	running  bool
	runner   string // 正在迁移的本地用户 ID
	done     int
	total    int
	lastErr  map[string]string // 本地用户 ID → 上次失败原因
	counts   map[string]legacyCounts
	finished chan struct{}
}

type legacyCounts struct {
	Canvases    int64  `json:"canvases"`
	Projects    int64  `json:"projects"`
	Assets      int64  `json:"assets"`
	Resources   int64  `json:"resources"`
	Error       string `json:"error,omitempty"`
	fingerprint string
}

func (c legacyCounts) empty() bool {
	return c.Canvases+c.Projects+c.Assets+c.Resources == 0
}

// LegacySourceStatus 是一个旧数据目录的状态。State：pending | done | dismissed | claimed | empty | unreadable。
type LegacySourceStatus struct {
	ID     string        `json:"id"`
	Path   string        `json:"path"`
	State  string        `json:"state"`
	Counts *legacyCounts `json:"counts,omitempty"`
	Report *LegacyReport `json:"report,omitempty"`
}

type LegacyStatus struct {
	Prompt    bool                 `json:"prompt"`
	Running   bool                 `json:"running"`
	Done      int                  `json:"done"`
	Total     int                  `json:"total"`
	LastError string               `json:"lastError,omitempty"`
	Sources   []LegacySourceStatus `json:"sources"`
}

// ConfigureLegacy 指定引擎数据目录和旧目录候选；不调用时按环境变量推断。
func (b *Bridge) ConfigureLegacy(dataDir string, candidates []string) {
	b.legacy.mu.Lock()
	defer b.legacy.mu.Unlock()
	b.legacy.configured, b.legacy.dataDir, b.legacy.candidates = true, absOr(dataDir), candidates
}

func (b *Bridge) migrateLegacyTables() error {
	if err := b.db.AutoMigrate(&LegacyMigration{}, &LegacyItem{}); err != nil {
		return err
	}
	b.legacy.mu.Lock()
	defer b.legacy.mu.Unlock()
	if !b.legacy.configured {
		dir := strings.TrimSpace(os.Getenv("CANVAS_BACKEND_DATA_DIR"))
		if dir == "" {
			dir = "data"
		}
		b.legacy.configured, b.legacy.dataDir = true, absOr(dir)
		b.legacy.candidates = legacySourceCandidates(dir, os.Getenv)
	}
	b.legacy.lastErr, b.legacy.counts = map[string]string{}, map[string]legacyCounts{}
	// 上次运行中断时留下的旧库副本；别的引擎进程正在迁移时不清。
	if unlock, err := lockLegacy(b.legacy.dataDir); err == nil {
		_ = os.RemoveAll(filepath.Join(b.legacy.dataDir, legacyTempDir))
		unlock()
	}
	return nil
}

// lockLegacy 取跨进程文件锁：工具箱和独立大窗（花花画布.exe）会各起一个引擎、共用同一个数据目录，
// 同一时间只允许一个在迁移，否则一方失败清理文件时会误删另一方刚登记的素材。
func lockLegacy(dataDir string) (func(), error) {
	if _, err := os.Stat(dataDir); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(dataDir, ".huahua-legacy.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, errors.New("另一个花花画布窗口正在迁移旧版数据，请稍候")
	}
	return func() { _ = lock.Unlock() }, nil
}

// legacySources 只在 SQLite（本机模式）下查找：云端服务器没有用户的旧目录。
func (b *Bridge) legacySources() []legacySource {
	if b.db.Dialector.Name() != "sqlite" {
		return nil
	}
	b.legacy.mu.Lock()
	dataDir, candidates := b.legacy.dataDir, b.legacy.candidates
	b.legacy.mu.Unlock()
	return discoverLegacySources(dataDir, candidates)
}

func (b *Bridge) legacyTempRoot() string { return filepath.Join(b.legacy.dataDir, legacyTempDir) }

// legacyRecord 返回本账号的记录，以及是否已被其他账号迁移。
func (b *Bridge) legacyRecord(sourceID, userID string) (*LegacyMigration, bool, error) {
	var records []LegacyMigration
	if err := b.db.Where("source_id = ?", sourceID).Find(&records).Error; err != nil {
		return nil, false, err
	}
	var mine *LegacyMigration
	claimed := false
	for i := range records {
		if records[i].UserID == userID {
			mine = &records[i]
		} else if records[i].Status == legacyStatusDone {
			claimed = true
		}
	}
	return mine, claimed, nil
}

// legacyInspect 数一数旧库里有多少内容；旧库没变时用缓存。
func (b *Bridge) legacyInspect(src legacySource) legacyCounts {
	fingerprint := legacyFingerprint(src)
	b.legacy.mu.Lock()
	cached, ok := b.legacy.counts[src.ID]
	b.legacy.mu.Unlock()
	if ok && cached.fingerprint == fingerprint {
		return cached
	}
	counts := legacyCounts{fingerprint: fingerprint}
	old, closeOld, err := openLegacySnapshot(src, b.legacyTempRoot())
	if err != nil {
		counts.Error = err.Error()
	} else {
		defer closeOld()
		for table, target := range map[string]*int64{"canvas_projects": &counts.Canvases, "projects": &counts.Projects, "assets": &counts.Assets, "resources": &counts.Resources} {
			if old.Migrator().HasTable(table) {
				if err := old.Table(table).Where("user_id IN (?)", old.Table("users").Select("id")).Count(target).Error; err != nil {
					counts.Error = "读取旧版画布数据失败：" + err.Error()
				}
			}
		}
	}
	if errors.Is(err, errLegacyBusy) {
		return counts // 稍后再看，不缓存
	}
	b.legacy.mu.Lock()
	b.legacy.counts[src.ID] = counts
	b.legacy.mu.Unlock()
	return counts
}

// LegacyStatus 汇总本账号看到的旧数据状态。
func (b *Bridge) LegacyStatus(user *model.User) (LegacyStatus, error) {
	status := LegacyStatus{Sources: []LegacySourceStatus{}}
	b.legacy.mu.Lock()
	status.Running = b.legacy.running && b.legacy.runner == user.ID
	if status.Running {
		status.Done, status.Total = b.legacy.done, b.legacy.total
	}
	busy := b.legacy.running
	status.LastError = b.legacy.lastErr[user.ID]
	b.legacy.mu.Unlock()
	for _, src := range b.legacySources() {
		item := LegacySourceStatus{ID: src.ID, Path: src.Path}
		mine, claimed, err := b.legacyRecord(src.ID, user.ID)
		if err != nil {
			return status, err
		}
		switch {
		case mine != nil && mine.Status == legacyStatusDone:
			item.State = legacyStatusDone
			var report LegacyReport
			if json.Unmarshal([]byte(mine.ReportJSON), &report) == nil {
				item.Report = &report
			}
		case claimed:
			// 本机另一个花花账号已经迁走：不提示，也不透露路径以外的内容。
			item.State = "claimed"
		case mine != nil:
			item.State = legacyStatusDismissed
		case busy:
			item.State = "pending"
		default:
			counts := b.legacyInspect(src)
			item.Counts = &counts
			switch {
			case counts.Error != "":
				item.State = "unreadable"
			case counts.empty():
				item.State = "empty"
			default:
				item.State, status.Prompt = "pending", true
			}
		}
		status.Sources = append(status.Sources, item)
	}
	status.Prompt = status.Prompt && !busy
	return status, nil
}

var (
	errLegacyRunning = errors.New("正在迁移旧版画布数据，请稍候")
	errLegacyNone    = errors.New("没有找到可以迁移的旧版画布数据")
)

// StartLegacyMigration 在后台依次迁移所有可迁移的旧目录。已迁移过的会再跑一遍，只补缺的。
func (b *Bridge) StartLegacyMigration(user *model.User) error {
	sources := b.legacySources()
	var targets []legacySource
	claimedAny := false
	for _, src := range sources {
		_, claimed, err := b.legacyRecord(src.ID, user.ID)
		if err != nil {
			return err
		}
		if claimed {
			claimedAny = true
			continue
		}
		targets = append(targets, src)
	}
	if len(targets) == 0 {
		if claimedAny {
			return errLegacyClaimed
		}
		return errLegacyNone
	}
	b.legacy.mu.Lock()
	defer b.legacy.mu.Unlock()
	if b.legacy.running {
		return errLegacyRunning
	}
	b.legacy.running, b.legacy.runner, b.legacy.done, b.legacy.total = true, user.ID, 0, 0
	b.legacy.finished = make(chan struct{})
	delete(b.legacy.lastErr, user.ID)
	go b.runLegacyMigration(user.ID, targets, b.legacy.finished)
	return nil
}

func (b *Bridge) runLegacyMigration(userID string, targets []legacySource, finished chan struct{}) {
	var failures []string
	defer func() {
		if r := recover(); r != nil {
			slog.Error("huahua legacy migration panic", "panic", r)
			failures = append(failures, "迁移过程中出现意外错误，新画布数据未改动，请重试")
		}
		b.legacy.mu.Lock()
		b.legacy.running = false
		if len(failures) > 0 {
			b.legacy.lastErr[userID] = strings.Join(failures, "；")
		}
		b.legacy.mu.Unlock()
		close(finished)
	}()
	for _, src := range targets {
		if err := b.migrateLegacySource(context.Background(), userID, src); err != nil {
			slog.Error("huahua legacy migration failed", "source", src.Path, "error", err)
			failures = append(failures, err.Error())
		}
	}
}

func (b *Bridge) migrateLegacySource(ctx context.Context, userID string, src legacySource) error {
	unlock, err := lockLegacy(b.legacy.dataDir)
	if err != nil {
		return err
	}
	defer unlock()
	if _, claimed, err := b.legacyRecord(src.ID, userID); err != nil {
		return err
	} else if claimed {
		return errLegacyClaimed
	}
	old, closeOld, err := openLegacySnapshot(src, b.legacyTempRoot())
	if err != nil {
		return err
	}
	defer closeOld()
	report, err := importLegacy(ctx, b.db, b.legacy.dataDir, src, old, userID, b.now(), func(done, total int) {
		b.legacy.mu.Lock()
		b.legacy.done, b.legacy.total = done, total
		b.legacy.mu.Unlock()
	})
	if err != nil {
		return err
	}
	slog.Info("huahua legacy migration done", "source", src.Path, "imported", report.ImportedRows, "skipped", report.SkippedRows, "files", report.Files, "missing", report.MissingFiles)
	return nil
}

// WaitLegacyMigration 等待后台迁移结束（测试与停机用）。
func (b *Bridge) WaitLegacyMigration(timeout time.Duration) bool {
	b.legacy.mu.Lock()
	finished := b.legacy.finished
	b.legacy.mu.Unlock()
	if finished == nil {
		return true
	}
	select {
	case <-finished:
		return true
	case <-time.After(timeout):
		return false
	}
}

// DismissLegacy 记下“不再提示”。已迁移过的记录不动。
func (b *Bridge) DismissLegacy(user *model.User) error {
	for _, src := range b.legacySources() {
		mine, claimed, err := b.legacyRecord(src.ID, user.ID)
		if err != nil {
			return err
		}
		if mine != nil || claimed {
			continue
		}
		now := b.now()
		if err := b.db.Create(&LegacyMigration{SourceID: src.ID, UserID: user.ID, Path: src.Path, Status: legacyStatusDismissed, CreatedAt: now, UpdatedAt: now}).Error; err != nil && !errors.Is(err, gorm.ErrDuplicatedKey) {
			return err
		}
	}
	return nil
}

// handleLegacy 处理旧数据迁移接口。返回 true 表示已处理。
func (b *Bridge) handleLegacy(c *gin.Context, user *model.User) bool {
	path := strings.TrimRight(c.Request.URL.Path, "/")
	if path != LegacyDataPath && !strings.HasPrefix(path, LegacyDataPath+"/") {
		return false
	}
	if user == nil || user.Status != model.UserStatusActive {
		abortJSON(c, http.StatusForbidden, "当前账号不能迁移旧版画布数据")
		return true
	}
	var err error
	switch {
	case c.Request.Method == http.MethodGet && path == LegacyDataPath:
	case c.Request.Method == http.MethodPost && path == LegacyDataPath+"/migrate":
		err = b.StartLegacyMigration(user)
	case c.Request.Method == http.MethodPost && path == LegacyDataPath+"/dismiss":
		err = b.DismissLegacy(user)
	default:
		abortJSON(c, http.StatusNotFound, "接口不存在")
		return true
	}
	if errors.Is(err, errLegacyRunning) || errors.Is(err, errLegacyNone) || errors.Is(err, errLegacyClaimed) {
		abortJSON(c, http.StatusConflict, err.Error())
		return true
	}
	var status LegacyStatus
	if err == nil {
		status, err = b.LegacyStatus(user)
	}
	if err != nil {
		slog.Error("huahua legacy data failed", "error", err)
		abortJSON(c, http.StatusInternalServerError, "读取旧版画布数据失败，请稍后重试")
		return true
	}
	ok(c, status)
	return true
}
