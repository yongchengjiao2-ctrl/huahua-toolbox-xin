# HC-09b 报告 · 第 2 批复验与产物重建

分支：`claude/hc-09b-batch2-verify`（从 `claude/huahua-canvas` `f355fd6a` 拉出；交付前合并了最新集成分支 `6ea9f5a6`（含 HC-10），合并无冲突，合并后**重新出了一次产物**并复跑了主端到端与 HC-09b 端到端）。

## 结论（对照验收）

| 验收项 | 结果 |
| --- | --- |
| 产物已提交 | ✅ `publish-to-toolbox.sh` 更新 `apps/workspace-ui/public/yingce-canvas/`、`apps/workspace-web/yingce-canvas/`；`apps/workspace-ui` 重新构建 `apps/workspace-web/` 其余部分（`app.js`、`index.html`、`chunks/*`）。合并 HC-10 后又重建一次（提交 `04b0558f`） |
| HC-08 跟进 1：工具箱认识 `video` 素材 | ✅ 卡片用 `<video>` 首帧当封面（不再是坏图）、悬停静音预览、「播放」全屏播放、详情页视频播放器、左栏「视频素材」+「视频片段」分类、列表视图缩略图。截图 `HC-09b/hc09b/01~04` |
| HC-08 跟进 2：画布存回后工具箱自动刷新 | ✅ 画布「存到花花素材库」成功 → `BroadcastChannel("huahua-assets")` + 内嵌时 `postMessage` 广播 `huahua:assets-changed`；「资产与 Skill 库」收到后静默重新读取。端到端：画布开在独立大窗，工具箱窗口不做任何操作，新视频自动出现。截图 `HC-09b/hc09b/05~06` |
| 全量复跑全部通过 | ✅ 主端到端 20 项、HC-09 团队 25 项、HC-06 积分 21 项、HC-08 素材 10 项、HC-09b 新增 15 项，全部 ✅、`pageErrors []`；进程检查两种模式 6/6 ✅；`test-huahua.sh` 失败 0；画布 typecheck/build 通过 |
| 无新增失败 | ✅ core-engine `go test ./...` 49 个失败用例与基线**逐个相同**（新增 0、消失 0）；画布全量 `bun test` 17 个失败全部是存量（把本任务改的两个源文件换回改前版本，失败一模一样，见 §4.3） |

## 1. 做了什么

### 1.1 工具箱「资产与 Skill 库」认识视频（`apps/workspace-ui/src/modules/skills/`）

| 文件 | 改动 |
| --- | --- |
| `mediaTypes.ts` | `MediaAssetKind` 加 `"video"`；新增 `defaultAssetCategory`（视频默认「视频片段」，与 core-engine assethub 一致）、`assetKindLabel`（资产图/声音/视频）、`videoPosterSrc`（地址加 `#t=0.1`，浏览器只预读元数据与首帧当封面） |
| `SkillHub.tsx` | 左栏新增「视频素材」（数量）、「视频分类」；`collection="video"` 只列视频（不混入 Skill）；卡片：视频用 `<video muted playsInline preload="metadata">` 显示首帧，中间播放标记，悬停静音预览，右下「播放」打开全屏播放（`controls autoPlay`），有时长时显示时长；类型徽标「视频」；列表视图缩略图同理；分类色板加「视频片段」 |
| `SkillHub.tsx`（自动刷新） | `useHuahuaAssetsChanged(reload)`：订阅 `BroadcastChannel("huahua-assets")`（内嵌和独立大窗都能收到，同源所有窗口）与同源 `message` 事件（内嵌 iframe 发给宿主窗口），收到 `huahua:assets-changed` 后 300ms 去抖、`reload({ silent: true })`（不闪加载态）；另在页面重新可见（`visibilitychange`）时补一次刷新（5 秒节流），作为收不到消息时的兜底。选这种而不是轮询：无空转请求、即时，兜底覆盖旧环境 |
| `MediaAssetDetailSheet.tsx` | 视频素材详情：`<video controls>` 播放器、「视频素材」徽标、「视频规格」、不显示图片专用的「连入画布节点类型」 |
| `SkillHub.module.css` | `.videoPlayBadge` 播放标记 |

