#!/usr/bin/env python3
"""核对导出的成片：选对条、空镜位置、英文在上中文在下、空镜处仍有字幕、声音不重、配乐在对白下变小、总时长。
用法 python3 3-verify.py <成片.mp4> <project.json> <素材目录>；只用标准库和 ffmpeg。"""
import json, math, re, struct, subprocess, sys
film, project, media = sys.argv[1:4]; P = json.load(open(project)); US = 1e6; bad = []
def ff(*a): return subprocess.run(['ffmpeg', '-nostdin', '-loglevel', 'error', *a], capture_output=True, check=True).stdout
def check(ok, what): print(('通过  ' if ok else '不对  ') + what); ok or bad.append(what)
main = next(t for t in P['tracks'] if t.get('main'))['clips']; names = {m['id']: m['name'] for m in P['media']}; W, H = P['width'], P['height']
over = [c for t in P['tracks'] if t['kind'] == 'video' and not t.get('main') for c in t['clips']]; text = {t['name']: t['clips'] for t in P['tracks'] if t['kind'] == 'text'}
end = max(c['startUs'] + c['durationUs'] for t in P['tracks'] for c in t['clips']) / US
got = float(subprocess.check_output(['ffprobe', '-v', 'error', '-show_entries', 'format=duration', '-of', 'csv=p=0', film])); check(abs(got - end) < 0.12, f'总时长 {got:.2f} 秒，时间线 {end:.2f} 秒')
# 选对条：每场只有一条，而且是好的那条
GOOD = {1: 2, 2: 3, 3: 2, 4: 2, 5: 1, 6: 3}; picks = [tuple(map(int, re.search(r'第(\d)场_.*第(\d)条', names[c['mediaId']]).groups())) for c in main]; check(picks == sorted(GOOD.items()), f'每场留下的条次 {picks}')
size = W * H * 3
def frame(t): return ff('-ss', f'{t:.3f}', '-i', film, '-frames:v', '1', '-vf', f'scale={W}:{H}', '-f', 'rawvideo', '-pix_fmt', 'rgb24', 'pipe:1')[:size]
def bar(f): k = 10 * W * 3 + W // 2 * 3; return tuple(f[k:k + 3])
def expect(name):
    m = re.search(r'第(\d)场_.*第(\d)条', name)
    return (40 + int(m[1]) * 30, 40 + int(m[2]) * 60, 128) if m else (235, 40, 40) if '林间' in name else (235, 235, 40)
near = lambda a, b: max(abs(x - y) for x, y in zip(a, b)) < 26
def band(f, c):  # 字幕那一行里纯白像素的左右边界和数量
    mid = (1 - c['transform']['y']) / 2 * H; half = c['style']['size'] * H * .5; n, lo, hi = 0, W, 0
    for y in range(int(mid - half), int(mid + half)):
        row = f[y * W * 3:(y + 1) * W * 3]
        for x in range(W):
            if min(row[x * 3:x * 3 + 3]) > 246: n += 1; lo = min(lo, x); hi = max(hi, x)
    return n, lo, hi
