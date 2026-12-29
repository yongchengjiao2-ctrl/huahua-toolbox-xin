# HC-05b 报告 · 集成分支复验与工具箱前端产物更新

分支：`claude/hc-05b-integration-verify`（从 `origin/claude/huahua-canvas` ed9fe18 拉出；交付前又合并了最新的 `claude/huahua-canvas`，只多一处任务卡文档改动）。集成分支已含 HC-02/03/04/05/07。

## 结论（对照验收）

| 验收项 | 结果 |
| --- | --- |
| 端到端全部通过 | ✅ `scripts/huahua-canvas-e2e.cjs` 20 项断言全部 ✅（脚本里的全部检查项），退出码 0，`pageErrors []`；15 张截图 |
| 进程检查通过 | ✅ `scripts/huahua-canvas-proc-check.sh` 三种退出方式（关 stdin / SIGTERM / SIGKILL）全部 ✅：只开 core-engine 一侧兜底、两侧兜底都开，各跑一遍 |
| core-engine 无新增失败 | ✅ `go test ./...`：36 ok、4 包 FAIL，失败用例 49 个，与 HC-07 报告列出的 49 个**逐个相同**（`comm` 两个方向都为空） |
| workspace-web 产物已更新 | ✅ `apps/workspace-ui` 重新构建，产物提交；「花花画布」注册项为 `featured:!0, highlight:\"无限画布\"`，不再 `comingSoon`/「敬请期待」 |

本任务**没有改任何源码**（`apps/workspace-ui/src/`、`services/core-engine/`、`scripts/` 都没动），只提交了构建产物、截图和报告。

## 1. 工具箱前端产物（`apps/workspace-web/`）

产物落地方式：`apps/workspace-ui/vite.config.ts` 的 `outDir` 就是 `../workspace-web`，`emptyOutDir: false`，构建前只清空 `chunks/`；所以 `yingce-canvas/`、`assets/`、`brand/` 等静态目录不受影响。打包脚本里 `build-installer.ps1` 在暂存目录里现编同一份配置；`build-installer-linux.sh` 在入库的 `app.js` 含 `/api/v1/updater/download/pause` 时直接复制入库产物（HC-05 §7.1 提到的风险，现在入库的就是新产物）。照原方式在仓库里直接构建：

```
$ cd apps/workspace-ui && npm ci --no-audit --no-fund && npm run build
> tsc --noEmit -p . && vite build
✓ built in 5.59s
$ git status --short apps/workspace-web
 M app.js   M index.html
 chunks/：EntertainmentSuite、EpisodeDownload、HomeWorkbench、MembershipCenter、TeamWorkspace 五个分包换了哈希（旧的删、新的加）
$ git diff --stat apps/workspace-web/yingce-canvas   → 空（画布前端产物未动）
```

核对「敬请期待」：

```
# 旧产物（HEAD 之前）里的画布注册项
{id:`yingce-collab-canvas`,space:`create`,icon:Jt,short:`花花画布`,featured:!1,highlight:`敬请期待`,comingSoon:!0,...
# 新产物
{id:`yingce-collab-canvas`,space:`create`,icon:Ai,short:`花花画布`,description:`无限节点 AI 画布：分镜、生图生视频、短剧流水线与画布 Agent，花花账号直接登录。`,featured:!0,highlight:`无限画布`...
# 旧产物里的「花花画布…当前正在专项开发中，敬请期待」占位文案：新产物中 0 处
```

新产物里剩下的「敬请期待」都是通用的 `comingSoon ? … : …` 分支（侧栏、启动台等共用组件），以及花花剪辑主引擎的占位文案，与画布无关。端到端第 2 项「首页不再出现『敬请期待』」也在真实页面上确认了（截图 01）。

## 2. 端到端（Linux，集成分支代码）

### 2.1 环境

```
$ OUT_DIR=$SCRATCH/e2e-bin services/yingce-engine/build-huahua.sh linux
完成：version=v1.9.2-huahua commit=64b38c32d2a4
$ cp $SCRATCH/e2e-bin/yingce-engine tools/yingce-engine/yingce-engine        # 被 .gitignore 忽略
$ (cd services/core-engine && CGO_ENABLED=0 go build -o $SCRATCH/e2e-bin/core-engine ./cmd/core-engine)
$ (cd apps/webmaster-admin-ui && npm ci && npm run build)    ✓ built in 433ms
$ HUAHUA_YINGCE_ENGINE_BIN=$PWD/tools/yingce-engine/yingce-engine $SCRATCH/e2e-bin/core-engine --mode local --addr 127.0.0.1:18790 \
    --data-dir $SCRATCH/e2e-data --web-dir $PWD/apps/workspace-web --admin-dir $PWD/apps/webmaster-admin
$ curl -XPOST /api/v1/auth/register    {"username":"huahua_e2e","password":"E2e-pass-2026","displayName":"花花测试员"}   → accessToken
$ curl -XPOST /api/v1/auth/admin-setup {"username":"zhanzhang","password":"Admin-pass-2026","displayName":"站长"}   → accessToken
$ curl /yingce-canvas/api/health
{"code":0,"data":{"status":"ok","ready":true,...,"build":{"version":"v1.9.2-huahua","commit":"64b38c32d2a4",...},"schema":{"current":131,"expected":131,"yingceCurrent":6,"yingceExpected":6,"ready":true},...},"msg":"ok"}
```