### 1.2 画布发通知（`apps/huahua-canvas-ui`，小修复，逐条列出）

| 文件 | 改动 |
| --- | --- |
| `src/huahua/host-bridge.ts` | 消息类型加 `{ type: "huahua:assets-changed"; assetId; kind }`；新增 `HUAHUA_ASSETS_CHANNEL`、`notifyHuahuaAssetsChanged()`：BroadcastChannel 广播 + `postToHost`（只在 iframe 里、只发同源） |
| `src/huahua/canvas-assets.ts` | `saveCanvasNodeToHuahua` 保存成功后调用 `notifyHuahuaAssetsChanged(saved.id, kind)` |
| `test/huahua-assets-changed.test.ts`（新） | 断言广播内容 |

宿主 `EmbeddedYingceCanvasHost` 的 `switch` 对未知类型 `default: break`，新消息不影响它。`services/core-engine` 没有改动。

### 1.3 新增端到端 `scripts/huahua-canvas-hc09b-e2e.cjs`

用 ffmpeg 生成 3 秒 VP9 测试视频（Playwright 的 Chromium 不解 H.264，所以不用内置的 MP4 样片）→ 工具箱上传接口放入素材库 →「资产与 Skill 库 → 视频素材」检查封面已解出首帧（`readyState>=2`、`videoWidth>0`、没有坏图）、页面只列视频、悬停预览在播、全屏播放在走、详情页播放器 → 第二个窗口打开独立大窗画布：「从素材库插入 → 花花素材库 → 我的 → 视频」插入视频节点 → 右键「存到花花素材库」→ 回看第一个窗口：**没有任何点击**，监听到 `/api/v1/assets` 被自动重新请求 1 次，同名视频卡片从 1 张变 2 张，封面都正常。

## 2. 产物

```
$ cd apps/huahua-canvas-ui && bash scripts/publish-to-toolbox.sh        # 含 tsc --noEmit 与 vite build
✓ built in 13.98s
已发布：apps/workspace-ui/public/yingce-canvas（2571 个文件，193M）
已发布：apps/workspace-web/yingce-canvas（2571 个文件，193M）
$ cd apps/workspace-ui && npm ci && npm run build                       # tsc --noEmit -p . && vite build（outDir ../workspace-web）
✓ built in 2.71s
# 合并 HC-10（6ea9f5a6）后再来一遍
$ bash scripts/publish-to-toolbox.sh   → 已发布：…（2570 个文件，193M）×2
$ npm run build                        → ✓ built in 1.50s
```

提交：`fdf127b9`（源码 + 第一次产物）、第二次提交（「视频素材」不混入 Skill + 新端到端脚本 + 产物）、`04b0558f`（合并 HC-10 后的产物）。

## 3. 端到端（Linux，整套环境）

环境：`build-huahua.sh linux` 出引擎（合并 HC-10 后重出，commit `60dcc2819cc9`）→ `tools/yingce-engine/`；`CGO_ENABLED=0 go build` 出 core-engine；`apps/webmaster-admin-ui` 本地 `npm ci && npm run build`（站长后台 `/admin/next`，主端到端第 8 步要用；产物不在本卡提交范围，git 状态无变化）；`--web-dir` 用的就是本分支提交的 `apps/workspace-web`。每组用全新数据目录起 core-engine 本机模式，按各自报告注册账号：

| 实例 | 启动 | 跑的脚本 |
| --- | --- | --- |
| a :18790 | 默认 | `scripts/huahua-canvas-e2e.cjs` → `apps/huahua-canvas-ui/e2e/hc08-assets-e2e.cjs` → `scripts/huahua-canvas-hc09b-e2e.cjs` |
| b :18791 | `HUAHUA_ENABLE_POINTS_BILLING=true` | `scripts/huahua-canvas-credits-e2e.cjs`（HC-06） |
| c :18792 | 默认 + `docs/huahua-canvas/reports/HC-09/setup.sh` | `TEAM_ID=… scripts/huahua-canvas-hc09-e2e.cjs` |
| d :18793 | 默认，合并 HC-10 后的产物 | 主端到端 + HC-09b 端到端再跑一次（`final-*`） |

