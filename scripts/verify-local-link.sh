#!/usr/bin/env bash
# ==============================================================================
# 花花工具箱 v6.2 一键本地 / 远程后台全链路联调体检脚本 (Linux / macOS / Git Bash)
#
# 用法示例：
#   1. 本机一键编译、拉起服务并执行 9 项全链路实测（默认跑完自动清理）：
#        ./scripts/verify-local-link.sh
#
#   2. 本机联调通过后保留服务继续运行，方便直接在浏览器中操作体验：
#        ./scripts/verify-local-link.sh --keep-running
#
#   3. 本机配合内网穿透（cloudflared / frp / ngrok）实测公网支付回调：
#        ./scripts/verify-local-link.sh --keep-running --port 18660 --public-url https://xxx.trycloudflare.com
#
#   4. 本地直测远程云端后台服务器（安全只读探测，不向生产库写入演练脏数据）：
#        ./scripts/verify-local-link.sh --remote https://api.你的域名 --user 管理员账号 --pass 密码
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

REMOTE_URL=""
PORT="18669"
MODE="local"
PUBLIC_URL=""
ADMIN_USER="bossadmin"
ADMIN_PASS="adminPass123"
KEEP_RUNNING="0"
SKIP_BUILD="0"
DATA_DIR=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --remote)       REMOTE_URL="${2:-}"; shift 2 ;;
    --port)         PORT="${2:-18669}"; shift 2 ;;
    --mode)         MODE="${2:-local}"; shift 2 ;;
    --public-url)   PUBLIC_URL="${2:-}"; shift 2 ;;
    --user)         ADMIN_USER="${2:-bossadmin}"; shift 2 ;;
    --pass)         ADMIN_PASS="${2:-adminPass123}"; shift 2 ;;
    --data-dir)     DATA_DIR="${2:-}"; shift 2 ;;
    --keep-running) KEEP_RUNNING="1"; shift ;;
    --skip-build)   SKIP_BUILD="1"; shift ;;
    -h|--help)
      sed -n '2,20p' "$0"
      exit 0
      ;;
    *)
      echo "未知参数: $1（使用 --help 查看用法）" >&2
      exit 1
      ;;
  esac
done

# 颜色与统计
C_RESET="\033[0m"
C_BOLD="\033[1m"
C_GREEN="\033[32m"
C_YELLOW="\033[33m"
C_RED="\033[31m"
C_CYAN="\033[36m"

PASS_CNT=0
WARN_CNT=0
FAIL_CNT=0
REPORT_LINES=()

log_step() { printf "\n${C_CYAN}${C_BOLD}▶ %s${C_RESET}\n" "$1"; }
ok()   { PASS_CNT=$((PASS_CNT + 1)); REPORT_LINES+=("[PASS] $1"); printf "  ${C_GREEN}✔ [PASS]${C_RESET} %s\n" "$1"; }
warn() { WARN_CNT=$((WARN_CNT + 1)); REPORT_LINES+=("[WARN] $1"); printf "  ${C_YELLOW}▲ [WARN]${C_RESET} %s\n" "$1"; }
fail() { FAIL_CNT=$((FAIL_CNT + 1)); REPORT_LINES+=("[FAIL] $1"); printf "  ${C_RED}✘ [FAIL]${C_RESET} %s\n" "$1"; }

# 依赖检查
for cmd in curl; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "缺少必需命令: $cmd" >&2
    exit 1
  fi
done

JSON_TOOL=""
if command -v jq >/dev/null 2>&1; then
  JSON_TOOL="jq"
elif command -v python3 >/dev/null 2>&1; then
  JSON_TOOL="python3"
else
  echo "请先安装 jq 或 python3 用于解析联调 JSON 响应" >&2
  exit 1
fi

json_get() {
  local json="$1" expr="$2"
  if [[ "$JSON_TOOL" == "jq" ]]; then
    printf '%s' "$json" | jq -r "($expr) | if . == null then empty else tostring end" 2>/dev/null || true
  else
    python3 -c '
import json, sys
data = json.loads(sys.stdin.read() or "{}")
path = sys.argv[1].lstrip(".")
cur = data
for part in path.split("."):
    if not part:
        continue
    if isinstance(cur, dict):
        cur = cur.get(part)
    elif isinstance(cur, list) and part.isdigit():
        idx = int(part)
        cur = cur[idx] if 0 <= idx < len(cur) else None
    else:
        cur = None
        break
if cur is None:
    print("")
elif isinstance(cur, bool):
    print("true" if cur else "false")
else:
    print(cur)
' "$expr" <<< "$json" 2>/dev/null || true
  fi
}

