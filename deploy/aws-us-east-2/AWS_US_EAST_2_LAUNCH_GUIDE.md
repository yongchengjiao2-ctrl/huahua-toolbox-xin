# 花花工具箱 6.0 · AWS `us-east-2`（美国东部 · 俄亥俄州）保姆级上线手册

本目录提供 **AWS `us-east-2` (Ohio)** 全套生产级基础设施即代码（IaC）与融合数据库迁移脚本，帮助你将 **花花工具箱 6.0** 的四大核心模块以**零备案、低成本、高可靠**的方式快速部署到美国东部服务器：

- **统一融合后端（`huahua-server`）**：官网注册/登录、安装包下载鉴权、Windows 桌面客户端登录、一机一码授权、双端钱包充值共用同一套账号体系与同一座 **PostgreSQL 16** 数据库。
- **官网前台介绍与下载门户（`/` 与 `/portal`）**：支持登录后高速下载 `HuahuaToolbox-Setup-6.0.0-x64.exe`（大文件托管在 **AWS S3 / CloudFront**，不占用服务器带宽）。
- **管理员运营后台（`/portal/admin`）**：一站式掌控 **登录信息审计**、**一机一码设备管理**、**支付到哪个位置（收款账户路由与历史快照）**、**是否是机器人风控（全局+五场景开关与人工审核）**。
- **跨境弱网加速**：全自动开启 Linux 内核 **TCP BBR + fq** 与 **Caddy 2 自动 HTTPS + HTTP/3 QUIC（443/UDP）**，显著改善中国大陆直连 AWS 美东的访问速度。

---

## 一、整体融合架构图

```mermaid
flowchart LR
    U1["官网访客 / 浏览器"] -->|HTTPS + HTTP/3 QUIC| C["Caddy 2 网关 (80/443 TCP+UDP)"]
    U2["Windows 桌面客户端"] -->|JWT + 一机一码| C
    A1["管理员后台 /portal/admin"] -->|Admin JWT| C

    C --> S["huahua-server (Go 统一后端 :8080)"]
    S --> DB[("PostgreSQL 16 融合数据库\n001 基础 9 表 + 002 运营风控 8 表")]
    U1 -.->|"登录后 302 高速下载 Setup.exe"| CDN["AWS S3 / CloudFront 全球分发"]
    S -.->|"SHA-256 校验与版本发布"| CDN
```

---

## 二、两种 AWS `us-east-2` 部署方案对比

你可以直接结合当前所处阶段任选其一（**两套方案共享完全一致的 `docker-compose.aws.yml`、`Caddyfile.aws` 与 `001 + 002` 数据库表结构，后期可平滑迁移**）：

| 对比维度 | 方案 A：Lightsail 极速测试上线（**初期首选**） | 方案 B：CloudFormation 企业托管生产架构 |
| :--- | :--- | :--- |
| **入口工具** | AWS 控制台右上角 **CloudShell** 运行 `cloudshell-oneshot-lightsail.sh` | AWS 控制台 **CloudFormation** 上传 `cloudformation-huahua-us-east-2.yaml` |
| **上线耗时** | **约 3 分钟**（全自动建机+静态IP+防火墙+S3+Docker） | 约 10 分钟（全自动编排 VPC+RDS+S3+CloudFront+EC2） |
| **月度成本估算** | **`micro_3_0` 1GB ≈ $7/月**；**`small_3_0` 2GB ≈ $12/月**（含固定 IP 与 2~3TB 流量！） | EC2 `t3.small` (~$15) + RDS `db.t4g.micro` (~$13) + 存储/流量 ≈ **$32~$48/月** |
| **数据库形态** | 同机 Docker **PostgreSQL 16**（`--profile local-db`） | **Amazon RDS PostgreSQL 16**（私有子网隔离、磁盘加密、7 天自动备份、强制 SSL） |
| **安装包分发** | 独立 **AWS S3** 桶（仅放行 `/releases/*` 只读） | 私有 **S3 (OAC 保护)** + **CloudFront 全球 CDN**（亚太节点加速下载） |
| **运维登录方式** | Lightsail 控制台一键浏览器 SSH | **AWS SSM Session Manager 免密钥登录**（可完全关闭 22 端口） |
| **适用阶段** | 个人/小团队快速验证官网、收款、客户端联调、早期运营 | 正式商业化运营、高并发下载、需要数据库自动备份与 VPC 网络隔离 |

---

## 三、方案 A：AWS CloudShell 3 分钟一键建站（Lightsail 首选）

### 步骤 1：在 AWS 控制台打开 CloudShell

