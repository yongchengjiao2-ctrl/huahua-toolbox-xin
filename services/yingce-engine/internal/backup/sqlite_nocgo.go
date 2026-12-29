//go:build ignore

// 花花画布：上游在无 CGO 构建时用此桩代码关闭 SQLite 在线备份；纯 Go 替身已提供在线备份，本文件不再参与构建。

package backup

import (
	"context"
	"database/sql"
	"errors"
)

func sqliteCapability(context.Context, *sql.DB) error {
	return errors.New("当前构建未启用 CGO，无法使用 SQLite 在线备份；请使用官方后端镜像")
}

func snapshotSQLite(ctx context.Context, source *sql.DB, _ string, _ int64) error {
	return sqliteCapability(ctx, source)
}
