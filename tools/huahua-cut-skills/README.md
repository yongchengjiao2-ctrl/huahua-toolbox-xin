# 花花剪辑 Skill

配音、识别字幕、文稿匹配由编程工具（Claude Code、Codex、Cursor…）自己的 AI 能力完成，通过花花剪辑的 MCP 读写时间线。

| Skill | 做什么 |
| --- | --- |
| `huahua-cut-voiceover` | 文案 → 逐句 TTS → 配音轨 + 同步字幕 |
| `huahua-cut-captions` | 人声 → 识别 → 字幕轨 |
| `huahua-cut-script-align` | 文稿 + 人声 → 文字以文稿为准的字幕 |

## 安装

1. 连接 MCP：花花剪辑右侧 Agent 面板 → 复制连接命令，在编程工具里执行（或 `cut-engine.exe mcp-config`）。
2. 把本目录下的三个文件夹**一起**复制到编程工具的 Skill 目录（它们共用 `huahua-cut-captions/scripts`）：
   - Claude Code：`~/.claude/skills/`（或项目里的 `.claude/skills/`）
   - 其它工具：按各自的 Skill / 规则目录放置，或直接把 `SKILL.md` 内容作为指令。

安装包里的位置：`<花花工具箱安装目录>/tools/huahua-cut-skills/`。

## 依赖

- Python 3.9+
- 识别（可选）：`pip install faster-whisper`
- 配音（可选，任选其一）：用户指定的 TTS 服务、本机 TTS、`pip install edge-tts`
- `ffprobe`（花花工具箱自带的 FFmpeg 目录里有）
