#!/usr/bin/env python3
"""HC-27：把 Logo 小猫正脸 huahua-face-cut-256.png 去掉外圈的棕色毛边，转成透明 WebP。
用法：python3 make-cat.py <输入.png> <输出.webp>
"""
import sys
import numpy as np
from PIL import Image, ImageFilter

src, out = sys.argv[1:3]
a = np.array(Image.open(src).convert("RGBA")).astype(float)
rgb, alpha = a[..., :3], a[..., 3]
r, g, b = rgb[..., 0], rgb[..., 1], rgb[..., 2]
inside = alpha > 250
# 从外往里剥：只剥挨着外部的深棕色毛边，遇到浅黄描边或脸颊就停，脸里面的深色不受影响。
fringe = (r < 226) & (b < 128) | (r + g + b < 430)
for _ in range(14):
    o = ~inside
    near = o.copy()
    near[1:] |= o[:-1]; near[:-1] |= o[1:]; near[:, 1:] |= o[:, :-1]; near[:, :-1] |= o[:, 1:]
    peel = near & inside & fringe
    if not peel.any():
        break
    inside &= ~peel
# 再收 1px，去掉和毛边混过色的那一圈。
o = ~inside
edge = o.copy()
edge[1:] |= o[:-1]; edge[:-1] |= o[1:]; edge[:, 1:] |= o[:, :-1]; edge[:, :-1] |= o[:, 1:]
inside &= ~edge
# 轮廓放大后平滑再缩回，得到干净的抗锯齿边。
h, w = inside.shape
k = 8
m = Image.fromarray((inside * 255).astype("uint8")).resize((w * k, h * k), Image.BICUBIC).filter(ImageFilter.GaussianBlur(k * 1.6))
m = np.clip((np.array(m).astype(float) - 118) * 12, 0, 255).astype("uint8")
soft = np.array(Image.fromarray(m).resize((w, h), Image.LANCZOS)).astype(float)
# 轮廓外的颜色用最近的里层颜色往外铺，半透明像素就不会带出棕色。
known, fill = inside.copy(), rgb.copy()
for _ in range(10):
    acc, cnt = np.zeros_like(fill), np.zeros((h, w))
    for dy in (-1, 0, 1):
        for dx in (-1, 0, 1):
            if dy or dx:
                s = np.roll(known, (dy, dx), (0, 1))
                acc += np.roll(fill, (dy, dx), (0, 1)) * s[..., None]
                cnt += s
    new = ~known & (cnt > 0)
    fill[new] = acc[new] / cnt[new][:, None]
    known |= new
fill[~known] = 0
img = Image.fromarray(np.dstack([fill, soft]).round().clip(0, 255).astype("uint8"), "RGBA")
img.save(out, "WEBP", quality=92, alpha_quality=100, method=6)
