#!/bin/bash
# 走查用的素材。用法 bash media.sh <目录>
M=$1; mkdir -p "$M"/{剧组/第一天/早上,剧组/第二天,坏的,文档,散} && cd "$M" || exit 1
v() { ffmpeg -v error -f lavfi -i "color=$2:size=640x360:rate=25:duration=4" -f lavfi -i "sine=$3:duration=4" -shortest -c:v libx264 -preset ultrafast -pix_fmt yuv420p -y "$1"; }
v 散/甲.mp4 0x7a3b2e 300 & v 散/乙.mp4 0x2e5a7a 400 & v 散/丙.mp4 0x3f7a2e 500 & v 剧组/第一天/早上/海边.mp4 0x20808a 330 & v 剧组/第二天/街口.mp4 0x8a6a20 440 & wait
ffmpeg -v error -i 剧组/第二天/街口.mp4 -y 剧组/第二天/相机.mts
ffmpeg -v error -f lavfi -i sine=220:duration=4 -y 散/音乐.wav
echo 不是视频 > 坏的/坏片.mp4; : > 坏的/没拷完.mp4; touch -d '1 hour ago' 坏的/坏片.mp4; echo 说明 > 文档/说明.txt
