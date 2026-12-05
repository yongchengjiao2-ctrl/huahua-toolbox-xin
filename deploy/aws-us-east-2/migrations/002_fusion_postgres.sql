-- =============================================================================
-- 花花工具箱 6.0 · PostgreSQL 16 融合运营与风控增量迁移脚本 (002_fusion_postgres.sql)
-- 前置依赖：deploy/us-server/migrations/001_init_postgres.sql (9 张核心表)
-- 新增能力：
--   1. login_audit_logs       登录全链路审计（官网 / Windows客户端 / 机器码 / 机器人判定）
--   2. payment_destinations   收款目标账户路由（「支付到哪个位置」独立配置与脱敏展示）
--   3. payment_order_routing  订单收款去向历史快照（修改收款户后旧订单财务对账绝不串账）
--   4. antibot_settings       机器人风控总开关与五场景策略配置
--   5. antibot_events         人机挑战与机器人拦截审计事件
--   6. user_risk_profiles     用户级机器人标记、风控评分与人工审核档案
--   7. software_releases      Windows/macOS/Linux 安装包发布版本与 S3/CloudFront 镜像
--   8. download_logs          官网与客户端安装包统一下载审计日志
-- =============================================================================

BEGIN;

-- 1. 登录审计日志表（统一追踪官网 website 与桌面端 desktop_app 全部登录行为）
CREATE TABLE IF NOT EXISTS login_audit_logs (
    id                 VARCHAR(64)  PRIMARY KEY,
    user_id            VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    username_input     VARCHAR(128) NOT NULL DEFAULT '',
    login_method       VARCHAR(32)  NOT NULL DEFAULT 'password'
                       CHECK (login_method IN ('password', 'sms_code', 'wechat_qr', 'token_refresh', 's2s_exchange', 'desktop_sso')),
    source             VARCHAR(24)  NOT NULL DEFAULT 'website'
                       CHECK (source IN ('website', 'desktop_app', 'admin_console', 'api')),
    client_ip          VARCHAR(64)  NOT NULL DEFAULT '',
    ip_region          VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent         TEXT         NOT NULL DEFAULT '',
    machine_id         VARCHAR(64)  NOT NULL DEFAULT '',
    device_fingerprint VARCHAR(128) NOT NULL DEFAULT '',
    antibot_status     VARCHAR(24)  NOT NULL DEFAULT 'skipped'
                       CHECK (antibot_status IN ('skipped', 'passed', 'challenged', 'blocked', 'failed')),
    antibot_provider   VARCHAR(32)  NOT NULL DEFAULT 'none',
    is_suspected_bot   BOOLEAN      NOT NULL DEFAULT FALSE,
    risk_score         INTEGER      NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    result             VARCHAR(24)  NOT NULL DEFAULT 'success'
                       CHECK (result IN ('success', 'failed', 'blocked_bot', 'blocked_disabled', 'locked')),
    failure_reason     TEXT         NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_login_audit_user_time    ON login_audit_logs (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_source_time  ON login_audit_logs (source, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_ip_time      ON login_audit_logs (client_ip, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_machine_time ON login_audit_logs (machine_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_login_audit_bot_result   ON login_audit_logs (is_suspected_bot, result, created_at DESC);

-- 2. 收款目标账户路由表（「支付到哪个位置」独立收款去向配置）
CREATE TABLE IF NOT EXISTS payment_destinations (
    id                VARCHAR(64)  PRIMARY KEY,
    dest_code         VARCHAR(64)  NOT NULL,
    channel           VARCHAR(32)  NOT NULL
                      CHECK (channel IN ('wechat_native', 'alipay', 'epay', 'xunhupay', 'zhifufm', 'stripe', 'manual')),
    account_name      VARCHAR(128) NOT NULL,
    account_masked    VARCHAR(128) NOT NULL DEFAULT '',
    account_encrypted TEXT         NOT NULL DEFAULT '',
    entity_name       VARCHAR(128) NOT NULL DEFAULT '',
    settlement_target VARCHAR(256) NOT NULL DEFAULT '',
    notify_url        TEXT         NOT NULL DEFAULT '',
    return_url        TEXT         NOT NULL DEFAULT '',
    is_default        BOOLEAN      NOT NULL DEFAULT FALSE,
    enabled           BOOLEAN      NOT NULL DEFAULT TRUE,
    priority          INTEGER      NOT NULL DEFAULT 100,
    note              TEXT         NOT NULL DEFAULT '',
    updated_by        VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_dest_code
    ON payment_destinations (dest_code);
CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_dest_channel_default
    ON payment_destinations (channel)
    WHERE is_default = TRUE AND enabled = TRUE;
CREATE INDEX IF NOT EXISTS idx_payment_dest_channel_enabled
    ON payment_destinations (channel, enabled, priority ASC);

-- 3. 订单收款去向快照表（下单瞬间固化收款目标快照，修改默认收款户后旧订单财务对账绝不串账）
CREATE TABLE IF NOT EXISTS payment_order_routing (
    id                         VARCHAR(64)  PRIMARY KEY,
    order_id                   VARCHAR(64)  NOT NULL REFERENCES payment_orders(id) ON DELETE RESTRICT,
    merchant_order_no          VARCHAR(64)  NOT NULL,
    destination_id             VARCHAR(64)  REFERENCES payment_destinations(id) ON DELETE SET NULL,
    snapshot_dest_code         VARCHAR(64)  NOT NULL DEFAULT '',
    snapshot_channel           VARCHAR(32)  NOT NULL,
    snapshot_account_name      VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_account_masked    VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_entity_name       VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_settlement_target VARCHAR(256) NOT NULL DEFAULT '',
    snapshot_notify_url        TEXT         NOT NULL DEFAULT '',
    amount_fen                 BIGINT       NOT NULL DEFAULT 0 CHECK (amount_fen >= 0),
    client_channel             VARCHAR(24)  NOT NULL DEFAULT 'web' CHECK (client_channel IN ('web', 'desktop_app')),
    routed_at                  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_order_routing_order    ON payment_order_routing (order_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_order_routing_merchant ON payment_order_routing (merchant_order_no);
CREATE INDEX IF NOT EXISTS idx_payment_order_routing_dest_time      ON payment_order_routing (destination_id, routed_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_order_routing_channel_time   ON payment_order_routing (snapshot_channel, routed_at DESC);

-- 4. 机器人风控全局开关与五场景策略配置表（「是否是机器人」后台控制中心）
CREATE TABLE IF NOT EXISTS antibot_settings (
    setting_key            VARCHAR(64)  PRIMARY KEY,
    enabled                BOOLEAN      NOT NULL DEFAULT TRUE,
    scene_register         BOOLEAN      NOT NULL DEFAULT TRUE,
    scene_login            BOOLEAN      NOT NULL DEFAULT TRUE,
    scene_sms              BOOLEAN      NOT NULL DEFAULT TRUE,
    scene_download         BOOLEAN      NOT NULL DEFAULT FALSE,
    scene_payment          BOOLEAN      NOT NULL DEFAULT FALSE,
    provider               VARCHAR(32)  NOT NULL DEFAULT 'builtin_pow'
                           CHECK (provider IN ('builtin_pow', 'turnstile', 'hcaptcha', 'recaptcha', 'hybrid')),
    site_key               VARCHAR(256) NOT NULL DEFAULT '',
    secret_key_encrypted   TEXT         NOT NULL DEFAULT '',
    challenge_threshold    INTEGER      NOT NULL DEFAULT 50 CHECK (challenge_threshold >= 0 AND challenge_threshold <= 100),
    block_threshold        INTEGER      NOT NULL DEFAULT 85 CHECK (block_threshold >= 0 AND block_threshold <= 100),
    rate_limit_per_min     INTEGER      NOT NULL DEFAULT 60 CHECK (rate_limit_per_min >= 1),
    auto_flag_user_on_block BOOLEAN     NOT NULL DEFAULT TRUE,
    policy_json            JSONB        NOT NULL DEFAULT '{}'::jsonb,
    updated_by             VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- 5. 人机校验与机器人拦截审计事件表
CREATE TABLE IF NOT EXISTS antibot_events (
    id           VARCHAR(64)  PRIMARY KEY,
    user_id      VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    scene        VARCHAR(24)  NOT NULL
                 CHECK (scene IN ('register', 'login', 'sms', 'download', 'payment', 'api_abuse')),
    source       VARCHAR(24)  NOT NULL DEFAULT 'website'
                 CHECK (source IN ('website', 'desktop_app', 'admin_console', 'api')),
    provider     VARCHAR(32)  NOT NULL DEFAULT 'builtin_pow',
    action       VARCHAR(24)  NOT NULL
                 CHECK (action IN ('allow', 'challenge', 'pass', 'fail', 'block')),
    risk_score   INTEGER      NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    client_ip    VARCHAR(64)  NOT NULL DEFAULT '',
    machine_id   VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent   TEXT         NOT NULL DEFAULT '',
    reason_codes VARCHAR(256) NOT NULL DEFAULT '',
    request_path VARCHAR(256) NOT NULL DEFAULT '',
    detail_json  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_antibot_events_scene_action_time ON antibot_events (scene, action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_antibot_events_ip_time           ON antibot_events (client_ip, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_antibot_events_user_time         ON antibot_events (user_id, created_at DESC);

-- 6. 用户级机器人标记与风控审核档案表
CREATE TABLE IF NOT EXISTS user_risk_profiles (
    user_id               VARCHAR(64) PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    is_bot                BOOLEAN     NOT NULL DEFAULT FALSE,
    bot_status            VARCHAR(24) NOT NULL DEFAULT 'normal'
                          CHECK (bot_status IN ('human_verified', 'normal', 'suspected_bot', 'confirmed_bot', 'whitelisted')),
    risk_score            INTEGER     NOT NULL DEFAULT 0 CHECK (risk_score >= 0 AND risk_score <= 100),
    failed_challenges_24h INTEGER     NOT NULL DEFAULT 0,
    blocked_events_total  INTEGER     NOT NULL DEFAULT 0,
    distinct_ips_7d       INTEGER     NOT NULL DEFAULT 0,
    distinct_machines_7d  INTEGER     NOT NULL DEFAULT 0,
    review_note           TEXT        NOT NULL DEFAULT '',
    reviewed_by           VARCHAR(64) REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at           TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_user_risk_bot_score    ON user_risk_profiles (is_bot, risk_score DESC);
CREATE INDEX IF NOT EXISTS idx_user_risk_status_time  ON user_risk_profiles (bot_status, updated_at DESC);

-- 7. 安装包版本发布表（支持 AWS S3 / CloudFront 高速分发与 SHA-256 完整性校验）
CREATE TABLE IF NOT EXISTS software_releases (
    id               VARCHAR(64)  PRIMARY KEY,
    version          VARCHAR(32)  NOT NULL,
    platform         VARCHAR(32)  NOT NULL
                     CHECK (platform IN ('windows_x64', 'windows_arm64', 'macos_arm64', 'macos_x64', 'linux_x64')),
    channel          VARCHAR(24)  NOT NULL DEFAULT 'stable'
                     CHECK (channel IN ('stable', 'beta', 'nightly')),
    file_name        VARCHAR(256) NOT NULL,
    file_size_bytes  BIGINT       NOT NULL DEFAULT 0 CHECK (file_size_bytes >= 0),
    sha256           VARCHAR(64)  NOT NULL DEFAULT '',
    primary_url      TEXT         NOT NULL DEFAULT '',
    s3_bucket        VARCHAR(128) NOT NULL DEFAULT '',
    s3_key           VARCHAR(512) NOT NULL DEFAULT '',
    cdn_url          TEXT         NOT NULL DEFAULT '',
    mirror_urls_json JSONB        NOT NULL DEFAULT '[]'::jsonb,
    require_login    BOOLEAN      NOT NULL DEFAULT TRUE,
    require_antibot  BOOLEAN      NOT NULL DEFAULT FALSE,
    release_notes    TEXT         NOT NULL DEFAULT '',
    is_latest        BOOLEAN      NOT NULL DEFAULT FALSE,
    status           VARCHAR(24)  NOT NULL DEFAULT 'published'
                     CHECK (status IN ('draft', 'published', 'deprecated', 'yanked')),
    download_count   BIGINT       NOT NULL DEFAULT 0 CHECK (download_count >= 0),
    published_by     VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    published_at     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_software_releases_ver_plat_chan
    ON software_releases (version, platform, channel);
CREATE INDEX IF NOT EXISTS idx_software_releases_latest
    ON software_releases (platform, channel, is_latest, status);

-- 8. 安装包统一下载审计日志表
CREATE TABLE IF NOT EXISTS download_logs (
    id              VARCHAR(64)  PRIMARY KEY,
    release_id      VARCHAR(64)  REFERENCES software_releases(id) ON DELETE SET NULL,
    version         VARCHAR(32)  NOT NULL DEFAULT '',
    platform        VARCHAR(32)  NOT NULL DEFAULT '',
    file_name       VARCHAR(256) NOT NULL DEFAULT '',
    user_id         VARCHAR(64)  REFERENCES users(id) ON DELETE SET NULL,
    source          VARCHAR(24)  NOT NULL DEFAULT 'website'
                    CHECK (source IN ('website', 'desktop_app', 'direct_link', 'admin_test')),
    client_ip       VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent      TEXT         NOT NULL DEFAULT '',
    machine_id      VARCHAR(64)  NOT NULL DEFAULT '',
    antibot_status  VARCHAR(24)  NOT NULL DEFAULT 'skipped'
                    CHECK (antibot_status IN ('skipped', 'passed', 'challenged', 'blocked')),
    delivery_target VARCHAR(32)  NOT NULL DEFAULT 'cloudfront'
                    CHECK (delivery_target IN ('cloudfront', 's3_presigned', 's3_public', 'origin_server', 'mirror')),
    status          VARCHAR(24)  NOT NULL DEFAULT 'redirected'
                    CHECK (status IN ('redirected', 'served', 'denied_unauth', 'denied_bot', 'error')),
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_download_logs_release_time ON download_logs (release_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_download_logs_user_time    ON download_logs (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_download_logs_ip_time      ON download_logs (client_ip, created_at DESC);

-- =============================================================================
-- 幂等初始化默认运营配置（绝不写入硬编码真实密钥，待管理员在后台完成商户录入）
-- =============================================================================

INSERT INTO antibot_settings (
    setting_key, enabled, scene_register, scene_login, scene_sms, scene_download, scene_payment,
    provider, challenge_threshold, block_threshold, rate_limit_per_min, auto_flag_user_on_block, policy_json, updated_at
)
VALUES (
    'global', TRUE, TRUE, TRUE, TRUE, FALSE, FALSE,
    'builtin_pow', 50, 85, 60, TRUE,
    '{"allowPrivateNetworks":true,"blockHeadlessUA":true,"powDifficulty":4,"maxFailedPer15m":10}'::jsonb,
    NOW()
)
ON CONFLICT (setting_key) DO NOTHING;

INSERT INTO payment_destinations (
    id, dest_code, channel, account_name, account_masked, entity_name, settlement_target,
    is_default, enabled, priority, note, created_at, updated_at
)
VALUES (
    'dest-template-epay', 'dest_default_primary', 'epay',
    '待配置默认收款账户（请在管理员后台录入并启用）',
    'UNCONFIGURED',
    '请在管理员后台填写收款主体',
    '请在管理员后台填写结算目标账户与到账位置',
    FALSE, FALSE, 100,
    '系统初始化占位模板；管理员在后台录入真实收款信息后启用即可开始收款路由。',
    NOW(), NOW()
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO software_releases (
    id, version, platform, channel, file_name, file_size_bytes, sha256,
    primary_url, s3_key, require_login, require_antibot, release_notes,
    is_latest, status, published_at, created_at, updated_at
)
VALUES (
    'rel-6.0.0-win-x64', '6.0.0', 'windows_x64', 'stable',
    'HuahuaToolbox-Setup-6.0.0-x64.exe', 0, '',
    '/downloads/HuahuaToolbox-Setup-6.0.0-x64.exe',
    'releases/HuahuaToolbox-Setup-6.0.0-x64.exe',
    TRUE, FALSE,
    '花花工具箱 6.0 正式版：统一账号体系、一机一码授权、AWS us-east-2 云端同步与创作者全功能工作台。',
    TRUE, 'published', NOW(), NOW(), NOW()
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO site_config (config_key, config_json, updated_at)
VALUES (
    'aws_us_east_2_runtime',
    '{"region":"us-east-2","regionLabel":"AWS 美国东部 (俄亥俄 Ohio)","unifiedAccountEnabled":true,"requireLoginForDownload":true,"antibotDefaultEnabled":true,"paymentDestinationRouting":true,"installerFileName":"HuahuaToolbox-Setup-6.0.0-x64.exe"}'::jsonb,
    NOW()
)
ON CONFLICT (config_key) DO NOTHING;

COMMIT;
