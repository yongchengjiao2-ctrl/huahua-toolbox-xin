#!/usr/bin/env bash
# HC-26：用仓库里的三份网关配置原文件起容器。用法：gateway-up.sh <后端在宿主机的端口>
# huahua-server 是一个纯 TCP 转发容器，指向宿主机上的后端，这样容器内 DNS、配置文件都不用改。
set -euo pipefail
R="$(cd "$(dirname "$0")/../../../.." && pwd)"; W="${WORK:?临时目录}"; P="$1"
docker rm -f hc26-ng hc26-us hc26-aws huahua-server >/dev/null 2>&1 || true
docker network create hc26 >/dev/null 2>&1 || true
cat > "$W/tcp.conf" <<X
events {}
stream { server { listen 8080; proxy_timeout 3600s; proxy_pass host.docker.internal:$P; } }
X
docker run -d --name huahua-server --network hc26 --add-host host.docker.internal:host-gateway -v "$W/tcp.conf:/etc/nginx/nginx.conf:ro" nginx:1.27-alpine >/dev/null
docker run -d --name hc26-ng --network hc26 -p 8088:80 -v "$R/deploy/server/nginx.conf:/etc/nginx/conf.d/default.conf:ro" nginx:1.27-alpine >/dev/null
docker run -d --name hc26-us --network hc26 -p 8443:8443 -e HUAHUA_DOMAIN=https://hh.internal:8443 -v "$R/deploy/us-server/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2-alpine >/dev/null
docker run -d --name hc26-aws --network hc26 -p 9443:9443 -e HUAHUA_DOMAIN=https://hh.internal:9443 -v "$R/deploy/aws-us-east-2/Caddyfile.aws:/etc/caddy/Caddyfile:ro" caddy:2-alpine >/dev/null
sleep 4
docker exec hc26-ng nginx -v; docker exec hc26-ng nginx -t; for c in us aws; do docker exec hc26-$c caddy version; docker exec hc26-$c caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile 2>&1 | tail -1; docker cp hc26-$c:/data/caddy/pki/authorities/local/root.crt "$W/$c.crt" 2>/dev/null; done
