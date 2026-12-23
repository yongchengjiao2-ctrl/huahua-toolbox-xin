# 预置 Agent Skill 的来源

`presets.json` 的前 4 个 Skill 改写自下面两个 MIT 项目；「漫剧成片·中英双语」是花花自己写的，做法参考 `internal/cut/skillpack/manju-bilingual/SKILL.md`。工作流的含义保持原意，译成中文，工具名换成花花剪辑的工具名。

| 来源 | 版本 | 许可 |
|---|---|---|
| [yubowen123/AIYOUMOVIE](https://github.com/yubowen123/AIYOUMOVIE) `Editroom/Resources/DefaultEditingSkills.json` | `d5729aa9af3267fa40cbd69fcbe515d41f5ec228` | [LICENSE-AIYOUMOVIE](LICENSE-AIYOUMOVIE) |
| [zaddy99999/video-editing-skills](https://github.com/zaddy99999/video-editing-skills) `skills/*/SKILL.md` | `e2b8e1c3d1685de0a4f3d00efbf758988244c492` | [LICENSE-video-editing-skills](LICENSE-video-editing-skills) |

`DefaultEditingSkills.json` 是未改动的原文，"剪辑要点"取自其中 `selection` 指定的上游行。上游 4 份 `SKILL.md` 原文在 `internal/cut/skillpack/huahua-cut/modules/`。

## SHA-256

| 文件 | SHA-256 |
|---|---|
| `DefaultEditingSkills.json` | `163951005e5e731acf6b1decd89e5f2069bcaebd1a5f9436273d7989f175501b` |
| `skills/auto-cut/SKILL.md` | `422c53714e1187337b82cdc9934e1e7cd575df8ed6455547b96594bcf82791e6` |
| `skills/captions/SKILL.md` | `b034dc8d31aea182810f40ee234b8662a552e0f62352ccbe877e6df71a8b6b40` |
| `skills/audio-polish/SKILL.md` | `dc4d1bbe1f6df322fb22ff0b717a6caecfbce59c18e0de5b8a2d72eb45f6d738` |
| `skills/render-qc/SKILL.md` | `86e6192d625ec2b34f6d99238f15ac955b7da9417797bd9291ad25ba11d74194` |
| `LICENSE`（video-editing-skills） | `25944b7a8d9d0e5924086e1c5287c31b61c07629267d6d319c15586097b3a27b` |

`agent_presets_test.go` 会核对这些值。

## 工具名对照

| 原工具 | 花花剪辑 |
|---|---|
| `begin_edit_plan` | 不需要，任务开始时自动建草稿 |
| `submit_edit_plan` | `submit_plan` |
| `get_edit_plan_status`、`export_status` | 没有对应工具，执行和导出进度由剪辑端显示 |
| `search_audio_library`、`import_audio_asset` | `search_audio`、`import_audio` |
| 其余 | 同名 |

音频整理的原文工作流要求查曲库、导入并放置配乐，但原工具表没有列出对应工具。花花剪辑按白名单强制限制，所以补上 `search_audio`、`import_audio`、`add_clip`。

自动切点的原文要求每段第一帧是内容、不能是加载画面或黑场，但原工具表没有看画面的工具。花花剪辑补上只读的 `look_at_media`、`get_frame`，不改动时间线。
