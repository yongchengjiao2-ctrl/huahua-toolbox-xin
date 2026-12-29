#!/bin/bash
# 第一次打开就播：每次都用全新的数据目录（没有任何缓存），刚导入就从头播。
# 用法 bash fresh.sh <名字> <工作目录> <端口> <cut-engine> <dist> <素材> <结果目录> <basic|mixed|long> <full|part|jump> <次数>
cd "$(dirname "$0")"; N=$1 W=$2 P=$3 E=$4 D=$5 M=$6 O=$7; mkdir -p "$O"
for i in $(seq "${10}"); do [ -f "$W/pid" ] && kill "$(cat "$W/pid")" 2>/dev/null; sleep 1; rm -rf "$W/data" "$W"/project-*.json; mkdir -p "$W/media"; touch "$W/media/ok"; bash ../../../agent-edit/reports/ae10-scripts/up.sh "$W" "$P" "$E" "$D"
timeout 300 node measure.cjs "$W" "$P" "$M" "$8" local "$9" "$O/$N-$8-$9-$i.json"; done; kill "$(cat "$W/pid")"
