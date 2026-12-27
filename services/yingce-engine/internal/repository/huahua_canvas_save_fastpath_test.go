package repository

import (
	"errors"
	"path/filepath"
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
