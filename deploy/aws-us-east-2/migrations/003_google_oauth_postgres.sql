-- =============================================================================
-- 花花工具箱 6.0 · PostgreSQL 16 Google 邮箱一键登录 & OAuth 加密配置增量迁移 (003_google_oauth_postgres.sql)
-- 前置依赖：001_init_postgres.sql, 002_fusion_postgres.sql
-- =============================================================================

BEGIN;

-- 1. 扩展 users 表支持 Google 邮箱与第三方登录状态
ALTER TABLE users ADD COLUMN IF NOT EXISTS email          VARCHAR(192);
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN      NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS google_bound   BOOLEAN      NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS google_email   VARCHAR(192) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS uq_users_email_lower
    ON users (LOWER(email))
    WHERE email IS NOT NULL AND email <> '';

-- 2. 扩展 wechat_qr_sessions 支持自定义返回路径（/website/ 或 /portal）
ALTER TABLE wechat_qr_sessions ADD COLUMN IF NOT EXISTS return_to VARCHAR(128) NOT NULL DEFAULT '/portal';

-- 3. 第三方登录加密配置表（微信开放平台 & Google OAuth 2.0，密文经 AES-256-GCM 加密）
CREATE TABLE IF NOT EXISTS oauth_provider_settings (
    provider      VARCHAR(32)  PRIMARY KEY,
    enabled       BOOLEAN      NOT NULL DEFAULT FALSE,
    config_cipher TEXT         NOT NULL DEFAULT '',
    updated_by    VARCHAR(64)  NOT NULL DEFAULT '',
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMIT;
