package repository

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// HC-25：没有租约也没有凭据时跳过整张画布的解析，但租约规则本身不能变：
// 别人持有租约时改正文要被拒绝；带着已失效凭据改正文也要被拒绝。
func TestCanvasSaveLeaseFastPathKeepsRules(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "lease.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.CanvasProject{}, &model.CanvasEditLease{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	payload := func(text string) string {
		return `{"id":"c","nodes":[{"id":"n","type":"text","title":"t","metadata":{"content":"` + text + `"}}],"connections":[]}`
	}
	project := model.CanvasProject{ID: "c", UserID: "u", PayloadJSON: payload("一")}
	if err := repo.UpsertCanvasProject(&project); err != nil {
		t.Fatal(err)
	}
	save := func(r *Repository, text string) error {
		next := project
		next.PayloadJSON = payload(text)
		err := r.UpsertCanvasProject(&next)
		if err == nil {
			project = next
		}
		return err
	}
	if err := save(repo, "二"); err != nil {
		t.Fatalf("没有租约时应能保存：%v", err)
	}
	proof := model.CanvasEditProof{NodeID: "n", SessionID: "s", Token: "token"}
	if err := save(repo.WithCanvasEditProofs([]model.CanvasEditProof{proof}), "三"); !errors.Is(err, ErrCanvasEditLease) {
		t.Fatalf("凭据没有对应租约时应拒绝，得到 %v", err)
	}
	lease := model.CanvasEditLease{UserID: "u", CanvasID: "c", NodeID: "n", SessionID: "s", Token: "token", ExpiresAt: time.Now().UTC().Add(time.Minute)}
	if err := db.Create(&lease).Error; err != nil {
		t.Fatal(err)
	}
	if err := save(repo, "三"); !errors.Is(err, ErrCanvasEditLease) {
		t.Fatalf("别人持有租约时应拒绝，得到 %v", err)
	}
	if err := save(repo.WithCanvasEditProofs([]model.CanvasEditProof{proof}), "三"); err != nil {
		t.Fatalf("持有租约者应能保存：%v", err)
	}
}

// HC-25：容量统计改用 octet_length 后，数值必须和原来的写法逐字节一致（中文、表情、NULL、空串、二进制、大正文）。
func TestStructuredUsageMatchesPreviousByteCount(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "usage.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Asset{}, &model.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	values := []any{"", nil, "abc", `{"t":"雨夜古宅，第三声钟响"}`, "🎬é", []byte{0, 1, 255}, strings.Repeat("画布", 200_000)}
	for i, value := range values {
		id := fmt.Sprintf("row-%d", i)
		for table, row := range map[string]any{"assets": &model.Asset{ID: id, UserID: "u"}, "canvas_projects": &model.CanvasProject{ID: id, UserID: "u"}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("UPDATE "+table+" SET payload_json = ? WHERE id = ?", value, id).Error; err != nil {
				t.Fatal(err)
			}
			var before, after int64
			db.Raw("SELECT length(CAST(COALESCE(payload_json, '') AS BLOB)) FROM "+table+" WHERE id = ?", id).Scan(&before)
			db.Raw("SELECT COALESCE(octet_length(payload_json), 0) FROM "+table+" WHERE id = ?", id).Scan(&after)
			if before != after {
				t.Errorf("%s 第 %d 行：原来 %d 字节，现在 %d 字节", table, i, before, after)
			}
		}
	}
	var before struct{ A, C int64 }
	if err := db.Raw("SELECT (SELECT SUM(length(CAST(COALESCE(payload_json, '') AS BLOB))) FROM assets) AS a, (SELECT SUM(length(CAST(COALESCE(payload_json, '') AS BLOB))) FROM canvas_projects) AS c").Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	usage, err := New(db).UserStructuredStorageUsage("u")
	if err != nil {
		t.Fatal(err)
	}
	if usage.AssetBytes != before.A || usage.CanvasBytes != before.C || before.A == 0 {
		t.Fatalf("合计不一致：原来 %+v，现在 素材 %d 画布 %d", before, usage.AssetBytes, usage.CanvasBytes)
	}
}
