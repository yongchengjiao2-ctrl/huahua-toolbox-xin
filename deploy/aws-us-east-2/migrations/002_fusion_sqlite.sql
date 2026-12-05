-- =============================================================================
-- 花花工具箱 6.0 · SQLite 3 融合运营与风控增量迁移脚本 (002_fusion_sqlite.sql)
-- 前置依赖：deploy/us-server/migrations/001_init_sqlite.sql (9 张核心表)
-- 特性：启用外键约束、WAL 模式、部分唯一索引、完全幂等可重复执行
-- =============================================================================

PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;

BEGIN TRANSACTION;

-- 1. 登录审计日志表
CREATE TABLE IF NOT EXISTS login_audit_logs (
    id                 TEXT    PRIMARY KEY,
    user_id            TEXT    REFERENCES users(id) ON DELETE SET NULL,
    username_input     TEXT    NOT NULL DEFAULT '',
    login_method       TEXT    NOT NULL DEFAULT 'password'
                       CHECK (login_method IN ('password', 'sms_code', 'wechat_qr', 'token_refresh', 's2s_exchange', 'desktop_sso')),
    source             TEXT    NOT NULL DEFAULT 'website'
                       CHECK (source IN ('website', 'desktop_app', 'admin_console', 'api')),
    client_ip          TEXT    NOT NULL DEFAULT '',
    ip_region          TEXT    NOT NULL DEFAULT '',
    user_agent         TEXT    NOT NULL DEFAULT '',
    machine_id         TEXT    NOT NULL DEFAULT '',
    device_fingerprint TEXT    NOT NULL DEFAULT '',
    antibot_status     TEXT    NOT NULL DEFAULT 'skipped'
                       CHECK (antibot_status IN ('skipped', 'passed', 'challenged', 'blocked', 'failed')),
    antibot_provider   TEXT    NOT NULL DEFAULT 'none',
    is_suspected_bot   INTEGER NOT NULL DEFAULT 0 CHECK (is_suspected_bot IN (0, 1)),
    risk_score         INTEGER NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    result             TEXT    NOT NULL DEFAULT 'success'
                       CHECK (result IN ('success', 'failed', 'blocked_bot', 'blocked_disabled', 'locked')),
    failure_reason     TEXT    NOT NULL DEFAULT '',
    created_at         TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_login_audit_user_time    ON login_audit_logs (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_source_time  ON login_audit_logs (source, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_ip_time      ON login_audit_logs (client_ip, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_machine_time ON login_audit_logs (machine_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_bot_result   ON login_audit_logs (is_suspected_bot, result, created_at DESC);

-- 2. 收款目标账户路由表（「支付到哪个位置」）
CREATE TABLE IF NOT EXISTS payment_destinations (
    id                TEXT    PRIMARY KEY,
    dest_code         TEXT    NOT NULL,
    channel           TEXT    NOT NULL
                      CHECK (channel IN ('wechat_native', 'alipay', 'epay', 'xunhupay', 'zhifufm', 'stripe', 'manual')),
    account_name      TEXT    NOT NULL,
    account_masked    TEXT    NOT NULL DEFAULT '',
    account_encrypted TEXT    NOT NULL DEFAULT '',
    entity_name       TEXT    NOT NULL DEFAULT '',
    settlement_target TEXT    NOT NULL DEFAULT '',
    notify_url        TEXT    NOT NULL DEFAULT '',
    return_url        TEXT    NOT NULL DEFAULT '',
    is_default        INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    priority          INTEGER NOT NULL DEFAULT 100,
    note              TEXT    NOT NULL DEFAULT '',
    updated_by        TEXT    REFERENCES users(id) ON DELETE SET NULL,
    created_at        TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at        TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_dest_code
    ON payment_destinations (dest_code);
CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_dest_channel_default
    ON payment_destinations (channel)
    WHERE is_default = 1 AND enabled = 1;
CREATE INDEX IF NOT EXISTS idx_payment_dest_channel_enabled
    ON payment_destinations (channel, enabled, priority ASC);

-- 3. 订单收款去向历史快照表
CREATE TABLE IF NOT EXISTS payment_order_routing (
    id                         TEXT    PRIMARY KEY,
    order_id                   TEXT    NOT NULL REFERENCES payment_orders(id) ON DELETE RESTRICT,
    merchant_order_no          TEXT    NOT NULL,
    destination_id             TEXT    REFERENCES payment_destinations(id) ON DELETE SET NULL,
    snapshot_dest_code         TEXT    NOT NULL DEFAULT '',
    snapshot_channel           TEXT    NOT NULL,
    snapshot_account_name      TEXT    NOT NULL DEFAULT '',
    snapshot_account_masked    TEXT    NOT NULL DEFAULT '',
    snapshot_entity_name       TEXT    NOT NULL DEFAULT '',
    snapshot_settlement_target TEXT    NOT NULL DEFAULT '',
    snapshot_notify_url        TEXT    NOT NULL DEFAULT '',
    amount_fen                 INTEGER NOT NULL DEFAULT 0 CHECK (amount_fen >= 0),
    client_channel             TEXT    NOT NULL DEFAULT 'web' CHECK (client_channel IN ('web', 'desktop_app')),
    routed_at                  TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_order_routing_order    ON payment_order_routing (order_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_order_routing_merchant ON payment_order_routing (merchant_order_no);
CREATE INDEX IF NOT EXISTS idx_payment_order_routing_dest_time      ON payment_order_routing (destination_id, routed_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_order_routing_channel_time   ON payment_order_routing (snapshot_channel, routed_at DESC);

-- 4. 机器人风控全局开关与五场景策略配置表
CREATE TABLE IF NOT EXISTS antibot_settings (
    setting_key             TEXT    PRIMARY KEY,
    enabled                 INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    scene_register          INTEGER NOT NULL DEFAULT 1 CHECK (scene_register IN (0, 1)),
    scene_login             INTEGER NOT NULL DEFAULT 1 CHECK (scene_login IN (0, 1)),
    scene_sms               INTEGER NOT NULL DEFAULT 1 CHECK (scene_sms IN (0, 1)),
    scene_download          INTEGER NOT NULL DEFAULT 0 CHECK (scene_download IN (0, 1)),
    scene_payment           INTEGER NOT NULL DEFAULT 0 CHECK (scene_payment IN (0, 1)),
    provider                TEXT    NOT NULL DEFAULT 'builtin_pow'
                            CHECK (provider IN ('builtin_pow', 'turnstile', 'hcaptcha', 'recaptcha', 'hybrid')),
    site_key                TEXT    NOT NULL DEFAULT '',
    secret_key_encrypted    TEXT    NOT NULL DEFAULT '',
    challenge_threshold     INTEGER NOT NULL DEFAULT 50 CHECK (challenge_threshold >= 0 AND challenge_threshold <= 100),
    block_threshold         INTEGER NOT NULL DEFAULT 85 CHECK (block_threshold >= 0 AND block_threshold <= 100),
    rate_limit_per_min      INTEGER NOT NULL DEFAULT 60 CHECK (rate_limit_per_min >= 1),
    auto_flag_user_on_block INTEGER NOT NULL DEFAULT 1 CHECK (auto_flag_user_on_block IN (0, 1)),
    policy_json             TEXT    NOT NULL DEFAULT '{}',
    updated_by              TEXT    REFERENCES users(id) ON DELETE SET NULL,
    updated_at              TEXT    NOT NULL DEFAULT (datetime('now'))
);

-- 5. 人机校验与机器人拦截审计事件表
CREATE TABLE IF NOT EXISTS antibot_events (
    id           TEXT    PRIMARY KEY,
    user_id      TEXT    REFERENCES users(id) ON DELETE SET NULL,
    scene        TEXT    NOT NULL
                 CHECK (scene IN ('register', 'login', 'sms', 'download', 'payment', 'api_abuse')),
    source       TEXT    NOT NULL DEFAULT 'website'
                 CHECK (source IN ('website', 'desktop_app', 'admin_console', 'api')),
    provider     TEXT    NOT NULL DEFAULT 'builtin_pow',
    action       TEXT    NOT NULL
                 CHECK (action IN ('allow', 'challenge', 'pass', 'fail', 'block')),
    risk_score   INTEGER NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    client_ip    TEXT    NOT NULL DEFAULT '',
    machine_id   TEXT    NOT NULL DEFAULT '',
    user_agent   TEXT    NOT NULL DEFAULT '',
    reason_codes TEXT    NOT NULL DEFAULT '',
    request_path TEXT    NOT NULL DEFAULT '',
    detail_json  TEXT    NOT NULL DEFAULT '{}',
    created_at   TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_antibot_events_scene_action_time ON antibot_events (scene, action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_antibot_events_ip_time           ON antibot_events (client_ip, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_antibot_events_user_time         ON antibot_events (user_id, created_at DESC);

-- 6. 用户级机器人标记与风控审核档案表
CREATE TABLE IF NOT EXISTS user_risk_profiles (
    user_id               TEXT    PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    is_bot                INTEGER NOT NULL DEFAULT 0 CHECK (is_bot IN (0, 1)),
    bot_status            TEXT    NOT NULL DEFAULT 'normal'
                          CHECK (bot_status IN ('human_verified', 'normal', 'suspected_bot', 'confirmed_bot', 'whitelisted')),
    risk_score            INTEGER NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    failed_challenges_24h INTEGER NOT NULL DEFAULT 0,
    blocked_events_total  INTEGER NOT NULL DEFAULT 0,
    distinct_ips_7d       INTEGER NOT NULL DEFAULT 0,
    distinct_machines_7d  INTEGER NOT NULL DEFAULT 0,
    review_note           TEXT    NOT NULL DEFAULT '',
    reviewed_by           TEXT    REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at           TEXT,
    created_at            TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at            TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_user_risk_bot_score   ON user_risk_profiles (is_bot, risk_score DESC);
CREATE INDEX IF NOT EXISTS idx_user_risk_status_time ON user_risk_profiles (bot_status, updated_at DESC);

-- 7. 安装包版本发布表
CREATE TABLE IF NOT EXISTS software_releases (
    id               TEXT    PRIMARY KEY,
    version          TEXT    NOT NULL,
    platform         TEXT    NOT NULL
                     CHECK (platform IN ('windows_x64', 'windows_arm64', 'macos_arm64', 'macos_x64', 'linux_x64')),
    channel          TEXT    NOT NULL DEFAULT 'stable'
                     CHECK (channel IN ('stable', 'beta', 'nightly')),
    file_name        TEXT    NOT NULL,
    file_size_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (file_size_bytes >= 0),
    sha256           TEXT    NOT NULL DEFAULT '',
    primary_url      TEXT    NOT NULL DEFAULT '',
    s3_bucket        TEXT    NOT NULL DEFAULT '',
    s3_key           TEXT    NOT NULL DEFAULT '',
    cdn_url          TEXT    NOT NULL DEFAULT '',
    mirror_urls_json TEXT    NOT NULL DEFAULT '[]',
    require_login    INTEGER NOT NULL DEFAULT 1 CHECK (require_login IN (0, 1)),
    require_antibot  INTEGER NOT NULL DEFAULT 0 CHECK (require_antibot IN (0, 1)),
    release_notes    TEXT    NOT NULL DEFAULT '',
    is_latest        INTEGER NOT NULL DEFAULT 0 CHECK (is_latest IN (0, 1)),
    status           TEXT    NOT NULL DEFAULT 'published'
                     CHECK (status IN ('draft', 'published', 'deprecated', 'yanked')),
    download_count   INTEGER NOT NULL DEFAULT 0 CHECK (download_count >= 0),
    published_by     TEXT    REFERENCES users(id) ON DELETE SET NULL,
    published_at     TEXT,
    created_at       TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at       TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_software_releases_ver_plat_chan
    ON software_releases (version, platform, channel);
CREATE INDEX IF NOT EXISTS idx_software_releases_latest
    ON software_releases (platform, channel, is_latest, status);

-- 8. 安装包统一下载审计日志表
CREATE TABLE IF NOT EXISTS download_logs (
    id              TEXT PRIMARY KEY,
    release_id      TEXT REFERENCES software_releases(id) ON DELETE SET NULL,
    version         TEXT NOT NULL DEFAULT '',
    platform        TEXT NOT NULL DEFAULT '',
    file_name       TEXT NOT NULL DEFAULT '',
    user_id         TEXT REFERENCES users(id) ON DELETE SET NULL,
    source          TEXT NOT NULL DEFAULT 'website'
                    CHECK (source IN ('website', 'desktop_app', 'direct_link', 'admin_test')),
    client_ip       TEXT NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT '',
    machine_id      TEXT NOT NULL DEFAULT '',
    antibot_status  TEXT NOT NULL DEFAULT 'skipped'
                    CHECK (antibot_status IN ('skipped', 'passed', 'challenged', 'blocked')),
    delivery_target TEXT NOT NULL DEFAULT 'cloudfront'
                    CHECK (delivery_target IN ('cloudfront', 's3_presigned', 's3_public', 'origin_server', 'mirror')),
    status          TEXT NOT NULL DEFAULT 'redirected'
                    CHECK (status IN ('redirected', 'served', 'denied_unauth', 'denied_bot', 'error')),
    created_at      TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX IF NOT EXISTS idx_download_logs_release_time ON download_logs (release_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_download_logs_user_time    ON download_logs (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_download_logs_ip_time      ON download_logs (client_ip, created_at DESC);

-- =============================================================================
-- 幂等初始化默认运营配置
-- =============================================================================

INSERT OR IGNORE INTO antibot_settings (
    setting_key, enabled, scene_register, scene_login, scene_sms, scene_download, scene_payment,
    provider, challenge_threshold, block_threshold, rate_limit_per_min, auto_flag_user_on_block, policy_json, updated_at
)
VALUES (
    'global', 1, 1, 1, 1, 0, 0,
    'builtin_pow', 50, 85, 60, 1,
    '{"allowPrivateNetworks":true,"blockHeadlessUA":true,"powDifficulty":4,"maxFailedPer15m":10}',
    datetime('now')
);

INSERT OR IGNORE INTO payment_destinations (
    id, dest_code, channel, account_name, account_masked, entity_name, settlement_target,
    is_default, enabled, priority, note, created_at, updated_at
)
VALUES (
    'dest-template-epay', 'dest_default_primary', 'epay',
    '待配置默认收款账户（请在管理员后台录入并启用）',
    'UNCONFIGURED',
    '请在管理员后台填写收款主体',
    '请在管理员后台填写结算目标账户与到账位置',
    0, 0, 100,
    '系统初始化占位模板；管理员在后台录入真实收款信息后启用即可开始收款路由。',
    datetime('now'), datetime('now')
);

INSERT OR IGNORE INTO software_releases (
    id, version, platform, channel, file_name, file_size_bytes, sha256,
    primary_url, s3_key, mirror_urls_json, require_login, require_antibot, release_notes,
    is_latest, status, published_at, created_at, updated_at
)
VALUES (
    'rel-6.0.0-win-x64', '6.0.0', 'windows_x64', 'stable',
    'HuahuaToolbox-Setup-6.0.0-x64.exe', 0, '',
    '/downloads/HuahuaToolbox-Setup-6.0.0-x64.exe',
    'releases/HuahuaToolbox-Setup-6.0.0-x64.exe',
    '[]',
    1, 0,
    '花花工具箱 6.0 正式版：统一账号体系、一机一码授权、AWS us-east-2 云端同步与创作者全功能工作台。',
    1, 'published', datetime('now'), datetime('now'), datetime('now')
);

INSERT OR IGNORE INTO site_config (config_key, config_json, updated_at)
VALUES (
    'aws_us_east_2_runtime',
    '{"region":"us-east-2","regionLabel":"AWS 美国东部 (俄亥俄 Ohio)","unifiedAccountEnabled":true,"requireLoginForDownload":true,"antibotDefaultEnabled":true,"paymentDestinationRouting":true,"installerFileName":"HuahuaToolbox-Setup-6.0.0-x64.exe"}',
    datetime('now')
);

COMMIT;
