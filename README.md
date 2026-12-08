<div align="center">
  <img src="apps/workspace-ui/public/brand/huahua-tail-wag.gif" alt="花花小猫" width="136" height="136" />
  <h1>花花工具箱 · Huahua Toolbox</h1>
  <p><b>AI 短剧与漫剧一站式创作 · 花花画布 · 花花剪辑 · 前期选片 · 团队审片工作台</b></p>
</div>

本项目为 **花花工具箱（Huahua Toolbox）** 全量双模工程，采用 **「本机优先微内核 (`--mode local`) + 云端网络服务器 (`--mode server`)」双模同源架构**，既可作为零配置离线 Windows 桌面生产力软件开箱即用，也可一键部署至云服务器支撑短剧/漫剧团队实时协作与商业化充值运营。

---

## 一、核心架构与 6.0 封版全能力概览

1. **全量 37 项创作与运营模块 100% 实装**：
   - 完整继承并升级原版花花工具箱 9 大业务分组、32 项剪辑/AI/831/创作/桌宠工具与 5 套经典主题（暖阳黄、淡雅紫、护眼绿、雾灰、夜间黑）。
   - 新增 **会员与双桶微积分账本中心**、**五渠道真实支付收银台与对账后台**、**影策多人实时协同无限画布 2.0**、**零卡顿虚拟视口即时通讯 2.0**、**帧精确有理数剪辑时间线引擎**。
2. **客户端 <-> 云端双模联调与防篡改离线会员租约 (`OfflineLease`)**：
   - **云端签发 (`GET /api/v1/membership/lease`)**：已登录云端服务器的用户可获取带 `Ed25519`（及可选 `HMAC-SHA256`）数字签名的离线权益凭证（免费版有效期 **7 天**，个人专业月卡 / 年卡 / 团队旗舰版有效期 **30 天**）。
   - **本机验签缓存 (`POST /api/v1/membership/lease/import`)**：客户端连接云端时自动同步离线租约至本机微内核（亦支持手动粘贴 `HHL1...` 凭证与公钥绑定）；即使断网离线出差，本机依然验签识别用户的 Pro / Studio 会员等级、算力折扣与多人协作席位上限，任何篡改字节或伪造签名均被立即拦截拒绝。
3. **子进程防孤儿僵尸守护 (`--watch-stdin`)**：
   - `.NET 10 + WebView2` 桌面壳 `HuahuaToolbox.exe` 拉起 `core-engine.exe` 时保持匿名 `StandardInput` 管道连接并开启 `--watch-stdin`；无论主窗口正常退出还是被任务管理器强杀，管道瞬间断开，`core-engine.exe` 自动优雅刷盘并退出，绝不残留孤儿后台进程。
4. **正式级 Windows 安装/增量升级/安全卸载体系**：
   - 单文件安装包 `HuahuaToolbox-Setup-6.0.0-x64.exe` 内置 `huahua.ico` 图标与 `6.0.0.0` 版本资源、环境自检、桌面与开始菜单快捷方式创建，以及命令行静默安装 (`--silent-dir`)。
   - **SHA-256 增量升级与坏包熔断**：安装前 100% 校验 `managed-files.sha256`（哈希损坏立即中止拒绝安装）；覆盖升级时对同名同哈希文件直接跳过写盘实现秒升，自动备份旧清单为 `previous-managed-files.sha256`，仅清理「旧清单废弃且未被用户手工修改过」的程序文件。
   - **独立卸载向导 (`Uninstall.exe`)**：支持图形界面卸载与静默卸载 (`Uninstall.exe --silent`)，严格按 `managed-files.sha256` 移除受管程序文件、快捷方式与注册表卸载项，**100% 保护 `%LOCALAPPDATA%\HuahuaToolboxV6` 用户个人数据（画布、聊天、草稿、账本）与安装目录内自定义文件不被误删**。

---

## 二、工程目录结构