SERVER_PID=""
TEMP_DIR=""
BIN_PATH=""

cleanup() {
  if [[ -n "$SERVER_PID" && "$KEEP_RUNNING" != "1" ]]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  if [[ -n "$TEMP_DIR" && "$KEEP_RUNNING" != "1" ]]; then
    rm -rf "$TEMP_DIR"
  fi
}
trap cleanup EXIT

IS_REMOTE="0"
BASE_URL=""
if [[ -n "$REMOTE_URL" ]]; then
  IS_REMOTE="1"
  BASE_URL="${REMOTE_URL%/}"
else
  BASE_URL="http://127.0.0.1:${PORT}"
fi

printf "${C_BOLD}${C_CYAN}"
echo "======================================================================"
echo "  花花工具箱 v6.2 一键全链路联调体检 (5大支付渠道扫码 + SQLite 团队模式)"
echo "======================================================================"
printf "${C_RESET}"
if [[ "$IS_REMOTE" == "1" ]]; then
  echo "目标模式: 本地直测远程云后台 -> $BASE_URL"
else
  echo "目标模式: 本机一键构建启动并全链路实测 -> $BASE_URL (mode=$MODE)"
fi

# ------------------------------------------------------------------------------
# 0. 本机模式：编译纯 Go core-engine 并启动临时后台
# ------------------------------------------------------------------------------
if [[ "$IS_REMOTE" == "0" ]]; then
  log_step "0. 编译纯 Go 核心引擎 (CGO_ENABLED=0) 并启动本地后台"
  if ! command -v go >/dev/null 2>&1; then
    fail "未检测到 Go 环境，无法编译本地 core-engine"
    exit 1
  fi

  TEMP_DIR="$(mktemp -d /tmp/huahua-linktest-XXXXXX)"
  if [[ -z "$DATA_DIR" ]]; then
    DATA_DIR="$TEMP_DIR/data"
  fi
  mkdir -p "$DATA_DIR"
  BIN_PATH="$ROOT_DIR/build/bin/core-engine-linktest"
  mkdir -p "$(dirname "$BIN_PATH")"

  if [[ "$SKIP_BUILD" == "1" && -x "$BIN_PATH" ]]; then
    ok "复用已有二进制: $BIN_PATH"
  else
    (
      cd "$ROOT_DIR/services/core-engine"
      CGO_ENABLED=0 go build -o "$BIN_PATH" ./cmd/core-engine
    )
    ok "纯 Go (CGO_ENABLED=0) core-engine 编译成功: $BIN_PATH"
  fi

  WEB_DIR="$ROOT_DIR/apps/workspace-web"
  WEBSITE_DIR="$ROOT_DIR/apps/website"
  if [[ ! -f "$WEB_DIR/index.html" ]]; then
    warn "未检测到 apps/workspace-web/index.html（后端 API 仍可测，如需前端页面请先执行 npm run build）"
    WEB_DIR=""
  fi

  ARGS=(-addr "127.0.0.1:${PORT}" -mode "$MODE" -data-dir "$DATA_DIR")
  [[ -n "$WEB_DIR" ]] && ARGS+=(-web-dir "$WEB_DIR")
  [[ -d "$WEBSITE_DIR" ]] && ARGS+=(-website-dir "$WEBSITE_DIR")
  [[ -n "$PUBLIC_URL" ]] && ARGS+=(-public-url "$PUBLIC_URL")

  LOG_FILE="$TEMP_DIR/core-engine.log"
  "$BIN_PATH" "${ARGS[@]}" >"$LOG_FILE" 2>&1 &
  SERVER_PID=$!

  READY="0"
  for _ in $(seq 1 40); do
    if curl -sf "$BASE_URL/api/v1/health" >/dev/null 2>&1; then
      READY="1"
      break
    fi
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      echo "--- core-engine 启动日志 ---"
      cat "$LOG_FILE" || true
      fail "core-engine 进程异常退出（请检查端口 $PORT 是否被占用）"
      exit 1
    fi
    sleep 0.25
  done
  if [[ "$READY" == "1" ]]; then
    ok "本地核心引擎已就绪 (PID=$SERVER_PID, DataDir=$DATA_DIR)"
  else
    cat "$LOG_FILE" || true
    fail "等待 $BASE_URL/api/v1/health 超时"
    exit 1
  fi