wrong = []
for i, c in enumerate(main):  # 每段的头、中、尾都看，避开空镜和转场
    a, d = c['startUs'] / US, c['durationUs'] / US
    for t in (a + .55, a + d / 2, a + d - .12):
        hit = [o for o in over if o['startUs'] <= t * US < o['startUs'] + o['durationUs']]
        f = frame(t); want = expect(names[(hit or [c])[0]['mediaId']])
        zoomed = not hit and (c.get('anim') or {}).get('combo')  # 推近以后色带在画面外，改成和原片中间那块比
        if zoomed:
            src = ff('-ss', f"{c['inUs'] / US + t - a:.3f}", '-i', f"{media}/{names[c['mediaId']]}", '-frames:v', '1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', 'pipe:1'); k = range((H // 3 * W) * 3, (H // 2 * W) * 3, 997)
            if sum(abs(f[i] - src[i]) for i in k) / len(k) > 45: wrong.append((i + 1, round(t, 2), '推近的画面对不上'))
        elif not near(bar(f), want): wrong.append((i + 1, round(t, 2), bar(f), want))
check(not wrong, f'逐段看头、中、尾的画面，都是该出现的那条 {wrong or ""}')
en, zh = text['English'], text['中文']; check(len(en) == len(zh) and all((a['startUs'], a['durationUs']) == (b['startUs'], b['durationUs']) for a, b in zip(en, zh)), f'两条字幕轨各 {len(en)} 条，时间一致')
miss = []
for a, b in zip(en, zh):
    f = frame((a['startUs'] + a['durationUs'] / 2) / US)
    for c in (a, b):
        n, lo, hi = band(f, c)
        if n < 60: miss.append((c['text'], n))
check(not miss, f'每条字幕的中英文都画出来了 {miss or ""}'); check(all(a['transform']['y'] > b['transform']['y'] for a, b in zip(en, zh)), '英文在上，中文在下')
covered = 0
for o in over:
    for t in (o['startUs'] / US + .15, (o['startUs'] + o['durationUs']) / US - .15):
        cue = [(a, b) for a, b in zip(en, zh) if a['startUs'] <= t * US < a['startUs'] + a['durationUs']]
        if cue: f = frame(t); covered += near(bar(f), expect(names[o['mediaId']])) and min(band(f, cue[0][0])[0], band(f, cue[0][1])[0]) > 60 or bad.append(f'{t} 秒空镜盖住字幕') or 0
check(covered >= 2, f'空镜处仍有字幕，抽查 {covered} 处')
# 声音
R = 16000; pcm = ff('-i', film, '-ac', '1', '-ar', str(R), '-f', 's16le', 'pipe:1'); S = struct.unpack(f'<{len(pcm) // 2}h', pcm)
def level(x, hz, a, b):  # 一个单音的幅度
    s = x[int(a * R):int(b * R)]; w = 2 * math.pi * hz / R; return 2 * math.hypot(sum(v * math.cos(w * i) for i, v in enumerate(s)), sum(v * math.sin(w * i) for i, v in enumerate(s))) / len(s)
order = [(s, t) for s, n in enumerate((2, 3, 2, 2, 2, 3), 1) for t in range(1, n + 1)]; freq = {k: 300 + i * 70 for i, k in enumerate(order)}
double = []
for c, k in zip(main, picks):
    src = ff('-i', f"{media}/{names[c['mediaId']]}", '-ac', '1', '-ar', str(R), '-f', 's16le', 'pipe:1'); src = struct.unpack(f'<{len(src) // 2}h', src)
    a = c['startUs'] / US - c['inUs'] / US; r = level(S, freq[k], a + 1, a + 3) / level(src, freq[k], 1, 3); double.append(round(r, 2))
check(all(.6 < r < 1.1 for r in double), f'每段对白的音量是原片的 {double} 倍；单声道转立体声固定是 0.71，双声会是 1.4')
voice = [c for t in P['tracks'] if t.get('audioRole') == 'dialogue' for c in t['clips']]; check(len(voice) == len(main) and all(c['volume'] == 0 for c in main), f'原声分到独立轨 {len(voice)} 段，画面静音')
music = [c for t in P['tracks'] if t.get('audioRole') == 'music' for c in t['clips']]; notch = ','.join(f'bandreject=f={freq[k]}:width_type=h:w=120,bandreject=f={freq[k]}:width_type=h:w=120' for k in picks)
rest = ff('-i', film, '-af', notch + ',lowpass=f=1800', '-ac', '1', '-ar', str(R), '-f', 's16le', 'pipe:1'); rest = struct.unpack(f'<{len(rest) // 2}h', rest); rms = lambda a, b: math.sqrt(sum(v * v for v in rest[int(a * R):int(b * R)]) / max(1, int((b - a) * R)))
said = [(c['startUs'] / US - c['inUs'] / US + .7, c['startUs'] / US - c['inUs'] / US + 3.3) for c in main]
under = [rms(a + .3, b - .3) for a, b in said]; gap = [rms(p[1] + .55, q[0] - .16) for p, q in zip(said, said[1:]) if q[0] - p[1] > .75]; check(bool(gap) and sum(under) / len(under) < sum(gap) / len(gap) * .6, f'配乐 {len(music)} 段：对白下 {sum(under) / len(under):.0f}，停顿处 {sum(gap) / len(gap):.0f}') if gap else check(all(c.get('duckDb', 0) < 0 for c in music), '配乐设了人声下压低；这条片子停顿太短，量不出差别')
print('全部通过' if not bad else '有问题：' + '；'.join(bad)); sys.exit(bool(bad))
