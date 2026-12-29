# open-ai-canvas 上游映射与更新流程

- 上游：https://github.com/ddcat-ai/open-ai-canvas
- 当前引入的上游提交：见同目录 `UPSTREAM_COMMIT`（`85e2cb91300eb8aa5bdeb808bf5633bc7999afbd`，VERSION `v1.9.2`）
- 许可证：MITNC-1.1，`LICENSE`、`NOTICE` 原文保留在本目录，不得改动或删除。
- 上游原样快照分支：`claude/upstream-open-ai-canvas`（孤立分支，文件树与上游提交完全相同，只用来跟进上游更新）。

## 目录映射

| 上游 | 本仓库 |
| --- | --- |
| `backend/` | `services/yingce-engine/` |
| `web/` | `apps/huahua-canvas-ui/` |
| `yingce-agent/` | `services/yingce-engine-agent/` |
| `plugin-packages/` | `plugins/huahua-canvas-packages/`（与已有的 `plugins/yingce-core/` 并列，互不覆盖） |
| `LICENSE`、`NOTICE`、`VERSION` | `third_party/open-ai-canvas/`（另有 `UPSTREAM_COMMIT` 记录提交号） |

不引入：`docs/`、`assets/`、`yingce-bridge/`、`yingce-bridge-desktop/`、`docker-compose*.yml`、`nginx.conf`、根 `Dockerfile`、`.github/`；
以及映射表之外的 `scripts/`、`tools/`、`docker/`、根目录的 `README.md`/`AGENTS.md`/`CHANGELOG.md`/`CONTRIBUTING.md`/
`CODE_OF_CONDUCT.md`/`SECURITY.md`/`.env.example`/`.dockerignore`/`.gitignore`/`.gitattributes`。

`.gitattributes` 为新目录加了规则（撤销根规则对 `*.ps1/*.bat/*.cmd` 的 CRLF 转换、上游唯一的 CRLF 文件
`services/yingce-engine/internal/prompts/agent-system-policy.md` 设 `-text`），保证检出后与上游逐字节一致。

## 跟进上游更新

**必须先向用户本人说明上游改了什么、得到同意，才能更新快照分支或合并。** 完整步骤、冲突处理、必查清单和回滚办法见
[`docs/huahua-canvas/上游同步手册.md`](../../docs/huahua-canvas/上游同步手册.md)。

思路：上游快照分支上每次更新是一个新提交（父提交 = 上一次快照）。脚本 `sync-upstream.sh` 取两次快照之间
"上游这次改了什么"，按上面的映射用 `git apply -3` 打到本仓库，花花在这些目录里的改动会保留，冲突处留下标记手工解决。

```bash
S=third_party/open-ai-canvas/sync-upstream.sh
$S <旧上游> <新上游> --check     # 只统计上游改了哪些文件
$S <旧上游> <新上游> --dry-run   # 只读试合并，列出冲突文件，不改动任何东西（征求同意之前用这个）
$S <旧上游> <新上游> --apply     # 用户同意之后才能用：在同步分支上真正应用
```

核对"花花改了上游的哪些文件"（输出为空表示与上游快照一致）：

```bash
git diff --stat origin/claude/upstream-open-ai-canvas:backend HEAD:services/yingce-engine
git diff --stat origin/claude/upstream-open-ai-canvas:web     HEAD:apps/huahua-canvas-ui
```
