// Package sqlite3 是 github.com/mattn/go-sqlite3 的纯 Go 兼容替身（花花画布）。
//
// 上游 yingce 后端（以及它依赖的 gorm.io/driver/sqlite）通过 `import _ "github.com/mattn/go-sqlite3"`
// 使用名为 "sqlite3" 的 database/sql 驱动，mattn 版需要 CGO。本包注册同名驱动，底层改用
// modernc.org/sqlite（SQLite 的纯 Go 翻译版），并对齐 mattn 的可观察行为：
//   - 同样的 DSN 参数（见 dsn.go）和默认 busy_timeout=5000；
//   - 时间写入格式与 mattn 相同；读出时 DATE/DATETIME/TIMESTAMP 列与 mattn 一样转成 time.Time（UTC），
//     BOOLEAN 列转成 bool；
//   - 提供上游 internal/backup 用到的 *SQLiteConn.Backup 在线备份接口。
package sqlite3

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 注册名为 "sqlite" 的纯 Go 驱动
)

// SQLiteTimestampFormats 与 mattn 相同：读出时间列时依次尝试这些格式，写入用第一个。
var SQLiteTimestampFormats = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02T15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
	"2006-01-02",
}

// SQLiteDriver 与 mattn 同名，ConnectHook 在每个新连接建立后调用。
type SQLiteDriver struct {
	ConnectHook func(*SQLiteConn) error
}

var baseDriver driver.Driver

func init() {
	// 取得 modernc 注册的全局驱动（带自定义函数/排序规则表），再以 "sqlite3" 名字注册本包驱动。
	db, err := sql.Open("sqlite", "")
	if err != nil {
		panic(err)
	}
	baseDriver = db.Driver()
	_ = db.Close()
	sql.Register("sqlite3", &SQLiteDriver{})
}

// Open 实现 driver.Driver。
func (d *SQLiteDriver) Open(dsn string) (driver.Conn, error) {
	translated, err := translateDSN(dsn)
	if err != nil {
		return nil, err
	}
	inner, err := baseDriver.Open(translated)
	if err != nil {
		return nil, wrapErr(err)
	}
	conn := &SQLiteConn{inner: inner, dsn: translated}
	if d.ConnectHook != nil {
		if err := d.ConnectHook(conn); err != nil {
			_ = inner.Close()
			return nil, err
		}
	}
	return conn, nil
}

// innerConn 是 modernc 连接实现的全部接口。
type innerConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

// SQLiteConn 与 mattn 同名；包装 modernc 连接。
type SQLiteConn struct {
	inner driver.Conn
	dsn   string
}

func (c *SQLiteConn) full() (innerConn, error) {
	full, ok := c.inner.(innerConn)
	if !ok {
		return nil, fmt.Errorf("sqlite3: 底层驱动连接 %T 缺少必要接口", c.inner)
	}
	return full, nil
}

func (c *SQLiteConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *SQLiteConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	full, err := c.full()
	if err != nil {
		return nil, err
	}
	s, err := full.PrepareContext(ctx, query)
	if err != nil {
		return nil, wrapErr(err)
	}
	return &SQLiteStmt{inner: s}, nil
}

func (c *SQLiteConn) Close() error { return wrapErr(c.inner.Close()) }

func (c *SQLiteConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *SQLiteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	full, err := c.full()
	if err != nil {
		return nil, err
	}
	tx, err := full.BeginTx(ctx, opts)
	if err != nil {
		return nil, wrapErr(err)
	}
	return &SQLiteTx{inner: tx}, nil
}

func (c *SQLiteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	full, err := c.full()
	if err != nil {
		return nil, err
	}
	res, err := full.ExecContext(ctx, query, args)
	return res, wrapErr(err)
}

func (c *SQLiteConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	full, err := c.full()
	if err != nil {
		return nil, err
	}
	rows, err := full.QueryContext(ctx, query, args)
	if err != nil {
		return nil, wrapErr(err)
	}
	return wrapRows(rows), nil
}

func (c *SQLiteConn) Ping(ctx context.Context) error {
	full, err := c.full()
	if err != nil {
		return err
	}
	return wrapErr(full.Ping(ctx))
}

