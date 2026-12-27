#!/usr/bin/env bash
# =============================================================================
# 花花工具箱 6.0 · 云服务器 /data 数据卷在线安全备份脚本
# 备份范围：双桶积分账本、用户与JWT密钥、加密支付配置、多人画布房间快照、即时聊天 WAL 与多媒体文件、离线租约签名种子
# 用法：
#   ./backup-server.sh [--out-dir ./backups] [--keep-days 30]
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "${SCRIPT_DIR}"

OUT_DIR="${SCRIPT_DIR}/backups"
KEEP_DAYS="30"
CONTAINER_NAME="huahua-core-server"
DEFAULT_VOLUME_NAME="huahua-toolbox-v6-server_huahua_server_data"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --out-dir)
      OUT_DIR="${2:-}"
      shift 2
      ;;
    --keep-days)
      KEEP_DAYS="${2:-30}"
      shift 2
      ;;
    -h|--help)
      echo "用法: ./backup-server.sh [--out-dir ./backups] [--keep-days 30]"
      exit 0
      ;;
    *)
      echo "❌ 未知参数: $1" >&2
      exit 1
      ;;
  esac
done

if ! command -v docker >/dev/null 2>&1; then
  echo "❌ 未检测到 docker 命令" >&2
  exit 1
fi

mkdir -p "${OUT_DIR}"
OUT_DIR_ABS="$(cd "${OUT_DIR}" && pwd)"

VOLUME_NAME=""
if docker inspect "${CONTAINER_NAME}" >/dev/null 2>&1; then
  VOLUME_NAME="$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "${CONTAINER_NAME}" 2>/dev/null || true)"
fi
if [[ -z "${VOLUME_NAME}" ]]; then
  VOLUME_NAME="${DEFAULT_VOLUME_NAME}"
fi

if ! docker volume inspect "${VOLUME_NAME}" >/dev/null 2>&1; then
  echo "❌ 未找到 Docker 数据卷 ${VOLUME_NAME}，请确认服务已完成初始化启动" >&2
  exit 1
fi

STAMP="$(date +%Y%m%d-%H%M%S)"
ARCHIVE_NAME="huahua-server-data-${STAMP}.tar.gz"
ARCHIVE_PATH="${OUT_DIR_ABS}/${ARCHIVE_NAME}"
CHECKSUM_PATH="${ARCHIVE_PATH}.sha256"

# 花花画布数据库：运行中直接打包 SQLite 文件可能不完整，先让引擎所在容器导出一份一致的快照，随 /data 一起打包；
# 用 PostgreSQL 时另存一份 pg_dump。
PG_CONTAINER="huahua-canvas-postgres"
CANVAS_DUMP=""
is_running() { [[ "$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null || true)" == "true" ]]; }
if is_running "${PG_CONTAINER}"; then
  echo "=== 正在导出花花画布 PostgreSQL ==="
  CANVAS_DUMP="${OUT_DIR_ABS}/huahua-server-data-${STAMP}.canvas-postgres.tar.gz"
  # 先写临时文件，导出中断时不留下看似正常的备份
  docker exec "${PG_CONTAINER}" pg_dump -U huahua_canvas -d huahua_canvas --no-owner -Ft | gzip > "${CANVAS_DUMP}.part"
  mv "${CANVAS_DUMP}.part" "${CANVAS_DUMP}"
elif is_running "${CONTAINER_NAME}"; then
  echo "=== 正在导出花花画布 SQLite 快照 ==="
  docker exec -i "${CONTAINER_NAME}" node --no-warnings - <<'NODE'
const fs = require("node:fs");
const { DatabaseSync } = require("node:sqlite");
const dir = "/data/yingce-canvas-engine";
if (fs.existsSync(`${dir}/open_ai_canvas.db`)) {
  fs.rmSync(`${dir}/open_ai_canvas.backup.db`, { force: true });
  const db = new DatabaseSync(`${dir}/open_ai_canvas.db`);
  db.exec("PRAGMA busy_timeout = 15000");
  db.exec(`VACUUM INTO '${dir}/open_ai_canvas.backup.db'`);
  db.close();
}
NODE
fi

echo "=== [1/3] 正在以只读快照模式在线归档数据卷 (${VOLUME_NAME}) ==="
docker run --rm \
  -v "${VOLUME_NAME}:/data:ro" \
  -v "${OUT_DIR_ABS}:/backup" \
  alpine:3.20 \
  sh -c "cd /data && tar --exclude='*.tmp' -czf \"/backup/${ARCHIVE_NAME}\" ."

if [[ ! -s "${ARCHIVE_PATH}" ]]; then
  echo "❌ 备份归档文件为空或生成失败: ${ARCHIVE_PATH}" >&2
  exit 1
fi

echo "=== [2/3] 生成备份归档 SHA-256 完整性摘要 ==="
if command -v sha256sum >/dev/null 2>&1; then
  (cd "${OUT_DIR_ABS}" && sha256sum "${ARCHIVE_NAME}" > "${CHECKSUM_PATH}")
  [[ -z "${CANVAS_DUMP}" ]] || (cd "${OUT_DIR_ABS}" && sha256sum "$(basename "${CANVAS_DUMP}")" > "${CANVAS_DUMP}.sha256")
elif command -v shasum >/dev/null 2>&1; then
  (cd "${OUT_DIR_ABS}" && shasum -a 256 "${ARCHIVE_NAME}" > "${CHECKSUM_PATH}")
fi

echo "=== [3/3] 清理超过 ${KEEP_DAYS} 天的历史归档 ==="
if [[ "${KEEP_DAYS}" =~ ^[0-9]+$ ]] && [[ "${KEEP_DAYS}" -gt 0 ]]; then
  find "${OUT_DIR_ABS}" -maxdepth 1 -type f -name 'huahua-server-data-*.tar.gz*' -mtime "+${KEEP_DAYS}" -delete || true
fi

SIZE_HR="$(du -h "${ARCHIVE_PATH}" | cut -f1)"
echo "✅ 在线备份完成！"
echo "  备份文件 : ${ARCHIVE_PATH} (${SIZE_HR})"
if [[ -f "${CHECKSUM_PATH}" ]]; then
  echo "  SHA-256  : $(cat "${CHECKSUM_PATH}")"
fi
[[ -z "${CANVAS_DUMP}" ]] || echo "  画布数据库 : ${CANVAS_DUMP}"
echo "  灾难恢复示例（画布数据库的恢复见 README「花花画布」）:"
echo "    docker run --rm -v ${VOLUME_NAME}:/data -v ${OUT_DIR_ABS}:/backup alpine:3.20 sh -c 'cd /data && tar -xzf /backup/${ARCHIVE_NAME}'"
