# 花花工具箱 6.0 · 云服务器生产级一键部署与运维手册 (`--mode server`)

本目录提供 **花花工具箱 6.0** 网络服务器模式完整生产级容器化套件，开箱支持：
- 多人实时分镜无限画布协同（房间邀请码、节点编辑锁、快照版本回滚、会员席位上限控制）；
- 零卡顿团队即时聊天 2.0（严格频道 ACL、图片/视频/语音流、防作弊服务端骰子、WAL 持久化）；
- PBKDF2-SHA256 密码哈希 + HS256 Bearer JWT 强制鉴权 + 管理员秒级账号撤销（主动切断存量 WebSocket）；
- 五大真实支付渠道（微信 Native v3 / 支付宝 RSA2 / 易支付 / 虎皮椒 / ZhiFuFM）异步验签回调入账与 `AES-256-GCM` 密钥加密版本锁定；
- `Ed25519` 防篡改离线会员权益租约 (`GET /api/v1/membership/lease`) 签发。

---

## 一、云服务器一键初始化部署 (`install-server.sh`)

### 1. 环境准备
- 操作系统：Ubuntu 22.04+ / Debian 12+ / AlmaLinux 9+（x86_64）
- 依赖组件：Docker Engine 24+ 与 Docker Compose v2 插件

### 2. 一键启动与自动健康验收

上传或克隆仓库至云服务器后，进入 `deploy/server` 执行：

```bash
cd deploy/server
chmod +x install-server.sh backup-server.sh

# 自动初始化 .env.server 强随机密钥、构建精简非 root 生产镜像并轮询 /api/v1/health 验收
./install-server.sh --public-url https://studio.example.com --port 8080
```

`install-server.sh` 会自动完成以下安全加固动作：
1. 若 `.env.server` 不存在，从 `.env.server.example` 复制并设置文件权限为 `600`（已存在则保留既有密钥绝不覆盖）。
2. 自动使用 `openssl rand -hex 32` 生成 256-bit 随机主密钥写入：
   - `HUAHUA_MASTER_KEY`（支付与模型渠道私钥 `AES-256-GCM` 落盘加密主密钥）
   - `HUAHUA_JWT_SECRET`（JWT 会话令牌签名密钥）
   - `HUAHUA_LEASE_PRIVATE_KEY`（`OfflineLease` 离线会员租约 `Ed25519` 签名私钥种子）
3. 若 `HUAHUA_ADMIN_PASSWORD` 仍为模板默认值，自动生成高强度随机管理员初始密码并在终端打印提示。
4. 执行 `docker compose --env-file .env.server -f docker-compose.server.yml up -d --build` 拉起 `huahua-core-server` 与 `huahua-gateway-nginx`。
5. 自动轮询 `http://127.0.0.1:8080/api/v1/health`，确认返回 `{"ok":true,"mode":"server","authRequired":true,"leasePublicKey":"..."}`。
6. 自动轮询 `http://127.0.0.1:8080/api/v1/yingce/canvas-health`，确认花花画布引擎和 Agent 可用后输出验收报告。

### 找回管理员密码

`HUAHUA_ADMIN_PASSWORD` 只在管理员账号还不存在时用来创建账号。账号已存在时，重启或升级不会改密码，也不会让管理员掉线，以后台修改的密码为准。

忘记密码时：
1. 在 `.env.server` 里把 `HUAHUA_ADMIN_PASSWORD` 改成新密码，并加一行 `HUAHUA_ADMIN_PASSWORD_RESET=1`。
2. 执行 `docker compose --env-file .env.server -f docker-compose.server.yml up -d` 重启。原来的登录会全部失效。
3. 用新密码登录后，删掉 `HUAHUA_ADMIN_PASSWORD_RESET` 这一行。

> 提示：若需在构建容器前仅预生成 `.env.server` 检查配置，可执行 `./install-server.sh --init-env-only`。

---

## 二、数据卷在线备份与灾难恢复 (`backup-server.sh`)