func (c *SQLiteConn) ResetSession(ctx context.Context) error {
	full, err := c.full()
	if err != nil {
		return err
	}
	return full.ResetSession(ctx)
}

func (c *SQLiteConn) IsValid() bool {
	full, err := c.full()
	return err == nil && full.IsValid()
}

// SQLiteTx 与 mattn 同名；只负责把提交/回滚错误转成 mattn 的 Error。
type SQLiteTx struct {
	inner driver.Tx
}

func (t *SQLiteTx) Commit() error   { return wrapErr(t.inner.Commit()) }
func (t *SQLiteTx) Rollback() error { return wrapErr(t.inner.Rollback()) }

// Serialize / Deserialize 与 mattn（sqlite_serialize 构建）同名。
func (c *SQLiteConn) Serialize(schema string) ([]byte, error) {
	if schema != "" && schema != "main" {
		return nil, errors.New("sqlite3: 纯 Go 驱动只支持序列化 main 库")
	}
	s, ok := c.inner.(interface{ Serialize() ([]byte, error) })
	if !ok {
		return nil, errors.New("sqlite3: 底层驱动不支持 Serialize")
	}
	return s.Serialize()
}

func (c *SQLiteConn) Deserialize(b []byte, schema string) error {
	if schema != "" && schema != "main" {
		return errors.New("sqlite3: 纯 Go 驱动只支持反序列化 main 库")
	}
	s, ok := c.inner.(interface{ Deserialize([]byte) error })
	if !ok {
		return errors.New("sqlite3: 底层驱动不支持 Deserialize")
	}
	return s.Deserialize(b)
}

// SQLiteStmt 包装 modernc 语句，使查询结果经过 mattn 兼容的列值转换。
type SQLiteStmt struct {
	inner driver.Stmt
}

func (s *SQLiteStmt) Close() error  { return wrapErr(s.inner.Close()) }
func (s *SQLiteStmt) NumInput() int { return s.inner.NumInput() }

func (s *SQLiteStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), valuesToNamed(args))
}

func (s *SQLiteStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), valuesToNamed(args))
}

func (s *SQLiteStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := s.inner.(driver.StmtExecContext); ok {
		res, err := e.ExecContext(ctx, args)
		return res, wrapErr(err)
	}
	return nil, errors.New("sqlite3: 底层语句不支持 ExecContext")
}

func (s *SQLiteStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := s.inner.(driver.StmtQueryContext)
	if !ok {
		return nil, errors.New("sqlite3: 底层语句不支持 QueryContext")
	}
	rows, err := q.QueryContext(ctx, args)
	if err != nil {
		return nil, wrapErr(err)
	}
	return wrapRows(rows), nil
}

