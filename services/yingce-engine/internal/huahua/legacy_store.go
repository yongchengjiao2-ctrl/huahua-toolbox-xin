package huahua

// HC-20 · 旧版画布数据迁移（一）：旧数据目录的发现、只读打开和文件拷贝。
//
// 旧版是内嵌的影策个人版 v1.3.23，数据目录 YingceCanvas 下：
//
//	data/open_ai_canvas.db        SQLite（与现在的引擎同源，表结构更旧）
//	data/resources/<object_key>   画布与素材文件
//	data/playback/<key>           视频播放副本
//	data/skill-packages/<key>     用户技能包
//
// 旧目录只读：SQLite 用只读方式打开 WAL 库也会在旁边生成 -shm，所以先把库文件（含 -wal / -journal）
// 复制到新数据目录的临时目录，再打开副本。旧目录里不写、不改、不删任何文件。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/kernel"

	"gorm.io/gorm"
)

const (
	legacyDirName = "YingceCanvas"
	legacyDBFile  = "open_ai_canvas.db"
	legacyTempDir = "huahua-legacy-tmp"
	// EnvLegacyDirs 可显式指定旧数据目录（多个用系统路径分隔符隔开），设置后不再自动查找。
	EnvLegacyDirs = "HUAHUA_YINGCE_LEGACY_DIRS"
)

// legacySourceCandidates 列出可能的旧数据目录，规则与旧宿主 YingceHost.cs 的 GetYingceDataDir 一致。
func legacySourceCandidates(dataDir string, getenv func(string) string) []string {
	if explicit := strings.TrimSpace(getenv(EnvLegacyDirs)); explicit != "" {
		return filepath.SplitList(explicit)
	}
	var out []string
	if dir := strings.TrimSpace(getenv("HUAHUA_DATA_DIR")); dir != "" {
		out = append(out, filepath.Join(dir, legacyDirName))
	}
	if dataDir != "" {
		// 引擎数据目录是 <工具箱数据目录>/yingce-canvas-engine，旧目录是它的兄弟目录。
		out = append(out, filepath.Join(filepath.Dir(absOr(dataDir)), legacyDirName))
	}
	if local := strings.TrimSpace(getenv("LOCALAPPDATA")); local != "" {
		out = append(out,
			filepath.Join(local, "HuahuaToolboxV6", legacyDirName),
			filepath.Join(local, "HuahuaToolbox", legacyDirName),
			// 旧宿主关联了官方安装版时，直接使用官方安装目录里的 data。
			filepath.Join(local, legacyDirName),
		)
	}
	return out
}

func absOr(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

// legacySource 是一个存在旧库的数据目录。ID 由路径算出，跨重启不变。
type legacySource struct {
	ID   string
	Path string
}

func (s legacySource) data(parts ...string) string {
	return filepath.Join(append([]string{s.Path, "data"}, parts...)...)
}

func discoverLegacySources(dataDir string, candidates []string) []legacySource {
	var out []legacySource
	seen := map[string]bool{}
	for _, dir := range candidates {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		abs := absOr(dir)
		key := legacyPathKey(abs)
		if seen[key] || legacyPathKey(absOr(dataDir)) == legacyPathKey(filepath.Join(abs, "data")) {
			continue
		}
		seen[key] = true
		if info, err := os.Stat(filepath.Join(abs, "data", legacyDBFile)); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		sum := sha256.Sum256([]byte(key))
		out = append(out, legacySource{ID: hex.EncodeToString(sum[:8]), Path: abs})
	}
	return out
}

func legacyPathKey(path string) string {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if os.PathSeparator == '\\' {
		path = strings.ToLower(path)
	}
	return path
}

// legacyFingerprint 用库文件的大小和修改时间判断旧库是否变化。
func legacyFingerprint(src legacySource) string {
	var b strings.Builder
	for _, suffix := range []string{"", "-wal", "-journal"} {
		if info, err := os.Stat(src.data(legacyDBFile + suffix)); err == nil {
			fmt.Fprintf(&b, "%s:%d:%d;", suffix, info.Size(), info.ModTime().UnixNano())
		}
	}
	return b.String()
}

var errLegacyBusy = errors.New("旧版画布的数据正在变化，请先关闭旧版画布再重试")

// openLegacySnapshot 把旧库复制到 tempRoot 下并打开副本。close 会关闭并删除副本。
func openLegacySnapshot(src legacySource, tempRoot string) (*gorm.DB, func(), error) {
	if err := os.MkdirAll(tempRoot, 0o750); err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(tempRoot, "db-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	stable := false
	for attempt := 0; attempt < 3 && !stable; attempt++ {
		if attempt > 0 {
			time.Sleep(300 * time.Millisecond)
		}
		before := legacyFingerprint(src)
		for _, suffix := range []string{"", "-wal", "-journal"} {
			target := filepath.Join(dir, legacyDBFile+suffix)
			_ = os.Remove(target)
			if err := copyFileTo(src.data(legacyDBFile+suffix), target); err != nil {
				if suffix != "" && errors.Is(err, os.ErrNotExist) {
					continue
				}
				cleanup()
				return nil, nil, fmt.Errorf("读取旧版画布数据库失败：%w", err)
			}
		}
		stable = before == legacyFingerprint(src)
	}
	if !stable {
		cleanup()
		return nil, nil, errLegacyBusy
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(dir, legacyDBFile), DataDir: dir})
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("打开旧版画布数据库失败：%w", err)
	}
	closeAll := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		cleanup()
	}
	var check string
	if err := db.Raw("PRAGMA quick_check(1)").Scan(&check).Error; err != nil || check != "ok" {
		closeAll()
		return nil, nil, errors.New("旧版画布数据库已损坏，无法读取")
	}
	for _, table := range []string{"users", "canvas_projects"} {
		if !db.Migrator().HasTable(table) {
			closeAll()
			return nil, nil, errors.New("旧版画布数据库里没有画布数据")
		}
	}
	return db, closeAll, nil
}

