# 花花工具箱 6.0 · 美国测试服务器一键建站与上线指南

本套件专为**先在美国云服务器测试上线**、**免 ICP 备案绑定域名自动 HTTPS**、**自由注册 + 数据库 + 微信扫码强制绑手机 + 网页/App 双端统一支付** 打造。前台和后台采用纯 REST API 解耦设计，你可以先用内置测试页面跑通全流程，日后随时自由替换成 Next.js / Vue / React 定制官网与管理后台。

---

## 一、美国测试服务器选购建议（跨境低延迟）

- **推荐地域**：美西 **洛杉矶（Los Angeles）** 或 **圣何塞（San Jose）**（直连中国大陆延迟约 130~170ms，远优于美东）。
- **推荐线路**：优先选择含 **CN2 GIA / AS9929 / CMIN2** 优化回程的 VPS（或搭配 Cloudflare CDN）；本脚本会自动开启 **Linux TCP BBR + Caddy HTTP/3 QUIC (UDP 443)**，大幅改善跨境丢包。
- **最低配置**：2 vCPU / 2 GB RAM / 40 GB SSD / Ubuntu 22.04 LTS 或 Ubuntu 24.04 LTS 或 Debian 12。
- **云商安全组放行**：务必在云控制台防火墙放行 `22/TCP`、`80/TCP`、`443/TCP`、`443/UDP`（HTTP/3 QUIC 必备）。

---

## 二、5 分钟完成美服建站（含免备案自动 HTTPS）

### 1. 绑定域名 DNS（免备案）
在你的域名服务商（Cloudflare / Namecheap / 阿里云海外 DNS 等）添加一条 **A 记录**：
- 主机记录：`test`（或 `@`）
- 记录类型：`A`
- 记录值：你的美国服务器公网 IPv4 地址
- ⚠️ 若使用 Cloudflare，**首次签发 Let's Encrypt 证书期间建议先设为灰色云朵（DNS Only）**，证书签发成功后再按需开启小黄云。

### 2. 登录美国服务器准备环境
```bash
# 安装 Docker 与 Compose v2
curl -fsSL https://get.docker.com | sh
sudo systemctl enable --now docker
```

### 3. 配置环境变量并生成高强度随机密钥
```bash
cd /opt/huahua-toolbox/deploy/us-server
cp .env.us-server.example .env.us-server

# 生成随机强密钥（复制粘贴到 .env.us-server 对应项）
openssl rand -hex 16   # 用作 POSTGRES_PASSWORD
openssl rand -hex 32   # 用作 HUAHUA_MASTER_KEY
openssl rand -hex 32   # 用作 HUAHUA_JWT_SECRET
openssl rand -hex 32   # 用作 HUAHUA_S2S_APP_SECRET

nano .env.us-server
```
重点填写：
- `HUAHUA_DOMAIN=test.yourdomain.com`
- `ACME_EMAIL=你的邮箱`
- `HUAHUA_PUBLIC_URL=https://test.yourdomain.com`
- `POSTGRES_PASSWORD` / `HUAHUA_ADMIN_PASSWORD` / `HUAHUA_MASTER_KEY` / `HUAHUA_JWT_SECRET`

> `HUAHUA_ADMIN_PASSWORD` 只在管理员账号首次创建时生效，之后重启不会重置密码。忘记密码时改成新密码，并加上 `HUAHUA_ADMIN_PASSWORD_RESET=1` 重启一次，登录后删掉。

> **初期无微信开放平台资质 & 无短信通道怎么快速测试？**  
> 在测试阶段可将 `.env.us-server` 中临时设置：
> - `HUAHUA_SMS_DEV_ECHO=true`（界面会提示本次测试验证码）
> - `HUAHUA_WECHAT_DEV_MOCK=true`（微信扫码页会显示「美服测试：模拟微信扫码确认」按钮）
> **正式对外运营前，务必把这两项改回 `false`！**

### 4. 一键部署（自动开启 BBR + 初始化数据库 + 自动申请 HTTPS 证书）
```bash
chmod +x deploy-us.sh
sudo ./deploy-us.sh
```
部署完成后即可直接访问：
- 前台测试官网：`https://test.yourdomain.com/portal`
- 后台管理骨架：`https://test.yourdomain.com/portal/admin`（需管理员 JWT 登录，未登录自动 401，普通用户 403）
- 云端工作台：`https://test.yourdomain.com/`

---

## 三、数据库表结构与多数据库切换指南

`deploy/us-server/migrations/` 提供 3 大主流数据库完整建表 DDL（覆盖 9 张核心表与全部唯一索引/外键约束）：

| 数据库 | 迁移脚本 | 自动初始化方式 |
| --- | --- | --- |
| **PostgreSQL 16**（美服推荐） | `migrations/001_init_postgres.sql` | `docker-compose.us-server.yml` 已自动挂载至 `/docker-entrypoint-initdb.d/` |
| **MySQL 8.0** | `migrations/001_init_mysql.sql` | `mysql -u root -p huahua_toolbox < migrations/001_init_mysql.sql` |
| **SQLite 3** | `migrations/001_init_sqlite.sql` | `sqlite3 huahua.db < migrations/001_init_sqlite.sql` |

