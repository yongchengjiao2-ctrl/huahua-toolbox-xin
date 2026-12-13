---
name: huahua-cut-voiceover
description: 为花花剪辑（HuahuaCut）草稿生成 AI 配音（TTS）并放到时间线上，同时生成对齐的字幕。用户说「配音」「AI 配音」「文字转语音」「给视频加旁白」，并且花花剪辑 MCP（huahua-cut）已连接时使用。
---

# 花花剪辑 · AI 配音

文案 → 逐句语音 → 配音轨 + 同步字幕。用哪种 TTS 由你决定：用户指定的服务优先，其次是本机可用的 TTS，
花花剪辑只负责导入音频、排布时间线和字幕。

## 前提

- 花花剪辑 MCP `huahua-cut` 已连接；时间单位是微秒。
- 需要同级目录的 `huahua-cut-captions`（断行规则）。

## 流程

1. **定文案与音色**：用户给的文案，或 `get_project` 里的文本片段。问清（或按默认）：音色 / 情绪 / 语速、从哪里开始（默认 0 或用户指定的位置）。
2. **切句**：按句号 / 问号 / 感叹号切成句子，每句一个音频文件，便于字幕对齐和单句重做。
3. **生成语音**（任选其一，输出 WAV / MP3，文件名按顺序 `001.wav`、`002.wav`…，放在用户的工程目录或临时目录）：
   - 用户指定的 TTS 服务 / API。
   - 本机花花工具箱自带的 TTS（如果用户开着本机 TTS 服务，按它的接口调用）。
   - `edge-tts`（需要联网）：
     ```bash
     pip install edge-tts
     edge-tts --voice zh-CN-XiaoxiaoNeural --rate +0% --text "第一句" --write-media 001.mp3
     ```
   生成不了就如实说明，不要用静音或别的声音冒充。
4. **排时间**：写 `lines.json`：`[{"text": "第一句", "file": "绝对路径/001.wav"}, ...]`
   ```bash
   python3 scripts/voiceover_timeline.py --lines lines.json --out timeline.json --start-us <起点> --gap 0.15
   ```
   得到每句的 `startUs` / `durationUs` 和拆好行的字幕 `cues`。
5. **进时间线**（建议用 `submit_edit_plan`，用户点「执行」后多光标落位，整组一次撤销）：
   - `import_media`：全部音频路径 → 按文件名找到各自的 `mediaId`。
   - `add_track`：`{"kind": "audio", "name": "配音"}`（已有就复用）。
   - 每句 `add_clip`：`{"mediaId", "trackId", "startUs", "asAudio": true}`。
   - `set_captions`：`{"cues": <timeline.json 的 cues>, "replace": false}`。
   - 配音盖住原声时，可把视频片段 `set_clip` `{"volume": 0.2}` 压低原声。
6. **检查**：`get_project` 核对配音片段与字幕数量、总时长；提醒用户在花花剪辑里试听，单句不满意可只重做那一句。

## 规则

- 单句过长（>40 字）先拆再配，节奏更自然。
- 数字、英文缩写按口播习惯改写后再送 TTS（例如「3.5」→「三点五」），但字幕保留原文写法。
- 不要覆盖用户已有的配音轨，除非用户要求。
