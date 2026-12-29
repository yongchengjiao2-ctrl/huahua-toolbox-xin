package sqlite3

import (
	"errors"
	"fmt"
	"reflect"

	"modernc.org/libc"
	lib "modernc.org/sqlite/lib"
)

// SQLiteBackup 与 mattn 同名，对应 SQLite 的 sqlite3_backup 在线备份对象。
type SQLiteBackup struct {
	tls *libc.TLS
	b   uintptr
}

// rawHandle 取出 modernc 连接内部的 sqlite3* 句柄和它绑定的 TLS。
// modernc 没有导出 "在两个已打开连接之间备份" 的接口（只有按 URI 新开目标连接的 NewBackup），
// 而上游代码需要 mattn 的语义（目标是调用方已打开的连接、可查询 PageCount/Remaining），
// 所以这里按 modernc v1.34.5 的结构读取字段 db/tls。字段不存在时返回错误，不会崩溃；
// 升级 modernc 版本时由 backup_test.go 兜底发现。
func rawHandle(c *SQLiteConn) (*libc.TLS, uintptr, error) {
	if c == nil || c.inner == nil {
		return nil, 0, errors.New("sqlite3: 连接为空")
	}
	v := reflect.ValueOf(c.inner)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil, 0, fmt.Errorf("sqlite3: 不认识的底层连接类型 %T", c.inner)
	}
	v = v.Elem()
	dbField, tlsField := v.FieldByName("db"), v.FieldByName("tls")
	if !dbField.IsValid() || dbField.Kind() != reflect.Uintptr ||
		!tlsField.IsValid() || tlsField.Type() != reflect.TypeOf((*libc.TLS)(nil)) {
		return nil, 0, fmt.Errorf("sqlite3: 底层连接 %T 结构与预期不符，无法在线备份", c.inner)
	}
	db := uintptr(dbField.Uint())
	tls := (*libc.TLS)(tlsField.UnsafePointer())
	if db == 0 || tls == nil {
		return nil, 0, errors.New("sqlite3: 连接已关闭")
	}
	return tls, db, nil
}

// Backup 与 mattn 的签名一致：在目标连接 destConn 上调用，把 srcConn 的 src 库备份到本连接的 dest 库。
func (destConn *SQLiteConn) Backup(dest string, srcConn *SQLiteConn, src string) (*SQLiteBackup, error) {
	_, destDB, err := rawHandle(destConn)
	if err != nil {
		return nil, err
	}
	tls, srcDB, err := rawHandle(srcConn)
	if err != nil {
		return nil, err
	}
	destName, err := libc.CString(dest)
	if err != nil {
		return nil, err
	}
	defer libc.Xfree(tls, destName)
	srcName, err := libc.CString(src)
	if err != nil {
		return nil, err
	}
	defer libc.Xfree(tls, srcName)

	b := lib.Xsqlite3_backup_init(tls, destDB, destName, srcDB, srcName)
	if b == 0 {
		code := lib.Xsqlite3_extended_errcode(tls, destDB)
		msg := libc.GoString(lib.Xsqlite3_errmsg(tls, destDB))
		return nil, fmt.Errorf("sqlite3: backup init 失败: %s (%d)", msg, code)
	}
	return &SQLiteBackup{tls: tls, b: b}, nil
}

// Step 与 mattn 语义一致：全部复制完返回 true；遇到 SQLITE_BUSY/SQLITE_LOCKED 返回 (false, nil) 让调用方稍后重试。
func (b *SQLiteBackup) Step(p int) (bool, error) {
	if b.b == 0 {
		return false, errors.New("sqlite3: backup 已结束")
	}
	ret := lib.Xsqlite3_backup_step(b.tls, b.b, int32(p))
	switch ret {
	case lib.SQLITE_DONE:
		return true, nil
	case lib.SQLITE_OK, lib.SQLITE_BUSY, lib.SQLITE_LOCKED:
		return false, nil
	default:
		return false, fmt.Errorf("sqlite3: backup step 失败: %s (%d)", libc.GoString(lib.Xsqlite3_errstr(b.tls, ret)), ret)
	}
}

// Remaining 返回还没复制的页数。
func (b *SQLiteBackup) Remaining() int {
	if b.b == 0 {
		return 0
	}
	return int(lib.Xsqlite3_backup_remaining(b.tls, b.b))
}

// PageCount 返回源库总页数。
func (b *SQLiteBackup) PageCount() int {
	if b.b == 0 {
		return 0
	}
	return int(lib.Xsqlite3_backup_pagecount(b.tls, b.b))
}

// Finish 释放备份对象。
func (b *SQLiteBackup) Finish() error { return b.Close() }

// Close 释放备份对象，可重复调用。
func (b *SQLiteBackup) Close() error {
	if b.b == 0 {
		return nil
	}
	ret := lib.Xsqlite3_backup_finish(b.tls, b.b)
	b.b = 0
	if ret != lib.SQLITE_OK {
		return fmt.Errorf("sqlite3: backup finish 失败: %s (%d)", libc.GoString(lib.Xsqlite3_errstr(b.tls, ret)), ret)
	}
	return nil
}
