# 第 4 批任务卡（收尾）

通用：从第 3 批全部合并后的 `claude/huahua-canvas` 拉出；遵守 `README.md`；报告 `reports/HC-XX.md`。

## HC-18 · 画布运维迁入站长后台 — `claude/hc-18-ops-to-admin`
- 把画布里站长可见的"画布运维"（上游 /admin：公告、横幅、灵感/发现画布、官方素材与推荐、技能与技能审核、提示词模板、姿势库、MCP、工作台工具、Agent 经验、存储资源、意见反馈等；用户、渠道、模型、支付、积分、兑换码等已由花花接管的除外）逐页迁到 `apps/webmaster-admin-ui` 的「花花画布」分组下：新后台页面经 core-engine 反代调用引擎的 admin 接口（带站长 SSO 头）。
- 迁完后画布内的"画布运维"入口移除；引擎 admin 接口仍只接受站长。
- 验收：每页在新后台能增删改查并在画布里生效（截图对照）；新后台构建通过。

## HC-19 · 插件与资源精简 — `claude/hc-19-slim`
- 统计 `plugins/huahua-canvas-packages`、前端 `public`（live2d、three、mediapipe、previs、ffmpeg 等）的体积与实际使用情况。只打包站长后台实际接入协议需要的插件；大资源改为首次使用时从花花服务器下载（下载地址可配置、带哈希校验、断点续传、失败中文提示）。
- 验收：安装包体积前后对比表；精简后第 3 批 e2e 全部仍通过。

## HC-20 · 旧版下线与数据迁移 — `claude/hc-20-retire-legacy`
- 下线：内嵌影策个人版 v1.3.23（`tools/yingce-host/`、`apps/desktop-shell/YingceHost.cs` 及调用处、`modules/canvas/YingceNativePanel.tsx`、`YingceDocDeployPanel.tsx`），以及自研画布工作台 `modules/canvas/workbench/`、`CanvasStage.tsx` 等不再使用的代码（先列引用关系，确认无入口再删）。
- 迁移：旧数据目录 `%LOCALAPPDATA%\HuahuaToolboxV6\YingceCanvas`（及旧 `HuahuaToolbox\YingceCanvas`）里的画布、素材 → 新引擎数据目录；首次启动检测到旧数据时提示"一键迁移"，迁移可重复执行、不覆盖新数据、保留旧目录。写迁移器单测（用构造的旧库样本）。
- 验收：删除后工具箱前端、core-engine、桌面壳代码引用为零；迁移单测通过。

## HC-21 · 云端模式 — `claude/hc-21-server`
- core-engine `--mode server` 下 sidecar 引擎可用：数据库可选 PostgreSQL（上游支持），多用户并发、团队协作经服务器；`deploy/server`（Dockerfile、compose、nginx）加入引擎与 Agent，WebSocket 反代正确。
- **按真实操作者计费（必须）**：HC-06 报告第 224 行：引擎调官方网关不带用户，core-engine 用 `lastActiveUID` 兜底，多人时会记错账。让引擎出网请求带 `X-Huahua-Acting-User`（任务所属用户，改上游 `internal/app` 协议执行处，改动最小化），server 模式下网关缺操作者直接拒绝；单测覆盖两用户并发生成各扣各的。
- 验收：`docker compose` 在 Linux 上起整套，两账号协作截图；`install-server.sh` 健康检查包含画布引擎。

## HC-22 · 上游同步手册与只读演练 — `claude/hc-22-upstream-drill`
- **不更新 `claude/upstream-open-ai-canvas`，不合并任何上游新代码进集成分支。**
- 在临时分支上用 `third_party/open-ai-canvas/sync-upstream.sh` 对上游最新提交做一次试合并（dry-run），记录：上游改了哪些目录、与花花改动冲突的文件清单、预计处理方法。产出 `docs/huahua-canvas/上游同步手册.md` 和一份"待用户决定是否同步"的摘要。
- 验收：手册可照做；演练分支不推送到集成分支。

## 总控补充（来自 HC-14 报告）
- **HC-20**：core-engine 里仍有约 20 个文件含"影策"（团队、技能库、桌宠、素材、运行时下载等），借清理旧宿主一并处理：用户能看到的文案改为花花画布；内部标识、注释、来源署名、LICENSE/NOTICE 不动。
- **第 5 批 Windows 真机验收**：从真实 GitHub 仓库安装一次技能；Eagle 素材库读写一次。

## 总控补充（来自 HC-20、HC-17 报告）
- **HC-18**：HC-17 已把画布运维里 13 个由花花统一管理的页面改成说明页，迁移时只迁仍可用的页面；权限只认服务端校验过的站长身份。补一个"重新检查旧版画布数据"入口（用户点过"不再提示"后，目前没有界面能再触发迁移），放在画布设置里，普通用户也能用。
- **HC-19**：官网 `apps/website` 和反馈分类里的"影策"改为花花画布；反馈分类"影策协作无限画布"会存库，并和官网下拉框对应，两边要一起改，旧数据仍要能显示和筛选。只改代码，不部署官网。
- **第 5 批 Windows 真机验收**：用真实旧数据目录迁移一次；从旧版本升级安装，确认 `tools\yingce-host` 被清掉。
- 桌面壳源码已由总控在 Linux 上用 .NET 4.8 参考程序集做过编译检查（0 错误 0 警告）；正式的 `HuahuaToolboxV6.csproj` 构建和运行仍要在 Windows 上验证。

## 总控补充（来自 HC-21 报告）
- 服务器镜像直接使用仓库里的前端产物：部署前必须先统一重建并提交产物（HC-17b 先建一次，第 4 批全部合并后再建最终版）。
- **HC-19**：如果把大资源改成从服务器下载，要同时照顾云端镜像 `deploy/server/Dockerfile` 和健康检查里的插件目录判断。
- **第 5 批**：在能访问 Alpine 软件源的机器上完整构建一次镜像，并验证镜像内 ffmpeg（抽尾帧、合成、转码）；验证 HTTPS，以及 us-server、aws 两套部署。这里做不到的列进给用户的清单。
- **请用户决定**：积分收费开关 `HUAHUA_ENABLE_POINTS_BILLING` 默认不开（首月全开放，不扣积分）。
- **已知限制（写进发布说明）**：本机模式下切换或退出账号时，该账号没完成的生成会在本机失败，云端可能已经扣费。

## 总控补充（来自 HC-18 报告）
- 总控认可"内嵌原运维页"的做法，不再要求用新后台组件重写。
- 画布产物和 `apps/webmaster-admin/next` 必须用同一版代码一起重建、一起提交。
- **第 5 批**：补走没验证写操作的运维页（素材推荐审核、电商知识库和品类编辑可以在本地验证；存储服务、方舟素材库、第三方参数需要外部账号，列进给用户的清单）；实跑 nginx 1.27.3 以上版本的 `deploy/server/nginx.conf`。
