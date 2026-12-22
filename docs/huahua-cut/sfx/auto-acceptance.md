# AI 听音与本地自动铺轨独立验收

在仓库根目录用 PowerShell 运行。需要 FFmpeg、FFprobe、Python Playwright 与 Chromium，候选引擎旁应有 sound-tools/listener、sound-tools/model/yamnet.onnx 以及可运行 NumPy 和 ONNX Runtime 的 Python。可通过 HUAHUA_CUT_SOUND_TOOLS 和 HUAHUA_CUT_PYTHON 显式指定测试副本。不要使用 Python -O。

~~~powershell
python docs/huahua-cut/sfx/auto-smoke.py 路径\cut-engine.exe --ui 路径\dist
~~~

省略 --ui 时使用 apps/huahua-cut-ui/dist。--baseline 只测旧版检索、试听、空库和基本会话，不计为新功能通过。脚本分两次启动临时引擎，独立数据、索引、用户目录和浏览器上下文，强制云端指向本机废弃端口。结束时检查索引原文不变并清理临时目录。异常退出、缺模型、缺包或跳过用例均不可签收。

## 核验标准

| 路径 | 通过条件 |
| --- | --- |
| 会话 | music、plan、listener、annotations、listen、listen/save、auto-plan、auto-apply、vision-quote 缺令牌和错令牌均为 401。外域及三个伪本机前缀携带有效令牌均为 403。 |
| 检索 | 两段 48 kHz 合成短音，300 ms 起音。检索“木门 重关 /金属”只命中一项，试听不导入。 |
| 听音 | 真实本机推理首次未缓存，返回标签、描述、模型及有效置信度，同步点误差不超过 30 ms。人工修改后可检索，再读命中缓存且反映新描述，撤销恢复旧值。拒绝双来源和越界同步点。 |
| 自动设计 | 甲工程两段文字触发 1、5 秒两个事件，预览不写轨。第二条素材无效时不新增媒体和版本。一次应用生成两处匹配，检查事件 ID 与源内同步点，旧版本重放返回 409，重新分析不重复，单次撤销恢复原轨道与媒体。 |
| 空库 | 显示空库提示，两个待配事件均未匹配，不导入、不铺轨、不调用生成。 |
| 工程隔离 | 乙工程不能写甲工程媒体标注。暂扣甲工程真实本地分析响应，进入空工程乙后放行，乙无旧方案且按钮禁用，甲乙轨道不变。 |
| 费用 | 未登录询价为 401，缺失和伪造报价均拒绝。仅模拟浏览器报价，确认按钮默认禁用，勾选后可用，取消后消失。拦截浏览器外部请求、付费任务和非本地分析，不点击付费确认。 |

## 补充回归

~~~powershell
Set-Location services/core-engine
$env:HUAHUA_CUT_CLOUD_URL='http://127.0.0.1:9'
go test ./internal/cut -run '^(TestAutoSound.*|TestSFXAcceptance.*|TestSFXExport|TestSFXAtomic|TestSFXRevision|TestMusicLibrary)$' -count=1 -v
~~~

## 证据边界

合成音文件名用于检索与字幕匹配。正弦短音不能证明真实关门或脚步识别准确率。浏览器报价桩不产生有效云端报价，不能验证实际扣费、退款、重试或云端账户切换。另需用授权实录评估标签质量和混音效果，在隔离账本网关验证报价过期、重复确认、跨账号、价格变化和断线。Chromium 验收不涵盖 WebView2 安装和冷启动。

主窗口复测已覆盖两处并发风险。标注保存及撤销传 expected，旧标注不匹配时拒绝覆盖。铺轨撤销传 rev，在历史锁内核对工程版本。安装版通过过期写入拒绝和过期撤销 409 断言。普通 API 客户端仍需主动传入这些条件。