func copyFileTo(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(target)
	}
	return err
}

// legacyRelPath 校验库里记录的相对路径，拒绝绝对路径和越界路径。
func legacyRelPath(key string) (string, bool) {
	rel := filepath.FromSlash(strings.TrimLeft(strings.TrimSpace(key), "/\\"))
	if rel == "" || strings.ContainsAny(key, ":\x00") || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

// legacyCopier 把旧文件拷进新数据目录。目标已有不同内容的文件时改用新名字，绝不覆盖；
// 同内容则直接复用（重复执行、上次中断留下的文件都走这里）。
type legacyCopier struct {
	src     legacySource
	dataDir string
	created []string
}

// copy 拷贝 data/<kind>/<key>，返回新库应记录的 key。旧文件不存在时 found=false。
func (c *legacyCopier) copy(kind, key string) (newKey string, found bool, err error) {
	rel, valid := legacyRelPath(key)
	if !valid {
		return key, false, nil
	}
	source := c.src.data(kind, rel)
	info, err := os.Stat(source)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return key, false, nil
	}
	if err != nil {
		return key, false, err
	}
	target := filepath.Join(c.dataDir, kind, rel)
	if _, statErr := os.Lstat(target); statErr == nil {
		same, err := sameContent(source, target)
		if err != nil {
			return key, false, err
		}
		if same {
			return key, true, nil
		}
		digest, err := fileSHA256(source)
		if err != nil {
			return key, false, err
		}
		key = "huahua-legacy/" + digest[:16] + "/" + filepath.Base(rel)
		target = filepath.Join(c.dataDir, kind, filepath.FromSlash(key))
		if _, statErr := os.Lstat(target); statErr == nil {
			return key, true, nil // 名字里带内容摘要，已存在即同一文件
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return key, false, statErr
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return key, false, statErr
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return key, false, err
	}
	// 先写临时名再改名：中途断电不会留下半个文件冒充完整素材。
	temp := target + ".huahua-" + kernel.NewID()[:8]
	if err := copyFileTo(source, temp); err != nil {
		return key, false, err
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return key, false, err
	}
	c.created = append(c.created, target)
	return key, true, nil
}

// rollback 删除本次新建的文件；复用的已有文件不动。
func (c *legacyCopier) rollback() {
	for _, path := range c.created {
		_ = os.Remove(path)
	}
	c.created = nil
}

func sameContent(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if !ib.Mode().IsRegular() || ia.Size() != ib.Size() {
		return false, nil
	}
	da, err := fileSHA256(a)
	if err != nil {
		return false, err
	}
	dbSum, err := fileSHA256(b)
	return da == dbSum, err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
