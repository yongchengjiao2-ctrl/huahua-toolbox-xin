# 花花剪辑 Skill

一个整体 Skill：`huahua-cut/`。连接花花剪辑 MCP 后，让 Claude Code / Codex 等编程工具直接在草稿里完成：

- 自动切点、去空白开头
- 识别字幕、字幕制作、文稿匹配
- 配音
- 音频整理（音量、淡变、去静音、响度）
- 导出与成片质检

`huahua-cut/modules/` 里的 auto-cut、captions、audio-polish、render-qc 四个模块原样取自
[zaddy99999/video-editing-skills@e2b8e1c](https://github.com/zaddy99999/video-editing-skills/tree/e2b8e1c3d1685de0a4f3d00efbf758988244c492)（MIT，许可见 `huahua-cut/modules/LICENSE`），与 AIYOUMOVIE 默认内置的四个 Skill 是同一版本。
`huahua-cut/SKILL.md` 说明每个模块怎样换成花花剪辑的时间线操作；`huahua-cut/huahua/` 是字幕断句、文稿匹配、配音排时间的辅助脚本。

## 安装

花花剪辑「Agent」面板点「Skills」复制安装命令，在终端执行即可；或手动把 `huahua-cut` 文件夹复制到 `~/.claude/skills/`（Codex 为 `~/.codex/skills/`）。

成片质检的样张需要 sharp：在复制后的 `huahua-cut` 目录执行一次 `npm install`。识别字幕需要 `pip install faster-whisper`。

再在 Agent 面板复制 MCP 配置连接花花剪辑。
