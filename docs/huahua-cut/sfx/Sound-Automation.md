# 花花剪辑 · AI 听音与自动声音设计

2026-12-16 · claude/huahua-cut-rebuild · Windows 本机测试版

**本机验收通过，收费云端暂未通过。** 桌面双击「花花剪辑」。这次独立安装，沿用原花花剪辑数据，启动前已备份设置与工程目录下的 JSON，不替换花花工具箱。原工程、模型、用户令牌均不随 Git 分发。

## 第一次试用

1. 新建测试工程，在时间线第 1 秒与第 5 秒分别加入“关门”和“脚步”两段文字，各持续 3 秒。打开音效页，选择「全自动声音设计」再选「先预览方案」。试听两处候选，按需取消勾选或换音。
2. 点击「本地一键铺轨」会直接应用已匹配的事件。要恢复，点击「撤销本次铺轨」。若已做其他剪辑，先核对历史，避免撤销后来的操作。建议先试听对白和环境声的平衡。
3. 打开「AI 听音打标」，从音效库或工程音频中选几条，听音后核对标签、描述与同步点，审核保存。队列可停止，当前一条会先完成。标签撤销记录只保留在本次面板会话。库标注保存到本机独立文件，不写共享索引。第一次最多分析前 60 秒，重听相同内容可走缓存。
4. 缺音时可把事件填入「音效工作室」的文字生成区。选 3 秒，输入 three loud knocks on a wooden door，点击「本机 Woosh 生成并导入」。试听后勾选候选放入时间线。建议串行运行并留出数 GB 空闲内存。模型每次随机采样，短时长可能裁尾。此机开放权重标注 CC BY-NC 4.0，仅用于非商业测试，未核实商业授权。

## 功能与限制

本地模式不消耗云端积分。它读取标记、字幕、切点、动画、快速运镜、分镜与已有镜头分析，优先匹配工程已标注音频，再查工具箱音效库。重叠或密集事件会被压缩，对白附近会降低音量。选区限定同步点，起音可略早于选区。倒放和曲线变速不映射已有镜头的素材时间。每批最多 128 个事件，落轨前校验工程版本并整组提交。

没有字幕、动作线索或已有分析的长镜头可能没有候选。本机模式不会逐帧识别所有动作，也不会为缺音自动购买生成。YAMNet 识别 521 类，描述由分类标签组合，同步点按能量起始估算。最高分不代表全部标签正确。素材路径断开时仅有索引不能保证试听或导入。

视觉模式每次最多 60 秒，最多 8 帧。先询价，在确认后只发送选区合成画面的静帧，不发声音。一次报价有效 3 分钟，绑定账号、工程版本、范围和模型。网关按张或次估算，失败先核账。该电脑配置的云端 /api/v1/cut/ai/catalog、/api/v1/cut/v1/balance、/api/v1/cut/v1/models 返回 HTTP 404。待服务端开放剪辑网关、模型与计费路由，并用授权测试账户核对报价、扣费、故障及退款后才能验收收费功能。未发起生产付费请求。

## 本机 API

打开软件后在 PowerShell 运行同目录 Test-SoundAPI.ps1。它只读取运行状态，动态端口以当前进程为准。程序从本机 %LOCALAPPDATA%\HuahuaCut\engine.json 读取 url 和 token，只对回环地址发送 X-Cut-Token。不要复制令牌或把服务暴露到公网。

下表相对 /api/cut/sfx/。时间为微秒，工程版本 rev 由 GET /api/cut/projects/{id} 返回的 project.rev 获取。

|方法与路径|输入和结果|
|---|---|
|GET listener、GET woosh|查询可用性，实际模型仍需推理验证|
|POST listen|projectId 及 libraryId 或 mediaId 二选一，返回 tags、description、confidence、syncUs、previous 系列字段和 cached|
|POST listen/save|同一目标加 tags、description、syncUs。expected 传旧值对象用于拦截过期覆盖|
|GET annotations?projectId=…|读取工程媒体标注|
|POST auto-plan|projectId、rev、mode 为 local 或 vision、startUs、endUs。返回 events 与 warnings，endUs 为 0 表示片尾|
|POST auto-apply|projectId、rev、events，只传已选且有素材的事件。版本冲突 409|
|POST vision-quote|projectId、rev、startUs、endUs，返回帧数和预计积分。确认后才将 quoteId 传给 vision 规划|
|POST woosh|projectId、prompt、durationUs 为 100000 至 5000000。成功导入工程媒体，不写时间线|

## 开发分工和终审

听音窗口交付 ONNX 转换、中文分类及测试。自动设计窗口交付规划、匹配与批量提交。界面窗口交付打标审核和设计面板。生成窗口交付离线 Woosh 执行器。独立验收窗口交付 Chromium 测试。主窗口负责接口整合、模型授权确认流程、本机安装和终审。

- Windows 外壳与前端构建通过。五个 Go 包合计 97 个顶层测试通过，另有生产网关默认开关测试通过，go vet 通过。听音 Python 5 项、Woosh Python 3 项通过。
- Chromium 临时工程覆盖鉴权、检索、试听、空库、跨工程、标注、重复规划、批量失败、铺轨及撤销。精确来源校验已修复相似域名前缀问题。视觉模拟网关验证抽帧、单次授权及过滤越界事件。
- 安装版 WebView2 主窗响应，服务可读 8502 条索引。用安装版引擎隔离工程实测真实库，两个事件均命中并落轨，成功整组撤销。一次门响素材也被打上打字机标签，保留人工复核。
- 本机 API 实测生成 3 秒敲门声约 24 秒，YAMNet 返回敲门、门响、闷响，最高分 0.86。已验证缓存及标注回读。这是单次样例，未做全库准确率或成片听感评估。

## 重建与复测

仓库根目录执行以下 PowerShell。需要 Node、Go、.NET SDK、WebView2、FFmpeg、FFprobe 和 Python 3.11。使用独立构建目录，模型和虚拟环境留在本机。下载器校验官方 YAMNet 权重 SHA-256 后转换。WooshRoot 可省略，启用时需已有 Woosh 源码、.venv、三个检查点及当前用户的 roberta-large 分词器缓存。

~~~powershell
$build = Join-Path $env:TEMP ("cut-build-" + [guid]::NewGuid())
dotnet build apps/huahua-cut -c Release -o $build
Push-Location apps/huahua-cut-ui
npm.cmd ci
npm.cmd run build
Copy-Item dist "$build/cut-ui" -Recurse
Pop-Location
Push-Location services/core-engine
go build -o "$build/cut-engine.exe" ./cmd/cut-engine
Pop-Location
python -m pip install numpy onnxruntime h5py onnx
python services/core-engine/internal/cut/listener/download.py --model "$build/model"
$installed = & ./docs/huahua-cut/sfx/Install-SoundBuild.ps1 -Build $build -Model "$build/model/yamnet.onnx" -WooshRoot 'D:\音效生成'
python docs/huahua-cut/sfx/auto-smoke.py "$installed/cut-engine.exe" --ui "$installed/cut-ui"
~~~

安装目录位于 %LOCALAPPDATA%\Programs\HuahuaCut 下，按时间保留版本。需要回退时先关闭应用，再将桌面快捷方式指回上一个版本目录中的 HuahuaCut.exe。请保留 %LOCALAPPDATA%\HuahuaCut 中的工程与素材。