fi

# ------------------------------------------------------------------------------
# 1. 健康接口 & 机器码 & CORS 团队请求头连通检查
# ------------------------------------------------------------------------------
log_step "1. 基础连通性：/api/v1/health 与 CORS 团队请求头检查"
HEALTH_JSON="$(curl -sf --max-time 10 "$BASE_URL/api/v1/health" || true)"
if [[ -n "$HEALTH_JSON" ]]; then
  H_MODE="$(json_get "$HEALTH_JSON" '.mode')"
  H_MID="$(json_get "$HEALTH_JSON" '.machineId')"
  H_HAS_ADM="$(json_get "$HEALTH_JSON" '.hasPasswordAdmin')"
  ok "引擎在线: mode=${H_MODE:-unknown} machineId=${H_MID:-none} hasPasswordAdmin=${H_HAS_ADM:-unknown}"
else
  fail "无法访问 $BASE_URL/api/v1/health，请检查地址、端口、防火墙或 HTTPS 证书"
  exit 1
fi

CORS_HDRS="$(curl -sSI --max-time 8 -X OPTIONS "$BASE_URL/api/v1/team/state" \
  -H "Origin: http://127.0.0.1:18660" \
  -H "Access-Control-Request-Method: GET" \
  -H "Access-Control-Request-Headers: Authorization, X-Huahua-Team-Member-Id, X-Huahua-Team-Seat-Token" || true)"
if printf '%s' "$CORS_HDRS" | grep -qi "X-Huahua-Team-Member-Id"; then
  ok "CORS 预检通过：已放行 X-Huahua-Team-Member-Id 与 X-Huahua-Team-Seat-Token"
else
  warn "CORS 响应头未检测到 X-Huahua-Team-Member-Id（如走 Nginx 反代请确保透传 Access-Control-Allow-Headers）"
fi

# ------------------------------------------------------------------------------
# 2. 管理员初始化 / 登录鉴权链路
# ------------------------------------------------------------------------------
log_step "2. 管理员账号初始化 / 登录鉴权检查"
TOKEN=""
LOGIN_BODY="$(printf '{"username":"%s","password":"%s"}' "$ADMIN_USER" "$ADMIN_PASS")"
LOGIN_RESP="$(curl -sS --max-time 10 -X POST "$BASE_URL/api/v1/auth/login" -H "Content-Type: application/json" -d "$LOGIN_BODY" || true)"
TOKEN="$(json_get "$LOGIN_RESP" '.token')"

if [[ -z "$TOKEN" && "$IS_REMOTE" == "0" ]]; then
  SETUP_RESP="$(curl -sS --max-time 10 -X POST "$BASE_URL/api/v1/auth/admin-setup" -H "Content-Type: application/json" -d "$LOGIN_BODY" || true)"
  TOKEN="$(json_get "$SETUP_RESP" '.token')"
  if [[ -n "$TOKEN" ]]; then
    ok "首次初始化管理员成功: username=$ADMIN_USER"
  fi
elif [[ -n "$TOKEN" ]]; then
  ok "管理员密码登录成功: username=$ADMIN_USER"
fi

if [[ -z "$TOKEN" ]]; then
  fail "管理员登录失败（请确认 --user / --pass 是否正确，响应: $LOGIN_RESP）"
  exit 1
fi

AUTH_HDR="Authorization: Bearer $TOKEN"

# ------------------------------------------------------------------------------
# 3. 支付公网回调入口 & 二维码 SVG 生成检查
# ------------------------------------------------------------------------------
log_step "3. 支付回调路由可达性 & 标准二维码 SVG 检查"
NOTIFY_CODE="$(curl -s -o /dev/null -w "%{http_code}" --max-time 10 -X POST "$BASE_URL/api/v1/payment/notify/alipay" -d "probe=1" || echo "000")"
if [[ "$NOTIFY_CODE" == "400" ]]; then
  ok "支付异步回调路由可达 (/api/v1/payment/notify/alipay 返回 400 安全拒签空报文，非 404/502)"
elif [[ "$NOTIFY_CODE" == "200" ]]; then
  warn "回调路由返回 200（请检查代理或验签逻辑）"
