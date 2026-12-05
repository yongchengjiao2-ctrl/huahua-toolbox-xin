# 花花工具箱 6.0 · 外部账号与一机一码管理服务器开发对接规范 (v1.0)

本文档面向自行开发 **外部账号管理与一机一码授权服务器** 的开发者。花花工具箱 6.0 微内核（`core-engine`）内置了标准化的可插拔外部账号服适配器（`services/core-engine/internal/licensing/remote_adapter.go`），同时 `core-engine --mode server` 本身也是本规范的 **100% 同构标准参考服务器实现**。

只要您的自研服务器（Node.js / Go / Java / Python / PHP 等任意语言）实现本文档定义的 **双向 HMAC-SHA256 签名协议** 与 **5 个核心 REST 接口**，即可在花花工具箱「管理员后台 -> 外部账号管理服务器对接设置」或通过环境变量一键无缝接入。

---

## 1. 整体架构与三种运行模式

```mermaid
flowchart LR
    subgraph Client["客户端工作站 (Windows 桌面壳 + WebView2)"]
        UI["Workspace Web 前端"]
        Shell["Desktop Shell (Win32)"]
        LocalCore["core-engine (--mode local)"]
        Anchor["本机加密高水位锚点\n(%APPDATA%/HuahuaDeviceAnchor)"]
        Shell -- "--machine-id / 进程守护" --> LocalCore
        UI -- "HTTP + X-Huahua-Machine-Id" --> LocalCore
        LocalCore <--> Anchor
    end

    subgraph Modes["可插拔核验适配器 (remote_adapter.go)"]
        Builtin["builtin 模式\n(内置本地/自建核验)"]
        Remote["remote 模式\n(强制对接自研账号服)"]
        Hybrid["hybrid_fallback 模式\n(优先远程 · 断网24h签名租约容灾)"]
    end

    subgraph ExtServer["用户自研外部账号与一机一码服务器"]
        API["REST API 网关\n(双向 HMAC-SHA256 验签)"]
        DB[("MySQL / PostgreSQL\nusers / machines / license_codes / usage_logs")]
        API <--> DB
    end

    LocalCore --> Modes
    Remote -- "HTTPS + 双向 HMAC-SHA256" --> API
    Hybrid -- "HTTPS + 双向 HMAC-SHA256" --> API
```

### 配置方式（环境变量或管理后台持久化）
1. **管理后台可视化配置**：进入 `管理员后台 & 环境设置 -> 外部账号管理服务器对接设置`，填写 `Server URL`、`App ID`、`App Secret`，点击「加密保存」（使用服务端主密钥 `AES-256-GCM` 加密落盘至 `<data-dir>/config/account-server.json`，GET 接口绝不明文回显密钥，仅返回 `******`）。
2. **环境变量注入（优先级高于配置文件）**：
   - `HUAHUA_AUTH_MODE`: `builtin` | `remote` | `hybrid_fallback`（若设置了 `HUAHUA_AUTH_SERVER_URL` 且未指定模式，自动启用 `remote`）
   - `HUAHUA_AUTH_SERVER_URL`: 例如 `https://auth.yourdomain.com`
   - `HUAHUA_AUTH_APP_ID`: 应用标识，例如 `hh_studio_prod`
   - `HUAHUA_AUTH_APP_SECRET`: 双向 HMAC-SHA256 共享密钥（建议 32 位以上高强度随机字符串）

---

## 2. 硬件机器码规范与防重置铁律

### 2.1 机器码格式
- **规范格式**：`HHM-XXXX-XXXX-XXXX-XXXX`（总长 23 字符，`HHM-` 前缀 + 4 组 4 位大写字母/数字 `A-Z0-9`）
- **校验正则**：`^HHM-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$`
- **硬件指纹摘要 (`fingerprintHash`)**：64 位小写十六进制 `SHA-256` 摘要。

### 2.2 硬件特征采集与防伪造规则
1. **Windows 原生毫秒级采集（`<5ms`，零重型 WMI 挂起风险）**：
   - 注册表 `HKLM\SOFTWARE\Microsoft\Cryptography\MachineGuid`（Win32 `RegOpenKeyExW` + `KEY_WOW64_64KEY` 原生读取，`reg query` 超时平滑回退）
   - 系统盘卷序列号（`kernel32!GetVolumeInformationW`）
   - CPU 与主板特征（`HKLM\HARDWARE\DESCRIPTION\System\CentralProcessor\0` 与 `BIOS`）
   - 拼接应用专属盐值计算 `SHA-256` 生成唯一稳定 `machineId`。