```text
d:\花花工具箱重构
├─ assets/
│  └─ huahua.ico                     # 主程序、安装器与独立卸载器共用多分辨率原生图标
├─ config/
│  └─ source-links.json              # 外部工具链与本机影策仓挂载映射清单
├─ plugins/
│  └─ yingce-core/                   # 内置 16 套 yingce.plugin/v2 多模态模型协议插件包
├─ services/
│  └─ core-engine/                   # Go 双模微内核服务 (--mode local / --mode server)
│     ├─ cmd/core-engine/            # REST API + WebSocket 网关 + --watch-stdin 守护入口
│     └─ internal/
│        ├─ auth/                    # PBKDF2-SHA256 账号体系、HS256 JWT 与秒级权限撤销
│        ├─ membership/              # 四档会员、双桶微积分账本、卡密与 Ed25519 OfflineLease 引擎
│        ├─ payment/                 # 微信v3/支付宝RSA2/易支付/虎皮椒/ZhiFuFM 验签与 AES-GCM 密钥库
│        ├─ collab/                  # 影策多人协同画布 Hub (节点锁、邀请码、快照回滚、席位配额)
│        ├─ chat/                    # 即时通讯 2.0 (严格 ACL、富媒体流、服务端防作弊骰子、WAL)
│        ├─ yingce/                  # yingce.plugin/v2 协议解析、加密渠道与多模态任务网关
│        ├─ editing/                 # 视频处理、字幕烧录、粗剪混剪与剪映草稿工具集
│        ├─ studio/                  # 首页剧集工作台、备忘录与团队产出统计
│        ├─ assistant831/            # 831 集数时长续点与分镜生产力套件
│        ├─ creation/                # AI 漫剧/剧本拆解/配音/DOCX 解析创作工具集
│        ├─ ecosystem/               # 原生透明桌宠联动与外部工程生态中心
│        ├─ timeline/                # 整数有理数帧精确 RationalTime 时间线与撤销重做命令栈
│        ├─ catalog/                 # 全量 37 项工具注册目录
│        └─ ws/                      # 零外部依赖标准 RFC 6455 WebSocket 协议栈
├─ apps/
│  ├─ workspace-web/                 # 双模自适应前端工作台 (离线租约同步 / 虚拟列表聊天 / 无限画布)
│  └─ desktop-shell/                 # .NET 10 + WebView2 桌面宿主壳与分层透明原生桌宠窗口
├─ packaging/
│  ├─ installer-src/
│  │  ├─ SetupProgram.cs             # 正式级 Setup.exe 安装与 SHA-256 增量升级向导源码
│  │  └─ UninstallProgram.cs         # 独立受管卸载程序 Uninstall.exe 源码
│  └─ build-installer.ps1            # 一键全量编译、生成受管清单并输出单文件安装包脚本
├─ deploy/
│  └─ server/                        # Linux 云服务器生产级一键部署与在线备份套件
│     ├─ Dockerfile                  # 三阶段精简非 root 安全生产镜像构建定义
│     ├─ docker-compose.server.yml   # 核心服务 + Nginx WebSocket/Webhook 网关编排
│     ├─ nginx.conf                  # WebSocket 长连接与五渠道支付异步回调反向代理配置
│     ├─ .env.server.example         # 云端环境变量与强密钥配置模板
│     ├─ install-server.sh           # 一键初始化随机强密钥、启动容器并轮询健康探针验收脚本
│     ├─ backup-server.sh            # /data 数据卷在线只读快照与 SHA-256 校验归档备份脚本
│     └─ README.md                   # 云服务器生产部署、HTTPS 接入与日常运维详细手册
└─ scripts/
   ├─ start-local.ps1                # 本机桌面或浏览器工作台一键开发启动脚本
   ├─ test-all.ps1                   # 全量 Go 单元测试 + 前端语法校验 + 桌面壳编译校验脚本
   └─ smoke-test-installer.ps1       # 安装器首次安装 -> 坏包拦截 -> 增量升级 -> 37工具核验 -> 静默卸载冒烟脚本
```

---

## 三、本机安装、增量升级与开发使用指南（Windows）

### 1. 终端用户安装、升级与卸载

- **图形向导安装 / 升级**：
  双击运行 `build\dist\HuahuaToolbox-Setup-6.0.0-x64.exe`：
  - 若本机已安装旧版，向导自动定位原安装目录并切换为 **「增量升级 / 修复」** 模式，仅更新哈希变化的文件并自动清理未修改的旧版废弃文件。
  - 支持按需勾选 **「创建桌面快捷方式」** 与 **「创建开始菜单程序组」**。
- **命令行静默安装（自动化部署 / 批量机房分发）**：
  ```powershell
  .\build\dist\HuahuaToolbox-Setup-6.0.0-x64.exe --silent-dir "D:\HuahuaToolboxV6"
  ```
- **安全卸载**：
  - 方式一：通过「Windows 设置 -> 应用 -> 已安装的应用 -> 花花的工具箱 v6.0」或开始菜单点击「卸载 花花的工具箱 v6.0」。
  - 方式二：命令行静默卸载（保留 `%LOCALAPPDATA%\HuahuaToolboxV6` 用户个人数据与安装目录自定义文件）：
    ```powershell
    "D:\HuahuaToolboxV6\Uninstall.exe" --silent
    ```

### 2. 连接云端团队服务器与离线出差使用

1. 启动 **花花的工具箱 v6.0**（默认自动拉起本机离线微内核，37 项本机功能免登录立即可用）。
2. 点击顶部状态栏右侧 **「🖥 本机微内核」** 按钮，切换至 **「☁ 连接远程网络服务器」**，输入团队服务器地址（如 `https://studio.example.com`）并登录账号。
3. 登录成功后，客户端会自动向云端请求 `Ed25519` 签名的 `OfflineLease` 离线权益租约并同步缓存至本机微内核（也可在「会员与积分中心」手动签发复制或绑定信任公钥）。
4. 出差断网时切回 **「🖥 本机离线微内核」**，本机将自动验签激活您已缓存的月卡 / 年卡 / 团队旗舰版权益。

### 3. 本地开发、全量测试与打包构建命令

```powershell
# 1. 运行全量 Go 单元测试 + 前端 JS 语法检查 + .NET 10 桌面壳编译验证
.\scripts\test-all.ps1

# 2. 一键构建正式版单文件安装包 HuahuaToolbox-Setup-6.0.0-x64.exe
.\packaging\build-installer.ps1

# 3. 执行安装器全生命周期端到端实机冒烟验收
.\scripts\smoke-test-installer.ps1

# 4. 本机直接启动开发体验
.\scripts\start-local.ps1
```

---

## 四、云服务器生产级一键部署与运维速览（Linux）

在具备 Docker 与 Docker Compose 的 Linux 云服务器上，仅需两步即可上线生产级多人协同与支付服务：

```bash
cd deploy/server
chmod +x install-server.sh backup-server.sh

# 一键生成 256-bit 随机主密钥/JWT密钥/离线租约签名种子、启动容器并自动完成 /api/v1/health 验收
./install-server.sh --public-url https://studio.example.com --port 8080

# 日常在线安全备份 /data 账本、画布房间、聊天记录与加密密钥卷（零停机）
./backup-server.sh --keep-days 30
```

完整的反向代理 HTTPS 配置、五大真实支付渠道异步回调白名单、管理员权限撤销与灾难恢复流程详见 👉 [deploy/server/README.md](deploy/server/README.md)。
