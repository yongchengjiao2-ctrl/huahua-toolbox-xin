#!/usr/bin/env bash
# =============================================================================
# 花花工具箱 6.0 · AWS CloudShell 3 分钟一键建站脚本 (us-east-2 · Lightsail)
#
# 适用场景：
#   打开 AWS 控制台 (us-east-2 俄亥俄州) 右上角 CloudShell，上传或粘贴本脚本执行，
#   全自动完成：
#     1. 校验 AWS 身份与 us-east-2 区域权限
#     2. 幂等创建 S3 安装包存储桶 (huahua-releases-<accountId>-us-east-2)
#        - 默认 AES-256 加密 + 版本控制 + 仅放行 /releases/* 只读下载（禁止列桶）
#     3. 幂等创建 Lightsail Ubuntu 24.04/22.04 实例（默认 small_3_0 $12/月，可选 micro_3_0 $7/月）
#     4. 通过 user-data 自动在实例内完成：
#        - 开启 2GB Swap（防小内存构建 OOM）+ TCP BBR 拥塞加速（优化大陆直连美东）
#        - 安装 Docker + Docker Compose v2
#        - 现地生成高强度随机 POSTGRES_PASSWORD / JWT_SECRET / MASTER_KEY / S2S_APP_SECRET / 一次性管理员密码
#        - 拉起 PostgreSQL 16 + huahua-server + Caddy（有域名自动 HTTPS+HTTP/3，无域名先走公网 IP HTTP）
#     5. 幂等申请并绑定固定公网静态 IP（allocate-static-ip + attach-static-ip）
#     6. 放行 Lightsail 防火墙端口：22/tcp、80/tcp、443/tcp、443/udp (HTTP/3 QUIC)
#     7. 输出官网 URL、后台 URL、安装包上传命令与一次性管理员密码安全读取指引
#
# 快速用法示例：
#   # 1) 无域名极速测试上线（默认 small_3_0 2GB/2vCPU，约 $12/月）
#   bash cloudshell-oneshot-lightsail.sh
#
#   # 2) 低成本 1GB 规格 ($7/月) + 绑定免备案域名自动 HTTPS + 指定预构建镜像
#   bash cloudshell-oneshot-lightsail.sh \
#     --bundle micro_3_0 \
#     --domain studio.yourdomain.com \
#     --acme-email ops@yourdomain.com \
#     --image ghcr.io/your-org/huahua-core-server:6.0.0
#
#   # 3) 从 Git 仓库自动拉取源码并在云端直接构建全栈（含 001+002 融合库自动迁移）
#   bash cloudshell-oneshot-lightsail.sh \
#     --domain studio.yourdomain.com \
#     --acme-email ops@yourdomain.com \
#     --repo-url https://github.com/your-org/huahua-toolbox.git
# =============================================================================
set -euo pipefail
umask 077

# ----------------------------- 默认参数（支持环境变量或命令行覆盖） -----------------------------
AWS_REGION="${AWS_REGION:-us-east-2}"
LIGHTSAIL_AZ="${LIGHTSAIL_AZ:-}"
LIGHTSAIL_INSTANCE_NAME="${LIGHTSAIL_INSTANCE_NAME:-huahua-toolbox-us-east-2}"
LIGHTSAIL_BUNDLE="${LIGHTSAIL_BUNDLE:-small_3_0}"
LIGHTSAIL_BLUEPRINT="${LIGHTSAIL_BLUEPRINT:-auto}"
HUAHUA_DOMAIN="${HUAHUA_DOMAIN:-}"
ACME_EMAIL="${ACME_EMAIL:-}"
HUAHUA_ADMIN_BOOTSTRAP_USER="${HUAHUA_ADMIN_BOOTSTRAP_USER:-admin}"
HUAHUA_REPO_URL="${HUAHUA_REPO_URL:-}"
HUAHUA_REPO_BRANCH="${HUAHUA_REPO_BRANCH:-main}"
HUAHUA_SERVER_IMAGE="${HUAHUA_SERVER_IMAGE:-}"
HUAHUA_S3_BUCKET="${HUAHUA_S3_BUCKET:-}"
INSTALLER_FILENAME="${INSTALLER_FILENAME:-HuahuaToolbox-Setup-6.0.0-x64.exe}"

USER_DATA_FILE=""

# ----------------------------- 日志与安全清理 -----------------------------
log()  { printf '\033[1;34m[HUAHUA-AWS]\033[0m %s\n' "$*"; }
ok()   { printf '\033[1;32m[    OK    ]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[   WARN   ]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[  ERROR   ]\033[0m %s\n' "$*" >&2; exit 1; }

cleanup() {
  if [[ -n "${USER_DATA_FILE}" && -f "${USER_DATA_FILE}" ]]; then
    rm -f "${USER_DATA_FILE}"
  fi
}
trap cleanup EXIT

