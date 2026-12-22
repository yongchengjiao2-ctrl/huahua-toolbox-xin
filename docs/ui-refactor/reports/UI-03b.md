# UI-03b 交付报告 · 花花剪辑就地充值

- **分支**：`claude/ui-03b-cut-recharge`（从集成分支 `e4eb697` 拉出）
- **范围**：cut-engine 增加充值转发接口和登录态 `role`；剪辑「充值」Drawer 从 EmptyState 改为可用的购买流程；站长身份改读 `role`。
- **提交**（按顺序，每块一次）：

| 提交 | 内容 |
|---|---|
| `45676b9` | Go：任务卡列出的 3 个代理接口 + `role`，含测试 |
| `f56bb79` | Go：订单子动作转发 report / cancel / confirm（方案 A，总控已同意，见第 6 节），含测试 |
| `58ba366` | 剪辑 Drawer 购买流程、`useSiteAdmin` 改读 role |
| `8ab7b01` | Drawer 排版调整；人工转账流程截图 m01–m14 |
| `b9bef4d` | 沙盒流程、失败与下一步截图；沙盒被拒时写明下一步 |
| （审核补项） | 云端 4xx 原样透传、普通用户 confirm 403 测试、「沙盒支付」入口条件收紧，见第 6 节 |

## 1. Go 接口（`services/core-engine/internal/cut`）

只转发，复用 `cloudJSON`（带令牌、401 时清令牌）。没有改计费、账本、价格，也没有改云端任何接口。

| 剪辑接口 | 转发到云端 | 说明 |
|---|---|---|
| `GET /api/cut/cloud/membership` | `GET /api/v1/membership/state` | 只透传 `products`、`providers`、`rechargeSettings`，另带 `sandboxEnabled`（决定是否显示测试支付）和 `scale`。**不**透传钱包、账本、订单历史 |
| `POST /api/cut/cloud/orders` | `POST /api/v1/membership/order/create` | 只转发 `productId / provider / subPayType / requestId`。`userId`、金额等字段不转发，由云端按令牌定用户、按商品定价 |
| `GET /api/cut/cloud/orders/{id}` | `GET /api/v1/payment/orders/{id}` | `?sync=1` 时改为 `POST …/{id}/sync`（云端主动向渠道查单，返回同样的 order） |
| `POST /api/cut/cloud/orders/{id}/report`、`/cancel`、`/confirm` | 见第 6 节 | 任务卡之外的子动作，总控已同意 |

- 没有登录云端、或云端判令牌失效时，以上接口都返回 **401**（`cloudFail` 识别 `ErrNeedLogin`）。云端返回的其他 4xx（如 403 无权、404 订单不存在）**原样带回状态码和原因**：`cloudCallH` 把非 2xx 包成 `cloudStatusError{Status, Msg}`，`Error()` 仍是云端原因，其他调用方看到的错误文本不变。其余错误 400。
- 订单状态变成 `credited` 时，引擎发 `cloud.balance` 事件，界面已有的处理会重读 `/api/cut/cloud`，顶栏积分刷新。余额仍以云端 balance 为准。
- **`role`**：`CloudUser` 增加 `role`（只读）。`CloudUseToken` 本来就读 `/api/v1/auth/me`，现在会带上角色；`CloudLogin` 登录后和 `CloudStatus` 在角色为空时（旧会话文件）各补读一次 `auth/me`。只在返回的用户 ID 与当前账号一致、令牌未变时才采用，补到后写回会话文件，之后不再请求。

**测试**（`cloud_recharge_test.go`、`cloud_recharge_actions_test.go`，模拟网关写法参照 `sfx_cloud_test.go`）：