2. **`--mode local` 防伪造与防清缓存铁律**：
   - 本机模式下始终以内核原生采集的物理 `machineId` 为准，**完全忽略前端伪造的 `X-Huahua-Machine-Id` 请求头或请求体字段**。
   - 除项目 `data-dir` 外，内核在独立机器锚点目录写入 `AES-256-GCM + HMAC-SHA256` 双重保护的 `hw_trial_anchor_v6.sig`，记录 `maxUsedFreeTrials` 高水位线。**即便用户彻底删除软件数据目录或注册切换新账号，已消耗的本机免费试用次数绝不重置；若篡改锚点文件，验签失败直接锁定免费次数为 0**。
3. **`--mode server` 多客户端接入规则**：
   - 服务端从请求体 `machineId` 或请求头 `X-Huahua-Machine-Id` 提取客户端机器码并严格校验正则格式（格式非法直接返回 `400 INVALID_MACHINE_ID`）。

---

## 3. 一机一码状态机与每机免费次数判定优先级

```mermaid
stateDiagram-v2
    [*] --> Unactivated: 制码生成 (boundMachineId = "")
    Unactivated --> BoundMachineA: 机器A首次调用 /activate (原子1:1强绑定)
    BoundMachineA --> BoundMachineA: 机器A重装/重登调用 /activate (同机恢复 recovered=true)
    BoundMachineA --> RejectedMismatch: 机器B调用 /activate 或持该码调用功能 (403 MACHINE_MISMATCH)
    RejectedMismatch --> BoundMachineA: 原绑定保持不变
    BoundMachineA --> Unactivated: 管理员调用 /admin/licenses/unbind (清空boundMachineId, unbindCount++)
    BoundMachineA --> Expired: 当前时间 >= expiresAt 或按次包 remainingUses == 0
    BoundMachineA --> Revoked: 管理员吊销 (revoked = true)
```

### 受控功能统一准入闸门 (`CheckAndConsumeAccess`) 判定顺位
1. **设备冻结拦截**：若 `machine.status == "frozen"` -> 拒绝并返回 `403 MACHINE_FROZEN`。
2. **单机账号与异机核验**：
   - 若开启 `enforceSingleMachinePerAccount` 且当前账号已绑定其他机器 -> 拒绝并返回 `403 ACCOUNT_MACHINE_BOUND`。
   - 若传入的激活码或当前账号名下生效的一机一码绑定在其他设备 -> 拒绝并返回 `403 MACHINE_MISMATCH`。
3. **正式授权放行（不扣每机免费次数）**：
   - 当前 `machineId` 已绑定未过期、未吊销的一机一码（若为 `uses_pack` 次数包则原子扣减 `1` 次授权余量）；
   - 或当前账号拥有有效付费会员等级（`pro_monthly` / `pro_yearly` / `studio_flagship`）或真实充值积分余额。
4. **每机免费试用扣减**：
   - 检查该 `machineId` 的 `freeRemaining > 0` -> 原子扣减 `1` 次免费次数（同 `machineId` 下切换任意账号共享同一免费池！支持 `idempotencyKey` 幂等防重扣），放行并返回最新 `freeRemaining`。
5. **试用耗尽拦截**：
   - 当 `freeRemaining <= 0` 且无有效授权 -> 返回 `402 Payment Required`（`errorCode: "TRIAL_EXHAUSTED"`），前端自动弹出「设备授权与一机一码中心」引导激活或充值。

---

## 4. 双向 HMAC-SHA256 防篡改签名算法（核心必读）

为防止中间人抓包改包或本地 Hosts 劫持伪造 `"activated": true` 响应，客户端与外部账号服务器之间采用 **请求 + 响应双向 HMAC-SHA256 强制验签**。**客户端绝不信任任何缺少响应签名或签名不匹配的返回包！**

### 4.1 客户端请求签名（Client -> Server）

