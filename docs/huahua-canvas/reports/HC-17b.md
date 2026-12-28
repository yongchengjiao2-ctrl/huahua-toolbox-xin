# HC-17b 报告 · 第 3 批复验（产物重建 + 全量回归）

分支：`claude/hc-17b-batch3-verify`。从 `claude/huahua-canvas` `e29f117e` 拉出，依次合并了 HC-20、HC-21、HC-18 和 HC-22（集成分支 `85658672`）。最终一轮端到端基于合并后的代码。HC-19、HC-24 没有合并，不含在内。

## 结论（对照任务卡 7 项）

| # | 项 | 结论 |
| --- | --- | --- |
| 1 | 产物重建 | ✅ 画布前端、工具箱前端已重建并提交。站长后台产物按约定不入库，只构建验证，通过；打包脚本会自动构建（§1） |
| 2 | 全部端到端 | ✅ 合并 HC-18 后的产物、全新数据目录下全部通过（§2），含总控追加的旧版迁移和 HC-18 控制台走查。最终一轮里 HC-13、HC-18 先失败，修复后换全新目录复跑通过。所有失败的原因见 §3 |
| 3 | 全量单测 | ✅ core-engine、`bun test` 只剩存量失败。引擎全量那一轮有 2 个失败，修复后复跑所在的包全部通过，**没有再跑一遍引擎全量**（§4） |
| 4 | HC-16 A6 补测 | ✅ 短剧剧情段 →「精修镜头 → 3D 导演台」打开世界引擎，关闭、刷新后可重新打开（§5） |
| 5 | 上游名字 | ✅ 画布前端、引擎提示、导出文件名已改完；保留项见 §6 |
| 6 | 安全回归 | ✅ 全部被拒（§7） |
| 7 | 避让并行任务 | ✅ 没有改 `yingce_canvas_sidecar.go`、`teams_gateway_routes.go`。改了 HC-21 的一个单测文件（§3 第 7 条） |

## 1. 产物

```
$ cd apps/huahua-canvas-ui && bash scripts/publish-to-toolbox.sh      # tsc --noEmit + vite build
✓ built in 11.45s
已发布：apps/workspace-ui/public/yingce-canvas（2566 个文件，193M）
已发布：apps/workspace-web/yingce-canvas（2566 个文件，193M）
$ cd apps/workspace-ui && npm run build                               # tsc --noEmit -p . && vite build
✓ built in 1.50s
$ cd apps/webmaster-admin-ui && npm ci && npm run build               # 产物 apps/webmaster-admin/next 被 .gitignore 忽略
✓ built
```

站长后台：`packaging/build-installer-linux.sh:131` 和 `packaging/build-installer.ps1:342` 打包时都会现场执行 `npm ci`（或等价安装）和构建，不需要入库。

画布前端和站长后台之间有消息约定（HC-18），两者是用同一版代码一起重建的。站长后台产物不入库，打包时也必须用同一版代码构建。

## 2. 端到端（最终一轮）

Linux 容器，core-engine 本机模式 + yingce-engine + 提交的 `apps/workspace-web`，模型走内置演练网关。每组用全新数据目录，原始输出在 `HC-17b/<组名>.txt`。

