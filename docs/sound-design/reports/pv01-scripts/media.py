#!/usr/bin/env python3
"""造测量用的 25 个素材。每一帧画面中间有一条黑白码，写着「第几个素材、第几帧」，测量脚本从播放器画面上读回来，
就知道这一刻真正显示的是哪一帧。用法 python3 media.py <输出目录>（已有的不重做）"""
import os, subprocess, sys
from concurrent.futures import ThreadPoolExecutor
O = sys.argv[1]; os.makedirs(O, exist_ok=True)
FF = ["ffmpeg", "-nostdin", "-v", "error", "-y"]
def cells(mid, n):
    data = [(mid >> i) & 1 for i in range(5)] + [(n >> i) & 1 for i in range(12)]
    v = sum(b << i for i, b in enumerate(data)); chk = 0
    while v: chk ^= v & 15; v >>= 4
    return [1] + data + [(chk >> i) & 1 for i in range(4)] + [1, 0]
def video(name, mid, w, h, fps, sec, codec, gop, vfr=False):
    out = f"{O}/{name}.mp4"
    if os.path.exists(out): return
    n = int(fps * sec); strip = b"".join(bytes(235 if c else 16 for c in cells(mid, i)) for i in range(n))
    bw, bh = w * 3 // 4 // 24 * 24, h // 12 // 2 * 2
    f = f"[1:v]noise=alls=5:allf=t,hue=h={mid*27}[a];[0:v]scale={bw}:{bh}:flags=neighbor,format=yuv420p[b];[a][b]overlay=(W-w)/2:(H-h)/2"
    # 可变帧率：在 60 帧的画面里丢掉一部分，每秒留 20–60 帧不等
    if vfr: f += ",select='if(lt(mod(t,3),1),1,if(lt(mod(t,3),2),not(mod(n,2)),not(mod(n,3))))'"
    rate = "45M" if h > 1080 else "14M" # 手机、相机常见的码率
    enc = {"h264": ["-c:v", "libx264", "-preset", "superfast", "-b:v", rate, "-maxrate", rate, "-bufsize", rate], "h265": ["-c:v", "libx265", "-preset", "ultrafast", "-b:v", rate, "-tag:v", "hvc1", "-x265-params", "log-level=error"]}[codec]
    tmp = out + ".tmp.mp4"
    subprocess.run([*FF[:1], "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "gray", "-s", "24x1", "-r", str(fps), "-i", "-", "-f", "lavfi", "-i", f"testsrc2=s={w}x{h}:r={fps}:d={sec}",
        "-f", "lavfi", "-i", f"sine=f={200+mid*37}:b=2:r=48000:d={sec}", "-filter_complex", f + "[v]", "-map", "[v]", "-map", "2:a", *enc, "-g", str(gop), "-pix_fmt", "yuv420p",
        *(["-fps_mode", "vfr"] if vfr else []), "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart" if mid % 2 else "0", tmp], input=strip, check=True)
    os.rename(tmp, out)
jobs = [(f"高清{i:02d}", i, 1920, 1080, 24, 24, "h264", 48 if i % 2 else 250) for i in range(1, 13)]
jobs += [("可变帧率", 13, 1920, 1080, 60, 24, "h264", 250, True), ("超清01", 14, 3840, 2160, 24, 20, "h264", 250), ("超清02", 15, 3840, 2160, 24, 20, "h264", 48),
         ("高清265", 16, 1920, 1080, 24, 24, "h265", 250), ("超清265", 17, 3840, 2160, 24, 16, "h265", 250)]
with ThreadPoolExecutor(2) as ex: list(ex.map(lambda j: video(*j), jobs))
def one(name, *a):
    if not os.path.exists(f"{O}/{name}"): subprocess.run([*FF, *a, f"{O}/{name}"], check=True)
one("音乐01.wav", "-f", "lavfi", "-i", "aevalsrc='0.2*sin(2*PI*330*t)|0.2*sin(2*PI*440*t)':d=60:s=48000")
one("音乐02.mp3", "-f", "lavfi", "-i", "aevalsrc='0.2*sin(2*PI*(300+20*mod(t,7))*t)':d=60:s=48000", "-b:a", "192k")
for i in range(1, 5): one(f"音效{i:02d}.wav", "-f", "lavfi", "-i", f"anoisesrc=d=3:c=pink:a=0.3:seed={i}")
for i, c in ((1, "0x40a0e0"), (2, "0xe0a040")): one(f"图片{i:02d}.png", "-f", "lavfi", "-i", f"color={c}:s=1920x1080:d=1", "-frames:v", "1")