客户端在每个 HTTP 请求头中附带：
- `X-Huahua-App-Id`: `<appId>`
- `X-Huahua-Timestamp`: 当前 Unix 秒级时间戳字符串，如 `"1764900000"`（服务端需校验与当前时间偏差不超过 `±300` 秒）
- `X-Huahua-Nonce`: 32 位随机十六进制字符串（服务端建议在 5 分钟窗口内做防重放缓存）
- `X-Huahua-Signature`: 64 位小写十六进制签名，计算公式如下：

```text
bodySha256 = lowercase_hex(SHA256(rawRequestBodyBytes))
// 注：GET 请求无请求体时 rawRequestBodyBytes 为空字节数组 ""，
// 其 SHA256 固定为 e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855

canonicalRequest = UPPERCASE(httpMethod) + "\n"
                 + requestPathWithQuery + "\n"
                 + timestamp + "\n"
                 + nonce + "\n"
                 + bodySha256

X-Huahua-Signature = lowercase_hex(HMAC_SHA256(appSecret, canonicalRequest))
```
> **注意 `requestPathWithQuery`**：若 URL 无查询参数则为路径本身（如 `/api/v1/license/activate`）；若有查询参数则包含 `?` 及原始查询串（如 `/api/v1/license/status?machineId=HHM-1234-5678-ABCD-EF01&userId=usr_01`）。

### 4.2 服务端响应签名（Server -> Client · 强绑定请求 `reqNonce` 防重放）

您的服务器在返回 **任何 HTTP 状态码（包括 `200`、`401`、`402`、`403`、`404`）** 时，必须在 HTTP 响应头中附带以下三个签名头，并将客户端本次请求头中的 `X-Huahua-Nonce`（即 `reqNonce`）一并纳入响应签名原文（同时客户端对 `respNonce` 做窗口去重，彻底杜绝中间人重放历史响应包）：
- `X-Huahua-Timestamp`: 服务端当前 Unix 秒级时间戳字符串
- `X-Huahua-Nonce`: 服务端生成的全新随机字符串（`respNonce`）
- `X-Huahua-Signature`: 64 位小写十六进制响应签名，计算公式如下：

```text
respBodySha256 = lowercase_hex(SHA256(rawResponseBodyBytes))
reqNonce       = 客户端本次请求头 X-Huahua-Nonce 的原值

canonicalResponse = string(httpStatusCode) + "\n"
                  + requestPathWithQuery + "\n"
                  + reqNonce + "\n"
                  + respTimestamp + "\n"
                  + respNonce + "\n"
                  + respBodySha256

X-Huahua-Signature = lowercase_hex(HMAC_SHA256(appSecret, canonicalResponse))
```

---

## 5. 标准 REST API 接口定义与 JSON 示例

### 5.1 设备握手与配额同步：`POST /api/v1/license/handshake`

**请求体：**
```json
{
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "fingerprintHash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
  "appVersion": "6.0.0",
  "osInfo": "windows/amd64",
  "userId": "usr_7a91c02b",
  "deviceLabel": "STUDIO-WORKSTATION-01"
}
```

**成功响应 (`200 OK`)：**
```json
{
  "ok": true,
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "status": "active",
  "freeTotal": 10,
  "freeUsed": 3,
  "freeRemaining": 7,
  "activated": false,
  "machine": {
    "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
    "freeTotal": 10,
    "freeUsed": 3,
    "freeRemaining": 7,
    "status": "active",
    "firstSeenAt": "2026-12-01T08:00:00Z",
    "lastSeenAt": "2026-12-05T08:30:00Z",
    "deviceLabel": "STUDIO-WORKSTATION-01"
  },
  "signedVoucher": "HHLV1.eyJtYWNoaW5lSWQiOi...",
  "serverTime": "2026-12-05T08:30:00Z"
}
```

### 5.2 外部账号密码 + 机器码联合登录：`POST /api/v1/auth/external-login`

**请求体：**
```json
{
  "username": "director_chen",
  "password": "PlaintextPasswordOverHTTPS",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "deviceLabel": "STUDIO-WORKSTATION-01"
}
```

**成功响应 (`200 OK`)：**
```json
{
  "ok": true,
  "userId": "usr_chen_001",
  "username": "director_chen",
  "displayName": "陈导演",
  "role": "member",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A"
}
```

**账号已绑定其他电脑拦截响应 (`403 Forbidden`)：**
```json
{
  "ok": false,
  "errorCode": "ACCOUNT_MACHINE_BOUND",
  "error": "该账号已绑定设备 HHM-1111-2222-3333-4444，当前已开启单机登录保护，请联系管理员解绑换机",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A"
}
```

