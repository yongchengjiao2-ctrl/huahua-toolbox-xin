> 第三轮更新见 [后台模型连接管控与免扣费验收](Model-Control.md) 和 [云端 404 部署排查](gateway-404.md)。

> 第二轮本机安装及验收请看 [AI 听音与全自动声音设计](Sound-Automation.md)。下文为第一轮历史记录。

# 花花剪辑智能音效 · 开发终审记录

2026-12-16　｜　[代码候选 9505414](https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/commit/9505414483ebe8f64092d52af5e164c1e01b72ef)　｜　claude/huahua-cut-rebuild

**终审结论：同意隔离环境内测，未批准收费灰度或全量发布。** 用户指定的分支已经包含代码、任务和自动化测试。未修改现网、未使用真实供应商密钥、未向用户扣费。工程已具备本地精准铺轨和模拟计费链路，外部服务可用性与正式交付质量仍须验证。

## 任务分派与结果

七个工作窗口负责精剪、时间线、声音工作室、客户端任务、网关、Seed 供应商和独立测试。主窗口负责检索与事件建议、服务端开关、联调、回归、打包和终审。时间线与独立测试窗口最后一次会话未正常结束，已落盘的测试和代码由主窗口整合并复跑。没有代签技术、财务、隐私或剪辑师审批。

| 任务 | 已交付及证据 | 阶段判定与缺口 |
|---|---|---|
| 01～03 基线 | 锁定 c84d831c 开发，独立客户端编译，临时项目与模拟服务；测试服务端挂载和未登录访问限制 | 测试环境通过。真实服务器版本、正式路由、授权样片及存量工程迁移待核验 |
| 04～07 本地精剪 | 真音频试听、框选、同步点、替换、同用途空闲轨、锁轨保护、版本冲突、一组撤销、缓存副本校验。实际浏览器与 Go 引擎完成交互 | 可内测。缺剪映客户端重开回录、真实 NAS 故障及正式 12 组证据归档 |
| 08～09 检索 | 原库关键词、中文别名、排除词、人工标签撤销、只读团队标注快照、导入音频内容摘要。用 63 条合成索引测试过滤、跨页和共享标注 | 部分完成。文件名与分类规则打标，未做听音语义打标；快照不含自动分发及增量同步。尚未进行 50 条独立查询盲测 |
| 10～13 云端计费 | 模拟模型与真实代码路径联调，报价、上限、团队账本、并发幂等、拒绝预占、退款、查单与本地订单恢复 | 测试环境通过。真实付款验证、费率审批和生产对账未做 |
| 14～15 视频与分轨 | 工程选区输出静音视频代理、单音频分轨、产物成组校验，三种路由单独定价。测试区间外标记与原声剥离 | 部分完成。真实私有暂存、清理凭据、模型输出编码及下游分轨听感待验证 |
| 16～18 批量声音设计 | 读取已有授权镜头分析、字幕关键词、转场和“音效：”标记，给出可编辑候选；已支持检索前三条、勾选、预算和整组落轨 | 部分完成。无已有视觉描述时不会自动分析全片；缺失事件逐项报价。预算按本机当前账号与工程记录，不是跨设备总额度。尚缺两人十段盲评 |
| 19～20 发布 | 编译 Windows 包，隔离草稿启动脚本、回退方法、测试清单 | 未批准。未完成真实升级、旧包回退演练、跨设备与人工审核、48 小时及 30 单灰度 |

## 关键复测

- 先前字幕测试在 Windows 启动 shell 脚本失败。增加等价 CMD 测试夹具后通过。旧音乐测试依赖缓存路径，已改验工程内持久副本，并覆盖移走缓存及同长度损坏。
- 24、25、30 fps 合成白闪与脉冲。按 MP4 解码后的采样点计算偏差，分别为 +0.0980、+0.0063、−0.0025 帧。三者均满足绝对值不超过一帧。剪映只核对 JSON 数据。
- 真实前端构建与本机 cut-engine，使用临时 WAV 和隔离索引。检索“木门 重关 /金属”、播放/停止、试听不导入、落轨、撤销与重做均通过。自动化只确认播放交互与数据，不评价主观听感。
- 模拟账单。10 次同键并发只提交一次；4 秒预占 400000 微积分，2 秒结算 200000。丢失提交回包后按原请求号恢复，一次 POST、实扣 100000 微积分。跨账户查询拒绝。供应商返回状态未知时不盲目重发，进入核实队列。
- 静音在网关与客户端均检查。另补充明确拒绝预占的终态回执，便于释放本地预算。网络异常且无法查到订单时继续保留待核实金额，需人工核对。正式运行仍须验证不同计费账户、非预期断电和账单一致性。

