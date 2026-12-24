// 生成两份剪映字号校准草稿（竖屏、横屏，纯文字，不用素材）。花花里两行字都正好和画面一样宽，剪映里也应该顶到左右两边。
// 用法 node calib.cjs <工作目录> <端口> <输出目录>
const fs = require('fs'); const [, , W, PORT, OUT] = process.argv; const token = JSON.parse(fs.readFileSync(W + '/data/engine.json')).token;
const api = async (m, p, d) => { const r = await fetch(`http://127.0.0.1:${PORT}${p}`, { method: m, headers: { 'X-Cut-Token': token, 'Content-Type': 'application/json' }, body: d && JSON.stringify(d) }); const j = await r.json(); if (!r.ok) throw Error(JSON.stringify(j)); return j; };
(async () => {
  for (const [ratio, name, w, h] of [['9:16', '字号校准-竖屏', 1080, 1920], ['16:9', '字号校准-横屏', 1920, 1080]]) {
    const m = await api('POST', '/api/cut/projects', { name, ratio }); const id = (m.project || m).id; const line = (n, y) => ({ type: 'add_text', args: { text: '国'.repeat(n), startUs: 0, durationUs: 5e6, y, style: { size: w / n / h, color: '#ffffff' } } });
    await api('POST', `/api/cut/projects/${id}/ops`, { ops: [line(10, 0.4), line(30, -0.4), { type: 'add_marker', args: { atUs: 2e6, label: '标记测试', color: '#FFD27A' } }] });
    const j = await api('POST', '/api/cut/exports', { projectId: id, options: { name, dir: fs.realpathSync(OUT), format: 'jianying', copyMedia: true, draftRoot: 'D:\\JianyingPro Drafts' } });
    for (let i = 0; i < 40; i++) { const k = (await api('GET', '/api/cut/exports')).jobs.find((x) => x.id === j.id); if (k.status === 'done') break; if (k.status === 'failed') throw Error(k.error); await new Promise((r) => setTimeout(r, 200)); }
    const d = JSON.parse(fs.readFileSync(`${OUT}/${name}/draft_content.json`)); for (const t of d.tracks) for (const s of t.segments) { const x = JSON.parse(d.materials.texts.find((v) => v.id === s.material_id).content); console.log(name, x.text.length, '个字，字号', x.styles[0].size, '缩放', s.clip.scale.x); }
  }
})();
