---
name: huahua-cut
description: 花花剪辑（HuahuaCut）整体剪辑 Skill。通过花花剪辑 MCP 直接在用户打开的草稿里剪辑：自动切点 / 去空白开头、识别字幕与字幕制作、文稿匹配字幕、配音、音频整理（音量、淡入淡出、去静音、响度）、导出成片与成片质检。只要用户提到花花剪辑、草稿、时间线、剪片、字幕、配音、音频、导出、质检，或连接了 huahua-cut MCP，就用这个 Skill。
---

# 花花剪辑 · 整体剪辑 Skill

你通过 MCP 服务 `huahua-cut` 操作用户在「花花剪辑」里打开的草稿。用户在界面上实时看到每一步，并能一键撤销。
本 Skill 内置四个剪辑模块，原文取自 [zaddy99999/video-editing-skills](https://github.com/zaddy99999/video-editing-skills/tree/e2b8e1c3d1685de0a4f3d00efbf758988244c492)（MIT，见 `modules/LICENSE`），与 AIYOUMOVIE 默认内置的四个 Skill 是同一提交：

| 模块 | 目录 | 用途 |
|---|---|---|
| 自动切点 | `modules/auto-cut/` | 长素材找切点（场景变化 + 停顿）、去黑场 / 加载画面开头 |
| 字幕制作 | `modules/captions/` | faster-whisper 逐词时间戳、断句、字幕时间 |
| 音频整理 | `modules/audio-polish/` | 响度测量、去静音、接缝淡变 |
| 成片质检 | `modules/render-qc/` | 尺寸 / 帧率 / 时长 / 响度 / 黑帧 / 冻帧检查、样张、确认后交付 |

本 Skill 由花花剪辑内置，通过 MCP 读取：`get_skill {name:"huahua-cut"}` 返回本文和本机目录 `dir`，文中的相对路径（`modules/...`、`huahua/...`、`reference/...`）都相对于 `dir`；读其它文件用 `get_skill {name:"huahua-cut", file:"modules/auto-cut/SKILL.md"}`，运行脚本时拼成绝对路径（如 `node "<dir>/modules/auto-cut/scripts/suggest-cuts.mjs"`）。

模块原文里的脚本都还能用，但**它们输出新文件；在花花剪辑里，结果要落回草稿时间线**。下文「落地方式」说明每个模块怎么换成 MCP 操作。只有用户明确要「直接出文件、不进草稿」时才照原文生成文件。

## 开始之前（每次都做）

1. `get_editor_info`：确认已连接、拿到操作清单 `ops` 和当前草稿 ID。没连接就告诉用户在花花剪辑「Agent」面板复制 MCP 配置。
2. `get_project`：读素材（`media[].path` 是本机文件路径，脚本直接用）、轨道、片段（ID、`startUs`、`inUs`、`durationUs`、`speed`、`reversed`）。
3. 时间单位全是**微秒**。上游脚本输出**秒**，换算 `us = round(sec * 1e6)`。
4. 锁定（`locked`）的轨道不要动；隐藏 / 静音的轨道照常保留。

### 素材时间 → 时间线时间

脚本分析的是素材文件，得到素材内的秒数 `t`。对引用该素材的片段 `c`（未倒放）：

```
timelineUs = c.startUs + (t*1e6 - c.inUs) / c.speed      仅当 c.inUs ≤ t*1e6 < c.inUs + c.durationUs*c.speed
```

倒放片段：`timelineUs = c.startUs + (c.inUs + c.durationUs*c.speed - t*1e6) / c.speed`。不在范围内的点丢弃。

### 怎么提交修改

- 一两个小操作：`batch_edit`（立即执行、原子、一个撤销步骤）。
- 多步剪辑：`submit_edit_plan`，用户在计划卡上点「执行」后多个光标并行执行；用 `get_edit_plan_status` 等结果。步骤用 `ref` / `"$ref"` 串起依赖（切完拿新片段 ID 再修剪）。
- 改完一定再 `get_project` 核对：时长、空隙、字幕是否跟着画面走。

操作参数速查见 `reference/ops.md`。

## 选模块

| 用户说 | 做什么 |
|---|---|
| 切成几段 / 找切点 / 去掉开头黑屏、加载画面 | 自动切点 |
| 加字幕 / 识别字幕 / 字幕断句 | 字幕制作 |
| 按文稿出字幕 / 字幕有错别字，按稿子改 | 字幕制作 + 文稿匹配 |
| 配音 / 把文案读出来 | 配音 |
| 声音太小 / 忽大忽小 / 去掉停顿 / 接缝有爆音 / 压低背景音乐 | 音频整理 |
| 导出 / 出片 / 检查成片 | 导出 + 成片质检 |
| 「帮我剪好发出去」 | 自动切点 → 音频整理 → 字幕制作 → 导出 → 成片质检 |

## 模块一：自动切点（`modules/auto-cut/SKILL.md`）

1. 对素材跑 `node modules/auto-cut/scripts/suggest-cuts.mjs --input "<media.path>"`（只读），得到 `cuts[]`（秒）和原因。
2. 去开头：`node modules/auto-cut/scripts/trim-lead.mjs --input "<media.path>" --dry-run` 得到需要去掉的秒数。
3. 换算成时间线微秒，**先把切点列给用户看**（必要时 `get_frame` 看切点前后的画面），用户同意后再改。
4. 落地：`split_clip {clipId, atUs}` 逐个切；开头用 `trim_clip {clipId, side:"left", toUs}`；要删的段落用 `delete_clips {clipIds, ripple:true}`（主轨会自动补齐）。有对白时切点避开词中间：先按字幕模块拿逐词时间，用 `modules/captions/scripts/snap-to-words.mjs` 吸附到词边界。
5. 不要再调用 `split.mjs` 生成文件，除非用户要导出成独立文件。

## 模块二：字幕制作（`modules/captions/SKILL.md`）

1. `extract_audio {mediaId?, startUs?, endUs?}` 拿 16k 单声道 WAV（不传 mediaId = 整条时间线混音，字幕时间直接对齐时间线）。
2. 识别：`python modules/captions/scripts/transcribe.py --input <wav> --out words.json --language zh`（需要 `pip install faster-whisper`，首次下载模型）。环境装不了时，可以用你自己具备的语音识别能力，输出同样的 `{"words":[{"word","start","end"}]}`。
3. 断句成字幕：`python huahua/words_to_cues.py --words words.json --offset-us <extract_audio 返回的 startUs> --out cues.json`。中文按语义和停顿断，单行不超过约 16 个汉字；人名、术语不确定的地方挑出来问用户。
4. 落地：`batch_edit` 里一个 `set_captions {cues, replace:true}`（`cues` 为 `[{startUs, durationUs, text}]`，样式可加 `style`）。不要用 `burn.mjs` 烧进画面，字幕留在草稿里可编辑，导出时会按预览样式渲染。
5. 检查第一条、最后一条和最密的几条字幕与人声是否对齐。

## 模块二·补充：文稿匹配

用户给了文稿时，用文稿的字替换识别结果，时间仍取识别的时间：

```
python huahua/align.py --words words.json --script script.txt --offset-us <startUs> --out cues.json
```

输出 `coverage`：≥ 0.8 直接写入；0.6–0.8 写入并把 `unmatched` 的句子告诉用户；< 0.6 说明文稿和人声对不上，先问用户。

## 模块二·补充：配音

1. 文案按句拆开，每句生成一个音频文件：优先用用户指定的配音服务；否则用本机可用的 TTS（如 `edge-tts`）。
2. `python huahua/voiceover_timeline.py --lines lines.json --gap 0.15 --out plan.json` 得到每句的起点和配套字幕。
3. `import_media {paths}` 导入全部音频（拿到素材 ID 和时长），再用 `submit_edit_plan`：`add_track {kind:"audio", name:"配音"}`（ref `vo`）→ 每句 `add_clip {mediaId, trackId:"$vo.track", startUs, durationUs, asAudio:true}` → `set_captions {cues, replace:true}`。

## 模块三：音频整理（`modules/audio-polish/SKILL.md`）

脚本只用来**测量**，结果改成片段参数：

- 响度：`node modules/audio-polish/scripts/loudnorm.mjs --input "<media.path>" --dry-run` 得到实测 LUFS，片段音量 `volume = 10^((目标LUFS - 实测LUFS)/20)`（对白目标 -14 ~ -16 LUFS），用 `set_clip {clipId, patch:{volume}}`。
- 接缝防爆音：相邻片段 `set_clip {patch:{fadeInUs:30000, fadeOutUs:30000}}`；需要交叉过渡的用 `transitionIn`。
- 去静音：`node modules/audio-polish/scripts/trim-silence.mjs --input "<media.path>" --all --report-only` 得到静音区间，换算后 `split_clip` + `delete_clips {ripple:true}`；保留 0.1–0.15 秒余量。
- 背景音乐避让人声：花花剪辑没有自动闪避，按字幕 / 对白区间把音乐片段切开，人声段落 `volume` 降到 0.2–0.35，两端加淡变。
- 只在真的测过时才报响度数值。

## 模块四：导出与成片质检（`modules/render-qc/SKILL.md`）

1. 先在时间线上看：开头、接缝、字幕、结尾（`get_frame` 取素材画面）。
2. `export_video {format:"mp4", resolution, fps, quality, codec}` → `get_export_status {exportId, waitMs:120000}` 直到 `done`，拿 `output` 路径。
3. `node modules/render-qc/scripts/verify-render.mjs --input "<output>" --profile <shorts|landscape|square> --write-report`；横竖屏不符时用 `--size` / `--fps` 覆盖成草稿实际值。
4. `node modules/render-qc/scripts/proof-sheet.mjs --inputs "<output>" --frames 6 --out proof.png`（需要 sharp：在 `dir` 目录执行一次 `npm install`）。把样张给用户看。
5. 检查不过：开头黑屏回模块一去开头；响度 / 峰值回模块三；改完重新导出。
6. 只有用户亲口说「可以 / 通过 / 发吧」才算通过；不要自己替用户批准。
7. 用户要「在剪映里继续改」：`export_video {format:"jianying", copyMedia?}`，`output` 是剪映草稿文件夹（默认写进剪映草稿目录）。把结果里的 `warnings`（剪映没有对应的特效、文字动画等）原样告诉用户。

## 规则

- 先看后改：动刀前把计划（切点、删哪段、字幕条数）讲清楚；大改用 `submit_edit_plan` 让用户确认。
- 所有修改都进草稿，用户可撤销；不要覆盖或删除用户的素材文件。
- 临时文件放系统临时目录或草稿旁的 `.huahua-agent/`，不要散落在素材目录。
- 依赖：ffmpeg / ffprobe（花花剪辑自带：`get_editor_info` 返回 `ffmpegPath` / `ffprobePath`，系统里找不到时把它们设为环境变量 `FFMPEG_PATH` / `FFPROBE_PATH`，`voiceover_timeline.py` 用 `--ffprobe`）、Node 18+、Python 3（字幕识别需 faster-whisper）。