结果（完整原样输出在各目录的 `e2e-output.txt`）：

| 脚本 | ✅ | ❌ | 结尾 |
| --- | --- | --- | --- |
| 主端到端 `HC-09b/main/` | 20 | 0 | `pageErrors []` `EXIT 0` |
| HC-08 素材 `HC-09b/hc08/` | 10 | 0 | `pageErrors []` `EXIT 0` |
| HC-06 积分 `HC-09b/credits/` | 21 | 0 | `pageErrors []` `EXIT 0`（末行「引擎 /api/features creditsEnabled = false」） |
| HC-09 团队/协作 `HC-09b/hc09/` | 25 | 0 | `EXIT 0` |
| HC-09b 新增 `HC-09b/hc09b/` | 15 | 0 | `pageErrors []` `EXIT 0` |
| 合并 HC-10 后：主端到端 `HC-09b/final-main/` | 20 | 0 | `pageErrors []` `EXIT 0` |
| 合并 HC-10 后：HC-09b `HC-09b/final-hc09b/` | 15 | 0 | `pageErrors []` `EXIT 0` |
| 合并 HC-10 后：HC-10 走查 `HC-09b/hc10/` | 33 passed | 0 | `EXIT 0` |

### 3.1 HC-09b 端到端输出（原样）

```
✅ 工具箱素材库上传视频成功：ast_vid_6b769547 kind=video s
✅ 左栏有「视频素材」
视频卡片 [{"video":true,"ready":4,"w":640,"paused":true,"brokenImg":false}]
✅ 视频卡片用 <video> 显示首帧封面，不是坏图
✅ 卡片类型标为「视频」
✅ 「视频素材」页只列视频（不混入 Skill、图片、声音）
📸 hc09b-01-toolbox-video-card
✅ 鼠标悬停在卡片上静音预览播放
📸 hc09b-02-video-card-hover-preview
全屏播放 {"w":640,"t":1.4267,"paused":false}
✅ 全屏播放视频（带控制条，已在播放）
📸 hc09b-03-video-lightbox
详情页播放器 {"w":640,"ready":4}
✅ 素材详情里是视频播放器
✅ 详情里类型为「视频素材」
📸 hc09b-04-video-detail
✅ 画布素材选择器「我的 + 视频」找到「HC09b 片头 my3nlnd4」
✅ 画布里插入了视频节点
📸 hc09b-05-standalone-canvas-saved-video
✅ 素材库接口里有存回的视频（kind=video，来源节点 video-1798243298229-yxyfs）
工具箱窗口自动重新读取素材列表次数 1 同名视频卡片 2
✅ 工具箱收到 huahua:assets-changed 后自动重新读取素材列表
✅ 工具箱「视频素材」里不用刷新就多了画布存回的视频（共 2 张卡片）
✅ 两张视频卡片封面都正常
📸 hc09b-06-toolbox-auto-refreshed
pageErrors []
EXIT 0
```

调脚本时遇到的问题（都是脚本本身，已改）：全屏播放层要点遮罩关闭（不响应 Esc）；登录后有「已进入工作台」开场动画且侧栏收起时导航文字不可见，改为直接打开 `/?tool=skill-hub`。第一次截图发现「视频素材」页标题数是 33、左栏是 8——Skill 没被过滤掉，已在 `SkillHub.tsx` 修复并加了断言。

### 3.2 合并 HC-10 后复跑

合并 `6ea9f5a6`（HC-10）后重出引擎与两份前端产物，用全新数据目录（实例 d）再跑：

| 脚本 | ✅ | ❌ | 结尾 |
| --- | --- | --- | --- |
| 主端到端 `HC-09b/final-main/e2e-output.txt` | 20 | 0 | `pageErrors []` `EXIT 0` |
| HC-09b `HC-09b/final-hc09b/e2e-output.txt` | 15 | 0 | `工具箱窗口自动重新读取素材列表次数 1 同名视频卡片 2`、`pageErrors []` `EXIT 0` |

HC-10 新增的走查脚本 `apps/huahua-canvas-ui/e2e/huahua/HC-10-canvas.spec.ts` 也在合并后的产物上复跑（全新数据目录，`--web-dir` 为本分支提交的 `apps/workspace-web`，原样输出 `HC-09b/hc10/e2e-output.txt`）：

