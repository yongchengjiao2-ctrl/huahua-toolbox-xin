# UI-07a 交付报告 · 花花剪辑浏览器脚本回归修复

- **分支**：`claude/ui-07a-cut-browser-tests`（从集成分支 `0b789f5` 拉出）
- **结论**：`TestHH55AgentBrowser`、`TestHH50Browser`（published / hidden）、`TestR1707Wizard` 三个全部 PASS，每个连跑 3 次都稳定。共用 hh55 脚本的 `TestR185StreamBrowser` 也 PASS。
- **改动范围**：
  - 界面只改了 1 处：`apps/huahua-cut-ui/src/editor/AgentPanel.tsx`，修一个真实的价格不可见 bug。
  - 其余是 3 个 Python 脚本的选择器和文案。
  - **没有改 Go 业务代码、计费逻辑、接口和数据格式。**

## 1. 结果总览

| 测试 | 修改前 | 修改后 | 根因 | 处理 |
|---|---|---|---|---|
| `TestHH55AgentBrowser` | FAIL（偶发在第 30 行价格断言，或在第 91 行） | PASS ×3 | ① **界面 bug**：对话方式的默认值在挂载时就定死了，目录晚到时会落到「本机」，发送按钮显示「本机免费 · 发送」，看不到云端价格；② 脚本过期：UI-03 按 REVIEW 裁定改了按钮名 | ① 修界面；② 更新文案 |
| `TestHH50Browser` | FAIL（第 45 行） | PASS ×3（两个子用例） | 脚本过期：UI-02 更新选择器时把 tab 上的待审批计数徽标「1」也读进了文字；hidden 分支的断言从 6.9.19 起就过期了 | 更新选择器和 hidden 断言 |
| `TestR1707Wizard` | FAIL（第 96 行） | PASS ×3 | 脚本过期，共 5 处（见 4 节）。没有界面 bug | 更新选择器、导航步骤和文案 |

## 2. 界面修复：云端价格在发送前不可见（硬规则）

**现象**：本机反证，把 `AgentPanel.tsx` 还原成修改前的版本，HH55 连跑 3 次，3 次都失败：

```
hh55_agent.py line 35: Locator expected to have text '1积分/次 · 发送'
  - unexpected value "本机免费 · 发送"
```

**根因**：`AgentPanel` 的对话方式（「本机 · 免费 / 云端 · 按次」）用 `useState(() => agentPlan || svc ? "cloud" : "local")` 初始化，只算一次。

- AgentPanel 挂在停靠面板里，打开剪辑台就会挂载（在「属性」标签时只是隐藏），通常比 `/api/cut/ai/catalog` 返回得早。
- 挂载那一刻还没有目录，`agentPlan` 为 false，于是默认值被定死成「本机」。
- 之后站长发布的云端对话方案到了，界面也不会再切过去。用户看到的是「本机免费 · 发送」，看不到「X积分/次」。

这正是总控在集成分支上看到的失败。它是竞态，所以第一次跑也可能侥幸过去，然后停在第 91 行。

**修复**（`AgentPanel.tsx`，+9 −3 行）：

- 只有用户手动点过 Seg 时，才写入并沿用 `cut-chat-mode`，这一点和原来一样。
- 用户没选过时：只要见到一次云端方案（`agentPlan || svc`），默认值就变成「云端」并保持下去。之后变成未登录、离线、方案撤下等状态时，只在发送区显示原因，不会自动跳回本机。这样和原来「目录先到」时的行为完全一致，mode18 的访客、离线、无方案等状态断言也不受影响。
- 第一版是让默认值实时跟随目录，结果 mode18 在访客状态下跳回了本机，「请先登录」看不到了，所以改成了现在这样（提交 `d757df5`）。

修复后 HH55、R185、HH50 published 三处都断言了发送前可见「X积分/次 · 发送」，全部通过。

## 3. 断言对照

### 3.1 `hh55_agent.py`（`TestHH55AgentBrowser` / `TestR185StreamBrowser`）

