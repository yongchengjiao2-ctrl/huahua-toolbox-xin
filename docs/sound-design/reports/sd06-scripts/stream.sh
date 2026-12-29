#!/bin/bash
# stream 走查反复跑。用法 stream.sh <cut-engine> <输出目录> <总次数> <同时几个>
cd "$(dirname "$0")/../../../../apps/huahua-cut-ui"; mkdir -p "$2"; export VW=1280 VH=720 E=$1 O=$2
seq "$3" | xargs -P "$4" -I{} bash -c 'timeout 200 node scripts/mcp-stream.mjs "$E" dist "$O/s{}" > "$O/{}.log" 2>&1; echo "$? 第{}次"'
