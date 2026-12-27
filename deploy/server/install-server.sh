#!/usr/bin/env bash
# =============================================================================
# 花花工具箱 6.0 · Linux 云服务器一键初始化与生产级部署验收脚本
# 用法：
#   chmod +x install-server.sh backup-server.sh
#   ./install-server.sh [--public-url https://studio.example.com] [--port 8080] [--canvas-db sqlite|postgres] [--init-env-only]
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "${SCRIPT_DIR}"

ENV_EXAMPLE="${SCRIPT_DIR}/.env.server.example"
ENV_FILE="${SCRIPT_DIR}/.env.server"
COMPOSE_FILE="${SCRIPT_DIR}/docker-compose.server.yml"

PUBLIC_URL_ARG=""
HTTP_PORT_ARG=""
CANVAS_DB_ARG=""
INIT_ENV_ONLY="0"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --public-url)
      PUBLIC_URL_ARG="${2:-}"
      shift 2
      ;;
    --port)
      HTTP_PORT_ARG="${2:-}"
      shift 2
      ;;
    --canvas-db)
      CANVAS_DB_ARG="${2:-}"
      if [[ "${CANVAS_DB_ARG}" != "sqlite" && "${CANVAS_DB_ARG}" != "postgres" ]]; then
        echo "❌ --canvas-db 只能是 sqlite 或 postgres" >&2
        exit 1
      fi
      shift 2
      ;;
    --init-env-only)
      INIT_ENV_ONLY="1"
      shift
      ;;
    -h|--help)
      echo "用法: ./install-server.sh [--public-url https://studio.example.com] [--port 8080] [--canvas-db sqlite|postgres] [--init-env-only]"
      exit 0
      ;;
    *)
      echo "❌ 未知参数: $1" >&2
      exit 1
      ;;
  esac
done

rand_hex_32() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  else
    od -An -N32 -tx1 /dev/urandom | tr -d ' \n'
  fi
}

rand_admin_pass() {
  if command -v openssl >/dev/null 2>&1; then
    echo "HH6_$(openssl rand -base64 18 | tr -dc 'A-Za-z0-9' | head -c 20)!"
  else
    echo "HH6_$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')!"
  fi
}

upsert_env() {
  local key="$1"
  local val="$2"
  local file="$3"
  if grep -qE "^${key}=" "${file}"; then
    local escaped
    escaped="$(printf '%s' "${val}" | sed -e 's/[\/&]/\\&/g')"
    sed -i "s/^${key}=.*/${key}=${escaped}/" "${file}"
  else
    printf '\n%s=%s\n' "${key}" "${val}" >> "${file}"
  fi
}

get_env_val() {
  local key="$1"
  local file="$2"
  grep -E "^${key}=" "${file}" | tail -n 1 | cut -d'=' -f2- | tr -d '\r' || true
}

echo "=== [1/5] 初始化并加固 .env.server 生产环境密钥配置 ==="
if [[ ! -f "${ENV_FILE}" ]]; then
  if [[ ! -f "${ENV_EXAMPLE}" ]]; then
    echo "❌ 缺少模板文件: ${ENV_EXAMPLE}" >&2
    exit 1
  fi
  cp "${ENV_EXAMPLE}" "${ENV_FILE}"
  sed -i 's/\r$//' "${ENV_FILE}"
  echo "✓ 已从 .env.server.example 创建 ${ENV_FILE}"
fi
sed -i 's/\r$//' "${ENV_FILE}" || true

chmod 600 "${ENV_FILE}" || true

if [[ -n "${PUBLIC_URL_ARG}" ]]; then
  upsert_env "HUAHUA_PUBLIC_URL" "${PUBLIC_URL_ARG%/}" "${ENV_FILE}"
fi
if [[ -n "${HTTP_PORT_ARG}" ]]; then
  upsert_env "HUAHUA_HTTP_PORT" "${HTTP_PORT_ARG}" "${ENV_FILE}"
fi

MASTER_KEY="$(get_env_val "HUAHUA_MASTER_KEY" "${ENV_FILE}")"
if [[ -z "${MASTER_KEY}" ]]; then
  MASTER_KEY="$(rand_hex_32)"
  upsert_env "HUAHUA_MASTER_KEY" "${MASTER_KEY}" "${ENV_FILE}"
  echo "✓ 已自动生成 256-bit AES-GCM 支付主密钥 (HUAHUA_MASTER_KEY)"
fi

