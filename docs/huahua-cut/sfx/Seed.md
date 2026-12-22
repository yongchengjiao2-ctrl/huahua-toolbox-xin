# Seed Audio 1.5 适配器

依据 [方舟音频生成 API](https://console.volcengine.com/ark/region%3Acn-beijing/docs/generate-audio-api) 和 [Seed Audio 1.5 教程](https://console.volcengine.com/ark/region%3Acn-beijing/docs/seed-audio-1-5) 实现。核验日期为 2026-12-15。

服务端通过 internal/sfxseed.Submit(ctx, Input) 同步提交一次 POST 至 https://ark.cn-beijing.volces.com/api/v3/contents/generations 。默认模型为 doubao-seed-audio-1-5-261128。密钥仅用于该 POST，网关负责请求去重。RequestID 是本地关联标识，方舟未承诺据此去重。超时上限 15 分钟，调用方可设置更短期限。

| 模式 | 请求内容 | 本适配器的输入限制 |
| --- | --- | --- |
| text | 单条文本，提示词中附目标秒数 | 单轨，实际时长由模型决定 |
| video | 文本与 reference_video | 单轨，MP4，声明时长 4 至 360 秒。StageVideo 回调须返回已授权的私有 TOS 对象地址 |
| separate | 文本与 separate_audio | 单个 2 至 360 秒的 PCM16 WAV，使用 Base64 data URI，提示词指定 1 至 6 轨 |

视频接口未列出 Base64 输入。回调缺失时本地拒绝。暂存服务负责验证真实视频参数、限制桶权限和清理对象。适配器仅识别 MP4 容器头。网关可施加更严格的大小和时长限制。

输出请求使用 WAV、44100 Hz 和水印。仅允许 HTTPS 精确域名 ark-acg-cn-beijing.tos-cn-beijing.volces.com，来自官方响应示例。禁用重定向，不转发密钥。每轨最多 90 MiB，校验 RIFF 长度、块边界、声道、PCM16 格式、字节率、帧对齐和有效数据长度。结构校验无法判断声音内容或静音。若实际返回新域名，须复核后更新白名单。

Result.DurationMs 直接取 usage.duration_ms，分轨已汇总，不再乘轨数。usage.final_duration_ms 是后处理时长。ready 仅在所有预期轨道通过校验后返回。明确拒绝返回 failed 与 nil。超时、未知响应、缺轨或下载失败返回错误，可能已产生费用，保留可用的任务 ID 和用量供核对。Query 不支持查单，禁止自动重发。

在 services/core-engine 下运行 go test ./internal/sfxseed 和 go vet ./internal/sfxseed。适配器测试使用内存 HTTP 替身，无需账户或网络。
