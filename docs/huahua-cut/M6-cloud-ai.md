# M6 云端 AI：OpenAI 兼容接口 + 按次扣积分

## 一句话

后台录入第三方按次付费 API（任何 OpenAI 兼容服务）并设定单价；用户在花花剪辑里登录花花账号，点「生成」就扣积分出结果。

- 失败、超时、暂停都会全额退回积分。
- 结果直接放进时间线，可以撤销、修改，也可以改参数重新生成。

## 组成

| 部分 | 位置 | 说明 |
|---|---|---|
| 网关 | `services/core-engine/internal/cutgw/` | 新增目录，没改 699 原有代码。只调用会员系统的 `ReserveCreditsWithTeam` / `SettleReservation` / `RefundReservation` / `GetState` 和账号系统的 `AuthenticateToken` |
| 本地联调服务器 | `services/core-engine/cmd/cut-cloud/` | 自带账号、积分、网关，加 `-mock` 会挂一个假的第三方 API |
| 花花剪辑引擎 | `internal/cut/cloud.go`、`cloud_runners.go`、`aihub.go` | 登录、余额、目录合并，以及一键生成任务（暂停 / 继续 / 改参数重新生成） |
| 花花剪辑界面 | `editor/AIGen.tsx`、AI 面板 | 账号条、生成卡片、生成记录 |