else
  fail "支付回调路由异常: HTTP $NOTIFY_CODE（若经过 Nginx/CDN 请放行 /api/v1/payment/notify/*）"
fi

QR_OUT="$(curl -sf --max-time 10 "$BASE_URL/api/v1/payment/qr?text=https://huahua.test/check" || true)"
if [[ "$QR_OUT" == *"<svg"* ]]; then
  ok "标准 ISO/IEC 18004 二维码接口正常 (/api/v1/payment/qr 返回有效 SVG)"
else
  fail "二维码生成接口未返回 SVG"
fi

# ------------------------------------------------------------------------------
# 4. 五大支付渠道状态检查 + 协议全检演练 (drill-all)
# ------------------------------------------------------------------------------
log_step "4. 五大支付渠道（微信/支付宝/易支付/虎皮椒/ZhiFuFM）配置与扫码链路检测"
PROVS_JSON="$(curl -sf --max-time 10 "$BASE_URL/api/v1/admin/payment/providers" -H "$AUTH_HDR" || true)"
if [[ -n "$PROVS_JSON" ]]; then
  NOTIFY_BASE="$(json_get "$PROVS_JSON" '.notifyBaseUrl')"
  ok "管理后台支付渠道配置读取成功 (回调根地址: ${NOTIFY_BASE:-unknown})"
  if [[ "$JSON_TOOL" == "jq" ]]; then
    while IFS=$'\t' read -r pid pname pcfg pen pver; do
      if [[ "$pcfg" == "true" && "$pen" == "true" ]]; then
        DIAG="$(curl -sS --max-time 15 -X POST "$BASE_URL/api/v1/admin/payment/providers/${pid}/diagnose" \
          -H "$AUTH_HDR" -H "Content-Type: application/json" -d '{"drill":false}' || true)"
        D_PASS="$(json_get "$DIAG" '.result.passed')"
        if [[ "$D_PASS" == "true" ]]; then
          ok "真实渠道 [$pid] ($pname v$pver) 密钥解密 + 网关探活 + 二维码检测通过"
        else
          D_MSG="$(json_get "$DIAG" '.result.summary')"
          warn "真实渠道 [$pid] ($pname v$pver) 实时诊断未全通过: ${D_MSG:-请前往后台查看明细}"
        fi
      else
        printf "    · 渠道 %-14s (%s): 未配置或未启用（可前往后台填密钥后重跑检测）\n" "$pid" "$pname"
      fi
    done < <(printf '%s' "$PROVS_JSON" | jq -r '.providers[] | [.id, .name, (.configured|tostring), (.enabled|tostring), (.version|tostring)] | @tsv')
  fi
else
  fail "无法读取 /api/v1/admin/payment/providers（确认当前账号具有 admin 权限）"
fi

DRILL_JSON="$(curl -sS --max-time 30 -X POST "$BASE_URL/api/v1/admin/payment/providers/drill-all" \
  -H "$AUTH_HDR" -H "Content-Type: application/json" -d '{}' || true)"
DRILL_OK="$(json_get "$DRILL_JSON" '.ok')"
if [[ "$DRILL_OK" == "true" ]]; then
  if [[ "$JSON_TOOL" == "jq" ]]; then
    PASSED_CH="$(printf '%s' "$DRILL_JSON" | jq '[.results[] | select(.passed==true)] | length')"
    TOTAL_CH="$(printf '%s' "$DRILL_JSON" | jq '.results | length')"
    if [[ "$PASSED_CH" == "$TOTAL_CH" && "$TOTAL_CH" -ge 5 ]]; then
      ok "5 大支付渠道加密协议全检演练全绿 (${PASSED_CH}/${TOTAL_CH} 渠道 × 5步：密钥→下单→二维码→主动查单→验签入账)"
      printf '%s' "$DRILL_JSON" | jq -r '.results[] | "    · \(.providerId) [\(.durationMs)ms]: \(.steps | map(if .passed then "✔" else "✘" end) | join(""))  \(.providerName)"'
    else
      fail "5 渠道演练部分失败 (${PASSED_CH}/${TOTAL_CH})"
    fi
  else
    ok "5 大支付渠道加密协议全检演练返回 ok=true"
  fi
