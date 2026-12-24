#!/bin/bash
# 蒙版走查用的素材。用法 bash media.sh <目录> <仓库根目录>
mkdir -p "$1"; R=$2/apps/workspace-web/yingce-canvas/short-drama-styles; cd "$1" || exit 1
mapfile -t P < <(ls "$R"/*.jpg | head -2)
x() { ffmpeg -nostdin -v error -y "$@" -c:v libx264 -preset veryfast -pix_fmt yuv420p; }
for i in 0 1; do ffmpeg -nostdin -v error -y -loop 1 -i "${P[$i]}" -t 8 -vf "scale=1280:720:force_original_aspect_ratio=increase,crop=1280:720,fps=25" -c:v libx264 -preset veryfast -pix_fmt yuv420p 实拍$i.mp4 & done
ffmpeg -nostdin -v error -y -f lavfi -i "color=white:s=1280x720:r=25:d=8" -c:v libx264 -pix_fmt yuv420p 白.mp4 &
ffmpeg -nostdin -v error -y -f lavfi -i "color=0x404040:s=1280x720:r=25:d=30" -c:v libx264 -pix_fmt yuv420p 灰.mp4 &
ffmpeg -nostdin -v error -y -f lavfi -i "testsrc2=s=1920x1080:r=25:d=20" -c:v libx264 -preset veryfast -pix_fmt yuv420p 动.mp4 & wait; ls
