-- =============================================================================
-- 花花工具箱 6.0 · SQLite 3 轻量建表迁移脚本 (001_init_sqlite.sql)
-- 覆盖 9 张核心表、全部唯一索引与外键约束
-- =============================================================================

PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;

BEGIN TRANSACTION;

-- 1. 用户主表
CREATE TABLE IF NOT EXISTS users (
    id                   TEXT    PRIMARY KEY,
    username             TEXT    NOT NULL,
    display_name         TEXT    NOT NULL,
    phone                TEXT,
    phone_verified       INTEGER NOT NULL DEFAULT 0,
    avatar_url           TEXT    NOT NULL DEFAULT '',
    password_hash        TEXT    NOT NULL DEFAULT '',
    password_salt        TEXT    NOT NULL DEFAULT '',
    password_iterations  INTEGER NOT NULL DEFAULT 100000,
    role                 TEXT    NOT NULL DEFAULT 'member' CHECK (role IN ('member', 'admin')),
    status               TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled', 'revoked')),
    token_version        INTEGER NOT NULL DEFAULT 1,
    registered_via       TEXT    NOT NULL DEFAULT 'free_register',
    wechat_bound         INTEGER NOT NULL DEFAULT 0,
    wechat_nickname      TEXT    NOT NULL DEFAULT '',
    last_machine_id      TEXT    NOT NULL DEFAULT '',
    last_login_ip        TEXT    NOT NULL DEFAULT '',
    last_login_at        TEXT,
    created_at           TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at           TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_users_username_lower ON users (LOWER(username));
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_phone          ON users (phone) WHERE phone IS NOT NULL AND phone <> '';
CREATE INDEX IF NOT EXISTS idx_users_status               ON users (status);

-- 2. 第三方 OAuth 绑定表
CREATE TABLE IF NOT EXISTS user_oauth_bindings (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider    TEXT NOT NULL DEFAULT 'wechat_open',
    open_id     TEXT NOT NULL,
    union_id    TEXT,
    nickname    TEXT NOT NULL DEFAULT '',
    avatar_url  TEXT NOT NULL DEFAULT '',
    bound_at    TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_openid  ON user_oauth_bindings (provider, open_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_unionid ON user_oauth_bindings (provider, union_id) WHERE union_id IS NOT NULL AND union_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS uq_oauth_provider_user    ON user_oauth_bindings (provider, user_id);

-- 3. 短信验证码表
CREATE TABLE IF NOT EXISTS sms_verification_codes (
    id           TEXT    PRIMARY KEY,
    phone        TEXT    NOT NULL,
    scene        TEXT    NOT NULL CHECK (scene IN ('register', 'bind_phone', 'login')),
    code_hash    TEXT    NOT NULL,
    salt         TEXT    NOT NULL,
    client_ip    TEXT    NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5,
    used         INTEGER NOT NULL DEFAULT 0,
    invalidated  INTEGER NOT NULL DEFAULT 0,
    expires_at   TEXT    NOT NULL,
    created_at   TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_sms_phone_scene_created ON sms_verification_codes (phone, scene, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sms_ip_created          ON sms_verification_codes (client_ip, created_at DESC);

-- 4. 微信扫码登录会话表
CREATE TABLE IF NOT EXISTS wechat_qr_sessions (
    state                 TEXT    PRIMARY KEY,
    status                TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'scanned', 'need_bind_phone', 'authenticated', 'expired')),
    mode                  TEXT    NOT NULL DEFAULT 'official' CHECK (mode IN ('official', 'dev_mock')),
    authorize_url         TEXT    NOT NULL DEFAULT '',
    open_id               TEXT    NOT NULL DEFAULT '',
    union_id              TEXT    NOT NULL DEFAULT '',
    nickname              TEXT    NOT NULL DEFAULT '',
    avatar_url            TEXT    NOT NULL DEFAULT '',
    bind_token            TEXT,
    bind_token_used       INTEGER NOT NULL DEFAULT 0,
    bind_token_expires_at TEXT,
    user_id               TEXT    NOT NULL DEFAULT '',
    access_token          TEXT    NOT NULL DEFAULT '',
    client_channel        TEXT    NOT NULL DEFAULT 'web',
    machine_id            TEXT    NOT NULL DEFAULT '',
    expires_at            TEXT    NOT NULL,
    created_at            TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at            TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_wechat_sessions_bind_token ON wechat_qr_sessions (bind_token) WHERE bind_token IS NOT NULL AND bind_token <> '';
CREATE INDEX IF NOT EXISTS idx_wechat_sessions_status_exp       ON wechat_qr_sessions (status, expires_at);

-- 5. 设备机器码主表
CREATE TABLE IF NOT EXISTS machines (
    machine_id         TEXT    PRIMARY KEY,
    fingerprint_hash   TEXT    NOT NULL DEFAULT '',
    device_label       TEXT    NOT NULL DEFAULT '',
    os_info            TEXT    NOT NULL DEFAULT '',
    app_version        TEXT    NOT NULL DEFAULT '',
    free_total         INTEGER NOT NULL DEFAULT 3,
    free_used          INTEGER NOT NULL DEFAULT 0,
    custom_quota       INTEGER NOT NULL DEFAULT 0,
    status             TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen')),
    bound_license_code TEXT    NOT NULL DEFAULT '',
    bound_user_id      TEXT    REFERENCES users(id) ON DELETE SET NULL,
    bound_at           TEXT,
    last_ip            TEXT    NOT NULL DEFAULT '',
    first_seen_at      TEXT    NOT NULL DEFAULT (datetime('now')),
    last_seen_at       TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_machines_bound_user ON machines (bound_user_id);

-- 6. 一机一码授权激活码表
CREATE TABLE IF NOT EXISTS license_codes (
    code              TEXT    PRIMARY KEY,
    plan_type         TEXT    NOT NULL,
    duration_days     INTEGER NOT NULL DEFAULT 0,
    grant_uses        INTEGER NOT NULL DEFAULT 0,
    remaining_uses    INTEGER NOT NULL DEFAULT 0,
    used_uses         INTEGER NOT NULL DEFAULT 0,
    grant_points      INTEGER NOT NULL DEFAULT 0,
    grant_tier        TEXT    NOT NULL DEFAULT '',
    bound_machine_id  TEXT    REFERENCES machines(machine_id) ON DELETE SET NULL,
    bound_user_id     TEXT    REFERENCES users(id) ON DELETE SET NULL,
    unbind_count      INTEGER NOT NULL DEFAULT 0,
    max_unbinds       INTEGER NOT NULL DEFAULT 3,
    revoked           INTEGER NOT NULL DEFAULT 0,
    benefits_granted  INTEGER NOT NULL DEFAULT 0,
    note              TEXT    NOT NULL DEFAULT '',
    activated_at      TEXT,
    expires_at        TEXT,
    created_at        TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at        TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_license_bound_machine ON license_codes (bound_machine_id) WHERE bound_machine_id IS NOT NULL AND bound_machine_id <> '';
CREATE INDEX IF NOT EXISTS idx_license_bound_user          ON license_codes (bound_user_id);

-- 7. 网页端 + App 端双端统一支付订单表
CREATE TABLE IF NOT EXISTS payment_orders (
    id                      TEXT    PRIMARY KEY,
    merchant_order_no       TEXT    NOT NULL,
    user_id                 TEXT    NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    product_id              TEXT    NOT NULL,
    product_name            TEXT    NOT NULL,
    provider                TEXT    NOT NULL,
    provider_config_version INTEGER NOT NULL DEFAULT 0,
    checkout_mode           TEXT    NOT NULL DEFAULT 'qr_code',
    client_channel          TEXT    NOT NULL DEFAULT 'web' CHECK (client_channel IN ('web', 'desktop_app')),
    machine_id              TEXT    NOT NULL DEFAULT '',
    amount_fen              INTEGER NOT NULL CHECK (amount_fen >= 0),
    grant_micros            INTEGER NOT NULL DEFAULT 0,
    plan_id                 TEXT    NOT NULL DEFAULT '',
    status                  TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'credited', 'closed', 'create_failed')),
    pay_url                 TEXT    NOT NULL DEFAULT '',
    qr_code_url             TEXT    NOT NULL DEFAULT '',
    provider_trade_no       TEXT    NOT NULL DEFAULT '',
    last_error              TEXT    NOT NULL DEFAULT '',
    expires_at              TEXT,
    credited_at             TEXT,
    created_at              TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at              TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_orders_merchant_no ON payment_orders (merchant_order_no);
CREATE INDEX IF NOT EXISTS idx_payment_orders_user_created      ON payment_orders (user_id, created_at DESC);

-- 8. 积分钱包流水账本表
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id                    TEXT    PRIMARY KEY,
    user_id               TEXT    NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    entry_type            TEXT    NOT NULL,
    delta_micros          INTEGER NOT NULL,
    sub_after_micros      INTEGER NOT NULL DEFAULT 0,
    topup_after_micros    INTEGER NOT NULL DEFAULT 0,
    reserved_after_micros INTEGER NOT NULL DEFAULT 0,
    scene                 TEXT    NOT NULL DEFAULT '',
    reference_id          TEXT    NOT NULL DEFAULT '',
    note                  TEXT    NOT NULL DEFAULT '',
    created_at            TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_wallet_ledger_user_created ON wallet_ledger (user_id, created_at DESC);

-- 9. 建站配置表
CREATE TABLE IF NOT EXISTS site_config (
    config_key  TEXT PRIMARY KEY,
    config_json TEXT NOT NULL,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

INSERT OR IGNORE INTO site_config (config_key, config_json, updated_at)
VALUES (
    'portal_default',
    '{"siteName":"花花工具箱 6.0 · 云端创作者门户","subtitle":"自由注册 · 微信扫码绑手机 · 网页与客户端统一收银台 · 美国节点高速测试","announcement":"美服测试节点已就绪（HTTP/3 QUIC + 自动 HTTPS）。支持自由注册、微信扫码绑定手机号、网页/App双端同步充值。","downloadWinUrl":"/downloads/HuahuaToolbox-6.0-Windows-x64.exe","downloadMacUrl":"/downloads/HuahuaToolbox-6.0-macOS-arm64.dmg","supportContact":"support@huahua-toolbox.example","regionTag":"US-West Testnet","allowFreeRegister":true,"requireWeChatPhoneBind":true}',
    datetime('now')
);

COMMIT;