| 测试 | 核对内容 |
|---|---|
| `TestCloudRechargeNeedsLogin` | 未登录时 4 个入口都 401 且不请求云端；云端回 401 时同样 401 并清掉本机令牌 |
| `TestCloudMembershipProxy` | 只请求 `membership/state`；透传四个字段、价格原样；`ledgers / orders / user` 不出现 |
| `TestCloudOrderProxy` | 参数缺失本机拦截；下单转发字段正确且不转发 `userId`、金额；查单走 GET；`sync=1` 走 POST sync 并发出 `cloud.balance`；云端拒绝原因原样带回 |
| `TestCloudOrderActionsProxy` / `NeedLogin` | report / cancel / confirm 转发到对应上游与请求体；未知动作 400；未登录 401 |
| `TestCloudOrderConfirmMember403` | 普通用户 confirm：模拟网关回 403 和拒绝原因（响应里还故意带了 `status: credited` 的 order）；剪辑接口也回 403、正文只有同一条 `error`，没有变成 200 / 500；令牌不清；不调 `noteOrder`、不发 `cloud.balance` |
| `TestCloudStatusRole` | 旧会话无 role 时补读 `auth/me` 得到 admin；只补一次；云端返回别的账号时不采用 |

## 2. 充值 Drawer（`apps/huahua-cut-ui/src/editor/RechargeDrawer.tsx`）

流程和渠道显示规则对照工具箱 `RechargeCenter.tsx` / `commerce.ts`：

- **步骤条**：选套餐 → 付款 → 到账（`@hh/ui` 的 `Steps`，失败时付款一步标红）。
- **收款方式**：只列云端 `providers` 里 `configured && enabled` 的渠道；人工转账要 `manualEnabled` 且填了联系方式；测试支付要 `sandboxEnabled`，并排在最后、带「测试」标签。名字用 微信支付 / 支付宝 / 人工转账 / 测试支付，其余用云端给的名字。**没有写死任何渠道**，原来文案里的「易支付」已删除。一个都没有时显示「站长还没有开启收款」：站长给「去后台开启收款」，成员给「联系站长」。
- **套餐**：Seg 分「全部 / 会员 / 积分包」，卡片显示名称、价格、到账积分、加赠、标签、有效期；隐藏云端标为 `enabled:false` 的套餐。
- **付款**：
  - 微信、支付宝：云端返回的二维码（以 `<img>` 渲染 SVG，不插入 HTML）和支付链接，3 秒一次 `?sync=1` 查单，写明有效期。
  - 人工转账：收款说明（金额、备注订单号、站长联系方式）→ 底部「我已转账，等待站长核实」→ 「已申报，等待站长核实」，5 秒一次查核实结果；申报前可取消。
  - 测试支付：二维码 + 底部「沙盒支付（模拟到账）」。这个按钮**只在订单 `provider=local_sandbox` 且云端 `sandboxEnabled` 为真时出现**，与工具箱 RechargeCenter 的「沙盒入账」条件相同；其他情况一律不出现。站长中途关掉测试支付时，旧的测试单显示「站长已关闭测试支付，这笔测试订单无法完成，也不会扣款」。鉴权完全交给云端，界面不做身份判断。
- **到账**：提示「已到账 X 积分」（云端订单 `grantMicros`），刷新顶栏积分，Drawer 显示绿色结果。
- **失败 / 超时 / 取消 / 驳回 / 下单失败**：红色结果框写明原因和下一步（重新下单、换收款方式、带订单号联系站长）；查单网络错误显示黄色提示并自动重试；过了有效期云端还没标过期时，本机按 `expiresAt` 判为已过期。
- **续等**：进行中的订单号按账号记在 `localStorage`，关掉 Drawer 再打开会接着等；换账号时清空。下单带 `requestId`，失败重试复用，避免重复下单。
- **主按钮**：Drawer 底部唯一的提交操作用 UI-03 已定的金边中性 `plan-apply`，不是金色；截图里金色只有顶栏「导出」（被遮罩压暗）。
- **站长身份**：`nextSteps.tsx` 的 `useSiteAdmin` 改为读 `cloud.user.role`：admin 只给「去后台发布」，其他角色只给「联系站长」，旧云端不带 role 时仍两个都给。`testAccess` 的近似判断已去掉。

## 3. 实测（本机后台 + cut-engine，Playwright 1600×1000，DPR 1）

环境：README 的 server 模式后台（siteadmin）+ 新建普通成员「周屿 @zhouyu」；cut-engine 设 `HUAHUA_CUT_CLOUD_URL=http://127.0.0.1:18661`。后台用 `/admin/next/`。

