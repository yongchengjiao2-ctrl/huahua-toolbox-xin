#!/bin/bash
# 成片走查环境：在 ae05-scripts/up.sh 上加两个火山方舟域名的本机证书，并在 /etc/hosts 里把它们指到本机（要 root，stop 时去掉）。
# 用法 bash film-up.sh <工作目录> [stop]
H=$(cd "$(dirname "$0")" && pwd); W=$(mkdir -p "$1" && cd "$1" && pwd); A="ark.cn-beijing.volces.com ark-acg-cn-beijing.tos-cn-beijing.volces.com"
grep -v '# ae06-film' /etc/hosts > "$W/hosts" && cat "$W/hosts" > /etc/hosts
[ "$2" = stop ] || echo "127.0.0.1 $A # ae06-film" >> /etc/hosts
if [ ! -f "$W/srv.pem" ]; then ( cd "$W"
  openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.pem -days 30 -subj "/CN=AE06 local CA"
  openssl req -newkey rsa:2048 -nodes -keyout srv.key -out srv.csr -subj "/CN=api.demo-model.test"
  echo "subjectAltName=DNS:api.demo-model.test$(for d in $A; do printf ',DNS:%s' "$d"; done)" > ext; openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out srv.pem -days 30 -extfile ext ) 2>/dev/null; fi
HH_FAKE="$H/film-upstream.cjs" exec bash "$H/../ae05-scripts/up.sh" "$W" $2
