"""没有真剪映，按草稿文件里的数字把 4.8 秒那一帧还原出来看位置：画布、素材裁剪、缩放、位移、旋转、背景填充、文字。
蒙版、特效、转场不画。用法 python3 draft.py <输出目录> <总图.jpg>"""
import json, subprocess as sp, sys, glob, os, io
from PIL import Image, ImageDraw, ImageFont, ImageFilter
out, sheet = sys.argv[1:3]; T = 4.8e6; F = '/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc'; cells = []; cache = {}
def grab(path, t):
    k = (path, round(t, 2))
    if k not in cache:
        a = ['-ss', f'{t:.3f}'] if not path.endswith('.png') else []
        cache[k] = Image.open(io.BytesIO(sp.run(['ffmpeg', '-v', 'error', *a, '-i', path, '-frames:v', '1', '-f', 'image2pipe', '-c:v', 'png', '-pix_fmt', 'rgba', '-'], capture_output=True).stdout)).convert('RGBA')
    return cache[k]
for d in sorted(glob.glob(out + '/*-剪映')):
    j = json.load(open(d + '/draft_content.json')); W, H = j['canvas_config']['width'], j['canvas_config']['height']; z = 420 / H; m = {x['id']: x for l in j['materials'].values() for x in l if isinstance(x, dict) and 'id' in x}
    cv = Image.new('RGBA', (round(W * z), round(H * z)), 'black')
    for t in j['tracks']:
        for s in t['segments']:
            r = s['target_timerange']
            if not (r['start'] <= T < r['start'] + r['duration']) or t['type'] not in ('video', 'text'): continue
            c, a = s['clip'], m[s['material_id']]; k = c['scale']['x']; x, y = cv.width / 2 * (1 + c['transform']['x']), cv.height / 2 * (1 - c['transform']['y'])
            if t['type'] == 'video':
                src = s['source_timerange']; im = grab(a['path'], (src['start'] + (T - r['start']) * s['speed']) / 1e6); q = a['crop']
                im = im.crop((round(q['upper_left_x'] * im.width), round(q['upper_left_y'] * im.height), round(q['lower_right_x'] * im.width), round(q['lower_right_y'] * im.height)))
                for e in s['extra_material_refs']:
                    if m[e].get('type') == 'canvas_blur': b = max(cv.width / im.width, cv.height / im.height); g = im.resize((round(im.width * b), round(im.height * b))); g = g.crop(((g.width - cv.width) // 2, (g.height - cv.height) // 2, (g.width - cv.width) // 2 + cv.width, (g.height - cv.height) // 2 + cv.height)).filter(ImageFilter.GaussianBlur(10)); cv.paste(g, (0, 0))
                fit = min(cv.width / im.width, cv.height / im.height) * k; im = im.resize((max(1, round(im.width * fit)), max(1, round(im.height * fit))))
            else:
                b = json.loads(a['content']); px = b['styles'][0]['size'] * min(cv.width, cv.height) / 145 * k; f = ImageFont.truetype(F, max(4, round(px))); im = Image.new('RGBA', (cv.width * 3, round(px * 5)), (0, 0, 0, 0)); ImageDraw.Draw(im).multiline_text((im.width / 2, im.height / 2), b['text'], font=f, fill='white', anchor='mm', align='center', stroke_width=1, stroke_fill='black')
            if c['rotation']: im = im.rotate(-c['rotation'], expand=True)
            layer = Image.new('RGBA', cv.size); layer.paste(im, (round(x - im.width / 2), round(y - im.height / 2))); cv = Image.alpha_composite(cv, layer)
    c = Image.new('RGB', (cv.width, 450), '#666'); c.paste(cv.convert('RGB'), (0, 30)); ImageDraw.Draw(c).text((4, 5), f"{os.path.basename(d)} {j['fps']:.0f}帧", font=ImageFont.truetype(F, 17), fill='white'); cells.append(c)
rows = []
for c in cells:
    if not rows or sum(x.width + 10 for x in rows[-1]) + c.width > 2600: rows.append([])
    rows[-1].append(c)
big = Image.new('RGB', (2600, 460 * len(rows)), '#333')
for i, r in enumerate(rows):
    x = 0
    for c in r: big.paste(c, (x, i * 460)); x += c.width + 10
big.save(sheet, quality=82); print(len(cells), '份')
