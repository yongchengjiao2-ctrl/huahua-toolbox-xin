#!/usr/bin/env bash
# HC-09 端到端准备：注册账号、在工具箱建花花团队、站长发团队积分、席位设管理员。
set -euo pipefail
B=${BASE:-http://127.0.0.1:18790}
j() { python3 -c "import sys,json; d=json.load(sys.stdin); print(eval(sys.argv[1]))" "$1"; }
reg() { curl -s -X POST $B/api/v1/auth/register -H 'Content-Type: application/json' -d "{\"username\":\"$1\",\"password\":\"$2\",\"displayName\":\"$3\"}"; }
ADMIN=$(curl -s -X POST $B/api/v1/auth/admin-setup -H 'Content-Type: application/json' -d '{"username":"zhanzhang","password":"Admin-pass-2026","displayName":"站长"}')
AT=$(echo "$ADMIN" | j 'd.get("token","")')
A=$(reg hh_alice Alice-pass-2026 爱丽丝); AT1=$(echo "$A" | j 'd["token"]'); AID=$(echo "$A" | j 'd["user"]["id"]')
Bo=$(reg hh_bob Bob-pass-2026 鲍勃); BID=$(echo "$Bo" | j 'd["user"]["id"]')
C=$(reg hh_carol Carol-pass-2026 卡萝); CID=$(echo "$C" | j 'd["user"]["id"]')
echo "alice=$AID bob=$BID carol=$CID"
T=$(curl -s -X POST $B/api/v1/teams/create -H "Authorization: Bearer $AT1" -H 'Content-Type: application/json' -d '{"name":"星河工作室","description":"HC-09 联调团队"}')
TID=$(echo "$T" | j 'd["team"]["id"]'); echo "team=$TID"
curl -s -X POST $B/api/v1/teams/members/add -H "Authorization: Bearer $AT1" -H 'Content-Type: application/json' -d "{\"teamId\":\"$TID\",\"memberUsername\":\"hh_bob\"}" | j 'd.get("ok")'
curl -s -X POST $B/api/v1/teams/members/add -H "Authorization: Bearer $AT1" -H 'Content-Type: application/json' -d "{\"teamId\":\"$TID\",\"memberUsername\":\"hh_carol\",\"monthlyLimitPoints\":50}" | j 'd.get("ok")'
curl -s -X POST $B/api/v1/admin/teams/grant -H "Authorization: Bearer $AT" -H 'Content-Type: application/json' -d "{\"teamId\":\"$TID\",\"points\":1000,\"note\":\"HC-09 联调发放\"}" | j 'd.get("ok", d)'
# 工具箱团队席位：给鲍勃一个绑定账号的“管理员”席位
curl -s -X POST $B/api/v1/team/enable -H "Authorization: Bearer $AT1" -H 'Content-Type: application/json' -d '{"name":"星河工作室"}' | j 'd.get("ok", d)'
curl -s -X POST $B/api/v1/team/members -H "Authorization: Bearer $AT1" -H 'Content-Type: application/json' -d "{\"displayName\":\"鲍勃\",\"role\":\"admin\",\"boundUserId\":\"$BID\"}" | j 'd.get("ok", d)'
echo "TEAM_ID=$TID"
