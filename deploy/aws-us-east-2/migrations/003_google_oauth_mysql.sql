-- =============================================================================
-- 花花工具箱 6.0 · MySQL 8.0 Google 邮箱一键登录 & OAuth 加密配置增量迁移 (003_google_oauth_mysql.sql)
-- 前置依赖：001_init_mysql.sql, 002_fusion_mysql.sql
-- =============================================================================

ALTER TABLE users
    ADD COLUMN email          VARCHAR(192) NULL,
    ADD COLUMN email_verified TINYINT(1)   NOT NULL DEFAULT 0,
    ADD COLUMN google_bound   TINYINT(1)   NOT NULL DEFAULT 0,
    ADD COLUMN google_email   VARCHAR(192) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX uq_users_email ON users (email);

ALTER TABLE wechat_qr_sessions
    ADD COLUMN return_to VARCHAR(128) NOT NULL DEFAULT '/portal';

CREATE TABLE IF NOT EXISTS oauth_provider_settings (
    provider      VARCHAR(32)  PRIMARY KEY,
    enabled       TINYINT(1)   NOT NULL DEFAULT 0,
    config_cipher MEDIUMTEXT   NULL,
    updated_by    VARCHAR(64)  NOT NULL DEFAULT '',
    updated_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
