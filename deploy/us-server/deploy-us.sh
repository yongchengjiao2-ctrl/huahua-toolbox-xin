#!/usr/bin/env bash
# =============================================================================
# 花花工具箱 6.0 · 美国测试服务器一键建站部署脚本 (Ubuntu 22.04/24.04 & Debian 12)
# 功能：
#   1. 开启 Linux 内核 TCP BBR + fq 队列拥塞控制（显著改善大陆直连美服延迟与丢包）
#   2. 检查 Docker & Docker Compose v2 环境
#   3. 强制防弱密钥/默认密码校验，杜绝不安全配置上线
#   4. 放行 80/TCP、443/TCP、443/UDP(HTTP/3 QUIC) 防火墙端口
#   5. 一键拉起 PostgreSQL 16 + Core Engine + Caddy 自动 HTTPS
#   6. 自动探活验证 /api/v1/health 与 /portal 前台门户
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="${SCRIPT_DIR}/.env.us-server"
COMPOSE_FILE="${SCRIPT_DIR}/docker-compose.us-server.yml"

log()  { printf '\033[1;34m[HUAHUA-US]\033[0m %s\n' "$*"; }
ok()   { printf '\033[1;32m[   OK    ]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[  WARN   ]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[  ERROR  ]\033[0m %s\n' "$*" >&2; exit 1; }

# 1. Check Docker & Compose
command -v docker >/dev/null 2>&1 || die "未检测到 docker，请先安装 Docker Engine (https://get.docker.com)"
docker compose version >/dev/null 2>&1 || die "未检测到 docker compose v2 插件，请安装 docker-compose-plugin"

# 2. Enable TCP BBR for cross-Pacific latency & packet loss optimization
enable_bbr() {
  if [[ "$(id -u)" -ne 0 ]]; then
    warn "当前非 root 用户，跳过内核 TCP BBR 调优（建议用 sudo ./deploy-us.sh 运行以开启 BBR）"
    return
  fi
  local cur_cc
  cur_cc="$(sysctl -n net.ipv4.tcp_congestion_control 2>/dev/null || true)"
  if [[ "$cur_cc" == "bbr" ]]; then
    ok "Linux 内核 TCP BBR 已启用（跨境加速生效中）"
    return
  fi
  log "正在启用 Linux 内核 TCP BBR + fq 队列拥塞控制..."
  cat >/etc/sysctl.d/99-huahua-bbr.conf <<'EOF'
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
EOF
  sysctl --system >/dev/null 2>&1 || warn "应用 sysctl BBR 参数失败（部分 OpenVZ/LXC 容器限制修改内核参数）"
  ok "BBR 调优配置已写入 /etc/sysctl.d/99-huahua-bbr.conf"
}

# 3. Validate .env.us-server and reject weak/default secrets
validate_env() {
  if [[ ! -f "$ENV_FILE" ]]; then
    die "缺少环境变量文件 ${ENV_FILE}！请先执行：cp ${SCRIPT_DIR}/.env.us-server.example ${ENV_FILE} 并填入密钥。"
  fi
  # shellcheck disable=SC1090
  set -a; source "$ENV_FILE"; set +a

  local vars=("POSTGRES_PASSWORD" "HUAHUA_ADMIN_PASSWORD" "HUAHUA_MASTER_KEY" "HUAHUA_JWT_SECRET")
  for v in "${vars[@]}"; do
    local val="${!v:-}"
    if [[ -z "$val" || "$val" == CHANGE_ME* || "${#val}" -lt 12 ]]; then
      die "安全拦截：环境变量 ${v} 未设置、仍为占位符或长度小于 12 位！请用 openssl rand -hex 32 生成强密钥。"
    fi
  done
  if [[ -n "${HUAHUA_S2S_APP_SECRET:-}" ]]; then
    if [[ "${HUAHUA_S2S_APP_SECRET}" == CHANGE_ME* || "${#HUAHUA_S2S_APP_SECRET}" -lt 16 ]]; then
      die "安全拦截：环境变量 HUAHUA_S2S_APP_SECRET 命中占位符 CHANGE_ME* 或长度小于 16 位！请使用 openssl rand -hex 32 生成强密钥或留空禁用 S2S。"
    fi
  fi
  if [[ "${HUAHUA_SMS_DEV_ECHO:-false}" == "true" ]]; then
    warn "注意：当前开启了 HUAHUA_SMS_DEV_ECHO=true（仅适合测试期联调，正式运营前请务必设为 false！）"
  fi
  if [[ "${HUAHUA_WECHAT_DEV_MOCK:-false}" == "true" ]]; then
    warn "注意：当前开启了 HUAHUA_WECHAT_DEV_MOCK=true（仅适合无微信开放平台测试期，正式运营前请务必设为 false！）"
  fi
  ok "环境变量与高强度密钥校验通过"
}

