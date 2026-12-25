#!/usr/bin/env python3
"""量字幕偏差用的素材：把真人声按停顿剪成一句一句，隔着纯静音放到已知的时刻。用法 python3 onset-media.py <16k 单声道 wav> <输出目录>
truth.json 是每句的开口时刻（秒）：这一句里第一次超过 -46 dB 的 5 毫秒。"""
import json, subprocess, sys, wave
import numpy as np
src, out = sys.argv[1:3]
w = wave.open(src); sr = w.getframerate(); x = np.frombuffer(w.readframes(w.getnframes()), np.int16).astype(np.float64) / 32768
hop = sr // 200; lv = np.sqrt(np.maximum(1e-12, (x[: len(x) // hop * hop].reshape(-1, hop) ** 2).mean(1)))
quiet = lv < 0.012; runs = []; i = 0
while i < len(quiet):
    j = i
    while j < len(quiet) and quiet[j] == quiet[i]: j += 1
    if quiet[i] and j - i >= 24: runs.append((i, j))
    i = j
parts = []
for (a, b), (c, d) in zip(runs, runs[1:]):
    n = (c - b) / 200
    if 1.2 <= n <= 6.5: parts.append(x[max(0, b * hop - sr // 50): c * hop + sr // 50])
parts = parts[:16]; buf = [np.zeros(int(sr * 0.713))]; at = len(buf[0]); truth = []
for k, p in enumerate(parts):
    p = p.copy(); f = sr // 200; p[:f] *= np.linspace(0, 1, f); p[-f:] *= np.linspace(1, 0, f)
    e = np.sqrt((p[: len(p) // hop * hop].reshape(-1, hop) ** 2).mean(1)); truth.append((at + int(np.argmax(e > 0.005)) * hop) / sr)
    gap = np.zeros(int(sr * (0.61 + 0.137 * (k % 5)))); buf += [p, gap]; at += len(p) + len(gap)
y = np.concatenate(buf); y = y / np.abs(y).max() * 0.8; o = wave.open(out + '/onset.wav', 'w'); o.setparams((1, 2, sr, 0, 'NONE', '')); o.writeframes((y * 32767).astype(np.int16).tobytes()); o.close()
subprocess.check_call(['ffmpeg', '-v', 'error', '-y', '-f', 'lavfi', '-i', f'color=0x203040:s=640x360:r=25:d={len(y)/sr}', '-i', out + '/onset.wav', '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '160k', '-ar', '48000', out + '/onset.mp4'])
json.dump(truth, open(out + '/truth.json', 'w')); print(len(truth), '句', round(len(y) / sr, 1), '秒')
