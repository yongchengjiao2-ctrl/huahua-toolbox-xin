"""核对 matrix.cjs 的产物：宽高、帧率、时长、音画同步、和预览像不像、剪映草稿字段；并拼一张总图。
用法 python3 check.py <输出目录> <总图.jpg>"""
import json, subprocess as sp, sys, os
from concurrent.futures import ThreadPoolExecutor
import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont
out, sheet = sys.argv[1:3]
D = {'16:9': (16, 9), '9:16': (9, 16), '1:1': (1, 1), '4:3': (4, 3), '3:4': (3, 4), '21:9': (64, 27)}
parts = [json.load(open(f'{out}/jobs-{k}.json')) for k in ('mp4', 'jy') if os.path.exists(f'{out}/jobs-{k}.json')]; data = {'at': next(p['at'] for p in parts if p.get('at'))}; jobs = [j for p in parts for j in p['jobs']]; bad = 0
def run(*a): return sp.run(a, capture_output=True).stdout
def size(r, short): a, b = D[r]; k = short / min(a, b); return round(a * k / 2) * 2, round(b * k / 2) * 2
def video(j):
    o, f = j['options'], j['output']; err = []
    p = json.loads(run('ffprobe', '-v', 'error', '-show_streams', '-show_format', '-of', 'json', f)); v = next(s for s in p['streams'] if s['codec_type'] == 'video'); a = next(s for s in p['streams'] if s['codec_type'] == 'audio')
    if (v['width'], v['height']) != size(o['ratio'], 720): err.append(f"宽高 {v['width']}x{v['height']}")
    if v['r_frame_rate'] != f"{o['fps']}/1" or int(v['nb_frames']) != 2 * o['fps']: err.append(f"帧率 {v['r_frame_rate']} 帧数 {v['nb_frames']}")
    for s in (v, a):
        if abs(float(s['duration']) - 2) > 0.03: err.append(f"{s['codec_type']} 时长 {s['duration']}")
    # 音画同步：每秒一声嘀配一次白闪。白闪在画面顶边中间，声音找起点
    w, h = v['width'], v['height']; g = np.frombuffer(run('ffmpeg', '-v', 'error', '-i', f, '-vf', 'scale=%d:%d,format=gray' % (w // 4 * 2 // 2, h // 4 * 2 // 2), '-f', 'rawvideo', '-'), np.uint8).reshape(-1, h // 4 * 2 // 2, w // 4 * 2 // 2).astype(float)
    k = (max if o['fit'] == 'crop' else min)(w / SW, h / SH); y = (h / 2 + (120 - 540) * k * UNIT) / h; x0 = g.shape[2] // 2; yy = int(y * g.shape[1]); lum = g[:, max(0, yy - 2):yy + 3, x0 - 2:x0 + 3].mean((1, 2)) if 0 < yy < g.shape[1] else None
    pcm = np.abs(np.frombuffer(run('ffmpeg', '-v', 'error', '-i', f, '-vn', '-ac', '1', '-ar', '48000', '-f', 's16le', '-'), np.int16) / 32768.0)
    beeps = [i / 48000 for i in np.flatnonzero(pcm > 0.1) if i == 0 or pcm[max(0, i - 9600):i].max(initial=0) <= 0.1]
    sync = '看不到闪光'
    if lum is not None:
        up = [i / o['fps'] for i in range(1, len(lum)) if lum[i] - lum[i - 1] > 25]
        off = [min((u - b for u in up), key=abs, default=9) for b in beeps if b > 0.1]; sync = '声画差 ' + '/'.join('%.0f' % (x * 1000) for x in off) + ' 毫秒'
        if not off or max(map(abs, off)) > 0.045: err.append('不同步')
    # 和预览比：4.2 秒，成片从第 3 秒开始
    pre = Image.open(f"{out}/{o['name']}-预览.png").convert('RGB'); T = data['t'] - 3
    raw = run('ffmpeg', '-v', 'error', '-ss', str(max(0, T - 0.4 / o['fps'])), '-i', f, '-frames:v', '1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-'); im = Image.frombytes('RGB', (w, h), raw)
    # 预览是小图直接画的，成片是大图缩小的，字的边缘天然不同；先轻微模糊再比，只看位置和颜色。
    # 对照：把预览挪 4 个像素（约占边长的 1%）再比，必须明显更差，证明这个量法分得出错位
    soft = lambda x: np.asarray(x.filter(ImageFilter.GaussianBlur(1.5)), float); u, v2 = soft(im.resize(pre.size, Image.LANCZOS)), soft(pre)
    diff = np.abs(u - v2); m = diff.mean(); far = (diff.max(2) > 40).mean(); off4 = np.abs(u - np.roll(v2, 4, 1)).mean()
    if m > 3.5 or far > 0.02: err.append('和预览不像')
    if off4 < m * 1.5: err.append('对照分不出错位')
    return err, f"{w}×{h} {o['fps']} 帧 {sync}，和预览平均差 {m:.1f}，差得多的像素 {far * 100:.1f}%，错位对照 {off4:.1f}", (o['name'], pre, im)
def draft(j):
    o = j['options']; d = json.load(open(j['output'] + '/draft_content.json')); err = []; c = d['canvas_config']; fps = o['fps'] or 30
    if (c['width'], c['height']) != size(o['ratio'], 1080): err.append(f'画布 {c}')
    if d['fps'] != fps: err.append(f"帧率 {d['fps']}")
    if abs(d['duration'] - 7e6) > 1e6 / fps: err.append(f"时长 {d['duration']}")
    n = 0
    for t in d['tracks']:
        last = -1
        for s in t['segments']:
            r = s['target_timerange']; n += 1
            if t['type'] != 'audio':
                for u in (r['start'], r['start'] + r['duration']):
                    if abs(round(u * fps / 1e6) * 1e6 / fps - u) > 1.5: err.append(f"{t['name']} {u} 不在帧上")
            if r['start'] < last - 1: err.append(t['name'] + ' 有重叠')
            last = r['start'] + r['duration']
            if s.get('source_timerange') and t['type'] == 'video' and abs(s['source_timerange']['duration'] / s['speed'] - r['duration']) > 3: err.append(t['name'] + ' 变速了')
    return err, f"画布 {c['width']}×{c['height']} {d['fps']} 帧，{n} 段", None
import re
m = re.match(r'(\d+):(\d+):(\d+):(\d+)', data['at']); data['t'] = int(m[2]) * 60 + int(m[3]) + int(m[4]) / 30 if m else 4.2
# 工程自己的比例不在清单里：清单里有 9:16 就是横屏工程。素材总是 1920×1080：竖屏工程里它缩到 1080 宽
SW, SH, UNIT = (1920, 1080, 1) if any(j['options']['ratio'] == '9:16' for j in jobs) else (1080, 1920, 1080 / 1920)
with ThreadPoolExecutor(3) as ex: res = list(ex.map(lambda j: (draft if j['options']['format'] == 'jianying' else video)(j), jobs))
cells = []
for j, (err, say, pic) in zip(jobs, res):
    bad += bool(err); print('✗' if err else '✓', j['options']['name'], say, ' '.join(err))
    if pic: cells.append(pic)
H = 330; font = ImageFont.truetype('/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc', 18); rows = [cells[i:i + 3] for i in range(0, len(cells), 3)]; pics = []
for row in rows:
    strip = []
    for name, pre, im in row:
        a, b = (x.resize((round(x.width * H / x.height), H), Image.LANCZOS) for x in (pre, im)); c = Image.new('RGB', (a.width + b.width + 6, H + 28), '#666'); c.paste(a, (0, 28)); c.paste(b, (a.width + 6, 28)); ImageDraw.Draw(c).text((4, 4), name + '  左预览 右成片', font=font, fill='white'); strip.append(c)
    r = Image.new('RGB', (sum(c.width for c in strip) + 16 * 2, H + 28), '#333'); x = 0
    for c in strip: r.paste(c, (x, 0)); x += c.width + 16
    pics.append(r)
big = Image.new('RGB', (max(p.width for p in pics), sum(p.height + 12 for p in pics)), '#333'); y = 0
for p in pics: big.paste(p, (0, y)); y += p.height + 12
if big.width > 2600: big = big.resize((2600, big.height * 2600 // big.width), Image.LANCZOS)
big.save(sheet, quality=82); print(f'{len(jobs) - bad}/{len(jobs)} 份通过'); sys.exit(bool(bad))
