# 花花画布引擎 `yingce-engine`

本目录放花花画布的后端引擎二进制（**不入库**，见根目录 `.gitignore`）：

- `yingce-engine`：Linux amd64
- `yingce-engine.exe`：Windows amd64

源码在 `services/yingce-engine/`（上游 open-ai-canvas 的 `backend/`），纯 Go（`CGO_ENABLED=0`）编译，SQLite 用纯 Go 驱动
（`services/yingce-engine/third_party/go-sqlite3-purego/`）。

## 构建

```bash
services/yingce-engine/build-huahua.sh            # 两个平台都编；也可传 linux / windows
```

```powershell
pwsh services/yingce-engine/build-huahua.ps1      # -Target linux|windows|all，-OutDir，-Version
```

## 运行约定

`core-engine`（`services/core-engine/cmd/core-engine/yingce_canvas_sidecar.go`）按需拉起本程序：
找 `HUAHUA_YINGCE_ENGINE_BIN` 或 `tools/yingce-engine/yingce-engine(.exe)`，在回环随机端口启动，
反代 `/yingce-canvas/api/*` → 引擎 `/api/*` 并注入 `X-Huahua-*` 单点登录头，健康检查 `/yingce-canvas/api/health`。

引擎在 `main` 之前做了三处目录兼容（`services/yingce-engine/cmd/server/huahua_env.go`）：

| 变量 | 兼容方式 |
| --- | --- |
| `CANVAS_OFFICIAL_PLUGIN_DIR` | 指定目录里没有 `*.yingce-plugin` 时（如 sidecar 传入的旧版 `plugins/yingce-core`），改用 `plugins/huahua-canvas-packages` 或程序旁的 `plugin-packages/` |
| `CANVAS_PI_RUNTIME_DIR` | 未设置时找程序旁的 `agent-runtime/pi/`，再找源码树的 `services/yingce-engine/agent-runtime/pi/` |
| `PATH`（Agent 用的 `node`） | PATH 里没有 `node` 时，把程序旁的 `node/`（安装包内置 Node）加到 PATH 最前 |

sidecar 模式（设置了 `HUAHUA_YINGCE_SSO_SECRET`）下，父进程 core-engine 退出后引擎自动退出
（`cmd/server/huahua_parent_watch*.go`，`HUAHUA_YINGCE_EXIT_WITH_PARENT=0` 可关闭）。

## 安装包布局建议（HC-05）

```text
tools/yingce-engine/
  yingce-engine.exe
  agent-runtime/pi/        # services/yingce-engine/agent-runtime/pi（含 npm ci 后的 node_modules）
  node/node.exe            # Node >= 22.19（Agent 运行时需要；系统已装 Node 时可省）
  plugin-packages/         # plugins/huahua-canvas-packages/*.yingce-plugin（不含 official-payment-*）
```

详见 `docs/huahua-canvas/reports/HC-02.md`。