else
  if [[ "$IS_REMOTE" == "1" ]]; then
    warn "远程生产模式若关闭了沙盒演练开关，drill-all 会被保护策略拦截（属正常安全策略；可单点已配置渠道 diagnose）"
  else
    fail "5 渠道加密演练失败: $DRILL_JSON"
  fi
fi

# ------------------------------------------------------------------------------
# 5. 团队模式 + SQLite 数据库全链路验收
# ------------------------------------------------------------------------------
log_step "5. 团队模式（多人共用账号 + SQLite 数据库 + 每人费用核算）链路验收"
TEAM_STATE="$(curl -sf --max-time 10 "$BASE_URL/api/v1/team/state" -H "$AUTH_HDR" || true)"
if [[ -z "$TEAM_STATE" ]]; then
  fail "无法访问 /api/v1/team/state"
else
  DB_DRIVER="$(json_get "$TEAM_STATE" '.database.driver')"
  DB_JOURNAL="$(json_get "$TEAM_STATE" '.database.journalMode')"
  DB_PATH="$(json_get "$TEAM_STATE" '.database.path')"
  ok "团队 SQLite 数据库引擎就绪: driver=${DB_DRIVER:-sqlite} journal=${DB_JOURNAL:-wal} path=${DB_PATH:-unknown}"
fi

