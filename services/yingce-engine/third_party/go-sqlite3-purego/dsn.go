package sqlite3

import (
	"fmt"
	"net/url"
	"strings"
)

// mattn/go-sqlite3 的 DSN 参数 → SQLite PRAGMA 名。
// mattn 在打开连接后逐条执行 PRAGMA；modernc 用 `_pragma=name(value)` 表达同样的事。
var mattnPragmaParams = map[string]string{
	"_auto_vacuum":              "auto_vacuum",
	"_vacuum":                   "auto_vacuum",
	"_busy_timeout":             "busy_timeout",
	"_timeout":                  "busy_timeout",
	"_case_sensitive_like":      "case_sensitive_like",
	"_cslike":                   "case_sensitive_like",
	"_defer_foreign_keys":       "defer_foreign_keys",
	"_defer_fk":                 "defer_foreign_keys",
	"_foreign_keys":             "foreign_keys",
	"_fk":                       "foreign_keys",
	"_ignore_check_constraints": "ignore_check_constraints",
	"_journal_mode":             "journal_mode",
	"_journal":                  "journal_mode",
	"_locking_mode":             "locking_mode",
	"_locking":                  "locking_mode",
	"_query_only":               "query_only",
	"_recursive_triggers":       "recursive_triggers",
	"_rt":                       "recursive_triggers",
	"_secure_delete":            "secure_delete",
	"_synchronous":              "synchronous",
	"_sync":                     "synchronous",
	"_writable_schema":          "writable_schema",
	"_cache_size":               "cache_size",
}

// mattn 认识、但 modernc 没有对应能力的参数：丢弃（与 mattn 未开启相应编译选项时一致）。
var mattnDroppedParams = map[string]bool{
	"_loc":            true, // 读出时间的时区；读出的时间仍按 UTC/原偏移返回
	"_mutex":          true, // modernc 固定用 FULLMUTEX，与 mattn 默认一致
	"_auth":           true,
	"_auth_user":      true,
	"_auth_pass":      true,
	"_auth_crypt":     true,
	"_auth_salt":      true,
	"_cache_shared":   true,
	"_load_extension": true,
}

// mattn 的默认 busy_timeout 是 5000 毫秒（modernc 默认 0），这里保持 mattn 的行为。
const mattnDefaultBusyTimeout = "5000"

// translateDSN 把 mattn 风格的 DSN 改写成 modernc 能理解的形式，语义保持一致：
//   - `_busy_timeout`/`_journal_mode`/`_foreign_keys`/`_synchronous` 等 → `_pragma=name(value)`；
//   - 没有给 busy_timeout 时补 mattn 的默认值 5000；
//   - 时间写入格式与 mattn 一致（`_time_format=sqlite`，即 "2006-01-02 15:04:05.999999999-07:00"）；
//   - `mode`、`cache`、`vfs`、`immutable` 等 SQLite 自身的 URI 参数原样保留；
//   - 已经是 modernc 写法的 `_pragma`、`_time_format`、`_txlock` 原样保留。
func translateDSN(dsn string) (string, error) {
	base, rawQuery := dsn, ""
	if pos := strings.IndexRune(dsn, '?'); pos >= 0 {
		base, rawQuery = dsn[:pos], dsn[pos+1:]
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", fmt.Errorf("sqlite3: 无法解析 DSN 参数: %w", err)
	}

	out := url.Values{}
	pragmas := map[string]string{}
	for key, values := range query {
		if len(values) == 0 {
			continue
		}
		if pragma, ok := mattnPragmaParams[key]; ok {
			value := strings.TrimSpace(values[len(values)-1])
			if !safePragmaValue(value) {
				return "", fmt.Errorf("sqlite3: 参数 %s 的取值不合法: %q", key, value)
			}
			pragmas[pragma] = value
			continue
		}
		if mattnDroppedParams[key] {
			continue
		}
		out[key] = append([]string(nil), values...)
	}
	if _, ok := pragmas["busy_timeout"]; !ok && !hasPragma(out["_pragma"], "busy_timeout") {
		pragmas["busy_timeout"] = mattnDefaultBusyTimeout
	}
	for name, value := range pragmas {
		out.Add("_pragma", name+"("+value+")")
	}
	if out.Get("_time_format") == "" {
		out.Set("_time_format", "sqlite")
	}
	return base + "?" + out.Encode(), nil
}

func hasPragma(values []string, name string) bool {
	for _, v := range values {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), name) {
			return true
		}
	}
	return false
}

// PRAGMA 取值只允许字母、数字、下划线和负号，防止拼接出额外语句。
func safePragmaValue(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}
