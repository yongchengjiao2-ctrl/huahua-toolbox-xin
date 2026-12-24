#!/bin/bash
# 走查素材。用法 bash media.sh <目录>
mkdir -p "$1/多" "$1/夹一/里" "$1/夹二" && cd "$1" || exit 1
v() { ffmpeg -nostdin -v error -f lavfi -i "color=$2:size=640x360:rate=25:duration=$3" -f lavfi -i "sine=$4:duration=$3" -shortest -c:v libx264 -preset ultrafast -pix_fmt yuv420p -y "$1"; }
v 甲.mp4 0x7a3b2e 4 300; v 乙.mp4 0x2e5a7a 4 400; v 丙.mp4 0x3f7a2e 4 500; v 夹一/海边.mp4 0x20808a 3 330; v 夹一/里/早上.mp4 0x8a6a20 3 440; v 夹二/街口.mp4 0x6a2a7a 3 350
ffmpeg -nostdin -v error -f lavfi -i sine=220:duration=5 -y 音乐.wav
for i in $(seq -w 1 32); do ffmpeg -nostdin -v error -f lavfi -i "color=0x$(printf '%02x%02x%02x' $((40+10#$i*5)) $((180-10#$i*4)) 120):size=320x180" -frames:v 1 -y "多/图$i.png"; done
