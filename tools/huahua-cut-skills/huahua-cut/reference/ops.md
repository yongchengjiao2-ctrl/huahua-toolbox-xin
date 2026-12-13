# 花花剪辑 MCP 速查

时间单位：微秒（1 秒 = 1000000）。片段 ID、轨道 ID 来自 `get_project`。

## 工具

| 工具 | 用途 |
|---|---|
| `get_editor_info` | 连接信息、操作清单 `ops`、`ffmpegPath` / `ffprobePath` |
| `list_projects` / `open_project` / `create_project` | 草稿 |
| `get_project` | 素材（含本机 `path`）、轨道、片段、标记点 |
| `import_media {paths:[...]}` | 按绝对路径导入文件，只进素材库，返回素材 ID |
| `get_frame {mediaId, atUs}` | 取素材某一时刻画面（JPEG），`atUs` 是素材内时间 |
| `extract_audio {mediaId?, startUs?, endUs?, sampleRate?}` | 导出单声道 WAV；不传 mediaId 为整条时间线混音；返回 `path`、`startUs` |
| `batch_edit {label, ops:[{type, args}]}` | 立即执行多个操作，一个撤销步骤 |
| `submit_edit_plan {title, summary, steps:[{label, group, ref, op:{type,args}, dependsOn}]}` | 用户确认后多光标执行；`"$ref"` 引用前一步产生的片段 ID，`"$ref.track"` 引用轨道 |
| `get_edit_plan_status` / `discard_edit_plan` | 计划状态 / 放弃 |
| `undo` / `redo` | 撤销 / 重做 |
| `export_video {format, resolution, fps, quality, codec, hw, name, dir}` | 加入导出队列 |
| `get_export_status {exportId, waitMs}` | 等导出完成，`output` 为成片路径 |
| `list_exports` / `cancel_export` | 导出队列 |
| `list_ai_services` / `run_ai_task` / `get_ai_task` | 花花剪辑内置 AI 服务（去静音、镜头分割等） |

## 操作（`batch_edit` / `submit_edit_plan` 的 `op.type`）

| type | args |
|---|---|
| `add_track` | `{kind: "video"\|"audio"\|"text", name}` |
| `set_track` | `{trackId, name?, muted?, locked?, hidden?}` |
| `add_clip` | `{mediaId, trackId?, startUs?, inUs, durationUs, asAudio?}`（不传 trackId 进主轨 / 对应轨） |
| `add_text` | `{text, trackId?, startUs, durationUs, style?, y?}` |
| `add_solid` | `{color, startUs?, durationUs, trackId?}` |
| `set_captions` | `{cues:[{startUs, durationUs, text, linkedTo?}], style?, replace}` |
| `move_clip` | `{clipId, startUs, trackId?}` |
| `trim_clip` | `{clipId, side: "left"\|"right", toUs}`（`toUs` 是时间线上的新边界） |
| `split_clip` | `{clipId, atUs}`（时间线时间，返回两段的 ID；只给 `trackId` 切整条轨，两个都不给会切开所有轨道） |
| `delete_clips` | `{clipIds, ripple}` |
| `duplicate_clip` | `{clipId}` |
| `freeze_frame` | `{clipId, atUs, durationUs}` |
| `set_clip` | `{clipId, patch}`，patch 可含 `speed`、`reversed`、`volume`（1 = 原声）、`fadeInUs`、`fadeOutUs`、`transform{x,y,scale,rotation,opacity,flipX}`、`grade`、`effects`、`transitionIn{kind,durationUs}`、`text`、`style` |
| `set_project` | `{name?, ratio?, fps?}` |
| `add_marker` / `delete_markers` | `{atUs, label?, color?}` / `{markerIds}` |

字幕样式 `style`：`{size（相对画布高，0.05 常规）, color, stroke, strokeWidth, background, bold, align, animation: pop|typewriter|fade|bounce|karaoke, highlight}`。

转场 `transitionIn.kind`：`dissolve`、`fade_black`、`wipe_left`、`wipe_right`、`zoom`、`flash`、`glitch`。
