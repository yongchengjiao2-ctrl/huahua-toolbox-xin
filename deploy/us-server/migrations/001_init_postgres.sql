-- =============================================================================
-- 花花工具箱 6.0 · PostgreSQL 16 生产建表迁移脚本 (001_init_postgres.sql)
-- 覆盖 9 张核心表、全部唯一索引、外键约束与防盗绑约束
-- =============================================================================

BEGIN;

-- 1. 用户主表（自由注册 + 手机号唯一 + PBKDF2 密码哈希）
CREATE TABLE IF NOT EXISTS users (
    id                   VARCHAR(64)  PRIMARY KEY,
    username             VARCHAR(64)  NOT NULL,
    display_name         VARCHAR(128) NOT NULL,
    phone                VARCHAR(32),
    phone_verified       BOOLEAN      NOT NULL DEFAULT FALSE,
    avatar_url           TEXT         NOT NULL DEFAULT '',
    password_hash        VARCHAR(128) NOT NULL DEFAULT '',
    password_salt        VARCHAR(64)  NOT NULL DEFAULT '',
    password_iterations  INTEGER      NOT NULL DEFAULT 100000,
    role                 VARCHAR(16)  NOT NULL DEFAULT 'member' CHECK (role IN ('member', 'admin')),
    status               VARCHAR(16)  NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled', 'revoked')),
    token_version        BIGINT       NOT NULL DEFAULT 1,
    registered_via       VARCHAR(32)  NOT NULL DEFAULT 'free_register',
    wechat_bound         BOOLEAN      NOT NULL DEFAULT FALSE,
    wechat_nickname      VARCHAR(128) NOT NULL DEFAULT '',
    last_machine_id      VARCHAR(64)  NOT NULL DEFAULT '',
    last_login_ip        VARCHAR(64)  NOT NULL DEFAULT '',
    last_login_at        TIMESTAMPTZ,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_users_username_lower ON users (LOWER(username));
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_phone ON users (phone) WHERE phone IS NOT NULL AND phone <> '';
CREATE INDEX IF NOT EXISTS idx_users_status ON users (status);
CREATE INDEX IF NOT EXISTS idx_users_created_at ON users (created_at DESC);

-- 2. 第三方 OAuth 绑定表（微信 OpenID / UnionID 唯一 + 同账号仅绑一个微信防盗绑）
CREATE TABLE IF NOT EXISTS user_oauth_bindings (
    id          VARCHAR(64)  PRIMARY KEY,
    user_id     VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider    VARCHAR(32)  NOT NULL DEFAULT 'wechat_open',
    open_id     VARCHAR(128) NOT NULL,
    union_id    VARCHAR(128),
    nickname    VARCHAR(128) NOT NULL DEFAULT '',
    avatar_url  TEXT         NOT NULL DEFAULT '',
    bound_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_openid  ON user_oauth_bindings (provider, open_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_unionid ON user_oauth_bindings (provider, union_id) WHERE union_id IS NOT NULL AND union_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_user    ON user_oauth_bindings (provider, user_id);

-- 3. 短信验证码表（HMAC 哈希存储 + 60s 冷却 + 每日限流 + 5次错误自动作废）
CREATE TABLE IF NOT EXISTS sms_verification_codes (
    id           VARCHAR(64) PRIMARY KEY,
    phone        VARCHAR(32) NOT NULL,
    scene        VARCHAR(24) NOT NULL CHECK (scene IN ('register', 'bind_phone', 'login')),
    code_hash    VARCHAR(128) NOT NULL,
    salt         VARCHAR(64)  NOT NULL,
    client_ip    VARCHAR(64)  NOT NULL DEFAULT '',
    attempts     INTEGER      NOT NULL DEFAULT 0,
    max_attempts INTEGER      NOT NULL DEFAULT 5,
    used         BOOLEAN      NOT NULL DEFAULT FALSE,
    invalidated  BOOLEAN      NOT NULL DEFAULT FALSE,
    expires_at   TIMESTAMPTZ  NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sms_phone_scene_created ON sms_verification_codes (phone, scene, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sms_ip_created          ON sms_verification_codes (client_ip, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sms_expires_at          ON sms_verification_codes (expires_at);

-- 4. 微信扫码登录会话表（pending -> scanned -> need_bind_phone -> authenticated / expired）
CREATE TABLE IF NOT EXISTS wechat_qr_sessions (
    state                 VARCHAR(128) PRIMARY KEY,
    status                VARCHAR(24)  NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'scanned', 'need_bind_phone', 'authenticated', 'expired')),
    mode                  VARCHAR(16)  NOT NULL DEFAULT 'official' CHECK (mode IN ('official', 'dev_mock')),
    authorize_url         TEXT         NOT NULL DEFAULT '',
    open_id               VARCHAR(128) NOT NULL DEFAULT '',
    union_id              VARCHAR(128) NOT NULL DEFAULT '',
    nickname              VARCHAR(128) NOT NULL DEFAULT '',
    avatar_url            TEXT         NOT NULL DEFAULT '',
    bind_token            VARCHAR(128),
    bind_token_used       BOOLEAN      NOT NULL DEFAULT FALSE,
    bind_token_expires_at TIMESTAMPTZ,
    user_id               VARCHAR(64)  NOT NULL DEFAULT '',
    access_token          TEXT         NOT NULL DEFAULT '',
    client_channel        VARCHAR(24)  NOT NULL DEFAULT 'web',
    machine_id            VARCHAR(64)  NOT NULL DEFAULT '',
    expires_at            TIMESTAMPTZ  NOT NULL,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_wechat_sessions_bind_token ON wechat_qr_sessions (bind_token) WHERE bind_token IS NOT NULL AND bind_token <> '';
CREATE INDEX IF NOT EXISTS idx_wechat_sessions_status_exp ON wechat_qr_sessions (status, expires_at);

-- 5. 设备机器码主表（一机一码 + 每机免费试用高水位计数）
CREATE TABLE IF NOT EXISTS machines (
    machine_id         VARCHAR(64)  PRIMARY KEY,
    fingerprint_hash   VARCHAR(128) NOT NULL DEFAULT '',
    device_label       VARCHAR(128) NOT NULL DEFAULT '',
    os_info            VARCHAR(128) NOT NULL DEFAULT '',
    app_version        VARCHAR(32)  NOT NULL DEFAULT '',
    free_total         INTEGER      NOT NULL DEFAULT 3,
    free_used          INTEGER      NOT NULL DEFAULT 0,
    custom_quota       BOOLEAN      NOT NULL DEFAULT FALSE,
    status             VARCHAR(16)  NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen')),
    bound_license_code VARCHAR(64)  NOT NULL DEFAULT '',
    bound_user_id      VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    bound_at           TIMESTAMPTZ,
    last_ip            VARCHAR(64)  NOT NULL DEFAULT '',
    first_seen_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    last_seen_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_machines_bound_user ON machines (bound_user_id);
CREATE INDEX IF NOT EXISTS idx_machines_status     ON machines (status);

-- 6. 一机一码授权激活码表（非空 bound_machine_id 全局唯一确保严格 1:1 绑定）
CREATE TABLE IF NOT EXISTS license_codes (
    code              VARCHAR(64)  PRIMARY KEY,
    plan_type         VARCHAR(32)  NOT NULL,
    duration_days     INTEGER      NOT NULL DEFAULT 0,
    grant_uses        INTEGER      NOT NULL DEFAULT 0,
    remaining_uses    INTEGER      NOT NULL DEFAULT 0,
    used_uses         INTEGER      NOT NULL DEFAULT 0,
    grant_points      BIGINT       NOT NULL DEFAULT 0,
    grant_tier        VARCHAR(32)  NOT NULL DEFAULT '',
    bound_machine_id  VARCHAR(64)  REFERENCES machines(machine_id) ON DELETE SET NULL,
    bound_user_id     VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    unbind_count      INTEGER      NOT NULL DEFAULT 0,
    max_unbinds       INTEGER      NOT NULL DEFAULT 3,
    revoked           BOOLEAN      NOT NULL DEFAULT FALSE,
    benefits_granted  BOOLEAN      NOT NULL DEFAULT FALSE,
    note              TEXT         NOT NULL DEFAULT '',
    activated_at      TIMESTAMPTZ,
    expires_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_license_bound_machine ON license_codes (bound_machine_id) WHERE bound_machine_id IS NOT NULL AND bound_machine_id <> '';
CREATE INDEX IF NOT EXISTS idx_license_bound_user ON license_codes (bound_user_id);

-- 7. 网页端 + App 端双端统一支付订单表
CREATE TABLE IF NOT EXISTS payment_orders (
    id                      VARCHAR(64)  PRIMARY KEY,
    merchant_order_no       VARCHAR(64)  NOT NULL,
    user_id                 VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    product_id              VARCHAR(64)  NOT NULL,
    product_name            VARCHAR(128) NOT NULL,
    provider                VARCHAR(32)  NOT NULL,
    provider_config_version BIGINT       NOT NULL DEFAULT 0,
    checkout_mode           VARCHAR(24)  NOT NULL DEFAULT 'qr_code',
    client_channel          VARCHAR(24)  NOT NULL DEFAULT 'web' CHECK (client_channel IN ('web', 'desktop_app')),
    machine_id              VARCHAR(64)  NOT NULL DEFAULT '',
    amount_fen              BIGINT       NOT NULL CHECK (amount_fen >= 0),
    grant_micros            BIGINT       NOT NULL DEFAULT 0,
    plan_id                 VARCHAR(32)  NOT NULL DEFAULT '',
    status                  VARCHAR(24)  NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'credited', 'closed', 'create_failed')),
    pay_url                 TEXT         NOT NULL DEFAULT '',
    qr_code_url             TEXT         NOT NULL DEFAULT '',
    provider_trade_no       VARCHAR(128) NOT NULL DEFAULT '',
    last_error              TEXT         NOT NULL DEFAULT '',
    expires_at              TIMESTAMPTZ,
    credited_at             TIMESTAMPTZ,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_orders_merchant_no ON payment_orders (merchant_order_no);
CREATE INDEX IF NOT EXISTS idx_payment_orders_user_created      ON payment_orders (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_orders_channel_status    ON payment_orders (client_channel, status);

-- 8. 积分钱包流水账本表（与 membership.LedgerEntry 对齐，支持微积分无损记账）
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id                    VARCHAR(64)  PRIMARY KEY,
    user_id               VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    entry_type            VARCHAR(24)  NOT NULL,
    delta_micros          BIGINT       NOT NULL,
    sub_after_micros      BIGINT       NOT NULL DEFAULT 0,
    topup_after_micros    BIGINT       NOT NULL DEFAULT 0,
    reserved_after_micros BIGINT       NOT NULL DEFAULT 0,
    scene                 VARCHAR(64)  NOT NULL DEFAULT '',
    reference_id          VARCHAR(128) NOT NULL DEFAULT '',
    note                  TEXT         NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_wallet_ledger_user_created ON wallet_ledger (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wallet_ledger_ref          ON wallet_ledger (reference_id);

-- 9. 建站配置表（站点名称、公告、安装包下载地址、注册开关等）
CREATE TABLE IF NOT EXISTS site_config (
    config_key  VARCHAR(64) PRIMARY KEY,
    config_json JSONB       NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO site_config (config_key, config_json, updated_at)
VALUES (
    'portal_default',
    '{"siteName":"花花工具箱 6.0 · 云端创作者门户","subtitle":"自由注册 · 微信扫码绑手机 · 网页与客户端统一收银台 · 美国节点高速测试","announcement":"美服测试节点已就绪（HTTP/3 QUIC + 自动 HTTPS）。支持自由注册、微信扫码绑定手机号、网页/App双端同步充值。","downloadWinUrl":"/downloads/HuahuaToolbox-6.0-Windows-x64.exe","downloadMacUrl":"/downloads/HuahuaToolbox-6.0-macOS-arm64.dmg","supportContact":"support@huahua-toolbox.example","regionTag":"US-West Testnet","allowFreeRegister":true,"requireWeChatPhoneBind":true}'::jsonb,
    NOW()
)
ON CONFLICT (config_key) DO NOTHING;

COMMIT;