| 行 | 修改前 | 修改后 | 业务含义（不变） |
|---|---|---|---|
| 30 | `send` 文字为「{price}积分/次 · 发送」 | **未改**，界面修好后通过 | 云端发送前可见价格 |
| 83 / 86 | `button("确认应用到时间线")` | `button("应用")` | 流式期间不能应用，结果出来后才能应用 |
| 91 | `button("确认应用到时间线").click()` | 先断言 `button("应用")` 的 `title` 是「确认应用到时间线」，再点击 | 必须人工确认才会改时间线；UI-03 把原文案保留在 title 上 |
| 92–97 | 点 `button("撤销本次改片")`，然后等提示「已撤销本次修改」 | 面板里的 `button("撤销整组")` 恰好 1 个，并且不在对话轮卡片 `.chat-round` 里；点击后等提示「已撤销这一轮」 | 应用后可以撤销，撤销后回到原版本（Go 侧仍校验 rev+2、时长恢复为 3 秒）。按总控裁定，撤销入口只保留计划卡上那一个（见第 7 节），所以提示文案换成计划卡撤销的提示 |

### 3.2 `hh50_mcp.py`（`TestHH50Browser`）

| 修改前 | 修改后 | 理由 |
|---|---|---|
| `.dock-tabs [role=tab][aria-selected=true]` 的 `inner_text()` 等于 published 时的「AI 助手」或 hidden 时的「剪辑方案」 | 只取 tab 文字（`> span:not(.hh-tabs__count)`），两种模式都等于「AI 助手」，并断言「执行」按钮可见 | ① 实测 published 下 tab 已经切到 AI 助手，只是 `inner_text` 是「AI 助手\n1」，带着待审批计数。② 旧脚本里的「剪辑计划」是 6.9.17 的「仅计划」标签，UI-02 把它映射成「剪辑方案」，映射错了：新的「剪辑方案」是原来的「智能粗剪」。从 6.9.19 起，外部方案和本机对话都在对话标签里，基线 fbaa0e78 已经没有「剪辑计划」标签 |
| hidden：`[data-cut-entry="right.chat"], .agent textarea` 数量为 0 | hidden：`[data-published-agent]` 为空，即没有绑定云端对话方案；发送按钮文字里不含「积分」 | 6.9.19 引入「本机 · 免费」对话后，对话入口和输入框常驻，基线 fbaa0e78 也是这样。「方案未发布时隐藏」的业务含义因此落在**不提供付费云端对话**上：没有可用的云端方案，也没有带价格的发送入口。云端选项里写的是「站长还没有开放云端对话」，这与 REVIEW 同意的 UI-03「无方案」截图一致 |
| — | published：`[data-published-agent]` 为 `edit`，发送按钮为「1积分/次 · 发送」 | 新增。按硬规则补上「发送前可见价格」 |

### 3.3 `r17_07_wizard.py`（`TestR1707Wizard`）

| 行 | 修改前 | 修改后 | 理由 |
|---|---|---|---|
| 96 前 | 打开页面后直接断言粗剪向导可见 | 先点 `[data-cut-entry="right.rough"]`（「剪辑方案」标签） | UI-02 起停靠面板默认是「属性」。仍断言 `ol li` 是 2 项，即粗剪两步 |
| 47–49 `generate()` | `.chat-ctx` 包含「7 积分」，返回名为「发送」的按钮 | `.r17-generate [data-chat-send]` 的文字为「7积分 · 发送」，返回这个按钮 | 基线 fbaa0e78 的 TSX 里已经没有 `.chat-ctx`，价格写在发送按钮上，这就是总控记录的基线失败原因。仍断言 `data-quote-ready="true"`、余额为 0 时禁用 |
| 133 | 对话区包含「无法核实余额」 | `.r17-generate [role=alert]` 为「请核对账号、余额和任务记录后再发送」 | 6.9.21 的 `chatReason` 把「暂时无法核实余额」改写成了这句，基线上就是这样。`fixture()` 仍断言没有任何 confirm 或 run 请求，即余额核实不了就不发送 |
| 37–38 `fits()` | `e.scrollWidth <= e.clientWidth` | 改为在最近的滚动容器上量：容器没有横向滚动，并且元素及所有子孙都在容器矩形之内 | 唯一失败的是 `.music-tab`：溢出的元素是声音设计的 CostBar，它用 `margin: … calc(-1 * var(--hh-sp-4))` 刻意贴满面板左右边缘（UI-03 设计）。实测 CostBar 的 73–401 px 正好等于外层滚动容器 `.panel-body` 的宽度（sw 328 = cw 328），用户看不到横向滚动，截图也已核对。新写法对用户可见的溢出（容器出现滚动条或内容被裁掉）同样会报错 |
| 191 后 | 直接点 `[aria-label="已发布方案"] [data-plan-id=voiceA] summary` | 先展开 `details.ai-cloud`（「云端方案 · N 个 · 按次计费」），并断言方案标题可见、含「X 积分/秒」 | UI-03 把云端方案收进了折叠区。价格仍然在方案标题和「生成 · 最多 X 积分」按钮上，发送前必须展开才能看到，满足硬规则 |

