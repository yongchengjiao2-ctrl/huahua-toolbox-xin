# HC-02b · 上游单测在新目录布局下跑通

分支：`claude/hc-02b-test-paths`（从 `claude/huahua-canvas` 拉出）

## 背景
HC-02 报告：`services/yingce-engine` 有 358 个上游单测失败，原因是它们按上游目录布局找 `../../../plugin-packages`、`../yingce-agent` 等路径，而 HC-01 把它们搬到了 `plugins/huahua-canvas-packages`、`services/yingce-engine-agent`。另有 7 个在原 CGO 驱动下也失败（沙箱 DNS、缺上游 `scripts/`）。

## 做什么
1. 让这些测试在新布局下找到文件。优先做法：测试辅助代码读环境变量（如 `YINGCE_TEST_PLUGIN_DIR`、`YINGCE_TEST_AGENT_DIR`），未设置时按"新布局 → 旧布局"顺序探测；改动限定在 `_test.go` 和测试辅助文件。不许用提交进仓库的符号链接（Windows 检出会坏）。
2. 加一个脚本 `services/yingce-engine/test-huahua.sh`：`CGO_ENABLED=0 go test ./...`，打印失败清单。
3. 剩下的 7 个：能通过补测试数据解决的就补；依赖外网 DNS 的，用 `testing.Short()` 或环境变量跳过并在报告列出（不许删测试，不许改断言）。

## 可以改
`services/yingce-engine/` 下的 `*_test.go`、测试辅助文件、`test-huahua.sh`；报告。

## 不要碰
非测试的业务代码（HC-03 正在改 `internal/huahua` 与挂接点）。

## 验收
- `test-huahua.sh` 失败数为 0，或只剩报告中逐条说明的外网依赖用例（默认跳过）。
