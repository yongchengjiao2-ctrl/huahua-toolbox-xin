# R17 对话改片与光标验收

范围为本地候选。未接真实供应商，未扣费，未使用用户项目。模型生成时，已校验的完整动作会增量进入预览。用户确认前不改动工程。应用时剪辑引擎再通过 SSE 向时间线推送每一步。

| 任务 | 状态与证据 |
| --- | --- |
| 172 | PublishedAgent.tsx 取消方案下拉，仅展示首个有 planId 和 hash 的已发布对话方案名称，HH55 浏览器通过 |
| 173 | 已接入，published.go turnInput 区分已保存剧本和本轮指令，HH55AgentInput 验证指令参与摘要 |
| 174 | 已接入，时间线和选中 ID 绑定项目修订号，失效选择拒绝提交 |
| 175 | delete 映射 delete_clips，不连带删除其它轨道，R17Dialog |
| 176 | trim 缩短右边界，split 时间线内分割，R17Dialog |
| 177 | move 映射 move_clip，R17Dialog |
| 178 | subtitle 修改已有文本，caption 添加字幕，R17Dialog |
| 179 | volume 范围 0 到 2，R17Dialog 与 R17InvalidActions |
| 180 | music、sfx 仅接受已导入音频 ID，不下载或生成外部音乐，R17Dialog |
| 181 | transition 支持 7 个白名单转场，上限 5 秒，R17InvalidActions |
| 182 | R17Dialog 连续两轮编辑并逐轮撤销通过。当前已确认修订为上下文，不传完整历史聊天 |
| 183 | 先取预览摘要，显式确认后写入一次，整组撤销，HH27Timeline 与 R17Dialog |
| 184 | cutjob/actions.go 和 dialog_actions.go 双重限制，无原始 Op、路径或任意补丁，最多 64 步 |
| 185 | cutgw/dialog_stream.go 解析上游 SSE，cut_execution.go 逐项返回 NDJSON。执行阶段 engine.go streamEdits 发布 mcp.step，普通计划发布 plan.step 和 plan.patch |
| 186 | api.ts 逐条读取动作并校验序号及结果一致性，PublishedPlans.tsx 展示临时动作，useMCPPreview.ts 按项目和修订接收执行中的轨道 |
| 187 | store.ts 由动作结果定位光标，支持对话及 MCP |
| 188 | Timeline.tsx 对移动和执行中光标跟随到对应轨道和横向区域 |
| 189 | Timeline.tsx 高亮当前命中和新生成片段，不修改持久选择 |
| 190 | 普通计划逐条提交，批量逐条临时显示，TestMCPProgressBeforeCommit |
| 191 | 字幕追加使用单条 set_captions，R17Dialog |
| 192 | 音乐和音效使用独立 add_clip，R17Dialog |
| 193 | 计划卡和时间线临时计数均按步骤更新 |
| 194 | R17Dialog 暂停 260 ms 后断言下一步仍等待，再继续 |
| 195 | R17Dialog 停止后未写入草稿，计划模式保留此前已提交步骤 |
| 196 | R17Dialog 按批次 ID 一次撤销 |
| 197 | R17Dialog 首步在计时器首刻度内，十步整组约 1.89 秒，含暂停 |
| 198 | 对话任务摘要随项目落盘。MCP 使用同会话、相同请求 ID 和参数去重，内存窗口最多 256 条、10 分钟，R17Replay |

## R185 服务端与浏览器增量预览

- 客户端按任务协商 Accept 为 application/x-ndjson。仅已授权对话任务走流式请求，原 JSON 请求、上游忽略 stream 并直接返回 JSON、旧版网关均保留原路径。未自动重试不确定的推理。若供应商直接拒绝 stream，沿用原有失败处理和已配置的合规备用路由。
- 仅接入 OpenAI 兼容 chat/completions，解析标准单行 SSE 的 content 及单一 edit_timeline 工具参数增量，要求 finish_reason 和 [DONE]。不支持任意供应商自定义帧或多工具并行。按完整动作而非半个 JSON 字符串发布，最多 64 个。密钥、系统指令、任意路径字段不直接转发。
- 预览无摘要且不能应用。终帧需与增量动作完全一致，随后仍需显式确认。截断、序号错误和任务不匹配会撤回预览。断线后通过已有进度和结果接口恢复，不重发上游。保留鉴权、计费锁和任务幂等。
- TestR185StreamBeforeUpstreamDone 使用延迟 TLS 回环，通过通道强制上游等待接收端看到第一条才继续。首动作 6.24 毫秒，终帧 207.82 毫秒。TestR185Truncated 验证上游及任务流截断拒绝。
- TestR185StreamBrowser 使用真实 Chromium 和本机剪辑引擎，模拟任务服务必须收到浏览器首条可见的信号后才发第二条和终帧。验证首步时无应用按钮、项目未改动，终帧后确认应用及撤销。TestHH55AgentBrowser 另验普通 JSON 兼容。
- 以上为两段隔离回环测试，不代表公网代理或第三方真实供应商实测。复测时设置 HH49_UI 后执行 go test ./internal/cut ./internal/cutgw ./cmd/core-engine -run 'TestR185|TestHH55AgentBrowser|TestHH27' -count=1 -v。

## 本地验收记录

- 临时构建使用当前源码与相同锁文件的本机依赖。TypeScript 和 Vite 均通过。
- TestR17DialogTool 使用本地 TLS 模拟供应商，验证自然语言请求、音量与分割动作返回，拒绝额外字段。
- TestHH49BatchLifecycle 的提交、取消、非法操作与并发冲突均通过。初次回归发现计划通知先于动作事件，已将批量计划完成通知放到提交或撤回之后。
- TestHH50Browser 在 Chromium 画布观测三次实际绘制。对话已发布时分别为 25、196、377 毫秒，整组完成 557 毫秒。对话隐藏时分别为 24、200、379 毫秒，整组完成 559 毫秒。审批后逐步执行、单操作及失败撤回通过。时间线实点暂停、继续、停止通过，暂停 350 毫秒未推进，停止未写入。单操作曾出现刷新合并，已增加轨道即时补丁。
- TestHH55AgentBrowser 使用本地模拟服务，核对报价、确认、执行、应用、撤销。去除选择器后保留只读方案名，复测通过。
- 浏览器测试需设置 HH49_UI 指向最新构建 dist，另运行 go test ./internal/cut -run 'TestHH49BatchLifecycle|TestHH50Browser|TestHH55AgentBrowser' -count=1 -v。

复测在 services/core-engine 执行

```powershell
go test ./internal/cutjob ./internal/cut ./internal/cutgw -run 'TestR17|TestMCP|TestPlan|TestHH52ToolsAndRough|TestHH55AgentInput|TestHH27Timeline' -count=1 -v
```