```
$ cd apps/huahua-canvas-ui && NODE_PATH=$(npm root -g) BASE=http://127.0.0.1:18790 node $(npm root -g)/playwright/cli.js test -c e2e/huahua --trace off
  ✓  32 e2e/huahua/HC-10-canvas.spec.ts:661:5 › 32 画布列表：搜索、排序、重命名、删除 (3.6s)
  ✓  33 e2e/huahua/HC-10-canvas.spec.ts:690:5 › 33 整个走查过程没有页面脚本错误 (2ms)
  33 passed (1.6m)
EXIT 0
```

（第三方导入步骤里代理拒绝了 `jimeng.jianying.com`、`app.tapnow.media`，脚本按 HC-10 设计断言「返回可读原因」，属预期。截图与 HC-10 报告相同，未提交。）

HC-10 只改画布前端（走查修复）与引擎两行错误返回，不涉及积分、团队、素材接口，HC-06/08/09 端到端没有在合并后重跑。

### 3.3 截图（1440×900，deviceScaleFactor 2）

| 文件 | 内容 |
| --- | --- |
| `HC-09b/hc09b/hc09b-01-toolbox-video-card.png` | 「视频素材」页：视频卡片首帧封面、播放标记、「视频」徽标、「视频片段」分类 |
| `hc09b-02-video-card-hover-preview.png` | 悬停卡片静音预览（画面在动） |
| `hc09b-03-video-lightbox.png` | 「播放」全屏播放 |
| `hc09b-04-video-detail.png` | 素材详情：视频播放器、「视频素材」「视频规格」 |
| `hc09b-05-standalone-canvas-saved-video.png` | 独立大窗画布：视频节点右键「存到花花素材库」后的提示 |
| `hc09b-06-toolbox-auto-refreshed.png` | 工具箱窗口未操作，自动多出画布存回的视频（来源「来自花花画布「自由画布 2」」） |

为控制仓库体积，`main/`、`hc08/`、`credits/`、`hc09/`、`final-*/` 只保留 `e2e-output.txt`，截图没有提交（与 HC-05b/06/08/09 报告里的截图内容相同）。

## 4. 单测与全量测试

### 4.1 core-engine `go test ./...`

```
$ cd services/core-engine && HUAHUA_YINGCE_ENGINE_BIN=$PWD/../../tools/yingce-engine/yingce-engine go test -count=1 ./...
FAIL	huahua-toolbox/core-engine/cmd/core-engine	89.672s
FAIL	huahua-toolbox/core-engine/internal/cut	45.786s
FAIL	huahua-toolbox/core-engine/internal/cutgw	5.371s
FAIL	huahua-toolbox/core-engine/internal/ecosystem	3.394s
EXIT 1            ok 的包 36 个，FAIL 的包 4 个；失败用例 49 个
$ comm -13 fails-base.txt fails-now.txt   # 只在本次失败（基线 = HC-05b 报告 §4 的 49 个）
（空）
$ comm -23 fails-base.txt fails-now.txt   # 只在基线失败
（空）
```

本任务没有改 core-engine，失败集合与基线完全相同（剪辑网关、Agent 计费、云端订单等，与画布无关）。

### 4.2 `services/yingce-engine/test-huahua.sh`

```
$ cd services/yingce-engine && ./test-huahua.sh
== go version go1.25.0 linux/amd64
…（60 个包 ok，19 个无测试文件）
================ 花花画布单测汇总 ================
失败用例：0
默认跳过的外网依赖用例（设置 YINGCE_TEST_ONLINE=1 运行）：…
结果：全部通过
EXIT 0
```

（这次跑的是合并 HC-10 之前的引擎源码；HC-10 只改了引擎 `internal/auth/libtv_mcp.go`、`tapnow.go` 各一行错误返回，已由 HC-10 自测。）

### 4.3 `apps/huahua-canvas-ui`

```
$ npx tsc --noEmit            # publish-to-toolbox.sh 内，两次都通过
$ npx vite build              # 同上，✓ built
$ bun test test/huahua-*.test.ts            # 合并 HC-10 后
 26 pass
 0 fail
$ bun test --timeout 15000                  # 全量（含上游）
 3984 pass
 17 fail
 1 error
Ran 4001 tests across 623 files. [256.12s]
```