数据目录是全新的；`--web-dir` 用的就是本任务刚提交的 `apps/workspace-web`。

### 2.2 脚本输出（`node scripts/huahua-canvas-e2e.cjs docs/huahua-canvas/reports/HC-05b`，原样）

```
📸 01-home-entry
✅ 侧栏有「花花画布」入口："花花画布"
✅ 首页不再出现「敬请期待」
📸 02-command-palette
📸 03-canvas-embedded
✅ 画布内没有登录提示/登录框
✅ 画布当前用户 = 工具箱账号：usr_7b164bddef1598f0 huahua_e2e 花花测试员 role=user
✅ iframe 地址已去掉 hh_*：http://127.0.0.1:18790/yingce-canvas/canvas/KogCmP-4OJVBtwXQH2_Nk?embedded=1
✅ iframe title = 花花画布
📸 04-canvas-home-user
✅ 画布主页显示账号名「花花测试员」
📸 05-canvas-text-image-connected
画布 zFbQQ7JLTausLwT484eUw {"nodes":["image","text"],"conns":1}
✅ 画布里有文本、图片两个节点和 1 条连线
📸 06-after-reload-persisted
刷新后 {"url":"/yingce-canvas/canvas/zFbQQ7JLTausLwT484eUw","nodes":["text","image"],"conns":1,"text":true}
✅ 刷新后自动回到刚才的画布
✅ 刷新后文本（含内容）、图片节点和连线都还在
✅ 服务端画布数据里有文本内容和连线
改之前模型数 20 含 flux-1.1-pro: true
📸 07-models-before
📸 08-admin-canvas-before
📸 09-admin-delisted
✅ 站长后台里 flux-1.1-pro 已下架
改之后模型数 19 含 flux-1.1-pro: false
✅ 站长下架后，画布模型目录少了 flux-1.1-pro
📸 10-models-after
✅ 重新上架后画布目录恢复
✅ 跨源/非画布来源的消息被忽略（http://127.0.0.1:18790/?tool=yingce-collab-canvas）
📸 11-open-recharge-from-canvas
✅ 画布发 huahua:open-recharge → 打开充值中心（http://127.0.0.1:18790/?tool=recharge-center）
📸 12-request-login-from-canvas
✅ 画布发 huahua:request-login → 弹出工具箱登录框
📸 13-standalone-canvas
✅ 独立大窗同一账号：huahua_e2e
✅ 独立大窗里不再显示「独立大窗」按钮
📸 14-onboarding-step3-canvas
✅ 新手引导第 3 步是「花花画布」
📸 15-onboarding-opened-canvas
pageErrors []
EXIT 0
```

（运行期间代理拒绝了几个外网地址：`huahua-toolbox.duckdns.org`、`cms-assets.youmind.com`、`www.haohaoxue.com` 等，是工具箱首页的云端/外链请求，容器网络不放行，和画布无关，没有影响断言。）

### 2.3 截图（`docs/huahua-canvas/reports/HC-05b/`，1440×900，deviceScaleFactor 2）

| 文件 | 内容 |
| --- | --- |
| `01-home-entry.png` | 工具箱首页：侧栏「花花画布」小猫图标，首页卡片「全新上线」（新入库产物） |
| `02-command-palette.png` | Ctrl+K 搜「花花画布」 |
| `03-canvas-embedded.png` | 打开画布，无登录框 |
| `04-canvas-home-user.png` | 画布主页账号为「花花测试员」 |
| `05-canvas-text-image-connected.png` | 文本节点连到图片节点 |
| `06-after-reload-persisted.png` | 整页刷新后重新进入，节点、文字、连线都在 |
| `07-models-before.png` / `10-models-after.png` | 画布「常用模型」，flux-1.1-pro 下架前后 |
| `08-admin-canvas-before.png` / `09-admin-delisted.png` | 站长后台「花花画布」页下架前后 |
| `11-open-recharge-from-canvas.png` | 画布请求充值 → 充值中心 |
| `12-request-login-from-canvas.png` | 画布请求登录 → 工具箱登录框 |
| `13-standalone-canvas.png` | 独立大窗 |
| `14-onboarding-step3-canvas.png` / `15-onboarding-opened-canvas.png` | 新手引导第 3 步「花花画布」 |

和 HC-05 的不同：HC-05 联调时 HC-03 还没合入，用的是临时合并的引擎；这次引擎、core-engine、前端全部来自集成分支（HC-03 已合入，`13c1b79`），一次跑通，没有需要修复的失败。

## 3. 进程收尾

先停掉端到端用的 core-engine（SIGTERM），确认没有残留 `yingce-engine`，然后：