## 接口（前缀 `/api/v1/cut`，Bearer 用户 JWT）

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/v1/models` | 已开通的服务、单价、单位 |
| POST | `/v1/chat/completions` | 文案、标题、翻译，支持 `stream` |
| POST | `/v1/images/generations` | AI 图片，按张计费，`n` ≤ 4 |
| POST | `/v1/audio/speech` | 配音，返回音频 |
| POST | `/v1/audio/transcriptions` | 识别字幕，multipart；按分钟计费时以上游返回的实际时长结算 |
| GET | `/v1/balance` | 积分余额 |
| GET | `/ai/catalog` | 花花剪辑服务目录，卡片上显示「x 积分 / 次」，不需要登录 |
| GET / PUT | `/admin/routes` | 后台：列出 / 新增或修改服务（仅管理员） |
| DELETE | `/admin/routes/{id}` | 后台：删除服务 |

**请求**
- `model` 填服务 ID（如 `tts.std`）；不填就用该类的默认服务。
- 上游地址、Key、真实模型名都不会出现在任何返回里。

**响应头**
- `X-Huahua-Charged`：本次冻结的积分。
- `X-Huahua-Balance`：结算后的余额。

**错误码**
- 401：未登录。
- 402：积分不足。
- 上游出错：返回「…，积分已退回」，消息里不含地址和 Key。

用 OpenAI SDK 也能直接调：

```python
from openai import OpenAI
c = OpenAI(base_url="https://你的域名/api/v1/cut/v1", api_key="<用户登录得到的 JWT>")
c.chat.completions.create(model="copy.std", messages=[{"role": "user", "content": "三十秒介绍新品口红"}])
```

## 计费规则

- 冻结额 = 单价 × 用量 × 会员折扣。会员折扣沿用工具箱现有规则。
- 用量按单位计算：

  | 单位 | 用量 |
  |---|---|
  | 次 | 1 |
  | 千字 | 输入字数 ÷ 1000，向上取整，至少 1 |
  | 张 | 张数 |
  | 分钟 | 实际时长向上取整 |

- 成功：按实际用量结算。
- 失败、网络断开、用户暂停（请求被取消）：全额退回。
- 流式对话已经返回内容后才中断：照常结算，因为上游已经收费。
- 账本场景名是 `cut_chat` / `cut_image` / `cut_speech` / `cut_transcription`，在后台的积分流水里能看到。

## 录入一个第三方 API

用管理员账号的 JWT：

```bash
curl -X PUT https://你的域名/api/v1/cut/admin/routes -H "Authorization: Bearer $ADMIN_JWT" -H "Content-Type: application/json" -d '{
  "id": "tts.std", "name": "情感配音", "capability": "tts", "kind": "speech",
  "baseUrl": "https://api.第三方.com/v1", "apiKey": "sk-...", "model": "tts-1", "voice": "nova",
  "price": 1, "unit": "千字", "tags": ["推荐"], "enabled": true, "default": true
}'
```

**字段说明**
- `kind`：`chat` / `image` / `speech` / `transcription`，对应上面四个端点。
- `capability`：决定显示在花花剪辑的哪张卡片上。
  - `copywrite` 文案、`title` 标题、`translate` 字幕翻译：对应 chat。
  - `tts` 配音：对应 speech。
  - `asr` 识别字幕：对应 transcription。
  - `cover` AI 图片：对应 image。
- `baseUrl`：和 OpenAI SDK 的 `base_url` 填法一样。网关会在后面接 `/chat/completions` 等路径。
- `apiKey`：
  - 用 `HUAHUA_MASTER_KEY` 做 AES-GCM 加密后，存进 `数据目录/cut-gateway/routes.json`。
  - 读取时只返回 `hasKey: true`，不返回 Key 本身。
  - 改价时不填 `apiKey`，就保留原来的 Key。
- 同一能力可以录多家服务：用户在卡片上选，`default` 那家排第一。

## 花花剪辑里怎么用

1. 打开 AI 面板，在顶部账号条登录花花账号，显示余额。旁边的「+」可以随时新建项目。
2. 在卡片上填一句要求，点「生成 · x 积分/次」：
   - 配音：放到播放头位置。
   - 识别字幕：处理选中的片段；不选就识别主轨，结果放到「字幕」轨。
   - 翻译：译文放到新的「字幕 · 英语」轨，与原字幕时间对齐。
   - 标题：放到画面上方。
   - AI 图片：放到「AI 图片」轨。
   - 文案：结果显示在卡片里，可以「拿去配音」或「加到画面」。
3. 生成过程中，卡片下方有进度条和「暂停」按钮，暂停后这次的积分退回。
4. 「生成记录」里每一条都可以：
   - 继续
   - 修改参数后「按新要求生成」：替换时间线上上一次的结果
   - 重新生成
   - 定位：选中并跳到生成的片段
   - 移除记录
5. 每次 AI 放进时间线的内容都是一步历史，Ctrl+Z 一下就能撤掉。
6. 生成中切到别的项目或新建项目，任务会继续跑，结果放回原来的项目。
7. MCP：`run_ai_task` 也能调用这些云端能力，编程工具可以替用户一键生成。

## 本地联调

```bash
cd services/core-engine
go run ./cmd/cut-cloud -addr 127.0.0.1:18700 -data ./cut-cloud-data -admin admin:admin123 -grant alice:30 -mock
HUAHUA_CUT_CLOUD_URL=http://127.0.0.1:18700 go run ./cmd/cut-engine -ui ../../apps/huahua-cut-ui/dist
```

- 账号：`alice` / `123456`。
- 用 `-mock` 时，提示词里带：
  - 「失败」：返回 500，演示退款。
  - 「慢」：一直等待，演示暂停。

## 上线（待确认，需要改 v699 后台）

网关要和工具箱共用账号和积分，所以必须挂在云端的 core-engine 里（`HUAHUA_MODE=server`）。需要在 `claude/v699-fixes` 的 `cmd/core-engine/main.go` 注册路由处加一行：

```go
if mode == "server" { _, _ = cutgw.Mount(mux, cfg.DataDir, authSvc, memberEngine) }
```

另外还需要：
- 在 Caddy 里放行 `/api/v1/cut/*`。
- 如果 main.go 的鉴权中间件拦截了未登录请求，把 `/api/v1/cut/ai/catalog` 加进公开路径。

`internal/cutgw` 已在 `claude/v699-fixes` 的代码上编译并通过测试。

花花剪辑默认连 `https://huahua-toolbox.duckdns.org`，可用 `HUAHUA_CUT_CLOUD_URL` 覆盖，登录框里也能改。
