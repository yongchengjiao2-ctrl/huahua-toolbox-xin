# 比对预览 p*.png 和成片 e*.png 的颜色。用法 python3 compare.py <目录>；差别大的另存 d*.png（左预览、中成片、右差别放大 4 倍）
import json, subprocess, sys
import numpy as np
O = sys.argv[1]
w, h = map(int, subprocess.check_output(["ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", f"{O}/p0.png"]).decode().split(","))
def load(k):
    raw = subprocess.check_output(["ffmpeg", "-nostdin", "-v", "error", "-start_number", "0", "-i", f"{O}/{k}%d.png", "-vf", "format=rgb24", "-f", "rawvideo", "-"])
    return np.frombuffer(raw, np.uint8).reshape(-1, h, w, 3)
PS, ES = load("p"), load("e")
def soft(a, n=4):  # 按 n×n 小块取平均：两边的缩放算法不同，单个像素会有出入
    h, w = a.shape[0] // n * n, a.shape[1] // n * n
    return a[:h, :w].reshape(h // n, n, w // n, n, 3).mean((1, 3))
bad = 0
for i, (name, o) in enumerate(json.load(open(f"{O}/cases.json"))):
    p, e = PS[i].astype(np.int32), ES[i].astype(np.int32)
    n = 16 if o.get("noise") else 4
    d = np.abs(soft(p, n) - soft(e, n))
    mean, far = d.mean(), (d.max(2) > 24).mean() * 100
    tint = np.abs(soft(p, 40) - soft(e, 40)).max()  # 按 40×40 大块取平均再找最大：整块轻微偏色，全画面平均会摊薄看不出来。不加特效的原片就有 3.7～4.9（解码取色不同，多在蓝色）
    text, ok = f"平均差 {mean:.2f}，差得多的小块 {far:.2f}%，最大一块偏色 {tint:.1f}", tint <= o.get("tint", 7.5) and mean <= o.get("tol", 1.6) and far <= 1.3
    if o.get("noise"):  # 颗粒每帧随机，只比轻重：相邻像素的起伏
        r = lambda a: np.abs(np.diff(a, axis=1)).mean()
        text += f"，颗粒轻重 {r(p):.1f} / {r(e):.1f}"; ok = ok and 0.6 < r(p) / r(e) < 2.3  # 成片压缩会磨掉一部分颗粒
    bad += not ok
    print("✓" if ok else "✗", f"{i} {name}：{text}", flush=True)
    if not ok:
        out = np.concatenate([p, e, np.clip(np.abs(p - e) * 4, 0, 255)], 1).astype(np.uint8)
        subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{out.shape[1]}x{out.shape[0]}", "-i", "-", f"{O}/d{i}.png"], input=out.tobytes())
print("全部通过" if not bad else f"{bad} 项不过"); sys.exit(bad > 0)