# 4. Open firewall ports 80/tcp, 443/tcp, 443/udp (HTTP/3 QUIC)
configure_firewall() {
  if [[ "$(id -u)" -ne 0 ]]; then
    return
  fi
  if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "Status: active"; then
    log "检测到 UFW 防火墙已开启，放行 80/tcp, 443/tcp, 443/udp (HTTP/3)..."
    ufw allow 80/tcp >/dev/null || true
    ufw allow 443/tcp >/dev/null || true
    ufw allow 443/udp >/dev/null || true
    ok "UFW 端口规则已放行"
  fi
}

# 5. Build and launch stack
deploy_stack() {
  log "开始构建并启动 PostgreSQL 16 + Huahua Core Server + Caddy 2..."
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" up -d --build
  ok "Docker Compose 容器组已启动"
}

# 6. Health check verification (/api/v1/health & /portal)
verify_health() {
  log "正在等待核心服务就绪并验证 /api/v1/health 与 /portal..."
  local max_tries=30
  local i=1
  while [[ $i -le $max_tries ]]; do
    if docker exec huahua-us-core-server wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1; then
      ok "核心引擎健康检查通过 (/api/v1/health)"
      break
    fi
    sleep 2
    i=$((i + 1))
  done
  if [[ $i -gt $max_tries ]]; then
    docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" logs --tail=50 huahua-server
    die "核心引擎启动超时，请检查上方容器日志"
  fi

  log "正在等待花花画布引擎就绪 (/api/v1/yingce/canvas-health)..."
  local canvas=""
  for i in $(seq 1 60); do
    canvas="$(docker exec huahua-us-core-server wget -qO- http://127.0.0.1:8080/api/v1/yingce/canvas-health 2>/dev/null || true)"
    [[ "$canvas" == *'"ok":true'* ]] && break
    sleep 2
  done
  if [[ "$canvas" != *'"ok":true'* || "$canvas" != *'"agent":true'* ]]; then
    docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" logs --tail=50 huahua-server
    die "花花画布引擎或 Agent 没有就绪：${canvas:-没有返回}"
  fi
  ok "花花画布引擎检查通过"

  local portal_code
  portal_code="$(docker exec huahua-us-core-server wget -S -O /dev/null http://127.0.0.1:8080/portal 2>&1 | awk '/HTTP\//{code=$2} END{print code}')"
  if [[ "$portal_code" == "200" ]]; then
    ok "建站测试门户页面检查通过 (/portal -> HTTP 200)"
  else
    warn "/portal 返回状态码 ${portal_code:-unknown}（如尚未在 main.go 挂载 usportal.RegisterRoutes 请完成合入后重建镜像）"
  fi

  local pub_url="${HUAHUA_PUBLIC_URL:-https://${HUAHUA_DOMAIN:-localhost}}"
  echo ""
  ok "==================== 美服建站部署完成 ===================="
  echo "  前台门户测试页：${pub_url}/portal"
  echo "  后台管理骨架页：${pub_url}/portal/admin  (需先在前台用管理员账号登录)"
  echo "  云端工作台入口：${pub_url}/"
  echo "  服务健康检查：  ${pub_url}/api/v1/health"
  echo "  查看实时日志：  docker compose --env-file ${ENV_FILE} -f ${COMPOSE_FILE} logs -f"
  echo "=========================================================="
}

main() {
  enable_bbr
  validate_env
  configure_firewall
  deploy_stack
  verify_health
}

main "$@"
