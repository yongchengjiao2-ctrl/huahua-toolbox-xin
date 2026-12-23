#!/usr/bin/env bash
# 花花剪辑 + 站长后台，本机一起启动（macOS / Linux / Git Bash）。
#   bash scripts/start-agent-edit.sh                 构建并启动，按 Ctrl+C 一起关闭
#   bash scripts/start-agent-edit.sh --skip-build    上次构建过，直接启动
#   加 --with-speech 提前装好本机语音识别（约 200 MB）；--with-english 再装英文增强（482 MB）
#   国内下载慢时先设 HUAHUA_SPEECH_MIRROR=自己的下载地址
# 数据和密码都放在 .local-data/agent-edit，不会动已安装的花花工具箱。
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATA="${HUAHUA_AGENT_DATA:-$ROOT/.local-data/agent-edit}"
ADMIN_PORT="${HUAHUA_ADMIN_PORT:-18661}"; CUT_PORT="${HUAHUA_CUT_PORT:-18688}"
BUILD=1; OPEN=1; SPEECH=0; ENGLISH=""
for a in "$@"; do
  case "$a" in
    --skip-build) BUILD=0 ;;
    --no-open) OPEN=0 ;;
    --with-speech) SPEECH=1 ;;
    --with-english) SPEECH=1; ENGLISH="--english" ;;
    -h|--help) sed -n '2,7p' "$0"; exit 0 ;;
    *) echo "不认识的参数：$a（可用：--skip-build、--no-open、--with-speech、--with-english）" >&2; exit 1 ;;
  esac
done
die() { echo; echo "没有启动：$1" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "没找到 $1。$2"; }

need ffmpeg "请先安装：macOS 用 brew install ffmpeg，Ubuntu 用 sudo apt install ffmpeg"
need ffprobe "它和 ffmpeg 一起安装"
need curl "请先安装 curl"
if [ "$BUILD" = 1 ]; then
  need go "请先安装 Go 1.25 或更新版本：https://go.dev/dl/"
  need npm "请先安装 Node.js 20 或更新版本：https://nodejs.org/"
  [ "$(node -p 'process.versions.node.split(".")[0]')" -ge 20 ] || die "Node.js 版本太旧，需要 20 或更新"
fi
for p in "$ADMIN_PORT" "$CUT_PORT"; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null; then die "端口 $p 已被占用。可能上次没有关：回到那个窗口按 Ctrl+C 再试"; fi
done

mkdir -p "$DATA/bin" "$DATA/server" "$DATA/cut"; chmod 700 "$DATA"
EXE=""; [ "${OS:-}" = "Windows_NT" ] && EXE=".exe"
if [ "$BUILD" = 1 ]; then
  echo "[1/3] 构建剪辑界面和后台界面（第一次要几分钟）"
  # 两个界面共用 packages/huahua-ui 的源码，它的依赖也要装
  (cd "$ROOT/packages/huahua-ui" && npm ci --no-audit --no-fund --loglevel=error)
  for ui in huahua-cut-ui webmaster-admin-ui; do
    (cd "$ROOT/apps/$ui" && npm ci --no-audit --no-fund --loglevel=error && npm run build >"$DATA/build-$ui.log" 2>&1) || die "界面 $ui 构建失败，原因见 $DATA/build-$ui.log"
  done
  echo "[2/3] 编译两个程序"
  (cd "$ROOT/services/core-engine" && go build -o "$DATA/bin/core-engine$EXE" ./cmd/core-engine && go build -o "$DATA/bin/cut-engine$EXE" ./cmd/cut-engine) || die "编译失败，原因见上面"
fi
[ -x "$DATA/bin/core-engine$EXE" ] && [ -f "$ROOT/apps/huahua-cut-ui/dist/index.html" ] || die "还没有构建过，请去掉 --skip-build 再运行"

