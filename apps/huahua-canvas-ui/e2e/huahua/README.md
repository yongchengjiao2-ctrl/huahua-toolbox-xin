# 花花画布走查脚本（第 3 批 HC-1x）

Playwright 脚本，针对**已经起好的整套环境**（core-engine 本机模式 + yingce-engine + 画布前端产物）逐项操作花花画布。
不进 `package.json`：用容器/本机全局安装的 `playwright` 即可；`bun test` 通过 `bunfig.toml` 的 `pathIgnorePatterns` 跳过本目录。

## 起环境（Linux）

```bash
OUT_DIR=/tmp/hc services/yingce-engine/build-huahua.sh linux
cp /tmp/hc/yingce-engine tools/yingce-engine/yingce-engine
(cd services/core-engine && CGO_ENABLED=0 go build -o /tmp/hc/core-engine ./cmd/core-engine)
(cd apps/huahua-canvas-ui && bun install --frozen-lockfile && npx vite build)
# web 目录：工具箱产物 + 刚构建的画布 dist（软链即可，不必提交产物）
mkdir -p /tmp/hc/web && for f in apps/workspace-web/*; do [ "$(basename $f)" = yingce-canvas ] || ln -sfn $PWD/$f /tmp/hc/web/; done
ln -sfn $PWD/apps/huahua-canvas-ui/dist /tmp/hc/web/yingce-canvas
HUAHUA_YINGCE_ENGINE_BIN=$PWD/tools/yingce-engine/yingce-engine /tmp/hc/core-engine --mode local \
  --addr 127.0.0.1:18790 --data-dir /tmp/hc/data --web-dir /tmp/hc/web --admin-dir $PWD/apps/webmaster-admin
```

测试账号（`huahua_e2e`、`huahua_e2e2`）不存在时脚本会用本机注册接口自动注册。

## 运行

```bash
cd apps/huahua-canvas-ui
NODE_PATH=$(npm root -g) SHOT_DIR=../../docs/huahua-canvas/reports/HC-10 \
  node $(npm root -g)/playwright/cli.js test -c e2e/huahua
```

- `BASE`：环境地址，默认 `http://127.0.0.1:18790`
- `SHOT_DIR`：设置后每一步截图落盘（文件名与报告功能清单编号一致）
- 进入画布的方式与 `EmbeddedYingceCanvasHost` 给 iframe 的地址相同（`/yingce-canvas/canvas?hh_token=…`）
