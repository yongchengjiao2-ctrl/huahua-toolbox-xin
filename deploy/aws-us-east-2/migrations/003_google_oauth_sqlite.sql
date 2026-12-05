-- =============================================================================
-- 花花工具箱 6.0 · SQLite 3 Google 邮箱一键登录 & OAuth 加密配置增量迁移 (003_google_oauth_sqlite.sql)
-- 前置依赖：001_init_sqlite.sql, 002_fusion_sqlite.sql
-- =============================================================================

BEGIN TRANSACTION;

ALTER TABLE users ADD COLUMN email          TEXT;
ALTER TABLE users ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN google_bound   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN google_email   TEXT    NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS uq_users_email_lower
    ON users (LOWER(email))
    WHERE email IS NOT NULL AND email <> '';

ALTER TABLE wechat_qr_sessions ADD COLUMN return_to TEXT NOT NULL DEFAULT '/portal';

CREATE TABLE IF NOT EXISTS oauth_provider_settings (
    provider      TEXT PRIMARY KEY,
    enabled       INTEGER NOT NULL DEFAULT 0,
    config_cipher TEXT    NOT NULL DEFAULT '',
    updated_by    TEXT    NOT NULL DEFAULT '',
    updated_at    TEXT    NOT NULL DEFAULT (datetime('now'))
);

COMMIT;
