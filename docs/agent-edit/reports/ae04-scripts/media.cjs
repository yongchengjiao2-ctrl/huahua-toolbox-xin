// 生成三段演示素材（自己画的插画 + 平移推近），不用任何现成视频。用法 node media.cjs <输出目录>
const { chromium } = require('playwright'); const { execFileSync } = require('child_process'); const fs = require('fs');
const out = process.argv[2]; fs.mkdirSync(out, { recursive: true });
const hill = (y, h, s) => { let d = `M0 1080 L0 ${y}`; for (let x = 0; x <= 1920; x += 40) d += ` L${x} ${y - h * (Math.sin(x / 210 + s) + Math.sin(x / 97 + s * 3) * 0.35)}`; return d + ' L1920 1080Z'; };
const defs = (a) => `<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1">${a.map((c, i) => `<stop offset="${i / (a.length - 1)}" stop-color="${c}"/>`).join('')}</linearGradient><filter id="b"><feGaussianBlur stdDeviation="26"/></filter></defs><rect width="1920" height="1080" fill="url(#g)"/>`;
let waves = ''; for (let i = 0; i < 26; i++) waves += `<rect x="${760 - i * 9 + (i * 53) % 90}" y="${650 + i * 16}" width="${380 + (i * 71) % 160}" height="5" rx="3" fill="#ffd9a0" opacity="${0.75 - i * 0.025}"/>`;
let town = ''; for (let i = 0; i < 15; i++) { const h = 300 + (i * 137) % 380, x = i * 132 - 20; town += `<rect x="${x}" y="${900 - h}" width="122" height="${h}" fill="#141a30"/>`; for (let r = 0; r < h / 52 - 1; r++) for (let c = 0; c < 3; c++) if ((i * 7 + r * 5 + c * 3) % 4) town += `<rect x="${x + 16 + c * 34}" y="${918 - h + r * 52}" width="20" height="28" fill="${(i + r + c) % 3 ? '#ffcf7a' : '#7fb6e8'}" opacity=".85"/>`; }
let lamps = ''; for (let i = 0; i < 7; i++) lamps += `<circle cx="${120 + i * 290}" cy="800" r="60" fill="#ffb552" opacity=".5" filter="url(#b)"/><rect x="${117 + i * 290}" y="800" width="6" height="150" fill="#0b0f1e"/><circle cx="${120 + i * 290}" cy="800" r="13" fill="#ffe3ad"/>`;
let trees = ''; for (let i = 0; i < 22; i++) { const x = i * 92 + (i * 31) % 40, y = 860 + (i * 47) % 70, s = 60 + (i * 29) % 60; trees += `<path d="M${x} ${y - s * 2.2} L${x + s * 0.6} ${y} L${x - s * 0.6} ${y}Z" fill="#1f4a3d"/>`; }
const scenes = {
  '1-海边日落': defs(['#2b2f63', '#b8557a', '#ff9b5e', '#ffd08a']) + `<circle cx="960" cy="560" r="190" fill="#ffc873" opacity=".6" filter="url(#b)"/><circle cx="960" cy="570" r="105" fill="#fff0c4"/><rect y="620" width="1920" height="460" fill="#33406f"/>${waves}<path d="M0 1080 L0 960 Q500 900 1000 985 T1920 940 L1920 1080Z" fill="#6b4a4d"/>`,
  '2-街口夜景': defs(['#070b1c', '#1c2650', '#3b3a66']) + town + `<rect y="900" width="1920" height="180" fill="#10131f"/>` + lamps,
  '3-山路清晨': defs(['#8ec5e6', '#d9ecf2', '#fbeccb']) + `<circle cx="1450" cy="330" r="80" fill="#fff7dc"/><path d="${hill(560, 90, 1)}" fill="#9db8c6"/><path d="${hill(690, 80, 2.2)}" fill="#6d9a97"/><path d="${hill(820, 60, 4)}" fill="#3f7563"/><path d="M860 1080 Q1010 930 930 860 T1010 760 L1035 760 Q990 830 1010 870 T1130 1080Z" fill="#e6d7b4"/>` + trees,
};
(async () => {
  const b = await chromium.launch(); const p = await b.newPage({ viewport: { width: 1920, height: 1080 } }); let i = 0;
  for (const [name, svg] of Object.entries(scenes)) {
    await p.setContent(`<body style="margin:0"><svg width="1920" height="1080">${svg}</svg>`); const png = `${out}/${++i}.png`; await p.screenshot({ path: png });
    const sec = [6, 5, 4][i - 1];
    execFileSync('ffmpeg', ['-loglevel', 'error', '-y', '-i', png, '-f', 'lavfi', '-i', `sine=frequency=${220 * i}:duration=${sec},volume=0.15`, '-filter_complex', `[0]zoompan=z='1+0.12*on/${sec * 25}':x='(iw-iw/zoom)*on/${sec * 25}':y='(ih-ih/zoom)/2':d=${sec * 25}:s=1280x720:fps=25[v]`, '-map', '[v]', '-map', '1:a', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-t', String(sec), `${out}/${name}.mp4`]);
    fs.unlinkSync(png);
  }
  await b.close();
})().catch((e) => { console.error(e); process.exit(1); });
