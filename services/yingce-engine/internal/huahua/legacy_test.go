package huahua_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"

	"github.com/gofrs/flock"
	_ "github.com/mattn/go-sqlite3"
)

const (
	oldUser    = "11111111-aaaa-4aaa-8aaa-000000000001"
	oldProject = "22222222-aaaa-4aaa-8aaa-000000000001"
	oldCanvas  = "canvas-old-000000000001"
	oldFolder  = "33333333-aaaa-4aaa-8aaa-000000000001"
	oldRes     = "44444444-aaaa-4aaa-8aaa-000000000001"
	oldResLost = "44444444-aaaa-4aaa-8aaa-000000000002"
)

// 影策个人版 v1.3.23 时期的表结构节选：比现在少列，也有现在没有的列。
var legacyDDL = []string{
	`CREATE TABLE users (id text PRIMARY KEY, username text, display_name text, role text, status text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE projects (id text PRIMARY KEY, user_id text, name text, type text, aspect_ratio text, source_type text, description text, status text, revision integer, legacy_only_column text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE project_units (id text PRIMARY KEY, project_id text, kind text, title text, source_text text, word_count integer, status text, position integer, created_at datetime, updated_at datetime)`,
	`CREATE TABLE canvas_projects (id text PRIMARY KEY, user_id text, project_id text, title text, payload_json text, revision integer NOT NULL DEFAULT 1, created_at datetime, updated_at datetime)`,
	`CREATE TABLE canvas_unit_links (id text PRIMARY KEY, project_id text, canvas_id text, unit_id text, role text, created_at datetime)`,
	`CREATE TABLE canvas_snapshots (id text PRIMARY KEY, canvas_id text NOT NULL, user_id text NOT NULL, revision integer NOT NULL, title text, payload_json text NOT NULL, reason text, created_at datetime NOT NULL)`,
	`CREATE TABLE canvas_snapshot_resources (snapshot_id text, resource_id text, PRIMARY KEY (snapshot_id, resource_id))`,
	`CREATE TABLE asset_folders (id text PRIMARY KEY, user_id text, name text, name_key text, position integer, created_at datetime, updated_at datetime)`,
	`CREATE TABLE assets (id text PRIMARY KEY, user_id text, folder_id text, kind text, category text, status text, primary_version_id text, title text, payload_json text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE asset_versions (id text PRIMARY KEY, asset_id text, version integer, status text, definition_json text, prompt text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE asset_representations (id text PRIMARY KEY, task_id text, asset_version_id text, resource_id text, media_type text, role text, metadata_json text, created_at datetime)`,
	`CREATE TABLE resources (id text PRIMARY KEY, user_id text, kind text, status text, provider text, object_key text, mime_type text, size integer, playback_status text, playback_object_key text, upload_key text, error text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE tasks (id text PRIMARY KEY, user_id text, project_id text, type text, status text, model text, lease_owner text, channel_model_id text, input_json text, result_json text, error text, created_at datetime, updated_at datetime)`,
	`CREATE TABLE results (id text PRIMARY KEY, user_id text, task_id text, kind text, url text, payload text, created_at datetime)`,
	`CREATE TABLE skills (id text PRIMARY KEY, owner_id text, name text, source_type text, status integer, created_at datetime, updated_at datetime)`,
	`CREATE TABLE model_channels (id text PRIMARY KEY, name text, api_key text)`,
}

func legacyExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func writeLegacyFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// buildLegacyDir 造一个旧版数据目录。库保持 WAL 未合并状态（模拟旧版没有正常退出），连接在测试结束时才关。
func buildLegacyDir(t *testing.T) (string, *sql.DB) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "YingceCanvas")
	writeLegacyFile(t, filepath.Join(dir, "data", "resources", "u", "pic.png"), "old-picture")
	writeLegacyFile(t, filepath.Join(dir, "data", "resources", "u", "same-name.png"), "old-content")
	writeLegacyFile(t, filepath.Join(dir, "data", "playback", "pic.mp4"), "old-playback")
	db, err := sql.Open("sqlite3", filepath.Join(dir, "data", "open_ai_canvas.db")+"?_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	legacyExec(t, db, "PRAGMA wal_autocheckpoint=0")
	for _, ddl := range legacyDDL {
		legacyExec(t, db, ddl)
	}
	at := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	legacyExec(t, db, `INSERT INTO users VALUES (?,?,?,?,?,?,?)`, oldUser, "local", "本机用户", "admin", "active", at, at)
	legacyExec(t, db, `INSERT INTO model_channels VALUES ('CHANNEL000001','旧渠道','sk-old-secret')`)
	legacyExec(t, db, `INSERT INTO projects VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, oldProject, oldUser, "寒江孤影", "drama", "9:16", "novel", "说明", "active", 3, "x", at, at)
	legacyExec(t, db, `INSERT INTO project_units VALUES ('unit-000000000001',?,'chapter','第一章','正文',2,'ready',1,?,?)`, oldProject, at, at)
	payload := fmt.Sprintf(`{"id":%q,"nodes":[{"id":"n1","type":"image","metadata":{"storageKey":"resource:%s","content":"http://127.0.0.1:31327/api/resources/%s/file"}}],"connections":[]}`, oldCanvas, oldRes, oldRes)
	legacyExec(t, db, `INSERT INTO canvas_projects VALUES (?,?,?,?,?,?,?,?)`, oldCanvas, oldUser, oldProject, "旧画布", payload, 7, at, at)
	legacyExec(t, db, `INSERT INTO canvas_projects VALUES ('canvas-orphan-00001','ghost-user','','无主画布','{}',1,?,?)`, at, at)
	legacyExec(t, db, `INSERT INTO canvas_unit_links VALUES ('link-000000000001',?,?,'unit-000000000001','main',?)`, oldProject, oldCanvas, at)
	legacyExec(t, db, `INSERT INTO canvas_snapshots VALUES ('snap-000000000001',?,?,6,'旧画布',?,'auto',?)`, oldCanvas, oldUser, payload, at)
	legacyExec(t, db, `INSERT INTO canvas_snapshot_resources VALUES ('snap-000000000001',?),('snap-000000000001','resource-not-exist')`, oldRes)
	legacyExec(t, db, `INSERT INTO asset_folders VALUES (?,?,'角色','角色',1,?,?)`, oldFolder, oldUser, at, at)
	legacyExec(t, db, `INSERT INTO assets VALUES ('asset-000000000001',?,?,'image','character','confirmed','aver-000000000001','女主',?,?,?)`, oldUser, oldFolder, fmt.Sprintf(`{"id":"asset-000000000001","folderId":%q}`, oldFolder), at, at)
	legacyExec(t, db, `INSERT INTO asset_versions VALUES ('aver-000000000001','asset-000000000001',1,'confirmed','{}','',?,?)`, at, at)
	legacyExec(t, db, `INSERT INTO asset_representations VALUES ('arep-000000000001','','aver-000000000001',?,'image','cover','{}',?)`, oldRes, at)
	legacyExec(t, db, `INSERT INTO resources VALUES (?,?,'image','ready','local','u/pic.png','image/png',11,'ready','pic.mp4','up-1','',?,?)`, oldRes, oldUser, at, at)
	legacyExec(t, db, `INSERT INTO resources VALUES (?,?,'image','ready','local','u/lost.png','image/png',11,'','',NULL,'',?,?)`, oldResLost, oldUser, at, at)
	legacyExec(t, db, `INSERT INTO resources VALUES ('44444444-aaaa-4aaa-8aaa-000000000003',?,'image','ready','','u/same-name.png','image/png',11,'','',NULL,'',?,?)`, oldUser, at, at)
	legacyExec(t, db, `INSERT INTO resources VALUES ('44444444-aaaa-4aaa-8aaa-000000000004',?,'image','ready','local','../../../etc/passwd','image/png',11,'','',NULL,'',?,?)`, oldUser, at, at)
	legacyExec(t, db, `INSERT INTO tasks VALUES ('task-000000000001',?,?,'image','running','m','worker-1','MODEL000001',?,'','',?,?)`, oldUser, oldCanvas, `{"prompt":"猫","apiKey":"sk-old-secret","n":1}`, at, at)
	legacyExec(t, db, `INSERT INTO tasks VALUES ('task-000000000002',?,?,'image','succeeded','m','','',?,'{"ok":true}','',?,?)`, oldUser, oldCanvas, `{"prompt":"狗"}`, at, at)
	legacyExec(t, db, `INSERT INTO results VALUES ('resu-000000000002',?,'task-000000000002','image','/api/resources/x/file','{}',?)`, oldUser, at)
	legacyExec(t, db, `INSERT INTO skills VALUES ('skill-builtin-0001','','内置技能','builtin',1,?,?),('skill-user-000001',?,'我的技能','upload',1,?,?)`, at, at, oldUser, at, at)
	return dir, db
}

// treeDigest 记录目录里每个文件的名字、内容、大小和修改时间，用来证明旧目录没有被动过。
func treeDigest(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Windows may cache a subdirectory's creation-time metadata in its
		// parent listing. Stat the opened entry so the two comparisons see
		// current timestamps, while still checking every path and byte.
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		info, err := file.Stat()
		file.Close()
		if err != nil {
			return err
		}
		sum := ""
		if !d.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(raw)
			sum = hex.EncodeToString(digest[:])
		}
		fmt.Fprintf(&b, "%s %v %d %s\n", path, info.ModTime().UnixNano(), info.Size(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func (e *testEngine) legacyStatus(a actor) huahua.LegacyStatus {
	e.t.Helper()
	resp := e.do(http.MethodGet, huahua.LegacyDataPath, a.headers(), nil)
	if resp.Status != http.StatusOK {
		e.t.Fatalf("legacy status: %s", resp.Raw)
	}
	var out huahua.LegacyStatus
	resp.decode(e.t, &out)
	return out
}

func (e *testEngine) legacyMigrate(a actor) huahua.LegacyStatus {
	e.t.Helper()
	resp := e.do(http.MethodPost, huahua.LegacyDataPath+"/migrate", a.headers(), nil)
	if resp.Status != http.StatusOK {
		e.t.Fatalf("legacy migrate: %s", resp.Raw)
	}
	if !e.bridge.WaitLegacyMigration(time.Minute) {
		e.t.Fatal("migration did not finish")
	}
	return e.legacyStatus(a)
}

func newLegacyEngine(t *testing.T) (*testEngine, string, string, *sql.DB) {
	legacyDir, oldDB := buildLegacyDir(t)
	e := newTestEngine(t)
	dataDir := t.TempDir()
	e.bridge.ConfigureLegacy(dataDir, []string{legacyDir, legacyDir, filepath.Join(t.TempDir(), "missing")})
	return e, dataDir, legacyDir, oldDB
}

func (e *testEngine) count(value any, query string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.db.Model(value).Where(query, args...).Count(&n).Error; err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestLegacyMigrationImportsCanvasAndAssets(t *testing.T) {
	e, dataDir, legacyDir, _ := newLegacyEngine(t)
	before := treeDigest(t, legacyDir)

	st := e.legacyStatus(alice)
	if !st.Prompt || len(st.Sources) != 1 || st.Sources[0].State != "pending" || st.Sources[0].Counts.Canvases != 1 || st.Sources[0].Counts.Projects != 1 || st.Sources[0].Counts.Assets != 1 {
		t.Fatalf("应提示一键迁移：%+v", st)
	}
	// 新库里已有同名内容：项目要改名，文件夹要并入，同名不同内容的文件不能被覆盖。
	now := time.Now()
	for _, value := range []any{
		&model.Project{ID: "new-project", UserID: "u_alice", Name: "寒江孤影", Status: "active", CreatedAt: now, UpdatedAt: now},
		&model.AssetFolder{ID: "new-folder", UserID: "u_alice", Name: "角色", NameKey: "角色", CreatedAt: now, UpdatedAt: now},
	} {
		if err := e.db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	writeLegacyFile(t, filepath.Join(dataDir, "resources", "u", "same-name.png"), "new-content")

	st = e.legacyMigrate(alice)
	if st.Prompt || st.LastError != "" || st.Sources[0].State != "done" {
		t.Fatalf("迁移后状态不对：%+v", st)
	}
	report := st.Sources[0].Report
	if report == nil || report.Imported["画布"] != 1 || report.Imported["短剧项目"] != 1 || report.Imported["素材"] != 1 || report.Imported["素材文件"] != 4 || report.MissingFiles != 2 {
		t.Fatalf("report = %+v", report)
	}

	var canvas model.CanvasProject
	if err := e.db.First(&canvas, "id = ?", oldCanvas).Error; err != nil {
		t.Fatal(err)
	}
	if canvas.UserID != "u_alice" || canvas.ProjectID != oldProject || canvas.Revision != 7 || canvas.CreatedAt.Year() != 2025 ||
		!json.Valid([]byte(canvas.PayloadJSON)) || strings.Contains(canvas.PayloadJSON, "127.0.0.1") || !strings.Contains(canvas.PayloadJSON, "/api/resources/"+oldRes+"/file") {
		t.Fatalf("canvas = %+v", canvas)
	}
	var project model.Project
	if err := e.db.First(&project, "id = ?", oldProject).Error; err != nil || project.Name != "寒江孤影（旧版）" {
		t.Fatalf("project = %+v err=%v", project, err)
	}
	var asset model.Asset
	if err := e.db.First(&asset, "id = ?", "asset-000000000001").Error; err != nil || asset.FolderID != "new-folder" || !strings.Contains(asset.PayloadJSON, `"new-folder"`) || asset.UserID != "u_alice" {
		t.Fatalf("asset = %+v err=%v", asset, err)
	}
	for id, want := range map[string]string{oldRes: "old-picture", "44444444-aaaa-4aaa-8aaa-000000000003": "old-content"} {
		var res model.Resource
		if err := e.db.First(&res, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dataDir, "resources", filepath.FromSlash(res.ObjectKey)))
		if err != nil || string(raw) != want {
			t.Fatalf("%s 文件 = %q err=%v", id, raw, err)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(dataDir, "resources", "u", "same-name.png")); string(raw) != "new-content" {
		t.Fatalf("新文件被覆盖：%q", raw)
	}
	if raw, _ := os.ReadFile(filepath.Join(dataDir, "playback", "pic.mp4")); string(raw) != "old-playback" {
		t.Fatalf("播放副本 = %q", raw)
	}
	var lost model.Resource
	if err := e.db.First(&lost, "id = ?", oldResLost).Error; err != nil || lost.Status != model.ResourceStatusFailed {
		t.Fatalf("缺文件的素材应标成失败：%+v err=%v", lost, err)
	}
	var task model.Task
	if err := e.db.First(&task, "id = ?", "task-000000000001").Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusCancelled || task.LeaseOwner != "" || task.ChannelModelID != "" || strings.Contains(task.InputJSON, "sk-old") || !strings.Contains(task.InputJSON, "猫") || task.CreatedAtEpoch == 0 {
		t.Fatalf("task = %+v", task)
	}
	if e.count(&model.Task{}, "id = ? AND status = ?", "task-000000000002", "succeeded") != 1 || e.count(&model.Result{}, "id = ?", "resu-000000000002") != 1 {
		t.Fatal("已完成的创作记录没有迁移")
	}
	if e.count(&model.CanvasSnapshotResource{}, "snapshot_id = ?", "snap-000000000001") != 1 {
		t.Fatal("快照素材关系不对")
	}
	if e.count(&model.CanvasProject{}, "id = ?", "canvas-orphan-00001") != 0 || e.count(&model.Skill{}, "id = ?", "skill-builtin-0001") != 0 || e.count(&model.Skill{}, "id = ? AND owner_id = ?", "skill-user-000001", "u_alice") != 1 {
		t.Fatal("无主内容和内置技能不应迁移，用户技能应迁移")
	}
	if e.count(&model.ModelChannel{}, "name = ?", "旧渠道") != 0 {
		t.Fatal("旧渠道与密钥不能迁移")
	}
	// 迁移来的画布能从上游接口读到。
	if resp := e.do(http.MethodGet, "/api/canvas-projects", alice.headers(), nil); resp.Status != http.StatusOK || !strings.Contains(resp.Raw, "旧画布") {
		t.Fatalf("画布列表：%d %s", resp.Status, resp.Raw)
	}
	if resp := e.do(http.MethodGet, "/api/assets", alice.headers(), nil); resp.Status != http.StatusOK || !strings.Contains(resp.Raw, "女主") {
		t.Fatalf("素材列表：%d %s", resp.Status, resp.Raw)
	}
	if after := treeDigest(t, legacyDir); after != before {
		t.Fatalf("旧目录被改动：\n%s\n%s", before, after)
	}
	if entries, _ := os.ReadDir(filepath.Join(dataDir, "huahua-legacy-tmp")); len(entries) != 0 {
		t.Fatalf("临时副本没有清理：%v", entries)
	}
}

func TestLegacyMigrationIsRepeatableAndKeepsNewData(t *testing.T) {
	e, _, legacyDir, oldDB := newLegacyEngine(t)
	e.legacyMigrate(alice)
	// 迁移后用户在新画布里改了画布、删了素材。
	if err := e.db.Model(&model.CanvasProject{}).Where("id = ?", oldCanvas).Updates(map[string]any{"title": "新标题", "revision": 99}).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Where("id = ?", "asset-000000000001").Delete(&model.Asset{}).Error; err != nil {
		t.Fatal(err)
	}
	resources := e.count(&model.Resource{}, "1 = 1")
	st := e.legacyMigrate(alice)
	if st.LastError != "" || st.Sources[0].Report.ImportedRows != 0 {
		t.Fatalf("重复迁移不应再新增：%+v", st.Sources[0].Report)
	}
	if e.count(&model.CanvasProject{}, "id = ? AND title = ? AND revision = 99", oldCanvas, "新标题") != 1 {
		t.Fatal("重复迁移覆盖了新数据")
	}
	if e.count(&model.Asset{}, "id = ?", "asset-000000000001") != 0 || e.count(&model.Resource{}, "1 = 1") != resources {
		t.Fatal("用户删掉的内容又被迁回来了")
	}
	// 旧库后来多出来的内容，重复执行时补上。
	at := time.Now()
	legacyExec(t, oldDB, `INSERT INTO canvas_projects VALUES ('canvas-old-000000000002',?,?,'第二张','{"nodes":[]}',1,?,?)`, oldUser, oldProject, at, at)
	before := treeDigest(t, legacyDir)
	if st = e.legacyMigrate(alice); st.Sources[0].Report.ImportedRows != 1 || e.count(&model.CanvasProject{}, "id = ?", "canvas-old-000000000002") != 1 {
		t.Fatalf("新增内容没有补上：%+v", st.Sources[0].Report)
	}
	if treeDigest(t, legacyDir) != before {
		t.Fatal("旧目录被改动")
	}
	// 同一台机器上的另一个花花账号不能再把这份数据拿走。
	if st := e.legacyStatus(boss); st.Prompt || st.Sources[0].State != "claimed" {
		t.Fatalf("另一个账号：%+v", st)
	}
	if resp := e.do(http.MethodPost, huahua.LegacyDataPath+"/migrate", boss.headers(), nil); resp.Status != http.StatusConflict {
		t.Fatalf("另一个账号迁移应被拒绝：%s", resp.Raw)
	}
}

func TestLegacyMigrationFailureLeavesNewDataUntouched(t *testing.T) {
	e, dataDir, legacyDir, _ := newLegacyEngine(t)
	e.legacyStatus(alice) // 建好本地账号
	// 写到素材这一步时让数据库报错，模拟中途失败。
	if err := e.db.Exec(`CREATE TRIGGER fail_assets BEFORE INSERT ON assets BEGIN SELECT RAISE(ABORT, 'disk full'); END`).Error; err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, legacyDir)
	// 另一个引擎进程正在迁移时直接拒绝，不碰任何文件。
	other := flock.New(filepath.Join(dataDir, ".huahua-legacy.lock"))
	if ok, err := other.TryLock(); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if st := e.legacyMigrate(alice); !strings.Contains(st.LastError, "另一个花花画布窗口") {
		t.Fatalf("应提示另一个窗口正在迁移：%+v", st)
	}
	_ = other.Unlock()
	st := e.legacyMigrate(alice)
	if st.LastError == "" || !st.Prompt || st.Sources[0].State != "pending" {
		t.Fatalf("失败后应能再次迁移：%+v", st)
	}
	for _, value := range []any{&model.CanvasProject{}, &model.Project{}, &model.Resource{}, &model.Task{}, &huahua.LegacyItem{}, &huahua.LegacyMigration{}} {
		if n := e.count(value, "1 = 1"); n != 0 {
			t.Fatalf("%T 留下了 %d 条半截数据", value, n)
		}
	}
	files := 0
	_ = filepath.WalkDir(dataDir, func(_ string, d fs.DirEntry, _ error) error {
		if !d.IsDir() && d.Name() != ".huahua-legacy.lock" {
			files++
		}
		return nil
	})
	if files != 0 {
		t.Fatalf("失败后留下 %d 个文件", files)
	}
	if treeDigest(t, legacyDir) != before {
		t.Fatal("旧目录被改动")
	}
	if err := e.db.Exec(`DROP TRIGGER fail_assets`).Error; err != nil {
		t.Fatal(err)
	}
	if st = e.legacyMigrate(alice); st.LastError != "" || st.Sources[0].State != "done" || e.count(&model.CanvasProject{}, "id = ?", oldCanvas) != 1 {
		t.Fatalf("重试应成功：%+v", st)
	}
}

func TestLegacyDismissAndUnreadableSource(t *testing.T) {
	e, _, _, _ := newLegacyEngine(t)
	if resp := e.do(http.MethodPost, huahua.LegacyDataPath+"/dismiss", alice.headers(), nil); resp.Status != http.StatusOK {
		t.Fatal(resp.Raw)
	}
	if st := e.legacyStatus(alice); st.Prompt || st.Sources[0].State != "dismissed" {
		t.Fatalf("不再提示：%+v", st)
	}
	if st := e.legacyMigrate(alice); st.Sources[0].State != "done" {
		t.Fatalf("不再提示后仍可手动迁移：%+v", st)
	}

	broken := filepath.Join(t.TempDir(), "YingceCanvas")
	writeLegacyFile(t, filepath.Join(broken, "data", "open_ai_canvas.db"), strings.Repeat("不是数据库", 500))
	e.bridge.ConfigureLegacy(t.TempDir(), []string{broken})
	if st := e.legacyStatus(alice); st.Prompt || st.Sources[0].State != "unreadable" {
		t.Fatalf("损坏的旧库不应弹提示：%+v", st)
	}
	if st := e.legacyMigrate(alice); st.LastError == "" {
		t.Fatal("损坏的旧库应报错")
	}
}