| 启动参数 | 脚本 |
| --- | --- |
| 默认 | 主流程、HC-08、HC-09b、HC-16、HC-17、HC-17b |
| `HUAHUA_ENABLE_POINTS_BILLING=true` | HC-06 积分、HC-21 计费、HC-13 |
| 默认 + `HC-09/setup.sh` | HC-09 团队 |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=127.0.0.1` | HC-10、HC-11、HC-12、HC-15 |
| 假 GitHub 代理和证书（见 `fake-github.cjs`） | HC-14 |
| `LOCALAPPDATA` 指向旧数据样本 | HC-20 旧版迁移 |
| `HUAHUA_YINGCE_LEGACY_DIRS` 指向旧数据样本 | HC-18 |
| 引擎放仓库外，且从仓库外启动 | HC-17 的 G 组 |

| 脚本 | 结果 |
| --- | --- |
| HC-20 旧版迁移 `legacy-e2e.cjs` | 7 项 ✅，0 项 ❌，EXIT 0；旧目录逐文件校验值不变 |
| 主流程 | 20 项 ✅，0 项 ❌，EXIT 0 |
| HC-06 积分 | 21 项 ✅，0 项 ❌，EXIT 0 |
| HC-08 素材 | 10 项 ✅，0 项 ❌，EXIT 0 |
| HC-09 团队与协作 | 25 项 ✅，0 项 ❌，EXIT 0 |
| HC-09b 视频素材 | 15 项 ✅，0 项 ❌，EXIT 0 |
| HC-21 两账号计费 | 13 项 ✅，0 项 ❌，EXIT 0 |
| HC-10 | 33 passed，EXIT 0 |
| HC-11 | 33 passed，EXIT 0 |
| HC-12 | 1 passed，EXIT 0 |
| HC-13 | 5 passed，EXIT 0（修复后连续两遍都通过，首次失败见 §3 第 13–16 条） |
| HC-14 | 42 passed，EXIT 0 |
| HC-15 | 2 passed，EXIT 0 |
| HC-16 | 39 passed，EXIT 0 |
| HC-17 | 5 passed，3 skipped，EXIT 0（跳过的是画布运维三组，HC-18 已改由自己的脚本覆盖） |
| HC-18 | 4 passed，EXIT 0（复跑，首次失败见 §3 第 12 条） |
| HC-17b | 3 passed，EXIT 0 |

进程检查：stdin / TERM / KILL 三种退出方式 × 两种模式共 6 次，引擎都跟随退出，见 `HC-17b/proc-check.txt`。

## 3. 复验中发现的问题

产品问题（1–4、14、15）和测试问题（5–13、16）都已修。失败当时的原始输出在 `HC-17b/first-run/`。

| # | 现象 | 根因 | 修法 |
| --- | --- | --- | --- |
| 1 | HC-09 脚本登录后 30 秒点不到入口 | 开屏动画每帧最多前进 50 毫秒，低配机或软件渲染每秒只有几帧时，十几秒的动画会拖得很长，整页被挡住 | `SplashIntro.tsx` 按真实时间推进。同机实测，点登录到动画消失 10.5 秒 → 6.2 秒（约 10 帧/秒） |
| 2 | HC-11 第 20 步：改了灵感标题，保存后还是旧标题 | 弹窗打开动画结束后才填表单，机器慢时会冲掉用户已输入的内容。原脚本等 0.8 秒绕过了它 | `inspiration-editor-modal.tsx` 改为打开时立即填；脚本去掉等待 |
| 3 | HC-13 技能商店首屏没有「花花短剧制作工作流」 | 全新安装时技能人气都是 0，只按更新时间排，主打技能掉到第 2 页（共 22 个，每页 20 个）。HC-13 当时没暴露，推测是用了技能被更新过的旧数据目录 | `repository/skills.go`：人气相同时先按推荐权重排 |
| 4 | core-engine 单测 `TestHH02ColdRestore`、`TestHH09ManualWallet` 清理目录失败 | 存量缺陷。短剧日采后台任务启动 90 秒后运行，停不掉，写文件用的是全局路径，会写进别的实例的数据目录 | `drama_daily.go`、`main.go`：随程序退出，只写自己的目录；新增单测 |
| 5 | 引擎单测 `TestWP04RegistrationAndResetEmailDeliverOutsideGlobalLock` 偶发失败（HC-17、HC-21 都遇到过） | 测试用 SQLite 内存共享缓存，并发写立刻报锁表，`busy_timeout` 不起作用 | 夹具改用和线上一样的文件库。6 路并发共 90 遍：失败 29 次 → 0 次 |
| 6 | HC-11 第 1、15 步找不到「资产库」 | HC-17 默认打开电商后，首页 4 个快捷位换成了「电商 Agent」；资产库仍在侧栏 | 更新脚本断言 |
| 7 | `TestHC21ServerCanvasRequiresLogin` 偶发失败 | 假引擎把后台模型同步的请求记成了被测请求 | 测试忽略 `/api/internal/`，连跑 20 遍通过 |
| 8 | HC-14 第 24 步下载文件名恒为 `download` | 容器没有 UTF-8 语言环境，Chromium 丢掉中文文件名 | Playwright 配置补 `LC_ALL=C.UTF-8` |
| 9 | HC-17 G 组没有出现「部分失败」 | 我起的环境不对：从仓库目录启动，引擎仍找到了插件 | 换目录启动后通过；脚本注释补充说明 |
| 10 | HC-17 A03（无令牌冒充站长）断言失败 | 不是越权。HC-21 起未登录时会话接口返回 200 + 空用户，原断言要求 401 | 改为检查没有用户、读数据的接口 401；安全脚本补查站长的画布、素材、短剧、钱包都是 401 |
| 11 | HC-16 B1：远山开关没有落库 | 自动保存分几次落库，断言读到了中间一次；失败时页面上开关状态是对的 | 等最后一项也落库再断言 |
| 12 | HC-18 走查 C14：新建的技能没出现在列表里 | 后台切分栏时地址先变，内容渲染完才换页。脚本只等地址，马上切回原分栏时原页面没卸载过，列表不会重读。CPU 降速 10 倍可复现（3 次失败 2 次） | 等内嵌页报告切换完成再继续；同样降速连跑 2 次通过。M02、C21 首次失败是我漏配了旧数据样本 |
| 13 | HC-13 走查 D03、D04：排队移出、插话失败 | 演练网关的长回复只有约 5 秒，机器忙时来不及连做几步。当时我同时在跑降速浏览器 | 演练网关加一档约 25 秒的回复（提示词含「很长」），只在内置演练渠道生效 |
| 14 | HC-13 C07：对话完成后，上下文用量一直显示「尚未测量」 | 产品问题。后台快照先于事件流到达时，事件位置直接跳到最新，迟到的用量事件被当成旧事件丢掉。人为延迟事件流可稳定复现 | `canvas-cloud-agent-panel.tsx`：先处理用量事件再判断位置（用量统计自己按序号去重）。同样延迟下，旧版一直未测量，新版正常 |
| 15 | HC-13 D02：上一句刚发出就打下一句，按回车没反应 | 产品问题，**用户会丢字**。提交前要等能力检查、画布保存和偏好读取，做完后无条件清空输入框，把期间打的字一起清掉。延迟能力接口可稳定复现 | 只清掉发出去的那句；`HC-17b-verify.spec.ts` 加回归用例 |
| 16 | HC-13 B06：点不到视频节点 | 选择器误中世界引擎节点的标题栏，是否误中取决于节点渲染顺序 | 选择器要求带节点 ID |

另外删掉了集成分支里误提交的 `--help/data/resources/u/pic.png`：它和 HC-20 样本生成器的输出逐字节相同，由 HC-18 的提交 `4ebbc846` 带入。

## 4. 全量单测

**core-engine**（合并 HC-18 之后；之后只改了演练网关，复跑 `internal/yingce` 通过）：

```
$ HUAHUA_YINGCE_ENGINE_BIN=… go test -count=1 -p 2 ./...
ok 的包 36 个，FAIL 的包 4 个（cmd/core-engine、internal/cut、internal/cutgw、internal/ecosystem）；失败用例 49 个
$ comm -13 基线 本次      # 新增
（空）
$ comm -23 基线 本次      # 消失
（空）
```

基线是 HC-05b 报告 §4 列出的 49 个。

**`bun test`**：（下面是全量；§3 第 14、15 条修复后只复跑了 48 个 Agent 相关测试文件，334 个全过。）17 fail + 1 error，与基线文件和数量相同：`application-bootstrap` 8、`ci-image-release` 5、`teams-canvas.interaction` 2、`welcome-contributors` 1、`welcome-title` 1；error 是 `/brand/huahua-logo-128.png` 无法解析。这次跑在合并 HC-18 之后。

**引擎 `test-huahua.sh`**（Go 1.25，已先 `npm ci`，含 `internal/app` 全量，跑在合并 HC-20 之后；HC-21 没有改引擎）：

```
--- FAIL: TestWP04RegistrationAndResetEmailDeliverOutsideGlobalLock   （§3 第 5 条）
--- FAIL: TestRenderSiteMetadataDefaults                              （我改了品牌默认值，断言没跟着改，已改）
结果：失败
```

修复只动了这两处测试文件，之后复跑了相关的包；合并 HC-18 后又跑了它改到的包：

```
$ ./test-huahua.sh ./internal/auth ./internal/handler ./internal/repository ./internal/skills
ok  	yingce/backend/internal/auth	24.904s
ok  	yingce/backend/internal/handler	345.696s
ok  	yingce/backend/internal/repository	64.340s
ok  	yingce/backend/internal/skills	7.925s
失败用例：0
结果：全部通过
EXIT 0