usage() {
  cat <<'EOF'
用法: bash cloudshell-oneshot-lightsail.sh [选项]

选项:
  --region <region>          AWS 区域（默认: us-east-2 俄亥俄州）
  --az <az>                  Lightsail 可用区（默认: <region>a，例如 us-east-2a）
  --instance-name <name>     Lightsail 实例名称（默认: huahua-toolbox-us-east-2）
  --bundle <bundle_id>       套餐规格（默认: small_3_0 2GB/$12月；可选 micro_3_0 1GB/$7月, medium_3_0 4GB/$24月）
  --blueprint <blueprint_id> 系统镜像（默认: auto，自动优先 ubuntu_24_04 回退 ubuntu_22_04）
  --domain <fqdn>            官网域名（可选；留空先用固定公网 IP HTTP 立即测试，填域名自动签发 HTTPS）
  --acme-email <email>       Let's Encrypt 证书到期提醒邮箱（绑定域名时建议填写）
  --admin-user <username>    初始超级管理员用户名（默认: admin；密码自动强随机生成绝不硬编码）
  --repo-url <git_url>       可选：Git 仓库地址（提供后实例启动时自动拉取并构建全栈）
  --branch <branch>          可选：Git 分支（默认: main）
  --image <docker_image>     可选：预构建 huahua-server Docker 镜像地址（最快 2 分钟启动）
  --bucket <s3_bucket>       可选：自定义安装包 S3 桶名（默认: huahua-releases-<accountId>-us-east-2）
  -h, --help                 显示此帮助信息
EOF
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --region)        [[ $# -ge 2 ]] || die "--region 需要参数值"; AWS_REGION="$2"; shift 2 ;;
      --az)            [[ $# -ge 2 ]] || die "--az 需要参数值"; LIGHTSAIL_AZ="$2"; shift 2 ;;
      --instance-name) [[ $# -ge 2 ]] || die "--instance-name 需要参数值"; LIGHTSAIL_INSTANCE_NAME="$2"; shift 2 ;;
      --bundle)        [[ $# -ge 2 ]] || die "--bundle 需要参数值"; LIGHTSAIL_BUNDLE="$2"; shift 2 ;;
      --blueprint)     [[ $# -ge 2 ]] || die "--blueprint 需要参数值"; LIGHTSAIL_BLUEPRINT="$2"; shift 2 ;;
      --domain)        [[ $# -ge 2 ]] || die "--domain 需要参数值"; HUAHUA_DOMAIN="$2"; shift 2 ;;
      --acme-email)    [[ $# -ge 2 ]] || die "--acme-email 需要参数值"; ACME_EMAIL="$2"; shift 2 ;;
      --admin-user)    [[ $# -ge 2 ]] || die "--admin-user 需要参数值"; HUAHUA_ADMIN_BOOTSTRAP_USER="$2"; shift 2 ;;
      --repo-url)      [[ $# -ge 2 ]] || die "--repo-url 需要参数值"; HUAHUA_REPO_URL="$2"; shift 2 ;;
      --branch)        [[ $# -ge 2 ]] || die "--branch 需要参数值"; HUAHUA_REPO_BRANCH="$2"; shift 2 ;;
      --image)         [[ $# -ge 2 ]] || die "--image 需要参数值"; HUAHUA_SERVER_IMAGE="$2"; shift 2 ;;
      --bucket)        [[ $# -ge 2 ]] || die "--bucket 需要参数值"; HUAHUA_S3_BUCKET="$2"; shift 2 ;;
      -h|--help)       usage; exit 0 ;;
      *)               die "未知参数: $1（使用 --help 查看用法）" ;;
    esac
  done

  if [[ -z "${LIGHTSAIL_AZ}" ]]; then
    LIGHTSAIL_AZ="${AWS_REGION}a"
  fi

  # 参数格式安全校验（防止 shell / JSON 注入）
  [[ "${LIGHTSAIL_INSTANCE_NAME}" =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$ ]] || die "非法实例名称: ${LIGHTSAIL_INSTANCE_NAME}"
  [[ "${HUAHUA_ADMIN_BOOTSTRAP_USER}" =~ ^[a-zA-Z0-9_.-]{2,32}$ ]] || die "非法管理员用户名: ${HUAHUA_ADMIN_BOOTSTRAP_USER}"
  if [[ -n "${HUAHUA_DOMAIN}" ]]; then
    [[ "${HUAHUA_DOMAIN}" =~ ^[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$ ]] || die "非法域名格式: ${HUAHUA_DOMAIN}"
  fi
}

# ----------------------------- 1. 校验 AWS CLI 与凭证 -----------------------------
check_aws_identity() {
  command -v aws >/dev/null 2>&1 || die "未检测到 aws CLI，请在 AWS CloudShell 或安装 AWS CLI v2 后执行。"
  log "正在校验当前 AWS 账号与区域 (${AWS_REGION}) 凭证..."

  local identity_out
  if ! identity_out="$(aws sts get-caller-identity --output text --query '[Account,Arn]' 2>&1)"; then
    die "aws sts get-caller-identity 失败，请先登录 AWS CloudShell 或配置有效 IAM 凭证：${identity_out}"
  fi

  AWS_ACCOUNT_ID="$(printf '%s\n' "${identity_out}" | awk '{print $1}')"
  AWS_CALLER_ARN="$(printf '%s\n' "${identity_out}" | awk '{print $2}')"
  [[ "${AWS_ACCOUNT_ID}" =~ ^[0-9]{12}$ ]] || die "无法解析 12 位 AWS 账号 ID：${AWS_ACCOUNT_ID}"

  if [[ -z "${HUAHUA_S3_BUCKET}" ]]; then
    HUAHUA_S3_BUCKET="huahua-releases-${AWS_ACCOUNT_ID}-${AWS_REGION}"
  fi

  ok "AWS 凭证校验通过 | Account: ${AWS_ACCOUNT_ID} | Caller: ${AWS_CALLER_ARN}"
}

# ----------------------------- 2. 幂等创建 S3 安装包分发桶 -----------------------------
ensure_s3_releases_bucket() {
  log "正在检查/创建 S3 安装包存储桶: ${HUAHUA_S3_BUCKET} (${AWS_REGION})..."

  if aws s3api head-bucket --bucket "${HUAHUA_S3_BUCKET}" --region "${AWS_REGION}" >/dev/null 2>&1; then
    ok "S3 存储桶已存在，直接复用: ${HUAHUA_S3_BUCKET}"
  else
    if [[ "${AWS_REGION}" == "us-east-1" ]]; then
      aws s3api create-bucket \
        --bucket "${HUAHUA_S3_BUCKET}" \
        --region "${AWS_REGION}" >/dev/null
    else
      aws s3api create-bucket \
        --bucket "${HUAHUA_S3_BUCKET}" \
        --region "${AWS_REGION}" \
        --create-bucket-configuration "LocationConstraint=${AWS_REGION}" >/dev/null
    fi
    ok "S3 存储桶已创建: ${HUAHUA_S3_BUCKET}"
  fi

  # 开启默认服务端 AES256 加密与版本控制
  aws s3api put-bucket-encryption \
    --bucket "${HUAHUA_S3_BUCKET}" \
    --region "${AWS_REGION}" \
    --server-side-encryption-configuration '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"},"BucketKeyEnabled":true}]}' >/dev/null

  aws s3api put-bucket-versioning \
    --bucket "${HUAHUA_S3_BUCKET}" \
    --region "${AWS_REGION}" \
    --versioning-configuration "Status=Enabled" >/dev/null

  # 保持 ACL 私有，仅允许 Bucket Policy 对 /releases/* 授予最小范围只读下载权限（禁止列举全桶）
  aws s3api put-public-access-block \
    --bucket "${HUAHUA_S3_BUCKET}" \
    --region "${AWS_REGION}" \
    --public-access-block-configuration "BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=false,RestrictPublicBuckets=false" >/dev/null

  local bucket_policy
  bucket_policy="$(cat <<EOF
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "AllowPublicReadReleasesOnly",
      "Effect": "Allow",
      "Principal": "*",
      "Action": "s3:GetObject",
      "Resource": "arn:aws:s3:::${HUAHUA_S3_BUCKET}/releases/*"
    }
  ]
}
EOF
)"
  aws s3api put-bucket-policy \
    --bucket "${HUAHUA_S3_BUCKET}" \
    --region "${AWS_REGION}" \
    --policy "${bucket_policy}" >/dev/null

  local cors_cfg
  cors_cfg='{"CORSRules":[{"AllowedHeaders":["*"],"AllowedMethods":["GET","HEAD"],"AllowedOrigins":["*"],"ExposeHeaders":["ETag","Content-Length","x-amz-meta-sha256"],"MaxAgeSeconds":3600}]}'
  aws s3api put-bucket-cors \
    --bucket "${HUAHUA_S3_BUCKET}" \
    --region "${AWS_REGION}" \
    --cors-configuration "${cors_cfg}" >/dev/null

  S3_INSTALLER_URL="https://${HUAHUA_S3_BUCKET}.s3.${AWS_REGION}.amazonaws.com/releases/${INSTALLER_FILENAME}"
  ok "S3 桶安全策略、加密、版本控制与 /releases/* 下载通道已就绪"
}

# ----------------------------- 3. 自动选择最新 Ubuntu Blueprint -----------------------------
resolve_blueprint() {
  if [[ "${LIGHTSAIL_BLUEPRINT}" != "auto" ]]; then
    ok "使用指定 Lightsail 系统镜像: ${LIGHTSAIL_BLUEPRINT}"
    return
  fi

  local available
  available="$(aws lightsail get-blueprints \
    --region "${AWS_REGION}" \
    --query "blueprints[?isActive==\`true\`].blueprintId" \
    --output text 2>/dev/null || true)"

  if printf '%s\n' "${available}" | grep -qw "ubuntu_24_04"; then
    LIGHTSAIL_BLUEPRINT="ubuntu_24_04"
  elif printf '%s\n' "${available}" | grep -qw "ubuntu_22_04"; then
    LIGHTSAIL_BLUEPRINT="ubuntu_22_04"
  else
    LIGHTSAIL_BLUEPRINT="ubuntu_22_04"
    warn "未能从 API 列表确认 Ubuntu Blueprint，回退默认值: ${LIGHTSAIL_BLUEPRINT}"
  fi
  ok "已选定 Lightsail 系统镜像: ${LIGHTSAIL_BLUEPRINT}"
}

# ----------------------------- 4. 生成实例启动 user-data（零硬编码密钥，<12KB） -----------------------------
build_user_data_file() {
  USER_DATA_FILE="$(mktemp "${TMPDIR:-/tmp}/huahua-lightsail-userdata.XXXXXX.sh")"
  local caddy_domain="${HUAHUA_DOMAIN:-:80}"
  local effective_acme="${ACME_EMAIL:-ops@example.com}"

  # 注意：所有高强度随机密钥与一次性管理员密码均在目标实例内部通过 openssl 现地生成，
  # 绝不在 CloudShell 端或 Lightsail user-data 元数据中硬编码任何密码！
  cat >"${USER_DATA_FILE}" <<'USERDATA_HEAD'
#!/usr/bin/env bash
set -euo pipefail
exec > >(tee -a /var/log/huahua-bootstrap.log) 2>&1

export DEBIAN_FRONTEND=noninteractive
USERDATA_HEAD

  # 写入非敏感部署参数（采用 printf %q 安全转义防注入）
  {
    printf 'CFG_AWS_REGION=%q\n' "${AWS_REGION}"
    printf 'CFG_DOMAIN=%q\n' "${HUAHUA_DOMAIN}"
    printf 'CFG_CADDY_DOMAIN=%q\n' "${caddy_domain}"
    printf 'CFG_ACME_EMAIL=%q\n' "${effective_acme}"
    printf 'CFG_ADMIN_USER=%q\n' "${HUAHUA_ADMIN_BOOTSTRAP_USER}"
    printf 'CFG_S3_BUCKET=%q\n' "${HUAHUA_S3_BUCKET}"
    printf 'CFG_DOWNLOAD_URL=%q\n' "${S3_INSTALLER_URL}"
    printf 'CFG_REPO_URL=%q\n' "${HUAHUA_REPO_URL}"
    printf 'CFG_REPO_BRANCH=%q\n' "${HUAHUA_REPO_BRANCH}"
    printf 'CFG_SERVER_IMAGE=%q\n' "${HUAHUA_SERVER_IMAGE}"
  } >>"${USER_DATA_FILE}"

  cat >>"${USER_DATA_FILE}" <<'USERDATA_BODY'

echo "[HUAHUA-INIT] $(date -Is) 开始初始化 AWS us-east-2 Lightsail 节点..."

# 1. 为 1GB/2GB 实例自动开启 2GB Swap（防止构建 Go/Docker 镜像 OOM）
if [[ ! -f /swapfile ]]; then
  fallocate -l 2G /swapfile 2>/dev/null || dd if=/dev/zero of=/swapfile bs=1M count=2048 status=none
  chmod 600 /swapfile
  mkswap /swapfile >/dev/null
  swapon /swapfile
  grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
  echo "[HUAHUA-INIT] 2GB Swap 已启用"
fi

# 2. 开启 Linux TCP BBR + fq 队列拥塞控制（改善中国大陆直连 AWS us-east-2 延迟）
cat >/etc/sysctl.d/99-huahua-bbr.conf <<'SYSCTL_EOF'
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
vm.swappiness = 15
SYSCTL_EOF
sysctl --system >/dev/null 2>&1 || true

# 3. 安装基础工具、Docker Engine 与 Docker Compose v2
apt-get update -y -qq
apt-get install -y -qq ca-certificates curl gnupg git jq openssl ufw

if ! command -v docker >/dev/null 2>&1; then
  curl -fsSL https://get.docker.com | sh
fi
systemctl enable --now docker
if ! docker compose version >/dev/null 2>&1; then
  apt-get install -y -qq docker-compose-plugin
fi

# 4. 准备部署目录并现地生成高强度随机密钥（绝不硬编码）
APP_ROOT="/opt/huahua"
DEPLOY_DIR="${APP_ROOT}/deploy/aws-us-east-2"
mkdir -p "${DEPLOY_DIR}/migrations" "${APP_ROOT}/landing"
chmod 700 "${APP_ROOT}"

ENV_FILE="${DEPLOY_DIR}/.env.aws"
CRED_FILE="/root/.huahua-bootstrap-credentials.txt"

PUBLIC_IP="$(curl -fsS --max-time 5 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)"
if [[ -n "${CFG_DOMAIN}" ]]; then
  PUBLIC_URL="https://${CFG_DOMAIN}"
elif [[ -n "${PUBLIC_IP}" ]]; then
  PUBLIC_URL="http://${PUBLIC_IP}"
else
  PUBLIC_URL="http://localhost"
fi

if [[ ! -f "${ENV_FILE}" ]]; then
  PG_PASS="$(openssl rand -hex 24)"
  ADMIN_PASS="$(openssl rand -base64 18 | tr -dc 'A-Za-z0-9' | head -c 20)"
  MASTER_KEY="$(openssl rand -hex 32)"
  JWT_SECRET="$(openssl rand -hex 32)"
  S2S_SECRET="$(openssl rand -hex 32)"
  LEASE_SECRET="$(openssl rand -hex 32)"

  cat >"${ENV_FILE}" <<ENV_EOF
AWS_REGION=${CFG_AWS_REGION}
HUAHUA_REGION_TAG=AWS ${CFG_AWS_REGION} (Ohio)
TZ=Asia/Shanghai
HUAHUA_DOMAIN=${CFG_CADDY_DOMAIN}
ACME_EMAIL=${CFG_ACME_EMAIL}
HUAHUA_PUBLIC_URL=${PUBLIC_URL}
HUAHUA_SERVER_IMAGE=${CFG_SERVER_IMAGE}

HUAHUA_DB_DRIVER=postgres
POSTGRES_DB=huahua_toolbox
POSTGRES_USER=huahua
POSTGRES_PASSWORD=${PG_PASS}

HUAHUA_ADMIN_BOOTSTRAP_USER=${CFG_ADMIN_USER}
HUAHUA_ADMIN_USER=${CFG_ADMIN_USER}
HUAHUA_ADMIN_PASSWORD=${ADMIN_PASS}
HUAHUA_MASTER_KEY=${MASTER_KEY}
HUAHUA_JWT_SECRET=${JWT_SECRET}
HUAHUA_LEASE_SECRET=${LEASE_SECRET}

HUAHUA_S2S_APP_ID=huahua-aws-${CFG_AWS_REGION}
HUAHUA_S2S_APP_SECRET=${S2S_SECRET}
HUAHUA_DEFAULT_MACHINE_FREE_USES=3

HUAHUA_AWS_S3_BUCKET=${CFG_S3_BUCKET}
HUAHUA_SITE_DOWNLOAD_URL=${CFG_DOWNLOAD_URL}
HUAHUA_SITE_REQUIRE_LOGIN_FOR_DOWNLOAD=true

HUAHUA_ANTIBOT_ENABLED=true
HUAHUA_ANTIBOT_PROVIDER=builtin_pow
HUAHUA_ANTIBOT_SCENES=register,login,sms
HUAHUA_PAYMENT_DEFAULT_DEST=dest_default_primary

HUAHUA_WECHAT_DEV_MOCK=false
HUAHUA_SMS_PROVIDER=local
HUAHUA_SMS_DEV_ECHO=false
ENV_EOF
  chmod 600 "${ENV_FILE}"

  cat >"${CRED_FILE}" <<CRED_EOF
====================================================================
花花工具箱 6.0 · 初始管理员一次性引导凭据（请登录后立即改密并销毁）
====================================================================
管理员用户名 : ${CFG_ADMIN_USER}
一次性密码   : ${ADMIN_PASS}
后台地址     : ${PUBLIC_URL}/portal/admin
环境变量文件 : ${ENV_FILE}

安全销毁本文件命令（强烈建议首次登录后立即执行）：
  sudo shred -u ${CRED_FILE} 2>/dev/null || sudo rm -f ${CRED_FILE}
====================================================================
CRED_EOF
  chmod 600 "${CRED_FILE}"
fi

# 5. 生成域名/公网 IP 自动刷新辅助脚本（静态 IP 挂载完成后可一键同步 HUAHUA_PUBLIC_URL）
cat >"${APP_ROOT}/sync-public-url.sh" <<'SYNC_EOF'
#!/usr/bin/env bash
set -euo pipefail
ENV_FILE="/opt/huahua/deploy/aws-us-east-2/.env.aws"
[[ -f "${ENV_FILE}" ]] || exit 0
NEW_DOMAIN="${1:-}"
if [[ -n "${NEW_DOMAIN}" ]]; then
  sed -i "s|^HUAHUA_DOMAIN=.*|HUAHUA_DOMAIN=${NEW_DOMAIN}|" "${ENV_FILE}"
  sed -i "s|^HUAHUA_PUBLIC_URL=.*|HUAHUA_PUBLIC_URL=https://${NEW_DOMAIN}|" "${ENV_FILE}"
else
  CUR_DOMAIN="$(grep '^HUAHUA_DOMAIN=' "${ENV_FILE}" | cut -d= -f2-)"
  if [[ "${CUR_DOMAIN}" == ":80" || -z "${CUR_DOMAIN}" ]]; then
    IP="$(curl -fsS --max-time 5 https://checkip.amazonaws.com | tr -d '[:space:]')"
    [[ -n "${IP}" ]] && sed -i "s|^HUAHUA_PUBLIC_URL=.*|HUAHUA_PUBLIC_URL=http://${IP}|" "${ENV_FILE}"
  fi
fi
SYNC_EOF
chmod +x "${APP_ROOT}/sync-public-url.sh"

# 6. 写入标准 Caddyfile.aws（兼容有域名自动 HTTPS+HTTP/3 与无域名公网 IP :80）
cat >"${DEPLOY_DIR}/Caddyfile.aws" <<'CADDY_EOF'
{
	email {$ACME_EMAIL:ops@example.com}
	servers {
		protocols h1 h2 h3
	}
}
{$HUAHUA_DOMAIN::80} {
	encode zstd gzip
	@https {
		protocol https
	}
	header @https {
		Strict-Transport-Security "max-age=31536000; includeSubDomains; preload"
	}
	header {
		X-Content-Type-Options "nosniff"
		X-Frame-Options "SAMEORIGIN"
		Referrer-Policy "strict-origin-when-cross-origin"
		-Server
	}
	@ws {
		path /ws/*
	}
	handle @ws {
		reverse_proxy huahua-server:8080 {
			header_up X-Real-IP {remote_host}
			header_up X-Forwarded-Proto {scheme}
			header_up X-Forwarded-Host {host}
			flush_interval -1
		}
	}
	handle {
		reverse_proxy huahua-server:8080 {
			header_up X-Real-IP {remote_host}
			header_up X-Forwarded-Proto {scheme}
			header_up X-Forwarded-Host {host}
		}
	}
}
CADDY_EOF

# 7. 根据传入模式启动服务：Git 源码全栈构建 OR 预构建镜像极速拉起 OR 就绪待载入模式
if [[ -n "${CFG_REPO_URL}" ]]; then
  echo "[HUAHUA-INIT] 检测到仓库地址，正在克隆并构建全栈容器..."
  if [[ ! -d "${APP_ROOT}/repo/.git" ]]; then
    git clone --depth 1 --branch "${CFG_REPO_BRANCH}" "${CFG_REPO_URL}" "${APP_ROOT}/repo"
  fi
  cp "${ENV_FILE}" "${APP_ROOT}/repo/deploy/aws-us-east-2/.env.aws"
  chmod 600 "${APP_ROOT}/repo/deploy/aws-us-east-2/.env.aws"
  cd "${APP_ROOT}/repo/deploy/aws-us-east-2"
  docker compose --env-file .env.aws -f docker-compose.aws.yml --profile local-db up -d --build
elif [[ -n "${CFG_SERVER_IMAGE}" ]]; then
  echo "[HUAHUA-INIT] 检测到预构建镜像 ${CFG_SERVER_IMAGE}，直接拉起 PostgreSQL 16 + huahua-server + Caddy..."
  cat >"${DEPLOY_DIR}/docker-compose.image.yml" <<'IMG_COMPOSE_EOF'
name: huahua-toolbox-aws-us-east-2
services:
  postgres:
    image: postgres:16-alpine
    container_name: huahua-aws-postgres
    restart: unless-stopped
    environment:
      TZ: "${TZ:-Asia/Shanghai}"
      POSTGRES_DB: "${POSTGRES_DB:-huahua_toolbox}"
      POSTGRES_USER: "${POSTGRES_USER:-huahua}"
      POSTGRES_PASSWORD: "${POSTGRES_PASSWORD}"
    volumes:
      - huahua_aws_pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ${POSTGRES_USER:-huahua} -d ${POSTGRES_DB:-huahua_toolbox}"]
      interval: 10s
      timeout: 5s
      retries: 6
    networks: [huahua_aws_net]
  huahua-server:
    image: "${HUAHUA_SERVER_IMAGE}"
    container_name: huahua-aws-core-server
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
    env_file: [.env.aws]
    environment:
      HUAHUA_MODE: "server"
      HUAHUA_ADDR: "0.0.0.0:8080"
      HUAHUA_DATA_DIR: "/data"
      HUAHUA_DB_DSN: "postgres://${POSTGRES_USER:-huahua}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB:-huahua_toolbox}?sslmode=disable"
    volumes:
      - huahua_aws_data:/data
    expose: ["8080"]
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://127.0.0.1:8080/api/v1/health"]
      interval: 15s
      timeout: 5s
      retries: 4
    networks: [huahua_aws_net]
  caddy:
    image: caddy:2-alpine
    container_name: huahua-aws-caddy
    restart: unless-stopped
    depends_on:
      huahua-server:
        condition: service_healthy
    env_file: [.env.aws]
    ports: ["80:80", "443:443/tcp", "443:443/udp"]
    volumes:
      - ./Caddyfile.aws:/etc/caddy/Caddyfile:ro
      - huahua_aws_caddy_data:/data
      - huahua_aws_caddy_config:/config
    networks: [huahua_aws_net]
volumes:
  huahua_aws_pgdata: {}
  huahua_aws_data: {}
  huahua_aws_caddy_data: {}
  huahua_aws_caddy_config: {}
networks:
  huahua_aws_net: {}
IMG_COMPOSE_EOF
  cd "${DEPLOY_DIR}"
  docker compose --env-file .env.aws -f docker-compose.image.yml up -d
else
  echo "[HUAHUA-INIT] 未指定 Git 仓库或镜像，先行拉起 PostgreSQL 16 + Caddy 就绪页，等待源码上传..."
  cat >"${APP_ROOT}/landing/index.html" <<'HTML_EOF'
<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>花花工具箱 6.0 · AWS us-east-2 节点已就绪</title>
<style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#e2e8f0;max-width:760px;margin:60px auto;padding:24px;line-height:1.7}code{background:#1e293b;padding:2px 6px;border-radius:4px;color:#38bdf8}.card{background:#1e293b;border:1px solid #334155;border-radius:12px;padding:20px;margin-top:16px}</style></head>
<body><h1>花花工具箱 6.0 · AWS us-east-2 基础设施已就绪</h1>
<p>PostgreSQL 16、Docker Engine、TCP BBR 加速、随机强密钥与 Caddy (HTTPS + HTTP/3 QUIC) 均已自动配置完毕。</p>
<div class="card"><h3>下一步：载入服务端代码或镜像（约 1 分钟完成）</h3>
<p>在 Lightsail 浏览器 SSH 执行：<code>sudo /opt/huahua/deploy-app.sh &lt;Git仓库URL或本地代码目录&gt;</code></p>
<p>查看一次性初始管理员密码：<code>sudo cat /root/.huahua-bootstrap-credentials.txt</code></p></div></body></html>
HTML_EOF
  cat >"${DEPLOY_DIR}/Caddyfile.standby" <<'STANDBY_CADDY'
{
	email {$ACME_EMAIL:ops@example.com}
	servers {
		protocols h1 h2 h3
	}
}
{$HUAHUA_DOMAIN::80} {
	root * /srv/landing
	file_server
}
STANDBY_CADDY
  cat >"${DEPLOY_DIR}/docker-compose.standby.yml" <<'STANDBY_COMPOSE'
name: huahua-toolbox-aws-us-east-2
services:
  postgres:
    image: postgres:16-alpine
    container_name: huahua-aws-postgres
    restart: unless-stopped
    environment:
      TZ: "${TZ:-Asia/Shanghai}"
      POSTGRES_DB: "${POSTGRES_DB:-huahua_toolbox}"
      POSTGRES_USER: "${POSTGRES_USER:-huahua}"
      POSTGRES_PASSWORD: "${POSTGRES_PASSWORD}"
    volumes:
      - huahua_aws_pgdata:/var/lib/postgresql/data
    networks: [huahua_aws_net]
  caddy:
    image: caddy:2-alpine
    container_name: huahua-aws-caddy
    restart: unless-stopped
    env_file: [.env.aws]
    ports: ["80:80", "443:443/tcp", "443:443/udp"]
    volumes:
      - ./Caddyfile.standby:/etc/caddy/Caddyfile:ro
      - /opt/huahua/landing:/srv/landing:ro
      - huahua_aws_caddy_data:/data
      - huahua_aws_caddy_config:/config
    networks: [huahua_aws_net]
volumes:
  huahua_aws_pgdata: {}
  huahua_aws_caddy_data: {}
  huahua_aws_caddy_config: {}
networks:
  huahua_aws_net: {}
STANDBY_COMPOSE
  cd "${DEPLOY_DIR}"
  docker compose --env-file .env.aws -f docker-compose.standby.yml up -d
fi

# 8. 生成一键上线/升级脚本 /opt/huahua/deploy-app.sh（支持源码目录或 Git URL 无缝接管）
cat >"${APP_ROOT}/deploy-app.sh" <<'DEPLOYAPP_EOF'
#!/usr/bin/env bash
set -euo pipefail
TARGET="${1:-/opt/huahua/repo}"
ENV_SRC="/opt/huahua/deploy/aws-us-east-2/.env.aws"
/opt/huahua/sync-public-url.sh || true
if [[ "${TARGET}" == http://* || "${TARGET}" == https://* || "${TARGET}" == git@* ]]; then
  rm -rf /opt/huahua/repo
  git clone --depth 1 "${TARGET}" /opt/huahua/repo
  TARGET="/opt/huahua/repo"
fi
[[ -f "${TARGET}/deploy/aws-us-east-2/docker-compose.aws.yml" ]] || { echo "未在 ${TARGET} 找到 deploy/aws-us-east-2/docker-compose.aws.yml"; exit 1; }
cd /opt/huahua/deploy/aws-us-east-2
docker compose -f docker-compose.standby.yml down 2>/dev/null || true
cp "${ENV_SRC}" "${TARGET}/deploy/aws-us-east-2/.env.aws"
chmod 600 "${TARGET}/deploy/aws-us-east-2/.env.aws"
cd "${TARGET}/deploy/aws-us-east-2"
docker compose --env-file .env.aws -f docker-compose.aws.yml --profile local-db up -d --build
# 确保 001 + 002 SQL 在已有数据卷场景下也幂等应用
set -a; source .env.aws; set +a
sleep 5
docker exec -i huahua-aws-postgres psql -U "${POSTGRES_USER}" -d "${POSTGRES_DB}" < ../us-server/migrations/001_init_postgres.sql >/dev/null
docker exec -i huahua-aws-postgres psql -U "${POSTGRES_USER}" -d "${POSTGRES_DB}" < ./migrations/002_fusion_postgres.sql >/dev/null
echo "[OK] 花花工具箱 6.0 融合后端与 17 张核心/运营表已全部上线！"
DEPLOYAPP_EOF
chmod +x "${APP_ROOT}/deploy-app.sh"

echo "[HUAHUA-INIT] $(date -Is) AWS us-east-2 Lightsail 引导脚本执行完成！"
USERDATA_BODY

  local ud_size
  ud_size="$(wc -c < "${USER_DATA_FILE}" | tr -d '[:space:]')"
  if [[ "${ud_size}" -gt 15000 ]]; then
    die "user-data 体积 (${ud_size} bytes) 接近 Lightsail 16KB 上限，请检查模板。"
  fi
  ok "已生成安全 user-data 引导脚本（${ud_size} bytes，零硬编码密码）"
}

# ----------------------------- 5. 幂等创建 Lightsail 实例 -----------------------------
ensure_lightsail_instance() {
  log "正在检查 Lightsail 实例: ${LIGHTSAIL_INSTANCE_NAME} (${AWS_REGION})..."

  if aws lightsail get-instance \
    --region "${AWS_REGION}" \
    --instance-name "${LIGHTSAIL_INSTANCE_NAME}" >/dev/null 2>&1; then
    ok "Lightsail 实例已存在，跳过重复创建: ${LIGHTSAIL_INSTANCE_NAME}"
  else
    build_user_data_file
    log "正在创建 Lightsail 实例 (${LIGHTSAIL_BUNDLE} / ${LIGHTSAIL_BLUEPRINT} / ${LIGHTSAIL_AZ})..."
    aws lightsail create-instances \
      --region "${AWS_REGION}" \
      --instance-names "${LIGHTSAIL_INSTANCE_NAME}" \
      --availability-zone "${LIGHTSAIL_AZ}" \
      --blueprint-id "${LIGHTSAIL_BLUEPRINT}" \
      --bundle-id "${LIGHTSAIL_BUNDLE}" \
      --user-data "file://${USER_DATA_FILE}" \
      --tags "key=Project,value=HuahuaToolbox6" "key=ManagedBy,value=CloudShellOneShot" >/dev/null
    ok "Lightsail 实例创建请求已提交"
  fi

  log "正在等待实例进入 running 状态..."
  local state=""
  local attempt=1
  while [[ "${attempt}" -le 45 ]]; do
    state="$(aws lightsail get-instance-state \
      --region "${AWS_REGION}" \
      --instance-name "${LIGHTSAIL_INSTANCE_NAME}" \
      --query "state.name" \
      --output text 2>/dev/null || true)"
    if [[ "${state}" == "running" ]]; then
      ok "Lightsail 实例已进入 running 状态"
      return
    fi
    sleep 4
    attempt=$((attempt + 1))
  done
  die "等待实例启动超时（当前状态: ${state:-unknown}），请在 Lightsail 控制台查看事件。"
}

# ----------------------------- 6. 幂等申请并绑定固定公网静态 IP -----------------------------
ensure_static_ip() {
  STATIC_IP_NAME="${LIGHTSAIL_INSTANCE_NAME}-ip"
  log "正在检查/申请 Lightsail 固定公网静态 IP: ${STATIC_IP_NAME}..."

  local attached_to=""
  if aws lightsail get-static-ip \
    --region "${AWS_REGION}" \
    --static-ip-name "${STATIC_IP_NAME}" >/dev/null 2>&1; then
    STATIC_IP_ADDR="$(aws lightsail get-static-ip \
      --region "${AWS_REGION}" \
      --static-ip-name "${STATIC_IP_NAME}" \
      --query "staticIp.ipAddress" --output text)"
    attached_to="$(aws lightsail get-static-ip \
      --region "${AWS_REGION}" \
      --static-ip-name "${STATIC_IP_NAME}" \
      --query "staticIp.attachedTo" --output text 2>/dev/null || true)"
    ok "复用既有静态 IP: ${STATIC_IP_ADDR} (${STATIC_IP_NAME})"
  else
    aws lightsail allocate-static-ip \
      --region "${AWS_REGION}" \
      --static-ip-name "${STATIC_IP_NAME}" >/dev/null
    STATIC_IP_ADDR="$(aws lightsail get-static-ip \
      --region "${AWS_REGION}" \
      --static-ip-name "${STATIC_IP_NAME}" \
      --query "staticIp.ipAddress" --output text)"
    ok "已申请新的固定静态 IP: ${STATIC_IP_ADDR}"
  fi

  if [[ "${attached_to}" == "${LIGHTSAIL_INSTANCE_NAME}" ]]; then
    ok "静态 IP 已绑定到目标实例: ${LIGHTSAIL_INSTANCE_NAME}"
  elif [[ -n "${attached_to}" && "${attached_to}" != "None" ]]; then
    die "静态 IP ${STATIC_IP_NAME} (${STATIC_IP_ADDR}) 当前已绑定到其他实例 (${attached_to})，已中止防误抢。"
  else
    aws lightsail attach-static-ip \
      --region "${AWS_REGION}" \
      --static-ip-name "${STATIC_IP_NAME}" \
      --instance-name "${LIGHTSAIL_INSTANCE_NAME}" >/dev/null
    ok "已将静态 IP ${STATIC_IP_ADDR} 绑定到实例 ${LIGHTSAIL_INSTANCE_NAME}"
  fi
}

# ----------------------------- 7. 放行 Lightsail 防火墙端口 (含 443/UDP HTTP/3) -----------------------------
configure_lightsail_ports() {
  log "正在配置 Lightsail 防火墙放行 22/tcp, 80/tcp, 443/tcp, 443/udp (HTTP/3 QUIC)..."
  aws lightsail put-instance-public-ports \
    --region "${AWS_REGION}" \
    --instance-name "${LIGHTSAIL_INSTANCE_NAME}" \
    --port-infos \
      "fromPort=22,toPort=22,protocol=tcp" \
      "fromPort=80,toPort=80,protocol=tcp" \
      "fromPort=443,toPort=443,protocol=tcp" \
      "fromPort=443,toPort=443,protocol=udp" >/dev/null
  ok "防火墙端口放行完成（支持自动 HTTPS + HTTP/3 QUIC 跨境加速）"
}

# ----------------------------- 8. 输出上线摘要与操作指引 -----------------------------
print_summary() {
  local base_url
  if [[ -n "${HUAHUA_DOMAIN}" ]]; then
    base_url="https://${HUAHUA_DOMAIN}"
  else
    base_url="http://${STATIC_IP_ADDR}"
  fi

  cat <<EOF

================================================================================
  花花工具箱 6.0 · AWS ${AWS_REGION} (Ohio) Lightsail 一键建站部署完成！
================================================================================
  [1] 实例与网络信息
      实例名称     : ${LIGHTSAIL_INSTANCE_NAME}
      区域 / 可用区: ${AWS_REGION} / ${LIGHTSAIL_AZ}
      实例规格     : ${LIGHTSAIL_BUNDLE} (${LIGHTSAIL_BLUEPRINT})
      固定公网 IP  : ${STATIC_IP_ADDR}
      已放行端口   : 22/tcp, 80/tcp, 443/tcp, 443/udp (HTTP/3 QUIC)

  [2] 官网与后台访问地址（等待实例内 user-data 约 2~3 分钟安装 Docker 后即可打开）
      官网首页     : ${base_url}/
      注册/下载门户: ${base_url}/portal
      管理员后台   : ${base_url}/portal/admin
      健康检查接口 : ${base_url}/api/v1/health
EOF

  if [[ -n "${HUAHUA_DOMAIN}" ]]; then
    cat <<EOF
      DNS 提醒     : 请立即在域名解析处添加 A 记录：${HUAHUA_DOMAIN} -> ${STATIC_IP_ADDR}
                     生效后 Caddy 将在 30 秒内自动签发 Let's Encrypt HTTPS 证书！
EOF
  else
    cat <<EOF
      升级 HTTPS   : 当前走公网 IP HTTP 极速测试；后续绑定免备案域名时，先将域名 A 记录指向
                     ${STATIC_IP_ADDR}，然后在实例内执行：
                     sudo /opt/huahua/sync-public-url.sh studio.yourdomain.com
                     并重启 Caddy 容器即可 30 秒自动开启 HTTPS + HTTP/3！
EOF
  fi

  cat <<EOF

  [3] 初始管理员一次性密码获取指引（零硬编码，密码仅在云端实例内强随机生成）
      步骤 1: 打开 AWS Lightsail 控制台 -> 点击实例「${LIGHTSAIL_INSTANCE_NAME}」-> 点击「使用 SSH 连接」
      步骤 2: 查看自动初始化日志与一次性密码：
              sudo tail -n 30 /var/log/huahua-bootstrap.log
              sudo cat /root/.huahua-bootstrap-credentials.txt
      步骤 3: 登录 ${base_url}/portal/admin 后请立即修改密码，并销毁凭据文件：
              sudo shred -u /root/.huahua-bootstrap-credentials.txt 2>/dev/null || sudo rm -f /root/.huahua-bootstrap-credentials.txt

  [4] 上传 Windows 安装包到 AWS S3 存储桶 (${HUAHUA_S3_BUCKET})
      在本机或 CloudShell 计算安装包 SHA-256 并上传：
        # Linux / macOS / CloudShell:
        SHA=\$(sha256sum "${INSTALLER_FILENAME}" | awk '{print \$1}')
        aws s3 cp "${INSTALLER_FILENAME}" "s3://${HUAHUA_S3_BUCKET}/releases/${INSTALLER_FILENAME}" \\
          --region "${AWS_REGION}" \\
          --content-type "application/octet-stream" \\
          --cache-control "public, max-age=86400" \\
          --metadata "sha256=\${SHA}"

      上传完成后公开直链（已自动写入实例 .env.aws 的 HUAHUA_SITE_DOWNLOAD_URL）：
        ${S3_INSTALLER_URL}

  [5] Windows 桌面客户端对接此美服地址
      在客户端设置或配置中将云端服务地址指向：
        ${base_url}
      即可实现：官网一次注册 -> 登录下载 Setup.exe -> 客户端同一账号登录 & 一机一码 & 积分余额双端同步！
================================================================================
EOF
}

main() {
  parse_args "$@"
  check_aws_identity
  ensure_s3_releases_bucket
  resolve_blueprint
  ensure_lightsail_instance
  ensure_static_ip
  configure_lightsail_ports
  print_summary
}

main "$@"
