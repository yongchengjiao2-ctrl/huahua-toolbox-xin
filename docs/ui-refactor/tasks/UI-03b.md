# UI-03b 花花剪辑就地充值（补齐收费闭环）

**分支**：`claude/ui-03b-cut-recharge`，从 `claude/dreamy-rubin-0re0hf` 拉出，必须在 UI-03 合入之后。

**依赖**：UI-03

## 目标

让用户在花花剪辑里直接购买积分和会员，不必再跳回工具箱。

## 范围

1. **在 cut-engine 加 3 个代理接口**，复用 `cloudJSON`，只做转发，不加任何计费逻辑：
   - `GET /api/cut/cloud/membership`：透传云端 `GET /api/v1/membership/state` 里的 `products`、`providers`、`rechargeSettings`。
   - `POST /api/cut/cloud/orders`：转发到 `POST /api/v1/membership/order/create`。
   - `GET /api/cut/cloud/orders/{id}`：转发 `GET /api/v1/payment/orders/{id}`；带 `?sync=1` 时同时调用 `POST …/sync`。

   要求：
   - 接口在没有登录云端时返回 401。
   - 每个接口都要补 Go 测试。可以参照 `sfx_cloud_test.go` 的模拟网关写法。
   - 注意不要和 `TestSFXCloudRecovery` 的基线问题混在一起。

2. **改造充值 Drawer**（`apps/huahua-cut-ui`），把现在的 EmptyState 换成可用的购买流程。流程和收款方式的显示规则以 `apps/workspace-ui/src/modules/account/RechargeCenter.tsx` 为准：
   - 套餐列表：会员档位和积分包，显示价格、积分、赠送和标签。
   - 选择收款方式：**只列出云端返回的、可用的渠道**。不要写死「易支付」等未接入的渠道。
   - 下单后的支付方式：
     - 微信、支付宝：显示二维码或支付链接，并轮询订单状态。
     - 人工转账：显示收款说明，以及「我已转账，等待站长核实」。
   - 到账后刷新顶栏积分，并提示「已到账 X 积分」。
   - 失败、超时、取消，都要给出原因和下一步。

3. **修正文案**：现在 Drawer 里写着「易支付」，后端并未接入。改成按云端实际返回的渠道显示。

4. **站长身份**：`/api/cut/cloud` 在登录态里增加 `role` 字段，来自云端 `/api/v1/auth/me`，只读。界面按这个字段区分「去后台发布」和「联系站长」，去掉 `testAccess` 的近似判断。

## 验收

- `npm run build`、`local-edit.test.mjs`、`go test ./internal/cut/... ./internal/cutgw/...` 全部通过。基线失败 `TestSFXCloudRecovery` 除外。
- 用本机后台走通两条购买流程，每一步都截图：
  - **人工转账**：后台开启人工收款 → 剪辑里下单 → 后台「订单与充值」核实 → 剪辑顶栏积分刷新。
  - **沙盒渠道**：后台打开「测试支付」→ 剪辑里下单 → 沙盒支付 → 到账。
- 报告写在 `docs/ui-refactor/reports/UI-03b.md`。
