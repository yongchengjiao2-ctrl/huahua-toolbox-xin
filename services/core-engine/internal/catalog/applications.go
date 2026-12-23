package catalog

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

type Application struct {
	ID       string `json:"appId"`
	Name     string `json:"name"`
	Entry    string `json:"entry"`
	Frontend string `json:"frontend"`
	Versions string `json:"versions"`
	Owner    string `json:"owner"`
	Status   string `json:"status"`
	Revision int64  `json:"revision"`
}

type Registry struct {
	// Set once when the device sync endpoints are mounted, before serving.
	PilotDevices func(tester string, revision int64, version string) []PilotDevice
	db           *sql.DB
	releaseMu    sync.RWMutex
	cutSlots     chan struct{}
	cutCancels   sync.Map
	cutStop      chan struct{}
	cutOnce      sync.Once
}

func (r *Registry) Close() error {
	r.cutOnce.Do(func() {
		close(r.cutStop)
		r.cutCancels.Range(func(_, value any) bool { value.(context.CancelFunc)(); return true })
	})
	return r.db.Close()
}

func defaults() []Application {
	const ui = "apps/workspace-ui/src/"
	apps := []Application{
		{"toolbox", "花花工具箱", "home", ui + "App.tsx → apps/workspace-web", "7.0.0", "工具箱维护组", "published", 1},
		{"cut", "花花剪辑", "huahua-edit", "apps/huahua-cut-ui", "0.1.0", "剪辑维护组", "published", 1},
		{"canvas", "花花 AI 画布", "canvas", "暂未接入前端", "暂无", "画布维护组", "development", 1},
	}
	tools := append(AllTools(),
		ToolItem{ID: "tiktok-drama-downloader", Name: "主流视频下载"},
		ToolItem{ID: "jianying-version-tool", Name: "剪映草稿版本修改"},
	)
	for _, t := range tools {
		switch t.ID {
		case "home", "huahua-edit", "drama-roughcut", "codex-edit":
			continue
		}
		status := "published"
		switch t.ID {
		case "nas-files", "cost-ledger", "ai-manga-assistant", "combat-prompt", "production-workflow", "jianying-batch", "jianying-draft-split", "bgm-recommender", "831-batch-analysis", "script-viewer", "831-add-script", "831-asset-upload", "831-script-download":
			status = "inactive"
		}
		apps = append(apps, Application{t.ID, t.Name, t.ID, ui + "registry/tools.ts#" + t.ID, "7.0.0", "工具箱维护组", status, 1})
	}
	return apps
}

