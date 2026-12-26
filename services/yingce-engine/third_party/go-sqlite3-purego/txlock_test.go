package sqlite3

import (
	"net/url"
	"strings"
	"sync"
	"testing"
)

// HC-12：可写库默认 BEGIN IMMEDIATE；显式 _txlock 与只读库保持原样。
func TestTranslateDSNDefaultTxLock(t *testing.T) {
	cases := map[string]string{
		"/data/a.db?_busy_timeout=5000":        "immediate",
		"/data/a.db?_txlock=deferred":          "deferred",
		"file:/data/a.db?mode=ro":              "",
		"file:/data/a.db?immutable=1":          "",
		"file:memdb1?mode=memory&cache=shared": "immediate",
	}
	for dsn, want := range cases {
		got, err := translateDSN(dsn)
		if err != nil {
			t.Fatal(err)
		}
		_, raw, _ := strings.Cut(got, "?")
		q, _ := url.ParseQuery(raw)
		if q.Get("_txlock") != want {
			t.Fatalf("%s → _txlock=%q，期望 %q（%s）", dsn, q.Get("_txlock"), want, got)
		}
	}
}

// 并发的"先读后写"事务（与 CreateDramaTake 同形）在默认 DSN 下不再立刻 SQLITE_BUSY。
func TestConcurrentReadThenWriteTransactionsDoNotDeadlock(t *testing.T) {
	db := openTemp(t, "txlock.db", "?_journal_mode=WAL&_busy_timeout=5000")
	db.SetMaxOpenConns(8)
	if _, err := db.Exec("CREATE TABLE takes (owner TEXT, version INTEGER)"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				tx, err := db.Begin()
				if err != nil {
					errs <- err
					return
				}
				var current int
				if err := tx.QueryRow("SELECT COALESCE(MAX(version), 0) FROM takes WHERE owner = 'a'").Scan(&current); err != nil {
					_ = tx.Rollback()
					errs <- err
					return
				}
				if _, err := tx.Exec("INSERT INTO takes (owner, version) VALUES ('a', ?)", current+1); err != nil {
					_ = tx.Rollback()
					errs <- err
					return
				}
				if err := tx.Commit(); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发事务失败：%v", err)
	}
	var count, distinct int
	if err := db.QueryRow("SELECT COUNT(*), COUNT(DISTINCT version) FROM takes").Scan(&count, &distinct); err != nil {
		t.Fatal(err)
	}
	if count != 200 || distinct != 200 {
		t.Fatalf("写入 %d 行、不同版本号 %d 个，期望都是 200（版本号不应重复）", count, distinct)
	}
}