所有业务状态（双桶积分账本、用户凭证、加密支付密钥版本、多人画布房间、聊天 WAL 与富媒体附件）均统一持久化在 Docker 命名卷 `/data` 中。

### 1. 零停机在线备份

```bash
cd deploy/server
./backup-server.sh --out-dir ./backups --keep-days 30
```

- 脚本通过临时只读挂载容器（`-v huahua_server_data:/data:ro`）打包排除临时 `.tmp` 文件后的一致性快照 `backups/huahua-server-data-YYYYmmdd-HHMMSS.tar.gz`，并同步生成同名 `.sha256` 校验文件。
- 可直接加入系统定时任务每日凌晨自动备份：
  ```cron
  30 3 * * * /opt/huahua-toolbox/deploy/server/backup-server.sh --keep-days 30 >> /var/log/huahua-backup.log 2>&1
  ```

### 2. 校验与灾难恢复

```bash
# 1. 校验备份包完整性
cd deploy/server/backups && sha256sum -c huahua-server-data-20261205-033000.tar.gz.sha256

# 2. 停止写入容器 -> 恢复数据卷 -> 重新拉起服务
cd ..
docker compose --env-file .env.server -f docker-compose.server.yml stop huahua-server
docker run --rm \
  -v huahua-toolbox-v6-server_huahua_server_data:/data \
  -v "$(pwd)/backups:/backup:ro" \
  alpine:3.20 \
  sh -c "rm -rf /data/* /data/.[!.]* && cd /data && tar -xzf /backup/huahua-server-data-20261205-033000.tar.gz"
docker compose --env-file .env.server -f docker-compose.server.yml up -d
```

---

### 3. 花花画布数据库的恢复

- **SQLite（默认）**：备份包里有一份一致的快照 `yingce-canvas-engine/open_ai_canvas.backup.db`。按上一步解压后、重新启动前，用它换掉运行中拷贝的数据库：
  ```bash
  docker run --rm -v huahua-toolbox-v6-server_huahua_server_data:/data alpine:3.20 sh -c \
    'cd /data/yingce-canvas-engine && rm -f open_ai_canvas.db-wal open_ai_canvas.db-shm && cp -p open_ai_canvas.backup.db open_ai_canvas.db && chown 100:101 open_ai_canvas.db'
  ```
- **PostgreSQL**：备份目录里另有 `huahua-server-data-*.canvas-postgres.tar.gz`。先停 `huahua-server`，再恢复：
  ```bash
  gunzip -c backups/huahua-server-data-20261205-033000.canvas-postgres.tar.gz | \
    docker exec -i huahua-canvas-postgres pg_restore -U huahua_canvas -d huahua_canvas --clean --if-exists --no-owner
  ```
- 画布上传的素材和生成结果都在 `/data/yingce-canvas-engine/resources`，两种数据库都在 `/data` 备份包里。

---

## 三、花花画布（云端模式）

画布引擎（`yingce-engine`）和 Agent 运行时（Node）都在 `huahua-server` 镜像里，由 `core-engine` 拉起并保持运行。引擎只监听容器内的本机地址，浏览器的所有请求（含多人协作 WebSocket）都经 `core-engine` 转发。

- **账号**：只认花花工具箱的登录。没登录只能打开只读分享链接。
- **计费**：每次生成按任务所属账号扣积分，团队空间里的生成扣该团队的积分池。默认「首月全开放」，不扣积分。要收费，在站长后台「价格中心 → 积分收费」打开，立即生效，不用重启。`HUAHUA_ENABLE_POINTS_BILLING` 只在后台从没切换过时起作用；切换过后以后台为准（存在 `/data/points_billing.json`）。
- **数据库**：默认 SQLite，存在 `/data`。要用 PostgreSQL：
  ```bash
  ./install-server.sh --canvas-db postgres
  ```
  脚本会多拉起 `huahua-canvas-postgres` 和 `huahua-canvas-redis` 两个容器（上游要求 PostgreSQL 必须配 Redis），选择记在 `.env.server`，以后升级直接重跑脚本即可。两种数据库之间不会自动搬数据，请在开始使用前选好。使用自己的 PostgreSQL/Redis 时，不加这个参数，直接在 `.env.server` 里填 `HUAHUA_CANVAS_DATABASE_URL`（`postgres://…`）和 `HUAHUA_CANVAS_REDIS_URL`。