func OpenRegistry(dir string) (*Registry, error) {
	// Publication and device sync may open separate handles to this catalog.
	// Wait briefly for transient readers without replaying a release transaction.
	db, err := sql.Open("sqlite", filepath.Join(dir, "applications.db")+"?_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	r := &Registry{db: db, cutSlots: make(chan struct{}, 8), cutStop: make(chan struct{})}
	if err = r.seed(); err != nil {
		db.Close()
		return nil, err
	}
	go r.cleanCutResults()
	return r, nil
}

func (r *Registry) seed() error {
	// IF NOT EXISTS may read the schema without obtaining a write lock.
	// Concurrent deferred transactions can then deadlock upgrading to writers.
	// Reserve the writer up front on this connection only, leaving normal
	// release and wallet transactions unchanged.
	ctx := context.Background()
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	exec := func(query string, args ...any) (sql.Result, error) { return conn.ExecContext(ctx, query, args...) }
	if _, err = exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = exec("ROLLBACK")
		}
	}()
	_, err = exec(`CREATE TABLE IF NOT EXISTS applications(
 id TEXT PRIMARY KEY,name TEXT NOT NULL,entry TEXT UNIQUE NOT NULL,frontend TEXT NOT NULL,
 versions TEXT NOT NULL,owner TEXT NOT NULL,status TEXT NOT NULL,revision INTEGER NOT NULL)`)
	if err != nil {
		return err
	}
	if _, err = exec(`CREATE TABLE IF NOT EXISTS feature_drafts (
 app_id TEXT NOT NULL REFERENCES applications(id), feature_id TEXT NOT NULL,
 revision INTEGER NOT NULL, name TEXT NOT NULL, sort_order INTEGER NOT NULL,
 hidden INTEGER NOT NULL, PRIMARY KEY(app_id,feature_id,revision))`); err != nil {
		return err
	}
	if _, err = exec(`CREATE TABLE IF NOT EXISTS price_drafts(
 app_id TEXT NOT NULL REFERENCES applications(id),feature_id TEXT NOT NULL,revision INTEGER NOT NULL,
 rules TEXT NOT NULL,PRIMARY KEY(app_id,feature_id,revision))`); err != nil {
		return err
	}
	if _, err = exec(`CREATE TABLE IF NOT EXISTS compiled_drafts(
 hash TEXT PRIMARY KEY, app_id TEXT NOT NULL, feature_id TEXT NOT NULL,
 plan_id TEXT NOT NULL, body BLOB NOT NULL)`); err != nil {
		return err
	}
	if _, err = exec(`CREATE TABLE IF NOT EXISTS release_checks(
 revision INTEGER NOT NULL, tester TEXT NOT NULL, digest TEXT NOT NULL,
 PRIMARY KEY(revision,tester,digest));
 CREATE TABLE IF NOT EXISTS release_log(
 seq INTEGER PRIMARY KEY, revision INTEGER NOT NULL, body TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS release_revision ON release_log(revision);
 CREATE TABLE IF NOT EXISTS client_releases(
 app_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, hashes TEXT NOT NULL)`); err != nil {
		return err
	}
	// 上线过的版本只增不减。旧库从发布记录和当前清单补齐，只预览过的不算
	if _, err = exec(`CREATE TABLE IF NOT EXISTS released_hashes(hash TEXT PRIMARY KEY);
 INSERT OR IGNORE INTO released_hashes(hash) SELECT j.value FROM client_releases r,json_each(r.hashes) j WHERE typeof(j.value)='text';
 INSERT OR IGNORE INTO released_hashes(hash) SELECT j.value FROM release_log l,json_each(l.body,'$.Stable') j WHERE typeof(j.value)='text';
 INSERT OR IGNORE INTO released_hashes(hash) SELECT j.value FROM release_log l,json_each(l.body,'$.Candidate') j WHERE l.revision>=0 AND typeof(j.value)='text'`); err != nil {
		return err
	}
	if _, err = exec(cutTurnTable); err != nil {
		return err
	}
	if _, err = exec(`CREATE TABLE IF NOT EXISTS cut_executions(
 task_id TEXT PRIMARY KEY,user_id TEXT NOT NULL,config_hash TEXT NOT NULL,state TEXT NOT NULL,
 output BLOB,applied_revision INTEGER,updated_at TEXT DEFAULT CURRENT_TIMESTAMP);
 CREATE TABLE IF NOT EXISTS cut_attempts(
 task_id TEXT NOT NULL,attempt INTEGER NOT NULL,body BLOB NOT NULL,PRIMARY KEY(task_id,attempt));
 CREATE TABLE IF NOT EXISTS cut_events(
 seq INTEGER PRIMARY KEY AUTOINCREMENT,task_id TEXT NOT NULL,user_id TEXT NOT NULL,project TEXT NOT NULL,body BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS cut_event_task ON cut_events(task_id,seq);
 CREATE TABLE IF NOT EXISTS cut_reconciliation(
 task_id TEXT NOT NULL,user_id TEXT NOT NULL,reason TEXT NOT NULL,opened INTEGER NOT NULL,
 handled INTEGER NOT NULL DEFAULT 0,actor TEXT NOT NULL DEFAULT '',note TEXT NOT NULL DEFAULT '',PRIMARY KEY(task_id,reason));
 CREATE INDEX IF NOT EXISTS cut_event_owner ON cut_events(user_id,project,seq);`); err != nil {
		return err
	}
	// The initial HH-13 seed mistakenly claimed the legacy collaboration tool's
	// unique entry. Free it before inserting that tool, preserving owner edits.
	apps := defaults()
	for _, a := range apps {
		if a.ID == "canvas" {
			_, err = exec(`UPDATE applications SET name=?,entry=?,frontend=?,revision=revision+1
 WHERE id='canvas' AND entry='yingce-collab-canvas' `, a.Name, a.Entry, a.Frontend)
			if err != nil {
				return err
			}
		}
		_, err = exec(`INSERT INTO applications(id,name,entry,frontend,versions,owner,status,revision) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, a.ID, a.Name, a.Entry, a.Frontend, a.Versions, a.Owner, a.Status, a.Revision)
		if err != nil {
			return err
		}
	}
	_, err = exec("COMMIT")
	committed = err == nil
	return err
}

func (r *Registry) List(id string, public bool) ([]Application, error) {
	rows, err := r.db.Query(`SELECT id,name,entry,frontend,versions,owner,status,revision FROM applications
 WHERE (?='' OR id=?) AND (?=0 OR (status='published' AND id!='canvas')) ORDER BY rowid`, id, id, public)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Application{}
	for rows.Next() {
		var a Application
		if err = rows.Scan(&a.ID, &a.Name, &a.Entry, &a.Frontend, &a.Versions, &a.Owner, &a.Status, &a.Revision); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type ApplicationEdit struct {
	ID       string `json:"appId"`
	Versions string `json:"versions"`
	Owner    string `json:"owner"`
	Status   string `json:"status"`
	Revision int64  `json:"revision"`
}

var ErrInvalid = errors.New("应用信息无效或当前状态不可发布")
var ErrConflict = errors.New("应用不存在或记录已更新，请刷新")

func (r *Registry) Update(in ApplicationEdit) error {
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	in.Owner = strings.TrimSpace(in.Owner)
	in.Versions = strings.TrimSpace(in.Versions)
	for _, v := range []string{in.Owner, in.Versions} {
		if v == "" || utf8.RuneCountInString(v) > 80 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return ErrInvalid
		}
	}
	if in.ID == "canvas" {
		if in.Status != "development" || in.Versions != "暂无" {
			return ErrInvalid
		}
	} else if in.Status != "published" && in.Status != "inactive" {
		return ErrInvalid
	}
	res, err := r.db.Exec(`UPDATE applications SET owner=?,versions=?,status=?,revision=revision+1 WHERE id=? AND revision=?`, in.Owner, in.Versions, in.Status, in.ID, in.Revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}
