// 默认设置导出，改之前和改之后的引擎各一份，逐帧、逐个采样比对。两个引擎用同一份草稿数据。
// 用法 node same.cjs <改前工作目录> <端口> <改后工作目录> <端口> <输出目录>
const { start, run } = require('./lib.cjs'), fs = require('fs'), { execFileSync } = require('child_process'); const [, , W1, P1, W2, P2, OUT] = process.argv; fs.mkdirSync(OUT, { recursive: true });
const md5 = (f, kind) => execFileSync('ffmpeg', ['-v', 'error', '-i', f, '-map', `0:${kind}`, '-f', 'framemd5', '-'], { maxBuffer: 1 << 28 }).toString().split('\n').filter((l) => l && !l.startsWith('#'));
// 剪映草稿里的编号每次随机，时间戳、存放目录也不同，换成固定的再比
const draft = (d) => { const ids = new Map(); return fs.readFileSync(d + '/draft_content.json', 'utf8').replaceAll(d, 'DIR').replace(/[0-9a-f]{32}|[0-9A-F]{8}(-[0-9A-F]{4}){3}-[0-9A-F]{12}|(?<=[_"])m_[0-9a-f]{12}/g, (m) => { if (!ids.has(m)) ids.set(m, 'id' + ids.size); return ids.get(m); }); };
(async () => {
  const one = async (W, P, tag) => {
    const { b, c, api, open } = await start(W, P); const id = (await api('GET', '/api/cut/projects')).projects.find((p) => p.name === '走查横屏').id; await open(id);
    // 旧界面默认会发的参数：1080P、工程帧率、高清、H.264
    const base = { dir: fs.realpathSync(OUT), resolution: '1080', fps: 30, quality: 'high', codec: 'h264', hw: false }, jobs = await run(api, id, [{ ...base, format: 'mp4', name: tag }, { ...base, format: 'jianying', name: tag + '-剪映' }]);
    await b.close(); return jobs;
  };
  const [[a, aj], [z, zj]] = await Promise.all([one(W1, P1, '改前'), one(W2, P2, '改后')]); const res = [];
  for (const j of [a, aj, z, zj]) if (j.status !== 'done') throw Error(j.options.name + j.error);
  for (const [k, n] of [['v', '画面'], ['a', '声音']]) { const x = md5(a.output, k), y = md5(z.output, k); const d = x.filter((l, i) => l !== y[i]).length; res.push(!d && x.length === y.length); console.log(n, `改前 ${x.length} 帧，改后 ${y.length} 帧，不同 ${d} 帧`); }
  const same = draft(aj.output) === draft(zj.output); res.push(same); console.log('剪映草稿内容', same ? '一样' : '不同'); fs.writeFileSync(OUT + '/a.json', draft(aj.output)); fs.writeFileSync(OUT + '/z.json', draft(zj.output));
  process.exit(res.every(Boolean) ? 0 : 1);
})().catch((e) => { console.error(e); process.exit(1); });
