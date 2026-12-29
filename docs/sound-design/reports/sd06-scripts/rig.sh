#!/bin/bash
# 准备 SD-06 的环境：rig.sh build <工作目录> [假供应商用的 127.x 地址，几套同时跑时错开]；之后 rig.sh run <工作目录> <命令…> 在隔离的挂载空间里跑命令，
# 那里供应商和存储桶的域名指向 127.0.0.1，证书只信本次新做的假证书。不改系统文件，也连不到真供应商。
set -e
HERE=$(cd "$(dirname "$0")" && pwd); ROOT=$(cd "$HERE/../../../.." && pwd); W=$(realpath -m "$2"); B=sd06-bucket
case $1 in
build)
  mkdir -p "$W/bin"; cd "$ROOT/services/core-engine"
  echo "{\"Replace\":{\"$PWD/cmd/sd06-vendor/main.go\":\"$W/vendor.go\"}}" > "$W/overlay.json"
  sed '1d' "$HERE/vendor.go" > "$W/vendor.go"
  go build -overlay "$W/overlay.json" -o "$W/bin/vendor" ./cmd/sd06-vendor
  go build -o "$W/bin/" ./cmd/core-engine ./cmd/cut-engine ./cmd/sound-mock
  H="ark.cn-beijing.volces.com ark-acg-cn-beijing.tos-cn-beijing.volces.com $B.tos-cn-beijing.volces.com"
  openssl req -x509 -newkey rsa:2048 -nodes -days 30 -keyout "$W/key.pem" -out "$W/cert.pem" -subj /CN=sd06 \
    -addext "subjectAltName=$(for h in $H; do printf 'DNS:%s,' $h; done | sed 's/,$//')" 2>/dev/null
  IP=${3:-127.0.0.1}; echo "$IP" > "$W/ip"; printf '127.0.0.1 localhost\n%s %s\n' "$IP" "$H" > "$W/hosts" ;;
run)
  shift 2
  exec unshare -m bash -c 'mount --bind "$0/hosts" /etc/hosts; export SSL_CERT_FILE="$0/cert.pem"; unset HTTPS_PROXY HTTP_PROXY https_proxy http_proxy; exec "$@"' "$W" "$@" ;;
esac
