# go-sqlite3-purego（花花画布）

`github.com/mattn/go-sqlite3` 的**纯 Go 兼容替身**，让 yingce-engine（上游 backend）可以用 `CGO_ENABLED=0`
交叉编译出 Linux / Windows 二进制。底层是 `modernc.org/sqlite`（上游 go.mod 里本来就有的依赖，同一版本 v1.34.5）。

## 怎么接进来的

只有一处：`services/yingce-engine/go.mod` 末尾

```
replace github.com/mattn/go-sqlite3 => ./third_party/go-sqlite3-purego
```

上游业务代码、`gorm.io/driver/sqlite`、上游的 186 个 sqlite 单测都**不用改**：它们照旧
`import "github.com/mattn/go-sqlite3"` / `gorm.io/driver/sqlite`，用名为 `"sqlite3"` 的驱动。
另外只改了上游两行构建标签（`internal/backup/sqlite.go` 去掉 `//go:build cgo`，`sqlite_nocgo.go` 改为 `//go:build ignore`），
因为在线备份现在不需要 CGO 了。

## 与 mattn 对齐的行为（都有单测 `sqlite3_test.go`）

| 方面 | 做法 |
| --- | --- |
| DSN 参数 | `_busy_timeout/_timeout`、`_journal_mode/_journal`、`_foreign_keys/_fk`、`_synchronous/_sync`、`_txlock`、`_auto_vacuum` 等改写成 modernc 的 `_pragma=name(value)`；`mode/cache/vfs` 等 SQLite URI 参数原样保留 |
| 默认 busy_timeout | 5000 ms（mattn 默认值；modernc 默认 0） |
| 时间写入 | `2006-01-02 15:04:05.999999999-07:00`（mattn 格式，`_time_format=sqlite`） |
| 时间读出 | DATE/DATETIME/TIMESTAMP 列：文本按 mattn 格式表解析，整数按秒/毫秒时间戳转 UTC，解析失败返回零值时间 |
| BOOLEAN 列 | 整数转 `bool` |
| 列类型元数据 | 只实现 mattn 实现的 `DatabaseTypeName / Nullable(恒为 true,true) / ScanType(mattn 规则)`；**不实现** `Length / DecimalSize`——否则 gorm AutoMigrate 会误判列变化而重建表（会丢触发器） |
| 错误 | 返回 mattn 形状的 `sqlite3.Error{Code, ExtendedCode}`，gorm 的 `Translate` 能识别唯一键/外键冲突；`Error()` 文本保留 modernc 原文（含 "database is locked" 等子串） |
| 在线备份 | `(*SQLiteConn).Backup(dest, src, srcName)` 与 `SQLiteBackup.Step/Remaining/PageCount/Finish/Close`，直接调用 SQLite 的 backup API，语义同 mattn（BUSY/LOCKED 时 `Step` 返回 `(false, nil)`） |

## 已知差异

- `ColumnTypeDatabaseTypeName` 返回大写（modernc 的行为），mattn 原样返回声明写法；gorm 比较时统一转小写，不影响。
- 空 BLOB 读出为 `nil`（mattn 为 `[]byte{}`）。
- 不支持 mattn 的 `_loc`、`_auth*`、扩展加载、自定义函数注册 API（上游没有使用）。
- 在线备份通过反射读取 modernc 连接的内部字段 `db`/`tls`（modernc 没有导出"两个已打开连接之间备份"的接口）。
  升级 modernc 版本后先跑 `go test ./...`（本目录），`TestBackupBetweenOpenConnections` 会发现结构变化。

## 测试

```
cd services/yingce-engine/third_party/go-sqlite3-purego && go test ./...
```
