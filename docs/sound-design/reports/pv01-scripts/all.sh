#!/bin/bash
# 跑全部组合。用法 bash all.sh <名字> <工作目录> <端口> <素材> <结果目录> [组合…]；组合写成 basic-local-full
cd "$(dirname "$0")"; N=$1 W=$2 P=$3 M=$4 O=$5; shift 5; mkdir -p "$O"
for c in ${@:-basic-local-full basic-local-jump mixed-local-full basic-nas-full mixed-nas-full basic-local-loop}; do IFS=- read -r k n w <<< "$c"; timeout 700 node measure.cjs "$W" "$P" "$M" $k $n $w "$O/$N-$c.json"; done
