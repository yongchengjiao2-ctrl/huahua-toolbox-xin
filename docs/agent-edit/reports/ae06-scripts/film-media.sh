#!/bin/bash
# 合成走查素材。用法 bash film-media.sh <输出目录>
O=$(mkdir -p "$1" && cd "$1" && pwd); H=$(cd "$(dirname "$0")" && pwd); S="$H/../../../../apps/workspace-web/yingce-canvas/short-drama-styles"
node -e '
const {takes,covers,LENGTH,VOICE,script}=require(process.argv[1]);const fs=require("fs");fs.writeFileSync(process.argv[2]+"/第1集剧本.md",script);
const pics=["palace-hanfu","neo-chinese","film-noir","era-nostalgia","cg-realistic","isekai-anime"];
const row=(name,pic,color,flaw,freq)=>console.log([name,pic,"0x"+color.map(v=>v.toString(16).padStart(2,"0")).join(""),flaw||"-",freq,LENGTH,...VOICE].join("|"));
for(const t of takes)row(t.name,pics[t.scene-1],t.color,t.flaw,t.freq);
row(covers[0].name,"nature-healing",covers[0].color,"cover",0);row(covers[1].name,"cyberpunk-neon",covers[1].color,"cover",0);' "$H/film-data.cjs" "$O" | while IFS='|' read -r name pic color flaw freq len a b; do
  (
  fx="zoompan=z='1+0.0012*on':d=1:x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2':s=720x1280:fps=25"
  case $flaw in
    blur) fx="$fx,boxblur=14:3" ;;
    bright) fx="$fx,eq=brightness=0.45:contrast=0.7" ;;
    still) fx="$fx,loop=loop=-1:size=1:start=0,setpts=N/25/TB" ;;
    black) fx="$fx,drawbox=c=black:t=fill" ;;
  esac
  fx="$fx,drawbox=x=0:y=0:w=720:h=24:c=$color:t=fill"; [ $flaw = black ] && fx="$fx,drawbox=c=black:t=fill"
  snd="sine=frequency=$freq:sample_rate=48000:duration=$len,volume='2.4*between(t,$a,$b)':eval=frame"; [ $flaw = cover ] && snd="anullsrc=r=48000:cl=mono"
  ffmpeg -nostdin -loglevel error -y -loop 1 -framerate 25 -i "$S/$pic.jpg" -f lavfi -i "$snd" -t $len -vf "scale=1440:2560:force_original_aspect_ratio=increase,crop=1440:2560,$fx,format=yuv420p" -r 25 -c:v libx264 -preset veryfast -crf 16 -c:a aac -b:a 160k "$O/$name.mp4" || echo "失败 $name"
  ) & while [ "$(jobs -r | wc -l)" -ge 4 ]; do sleep .1; done
done; wait; ls "$O"
