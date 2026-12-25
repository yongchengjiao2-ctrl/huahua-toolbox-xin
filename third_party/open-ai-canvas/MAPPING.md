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

## 跟进上游更新（选用：快照分支 + 按目录差异补丁）

思路：上游快照分支上每次更新是一个新提交（父提交 = 上一次快照）。用 `git diff 旧快照 新快照 -- 上游目录`
得到"上游这次改了什么"，再用 `git apply -3 --directory=本仓库目录` 打到本仓库。只搬上游的变化，
本仓库在新目录里做的本地修改会保留；冲突时 `-3` 留下冲突标记，手工解决。脚本：`sync-upstream.sh`。

### 1. 更新上游快照分支

```bash
NEW=<上游新提交号>
OLD_SNAP=$(git rev-parse origin/claude/upstream-open-ai-canvas)
GIT_LFS_SKIP_SMUDGE=1 git clone https://github.com/ddcat-ai/open-ai-canvas /tmp/oac
(cd /tmp/oac && git checkout $NEW)              # 浅克隆缺提交时：git fetch origin $NEW
git fetch /tmp/oac $NEW                          # 把上游对象取进本仓库
NEW_SNAP=$(git commit-tree "$NEW^{tree}" -p "$OLD_SNAP" -m "上游 open-ai-canvas 原样快照（提交 $NEW）")
git push origin "$NEW_SNAP:refs/heads/claude/upstream-open-ai-canvas"
```

（单文件超过 95MB 的上游文件 GitHub 推不上去；如有，需先从树里剔除并记录。85e2cb91 最大文件 18.6MB，没有这种情况。）

### 2. 在开发分支上同步

```bash
git checkout <开发分支>
third_party/open-ai-canvas/sync-upstream.sh "$OLD_SNAP" "$NEW_SNAP" --check   # 先看会改哪些文件
third_party/open-ai-canvas/sync-upstream.sh "$OLD_SNAP" "$NEW_SNAP"           # 应用
git status                                       # 有冲突就解决
echo $NEW > third_party/open-ai-canvas/UPSTREAM_COMMIT
git add -A services/yingce-engine apps/huahua-canvas-ui services/yingce-engine-agent \
          plugins/huahua-canvas-packages third_party/open-ai-canvas
git commit -m "同步上游 open-ai-canvas 到 $NEW"
```

上游没有变化时（`OLD_SNAP == NEW_SNAP`）脚本输出每个目录"变化文件数：0"、"合计变化文件数：0"，工作区不变。

### 3. 核对"本地改了上游的哪些文件"

```bash
git diff --stat origin/claude/upstream-open-ai-canvas:backend HEAD:services/yingce-engine
git diff --stat origin/claude/upstream-open-ai-canvas:web     HEAD:apps/huahua-canvas-ui
```

输出为空表示该目录与上游快照完全一致。
