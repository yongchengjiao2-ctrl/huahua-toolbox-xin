---
name: huahua-cut-script-align
description: 花花剪辑（HuahuaCut）文稿匹配：把用户的文稿按人声对齐成字幕，文字以文稿为准、时间以人声为准，通过花花剪辑 MCP 写回时间线。用户说「文稿匹配」「按稿子出字幕」「导入文案对齐」，并且花花剪辑 MCP（huahua-cut）已连接时使用。
---

# 花花剪辑 · 文稿匹配

识别只用来取时间，字幕文字一律用文稿原文（识别错字、同音字都会被文稿纠正）。

## 前提

- 花花剪辑 MCP `huahua-cut` 已连接；时间单位是微秒。
- 需要同级目录的 `huahua-cut-captions`（复用它的 `transcribe.py` 与断行规则）。

## 流程

1. **拿到文稿**：用户贴在对话里、给文件路径，或时间线上已有文本片段（`get_project` 里 kind 为 text 的片段）。保存为 `script.txt`（UTF-8）。
2. **取声音**：`extract_audio`（整条时间线不传 `mediaId`）。记下 `path`、`startUs`。
3. **识别取时间**：逐词时间越细越准。
   ```bash
   python3 ../huahua-cut-captions/scripts/transcribe.py --input <path> --out words.json --model small --language zh
   ```
   也可以用你自己的识别能力，只要整理成 `{"words":[{"word","start","end"}]}`（秒）。
4. **对齐**：
   ```bash
   python3 scripts/align.py --script script.txt --words words.json --out cues.json --offset-us <startUs>
   ```
   输出里的 `coverage` 是文稿与人声的吻合度：
   - ≥ 0.8：正常，直接写回。
   - 0.6–0.8：可用，告诉用户哪些行（`unmatched`）可能是临场改词或漏读。
   - < 0.6：文稿和人声对不上（念的不是这份稿 / 识别语言不对 / 选错了素材），先问用户，不要写回。
5. **写回**：`set_captions`，`{"cues": <cues.json 的 cues>, "replace": true}`，可带 `style`。
6. **检查**：`get_project` 核对条数与时间范围，提醒用户在花花剪辑里播放确认。

## 规则

- 断行默认一行 ≤16 个中文字（`--max-chars` 可调），标点默认去掉（`--keep-punct` 保留）。
- 不改文稿内容；用户要求润色时先确认再改。
- 识别失败如实说明，不要生成假的时间。
