#!/bin/bash
# 把以前的走查都跑一遍，同时最多 3 个；mcp-stream 量的是流畅度，最后单独跑，机器忙时结果不算数。用法 bash regress.sh <仓库> <cut-engine> <界面 dist> <工作目录> <宽> <高> [只跑名字含有它的]
R=$1 E=$2 D=$3 W=$4 S=$R/docs/agent-edit/reports; export VW=$5 VH=$6; mkdir -p $W/m9 $W/m12 $W/m14 $W/m15 $W/m16 $W/log $W/s
[ -f $W/ready ] || { (bash $S/ae09-scripts/media.sh $W/m9; bash $S/ae14-scripts/media.sh $W/m14; bash $S/ae16-scripts/media.sh $W/m16 $R) >$W/log/media 2>&1; for x in 甲:0x7a3b2e 乙:0x2e5a7a 丙:0x3f7a2e; do ffmpeg -nostdin -v error -y -f lavfi -i "color=${x#*:}:s=640x360:r=30:d=6" -f lavfi -i sine=300:d=6 -shortest -c:v libx264 -preset ultrafast -pix_fmt yuv420p $W/m12/${x%:*}.mp4; done; touch $W/ready; }
ten() { P=$((19000 + RANDOM % 900)); bash $S/ae10-scripts/up.sh $W/ten$VW-$$ $P $E $D && node $S/ae10-scripts/walk.cjs $W/ten$VW-$$ $P $W/s/10; c=$?; kill $(cat $W/ten$VW-$$/pid); return $c; }
one() { case $1 in ae10) ten;; stream) node $R/apps/huahua-cut-ui/scripts/mcp-stream.mjs $E $D $W/s/11;; ae13t) node $S/ae13-scripts/tabs.cjs $E $D $W/m9 $W/s/13t;;
  ae12) node $S/ae12-scripts/walk.cjs $E $D $W/m12 $W/s/ae12;; ae09|ae13) node $S/$1-scripts/walk.cjs $E $D $W/m9 $W/s/$1;; ae14|ae15|ae16) node $S/$1-scripts/walk.cjs $E $D $W/m${1#ae} $W/s/$1;; esac; }
export -f ten one; export R E D W S
for t in ae09 ae10 ae12 ae13 ae13t ae14 ae15 ae16; do [[ $t == *$7* ]] && echo $t; done | xargs -P 3 -I{} bash -c 't0=$SECONDS; one {} > $W/log/{}-$VW 2>&1 && r=过 || r=不过; echo "$r {} $VW×$VH $SECONDS 秒"'
[[ stream == *$7* ]] && echo stream | xargs -I{} bash -c 't0=$SECONDS; one {} > $W/log/{}-$VW 2>&1 && r=过 || r=不过; echo "$r {} $VW×$VH $SECONDS 秒"'
