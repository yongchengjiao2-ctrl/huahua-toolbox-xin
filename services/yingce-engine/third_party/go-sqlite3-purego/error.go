package sqlite3

import (
	"errors"
	"syscall"

	modernc "modernc.org/sqlite"
)

// ErrNo / ErrNoExtended / Error 与 mattn 同名同字段。
// gorm.io/driver/sqlite 的 Translate 把错误 JSON 序列化后读取 Code / ExtendedCode 字段，
// 用来识别唯一键冲突（ErrDuplicatedKey）和外键冲突；所以错误必须是这个形状。
type ErrNo int
type ErrNoExtended int

type Error struct {
	Code         ErrNo
	ExtendedCode ErrNoExtended
	SystemErrno  syscall.Errno
	err          string
	cause        error
}

// Error 返回 modernc 的原始错误文本（如 "constraint failed: UNIQUE constraint failed: t.id (2067)"、
// "database is locked (5) (SQLITE_BUSY)"），上游代码按 "database is locked" 子串判断的逻辑照常生效。
func (e Error) Error() string { return e.err }

// Unwrap 返回 modernc 的 *sqlite.Error。
func (e Error) Unwrap() error { return e.cause }

// 常用错误码（与 SQLite / mattn 相同）。
const (
	ErrError      = ErrNo(1)
	ErrBusy       = ErrNo(5)
	ErrLocked     = ErrNo(6)
	ErrReadonly   = ErrNo(8)
	ErrConstraint = ErrNo(19)
)

const (
	ErrConstraintForeignKey = ErrNoExtended(787)
	ErrConstraintPrimaryKey = ErrNoExtended(1555)
	ErrConstraintTrigger    = ErrNoExtended(1811)
	ErrConstraintUnique     = ErrNoExtended(2067)
)

func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	var me *modernc.Error
	if !errors.As(err, &me) {
		return err
	}
	code := me.Code()
	return Error{Code: ErrNo(code & 0xff), ExtendedCode: ErrNoExtended(code), err: err.Error(), cause: err}
}