17 个失败全部是存量：`welcome-contributors`（读 `apps/README.md`，花花布局下不存在）、`ci-image-release`（上游镜像发布脚本）、`welcome-title`/`application-bootstrap`（上游 welcome/previs 外观启动）、`teams-canvas.interaction`（团队空间 DOM 夹具）；1 个 error 是 `Could not resolve "/brand/huahua-logo-128.png"`（测试环境不解析站点绝对路径）。核对方法：把本任务改的 `src/huahua/canvas-assets.ts`、`host-bridge.ts` 换回 `f355fd6a` 版本，单独跑这 5 个文件——改前 `10 pass / 16 fail` + `2 pass / 1 fail`，改后完全相同。

### 4.4 工具箱 `apps/workspace-ui`

`npx tsc --noEmit -p .` 无输出（构建脚本里也会跑）。

## 5. 进程检查（原样，`HC-09b/proc-check.txt`）

```
$ scripts/huahua-canvas-proc-check.sh core-engine yingce-engine
[stdin] ✅ core-engine 结束后 yingce-engine (pid 28822) 已退出
[term] ✅ core-engine 结束后 yingce-engine (pid 28860) 已退出
scripts/huahua-canvas-proc-check.sh: line 22: 28881 Killed  …（kill9 轮 bash 的作业通知，预期）
[kill9] ✅ core-engine 结束后 yingce-engine (pid 28903) 已退出
EXIT 0

$ ENGINE_WATCH=1 scripts/huahua-canvas-proc-check.sh core-engine yingce-engine
[stdin] ✅ core-engine 结束后 yingce-engine (pid 28995) 已退出
[term] ✅ core-engine 结束后 yingce-engine (pid 29061) 已退出
[kill9] ✅ core-engine 结束后 yingce-engine (pid 29099) 已退出
EXIT 0
$ pgrep -a yingce-engine
（无输出）
```

## 6. 改动清单

| 路径 | 内容 |
| --- | --- |
| `apps/workspace-ui/src/modules/skills/{mediaTypes.ts,SkillHub.tsx,SkillHub.module.css,MediaAssetDetailSheet.tsx}` | §1.1 |
| `apps/huahua-canvas-ui/src/huahua/{host-bridge.ts,canvas-assets.ts}`、`test/huahua-assets-changed.test.ts` | §1.2 |
| `scripts/huahua-canvas-hc09b-e2e.cjs` | §1.3 |
| `apps/workspace-ui/public/yingce-canvas/`、`apps/workspace-web/yingce-canvas/`、`apps/workspace-web/{app.js,index.html,chunks/*}` | 产物 |
| `docs/huahua-canvas/reports/HC-09b.md`、`HC-09b/` | 本报告、端到端输出、截图 |

`services/` 没有改动。

## 7. 没做完 / 做不到 / 需要注意

1. **Windows 上没有实跑**（本机 Linux 容器）：独立大窗在 `花花画布.exe` 的 WebView 里能否收到 `BroadcastChannel` 取决于它与工具箱窗口是否同一浏览器配置（同源同 profile 才互通）。收不到时，工具箱窗口重新获得可见时会兜底刷新一次，不会一直是旧列表；内嵌（iframe）情况另有 `postMessage` 直达。
2. **视频时长**：工具箱上传接口没有探测 WEBM 时长（`durationSec` 为空），卡片右下就显示文件大小；画布存回的视频带时长（卡片显示 `00:03`）。要统一需在 core-engine assethub 探测，不在本卡范围。
3. **全屏播放层不响应 Esc**：沿用原图片大图层的行为（点遮罩关闭），没改。
4. 视频素材「入画布」按钮仍走旧的 `/api/v1/assets/import-canvas`（老协作房间，显示「即将开放」）；把视频放进花花画布请用画布内「从素材库插入 → 花花素材库」（HC-08）。
5. 画布全量单测 17 个存量失败、core-engine 49 个基线失败没有处理（不在本卡范围，均与画布改动无关）。