1. 登录 AWS 控制台，确认右上角区域已选择为 **`美国东部（俄亥俄州）us-east-2`**。
2. 点击顶部导航栏右侧的终端图标 **`>_`（CloudShell）**，等待约 20 秒进入命令行。

### 步骤 2：上传一键脚本

在 CloudShell 窗口右上角点击 **「操作 (Actions)」 -> 「上传文件 (Upload file)」**，选择本目录的：
`d:\花花工具箱重构\deploy\aws-us-east-2\cloudshell-oneshot-lightsail.sh`

上传完成后检查文件是否存在：

```bash
ls -lh cloudshell-oneshot-lightsail.sh
chmod +x cloudshell-oneshot-lightsail.sh
```

### 步骤 3：一条命令启动一键建站

根据你的实际情况任选下面**一种**命令执行：

#### 方式 1：无域名零门槛极速测试（推荐第一次直接跑，默认 `small_3_0` 2GB / $12/月）
```bash
bash cloudshell-oneshot-lightsail.sh
```
> 若想极致省钱使用 1GB `$7/月` 套餐，只需加上 `--bundle micro_3_0`（脚本已自动配置 2GB Swap 防止构建内存不足）。

#### 方式 2：已有免备案域名 + 从 Git 仓库一步全栈构建上线
```bash
bash cloudshell-oneshot-lightsail.sh \
  --bundle small_3_0 \
  --domain studio.yourdomain.com \
  --acme-email ops@yourdomain.com \
  --repo-url https://github.com/你的组织/你的仓库.git
```

#### 方式 3：使用预构建 Docker 镜像最快 2 分钟启动
```bash
bash cloudshell-oneshot-lightsail.sh \
  --bundle small_3_0 \
  --domain studio.yourdomain.com \
  --acme-email ops@yourdomain.com \
  --image ghcr.io/你的组织/huahua-core-server:6.0.0
```

脚本会自动完成全部 6 项工作（且可安全重复运行，具备完整幂等性）：
1. 校验 `aws sts get-caller-identity` 权限；
2. 创建独立 S3 桶 `huahua-releases-<你的12位账号ID>-us-east-2`（AES-256 加密 + 仅放行 `/releases/*`）；
3. 创建 Lightsail Ubuntu 24.04/22.04 实例并注入零硬编码的 `user-data` 引导脚本；
4. 申请并绑定**固定公网静态 IP**（`huahua-toolbox-us-east-2-ip`）；
5. 自动放行防火墙 `22/tcp`、`80/tcp`、`443/tcp`、`443/udp`（HTTP/3 QUIC）；
6. 在屏幕打印官网 URL、后台 URL、安装包上传命令与一次性管理员密码获取方式。

### 步骤 4：读取一次性管理员密码并载入代码（如果步骤 3 用的是方式 1）

等待约 2~3 分钟让实例内部完成 Docker 安装与密钥随机生成，然后在 AWS 控制台打开 **Lightsail -> 点击实例 `huahua-toolbox-us-east-2` -> 点击「使用 SSH 连接」**：

```bash
# 1. 查看初始化是否全部完成（看到 "引导脚本执行完成" 即就绪）
sudo tail -n 30 /var/log/huahua-bootstrap.log

# 2. 查看云端强随机生成的一次性超级管理员初始密码
sudo cat /root/.huahua-bootstrap-credentials.txt
```

- 如果你在步骤 3 已经通过 `--repo-url` 或 `--image` 拉起了应用，现在直接打开浏览器访问输出的 `WebsiteUrl` 与 `/portal/admin` 即可！
- 如果你在步骤 3 用的是**无参数方式 1**，只需将项目代码上传到服务器（例如上传解压到 `/opt/huahua/repo` 或直接传 Git 地址），然后执行一条命令即可 1 分钟上线全栈并自动执行 `001 + 002` 全部 17 张数据库表迁移：

```bash
# 方式 A：通过 Git 地址上线
sudo /opt/huahua/deploy-app.sh https://github.com/你的组织/你的仓库.git

# 方式 B：如果已将本地代码打包上传并解压到 /opt/huahua/repo
sudo /opt/huahua/deploy-app.sh /opt/huahua/repo
```

> **安全必做**：首次登录管理员后台修改密码后，立即销毁云端一次性凭据文件：
> ```bash
> sudo shred -u /root/.huahua-bootstrap-credentials.txt 2>/dev/null || sudo rm -f /root/.huahua-bootstrap-credentials.txt
> ```

---

## 四、方案 B：AWS CloudFormation 一键导入企业托管生产架构