if [ "$SPEECH" = 1 ]; then
  echo "安装本机语音识别（只下载一次，中断后再运行会接着下）"
  "$DATA/bin/cut-engine$EXE" speech install --data "$DATA/cut" $ENGLISH || echo "本机语音识别没有装好，不影响启动。之后可以在剪辑设置里下载，或导入离线包"
fi

# 第一次启动时生成密钥和管理员密码，之后一直用同一份
ENVF="$DATA/secrets.env"
rnd() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }
if [ ! -f "$ENVF" ]; then
  (umask 077; printf 'HUAHUA_MASTER_KEY=%s\nHUAHUA_ADMIN_USER=siteadmin\nHUAHUA_ADMIN_PASSWORD=Hh-%s\n' "$(rnd 32)" "$(rnd 6)" >"$ENVF")
fi
set -a; . "$ENVF"; set +a

echo "[3/3] 启动"
CORE=""; CUT=""
stop() { trap - EXIT INT TERM; [ -n "$CUT" ] && kill "$CUT" 2>/dev/null || true; [ -n "$CORE" ] && kill "$CORE" 2>/dev/null || true; wait 2>/dev/null || true; echo "已关闭"; }
trap stop EXIT; trap 'exit 0' INT TERM
cd "$ROOT"
HUAHUA_CUT_BILLING=1 "$DATA/bin/core-engine$EXE" --mode server --addr "127.0.0.1:$ADMIN_PORT" --data-dir "$DATA/server" \
  --web-dir apps/workspace-web --website-dir apps/website --admin-dir apps/webmaster-admin --plugins-dir plugins >>"$DATA/后台.log" 2>&1 &
CORE=$!
rm -f "$DATA/cut/engine.json"
HUAHUA_CUT_CLOUD_URL="http://127.0.0.1:$ADMIN_PORT" "$DATA/bin/cut-engine$EXE" --data "$DATA/cut" --addr "127.0.0.1:$CUT_PORT" --ui "$ROOT/apps/huahua-cut-ui/dist" >>"$DATA/剪辑.log" 2>&1 &
CUT=$!
for _ in $(seq 120); do
  kill -0 "$CORE" 2>/dev/null || die "后台没有启动成功，原因见 $DATA/后台.log"
  kill -0 "$CUT" 2>/dev/null || die "剪辑引擎没有启动成功，原因见 $DATA/剪辑.log"
  curl --noproxy '*' -sf -o /dev/null "http://127.0.0.1:$ADMIN_PORT/admin/" && [ -f "$DATA/cut/engine.json" ] && break
  sleep 0.5
done
[ -f "$DATA/cut/engine.json" ] || die "等了一分钟还没有就绪，原因见 $DATA/后台.log 和 $DATA/剪辑.log"
ADMIN_URL="http://127.0.0.1:$ADMIN_PORT/admin/"
CUT_URL="http://127.0.0.1:$CUT_PORT/?token=$(tr -d '\r\n' <"$DATA/cut/mcp-token")"
cat <<T

启动好了，这个窗口不要关。

  站长后台  $ADMIN_URL
  账号      $HUAHUA_ADMIN_USER
  初始密码  $HUAHUA_ADMIN_PASSWORD    （在后台改过密码的，以改过的为准）

  花花剪辑  $CUT_URL

剪辑端右上角头像登录，用同一个账号密码。
数据在 $DATA
要关闭：回到这个窗口按 Ctrl+C。
T
if [ "$OPEN" = 1 ]; then
  o=""; for c in open xdg-open explorer.exe; do command -v $c >/dev/null 2>&1 && { o=$c; break; }; done
  [ -n "$o" ] && { $o "$ADMIN_URL"; $o "$CUT_URL"; } >/dev/null 2>&1 || true
fi
while kill -0 "$CORE" 2>/dev/null && kill -0 "$CUT" 2>/dev/null; do sleep 1; done
die "有一个程序自己退出了，原因见 $DATA/后台.log 和 $DATA/剪辑.log"