JWT_SECRET="$(get_env_val "HUAHUA_JWT_SECRET" "${ENV_FILE}")"
if [[ -z "${JWT_SECRET}" ]]; then
  JWT_SECRET="$(rand_hex_32)"
  upsert_env "HUAHUA_JWT_SECRET" "${JWT_SECRET}" "${ENV_FILE}"
  echo "✓ 已自动生成 256-bit JWT 签名密钥 (HUAHUA_JWT_SECRET)"
fi

LEASE_PRIV="$(get_env_val "HUAHUA_LEASE_PRIVATE_KEY" "${ENV_FILE}")"
if [[ -z "${LEASE_PRIV}" ]]; then
  LEASE_PRIV="$(rand_hex_32)"
  upsert_env "HUAHUA_LEASE_PRIVATE_KEY" "${LEASE_PRIV}" "${ENV_FILE}"
  echo "✓ 已自动生成 OfflineLease Ed25519 离线租约签名种子 (HUAHUA_LEASE_PRIVATE_KEY)"
fi

# 花花画布数据库：默认 SQLite；选 postgres 后记在 .env.server，以后重跑不用再带参数
OLD_CANVAS_DB="$(get_env_val "HUAHUA_CANVAS_DB" "${ENV_FILE}")"
OLD_CANVAS_DB="${OLD_CANVAS_DB:-sqlite}"
CANVAS_DB="${CANVAS_DB_ARG:-${OLD_CANVAS_DB}}"
if [[ "${CANVAS_DB}" != "${OLD_CANVAS_DB}" ]]; then
  echo "⚠ 画布数据库由 ${OLD_CANVAS_DB} 改为 ${CANVAS_DB}：已有的画布、素材记录不会自动搬过去（原数据保留，改回即可恢复）"
fi
upsert_env "HUAHUA_CANVAS_DB" "${CANVAS_DB}" "${ENV_FILE}"
if [[ "${CANVAS_DB}" == "postgres" && -z "$(get_env_val "HUAHUA_CANVAS_DB_PASSWORD" "${ENV_FILE}")" ]]; then
  upsert_env "HUAHUA_CANVAS_DB_PASSWORD" "$(rand_hex_32)" "${ENV_FILE}"
  echo "✓ 已自动生成画布 PostgreSQL 密码 (HUAHUA_CANVAS_DB_PASSWORD)"
fi
COMPOSE_FILES=(-f "${COMPOSE_FILE}")
if [[ "${CANVAS_DB}" == "postgres" ]]; then
  COMPOSE_FILES+=(-f "${SCRIPT_DIR}/docker-compose.canvas-postgres.yml")
fi
# 站点自己的补充配置（例如镜像源、代理），存在就一起用
if [[ -f "${SCRIPT_DIR}/docker-compose.override.yml" ]]; then
  COMPOSE_FILES+=(-f "${SCRIPT_DIR}/docker-compose.override.yml")
fi

GENERATED_PASS_NOTICE=""
ADMIN_PASS="$(get_env_val "HUAHUA_ADMIN_PASSWORD" "${ENV_FILE}")"
if [[ -z "${ADMIN_PASS}" || "${ADMIN_PASS}" == "ChangeMe_Huahua6_StrongPass!" ]]; then
  ADMIN_PASS="$(rand_admin_pass)"
  upsert_env "HUAHUA_ADMIN_PASSWORD" "${ADMIN_PASS}" "${ENV_FILE}"
  GENERATED_PASS_NOTICE="${ADMIN_PASS}"
  echo "✓ 已将默认占位密码替换为随机强管理员密码"
fi

HTTP_PORT="$(get_env_val "HUAHUA_HTTP_PORT" "${ENV_FILE}")"
HTTP_PORT="${HTTP_PORT:-8080}"
PUBLIC_URL="$(get_env_val "HUAHUA_PUBLIC_URL" "${ENV_FILE}")"
ADMIN_USER="$(get_env_val "HUAHUA_ADMIN_USER" "${ENV_FILE}")"
ADMIN_USER="${ADMIN_USER:-admin}"

if [[ "${INIT_ENV_ONLY}" == "1" ]]; then
  echo "✅ --init-env-only 已完成密钥初始化：${ENV_FILE}"
  exit 0
fi

echo "=== [2/5] 检查 Docker 与 Docker Compose 运行环境 ==="
if ! command -v docker >/dev/null 2>&1; then
  echo "❌ 未检测到 docker，请先安装 Docker Engine (https://docs.docker.com/engine/install/)" >&2
  exit 1