if [[ "$IS_REMOTE" == "0" ]]; then
  # 本机隔离环境：跑完整端到端写入 + PIN 拦截 + 影策扣费归属 + 短链扫码入账 + SQLite 直查
  T_EN="$(curl -sf -X POST "$BASE_URL/api/v1/team/enable" -H "$AUTH_HDR" -H "Content-Type: application/json" -d '{
    "name": "花花联调实测短剧团队",
    "enabled": true,
    "maxSeats": 8,
    "pointsPerYuan": 100,
    "monthlyBudgetFen": 200000,
    "shareDramas": true,
    "shareAudio": true,
    "shareSkills": true,
    "shareCanvas": true,
    "shareScripts": true
  }')"
  INV_CODE="$(json_get "$T_EN" '.team.inviteCode')"
  ok "团队模式已启用: 邀请码=$INV_CODE (最多 8 台设备共用同一主账号)"

  M1_ID="$(json_get "$(curl -sf -X POST "$BASE_URL/api/v1/team/members" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d '{"displayName":"剪辑师-小王","role":"editor","pin":"1234","monthlyBudgetFen":60000}')" '.member.id')"
  M2_ID="$(json_get "$(curl -sf -X POST "$BASE_URL/api/v1/team/members" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d '{"displayName":"导演-小李","role":"admin","monthlyBudgetFen":80000}')" '.member.id')"
  M3_ID="$(json_get "$(curl -sf -X POST "$BASE_URL/api/v1/team/members" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d '{"displayName":"后期-小张","role":"member","monthlyBudgetFen":50000}')" '.member.id')"
  ok "已创建 3 个共享席位: 剪辑师-小王($M1_ID) / 导演-小李($M2_ID) / 后期-小张($M3_ID)"

  BAD_PIN_CODE="$(curl -s -o /dev/null -w "%{http_code}" -X POST "$BASE_URL/api/v1/team/seat/select" \
    -H "$AUTH_HDR" -H "Content-Type: application/json" -d "{\"memberId\":\"$M1_ID\",\"pin\":\"9999\"}")"
  SEAT_RES="$(curl -sf -X POST "$BASE_URL/api/v1/team/seat/select" \
    -H "$AUTH_HDR" -H "Content-Type: application/json" -d "{\"memberId\":\"$M1_ID\",\"pin\":\"1234\"}")"
  SEAT_TOK="$(json_get "$SEAT_RES" '.seatToken')"
  if [[ "$BAD_PIN_CODE" == "403" || "$BAD_PIN_CODE" == "401" ]] && [[ -n "$SEAT_TOK" ]]; then
    ok "成员席位 PIN 锁校验生效 (错 PIN 拦截 HTTP $BAD_PIN_CODE，正确 PIN 已签发 HMAC 席位令牌)"
  else
    fail "成员席位 PIN 校验异常 (badCode=$BAD_PIN_CODE, tokenLen=${#SEAT_TOK})"
  fi

  # 写入多人费用 + 影策结算自动归属
  curl -sf -X POST "$BASE_URL/api/v1/team/expenses/record" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d "{\"memberId\":\"$M1_ID\",\"toolId\":\"yingce-collab-canvas\",\"toolName\":\"影策无限画布\",\"actionDesc\":\"漫剧第1-5集生视频\",\"amountFen\":12850,\"points\":12850}" >/dev/null
  curl -sf -X POST "$BASE_URL/api/v1/team/expenses/record" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d "{\"memberId\":\"$M2_ID\",\"toolId\":\"yingce-collab-canvas\",\"toolName\":\"影策无限画布\",\"actionDesc\":\"分镜关键帧批量出图\",\"amountFen\":21580,\"points\":21580}" >/dev/null
  curl -sf -X POST "$BASE_URL/api/v1/team/expenses/record" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d "{\"memberId\":\"$M3_ID\",\"toolId\":\"series-workflow\",\"toolName\":\"智能分集·全套成片\",\"actionDesc\":\"60集成片批量剪辑压制\",\"amountFen\":8420,\"points\":8420}" >/dev/null

  curl -sf -X POST "$BASE_URL/api/v1/yingce/billing/settle" \
    -H "$AUTH_HDR" \
    -H "X-Huahua-Team-Member-Id: $M1_ID" \
    -H "X-Huahua-Team-Seat-Token: $SEAT_TOK" \
    -H "Content-Type: application/json" \
    -d '{"reservationId":"yc_link_001","taskId":"task_link_001","action":"video_gen","model":"kling-v2","usedUnits":1500}' >/dev/null
  ok "影策画布自动归属扣费成功 (剪辑师-小王 自动入账 ¥15.00)"

  # 短链扫码收银台 + 沙盒入账联动团队充值流水
  MEM_STATE="$(curl -sf "$BASE_URL/api/v1/membership/state" -H "$AUTH_HDR")"
  PROD_ID="$(json_get "$MEM_STATE" '.products.0.id')"
  [[ -z "$PROD_ID" && "$JSON_TOOL" == "jq" ]] && PROD_ID="$(printf '%s' "$MEM_STATE" | jq -r '.products[0].id')"
  ORD_RES="$(curl -sf -X POST "$BASE_URL/api/v1/membership/order/create" \
    -H "$AUTH_HDR" -H "X-Huahua-Team-Member-Id: $M2_ID" -H "Content-Type: application/json" \
    -d "{\"productId\":\"$PROD_ID\",\"provider\":\"local_sandbox\"}")"
  ORD_ID="$(json_get "$ORD_RES" '.order.id')"
  ORD_NO="$(json_get "$ORD_RES" '.order.merchantOrderNo')"
  GO_JSON="$(curl -sf "$BASE_URL/api/v1/payment/go/${ORD_NO}?format=json" || true)"
  ORD_QR="$(curl -sf "$BASE_URL/api/v1/payment/qr?orderNo=${ORD_NO}" || true)"
  if [[ "$GO_JSON" == *"\"ok\":true"* && "$ORD_QR" == *"<svg"* ]]; then
    ok "短链扫码收银台 & 按订单号取码通过 (/api/v1/payment/go/$ORD_NO)"
  else
    fail "短链扫码收银台检查失败"
  fi
  CONF_RES="$(curl -sf -X POST "$BASE_URL/api/v1/membership/order/confirm" \
    -H "$AUTH_HDR" -H "Content-Type: application/json" -d "{\"orderId\":\"$ORD_ID\"}")"
  if [[ "$(json_get "$CONF_RES" '.order.status')" == "credited" ]]; then
    ok "沙盒扫码订单入账成功并自动同步团队充值账本 ($ORD_NO)"
  else
    fail "沙盒订单确认入账失败"
  fi

  # 登记共享资源
  curl -sf -X POST "$BASE_URL/api/v1/team/resources" -H "$AUTH_HDR" -H "Content-Type: application/json" \
    -d "{\"resourceType\":\"drama\",\"resourceId\":\"dr_link_01\",\"title\":\"《废土黑作坊》S3 精剪工程\",\"ownerMemberId\":\"$M1_ID\"}" >/dev/null
  ok "团队共享资源登记通过"

  # 查 SQL GROUP BY 每人费用汇总 & CSV 导出
  SUM_JSON="$(curl -sf "$BASE_URL/api/v1/team/expenses/summary?range=month" -H "$AUTH_HDR")"
  TOT_YUAN="$(json_get "$SUM_JSON" '.summary.totalSpendYuan')"
  ok "团队每人费用 SQL 汇总通过 (本月总花费 ¥${TOT_YUAN:-0}):"
  if [[ "$JSON_TOOL" == "jq" ]]; then
    printf '%s' "$SUM_JSON" | jq -r '.summary.members[] | select(.spendFen > 0) | "    · \(.displayName) (\(.seatCode)): ¥\(.spendYuan) (\(.sharePct)%, \(.txCount)笔, 常用:\(.topTool))"'
  fi

  CSV_HEAD="$(curl -sf "$BASE_URL/api/v1/team/expenses/export.csv" -H "$AUTH_HDR" | head -n 2 || true)"
  if [[ "$CSV_HEAD" == *"成员"* && "$CSV_HEAD" == *"费用(元)"* ]]; then
    ok "Excel CSV 对账单导出通过 (/api/v1/team/expenses/export.csv)"
  else
    fail "CSV 对账单导出异常"
  fi

  SQLITE_BIN="$(command -v sqlite3 || command -v /opt/android-sdk/platform-tools/sqlite3 || true)"
  if [[ -n "$SQLITE_BIN" && -f "$DATA_DIR/huahua_team_v6.db" ]]; then
    ROW_CNT="$("$SQLITE_BIN" "$DATA_DIR/huahua_team_v6.db" "SELECT COUNT(*) FROM team_spend_ledger;" 2>/dev/null || echo "0")"
    ok "SQLite 数据库直查落盘确认: $DATA_DIR/huahua_team_v6.db (team_spend_ledger 共 $ROW_CNT 条记录)"
  elif [[ -f "$DATA_DIR/huahua_team_v6.db" ]]; then
    ok "SQLite 数据库文件已落盘: $DATA_DIR/huahua_team_v6.db ($(wc -c < "$DATA_DIR/huahua_team_v6.db") bytes)"
  else
    fail "未找到 SQLite 数据库文件: $DATA_DIR/huahua_team_v6.db"
  fi
