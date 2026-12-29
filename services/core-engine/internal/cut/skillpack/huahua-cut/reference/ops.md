# 花花剪辑 MCP 速查

时间单位：微秒（1 秒 = 1000000）。片段 ID、轨道 ID 来自 `get_project`。

## 工具

| 工具 | 用途 |
|---|---|
| `get_editor_info` | 连接信息、操作清单 `ops`、`ffmpegPath` / `ffprobePath` |
| `list_projects` / `open_project` / `create_project` | 草稿 |
| `get_project` | 素材（含本机 `path`）、轨道、片段、标记点 |
| `import_media {paths:[...]}` | 按绝对路径导入文件或文件夹，只进素材库，返回素材 ID；没导进来的在 `failed` 里写明原因 |
| `get_frame {mediaId, atUs}` | 取素材某一时刻画面（JPEG），`atUs` 是素材内时间 |
| `extract_audio {mediaId?, startUs?, endUs?, sampleRate?}` | 导出单声道 WAV；不传 mediaId 为整条时间线混音；返回 `path`、`startUs` |
| `batch_edit {label, ops:[{type, args}], async?}` | 一组操作要么全部写入、要么都不写入，一个撤销步骤；`async: true` 马上返回 `planId` |
| `submit_edit_plan {title, summary, continueFrom?, steps:[{label, group, ref, op:{type,args}, dependsOn}]}` | 提交一批步骤，马上返回，按设置自动执行或等用户确认，多光标执行。分小批连着提交，不用等上一批做完；`continueFrom` 传上一批的 `planId`；`"$ref"` 引用前一步产生的片段 ID，`"$ref.track"` 引用轨道 |
| `get_edit_plan_status` / `discard_edit_plan` | 计划状态 / 放弃 |
| `undo` / `redo` | 撤销 / 重做 |
| `export_video {format, resolution, fps, quality, codec, hw, name, dir, copyMedia}` | 加入导出队列；`format: "jianying"` 生成剪映草稿文件夹 |
| `get_export_status {exportId, waitMs}` | 等导出完成，`output` 为成片路径 |
| `list_exports` / `cancel_export` | 导出队列 |
| `list_local_services` / `run_local_task` / `get_local_task` | 花花剪辑内置 AI 服务（去静音、镜头分割等） |

## 操作（`batch_edit` / `submit_edit_plan` 的 `op.type`）