```
$ scripts/huahua-canvas-proc-check.sh $SCRATCH/e2e-bin/core-engine $PWD/tools/yingce-engine/yingce-engine     # 只验证 core-engine 一侧（HUAHUA_YINGCE_EXIT_WITH_PARENT=0）
[stdin] ✅ core-engine 结束后 yingce-engine (pid 2568) 已退出
[term] ✅ core-engine 结束后 yingce-engine (pid 2607) 已退出
[kill9] ✅ core-engine 结束后 yingce-engine (pid 2647) 已退出
EXIT 0

$ ENGINE_WATCH=1 scripts/huahua-canvas-proc-check.sh $SCRATCH/e2e-bin/core-engine $PWD/tools/yingce-engine/yingce-engine   # 两侧兜底都开（正式运行的情况）
[stdin] ✅ core-engine 结束后 yingce-engine (pid 2695) 已退出
[term] ✅ core-engine 结束后 yingce-engine (pid 2734) 已退出
[kill9] ✅ core-engine 结束后 yingce-engine (pid 2771) 已退出
EXIT 0

$ pgrep -a yingce-engine
（无输出）
```

（输出里还有一行 bash 的 `line 22: … Killed  env HUAHUA_YINGCE_ENGINE_BIN=… core-engine …`，是 kill9 那一轮脚本自己 `kill -9` core-engine 后 bash 打印的作业通知，属预期。）

## 4. `services/core-engine` `go test ./...`

```
$ cd services/core-engine && go test ./... -count=1
FAIL	huahua-toolbox/core-engine/cmd/core-engine	125.417s
FAIL	huahua-toolbox/core-engine/internal/cut	62.819s
FAIL	huahua-toolbox/core-engine/internal/cutgw	6.428s
FAIL	huahua-toolbox/core-engine/internal/ecosystem	5.729s
FAIL
EXIT 1          ok 的包 36 个，FAIL 的包 4 个；顶层失败用例 49 个

$ grep -oE '^--- FAIL: \S+' out.txt | sort -u > fails-now.txt              # 49
$ (HC-07 报告 §3 的完整失败清单) | tr ' ' '\n' | sort -u > fails-hc07.txt  # 49
$ comm -13 fails-hc07.txt fails-now.txt     # 只在本次失败
（空）
$ comm -23 fails-hc07.txt fails-now.txt     # 只在 HC-07 基线失败
（空）
```

失败集合与 HC-07 基线完全相同（剪辑网关 `billing_locked`、云端订单代理、ecosystem 等，与画布无关，不在本卡可改范围）。本次失败清单：

`TestASRSegmentsReachTimeline TestAgentEmptyProject TestAgentFilmManyTakes TestAgentForgedMinutes TestAgentFullPath TestAgentInjectionAndGrant TestAgentMakesSound TestAgentManyTurns TestAgentMaterialPrice TestAgentMinutePrice TestAgentPictureLimits TestAgentReopened TestAgentRepeatedFailure TestAgentResumes TestAgentSkillsLifecycle TestAgentSpeechLimit TestAgentSpeechPriceHint TestAgentSpeechTries TestAgentStartsOnce TestAgentStopsAfterRelease TestAgentStopsReturnHold TestAgentSurvivesRelease TestAgentTurnRefusals TestAgentWithoutTools TestChatEditCloud TestCloudMembershipProxy TestCloudOrderActionsNeedLogin TestCloudOrderActionsProxy TestCloudOrderConfirmMember403 TestCloudOrderProxy TestCloudRechargeNeedsLogin TestCloudStatusRole TestCutChannelServerLocked TestHH15FeatureEditor TestHH16Pricing TestHH24Compiler TestHH25Release TestHH26Quotes TestHH27Execution TestHH30Orders TestHH33BusinessReport TestHH61SkillUsage TestMode18RouteAndRelease TestMode18Runtime TestR17DevicePresence TestR17PublishedSound TestR8PiikPrivateIPv4EnumerationRejectsLoopbackAndBuildsRealLANSpec TestReleasedHashOnly TestWalletChangesListed `

## 5. 改动清单

| 路径 | 内容 |
| --- | --- |
| `apps/workspace-web/app.js`、`index.html`、`chunks/*`（5 个分包换哈希） | `apps/workspace-ui` 重新构建的产物 |
| `docs/huahua-canvas/reports/HC-05b.md`、`HC-05b/*.png` | 本报告与 15 张截图（约 19 MB） |

`apps/workspace-ui/src/`、`services/core-engine/`、`scripts/`、`apps/workspace-web/yingce-canvas/` 均未改动。

## 6. 没做完 / 做不到的事

1. **Windows 上没有实跑**（本机 Linux 容器，没有 Windows/.NET）：`花花画布.exe` 双击、安装包、Windows 作业对象回收引擎仍只有 HC-05 的代码审读与交叉编译，建议总控在 Windows 机器上跑一次 `release.yml` 并手动验证。
2. **`go test ./...` 不是全绿**：见 §4，与 HC-07 基线相同的 49 个失败，不在本卡可改范围。
3. HC-05 §7 中列给总控的其他问题（画布界面英文「Canvas 1 / Note / Add node」、画布内「退出登录」、工具箱与 `花花画布.exe` 同时开共用数据库、安装包体积）本任务范围内没有变化，仍待对应任务处理。截图 06 里画布名仍显示「Canvas 1」即属于第一条。