### 流程 1：人工转账（剪辑账号 周屿，role=member）

| 步骤 | 截图 |
|---|---|
| 收款未开启：剪辑 Drawer 显示「站长还没有开启收款」，成员只看到「联系站长」 | `ui03b-m01-cut-no-channel.png` |
| 后台收款渠道（开启前） | `ui03b-m02-admin-payments-before.png` |
| 后台「人工转账 · 编辑配置」：开启并填联系方式 | `ui03b-m03-admin-enable-manual.png` → `m04-admin-manual-on.png` |
| 剪辑：收款方式只出现「人工转账」，选 1,000 积分加油包 ¥98，底部「创建转账订单 · ¥98.00」 | `ui03b-m05-cut-pick-manual.png` |
| 下单后：订单号、金额、到账 1180 积分、收款说明，底部「我已转账，等待站长核实」 | `ui03b-m06-cut-manual-order.png` |
| 申报后：「已申报，等待站长核实」 | `ui03b-m07-cut-reported.png` |
| 后台「订单与充值」：待核实 1 笔 ¥98 | `ui03b-m08-admin-orders-pending.png` |
| 订单抽屉：下单 → 用户申报 → 等待核实 | `ui03b-m09-admin-order-drawer.png` |
| 核实到账：微信支付、流水号 `WX20261222-0098A`、实收 98.00 → 确认 | `ui03b-m10-admin-review-form.png`、`m11-admin-review-confirm.png` |
| 已入账 1,180 积分（其中赠送 180），今日实收 ¥98 | `ui03b-m12-admin-credited.png` |
| 剪辑 Drawer 在 5 秒内自动变为「已到账 1180 积分」，toast 同文，顶栏 100 → 1280 | `ui03b-m13-cut-credited.png` |
| 关闭 Drawer 后顶栏 1280 | `ui03b-m14-cut-topbar-after.png` |

### 流程 2：沙盒渠道（剪辑账号 siteadmin，role=admin）

| 步骤 | 截图 |
|---|---|
| 后台收款渠道顶部打开「测试支付」 | `ui03b-s01-admin-sandbox-on.png` |
| 剪辑：收款方式出现「测试支付」（带测试标签），选单月会员 ¥39 | `ui03b-s02-cut-pick-sandbox.png` |
| 下单：云端返回的二维码 + 「沙盒支付（模拟到账）」 | `ui03b-s03-cut-sandbox-order.png` |
| 沙盒支付 → 「已到账 1000 积分」，顶栏 100 → 1100 | `ui03b-s04-cut-credited.png`、`s05-cut-topbar-after.png` |
| 后台订单：渠道「沙盒测试」、已到账；今日实收仍是 ¥98（沙盒不计实收） | `ui03b-s06-admin-orders.png` |

### 失败与下一步

| 场景 | 截图 |
|---|---|
| 普通成员用测试支付：云端拒绝「服务器测试开关下仅管理员可执行沙盒入账演练」，界面写明原因和「换个套餐或收款方式」（截图时剪辑接口返回 400；审核补项后改为原样 403，已用 curl 对真实后台复核：`HTTP 403`，正文为云端原因） | `ui03b-x01-cut-sandbox-member-refused.png` |
| 人工转账单申报前取消：「已取消，没有入账，可以重新下单」，底部「重新下单」 | `ui03b-x02-cut-manual-cancelled.png` |
| 测完关闭测试支付和人工转账 | `ui03b-x03-admin-channels-off.png` |
| 站长账号、没有可用渠道：「去后台开启收款」 | `ui03b-x04-cut-admin-no-channel.png` |
| 粗剪「未开放」：站长只有「去后台发布」，成员只有「联系站长」 | `ui03b-r01-rough-nextstep-admin.png`、`r02-rough-nextstep-member.png` |

微信 / 支付宝真实渠道本机没有商户号，无法真实扫码；扫码分支与沙盒共用二维码和轮询代码，`sync=1` 查单由 Go 测试覆盖。过期分支没有等 30 分钟实测，逻辑见第 2 节。