fi

COMPOSE_CMD=()
if docker compose version >/dev/null 2>&1; then
  COMPOSE_CMD=(docker compose)
elif command -v docker-compose >/dev/null 2>&1; then
  COMPOSE_CMD=(docker-compose)
else
  echo "❌ 未检测到 docker compose 插件或 docker-compose 命令" >&2
  exit 1
fi

echo "=== [3/5] 构建生产镜像并拉起云端服务栈（画布数据库：${CANVAS_DB}） ==="
"${COMPOSE_CMD[@]}" --env-file "${ENV_FILE}" "${COMPOSE_FILES[@]}" up -d --build
# nginx.conf 是挂载进去的，内容变了 compose 不会重启它
"${COMPOSE_CMD[@]}" --env-file "${ENV_FILE}" "${COMPOSE_FILES[@]}" restart nginx

echo "=== [4/5] 轮询探针 http://127.0.0.1:${HTTP_PORT}/api/v1/health 验收服务状态 ==="
HEALTH_URL="http://127.0.0.1:${HTTP_PORT}/api/v1/health"
HEALTH_JSON=""
for attempt in $(seq 1 30); do
  if command -v curl >/dev/null 2>&1; then
    HEALTH_JSON="$(curl -fsS "${HEALTH_URL}" 2>/dev/null || true)"
  elif command -v wget >/dev/null 2>&1; then
    HEALTH_JSON="$(wget -qO- "${HEALTH_URL}" 2>/dev/null || true)"
  fi
  if [[ "${HEALTH_JSON}" == *'"ok":true'* && "${HEALTH_JSON}" == *'"mode":"server"'* ]]; then
    break
  fi
  sleep 2
done

if [[ "${HEALTH_JSON}" != *'"ok":true'* ]]; then
  echo "❌ 服务健康检查超时，请执行 '${COMPOSE_CMD[*]} --env-file ${ENV_FILE} ${COMPOSE_FILES[*]} logs' 排查日志" >&2
  exit 1
fi

CANVAS_URL="http://127.0.0.1:${HTTP_PORT}/api/v1/yingce/canvas-health"
echo "=== [5/5] 轮询探针 ${CANVAS_URL} 验收花花画布引擎 ==="
CANVAS_JSON=""
for attempt in $(seq 1 60); do
  # 未就绪时返回 503，也要拿到正文里的原因，所以不用 -f
  if command -v curl >/dev/null 2>&1; then
    CANVAS_JSON="$(curl -sS "${CANVAS_URL}" 2>/dev/null || true)"
  else
    CANVAS_JSON="$(wget -qO- "${CANVAS_URL}" 2>/dev/null || true)"
  fi
  if [[ "${CANVAS_JSON}" == *'"ok":true'* ]]; then
    break
  fi
  sleep 2
done
if [[ "${CANVAS_JSON}" != *'"ok":true'* ]]; then
  echo "❌ 花花画布引擎没有就绪：${CANVAS_JSON:-没有返回}" >&2
  echo "   请执行 '${COMPOSE_CMD[*]} --env-file ${ENV_FILE} ${COMPOSE_FILES[*]} logs huahua-server' 排查日志" >&2
  exit 1
fi
if [[ "${CANVAS_JSON}" != *'"agent":true'* ]]; then
  echo "❌ 画布引擎已就绪，但 Agent 运行时不可用：${CANVAS_JSON}" >&2
  exit 1
fi

echo ""
echo "✅ 花花工具箱 6.0 云端协作服务器部署验收成功！"
echo "---------------------------------------------------------------------"
echo "  本机网关探针 : ${HEALTH_URL}"
echo "  公网访问地址 : ${PUBLIC_URL}"
echo "  健康检查返回 : ${HEALTH_JSON}"
echo "  花花画布引擎 : ${CANVAS_JSON}"
echo "  管理员用户名 : ${ADMIN_USER}"
if [[ -n "${GENERATED_PASS_NOTICE}" ]]; then
  echo "  初始管理密码 : ${GENERATED_PASS_NOTICE}  (保存在 .env.server；只在账号首次创建时生效，请登录后修改)"
else
  echo "  管理员密码   : (账号已存在时以后台设置的为准；忘记时见 README「找回管理员密码」)"
fi
echo "  支付异步回调 : ${PUBLIC_URL}/api/v1/payment/notify/{wechat_native|alipay|epay|xunhupay|zhifufm}"
echo "---------------------------------------------------------------------"