| type | args |
|---|---|
| `add_track` | `{kind: "video"\|"audio"\|"text", name}` |
| `set_track` | `{trackId, name?, muted?, locked?, hidden?, solo?, volumeDb?}`（`solo` 只听这条轨道；`volumeDb` 整轨音量 -60..12） |
| `move_track` | `{trackId, direction: "up"\|"down"}`，或用 `aboveTrackId` / `belowTrackId` 指定放到哪条轨道的上面 / 下面（画中画、贴纸、特效、文字轨越靠上越盖在前面；主轨固定在它们最下面；声音轨只在声音轨之间换；锁定的轨道不能移） |
| `mix_audio` | `{action: "duck"\|"unduck"\|"normalize", clipIds?, amountDb?, targetDb?}`（人声处压低音乐默认 -12 dB；不传 clipIds 自动找） |
| `close_gaps` | `{trackIds?}`（不传 = 全部未锁定的视频和音频轨） |
| `note_media` | `{mediaId, text}`（画面笔记，最多 800 字，不会出现在画面上） |
| `add_clip` | `{mediaId, trackId?, startUs?, inUs, durationUs, asAudio?}`（不传 trackId 进主轨 / 对应轨） |
| `fix_echoes` | `{clipIds?}`：视频自带的声音和声音轨上同一段原声重复时，把视频那份静音。用 `asAudio` 放同一段视频的声音时会自动处理，不用再调 |
| `add_text` | `{text, trackId?, startUs, durationUs, style?, y?}` |
| `add_solid` | `{color, startUs?, durationUs, trackId?}` |
| `set_captions` | `{cues:[{startUs, durationUs, text, linkedTo?}], style?, replace}` |
| `shift_captions` | `{clipIds?, trackId?, deltaUs}`：字幕整体提前（负数）或延后，间隔不变 |
| `move_clip` | `{clipId, startUs, trackId?, newTrack?, removeEmptyTrack?}`（`removeEmptyTrack` 原轨道空了就一起删） |
| `trim_clip` | `{clipId, side: "left"\|"right", toUs}`（`toUs` 是时间线上的新边界） |
| `split_clip` | `{clipId, atUs}`（时间线时间，返回两段的 ID；只给 `trackId` 切整条轨，两个都不给会切开所有轨道） |
| `delete_clips` | `{clipIds, ripple}` |
| `delete_media` | `{mediaIds, removeClips?}`（从草稿移除素材，可撤销，不动电脑上的原文件；时间线上在用时要 `removeClips: true` 才连片段一起删，锁定轨道上在用的删不了） |
| `delete_folder` | `{path, withMedia?, removeClips?}`（默认只删分组，素材移到上一级；`withMedia: true` 连同素材一起移除） |
| `duplicate_clip` | `{clipId}` |
| `freeze_frame` | `{clipId, atUs, durationUs}` |
| `set_clip` | `{clipId, patch}`，patch 可含 `speed`、`reversed`、`volume`（1 = 原声）、`fadeInUs`、`fadeOutUs`、`transform{x,y,scale,rotation,opacity,flipX}`、`grade`、`effects`、`transitionIn{kind,durationUs}`、`text`、`style`、`ramp`、`keyframes`、`mask{shape,x,y,w,h,rotation,feather,round,invert}`（蒙版：`linear` / `mirror` / `circle` / `rect` / `heart` / `star`，`null` 清除） |
| `add_keyframe` | `{clipId, property, atUs, value?, ease?}`（`atUs` 相对片段起点；不给 `value` 记录当前值） |
| `delete_keyframes` | `{clipId, property?, atUs?}` |
| `set_project` | `{name?, ratio?, fps?}` |
| `add_marker` / `delete_markers` | `{atUs, label?, color?}` / `{markerIds}` |

字幕保持水平居中，除非用户明确要求换位置；中英两行同一中线。`set_clip`、`add_keyframe` 改字幕的左右位置不生效，左右滑动的动画换成淡入淡出，除非带 `keepOffCenter: true`（仅当用户亲口要求）。

字幕样式 `style`：`{size（相对画布高，0.05 常规）, color, stroke, strokeWidth, background, bold, align, animation: pop|typewriter|fade|bounce|karaoke, highlight}`。

曲线变速 `ramp`：`{preset}`，preset 取 `montage`（蒙太奇）、`hero`（英雄时刻）、`bullet`（子弹时间）、`jump`（跳接）、`flash_in`（闪进）、`flash_out`（闪出）；或自定义 `{points:[{t, speed}]}`，`t` 为片段内 0..1 位置，`speed` 0.1–10，点之间线性变化。设置后 `speed` 变成曲线平均速度，片段时长 = 素材长度 ÷ 平均速度。`ramp: null` 或只改 `speed` 即取消曲线。只对视频 / 音频片段有效。

关键帧：属性 `x`、`y`（画面中心偏移，-1..1 = 半个画布，y 向上）、`scale`（1 = 适配）、`rotation`（度）、`opacity`（0..1）、`volume`（1 = 原声）。某属性一旦有关键帧，就按关键帧插值，静态值不再生效。`ease` 作用于本帧到下一帧：`linear`、`in`、`out`、`inout`、`hold`（保持到下一帧再跳变）。分割、裁剪、改速时关键帧自动跟随画面。常用：推镜头 = `scale` 0 秒 1 → 末尾 1.2（`inout`）；淡入 = `opacity` 0 → 0.5 秒 1。

转场 `transitionIn.kind`：`dissolve`、`fade_black`、`wipe_left`、`wipe_right`、`zoom`、`flash`、`glitch`。