### 5.3 一机一码绑定激活：`POST /api/v1/license/activate`

**请求体：**
```json
{
  "code": "HHCODE-9K4P-7W2M-3X8Q",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "userId": "usr_chen_001",
  "deviceLabel": "STUDIO-WORKSTATION-01"
}
```

**成功响应 (`200 OK`)：**
```json
{
  "ok": true,
  "activated": true,
  "recovered": false,
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "license": {
    "code": "HHCODE-9K4P-7W2M-3X8Q",
    "planType": "days_365",
    "durationDays": 365,
    "grantUses": 0,
    "grantPoints": 500,
    "grantTier": "pro_yearly",
    "boundMachineId": "HHM-8F3A-92C1-4D0E-7B6A",
    "boundUserId": "usr_chen_001",
    "activatedAt": "2026-12-05T08:35:00Z",
    "expiresAt": "2027-12-05T08:35:00Z",
    "unbindCount": 0,
    "maxUnbinds": 3,
    "revoked": false
  }
}
```

**异机激活拦截响应 (`403 Forbidden`)：**
```json
{
  "ok": false,
  "errorCode": "MACHINE_MISMATCH",
  "code": "MACHINE_MISMATCH",
  "error": "该激活码已绑定其他设备，遵循一机一码规则，请联系管理员解绑换机",
  "machineId": "HHM-BBBB-CCCC-DDDD-9999"
}
```

### 5.4 受控功能准入核验与原子扣次：`POST /api/v1/license/consume`

**请求体：**
```json
{
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "userId": "usr_chen_001",
  "featureId": "editing.roughcut_run",
  "idempotencyKey": "req_20261205_0009182"
}
```

**成功响应 (`200 OK`)：**
```json
{
  "ok": true,
  "receiptId": "rcpt_try_84ab19c02f11",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "featureId": "editing.roughcut_run",
  "accessType": "free_trial",
  "activated": false,
  "freeTotal": 10,
  "freeUsed": 4,
  "freeRemaining": 6,
  "idempotentReplay": false
}
```

**免费次数用尽响应 (`402 Payment Required`)：**
```json
{
  "ok": false,
  "errorCode": "TRIAL_EXHAUSTED",
  "code": "TRIAL_EXHAUSTED",
  "error": "本机免费试用次数已用完（10/10 次），请激活一机一码授权码或开通会员充值",
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "freeTotal": 10,
  "freeUsed": 10,
  "freeRemaining": 0
}
```

### 5.5 查询机器与授权状态：`GET /api/v1/license/status?machineId=HHM-...&userId=...`

**成功响应 (`200 OK`)：**
```json
{
  "ok": true,
  "machineId": "HHM-8F3A-92C1-4D0E-7B6A",
  "activated": true,
  "accessLabel": "已激活·一机一码",
  "freeTotal": 10,
  "freeUsed": 4,
  "freeRemaining": 6,
  "policy": {
    "defaultMachineFreeUses": 10,
    "enforceSingleMachinePerAccount": false
  }
}
```

### 5.6 内置管理员管理接口一览（`admin` 角色 JWT 鉴权）
- `POST /api/v1/admin/licenses/generate`：批量生成一机一码激活卡密（支持 `perpetual` / `days_30` / `days_365` / `uses_pack` 及附赠会员/积分）
- `GET /api/v1/admin/licenses/list`：拉取全部激活码、绑定机器码、机器免费配额台账、单机账号锁及消费日志
- `POST /api/v1/admin/licenses/unbind`：按 `code`、`machineId` 或 `userId` 一键解绑换机或吊销
- `POST /api/v1/admin/licenses/machine-quota`：修改全局 `defaultMachineFreeUses`、开关 `enforceSingleMachinePerAccount`、单独增减/重置/冻结指定 `machineId`
- `GET / POST /api/v1/admin/account-server/config`：读取（脱敏掩码 `******`）或加密保存外部账号服配置
- `POST /api/v1/admin/account-server/test`：一键发起真实双向 HMAC-SHA256 握手联调测试并测量延迟

---

## 6. 标准错误码对照表

