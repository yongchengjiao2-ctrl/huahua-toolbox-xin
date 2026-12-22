# R001、R002、R004、R338 公开基线与工作树复核

检查时间为 2026-12-18 13:10 至 13:11（北京时间）。匿名 GET 公开 JSON、HEAD 安装包。未登录、未取整包、未连接服务器终端，未改动远端。

| 编号 | 证据 | 结论与边界 |
|---|---|---|
| R001 | [服务健康](https://huahua-toolbox.duckdns.org/api/v1/health) HTTP 200，version 为 6.9.16 | 部分。仅核对到运行版本，不能由版本号推断部署提交 |
| R002 | [GitHub main](https://api.github.com/repos/yongchengjiao2-ctrl/huahua-toolbox-xin/commits/main) HTTP 200，f788fb540699e770e16f311cbdbdb0631ce6c6dc | 公开实测与本地 codex/cut-6917 的 HEAD 一致。本地 origin 指向本机 huahua-ops 目录，不能直接作为 GitHub 发布目标 |
| R004 | [官网清单](https://huahua-toolbox.duckdns.org/api/v1/site/public-info) 与 [GitHub 发布记录](https://api.github.com/repos/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/tags/v6.9.16) 均为 HTTP 200，文件身份见下 | 部分。摘要为服务器声明，未对安装包重新计算哈希或运行安装 |
| R338 | git diff --check HEAD 返回 0。工作树在写本报告前有 106 项已跟踪修改、163 项未跟踪，无暂存 | 部分。开发仍并行，不能当作冻结版本审签 |

## 同版与旧版检查

[6.9.15](https://huahua-toolbox.duckdns.org/api/v1/site/updates/check?currentVersion=6.9.15&channel=stable) 返回 hasUpdate=true，[6.9.16](https://huahua-toolbox.duckdns.org/api/v1/site/updates/check?currentVersion=6.9.16&channel=stable) 返回 false。均为 HTTP 200、latestVersion=6.9.16、requireLoginToDownload=false。两个响应与官网、GitHub 的 HuahuaToolbox-Setup-x64.exe 均声明 221471744 字节，SHA-256 为 60655f37bcc42a04fb77486ef444175c354f2a202a21bbe0ab691ec5dab4d9b6。

- /api/v1/site/download/latest 带 version 和 sha256，surface=website 匿名 HEAD 为 401。[下载处理器](../../services/core-engine/internal/siteadmin/http_handler.go) 单独要求网页登录。官网需确保入口在此情况下可引导登录。
- surface=desktop_app、channel=stable 匿名 HEAD 为 200，Accept-Ranges 为 bytes，长度、版本和摘要均匹配。不能由官网 401 推断本次客户端只能使用单源。
- [GitHub 安装包](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/v6.9.16/HuahuaToolbox-Setup-x64.exe) HEAD 经 302 后为 200，长度相符。此轮没有测试下载吞吐或完整性。

## R338 范围与待处置

- 已跟踪变更按路径归类为服务 62、应用 36、打包 6、工作流 1、构建脚本 1。影视项目文件核对为版本字段同步。新增目录包括独立 deploy/sfx-stage 模块、编辑器与管理端源码、测试及文档。新模块需单独审查运行环境、权限和部署边界，根模块测试不自动覆盖。
- 未跟踪项中有 25 个 PNG、11 个 TXT，主要是浏览器截图和测试日志。未发现新增安装器、私钥文件、数据库或依赖目录。仅扫描未跟踪文本的常见私钥、令牌、长 Bearer、签名参数等特征，未命中，未做图片内容逐张审计。git diff --check 不覆盖未跟踪文件，另行扫描未跟踪文本未见行尾空白。
- 检出用户目录路径的文件包含 HH-6917.md、R17-01.md、R17-04.md、R17-08.md、evidence/R17-07 下 internal-cut.txt、retest.txt 和 scripts/r17_07_install.ps1。发布前区分通用测试路径与个人路径，脱敏本机目录。首轮与复测留档应区分保留目的，避免未经审核公开截图、日志、临时账号或本机配置。不要整树无差别暂存。
- 冻结后按实际暂存清单复查文件、二进制来源、脱敏和 git diff --cached --check，再核对 GitHub main。当前报告不授权提交、推送或上线。

## R338 证据附件补查

仅在本机内存读取 25 张 PNG 与 11 份 TXT，未传出文件或识别正文。Windows 本地中英文 OCR 对 25 张图均返回文字。逐文件检查 PNG 数据块，未发现额外文本、EXIF 或尾部附加数据。OCR 未命中常见长凭据、邮箱、电话、主机路径或地址特征。另有一张后台截图命中长数字，未确认性质。OCR 无法排除小字、遮挡或图形中的信息。文本按凭据、用户目录、账号、标识及失败记录筛查。类似密钥前缀的命中为任务名称的一部分。未在报告抄录任何候选敏感值。

以下相对目录为 [evidence/R17-07](evidence/R17-07/)，除非另有说明。仅建议分组，不执行暂存、删除或上传。

| 建议 | 范围 | 理由 |
|---|---|---|
| 可纳入 13 张图 | 文档根目录 R17-05-sound.png，以及 recheck/ 下 311、313、314、316-offline、317、318、320-applied、320-preview、320-quote、323-panel、published-sound、title-313 的 PNG | 最新一轮合成素材与操作留档，筛查未命中以上风险特征 |
| 可纳入 5 份日志 | recheck/ 下 cmd-core-engine.txt、internal-cutgw.txt 和 recheck/focus/ 下 cmd-core-engine.txt、internal-cut.txt、release.txt | 复测及专项结果，未检出上述本机路径、凭据或失败堆栈 |
| 暂缓 2 张图 | recheck/305.png、recheck/310.png | 登录后的管理总览与发布界面，后者有长数字。先由测试负责人核对账号、设备、订单等可能可见信息，必要时遮盖复审 |
| 暂缓 1 份日志 | recheck/internal-cut.txt | 含长数字，先验证是否为纯测试时间或跟踪标识，优先保留专项摘要 |
| 排除首轮 10 张图与 5 份日志 | evidence/R17-07/ 直接子文件中的全部 PNG、TXT，不含子目录 | 已有更新复测，首轮 internal-cut.txt、retest.txt 含本机路径与失败详情。保留本地追溯，外发仅用脱敏摘要 |

建议可纳入 18 个、暂缓 3 个、排除 15 个，合计 36 个。若采用此清单，提交前应核对 [07 报告](R17-07.md) 对首轮证据及复测文件的引用，避免把本机留档写成随库提供。上述范围不包含后续新增附件。
