package sqlite3

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTranslateDSN(t *testing.T) {
	got, err := translateDSN("/data/open_ai_canvas.db?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on&_synchronous=NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	base, raw, _ := strings.Cut(got, "?")
	if base != "/data/open_ai_canvas.db" {
		t.Fatalf("base = %q", base)
	}
	q, _ := url.ParseQuery(raw)
	want := map[string]bool{"busy_timeout(5000)": true, "journal_mode(WAL)": true, "foreign_keys(on)": true, "synchronous(NORMAL)": true}
	if len(q["_pragma"]) != len(want) {
		t.Fatalf("pragmas = %v", q["_pragma"])
	}
	for _, p := range q["_pragma"] {
		if !want[p] {
			t.Fatalf("unexpected pragma %q in %v", p, q["_pragma"])
		}
	}
	if q.Get("_time_format") != "sqlite" {
		t.Fatalf("_time_format = %q", q.Get("_time_format"))
	}

	// 默认 busy_timeout 与 mattn 一致；SQLite 自身的 URI 参数原样保留。
	got, err = translateDSN("file:memdb1?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	base, raw, _ = strings.Cut(got, "?")
	q, _ = url.ParseQuery(raw)
	if base != "file:memdb1" || q.Get("mode") != "memory" || q.Get("cache") != "shared" || q.Get("_pragma") != "busy_timeout(5000)" {
		t.Fatalf("translate = %q", got)
	}

	if _, err := translateDSN("x.db?_journal_mode=WAL);DROP"); err == nil {
		t.Fatal("expected unsafe pragma value to be rejected")
	}
}

func openTemp(t *testing.T, name, params string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), name)+params)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPragmasApplied(t *testing.T) {
	db := openTemp(t, "p.db", "?_journal_mode=WAL&_foreign_keys=1&_synchronous=NORMAL")
	db.SetMaxOpenConns(1)
	var mode string
	var fk, sync, busy int
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || strings.ToLower(mode) != "wal" {
		t.Fatalf("journal_mode = %q %v", mode, err)
	}
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d %v", fk, err)
	}
	if err := db.QueryRow("PRAGMA synchronous").Scan(&sync); err != nil || sync != 1 {
		t.Fatalf("synchronous = %d %v", sync, err)
	}
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil || busy != 5000 {
		t.Fatalf("busy_timeout = %d %v", busy, err)
	}
}

func TestMattnCompatibleValues(t *testing.T) {
	db := openTemp(t, "v.db", "")
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, at DATETIME, ms DATETIME, flag BOOLEAN, bad DATETIME)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 25, 8, 30, 1, 123456789, time.FixedZone("CST", 8*3600))
	if _, err := db.Exec(`INSERT INTO t (id, at, ms, flag, bad) VALUES (1, ?, ?, ?, 'not a time')`, at, int64(1766651401000), true); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.QueryRow(`SELECT CAST(at AS TEXT) FROM t`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-12-25 08:30:01.123456789+08:00" {
		t.Fatalf("stored time text = %q (mattn 格式应为 2006-01-02 15:04:05.999999999-07:00)", stored)
	}
	row := map[string]any{}
	rows, err := db.Query(`SELECT at, ms, flag, bad FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if !rows.Next() {
		t.Fatal("no row")
	}
	if err := rows.Scan(ptrs...); err != nil {
		t.Fatal(err)
	}
	for i, c := range cols {
		row[c] = vals[i]
	}
	if v, ok := row["at"].(time.Time); !ok || !v.Equal(at) {
		t.Fatalf("at = %#v", row["at"])
	}
	if v, ok := row["ms"].(time.Time); !ok || !v.Equal(time.UnixMilli(1766651401000)) || v.Location() != time.UTC {
		t.Fatalf("ms = %#v", row["ms"])
	}
	if v, ok := row["flag"].(bool); !ok || !v {
		t.Fatalf("flag = %#v", row["flag"])
	}
	if v, ok := row["bad"].(time.Time); !ok || !v.IsZero() {
		t.Fatalf("bad = %#v", row["bad"])
	}
}

func TestBackupBetweenOpenConnections(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src, err := sql.Open("sqlite3", filepath.Join(dir, "src.db")+"?_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if _, err := src.Exec(`INSERT INTO t (v) VALUES (?)`, strings.Repeat("x", 200)); err != nil {
			t.Fatal(err)
		}
	}
	dstPath := filepath.Join(dir, "dst.db")
	if err := os.WriteFile(dstPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dst, err := sql.Open("sqlite3", "file:"+dstPath+"?_journal_mode=DELETE&_busy_timeout=0")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	dst.SetMaxOpenConns(1)

	sc, err := src.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	dc, err := dst.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	err = sc.Raw(func(rs any) error {
		return dc.Raw(func(rd any) error {
			b, err := rd.(*SQLiteConn).Backup("main", rs.(*SQLiteConn), "main")
			if err != nil {
				return err
			}
			for {
				done, err := b.Step(8)
				if err != nil {
					return err
				}
				steps++
				if b.PageCount() <= 0 {
					t.Errorf("PageCount = %d", b.PageCount())
				}
				if done {
					if b.Remaining() != 0 {
						t.Errorf("Remaining = %d after done", b.Remaining())
					}
					return b.Finish()
				}
			}
		})
	})
	dc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if steps < 2 {
		t.Fatalf("expected incremental steps, got %d", steps)
	}
	var n int
	var check string
	if err := dst.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != 500 {
		t.Fatalf("count = %d %v", n, err)
	}
	if err := dst.QueryRow(`PRAGMA quick_check`).Scan(&check); err != nil || check != "ok" {
		t.Fatalf("quick_check = %q %v", check, err)
	}
}

func TestErrorShapeMatchesMattn(t *testing.T) {
	db := openTemp(t, "e.db", "")
	if _, err := db.Exec(`CREATE TABLE u (id INTEGER PRIMARY KEY, name TEXT UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO u (name) VALUES ('a')`); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`INSERT INTO u (name) VALUES ('a')`)
	var se Error
	if !errors.As(err, &se) || se.Code != ErrConstraint || se.ExtendedCode != ErrConstraintUnique {
		t.Fatalf("err = %#v", err)
	}
	raw, _ := json.Marshal(err)
	if string(raw) != `{"Code":19,"ExtendedCode":2067,"SystemErrno":0}` {
		t.Fatalf("json = %s", raw)
	}
}

func TestColumnTypesMatchMattn(t *testing.T) {
	db := openTemp(t, "c.db", "")
	if _, err := db.Exec("CREATE TABLE c (`id` integer PRIMARY KEY, `name` text NOT NULL, `at` datetime, `ok` boolean)"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT * FROM c LIMIT 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatal(err)
	}
	wantScan := []string{"sql.NullInt64", "sql.NullString", "sql.NullTime", "sql.NullBool"}
	for i, ct := range types {
		if _, ok := ct.Length(); ok {
			t.Fatalf("%s: Length must not be reported (mattn does not implement it)", ct.Name())
		}
		if _, _, ok := ct.DecimalSize(); ok {
			t.Fatalf("%s: DecimalSize must not be reported", ct.Name())
		}
		if n, ok := ct.Nullable(); !n || !ok {
			t.Fatalf("%s: Nullable = %v %v", ct.Name(), n, ok)
		}
		if got := ct.ScanType().String(); got != wantScan[i] {
			t.Fatalf("%s: ScanType = %s want %s", ct.Name(), got, wantScan[i])
		}
	}
}