| 错误码 (`errorCode`) | HTTP 状态码 | 触发场景说明 | 前端行为 |
| :--- | :---: | :--- | :--- |
| `TRIAL_EXHAUSTED` | `402` | 本机免费试用次数已耗尽（`freeRemaining <= 0`）且未激活一机一码/付费会员 | 自动弹出「设备授权与一机一码中心」引导激活或充值 |
| `MACHINE_MISMATCH` | `403` | 激活码已绑定 `Machine-A`，`Machine-B` 尝试激活或跨机盗用该授权凭证 | 自动弹窗提示一机一码冲突，引导联系管理员解绑换机 |
| `ACCOUNT_MACHINE_BOUND` | `403` | 开启单机账号锁后，账号尝试在非首次绑定的新电脑登录或调用 | 拦截登录/调用并提示账号已绑定原设备 |
| `MACHINE_FROZEN` | `403` | 该物理机器码已被管理员在后台冻结（`status = "frozen"`） | 弹窗提示设备已被冻结禁用 |
| `SIGNATURE_INVALID` | `403` | 请求或响应 HMAC-SHA256 签名缺失、不匹配、时间戳超 `±300s` 或 Nonce 重放 | 严格拒绝信任，阻断抓包篡改与伪造响应 |
| `INVALID_MACHINE_ID` | `400` | 客户端上报的 `machineId` 不符合 `HHM-XXXX-XXXX-XXXX-XXXX` 格式 | 提示设备标识格式异常 |
| `LICENSE_NOT_FOUND` | `404` / `400` | 提交的一机一码卡密不存在或格式错误 | 提示核对激活码 |
| `LICENSE_EXPIRED` | `403` | 一机一码授权已超过 `expiresAt` 有效期 | 提示续费或更换新激活码 |
| `LICENSE_REVOKED` | `403` | 一机一码已被管理员吊销封禁 | 提示卡密已失效 |

---

## 7. 数据库建表 SQL（MySQL 8.0 & PostgreSQL 15+）

### 7.1 MySQL 8.0 建表脚本

