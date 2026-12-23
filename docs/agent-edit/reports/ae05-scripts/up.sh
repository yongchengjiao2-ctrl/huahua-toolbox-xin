#!/bin/bash
# 走查环境：假上游 + 正式的一键启动脚本。程序不做任何改动，只用代理和自签证书把 *.test 域名接到本机。
# 用法 bash up.sh <工作目录>，再启动同一目录就是重启；bash up.sh <工作目录> stop 停止。要从空数据开始就换一个新目录。
# HH_FAKE 换另一个假上游脚本。
# 需要先编译好两个程序，用 HH_BIN 指明所在目录（默认 .local-data/agent-edit/bin）。
W=$(mkdir -p "$1" && cd "$1" && pwd) || exit 1; H=$(cd "$(dirname "$0")" && pwd); R=$(cd "$H/../../../.." && pwd)
for f in run fake; do [ -s "$W/$f.pid" ] && kill "$(cat "$W/$f.pid")" 2>/dev/null; : > "$W/$f.pid"; done; sleep 1.5
[ "$2" = stop ] && exit 0
if [ ! -f "$W/srv.pem" ]; then ( cd "$W"
  openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.pem -days 30 -subj "/CN=AE05 local CA"
  openssl req -newkey rsa:2048 -nodes -keyout srv.key -out srv.csr -subj "/CN=api.demo-model.test"
  echo "subjectAltName=DNS:api.demo-model.test" > ext; openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out srv.pem -days 30 -extfile ext ) 2>/dev/null; fi
mkdir -p "$W/data/bin"
# 重启时不指定 HH_BIN，就继续用这个目录里原来的程序
if [ -n "$HH_BIN" ] || [ ! -x "$W/data/bin/cut-engine" ]; then cp "${HH_BIN:-$R/.local-data/agent-edit/bin}"/{core,cut}-engine "$W/data/bin/" || exit 1; fi
setsid node "${HH_FAKE:-$H/fake-upstream.cjs}" "$W" > "$W/fake.log" 2>&1 & echo $! > "$W/fake.pid"
export HTTPS_PROXY=http://127.0.0.1:19100 NO_PROXY=127.0.0.1,localhost SSL_CERT_FILE="$W/ca.pem" HUAHUA_AGENT_DATA="$W/data"; unset HTTP_PROXY http_proxy https_proxy
setsid bash "$R/scripts/start-agent-edit.sh" --no-open --skip-build > "$W/run.log" 2>&1 & echo $! > "$W/run.pid"
for i in $(seq 60); do grep -q 启动好了 "$W/run.log" && { echo ready; exit 0; }; sleep .5; done; tail -5 "$W/run.log"; exit 1
