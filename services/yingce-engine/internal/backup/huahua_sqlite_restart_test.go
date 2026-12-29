package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// HC-18：限速备份期间引擎一直在写库（任务心跳等），也要能拷完。
func TestSQLiteSnapshotFinishesWhileDatabaseIsWritten(t *testing.T) {
	file := filepath.Join(t.TempDir(), "live.db")
	db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(file)+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE big (id INTEGER PRIMARY KEY, body BLOB)`, `CREATE TABLE beat (n INTEGER)`,
		`WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 200) INSERT INTO big(body) SELECT randomblob(40000) FROM c`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Millisecond):
				_, _ = db.Exec(`INSERT INTO beat VALUES (1)`)
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	// 8 MB、1 MiB/s 要 8 秒，而每半秒就有一次写入：不处理重来的话永远拷不完。
	out := filepath.Join(t.TempDir(), "copy.db")
	if err := snapshotSQLite(ctx, db, out, 1<<20); err != nil {
		t.Fatalf("备份没有完成：%v", err)
	}
	if info, err := os.Stat(out); err != nil || info.Size() < 7<<20 {
		t.Fatalf("副本不完整：%v %v", info, err)
	}
}
