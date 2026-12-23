#!/bin/bash
# 本机演示环境：后台 :18661、剪辑引擎 :18688，数据全放 /tmp/hh（可重复执行，每次从空数据开始）
R=$(cd "$(dirname "$0")/../../../.." && pwd)
for p in core cut; do [ -f /tmp/hh/$p.pid ] && kill "$(cat /tmp/hh/$p.pid)" 2>/dev/null; done; sleep 0.5
rm -rf /tmp/hh/data /tmp/hh/cut
cd "$R"
# 演示用一次性密钥；上游是 https://mock.invalid，不会真的调用模型
HUAHUA_CUT_BILLING=1 HUAHUA_MASTER_KEY=$(python3 -c 'import secrets;print(secrets.token_hex(32))') HUAHUA_ADMIN_USER=siteadmin HUAHUA_ADMIN_PASSWORD='Admin@2026x' nohup /tmp/hh/core-engine --mode server --addr 127.0.0.1:18661 --data-dir /tmp/hh/data \
  --web-dir apps/workspace-web --website-dir apps/website --admin-dir apps/webmaster-admin --plugins-dir plugins > /tmp/hh/core.log 2>&1 & echo $! > /tmp/hh/core.pid
nohup /tmp/hh/cut-engine --data /tmp/hh/cut --ui "$R/apps/huahua-cut-ui/dist" > /tmp/hh/cut.log 2>&1 & echo $! > /tmp/hh/cut.pid
for i in $(seq 40); do curl -sf -o /dev/null http://127.0.0.1:18661/admin/ && [ -f /tmp/hh/cut/engine.json ] && break; sleep 0.25; done
python3 "$R/docs/agent-edit/reports/ae01-scripts/seed.py"
