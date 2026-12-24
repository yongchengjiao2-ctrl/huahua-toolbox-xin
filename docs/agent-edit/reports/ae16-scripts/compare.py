# 比对预览 p*.png 和成片 e*.png。用法 python3 compare.py <目录> <一个预览像素合多少成片像素>
import json, subprocess, sys
import numpy as np
O, K = sys.argv[1], float(sys.argv[2])
def load(f):
    w, h = map(int, subprocess.check_output(["ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", f]).decode().split(","))
    return np.frombuffer(subprocess.check_output(["ffmpeg", "-nostdin", "-v", "error", "-i", f, "-vf", "format=gray", "-f", "rawvideo", "-"]), np.uint8).reshape(h, w).astype(int)
def grow(m, r):  # 圆形膨胀
    out = m.copy(); H, W = m.shape
    for dy in range(-int(r), int(r) + 1):
        for dx in range(-int(r), int(r) + 1):
            if dx * dx + dy * dy <= r * r:
                out[max(0, dy):H + min(0, dy), max(0, dx):W + min(0, dx)] |= m[max(0, -dy):H + min(0, -dy), max(0, -dx):W + min(0, -dx)]
    return out
bad = 0
for i, name in enumerate(json.load(open(f"{O}/cases.json"))):
    p, e = load(f"{O}/p{i}.png"), load(f"{O}/e{i}.png")
    mid = (int(np.percentile(e, 0.5)) + int(np.percentile(e, 99.5))) / 2
    a, b = p > mid, e > mid
    edge = 9
    for r in (0, 1, 1.42, 2, 3, 5):  # 一方在分界的这一边，另一方在 r 像素内也得有这一边
        if not ((a & ~grow(b, r)) | (b & ~grow(a, r)) | (~a & ~grow(~b, r)) | (~b & ~grow(~a, r))).any():
            edge = r; break
    soft = np.abs(p - e)[~(grow(b, 3) & grow(~b, 3))] if "羽化" not in name else np.abs(p - e)
    feather = "羽化" in name  # 羽化没有硬边，1/255 的亮度差在宽过渡里就是好几个像素，所以只比亮度
    ok = (np.percentile(soft, 99.9) <= 4 if feather else edge * K <= 2 and np.percentile(soft, 99.9) <= 8) and 5 < b.mean() * 100 < 98 and e.min() > 40
    bad += not ok
    print("✓" if ok else "✗", f"{name}：边界最多差 {edge * K:.1f} 成片像素；{'过渡' if '羽化' in name else '其余'}亮度差 99.9% 在 {np.percentile(soft, 99.9):.0f}/255 内；最暗 {e.min()}（灰底 64，黑是 16 以下）")
print("全部通过" if not bad else f"{bad} 项不过"); sys.exit(bad > 0)