适合准备正式运营、需要 **Amazon RDS PostgreSQL 16 私有加密数据库** 与 **CloudFront 全球 CDN 加速下载 `Setup.exe`** 的场景。

### 步骤 1：导入 CloudFormation 模板

1. 确认 AWS 控制台右上角区域为 **`us-east-2`（俄亥俄州）**。
2. 在顶部搜索栏输入 **`CloudFormation`** 并进入，点击 **「创建堆栈 (Create stack)」 -> 「使用新资源（标准）」**。
3. 选择 **「上传模板文件 (Upload a template file)」**，选中本目录的：
   `d:\花花工具箱重构\deploy\aws-us-east-2\cloudformation-huahua-us-east-2.yaml`
4. 点击 **下一步**。

### 步骤 2：填写中文分组参数

- **堆栈名称**：例如 `huahua-toolbox-prod`
- **1. 站点域名与管理员引导配置**：
  - `DomainName`：有域名直接填（如 `studio.yourdomain.com`），暂未准备可留空（自动用固定弹性 IP 先走 HTTP 测试）。
  - `AdminInitialUsername`：默认 `admin`（密码在 EC2 内部随机生成，绝不硬编码）。
- **2. 计算与数据库规格**：
  - `InstanceType`：默认 `t3.small`（2vCPU / 2GB）。
  - `DBInstanceClass`：默认 `db.t4g.micro`（PostgreSQL 16，性价比最高）。
  - `DBMultiAZ`：测试期选 `false`，高可用正式上线可改为 `true`。
- **3. 应用代码源与全球 CDN 加速**：
  - `RepoUrl` / `ServerImage`：可选填；填了会在创建完毕时自动完成 RDS 17 张表建表与服务上线。
  - `CloudFrontPriceClass`：默认 `PriceClass_200`（涵盖亚太边缘节点，大陆下载安装包快且费用优）。
- **4. 运维登录安全**：
  - `KeyPairName` & `SSHAllowedCidr`：**全部留空即是最安全配置**！系统自动挂载 `AmazonSSMManagedInstanceCore`，让你直接通过 AWS Systems Manager Session Manager 免密钥登录，且彻底关闭公网 22 端口。

### 步骤 3：确认并创建堆栈

在最后一步勾选 **「我确认，AWS CloudFormation 可能会创建 IAM 资源」**，点击 **提交**。
等待约 **8~12 分钟**（主要为 RDS 初始化加密实例与 CloudFront 边缘分发部署），堆栈状态变为 **`CREATE_COMPLETE`** 后，打开 **「输出 (Outputs)」** 选项卡即可获取全部地址：

- `WebsiteUrl` / `PortalUrl` / `AdminConsoleUrl` / `HealthCheckUrl`
- `ElasticIP`（固定公网 IP）
- `InstallerDownloadUrl`（CloudFront 全球加速 HTTPS 下载链接）
- `RDSEndpoint`（私有内网终端节点，安全组仅允许 EC2 访问 5432，公网绝对不可直连！）
- `ReleasesBucketName`、`UploadInstallerCommand`、`SSMSessionCommand`

通过 **Systems Manager -> Session Manager**（或在 CloudShell 执行 `SSMSessionCommand`）进入 EC2 查看一次性管理员密码与上线状态：

```bash
sudo tail -n 30 /var/log/huahua-bootstrap.log
sudo cat /root/.huahua-bootstrap-credentials.txt
# 若建栈时未填 RepoUrl，上传/指定代码后执行：
sudo /opt/huahua/deploy-app-rds.sh <Git仓库URL或/opt/huahua/repo>
```

> 这个密码只在管理员账号首次创建时生效，在后台改过后以后台为准，重启和升级不会改回去。忘记密码时，在环境文件里把 `HUAHUA_ADMIN_PASSWORD` 改成新密码，并加上 `HUAHUA_ADMIN_PASSWORD_RESET=1` 重启一次，登录后删掉。

---

## 五、上传 `HuahuaToolbox-Setup-6.0.0-x64.exe` 到 S3 / CloudFront

在本地 Windows 打包生成 `HuahuaToolbox-Setup-6.0.0-x64.exe` 后，**不要**把它直接塞进应用服务器本地磁盘，而应上传到 S3 存储桶（由 S3 或 CloudFront 承担大文件高并发下载）：

### 1. 在 Windows PowerShell 计算 SHA-256 并上传