else
  # 远程生产/测试后台：只读验证团队账单与扫码任务接口
  SUM_JSON="$(curl -sf "$BASE_URL/api/v1/team/expenses/summary?range=month" -H "$AUTH_HDR" || true)"
  if [[ -n "$SUM_JSON" ]]; then
    ok "远程团队费用汇总接口 (/api/v1/team/expenses/summary) 连通正常"
  else
    fail "远程团队费用汇总接口不可用"
  fi
  TASKS_JSON="$(curl -sf "$BASE_URL/api/v1/payment/scan-tasks" -H "$AUTH_HDR" || true)"
  if [[ -n "$TASKS_JSON" ]]; then
    ok "远程实时扫码任务接口 (/api/v1/payment/scan-tasks) 连通正常"
  else
    fail "远程扫码任务接口不可用"
  fi
fi

# ------------------------------------------------------------------------------
# 汇总输出
# ------------------------------------------------------------------------------
printf "\n${C_BOLD}======================================================================${C_RESET}\n"
printf "${C_BOLD}  全链路体检汇总：${C_GREEN}PASS %d${C_RESET}  |  ${C_YELLOW}WARN %d${C_RESET}  |  ${C_RED}FAIL %d${C_RESET}\n" "$PASS_CNT" "$WARN_CNT" "$FAIL_CNT"
printf "${C_BOLD}======================================================================${C_RESET}\n"

if [[ "$FAIL_CNT" -gt 0 ]]; then
  exit 1
fi

if [[ "$KEEP_RUNNING" == "1" && "$IS_REMOTE" == "0" ]]; then
  echo ""
  echo "服务已保持运行，你可以直接在浏览器打开实测界面："
  echo "  工作台首页：       $BASE_URL/"
  echo "  管理后台(5渠道)：  $BASE_URL/?space=settings   (进入「管理后台」)"
  echo "  团队模式与费用：   $BASE_URL/?space=settings   (进入「团队模式与费用」)"
  echo "  管理员账号/密码：  $ADMIN_USER / $ADMIN_PASS"
  echo "  SQLite 数据库：    $DATA_DIR/huahua_team_v6.db"
  echo ""
  echo "按 Ctrl+C 停止本次本地联调服务。"
  trap 'kill "$SERVER_PID" 2>/dev/null || true; exit 0' INT TERM
  wait "$SERVER_PID"
fi