**覆盖的 9 张核心表**：
1. `users`（自由注册用户、`username` 与 `phone` 全局唯一、PBKDF2 密码哈希）
2. `user_oauth_bindings`（微信 `open_id`、`union_id` 唯一 + `(provider, user_id)` 唯一防盗绑）
3. `sms_verification_codes`（HMAC 加密验证码、60 秒冷却、5 次输错自动作废）
4. `wechat_qr_sessions`（扫码状态机与 10 分钟一次性 `bind_token`）
5. `machines`（一机一码设备指纹与免费体验高水位计数）
6. `license_codes`（一机一码激活码，非空 `bound_machine_id` 全局唯一）
7. `payment_orders`（网页端 `web` + 客户端 `desktop_app` 双端统一订单）
8. `wallet_ledger`（积分与会员微积分无损流水账本）
9. `site_config`（建站名称、公告、安装包链接、注册开关配置）

> **零外网依赖说明**：`core-engine` 默认离线编译内置并发安全事务型 WAL 存储引擎（`local_store`），开箱零配置即可稳定运行；当你需要在生产环境直连 PostgreSQL / MySQL 驱动时，仅需在有外网构建环境中引入标准 `database/sql` 驱动（如 `_ "github.com/jackc/pgx/v5/stdlib"` 或 `_ "github.com/go-sql-driver/mysql"`）并设置 `HUAHUA_DB_DRIVER=postgres` + `HUAHUA_DB_DSN`，`usportal.SQLStoreAdapter` 将自动接管零业务代码修改！

---

## 四、微信开放平台扫码登录 & 强制绑手机配置

1. 前往 [微信开放平台](https://open.weixin.qq.com/) 注册并通过开发者资质认证，创建一个**网站应用**。
2. 网站应用的 **授权回调域** 填写你的域名（例如 `test.yourdomain.com`，不带 `https://`）。
3. 审核通过后将 `AppID` 与 `AppSecret` 填入 `.env.us-server`：
   ```env
   HUAHUA_WECHAT_OPEN_APP_ID=wx1234567890abcdef
   HUAHUA_WECHAT_OPEN_APP_SECRET=xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
   HUAHUA_WECHAT_OPEN_REDIRECT_URI=https://test.yourdomain.com/api/v1/portal/auth/wechat/callback
   HUAHUA_WECHAT_DEV_MOCK=false
   ```
4. **核心安全闭环**：
   - 微信首次扫码授权成功后，系统不会直接放行登录，而是返回 `status=need_bind_phone` 与 10 分钟一次性 `bindToken`；
   - 用户必须完成手机号短信验证：
     - 全新手机号 -> 自动创建正式账号并绑定微信 + 手机号；
     - 已有自由注册手机号（未绑微信）-> **自动安全合号**至原账号，保留原有积分与会员；
     - 已有手机号且已绑定其他微信 -> **直接拦截返回 `409 PHONE_ALREADY_BOUND_WECHAT` 防盗绑**！

---

## 五、网页端 + Windows 客户端双端统一支付说明

1. 管理员登录 `https://test.yourdomain.com/` -> **管理员后台 & 环境设置** -> 配置任意真实支付渠道（微信 Native V3 / 支付宝 / 易支付 / 虎皮椒 / 支付FM），密钥自动使用 `HUAHUA_MASTER_KEY` 进行 AES-256-GCM 加密落盘。
2. 网页端访问 `/portal` 发起的订单标记 `clientChannel=web`，App 内发起的订单标记 `clientChannel=desktop_app`，两者共享同一套订单中心、回调验签网关与会员积分账本：
   - **网页端充值成功** -> Windows 客户端秒级同步最新积分、会员等级与一机一码权益；
   - **App 内充值订单** -> 网页端订单中心实时可见，并严格校验 `userId` 归属防跨账号越权偷看。

---

## 六、后续自建独立前台 / 后台对接指南

所有能力均已暴露为纯净 REST API，你日后使用 Next.js / Vue / React / WordPress 制作正式官网与后台时，直接对接以下接口即可：
- `POST /api/v1/portal/sms/send`
- `POST /api/v1/portal/auth/register` / `POST /api/v1/portal/auth/login` / `GET /api/v1/portal/auth/me`
- `POST /api/v1/portal/auth/wechat/qr` / `GET /api/v1/portal/auth/wechat/poll` / `GET /api/v1/portal/auth/wechat/callback` / `POST /api/v1/portal/auth/wechat/bind-phone`
- `GET /api/v1/portal/pay/catalog` / `POST /api/v1/portal/pay/create` / `GET /api/v1/portal/pay/order` / `GET /api/v1/portal/pay/orders`
- `GET /api/v1/portal/device/status`
- `GET /api/v1/portal/admin/overview` / `PUT /api/v1/portal/admin/site-config`（管理员 JWT 鉴权）