其余断言都没改，并全部通过：

- 余额 100 / 0 / 未知；
- 对话 7 积分；
- 声音 1 → 3 积分，提交时重新报价为 4 积分，并提示「价格已变动」；
- 粗剪 4 积分，改价为 3 积分，提示「价格已变化」；
- 预览前时间线不变，确认后应用；
- 四个按秒计价方案的单价，TTS 上限 0.5 / 1.5；
- 整个过程只有 1 次 confirm 和 1 次 run；
- Go 侧对时间线、字幕、执行次数的校验。

## 4. 验证记录

运行方法和任务卡一致：用 pip 安装的 playwright，`.pwb` 软链接到 chromium-1243。`.pwb` 写在 `.git/info/exclude` 里，没有提交。

| 检查 | 结果 |
|---|---|
| `go test ./internal/cut/ -run 'TestHH55AgentBrowser\|TestR185\|TestHH50Browser' -count=3` | 全部 PASS |
| `TestR1707Wizard` 连跑 3 次 | 全部 PASS |
| `go test ./internal/cut/... ./internal/cutgw/...`（带 `HH49_UI`、`R17_07_OUT`、`R17_SOUND_BROWSER`，浏览器用例实际运行，没有 skip） | `cutgw` ok；`cut` 只有 `TestSFXCloudRecovery` 失败，这是基线问题，原因是代理环境 |
| `go test ./cmd/core-engine/ -run 'TestR17PublishedSound\|TestMode18'` | ok |
| `python scripts/mode18-chat.py . <proof>` | PASS。AgentPanel 有改动，所以加跑了这一项 |
| `npm run build` | 通过 |
| `node scripts/local-edit.test.mjs` | 通过 |
| 反证：只还原 AgentPanel，HH55 连跑 3 次 | 3 次都在价格断言失败（显示「本机免费 · 发送」） |

## 5. 提交

| 提交 | 内容 |
|---|---|
| `c4eeea0` | AgentPanel 竞态修复第一版；HH55 按钮文案 |
| `0f80a05` | HH50 标签选择器和 hidden 断言 |
| `bb45af7` | R1707 的 5 处脚本更新 |
| `d757df5` | AgentPanel 修复改为「见过云端方案即默认云端并保持」，mode18 恢复通过 |

## 6. 总控裁定（已落实）

1. HH50 hidden 的口径：同意。
2. `fits()` 改为在滚动容器上测量，CostBar 贴边不算溢出：同意。
3. 两个「撤销整组」：在本分支修掉，见第 7 节。

## 7. 追加：同一轮只保留一个撤销入口

**原因**：云端对话应用时，引擎通过 `streamEdits` 把这次修改记成一个计划，放在撤销栈顶。所以：
- 计划卡（`PlanCard`，条件是 `history.undoPlanId === plan.id`）显示「撤销整组」；
- 对话轮卡片（`ConfirmedTasks`，条件是 `task.applied === project.rev`）也显示「撤销整组」。

两个按钮撤的是同一组修改。

**修改**（`PublishedPlans.tsx`）：在 `ConfirmedTasks` 里判断撤销栈顶是不是本项目的一张可撤销计划卡，条件和 PlanCard 显示撤销的条件一致：`done / failed / stopped`，且未撤销。
- 是：对话轮卡片不显示撤销；
- 不是（例如没有对应的计划卡）：仍由对话轮卡片提供撤销，作为兜底。

**已知限制**：计划里没有记录任务号，所以从计划卡撤销后，对话轮卡片的状态仍然写「已成功应用」，计划卡上写的是「已撤销」。要关联两者需要引擎在计划里带上任务号，这属于 Go 改动，本任务不做。如有需要可以另开一张卡。

**复跑**：
- HH55、R185、HH50 各连跑 2 次，R1707 跑 1 次，都 PASS；
- `mode18-chat.py` PASS；
- `go test ./internal/cut/... ./internal/cutgw/...` 只有基线的 `TestSFXCloudRecovery` 失败；
- `cmd/core-engine` 的 R17 和 Mode18 都 ok；
- 构建和 local-edit 都通过。