## 4. 验收结果

| 项 | 命令 | 结果 |
|---|---|---|
| 剪辑构建 | `cd apps/huahua-cut-ui && npm run build` | 通过（tsc 0 错误） |
| local-edit | `node scripts/local-edit.test.mjs` | 通过 |
| Go | `go test ./internal/cut/... ./internal/cutgw/...` | 只有 `TestSFXCloudRecovery` 失败，失败点 `sfx_cloud_test.go:36: auth`，在改动前的基线上用 `git stash` 复现过，与本任务无关；新增 6 个测试全过 |
| 后台构建 | `cd apps/webmaster-admin-ui && npm run build` | 通过（未改后台代码，只为实测） |
| 窄屏 | Playwright 测 1440 / 925 / 390 | 页面与 Drawer 内容 `scrollWidth − clientWidth` 都是 0；390 下 Drawer 占满宽度 |
| 页面错误 | 全部实测脚本 | 0 个 pageerror；控制台只有 x01 那次预期的被拒请求 |

## 5. 硬性约束核对

- 改动范围：`apps/huahua-cut-ui`（Drawer、nextSteps、api、types、ai.css）和 `internal/cut`（新增转发与 role）。没有改计费、账本、云端接口语义。
- 颜色、圆角、间距都用 `--hh-*` 令牌；二维码底色用 `--hh-on-solid`（白），保证可扫。没有粉紫。
- 状态色：已到账绿、待支付 / 待核实黄、失败 / 过期 / 驳回红、测试支付蓝。
- 没有「—」「价格待定」「暂无方案」；不可用时都写明原因和下一步。
- 原有入口都保留：顶栏「充值」、各处「余额不足 · 去充值」、「开通会员」仍通过 `cut:recharge` 打开同一个 Drawer（`membership` 来源默认筛到会员）。

## 6. 订单子动作（方案 A）

**为什么任务卡的 3 个接口不够**：
- 后台「核实到账」只接受 `pending_review` 且有 `reportedAt` 的人工单（`membership/manual_review.go:175`）。这个状态只能由用户本人调 `order/manual {action:report}` 进入。剪辑里没有申报入口，站长就无从核实。
- 沙盒订单要调 `order/confirm` 才会入账，3 个接口里没有。
- 所以不加的话，验收要求的两条流程都走不通。工具箱 RechargeCenter 也用这两个上游（`manualOrderRequest`、`confirmSandboxOrder`）。

| 剪辑子动作 | 转发到 | 请求体 | 鉴权（全部由云端判断，剪辑不判断） |
|---|---|---|---|
| `POST /api/cut/cloud/orders/{id}/report` | `POST /api/v1/membership/order/manual` | `{orderId, action:"report", provider:"manual"}` | 要登录；只能申报本人的人工单（`HandleManualAction` 按登录用户 ID） |
| `POST /api/cut/cloud/orders/{id}/cancel` | 同上 | `{orderId, action:"cancel", provider:"manual"}` | 同上；只能取消本人、还在待付款（未申报）的单；云端拒绝时（404 不是本人订单、409 状态不对）原样返回 |
| `POST /api/cut/cloud/orders/{id}/confirm` | `POST /api/v1/membership/order/confirm` | `{orderId}` | 云端测试支付必须开着；server 模式下只有管理员可以；只对 `local_sandbox` 订单有效。普通用户收到 403，剪辑原样返回 403 和原因 |

- 只转发，不改计费、账本。未知动作在本机返回 400，不请求云端。
- 剪辑本机只多做一件事：响应里订单已是 `credited` 时发 `cloud.balance`，让顶栏重读余额。被拒（非 2xx）时不会走到这一步，有测试覆盖。
- 前端入口：「我已转账，等待站长核实」和「取消订单」只出现在本人的待支付人工单上；「沙盒支付」的条件见第 2 节。
- 单独一次提交（`f56bb79`），审核补项另提交。

## 7. 其他说明

测试过程留下两笔周屿的沙盒待支付订单（x01 两次尝试），会在 30 分钟后自动过期，不入账。本机数据目录在 `/tmp/hh`，没有提交。