```powershell
$Installer = ".\HuahuaToolbox-Setup-6.0.0-x64.exe"
$Bucket    = "huahua-releases-<你的12位账号ID>-us-east-2"
$Sha256    = (Get-FileHash -Path $Installer -Algorithm SHA256).Hash.ToLower()
Write-Host "SHA-256 = $Sha256"

aws s3 cp $Installer "s3://$Bucket/releases/HuahuaToolbox-Setup-6.0.0-x64.exe" `
  --region us-east-2 `
  --content-type "application/octet-stream" `
  --cache-control "public, max-age=86400" `
  --metadata "sha256=$Sha256"
```

### 2. 更新官网下载校验和与刷新 CDN 缓存（如使用 CloudFront 覆盖同名文件）

1. 在管理员后台的「版本发布 / 站点配置」中，把上面打印的 `SHA-256`、文件字节数与下载地址（`InstallerDownloadUrl`）保存至 `software_releases` 表（或更新 `.env.aws` 的 `HUAHUA_SITE_DOWNLOAD_SHA256`）。
2. 如使用 CloudFormation 方案更新了同名安装包，执行一次缓存失效（约 15 秒全球生效）：
   ```bash
   aws cloudfront create-invalidation \
     --distribution-id <你的CloudFront分发ID> \
     --paths "/releases/HuahuaToolbox-Setup-6.0.0-x64.exe"
   ```

---

## 六、绑定免备案域名，30 秒自动开启 HTTPS + HTTP/3 QUIC

AWS `us-east-2`（美国俄亥俄州）服务器**无需 ICP 备案**，任意域名解析生效即可自动签发受信任 SSL 证书：

1. 前往你的域名解析商（Cloudflare / Namecheap / GoDaddy / 阿里云 DNS / DNSPod 等），添加一条 **A 记录**：
   - 主机记录：`studio`（或 `@`）
   - 记录类型：`A`
   - 记录值：填写上面输出的 **固定公网 IP**（Lightsail 静态 IP 或 EC2 Elastic IP）
   - 注意：若在 Cloudflare 解析，建议先设为 **仅 DNS（灰色云朵）** 让 Caddy 顺利完成 Let's Encrypt HTTP/TLS 校验并直享 HTTP/3 QUIC。
2. 等待 DNS 生效（`nslookup studio.yourdomain.com` 返回你的固定 IP）后，登录服务器更新域名配置并重启服务：
   ```bash
   sudo /opt/huahua/sync-public-url.sh studio.yourdomain.com
   # 若为 repo 目录部署，请同步 .env.aws 后重建 Caddy 与后端：
   cd /opt/huahua/repo/deploy/aws-us-east-2
   sudo cp /opt/huahua/deploy/aws-us-east-2/.env.aws ./.env.aws
   sudo docker compose --env-file .env.aws -f docker-compose.aws.yml --profile local-db up -d
   # （CloudFormation 外置 RDS 模式请去掉 `--profile local-db`）
   ```
3. 打开 `https://studio.yourdomain.com/api/v1/health`，看到绿色 HTTPS 锁标即大功告成！

---

## 七、管理员后台运营配置清单（四大核心诉求全覆盖）

使用超级管理员账号登录 `${PUBLIC_URL}/portal/admin` 后，重点完成以下配置：

1. **登录信息审计（`login_audit_logs`）**：
   - 实时查看所有用户从 **官网 (`website`)** 与 **Windows 桌面端 (`desktop_app`)** 的登录方式、公网 IP、机器码 `machine_id`、人机验证结果与疑似机器人预警。
2. **一机一码授权（`machines` & `license_codes`）**：
   - 查看每台设备的硬件指纹、免费试用次数（默认 `HUAHUA_DEFAULT_MACHINE_FREE_USES=3`）、激活码生成、单机 1:1 绑定与解绑换机次数控制。
3. **支付到哪个位置（`payment_destinations` & `payment_order_routing`）**：
   - 在后台录入各支付渠道（微信 Native V3 / 支付宝 / 易支付 / 虎皮椒 / 支付FM）的真实商户信息（经 `HUAHUA_MASTER_KEY` AES-256-GCM 加密落库），并清晰登记**收款主体名称**与**结算到账位置说明**（如对公银行尾号 / 结算周期）；
   - 设为渠道默认后立即生效；**每笔新订单下单瞬间都会把当前收款位置固化到 `payment_order_routing` 快照表**，日后哪怕更换收款户，旧订单财务对账也绝不串账！