$ ./test-huahua.sh ./internal/huahua ./internal/backup ./internal/auth ./cmd/server      # 合并 HC-18 后
ok  	yingce/backend/internal/huahua	189.270s
ok  	yingce/backend/internal/backup	0.790s
ok  	yingce/backend/internal/auth	17.583s
ok  	yingce/backend/cmd/server	11.933s
失败用例：0
结果：全部通过
EXIT 0
```

## 5. A6：短剧剧情段 → 世界引擎

新脚本 `apps/huahua-canvas-ui/e2e/huahua/HC-17b-verify.spec.ts`：用分镜表建 3 段的短剧 → 打开第 2 段 →「精修镜头 → 3D 导演台」→ 世界引擎打开，标题「第 1 集 · 第 2 段 · 剧情段」，镜头时长 4 秒、画幅 9:16 → 关闭 → 服务端画布里有镜头节点和对应的 3D 场景 → 刷新后从节点重新打开。没有页面报错。截图 `HC-17b/A6-1…3.png`。

## 6. 上游名字

已改：
- 引擎：外观默认品牌名和助手名、站点默认标题与描述、OIDC 登录提示、对账告警、数据库迁移报错（原文是「出彩」）、接口文档标题；
- 画布前端：灵感导出文件名、诊断包文件名、设备桥接页的英文小标题；
- 工具箱使用指南一处。

短剧资产包和剪映草稿的文件名在 HC-17 已改，本次只查了代码。

重建后的产物里还有「影策」的地方，都是有意保留：
- 识别并替换上游名字的代码（`policy`、`brand` 两个分块）；
- `welcome/credits.html`、`inspirations/credits.txt` 的素材来源署名；
- 问题反馈分类「影策协作无限画布」：会存库，已由总控派给 HC-19。

插件包清单里的作者和文档仍写着上游名字，展示时替换（HC-14 的做法，插件包带校验值不能改）。`yingce-bridge` 是外部程序的真实名字，没有改。

## 7. 安全回归

8 种身份（普通用户、伪造 `hh_role`/`hh_uid` 参数、伪造 `X-Huahua-*` 请求头、伪造 Cookie、无令牌，以及它们的组合）× 18 个地址（`/admin`、`/internal`、HC-18 的站长后台通道 `/yingce-canvas-admin/api`，含编码和 `..` 绕过），没有一个返回 2xx：

```
接口：GET /admin | GET /admin/users | GET /admin/channels | GET /admin/settings/runtime-policy | PUT /admin/settings/appearance | POST /admin/huahua-sync | GET /admin/huahua-sync | GET /internal | GET /internal/huahua-status | POST /internal/huahua-sync | GET /%69nternal/huahua-status | GET //internal/huahua-status | GET /yingce-canvas-admin/api/admin/users | GET /yingce-canvas-admin/api/admin/huahua-sync | PUT /yingce-canvas-admin/api/admin/settings/appearance | GET /yingce-canvas-admin/api/internal/huahua-status | GET /public/../internal/huahua-status | GET /public/..%2fadmin/users
普通用户：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
普通用户+伪造参数：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
普通用户+伪造请求头：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
普通用户+伪造 Cookie：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
普通用户+全部伪造(Bearer)：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
无令牌：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
无令牌+伪造参数：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
无令牌+全部伪造：403 403 403 403 403 403 403 403 403 403 403 307 401 401 401 401 400 400
```

307 是双斜杠地址被规范化的跳转，400 是非法路径。对照：真站长访问 `/admin/users` 是 200，访问 `/internal/huahua-status` 同样是 403。

- **无令牌、只伪造站长 ID**：读画布、素材、短剧、钱包都是 401。什么身份都不带时，本机模式按默认的 `local-admin` 空账号处理，读不到别人的数据，这是既有设计。
- **网址导入**：HC-14 第 33 步，7 个本机、内网、云主机元数据地址全部 400「不允许访问」。
- **伪造 `X-Huahua-Acting-User`**：HC-21 计费脚本 13 项通过。带自己的令牌伪造他人，读到的仍是自己的钱包；猜网关 Key 并伪造他人，对方余额不变。后者在本机模式返回 200，是按本机默认身份处理的，没有扣到被伪造的人。

## 8. 没验证 / 需要总控留意

1. **core-engine 存量 panic**：本机模式下站长后台首页请求剪辑配置对比接口时，`cutgw.(*Gateway).SelectedPlans`（`frozen.go:289`）空指针，每次打开首页记 17 条堆栈。请求失败但进程不退出，也不影响画布。和画布无关，没有改。
2. **入库产物不含最后两处前端修复**（§3 第 14、15 条）。总控已定最终产物由 HC-26 统一重建一次，所以没有再提交。HC-13、HC-17b 是用本地重建的前端复跑的；其余各组跑的是修复前的前端，没有重跑。
3. **没有真实模型、没有外网**：第三方画布导入只验证了失败提示，真实 GitHub 安装用的是本机假服务。
4. **Windows 没有实跑**，安装包没有打。
5. **云端模式没有复测**，见 HC-21 报告。
6. **姿势库编辑弹窗**（`pose-library-page.tsx`，站长页面）有和 §3 第 2 条同样的写法，没有改。
7. 引擎 `internal/app` 单包在满载时跑了 20 多分钟，跑全量时注意超时设置。
