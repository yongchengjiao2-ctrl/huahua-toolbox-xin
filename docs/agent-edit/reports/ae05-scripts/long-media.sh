#!/bin/bash
# 造一个两小时的测试视频：前面是动态测试图；最后一分钟按颜色和音调分段，方便核对剪的是不是结尾。
# 1:59:00 白 200Hz（30 秒）→ 1:59:30 红 500Hz → 1:59:40 绿 900Hz → 1:59:50 蓝 1500Hz。用法 bash long-media.sh <输出目录>
set -e; mkdir -p "$1"; cd "$1"
v() { ffmpeg -v error -y -f lavfi -i "$1" -t "$2" -r 25 -c:v libx264 -preset ultrafast -crf 34 -pix_fmt yuv420p -g 50 -video_track_timescale 12800 "$3.mp4"; }
v "testsrc2=s=1280x720:r=25" 60 a & v "color=white:s=1280x720:r=25" 30 w & v "color=red:s=1280x720:r=25" 10 r & v "color=green:s=1280x720:r=25" 10 g & v "color=blue:s=1280x720:r=25" 10 b & wait
{ for i in $(seq 119); do echo "file a.mp4"; done; for x in w r g b; do echo "file $x.mp4"; done; } > list.txt
# 整条音轨一次编码，时间才和画面严格对齐
ffmpeg -v error -y -f lavfi -i "aevalsrc='if(lt(t,7140),(0.2+0.5*abs(sin(t/3)))*sin(2*PI*330*t),0.5*sin(2*PI*t*(200+300*gte(t,7170)+400*gte(t,7180)+600*gte(t,7190))))':s=48000:d=7200" -c:a aac -b:a 96k sound.m4a
ffmpeg -v error -y -f concat -i list.txt -i sound.m4a -map 0:v -map 1:a -c copy -movflags +faststart -t 7200 两小时录像.mp4; ffprobe -v error -show_entries format=duration,size -of csv=p=0 两小时录像.mp4