## 配置、验证与回退

1. 安装包外部依赖为 Windows x64、.NET Framework 4.8、WebView2、FFmpeg/FFprobe。关闭其他 HuahuaCut 实例，解压后运行 Start-Preview.cmd。直接运行 exe 将使用原默认草稿目录。内测包未签名，仅限测试素材。
2. 团队标签选配 HUAHUA_CUT_SFX_SHARED_NOTES，指向批准共享的 sfx-notes-v1.json 快照。仅加载本机原库中已有匹配项，本地覆盖优先。源根路径、相对路径、时长与波形用于重排后的匹配。更换快照后重启，回退时恢复上个快照。不会向 NAS 原索引写入内容。
3. 生产开关 HUAHUA_CUT_GATEWAY 默认关闭。只有服务端模式、显式设为 1 且存在主密钥时才挂载。有独立网关的环境必须先核查路由归属。不要提交密钥。三种服务分别设置 id、mode 与每分钟积分，生产不允许模拟路由。
4. 视频上传依赖独立私有暂存服务。CUT_SFX_STAGE_URL、CUT_SFX_STAGE_TOKEN、CUT_SFX_STAGE_BUCKET 仅在服务端设置。HTTPS POST video/mp4，Bearer 鉴权，X-Expiry-Seconds 为 900，返回 uri 和 ttlSeconds。接受指定桶的 tos 引用及最长 900 秒回执。服务端必须实际强制清理和私有访问，回执本身无法证明清理成功。未配置则关闭视频模式。
5. 回退先停止新生成，保留原账号查单和核账能力。导出订单状态并处理已冻结任务，备份草稿与标注。用旧版本打开副本验证后再恢复；不要用旧程序直接覆盖新草稿。灰度期间发生多扣、越权、丢稿立即中止。服务端彻底停用前必须处理在途任务。

详见 [计划](HuahuaCut-Plan.md)、[技术方案](HuahuaCut-SFX-Development.md)、[Seed 适配](Seed.md)、[独立验收清单](Independent-Acceptance.md) 与 [签署表](HuahuaCut-Review.html)。签署表的通过数按外部签署证据填写，与自动化用例通过数分开记录。

## 候选包复测与构建

- 候选代码 9505414。Windows 主窗口在隔离数据目录成功启动并响应，创建了独立 WebView2 与引擎会话。没有在真实用户数据上运行内测。
- HuahuaCut-SFX-9505414-win64.zip 的 SHA-256 为 `B51D168248F5A120D31FFC8443036A3623C88995FECFC0CB7AE3B3263E9F1564`。安装包单独交付，不向 Git 提交二进制文件。
- 91 个顶层 Go 测试通过，分别为 cut 65、cutgw 17、sfxseed 8、cut-cloud 1。cut-engine 命令包无测试。另跑 core-engine 的 TestCutProductionGatewayOptIn 通过，共 92 项。go vet、前端类型检查和生产构建通过。桌面壳编译零警告零错误。未跑整个工具箱仓库测试，也未通过 Go 竞态检测，当前环境未启用 cgo。
- 复现步骤如下。使用单独输出目录，预先准备 Go、.NET SDK、Node、FFmpeg、Python Playwright 与 Chromium。模拟环境与实际供应商隔离。

```powershell
$ErrorActionPreference = "Stop"
$env:HUAHUA_CUT_CLOUD_URL = "http://127.0.0.1:9"
Push-Location apps/huahua-cut-ui
npm.cmd ci --no-audit --no-fund
npm.cmd run build
Pop-Location
dotnet build apps/huahua-cut -c Release -o build/sfx-check
Push-Location services/core-engine
go test -count=1 ./internal/cut ./internal/cutgw ./internal/sfxseed ./cmd/cut-cloud ./cmd/cut-engine
go test -count=1 ./cmd/core-engine -run '^TestCutProductionGatewayOptIn$'
go vet ./internal/cut ./internal/cutgw ./internal/sfxseed ./cmd/cut-cloud ./cmd/cut-engine
go build -o ../../build/sfx-check/cut-engine.exe ./cmd/cut-engine
Pop-Location
python docs/huahua-cut/sfx/smoke.py build/sfx-check/cut-engine.exe
Copy-Item -Recurse apps/huahua-cut-ui/dist build/sfx-check/cut-ui
Copy-Item docs/huahua-cut/sfx/Start-Preview.cmd build/sfx-check/
```