func valuesToNamed(args []driver.Value) []driver.NamedValue {
	named := make([]driver.NamedValue, len(args))
	for i, v := range args {
		named[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return named
}

// SQLiteRows 包装 modernc 结果集：按 mattn 规则转换 DATE/DATETIME/TIMESTAMP 与 BOOLEAN 列。
//
// 列类型接口也与 mattn 完全一致：只实现 DatabaseTypeName / Nullable / ScanType，
// 不实现 Length / PrecisionScale（mattn 没有实现它们）。这很重要：gorm 的 AutoMigrate
// 会拿这些值和模型比较，多出 Length 会让 gorm 误以为列定义变了而重建表（重建会丢掉触发器）。
type SQLiteRows struct {
	inner    driver.Rows
	typer    driver.RowsColumnTypeDatabaseTypeName
	declType []string
}

func wrapRows(rows driver.Rows) *SQLiteRows {
	r := &SQLiteRows{inner: rows}
	r.typer, _ = rows.(driver.RowsColumnTypeDatabaseTypeName)
	return r
}

func (r *SQLiteRows) Columns() []string { return r.inner.Columns() }
func (r *SQLiteRows) Close() error      { return wrapErr(r.inner.Close()) }

// DeclTypes 与 mattn 同名：返回小写的列声明类型。
func (r *SQLiteRows) DeclTypes() []string {
	if r.declType == nil {
		cols := r.inner.Columns()
		r.declType = make([]string, len(cols))
		if r.typer != nil {
			for i := range cols {
				r.declType[i] = strings.ToLower(r.typer.ColumnTypeDatabaseTypeName(i))
			}
		}
	}
	return r.declType
}

func (r *SQLiteRows) Next(dest []driver.Value) error {
	if err := r.inner.Next(dest); err != nil {
		return wrapErr(err)
	}
	decl := r.DeclTypes()
	for i := range dest {
		if i >= len(decl) {
			break
		}
		switch decl[i] {
		case "timestamp", "datetime", "date":
			dest[i] = mattnTimeValue(dest[i])
		case "boolean":
			if v, ok := dest[i].(int64); ok {
				dest[i] = v > 0
			}
		}
	}
	return nil
}

// mattnTimeValue 复刻 mattn 对时间列的读出规则。
func mattnTimeValue(v driver.Value) driver.Value {
	switch val := v.(type) {
	case int64:
		var t time.Time
		if val > 1e12 || val < -1e12 {
			t = time.Unix(0, val*int64(time.Millisecond))
		} else {
			t = time.Unix(val, 0)
		}
		return t.UTC()
	case string:
		s := strings.TrimSuffix(val, "Z")
		for _, format := range SQLiteTimestampFormats {
			if t, err := time.ParseInLocation(format, s, time.UTC); err == nil {
				return t
			}
		}
		// mattn：时间列解析失败时返回零值时间。
		return time.Time{}
	case time.Time:
		// modernc 已解析；mattn 用 ParseInLocation(UTC)，无偏移的时间同为 UTC，有偏移的保留原偏移，结果一致。
		return val
	default:
		return v
	}
}

// ColumnTypeDatabaseTypeName 返回列声明类型（modernc 给出的是大写形式；mattn 原样返回声明里的写法，
// gorm 比较时会统一转小写，不影响迁移判断）。
func (r *SQLiteRows) ColumnTypeDatabaseTypeName(i int) string {
	if r.typer == nil {
		return ""
	}
	return r.typer.ColumnTypeDatabaseTypeName(i)
}

// ColumnTypeNullable 与 mattn 一致：恒为 (true, true)。
func (r *SQLiteRows) ColumnTypeNullable(int) (bool, bool) { return true, true }

// ColumnTypeScanType 与 mattn 的 scanType 规则一致。
func (r *SQLiteRows) ColumnTypeScanType(i int) reflect.Type {
	return mattnScanType(r.ColumnTypeDatabaseTypeName(i))
}

func mattnScanType(decl string) reflect.Type {
	t := strings.ToUpper(decl)
	switch {
	case strings.Contains(t, "INT"):
		return reflect.TypeOf(sql.NullInt64{})
	case t == "CLOB" || t == "TEXT" || strings.Contains(t, "CHAR"):
		return reflect.TypeOf(sql.NullString{})
	case t == "BLOB":
		return reflect.TypeOf(sql.RawBytes{})
	case t == "REAL" || t == "FLOAT" || strings.Contains(t, "DOUBLE"):
		return reflect.TypeOf(sql.NullFloat64{})
	case t == "DATE" || t == "DATETIME" || t == "TIMESTAMP":
		return reflect.TypeOf(sql.NullTime{})
	case t == "NUMERIC" || strings.Contains(t, "DECIMAL"):
		return reflect.TypeOf(sql.NullFloat64{})
	case t == "BOOLEAN":
		return reflect.TypeOf(sql.NullBool{})
	}
	return reflect.TypeOf(new(any))
}

var (
	_ driver.Driver                         = (*SQLiteDriver)(nil)
	_ innerConn                             = (*SQLiteConn)(nil)
	_ driver.StmtExecContext                = (*SQLiteStmt)(nil)
	_ driver.StmtQueryContext               = (*SQLiteStmt)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*SQLiteRows)(nil)
	_ driver.RowsColumnTypeNullable         = (*SQLiteRows)(nil)
	_ driver.RowsColumnTypeScanType         = (*SQLiteRows)(nil)
	_ driver.Tx                             = (*SQLiteTx)(nil)
)
