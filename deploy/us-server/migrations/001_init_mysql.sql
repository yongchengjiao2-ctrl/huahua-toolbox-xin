-- =============================================================================
-- 花花工具箱 6.0 · MySQL 8.0 生产建表迁移脚本 (001_init_mysql.sql)
-- 引擎：InnoDB | 字符集：utf8mb4_unicode_ci | 覆盖 9 张核心表与全部唯一索引/外键
-- =============================================================================

SET NAMES utf8mb4;
SET FOREIGN_KEY_CHECKS = 1;

-- 1. 用户主表
CREATE TABLE IF NOT EXISTS users (
    id                   VARCHAR(64)  NOT NULL,
    username             VARCHAR(64)  NOT NULL,
    display_name         VARCHAR(128) NOT NULL,
    phone                VARCHAR(32)  NULL,
    phone_verified       TINYINT(1)   NOT NULL DEFAULT 0,
    avatar_url           VARCHAR(512) NOT NULL DEFAULT '',
    password_hash        VARCHAR(128) NOT NULL DEFAULT '',
    password_salt        VARCHAR(64)  NOT NULL DEFAULT '',
    password_iterations  INT          NOT NULL DEFAULT 100000,
    role                 VARCHAR(16)  NOT NULL DEFAULT 'member',
    status               VARCHAR(16)  NOT NULL DEFAULT 'active',
    token_version        BIGINT       NOT NULL DEFAULT 1,
    registered_via       VARCHAR(32)  NOT NULL DEFAULT 'free_register',
    wechat_bound         TINYINT(1)   NOT NULL DEFAULT 0,
    wechat_nickname      VARCHAR(128) NOT NULL DEFAULT '',
    last_machine_id      VARCHAR(64)  NOT NULL DEFAULT '',
    last_login_ip        VARCHAR(64)  NOT NULL DEFAULT '',
    last_login_at        DATETIME(3)  NULL,
    created_at           DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at           DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_users_username (username),
    UNIQUE KEY uq_users_phone (phone),
    KEY idx_users_status (status),
    KEY idx_users_created_at (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 2. 第三方 OAuth 绑定表（微信 OpenID / UnionID 唯一 + 同用户仅绑一个微信防盗绑）
CREATE TABLE IF NOT EXISTS user_oauth_bindings (
    id          VARCHAR(64)  NOT NULL,
    user_id     VARCHAR(64)  NOT NULL,
    provider    VARCHAR(32)  NOT NULL DEFAULT 'wechat_open',
    open_id     VARCHAR(128) NOT NULL,
    union_id    VARCHAR(128) NULL,
    nickname    VARCHAR(128) NOT NULL DEFAULT '',
    avatar_url  VARCHAR(512) NOT NULL DEFAULT '',
    bound_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at  DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_oauth_provider_openid (provider, open_id),
    UNIQUE KEY uq_oauth_provider_unionid (provider, union_id),
    UNIQUE KEY uq_oauth_provider_user (provider, user_id),
    CONSTRAINT fk_oauth_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 3. 短信验证码表
CREATE TABLE IF NOT EXISTS sms_verification_codes (
    id           VARCHAR(64)  NOT NULL,
    phone        VARCHAR(32)  NOT NULL,
    scene        VARCHAR(24)  NOT NULL,
    code_hash    VARCHAR(128) NOT NULL,
    salt         VARCHAR(64)  NOT NULL,
    client_ip    VARCHAR(64)  NOT NULL DEFAULT '',
    attempts     INT          NOT NULL DEFAULT 0,
    max_attempts INT          NOT NULL DEFAULT 5,
    used         TINYINT(1)   NOT NULL DEFAULT 0,
    invalidated  TINYINT(1)   NOT NULL DEFAULT 0,
    expires_at   DATETIME(3)  NOT NULL,
    created_at   DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_sms_phone_scene_created (phone, scene, created_at),
    KEY idx_sms_ip_created (client_ip, created_at),
    KEY idx_sms_expires_at (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 4. 微信扫码登录会话表
CREATE TABLE IF NOT EXISTS wechat_qr_sessions (
    state                 VARCHAR(128) NOT NULL,
    status                VARCHAR(24)  NOT NULL DEFAULT 'pending',
    mode                  VARCHAR(16)  NOT NULL DEFAULT 'official',
    authorize_url         VARCHAR(1024) NOT NULL DEFAULT '',
    open_id               VARCHAR(128) NOT NULL DEFAULT '',
    union_id              VARCHAR(128) NOT NULL DEFAULT '',
    nickname              VARCHAR(128) NOT NULL DEFAULT '',
    avatar_url            VARCHAR(512) NOT NULL DEFAULT '',
    bind_token            VARCHAR(128) NULL,
    bind_token_used       TINYINT(1)   NOT NULL DEFAULT 0,
    bind_token_expires_at DATETIME(3)  NULL,
    user_id               VARCHAR(64)  NOT NULL DEFAULT '',
    access_token          TEXT         NULL,
    client_channel        VARCHAR(24)  NOT NULL DEFAULT 'web',
    machine_id            VARCHAR(64)  NOT NULL DEFAULT '',
    expires_at            DATETIME(3)  NOT NULL,
    created_at            DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at            DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (state),
    UNIQUE KEY uq_wechat_sessions_bind_token (bind_token),
    KEY idx_wechat_sessions_status_exp (status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 5. 设备机器码主表
CREATE TABLE IF NOT EXISTS machines (
    machine_id         VARCHAR(64)  NOT NULL,
    fingerprint_hash   VARCHAR(128) NOT NULL DEFAULT '',
    device_label       VARCHAR(128) NOT NULL DEFAULT '',
    os_info            VARCHAR(128) NOT NULL DEFAULT '',
    app_version        VARCHAR(32)  NOT NULL DEFAULT '',
    free_total         INT          NOT NULL DEFAULT 3,
    free_used          INT          NOT NULL DEFAULT 0,
    custom_quota       TINYINT(1)   NOT NULL DEFAULT 0,
    status             VARCHAR(16)  NOT NULL DEFAULT 'active',
    bound_license_code VARCHAR(64)  NOT NULL DEFAULT '',
    bound_user_id      VARCHAR(64)  NULL,
    bound_at           DATETIME(3)  NULL,
    last_ip            VARCHAR(64)  NOT NULL DEFAULT '',
    first_seen_at      DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    last_seen_at       DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (machine_id),
    KEY idx_machines_bound_user (bound_user_id),
    KEY idx_machines_status (status),
    CONSTRAINT fk_machines_user FOREIGN KEY (bound_user_id) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 6. 一机一码授权激活码表
CREATE TABLE IF NOT EXISTS license_codes (
    code              VARCHAR(64)  NOT NULL,
    plan_type         VARCHAR(32)  NOT NULL,
    duration_days     INT          NOT NULL DEFAULT 0,
    grant_uses        INT          NOT NULL DEFAULT 0,
    remaining_uses    INT          NOT NULL DEFAULT 0,
    used_uses         INT          NOT NULL DEFAULT 0,
    grant_points      BIGINT       NOT NULL DEFAULT 0,
    grant_tier        VARCHAR(32)  NOT NULL DEFAULT '',
    bound_machine_id  VARCHAR(64)  NULL,
    bound_user_id     VARCHAR(64)  NULL,
    unbind_count      INT          NOT NULL DEFAULT 0,
    max_unbinds       INT          NOT NULL DEFAULT 3,
    revoked           TINYINT(1)   NOT NULL DEFAULT 0,
    benefits_granted  TINYINT(1)   NOT NULL DEFAULT 0,
    note              VARCHAR(512) NOT NULL DEFAULT '',
    activated_at      DATETIME(3)  NULL,
    expires_at        DATETIME(3)  NULL,
    created_at        DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at        DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (code),
    UNIQUE KEY uq_license_bound_machine (bound_machine_id),
    KEY idx_license_bound_user (bound_user_id),
    CONSTRAINT fk_license_machine FOREIGN KEY (bound_machine_id) REFERENCES machines (machine_id) ON DELETE SET NULL,
    CONSTRAINT fk_license_user    FOREIGN KEY (bound_user_id)    REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 7. 网页端 + App 端双端统一支付订单表
CREATE TABLE IF NOT EXISTS payment_orders (
    id                      VARCHAR(64)  NOT NULL,
    merchant_order_no       VARCHAR(64)  NOT NULL,
    user_id                 VARCHAR(64)  NOT NULL,
    product_id              VARCHAR(64)  NOT NULL,
    product_name            VARCHAR(128) NOT NULL,
    provider                VARCHAR(32)  NOT NULL,
    provider_config_version BIGINT       NOT NULL DEFAULT 0,
    checkout_mode           VARCHAR(24)  NOT NULL DEFAULT 'qr_code',
    client_channel          VARCHAR(24)  NOT NULL DEFAULT 'web',
    machine_id              VARCHAR(64)  NOT NULL DEFAULT '',
    amount_fen              BIGINT       NOT NULL DEFAULT 0,
    grant_micros            BIGINT       NOT NULL DEFAULT 0,
    plan_id                 VARCHAR(32)  NOT NULL DEFAULT '',
    status                  VARCHAR(24)  NOT NULL DEFAULT 'pending',
    pay_url                 VARCHAR(1024) NOT NULL DEFAULT '',
    qr_code_url             VARCHAR(1024) NOT NULL DEFAULT '',
    provider_trade_no       VARCHAR(128) NOT NULL DEFAULT '',
    last_error              VARCHAR(512) NOT NULL DEFAULT '',
    expires_at              DATETIME(3)  NULL,
    credited_at             DATETIME(3)  NULL,
    created_at              DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at              DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_payment_orders_merchant_no (merchant_order_no),
    KEY idx_payment_orders_user_created (user_id, created_at),
    KEY idx_payment_orders_channel_status (client_channel, status),
    CONSTRAINT fk_payment_orders_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 8. 积分钱包流水账本表
CREATE TABLE IF NOT EXISTS wallet_ledger (
    id                    VARCHAR(64)  NOT NULL,
    user_id               VARCHAR(64)  NOT NULL,
    entry_type            VARCHAR(24)  NOT NULL,
    delta_micros          BIGINT       NOT NULL,
    sub_after_micros      BIGINT       NOT NULL DEFAULT 0,
    topup_after_micros    BIGINT       NOT NULL DEFAULT 0,
    reserved_after_micros BIGINT       NOT NULL DEFAULT 0,
    scene                 VARCHAR(64)  NOT NULL DEFAULT '',
    reference_id          VARCHAR(128) NOT NULL DEFAULT '',
    note                  VARCHAR(512) NOT NULL DEFAULT '',
    created_at            DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_wallet_ledger_user_created (user_id, created_at),
    KEY idx_wallet_ledger_ref (reference_id),
    CONSTRAINT fk_wallet_ledger_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 9. 建站配置表
CREATE TABLE IF NOT EXISTS site_config (
    config_key  VARCHAR(64) NOT NULL,
    config_json JSON        NOT NULL,
    updated_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (config_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO site_config (config_key, config_json, updated_at)
VALUES (
    'portal_default',
    JSON_OBJECT(
        'siteName', '花花工具箱 6.0 · 云端创作者门户',
        'subtitle', '自由注册 · 微信扫码绑手机 · 网页与客户端统一收银台 · 美国节点高速测试',
        'announcement', '美服测试节点已就绪（HTTP/3 QUIC + 自动 HTTPS）。支持自由注册、微信扫码绑定手机号、网页/App双端同步充值。',
        'downloadWinUrl', '/downloads/HuahuaToolbox-6.0-Windows-x64.exe',
        'downloadMacUrl', '/downloads/HuahuaToolbox-6.0-macOS-arm64.dmg',
        'supportContact', 'support@huahua-toolbox.example',
        'regionTag', 'US-West Testnet',
        'allowFreeRegister', true,
        'requireWeChatPhoneBind', true
    ),
    CURRENT_TIMESTAMP(3)
);
