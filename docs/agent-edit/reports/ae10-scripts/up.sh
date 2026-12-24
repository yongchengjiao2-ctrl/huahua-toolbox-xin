#!/bin/bash
# 只起剪辑引擎（不用后台）。用法 bash up.sh <工作目录> <端口> <cut-engine> <界面 dist>；素材第一次运行时生成。停止：kill $(cat <工作目录>/pid)
set -e; mkdir -p "$1/media"; W=$(cd "$1" && pwd); M=$W/media; ff() { ffmpeg -nostdin -v error -y "$@"; }
if [ ! -f $M/ok ]; then
  ff -f lavfi -i testsrc2=s=720x1280:r=24:d=24 -f lavfi -i "aevalsrc='0.35*sin(2*PI*(220+25*t)*t)':d=24:s=48000" -shortest -c:v libx264 -preset veryfast -g 48 -pix_fmt yuv420p -c:a aac $M/有声.mp4
  ff -f lavfi -i "color=0x3050c0:s=720x1280:r=30:d=6" -c:v libx264 -pix_fmt yuv420p $M/无声.mp4
  ff -f lavfi -i "aevalsrc='0.25*sin(2*PI*(700+40*t)*t)':d=30:s=48000" $M/音乐.wav; touch $M/ok
fi
rm -f "$W/data/engine.json"; setsid "$3" --data "$W/data" --addr 127.0.0.1:$2 --ui "$4" > "$W/log" 2>&1 & echo $! > "$W/pid"
for _ in $(seq 60); do [ -f "$W/data/engine.json" ] && exit 0; sleep .2; done; tail "$W/log"; exit 1