- **健康检查**：`GET /api/v1/yingce/canvas-health`，正常返回 200 和 `"ok":true`，不正常返回 503 和原因。`install-server.sh` 最后一步会检查它，`"agent":true` 表示 Agent 可用。
- **外层反向代理**：必须原样转发 `Host`（带端口）和 `Upgrade`、`Connection` 头，并把读超时放到 1 小时。`Host` 不对时，画布会提示「不允许的跨域来源」，协作也连不上。Nginx 用 `proxy_set_header Host $http_host;`，Caddy 默认就是对的。
- **日志**：画布引擎日志在 `huahua-server` 的容器日志里。引擎意外退出后会在 15 秒内自动重启。

---

## 四、五大真实支付渠道异步回调对照表

假设 `HUAHUA_PUBLIC_URL=https://studio.example.com`，管理员在工作台「⚙ 系统与支付管理后台」填入对应商户密钥启用后，系统下单自动绑定密钥版本并监听以下回调地址：

| 渠道标识 (`provider`) | 渠道名称 | 异步通知回调 URL (`POST` / `GET`) | 验签与解密安全机制 |
|---|---|---|---|
| `wechat_native` | 微信支付 Native v3 | `https://studio.example.com/api/v1/payment/notify/wechat_native` | `WECHATPAY2-SHA256-RSA2048` 平台公钥头验签 + `AEAD_AES_256_GCM` 密文解密 |
| `alipay` | 支付宝当面付 / 电脑网站付 | `https://studio.example.com/api/v1/payment/notify/alipay` | 参数字典序规范串 + `RSA2 (SHA256WithRSA)` 支付宝公钥验签 |
| `epay` | 易支付 (彩虹标准协议) | `https://studio.example.com/api/v1/payment/notify/epay` | ASCII 键排序拼接 + 商户密钥 `MD5` / V2 `RSA` 验签 |
| `xunhupay` | 虎皮椒聚合支付 | `https://studio.example.com/api/v1/payment/notify/xunhupay` | 参数字典序拼接 + `appSecret` `MD5 hash` 验签 (`status == "OD"`) |
| `zhifufm` | ZhiFuFM (支付FM) | `https://studio.example.com/api/v1/payment/notify/zhifufm` | 规范字段拼接 `MD5` 验签 (`state == "1"`) |

---

## 五、公网 HTTPS 接入与双模离线租约联调建议

1. **公网 HTTPS 终结**：生产环境建议在宿主机外层前置 Caddy 或宿主机 Nginx / 云负载均衡配置 TLS 证书，将 `443` 流量反向代理至本套件监听的 `127.0.0.1:${HUAHUA_HTTP_PORT}`（确保转发 `Upgrade`、`Connection`、`X-Forwarded-Proto: https` 与微信支付签名请求头）。
2. **离线租约验签公钥固定（可选高安全策略）**：
   - 调用 `curl -s https://studio.example.com/api/v1/health` 可读取服务端 `leasePublicKey`（64 位十六进制 Ed25519 公钥）。
   - 桌面端首次连接该服务器时会自动以 TOFU（首次信任）锁定该签发方公钥，企业管理员也可在桌面端「会员与积分中心」或环境变量 `HUAHUA_LEASE_PUBLIC_KEY` 预先固定该公钥。
3. **日常运维常用命令**：
   ```bash
   # 查看实时运行日志
   docker compose --env-file .env.server -f docker-compose.server.yml logs -f huahua-server

   # 代码升级后平滑重新构建并滚动重启（/data 数据卷完整保留）
   docker compose --env-file .env.server -f docker-compose.server.yml up -d --build
   ```