```sql
CREATE TABLE users (
    id VARCHAR(64) PRIMARY KEY,
    username VARCHAR(64) NOT NULL UNIQUE,
    display_name VARCHAR(128) NOT NULL,
    password_hash VARCHAR(256) NOT NULL,
    password_salt VARCHAR(128) NOT NULL,
    role VARCHAR(32) NOT NULL DEFAULT 'member',
    status VARCHAR(32) NOT NULL DEFAULT 'active',
    bound_machine_id VARCHAR(32) NULL,
    unbind_count INT NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    INDEX idx_users_bound_machine (bound_machine_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE machines (
    machine_id VARCHAR(32) PRIMARY KEY,
    fingerprint_hash CHAR(64) NOT NULL DEFAULT '',
    free_total INT NOT NULL DEFAULT 10,
    free_used INT NOT NULL DEFAULT 0,
    bound_license_code VARCHAR(64) NULL,
    bound_user_id VARCHAR(64) NULL,
    bound_at DATETIME NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    device_label VARCHAR(128) NOT NULL DEFAULT '',
    os_info VARCHAR(64) NOT NULL DEFAULT '',
    last_ip VARCHAR(64) NOT NULL DEFAULT '',
    first_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    INDEX idx_machines_license (bound_license_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE license_codes (
    code VARCHAR(64) PRIMARY KEY,
    plan_type VARCHAR(32) NOT NULL DEFAULT 'days_365',
    duration_days INT NOT NULL DEFAULT 365,
    grant_uses INT NOT NULL DEFAULT 0,
    used_uses INT NOT NULL DEFAULT 0,
    remaining_uses INT NOT NULL DEFAULT 0,
    grant_points BIGINT NOT NULL DEFAULT 0,
    grant_tier VARCHAR(32) NOT NULL DEFAULT '',
    bound_machine_id VARCHAR(32) NULL,
    bound_user_id VARCHAR(64) NULL,
    activated_at DATETIME NULL,
    expires_at DATETIME NULL,
    unbind_count INT NOT NULL DEFAULT 0,
    max_unbinds INT NOT NULL DEFAULT 3,
    revoked TINYINT(1) NOT NULL DEFAULT 0,
    revoke_reason VARCHAR(255) NOT NULL DEFAULT '',
    note VARCHAR(255) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    INDEX idx_license_machine (bound_machine_id),
    INDEX idx_license_user (bound_user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE usage_logs (
    id VARCHAR(64) PRIMARY KEY,
    machine_id VARCHAR(32) NOT NULL,
    user_id VARCHAR(64) NOT NULL DEFAULT '',
    feature_id VARCHAR(64) NOT NULL,
    access_type VARCHAR(32) NOT NULL,
    license_code VARCHAR(64) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(128) NULL,
    free_remaining INT NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE KEY uk_machine_idem (machine_id, user_id, feature_id, idempotency_key),
    INDEX idx_usage_machine_time (machine_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 7.2 PostgreSQL 15+ 建表脚本

```sql
CREATE TABLE users (
    id VARCHAR(64) PRIMARY KEY,
    username VARCHAR(64) NOT NULL UNIQUE,
    display_name VARCHAR(128) NOT NULL,
    password_hash VARCHAR(256) NOT NULL,
    password_salt VARCHAR(128) NOT NULL,
    role VARCHAR(32) NOT NULL DEFAULT 'member',
    status VARCHAR(32) NOT NULL DEFAULT 'active',
    bound_machine_id VARCHAR(32),
    unbind_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE machines (
    machine_id VARCHAR(32) PRIMARY KEY,
    fingerprint_hash VARCHAR(64) NOT NULL DEFAULT '',
    free_total INT NOT NULL DEFAULT 10,
    free_used INT NOT NULL DEFAULT 0,
    bound_license_code VARCHAR(64),
    bound_user_id VARCHAR(64),
    bound_at TIMESTAMPTZ,
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    device_label VARCHAR(128) NOT NULL DEFAULT '',
    os_info VARCHAR(64) NOT NULL DEFAULT '',
    last_ip VARCHAR(64) NOT NULL DEFAULT '',
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE license_codes (
    code VARCHAR(64) PRIMARY KEY,
    plan_type VARCHAR(32) NOT NULL DEFAULT 'days_365',
    duration_days INT NOT NULL DEFAULT 365,
    grant_uses INT NOT NULL DEFAULT 0,
    used_uses INT NOT NULL DEFAULT 0,
    remaining_uses INT NOT NULL DEFAULT 0,
    grant_points BIGINT NOT NULL DEFAULT 0,
    grant_tier VARCHAR(32) NOT NULL DEFAULT '',
    bound_machine_id VARCHAR(32),
    bound_user_id VARCHAR(64),
    activated_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    unbind_count INT NOT NULL DEFAULT 0,
    max_unbinds INT NOT NULL DEFAULT 3,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    revoke_reason VARCHAR(255) NOT NULL DEFAULT '',
    note VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE usage_logs (
    id VARCHAR(64) PRIMARY KEY,
    machine_id VARCHAR(32) NOT NULL,
    user_id VARCHAR(64) NOT NULL DEFAULT '',
    feature_id VARCHAR(64) NOT NULL,
    access_type VARCHAR(32) NOT NULL,
    license_code VARCHAR(64) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(128),
    free_remaining INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (machine_id, user_id, feature_id, idempotency_key)
);
```

---

## 8. 最小可运行对接服务器示例

### 8.1 Node.js 零依赖可直接运行示例 (`server.mjs`)

保存为 `server.mjs` 后执行 `node server.mjs` 即可启动端口 `9090`，并在花花工具箱后台填入 `http://127.0.0.1:9090`、`App ID = hh_demo_app`、`App Secret = my_super_secret_2026` 一键握手通过：

```javascript
import http from "node:http";
import crypto from "node:crypto";

const APP_ID = process.env.HUAHUA_AUTH_APP_ID || "hh_demo_app";
const APP_SECRET = process.env.HUAHUA_AUTH_APP_SECRET || "my_super_secret_2026";
const DEFAULT_FREE_USES = 10;

const machines = new Map(); // machineId -> { freeTotal, freeUsed, status, boundLicenseCode }
const licenses = new Map([
  ["HHCODE-NODE-2026-0001", { code: "HHCODE-NODE-2026-0001", planType: "perpetual", boundMachineId: "" }],
]);
const idempotency = new Map();

function sha256Hex(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

function hmacHex(secret, text) {
  return crypto.createHmac("sha256", secret).update(text).digest("hex");
}

function sendSignedJson(req, res, statusCode, data) {
  const raw = Buffer.from(JSON.stringify(data), "utf8");
  const reqNonce = String(req.headers["x-huahua-nonce"] || "").trim();
  const respTs = String(Math.floor(Date.now() / 1000));
  const respNonce = crypto.randomBytes(16).toString("hex");
  const pathWithQuery = req.url || "/";
  const sig = hmacHex(
    APP_SECRET,
    `${statusCode}\n${pathWithQuery}\n${reqNonce}\n${respTs}\n${respNonce}\n${sha256Hex(raw)}`
  );
  res.writeHead(statusCode, {
    "Content-Type": "application/json; charset=utf-8",
    "X-Huahua-Timestamp": respTs,
    "X-Huahua-Nonce": respNonce,
    "X-Huahua-Signature": sig,
  });
  res.end(raw);
}

function getMachine(machineId) {
  if (!machines.has(machineId)) {
    machines.set(machineId, { machineId, freeTotal: DEFAULT_FREE_USES, freeUsed: 0, status: "active", boundLicenseCode: "" });
  }
  const m = machines.get(machineId);
  m.freeRemaining = Math.max(0, m.freeTotal - m.freeUsed);
  return m;
}

http.createServer(async (req, res) => {
  const chunks = [];
  for await (const c of req) chunks.push(c);
  const bodyBuf = Buffer.concat(chunks);

  const inAppId = req.headers["x-huahua-app-id"] || "";
  const inTs = req.headers["x-huahua-timestamp"] || "";
  const inNonce = req.headers["x-huahua-nonce"] || "";
  const inSig = String(req.headers["x-huahua-signature"] || "").toLowerCase();

  const expectedSig = hmacHex(APP_SECRET, `${req.method.toUpperCase()}\n${req.url}\n${inTs}\n${inNonce}\n${sha256Hex(bodyBuf)}`);
  if (inAppId !== APP_ID || Math.abs(Date.now() / 1000 - Number(inTs)) > 300 || inSig !== expectedSig) {
    return sendSignedJson(req, res, 403, { ok: false, errorCode: "SIGNATURE_INVALID", error: "HMAC-SHA256 签名校验失败" });
  }

  const body = bodyBuf.length ? JSON.parse(bodyBuf.toString("utf8")) : {};
  const urlObj = new URL(req.url, "http://localhost");

  if (req.method === "POST" && urlObj.pathname === "/api/v1/license/handshake") {
    const m = getMachine(body.machineId);
    return sendSignedJson(req, res, 200, {
      ok: true,
      machineId: m.machineId,
      status: m.status,
      freeTotal: m.freeTotal,
      freeUsed: m.freeUsed,
      freeRemaining: m.freeRemaining,
      activated: Boolean(m.boundLicenseCode),
      machine: m,
      serverTime: new Date().toISOString(),
    });
  }

  if (req.method === "POST" && urlObj.pathname === "/api/v1/auth/external-login") {
    return sendSignedJson(req, res, 200, {
      ok: true,
      userId: "usr_" + body.username,
      username: body.username,
      displayName: body.username,
      role: "member",
      machineId: body.machineId,
    });
  }

  if (req.method === "POST" && urlObj.pathname === "/api/v1/license/activate") {
    const lic = licenses.get(String(body.code || "").toUpperCase());
    if (!lic) return sendSignedJson(req, res, 404, { ok: false, errorCode: "LICENSE_NOT_FOUND", error: "激活码不存在" });
    if (lic.boundMachineId && lic.boundMachineId !== body.machineId) {
      return sendSignedJson(req, res, 403, { ok: false, errorCode: "MACHINE_MISMATCH", error: "该激活码已绑定其他设备，遵循一机一码规则" });
    }
    const recovered = lic.boundMachineId === body.machineId;
    lic.boundMachineId = body.machineId;
    const m = getMachine(body.machineId);
    m.boundLicenseCode = lic.code;
    return sendSignedJson(req, res, 200, { ok: true, activated: true, recovered, machineId: m.machineId, license: lic, machine: m });
  }

  if (req.method === "POST" && urlObj.pathname === "/api/v1/license/consume") {
    const m = getMachine(body.machineId);
    if (m.status === "frozen") return sendSignedJson(req, res, 403, { ok: false, errorCode: "MACHINE_FROZEN", error: "设备已冻结" });
    const idemKey = body.idempotencyKey ? `${body.machineId}::${body.userId || ""}::${body.featureId || ""}::${body.idempotencyKey}` : "";
    if (idemKey && idempotency.has(idemKey)) {
      return sendSignedJson(req, res, 200, { ...idempotency.get(idemKey), idempotentReplay: true });
    }
    if (m.boundLicenseCode) {
      const out = { ok: true, receiptId: "rcpt_" + Date.now(), machineId: m.machineId, featureId: body.featureId, accessType: "license", activated: true, freeTotal: m.freeTotal, freeUsed: m.freeUsed, freeRemaining: m.freeRemaining };
      if (idemKey) idempotency.set(idemKey, out);
      return sendSignedJson(req, res, 200, out);
    }
    if (m.freeRemaining > 0) {
      m.freeUsed += 1;
      m.freeRemaining = Math.max(0, m.freeTotal - m.freeUsed);
      const out = { ok: true, receiptId: "rcpt_" + Date.now(), machineId: m.machineId, featureId: body.featureId, accessType: "free_trial", activated: false, freeTotal: m.freeTotal, freeUsed: m.freeUsed, freeRemaining: m.freeRemaining };
      if (idemKey) idempotency.set(idemKey, out);
      return sendSignedJson(req, res, 200, out);
    }
    return sendSignedJson(req, res, 402, { ok: false, errorCode: "TRIAL_EXHAUSTED", error: "本机免费试用次数已用完", machineId: m.machineId, freeTotal: m.freeTotal, freeUsed: m.freeUsed, freeRemaining: 0 });
  }

  if (req.method === "GET" && urlObj.pathname === "/api/v1/license/status") {
    const m = getMachine(urlObj.searchParams.get("machineId") || "");
    return sendSignedJson(req, res, 200, {
      ok: true,
      machineId: m.machineId,
      activated: Boolean(m.boundLicenseCode),
      accessLabel: m.boundLicenseCode ? "已激活·一机一码" : `免费试用剩余 ${m.freeRemaining}/${m.freeTotal} 次`,
      freeTotal: m.freeTotal,
      freeUsed: m.freeUsed,
      freeRemaining: m.freeRemaining,
      machine: m,
    });
  }

  sendSignedJson(req, res, 404, { ok: false, error: "route not found" });
}).listen(9090, () => console.log("Huahua External Account & License Server listening on http://127.0.0.1:9090"));
```

### 8.2 Go 标准库双向签名验签核心代码片段

```go
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func SignRequestHMAC(secret, method, pathWithQuery, ts, nonce string, body []byte) string {
	bodySum := sha256.Sum256(body)
	canonical := strings.ToUpper(method) + "\n" + pathWithQuery + "\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(bodySum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func SignResponseHMAC(secret string, statusCode int, pathWithQuery, reqNonce, respTs, respNonce string, body []byte) string {
	bodySum := sha256.Sum256(body)
	canonical := strconv.Itoa(statusCode) + "\n" + pathWithQuery + "\n" + strings.TrimSpace(reqNonce) + "\n" + respTs + "\n" + respNonce + "\n" + hex.EncodeToString(bodySum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyClientRequest(r *http.Request, body []byte, expectedAppID, appSecret string) bool {
	if r.Header.Get("X-Huahua-App-Id") != expectedAppID {
		return false
	}
	tsStr := r.Header.Get("X-Huahua-Timestamp")
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || abs64(time.Now().Unix()-ts) > 300 {
		return false
	}
	expected := SignRequestHMAC(appSecret, r.Method, r.URL.RequestURI(), tsStr, r.Header.Get("X-Huahua-Nonce"), body)
	actual := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Huahua-Signature")))
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

func WriteSignedJSONResponse(w http.ResponseWriter, r *http.Request, statusCode int, respBody []byte, appSecret string) {
	reqNonce := strings.TrimSpace(r.Header.Get("X-Huahua-Nonce"))
	respTs := strconv.FormatInt(time.Now().Unix(), 10)
	respNonce := strconv.FormatInt(time.Now().UnixNano(), 36)
	sig := SignResponseHMAC(appSecret, statusCode, r.URL.RequestURI(), reqNonce, respTs, respNonce, respBody)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Huahua-Timestamp", respTs)
	w.Header().Set("X-Huahua-Nonce", respNonce)
	w.Header().Set("X-Huahua-Signature", sig)
	w.WriteHeader(statusCode)
	_, _ = w.Write(respBody)
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
```
