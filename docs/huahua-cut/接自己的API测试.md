# 给花花剪辑接上真实 AI（测试 → 正式收费）

## 思路：测试和正式版走同一条路

花花剪辑里所有云端 AI（对话改片、文案、标题、翻译、画面理解、识别字幕、配音、AI 图片）都只认一个东西：**花花云端网关**（`cutgw`）。
网关后面接哪家模型、Key 是什么、每次扣多少积分，全在网关的「路由」里配，客户端完全不碰 Key。

| 阶段 | 网关跑在哪 | Key 放哪 | 计费 |
|---|---|---|---|
| **现在测试** | 本机 `cut-cloud.exe`（测试后台） | 本机 `my-api.json`（启动时加密存进 `cut-gateway/routes.json`） | 默认 0 积分，可在 `prices` 里写价格试扣费 |
| **正式收费版** | 花花工具箱服务器（`core-engine` 以 server 模式运行，调用 `cutgw.Mount`） | 服务器后台「AI 路由」（`PUT /api/v1/cut/admin/routes`，Key 用 `HUAHUA_MASTER_KEY` 加密） | 工具箱的积分 / 会员体系，按次、千字、分钟、张计价，失败自动退 |

所以现在测试时填的东西（baseUrl、模型名、能力）到正式版**原样搬到后台**，再填上价格就是收费版本。客户端不用改。

## 现在怎么测（Windows 实测包）

1. 用记事本打开实测包里的 `my-api.json`，把 `apiKey` 换成你自己的 Key；不用的能力整行删掉，用不上的 provider 保留「填你的 Key」就会被跳过。
2. 双击 `4-接自己的API测试.bat`：
   - 开一个「测试后台」窗口（本机 `cut-cloud.exe`，地址 `http://127.0.0.1:18710`），日志里会列出接入了哪些能力；
   - 自动用测试账号 `me / 123456` 登录（送 1000 测试积分），把账号交给花花剪辑；
   - 打开花花剪辑。**设置 → AI 与账号 → 已接入的 AI 服务** 能看到带「测试」标记的服务。
3. 测完关掉「测试后台」窗口即可。数据在 `%LOCALAPPDATA%\HuahuaCut-mytest`，不影响正式版。

### 能力和模型要求

| 键 | 用在哪 | 模型要求 |
|---|---|---|
| `agent` | AI 对话改片（花花大脑） | 对话模型，**必须支持 OpenAI 工具调用（tools）**：DeepSeek-chat、通义千问、GPT-4o 系列等 |
| `copywrite` / `title` / `translate` | 文案、标题、字幕翻译 | 任意对话模型 |
| `vision` | 素材分析里的画面描述、按画面找镜头 | 能看图的模型（OpenAI 格式 `image_url`）：gpt-4o-mini、Qwen-VL 等 |
| `asr` | 识别字幕、**逐字字幕** | `/audio/transcriptions`，要支持 `response_format=verbose_json`：whisper-1、whisper-large-v3 等。逐字字幕还要词级时间戳；只返回整段文字的模型会提示换模型 |
| `tts` | AI 配音 | `/audio/speech`，写成 `模型:音色`，如 `tts-1:alloy` |
| `cover` | AI 图片 / 封面 | `/images/generations`，返回 b64_json 或 url |

任何「OpenAI 兼容」的服务都可以填：DeepSeek、通义千问（DashScope 兼容模式）、硅基流动、智谱、Moonshot、OpenAI、各家中转站。

## 逐字字幕为什么之前报错

逐字字幕原来只走本机：要电脑上装 Python 3 和 `faster-whisper`，第一次还要从 Hugging Face 下载模型。大多数电脑没有这些，就会报错。
另外 Windows 自带的 `WindowsApps\python.exe` 只是「去应用商店安装」的占位程序，以前会被误当成 Python。

现在：

- **登录云端（或用上面的测试后台接了 `asr`）时，逐字字幕直接走云端识别**，用词级时间戳断句，不用装任何东西；
- 没登录才用本机 Python，并且跳过占位 python；缺 `faster-whisper`、模型下载失败都会给出中文的解决办法。

## 正式版上线要做的事

1. 服务器 `core-engine` 设置 `HUAHUA_MASTER_KEY`（加密 Key 用），已在 server 模式挂好 `cutgw`。
2. 管理员在后台把 `my-api.json` 里的每一项录成路由：`id`（如 `agent.std`）、`name`、`capability`、`kind`、`baseUrl`、`apiKey`、`model`、`voice`、**`price` + `unit`**、`default`。
3. 花花剪辑默认连 `huahua-toolbox.duckdns.org`，用户从花花工具箱打开就带着账号和积分，扣费、失败退款、余额都在服务器侧。
4. 本机的 4 个剪法（花花快剪 / 声音精修 / 逐字字幕 / 成片体检）现在标「测试中 · 免费」；要收费时，把它们也放进云端目录定价（正式版再做）。