4. **是否是机器人风控（`antibot_settings` / `antibot_events` / `user_risk_profiles`）**：
   - 支持**全局总开关** + **五场景独立开关**（注册 `register` / 登录 `login` / 短信 `sms` / 下载 `download` / 支付 `payment`）；
   - 默认启用零外部依赖的 `builtin_pow` 引擎，也支持随时在后台切换为 **Cloudflare Turnstile / hCaptcha / reCAPTCHA**；
   - 可在用户档案中手动标记/解除「确认机器人 (`is_bot`)」或加入白名单，并保留审核备注与操作管理员记录。

---

## 八、把 Windows 桌面客户端指向美东服务器（完整闭环验收）

1. 在 Windows 上安装刚刚下载的 `HuahuaToolbox-Setup-6.0.0-x64.exe`。
2. 打开花花工具箱 6.0 桌面客户端，在「云端同步 / 账号服务器设置」中填入美服根地址：
   - 正式域名：`https://studio.yourdomain.com`
   - 测试期无域名：`http://<你的固定公网IP>`
3. 按以下 **5 步闭环清单** 完成验收：
   - [ ] **官网注册**：在浏览器打开 `${PUBLIC_URL}/portal` 注册一个新测试账号；
   - [ ] **登录下载**：使用刚注册的账号登录官网，点击下载 `HuahuaToolbox-Setup-6.0.0-x64.exe`（核对浏览器 302 走 S3/CloudFront 高速通道，且 `download_logs` 记入日志）；
   - [ ] **客户端同号登录**：在 Windows 客户端用**同一个账号密码**直接登录，核对账号资料与积分余额 100% 同步；
   - [ ] **一机一码 & 支付闭环**：在客户端或官网发起一次测试下单，确认路由到指定收款位置并在 `payment_order_routing` 留存快照；
   - [ ] **后台全貌核对**：登录 `${PUBLIC_URL}/portal/admin`，确认同时能看到该账号来自 `website` 和 `desktop_app` 的两条 `login_audit_logs`、绑定的 `machine_id`、收款去向快照与机器人风控状态！

---

## 九、融合数据库手动迁移与常见排错

### 数据库迁移文件说明（`migrations/`）

| 数据库方言 | 基础建表（前置 9 表） | 本次融合增量（新增 8 表） |
| :--- | :--- | :--- |
| **PostgreSQL 16（默认推荐）** | `deploy/us-server/migrations/001_init_postgres.sql` | `deploy/aws-us-east-2/migrations/002_fusion_postgres.sql`（与 `002_site_admin_fusion.sql` 一致） |
| **MySQL 8.0** | `deploy/us-server/migrations/001_init_mysql.sql` | `deploy/aws-us-east-2/migrations/002_fusion_mysql.sql` |
| **SQLite 3** | `deploy/us-server/migrations/001_init_sqlite.sql` | `deploy/aws-us-east-2/migrations/002_fusion_sqlite.sql` |

所有 SQL 脚本均具备 **100% 幂等性**（`IF NOT EXISTS` + `ON CONFLICT DO NOTHING` / `INSERT IGNORE` / `INSERT OR IGNORE`），可安全重复执行。

### 常见问题排查

1. **刚跑完脚本打开网页打不开？**
   - Lightsail / EC2 实例首次启动后需要约 **2~3 分钟** 在后台下载安装 Docker 并拉取镜像。登录实例运行 `sudo tail -f /var/log/huahua-bootstrap.log` 可实时看到进度。
2. **绑定域名后 HTTPS 证书没签发成功？**
   - 检查 `nslookup 你的域名` 是否已准确解析到服务器固定 IP；确认 Lightsail 防火墙或 EC2 安全组已放行 `80/tcp` 与 `443/tcp`；查看 Caddy 日志：`sudo docker logs -f huahua-aws-caddy`。
3. **验证 TCP BBR 与 HTTP/3 QUIC 是否生效？**
   - 在服务器执行 `sysctl net.ipv4.tcp_congestion_control` 应输出 `bbr`；
   - 浏览器打开 HTTPS 站点后按 `F12 -> Network`，勾选 `Protocol` 列可见 `h3`（HTTP/3 QUIC）。
4. **如何零残留清理测试资源避免继续扣费？**
   - **Lightsail 方案**：在 Lightsail 控制台删除实例 `huahua-toolbox-us-east-2` 并**释放未挂载的静态 IP**（注意：未挂载的 Lightsail 静态 IP 会产生少量费用，务必一并释放！）；如有需要清空并删除 S3 桶。
   - **CloudFormation 方案**：在 CloudFormation 控制台直接选中堆栈点击 **「删除 (Delete)」**，AWS 会自动回收 VPC、EC2、EIP、CloudFront、Secrets 与 RDS（RDS 默认留一份最终快照防误删，确认不再需要后可在 RDS 快照页一并删除）。
