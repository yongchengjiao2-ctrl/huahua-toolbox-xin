-- =============================================================================
-- 花花工具箱 6.0 · MySQL 8.0 融合运营与风控增量迁移脚本 (002_fusion_mysql.sql)
-- 前置依赖：deploy/us-server/migrations/001_init_mysql.sql (9 张核心表)
-- 引擎：InnoDB | 字符集：utf8mb4_unicode_ci | 严格模式零报错、完全幂等可重入
-- =============================================================================

SET NAMES utf8mb4;
SET FOREIGN_KEY_CHECKS = 1;

-- 1. 登录审计日志表
CREATE TABLE IF NOT EXISTS login_audit_logs (
    id                 VARCHAR(64)  NOT NULL,
    user_id            VARCHAR(64)  NULL,
    username_input     VARCHAR(128) NOT NULL DEFAULT '',
    login_method       VARCHAR(32)  NOT NULL DEFAULT 'password',
    source             VARCHAR(24)  NOT NULL DEFAULT 'website',
    client_ip          VARCHAR(64)  NOT NULL DEFAULT '',
    ip_region          VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent         TEXT         NULL,
    machine_id         VARCHAR(64)  NOT NULL DEFAULT '',
    device_fingerprint VARCHAR(128) NOT NULL DEFAULT '',
    antibot_status     VARCHAR(24)  NOT NULL DEFAULT 'skipped',
    antibot_provider   VARCHAR(32)  NOT NULL DEFAULT 'none',
    is_suspected_bot   TINYINT(1)   NOT NULL DEFAULT 0,
    risk_score         INT          NOT NULL DEFAULT 0,
    result             VARCHAR(24)  NOT NULL DEFAULT 'success',
    failure_reason     TEXT         NULL,
    created_at         DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_login_audit_user_time (user_id, created_at),
    KEY idx_login_audit_source_time (source, created_at),
    KEY idx_login_audit_ip_time (client_ip, created_at),
    KEY idx_login_audit_machine_time (machine_id, created_at),
    KEY idx_login_audit_bot_result (is_suspected_bot, result, created_at),
    CONSTRAINT fk_login_audit_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 2. 收款目标账户路由表（「支付到哪个位置」）
CREATE TABLE IF NOT EXISTS payment_destinations (
    id                VARCHAR(64)  NOT NULL,
    dest_code         VARCHAR(64)  NOT NULL,
    channel           VARCHAR(32)  NOT NULL,
    account_name      VARCHAR(128) NOT NULL,
    account_masked    VARCHAR(128) NOT NULL DEFAULT '',
    account_encrypted TEXT         NULL,
    entity_name       VARCHAR(128) NOT NULL DEFAULT '',
    settlement_target VARCHAR(256) NOT NULL DEFAULT '',
    notify_url        VARCHAR(512) NOT NULL DEFAULT '',
    return_url        VARCHAR(512) NOT NULL DEFAULT '',
    is_default        TINYINT(1)   NOT NULL DEFAULT 0,
    enabled           TINYINT(1)   NOT NULL DEFAULT 1,
    priority          INT          NOT NULL DEFAULT 100,
    note              TEXT         NULL,
    updated_by        VARCHAR(64)  NULL,
    created_at        DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at        DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_payment_dest_code (dest_code),
    KEY idx_payment_dest_channel_default (channel, is_default, enabled),
    KEY idx_payment_dest_channel_enabled (channel, enabled, priority),
    CONSTRAINT fk_payment_dest_updated_by FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 3. 订单收款去向历史快照表（确保更改收款账户后历史订单财务对账不串账）
CREATE TABLE IF NOT EXISTS payment_order_routing (
    id                         VARCHAR(64)  NOT NULL,
    order_id                   VARCHAR(64)  NOT NULL,
    merchant_order_no          VARCHAR(64)  NOT NULL,
    destination_id             VARCHAR(64)  NULL,
    snapshot_dest_code         VARCHAR(64)  NOT NULL DEFAULT '',
    snapshot_channel           VARCHAR(32)  NOT NULL,
    snapshot_account_name      VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_account_masked    VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_entity_name       VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_settlement_target VARCHAR(256) NOT NULL DEFAULT '',
    snapshot_notify_url        VARCHAR(512) NOT NULL DEFAULT '',
    amount_fen                 BIGINT       NOT NULL DEFAULT 0,
    client_channel             VARCHAR(24)  NOT NULL DEFAULT 'web',
    routed_at                  DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_payment_order_routing_order (order_id),
    UNIQUE KEY uq_payment_order_routing_merchant (merchant_order_no),
    KEY idx_payment_order_routing_dest_time (destination_id, routed_at),
    KEY idx_payment_order_routing_channel_time (snapshot_channel, routed_at),
    CONSTRAINT fk_order_routing_order FOREIGN KEY (order_id) REFERENCES payment_orders (id) ON DELETE RESTRICT,
    CONSTRAINT fk_order_routing_dest  FOREIGN KEY (destination_id) REFERENCES payment_destinations (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 4. 机器人风控全局开关与五场景策略配置表
CREATE TABLE IF NOT EXISTS antibot_settings (
    setting_key             VARCHAR(64)  NOT NULL,
    enabled                 TINYINT(1)   NOT NULL DEFAULT 1,
    scene_register          TINYINT(1)   NOT NULL DEFAULT 1,
    scene_login             TINYINT(1)   NOT NULL DEFAULT 1,
    scene_sms               TINYINT(1)   NOT NULL DEFAULT 1,
    scene_download          TINYINT(1)   NOT NULL DEFAULT 0,
    scene_payment           TINYINT(1)   NOT NULL DEFAULT 0,
    provider                VARCHAR(32)  NOT NULL DEFAULT 'builtin_pow',
    site_key                VARCHAR(256) NOT NULL DEFAULT '',
    secret_key_encrypted    TEXT         NULL,
    challenge_threshold     INT          NOT NULL DEFAULT 50,
    block_threshold         INT          NOT NULL DEFAULT 85,
    rate_limit_per_min      INT          NOT NULL DEFAULT 60,
    auto_flag_user_on_block TINYINT(1)   NOT NULL DEFAULT 1,
    policy_json             JSON         NULL,
    updated_by              VARCHAR(64)  NULL,
    updated_at              DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (setting_key),
    CONSTRAINT fk_antibot_settings_updated_by FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 5. 人机校验与机器人拦截审计事件表
CREATE TABLE IF NOT EXISTS antibot_events (
    id           VARCHAR(64)  NOT NULL,
    user_id      VARCHAR(64)  NULL,
    scene        VARCHAR(24)  NOT NULL,
    source       VARCHAR(24)  NOT NULL DEFAULT 'website',
    provider     VARCHAR(32)  NOT NULL DEFAULT 'builtin_pow',
    action       VARCHAR(24)  NOT NULL,
    risk_score   INT          NOT NULL DEFAULT 0,
    client_ip    VARCHAR(64)  NOT NULL DEFAULT '',
    machine_id   VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent   TEXT         NULL,
    reason_codes VARCHAR(256) NOT NULL DEFAULT '',
    request_path VARCHAR(256) NOT NULL DEFAULT '',
    detail_json  JSON         NULL,
    created_at   DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_antibot_events_scene_action_time (scene, action, created_at),
    KEY idx_antibot_events_ip_time (client_ip, created_at),
    KEY idx_antibot_events_user_time (user_id, created_at),
    CONSTRAINT fk_antibot_events_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 6. 用户级机器人标记与风控审核档案表
CREATE TABLE IF NOT EXISTS user_risk_profiles (
    user_id               VARCHAR(64) NOT NULL,
    is_bot                TINYINT(1)  NOT NULL DEFAULT 0,
    bot_status            VARCHAR(24) NOT NULL DEFAULT 'normal',
    risk_score            INT         NOT NULL DEFAULT 0,
    failed_challenges_24h INT         NOT NULL DEFAULT 0,
    blocked_events_total  INT         NOT NULL DEFAULT 0,
    distinct_ips_7d       INT         NOT NULL DEFAULT 0,
    distinct_machines_7d  INT         NOT NULL DEFAULT 0,
    review_note           TEXT        NULL,
    reviewed_by           VARCHAR(64) NULL,
    reviewed_at           DATETIME(3) NULL,
    created_at            DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at            DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (user_id),
    KEY idx_user_risk_bot_score (is_bot, risk_score),
    KEY idx_user_risk_status_time (bot_status, updated_at),
    CONSTRAINT fk_user_risk_user        FOREIGN KEY (user_id)     REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT fk_user_risk_reviewed_by FOREIGN KEY (reviewed_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 7. 安装包版本发布表
CREATE TABLE IF NOT EXISTS software_releases (
    id               VARCHAR(64)  NOT NULL,
    version          VARCHAR(32)  NOT NULL,
    platform         VARCHAR(32)  NOT NULL,
    channel          VARCHAR(24)  NOT NULL DEFAULT 'stable',
    file_name        VARCHAR(256) NOT NULL,
    file_size_bytes  BIGINT       NOT NULL DEFAULT 0,
    sha256           VARCHAR(64)  NOT NULL DEFAULT '',
    primary_url      VARCHAR(512) NOT NULL DEFAULT '',
    s3_bucket        VARCHAR(128) NOT NULL DEFAULT '',
    s3_key           VARCHAR(512) NOT NULL DEFAULT '',
    cdn_url          VARCHAR(512) NOT NULL DEFAULT '',
    mirror_urls_json JSON         NULL,
    require_login    TINYINT(1)   NOT NULL DEFAULT 1,
    require_antibot  TINYINT(1)   NOT NULL DEFAULT 0,
    release_notes    TEXT         NULL,
    is_latest        TINYINT(1)   NOT NULL DEFAULT 0,
    status           VARCHAR(24)  NOT NULL DEFAULT 'published',
    download_count   BIGINT       NOT NULL DEFAULT 0,
    published_by     VARCHAR(64)  NULL,
    published_at     DATETIME(3)  NULL,
    created_at       DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at       DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_software_releases_ver_plat_chan (version, platform, channel),
    KEY idx_software_releases_latest (platform, channel, is_latest, status),
    CONSTRAINT fk_software_releases_publisher FOREIGN KEY (published_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 8. 安装包统一下载审计日志表
CREATE TABLE IF NOT EXISTS download_logs (
    id              VARCHAR(64)  NOT NULL,
    release_id      VARCHAR(64)  NULL,
    version         VARCHAR(32)  NOT NULL DEFAULT '',
    platform        VARCHAR(32)  NOT NULL DEFAULT '',
    file_name       VARCHAR(256) NOT NULL DEFAULT '',
    user_id         VARCHAR(64)  NULL,
    source          VARCHAR(24)  NOT NULL DEFAULT 'website',
    client_ip       VARCHAR(64)  NOT NULL DEFAULT '',
    user_agent      TEXT         NULL,
    machine_id      VARCHAR(64)  NOT NULL DEFAULT '',
    antibot_status  VARCHAR(24)  NOT NULL DEFAULT 'skipped',
    delivery_target VARCHAR(32)  NOT NULL DEFAULT 'cloudfront',
    status          VARCHAR(24)  NOT NULL DEFAULT 'redirected',
    created_at      DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_download_logs_release_time (release_id, created_at),
    KEY idx_download_logs_user_time (user_id, created_at),
    KEY idx_download_logs_ip_time (client_ip, created_at),
    CONSTRAINT fk_download_logs_release FOREIGN KEY (release_id) REFERENCES software_releases (id) ON DELETE SET NULL,
    CONSTRAINT fk_download_logs_user    FOREIGN KEY (user_id)    REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- =============================================================================
-- 幂等初始化默认运营配置
-- =============================================================================

INSERT IGNORE INTO antibot_settings (
    setting_key, enabled, scene_register, scene_login, scene_sms, scene_download, scene_payment,
    provider, challenge_threshold, block_threshold, rate_limit_per_min, auto_flag_user_on_block, policy_json, updated_at
)
VALUES (
    'global', 1, 1, 1, 1, 0, 0,
    'builtin_pow', 50, 85, 60, 1,
    JSON_OBJECT(
        'allowPrivateNetworks', TRUE,
        'blockHeadlessUA', TRUE,
        'powDifficulty', 4,
        'maxFailedPer15m', 10
    ),
    CURRENT_TIMESTAMP(3)
);

INSERT IGNORE INTO payment_destinations (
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
    CURRENT_TIMESTAMP(3), CURRENT_TIMESTAMP(3)
);

INSERT IGNORE INTO software_releases (
    id, version, platform, channel, file_name, file_size_bytes, sha256,
    primary_url, s3_key, mirror_urls_json, require_login, require_antibot, release_notes,
    is_latest, status, published_at, created_at, updated_at
)
VALUES (
    'rel-6.0.0-win-x64', '6.0.0', 'windows_x64', 'stable',
    'HuahuaToolbox-Setup-6.0.0-x64.exe', 0, '',
    '/downloads/HuahuaToolbox-Setup-6.0.0-x64.exe',
    'releases/HuahuaToolbox-Setup-6.0.0-x64.exe',
    JSON_ARRAY(),
    1, 0,
    '花花工具箱 6.0 正式版：统一账号体系、一机一码授权、AWS us-east-2 云端同步与创作者全功能工作台。',
    1, 'published', CURRENT_TIMESTAMP(3), CURRENT_TIMESTAMP(3), CURRENT_TIMESTAMP(3)
);

INSERT IGNORE INTO site_config (config_key, config_json, updated_at)
VALUES (
    'aws_us_east_2_runtime',
    JSON_OBJECT(
        'region', 'us-east-2',
        'regionLabel', 'AWS 美国东部 (俄亥俄 Ohio)',
        'unifiedAccountEnabled', TRUE,
        'requireLoginForDownload', TRUE,
        'antibotDefaultEnabled', TRUE,
        'paymentDestinationRouting', TRUE,
        'installerFileName', 'HuahuaToolbox-Setup-6.0.0-x64.exe'
    ),
    CURRENT_TIMESTAMP(3)
);
