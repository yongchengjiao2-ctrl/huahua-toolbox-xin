---
name: huahua-cut-captions
description: 为花花剪辑（HuahuaCut）草稿识别人声并生成字幕，通过花花剪辑的 MCP 写回时间线。用户说「识别字幕」「加字幕」「自动字幕」「语音转字幕」，并且花花剪辑 MCP（huahua-cut）已连接时使用。
---

# 花花剪辑 · 识别字幕

人声 → 带时间的文字 → 花花剪辑字幕轨。用什么语音识别由你决定（本机 faster-whisper、你自己的识别能力、用户给的云接口都可以），
花花剪辑只负责提供声音和接收字幕。

## 前提

- 花花剪辑正在运行，MCP 服务 `huahua-cut` 已连接（没有就让用户在花花剪辑右侧 Agent 面板复制连接命令）。
- 时间单位全部是**微秒**（1 秒 = 1000000）。

## 流程

1. **确认对象**：`get_editor_info` → `get_project`。默认识别整条时间线的混音；用户指定某个素材时用它的 `mediaId`。
2. **取声音**：`extract_audio`（16 kHz 单声道 WAV）。
   - 整条时间线：不传 `mediaId`；只要一段就传 `startUs` / `endUs`。
   - 记下返回的 `path` 和 `startUs`（后面要把时间加回去）。
3. **识别**（任选其一，结果统一成 `words.json`：`{"words":[{"word","start","end"}]}`，单位秒）：
   - 本机 faster-whisper（离线、免费）：
     ```bash
     pip install faster-whisper            # 一次
     python3 scripts/transcribe.py --input <path> --out words.json --model small --language zh
     ```
     退出码 3 = 没装 faster-whisper，4 = 模型下载不了（按输出的 `fix` 处理），**不要编造字幕**。
   - 你自己的 / 用户提供的识别服务：把逐词（或逐句）时间整理成同样的 `words.json`。只有逐句时间时，把每句当一个 word。
4. **断行**：
   ```bash
   python3 scripts/words_to_cues.py --words words.json --out cues.json --offset-us <extract_audio 的 startUs>
   ```
   默认一行 ≤16 个中文字、按标点和 0.45 秒停顿断开、去掉标点（剪映风格）。横屏可用 `--max-chars 22`。
5. **写回**：读 `cues.json`，调用 `set_captions`：
   ```json
   {"cues": [...], "replace": true, "style": {"size": 0.055, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": 0.12, "bold": true}}
   ```
   字幕会进名为「字幕」的文本轨；`replace: true` 替换旧字幕。字幕多（>200 条）时分几次提交，第一次 `replace: true`，之后 `false`。
6. **检查**：`get_project` 看字幕条数与首尾时间；告诉用户可以在花花剪辑里播放核对，样式可在右侧「文本」里改。

## 规则

- 识别失败就如实说明原因，不要生成假的字幕。
- 中文默认 `--language zh`；中英混说可不传语言让模型自动判断。
- 用户已经有文稿时，改用 `huahua-cut-script-align`（文字以文稿为准，只用识别取时间）。
