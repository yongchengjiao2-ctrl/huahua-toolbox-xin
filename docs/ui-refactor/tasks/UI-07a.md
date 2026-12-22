# UI-07a 花花剪辑浏览器脚本回归修复

- **分支**：`claude/ui-07a-cut-browser-tests`，从 `claude/dreamy-rubin-0re0hf` 拉出
- **依赖**：UI-03 已合入
- **来源**：UI-07 全量回归时，总控实际跑了 `internal/cut` 下的 3 个 Python 浏览器测试

## 总控实测结果

| 测试 | 立项基线 fbaa0e78（重构前） | 集成分支（重构后） | 结论 |
|---|---|---|---|
| `TestHH55AgentBrowser`（hh55_agent.py） | PASS | **FAIL**：`Locator expected to have text '1积分/次 · 发送'` | **重构引入的回归**，必须修 |
| `TestHH50Browser`（hh50_mcp.py） | FAIL：第 45 行 `.agent-tabs .on` 的断言 | FAIL：同一条断言（UI-02 已改成 `.dock-tabs`） | 基线就失败，脚本已过期 |
| `TestR1707Wizard`（r17_07_wizard.py） | FAIL：第 45 行，期望文字「7 积分」 | FAIL：元素找不到 | 基线就失败，重构后失败点提前了 |

## 运行方法

本机 Chromium 的版本是 1243，pip 装的 playwright 要找 1260，所以要先用软链接骗过它：

```bash
pip install playwright   # 不要 playwright install
B=$PWD/.pwb; mkdir -p $B
ln -sfn /opt/pw-browsers/chromium_headless_shell-1243 $B/chromium_headless_shell-1260
ln -sfn /opt/pw-browsers/chromium-1243 $B/chromium-1260
(cd apps/huahua-cut-ui && npm ci && npm run build)
cd services/core-engine
O=$(mktemp -d)/o
PLAYWRIGHT_BROWSERS_PATH=$B HH49_UI=$PWD/../../apps/huahua-cut-ui/dist R17_07_OUT=$O \
  go test ./internal/cut/ -run "TestR1707Wizard|TestHH55|TestHH50" -count=1 -v
```

`.pwb` 不要提交。

## 要求

1. 先查清每个失败的真实原因，分清两种情况：
   - **界面错了**：例如 UI-03 改掉了文案或计费提示，导致用户看不到价格。这种情况要修界面，不能改断言去迁就界面。
   - **脚本过期了**：例如 DOM 结构或文案按裁定合理调整过。这种情况更新选择器或期望文案，但断言的业务含义必须不变：
     - 价格在发送前可见；
     - 本机免费；
     - 方案未发布时隐藏；
     - 粗剪两步；
     - 扣费金额正确。
2. **价格可见性**是硬规则：云端模式下，发送按钮或 CostBar 上必须在发送前就能看到「X 积分」。如果 UI-03 把它弄丢了，就是界面 bug。
3. 三个测试都要 PASS。同时跑以下用例，结果不能比现在差：
   - `go test ./internal/cut/... ./internal/cutgw/...`（基线失败 TestSFXCloudRecovery 除外）
   - `npm run build`
   - `local-edit.test.mjs`
4. 不改 Go 业务代码，不改计费逻辑。
5. 报告写在 `docs/ui-refactor/reports/UI-07a.md`，内容包括：
   - 每个失败的根因；
   - 是改了界面还是改了脚本，以及理由；
   - 修改前后的断言对照。
