/* ═══════════════════════════════════════════════════════════
   花花工具箱 · 交互式工具体验沙盒 & 离线标准 ZIP 打包器
   零外部依赖 · 兼容白天/黑夜双模式 · 内置 10 类真实可操作体验
   ═══════════════════════════════════════════════════════════ */
(() => {
  'use strict';

  const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

  /* ───────── 1. 纯原生标准 ZIP 打包器（IEEE CRC-32 + Store 模式，离线静态预览也能真实下载可解压 ZIP） ───────── */
  const crcTable = (() => {
    const tbl = new Uint32Array(256);
    for (let i = 0; i < 256; i++) {
      let c = i;
      for (let k = 0; k < 8; k++) c = (c & 1) ? (0xEDB88320 ^ (c >>> 1)) : (c >>> 1);
      tbl[i] = c >>> 0;
    }
    return tbl;
  })();

  function crc32(bytes) {
    let c = 0xFFFFFFFF;
    for (let i = 0; i < bytes.length; i++) c = crcTable[(c ^ bytes[i]) & 0xFF] ^ (c >>> 8);
    return (c ^ 0xFFFFFFFF) >>> 0;
  }

  function makeZipBlob(entries) {
    const enc = new TextEncoder();
    const localParts = [];
    const centralParts = [];
    let offset = 0;

    for (const ent of entries) {
      const nameBytes = enc.encode(ent.name);
      const dataBytes = ent.data instanceof Uint8Array ? ent.data : enc.encode(String(ent.data));
      const crc = crc32(dataBytes);
      const sz = dataBytes.length;

      // Local File Header (30 bytes + name)
      const lh = new ArrayBuffer(30);
      const lv = new DataView(lh);
      lv.setUint32(0, 0x04034B50, true);
      lv.setUint16(4, 20, true);          // version needed
      lv.setUint16(6, 0x0800, true);      // UTF-8 filename flag
      lv.setUint16(8, 0, true);           // method: Store
      lv.setUint16(10, 0, true);          // mod time
      lv.setUint16(12, 0x5821, true);     // mod date
      lv.setUint32(14, crc, true);
      lv.setUint32(18, sz, true);
      lv.setUint32(22, sz, true);
      lv.setUint16(26, nameBytes.length, true);
      lv.setUint16(28, 0, true);

      localParts.push(new Uint8Array(lh), nameBytes, dataBytes);

      // Central Directory Header (46 bytes + name)
      const ch = new ArrayBuffer(46);
      const cv = new DataView(ch);
      cv.setUint32(0, 0x02014B50, true);
      cv.setUint16(4, 20, true);
      cv.setUint16(6, 20, true);
      cv.setUint16(8, 0x0800, true);
      cv.setUint16(10, 0, true);
      cv.setUint16(12, 0, true);
      cv.setUint16(14, 0x5821, true);
      cv.setUint32(16, crc, true);
      cv.setUint32(20, sz, true);
      cv.setUint32(24, sz, true);
      cv.setUint16(28, nameBytes.length, true);
      cv.setUint16(30, 0, true);
      cv.setUint16(32, 0, true);
      cv.setUint16(34, 0, true);
      cv.setUint16(36, 0, true);
      cv.setUint32(38, 0, true);
      cv.setUint32(42, offset, true);

      centralParts.push(new Uint8Array(ch), nameBytes);
      offset += 30 + nameBytes.length + sz;
    }

    const centralSize = centralParts.reduce((s, a) => s + a.length, 0);
    const eocd = new ArrayBuffer(22);
    const ev = new DataView(eocd);
    ev.setUint32(0, 0x06054B50, true);
    ev.setUint16(4, 0, true);
    ev.setUint16(6, 0, true);
    ev.setUint16(8, entries.length, true);
    ev.setUint16(10, entries.length, true);
    ev.setUint32(12, centralSize, true);
    ev.setUint32(16, offset, true);
    ev.setUint16(20, 0, true);

    return new Blob([...localParts, ...centralParts, new Uint8Array(eocd)], { type: 'application/zip' });
  }

  function buildOfflineToolZip(tool) {
    const pascal = tool.id.replace(/(^|-)(\w)/g, (_, __, b) => b.toUpperCase());
    const now = new Date().toISOString();
    const manifest = JSON.stringify({
      schema: 'huahua.standalone.launcher/v1',
      mode: 'offline-portable',
      toolId: tool.id,
      name: tool.name,
      version: tool.ver,
      unlockTier: tool.unlockTier,
      description: tool.desc,
      features: tool.feats || [],
      generatedAt: now
    }, null, 2);

    const ps1 = `# 花花工具箱 · 独立软件便携启动器\r\n# 软件：${tool.name} (${tool.id})\r\n$ToolId = "${tool.id}"\r\n$cands = @("$env:LOCALAPPDATA\\HuahuaToolboxV6\\HuahuaToolbox.exe", "D:\\HuahuaToolboxV6\\HuahuaToolbox.exe", "C:\\Program Files\\HuahuaToolboxV6\\HuahuaToolbox.exe")\r\n$exe = $cands | Where-Object { Test-Path $_ } | Select-Object -First 1\r\nif ($exe) { Start-Process -FilePath $exe -ArgumentList "--open-tool=$ToolId" } else { Write-Host "请先安装花花工具箱主运行库后再次启动本便携包！" -ForegroundColor Yellow; Pause }\r\n`;
    const bat = `@echo off\r\nchcp 65001 >nul\r\npowershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0Launch-${pascal}.ps1"\r\n`;
    const readme = `花花工具箱 · 独立软件便携启动包\r\n====================================\r\n软件名称：${tool.name}\r\n模块标识：${tool.id}\r\n版本号：v${tool.ver}\r\n简介：${tool.desc}\r\n\r\n使用说明：\r\n1. 解压本压缩包到任意目录；\r\n2. 双击 Launch-${pascal}.bat 启动直达「${tool.name}」模块；\r\n3. 若尚未安装运行库，请先下载花花工具箱主安装包（SHA-256 校验，卸载不删个人数据）。\r\n`;

    return {
      fileName: `Huahua-${pascal}-v${tool.ver}-portable-win64.zip`,
      blob: makeZipBlob([
        { name: 'README.txt', data: readme },
        { name: 'manifest.json', data: manifest },
        { name: `Launch-${pascal}.bat`, data: bat },
        { name: `Launch-${pascal}.ps1`, data: ps1 }
      ])
    };
  }

  /* ───────── 2. 详情抽屉交互沙盒注册表 ───────── */
  let activeCleanup = null;

  function cleanup() {
    if (typeof activeCleanup === 'function') {
      try { activeCleanup(); } catch (e) { /* ignore */ }
    }
    activeCleanup = null;
  }

  function resolveSandboxKind(tool) {
    if (!tool) return null;
    const id = tool.id;
    if (id === 'video-sequence-rename') return 'rename';
    if (id === 'combat-prompt') return 'combat';
    if (id === 'huahua-edit' || id === 'drama-roughcut' || id === 'smart-mix') return 'timeline';
    if (id === 'yingce-collab-canvas' || id === 'ai-manga-assistant') return 'canvas';
    if (id === 'tts-studio' || id === 'bgm-recommender' || id === 'audio-library') return 'audio';
    if (id === 'overseas-drama-ranking') return 'heatmap';
    if (id === 'desktop-pet') return 'pet';
    if (id === 'skill-hub') return 'skill';
    if (id === 'entertainment-suite') return 'game2048';
    if (id === 'script-viewer' || id === 'copywriting') return 'script';
    return null;
  }

  function hasDemo(tool) {
    return !!resolveSandboxKind(tool);
  }

  function mount(container, tool, helpers = {}) {
    cleanup();
    const kind = resolveSandboxKind(tool);
    if (!kind || !container) return false;
    const toast = helpers.toast || (() => {});
    const builders = {
      rename: mountRename,
      combat: mountCombat,
      timeline: mountTimeline,
      canvas: mountCanvas,
      audio: mountAudio,
      heatmap: mountHeatmap,
      pet: mountPet,
      skill: mountSkill,
      game2048: mount2048,
      script: mountScript
    };
    activeCleanup = builders[kind](container, tool, toast) || null;
    return true;
  }

  /* ── 沙盒 1：视频顺序重命名（自然排序实时演示） ── */
  function mountRename(root, _tool, toast) {
    const rawFiles = ['第10集_粗剪.mp4', '第2集_粗剪.mp4', '第1集_粗剪.mp4', '第100集_粗剪.mp4', '第3集_粗剪.mp4', '第12集_粗剪.mp4'];
    const st = { prefix: 'EP', pad: 2, sorted: false };
    const natKey = s => { const m = /(\d+)/.exec(s); return m ? parseInt(m[1], 10) : 999999; };

    function render() {
      const list = st.sorted ? [...rawFiles].sort((a, b) => natKey(a) - natKey(b)) : rawFiles;
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <div class="sb-seg">
            <button type="button" class="${st.prefix === 'EP' ? 'on' : ''}" data-pre="EP">前缀 EP</button>
            <button type="button" class="${st.prefix === '第' ? 'on' : ''}" data-pre="第">中文第X集</button>
          </div>
          <div class="sb-seg">
            <button type="button" class="${st.pad === 2 ? 'on' : ''}" data-pad="2">2位补零</button>
            <button type="button" class="${st.pad === 3 ? 'on' : ''}" data-pad="3">3位补零</button>
          </div>
          <button type="button" class="sb-act" data-sort>${st.sorted ? '↺ 还原乱序' : '⚡ 自然排序预览'}</button>
        </div>
        <div class="sb-list">${list.map((f, i) => {
          const num = String(i + 1).padStart(st.pad, '0');
          const out = st.prefix === 'EP' ? `EP${num}_成片.mp4` : `第${num}集_成片.mp4`;
          return `<div class="sb-row"><span class="sb-old">${esc(f)}</span><span class="sb-arr">→</span><span class="sb-new${st.sorted ? ' ok' : ''}">${esc(out)}</span></div>`;
        }).join('')}</div>
      </div>`;
    }
    const onClick = e => {
      const p = e.target.closest('[data-pre]'); if (p) { st.prefix = p.dataset.pre; render(); return; }
      const d = e.target.closest('[data-pad]'); if (d) { st.pad = +d.dataset.pad; render(); return; }
      if (e.target.closest('[data-sort]')) { st.sorted = !st.sorted; render(); if (st.sorted) toast('已按自然章节顺序重排（第2集排在第10集之前）', '🔢', 2000); }
    };
    root.addEventListener('click', onClick);
    render();
    return () => root.removeEventListener('click', onClick);
  }

  /* ── 沙盒 2：打戏提示词（Seedance 2.0 连续分镜拆解） ── */
  function mountCombat(root, _tool, toast) {
    const presets = {
      wuxia: { label: '竹林剑斗', style: '古风武侠', shots: [
        '[0-5s] 推镜头特写：雨夜竹林，黑衣剑客反手拔剑，剑脊划破雨幕溅起水珠，低机位慢门追焦。',
        '[5-10s] 360°环绕跟拍：白衣女侠踏竹腾空三连斩，双剑相撞爆出金红火花，竹叶随剑气四散。',
        '[10-15s] 极速拉镜定格：两人错身落地，剑尖距咽喉一寸骤停，风吹衣袂猎猎作响，电影级冷暖光比。'
      ]},
      cyber: { label: '霓虹追逐', style: '赛博动作', shots: [
        '[0-5s] 第一人称手持疾跑：雨夜霓虹窄巷，改造机械臂格挡激光刃，霓虹蓝紫反射在湿滑地面。',
        '[5-10s] 高速剪辑滑铲：凌空翻越悬浮摩托，肩部推进器点火冲刺，慢动作捕捉弹壳抛飞轨迹。',
        '[10-15s] 广角冲击定格：一记重拳轰裂全息广告牌，电弧四射，烟尘中冷光双眼锁定镜头。'
      ]},
      xianxia: { label: '御剑斗法', style: '国漫仙侠', shots: [
        '[0-5s] 航拍俯冲：云海雷霆之间，青霜剑化作千道剑影凌空列阵，衣袍无风自动。',
        '[5-10s] 动态速度线跟拍：双指并诀引动金色符阵，剑阵与黑焰巨掌正面轰击，气浪掀翻云层。',
        '[10-15s] 升格仰拍：剑光劈开乌云，金光洒满山巅，镜头推进至主角凌厉眼神收尾。'
      ]}
    };
    let cur = 'wuxia';
    function render() {
      const p = presets[cur];
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <div class="sb-seg">${Object.entries(presets).map(([k, v]) => `<button type="button" class="${k === cur ? 'on' : ''}" data-cp="${k}">${v.label}</button>`).join('')}</div>
          <button type="button" class="sb-act" data-copy>📋 复制分镜</button>
        </div>
        <div class="sb-shots">${p.shots.map(s => `<div class="sb-shot">${esc(s)}</div>`).join('')}</div>
      </div>`;
    }
    const onClick = e => {
      const b = e.target.closest('[data-cp]'); if (b) { cur = b.dataset.cp; render(); return; }
      if (e.target.closest('[data-copy]')) {
        const txt = presets[cur].shots.join('\n');
        navigator.clipboard?.writeText(txt).catch(() => {});
        toast(`已复制「${presets[cur].label}」3 段 ≤15s 连续动作提示词`, '⚔', 2200);
      }
    };
    root.addEventListener('click', onClick);
    render();
    return () => root.removeEventListener('click', onClick);
  }

  /* ── 沙盒 3：帧精确多轨时间线（24fps 实时播放 + 拖动播放头 + 轨控） ── */
  function mountTimeline(root) {
    let frame = 108, playing = false, raf = 0, lastT = 0;
    const totalFrames = 480; // 20s @ 24fps
    const tracks = [
      { id: 'V1', label: 'V1 画面', muted: false, cls: '', clips: [[2, 28], [32, 24], [58, 38]] },
      { id: 'A1', label: 'A1 对白', muted: false, cls: 'b', clips: [[2, 52], [56, 39]] },
      { id: 'T1', label: 'T1 双语', muted: false, cls: 't', clips: [[5, 16], [25, 21], [50, 16], [70, 22]] }
    ];
    const fmtTC = f => {
      const ff = Math.floor(f % 24), sec = Math.floor(f / 24);
      return `00:00:${String(sec).padStart(2, '0')}:${String(ff).padStart(2, '0')}`;
    };
    function render() {
      const pct = (frame / totalFrames) * 100;
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <button type="button" class="sb-act" data-play>${playing ? '⏸ 暂停' : '▶ 播放 24fps'}</button>
          <code class="sb-tc" id="sbTc">${fmtTC(frame)}</code>
          <span class="sb-hint">拖动下方轨道定位帧</span>
        </div>
        <div class="sb-tl" id="sbTl">
          <div class="sb-playhead" id="sbHead" style="left:${pct.toFixed(2)}%"></div>
          ${tracks.map((tr, idx) => `<div class="sb-tr${tr.muted ? ' muted' : ''}">
            <button type="button" class="sb-tr-btn" data-mute="${idx}" title="切换静音/隐藏">${tr.muted ? '🔇' : '🔊'} ${tr.id}</button>
            <div class="sb-tr-lane">${tr.clips.map(c => `<span class="m-clip ${tr.cls}" style="left:${c[0]}%;width:${c[1]}%;animation:none"></span>`).join('')}</div>
          </div>`).join('')}
        </div>
      </div>`;
    }
    function syncHead() {
      const tc = root.querySelector('#sbTc');
      const hd = root.querySelector('#sbHead');
      if (tc) tc.textContent = fmtTC(frame);
      if (hd) hd.style.left = ((frame / totalFrames) * 100).toFixed(2) + '%';
    }
    function loop(now) {
      if (!playing) return;
      if (!lastT) lastT = now;
      const dt = (now - lastT) / 1000;
      lastT = now;
      frame = (frame + dt * 24) % totalFrames;
      syncHead();
      raf = requestAnimationFrame(loop);
    }
    let dragging = false;
    const seekAt = e => {
      const tl = root.querySelector('#sbTl'); if (!tl) return;
      const r = tl.getBoundingClientRect();
      const x = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
      frame = Math.round(x * totalFrames);
      syncHead();
    };
    const onClick = e => {
      if (e.target.closest('[data-play]')) {
        playing = !playing; lastT = 0; render();
        if (playing) raf = requestAnimationFrame(loop); else cancelAnimationFrame(raf);
        return;
      }
      const m = e.target.closest('[data-mute]');
      if (m) { tracks[+m.dataset.mute].muted = !tracks[+m.dataset.mute].muted; render(); }
    };
    const onDown = e => { if (e.target.closest('.sb-tr-lane')) { dragging = true; seekAt(e); } };
    const onMove = e => { if (dragging) seekAt(e); };
    const onUp = () => { dragging = false; };
    root.addEventListener('click', onClick);
    root.addEventListener('pointerdown', onDown);
    addEventListener('pointermove', onMove);
    addEventListener('pointerup', onUp);
    render();
    return () => {
      playing = false; cancelAnimationFrame(raf);
      root.removeEventListener('click', onClick);
      root.removeEventListener('pointerdown', onDown);
      removeEventListener('pointermove', onMove);
      removeEventListener('pointerup', onUp);
    };
  }

  /* ── 沙盒 4：无限画布（真实可拖拽节点 + 动态 SVG 贝塞尔连线） ── */
  function mountCanvas(root, _tool, toast) {
    const nodes = [
      { id: 'n1', label: '📝 剧本节点', x: 18, y: 36 },
      { id: 'n2', label: '🎨 角色生图', x: 186, y: 24 },
      { id: 'n3', label: '🎬 镜头生视频', x: 186, y: 112 },
      { id: 'n4', label: '🎙 情感配音', x: 362, y: 66 }
    ];
    const edges = [['n1', 'n2'], ['n1', 'n3'], ['n2', 'n4'], ['n3', 'n4']];
    let drag = null;

    function wirePaths() {
      return edges.map(([a, b]) => {
        const na = nodes.find(n => n.id === a), nb = nodes.find(n => n.id === b);
        if (!na || !nb) return '';
        const x1 = na.x + 104, y1 = na.y + 24, x2 = nb.x, y2 = nb.y + 24, mx = (x1 + x2) / 2;
        return `<path d="M${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}" fill="none" stroke="var(--gc)" stroke-width="2" stroke-dasharray="5 4"/>`;
      }).join('');
    }
    function render() {
      root.innerHTML = `<div class="sb-wrap sb-canvas-wrap">
        <div class="sb-bar" style="position:relative;z-index:4">
          <span class="sb-hint">👆 拖拽任意节点，连线实时跟随</span>
          <button type="button" class="sb-act" data-add>+ 添加模型节点</button>
        </div>
        <div class="sb-stage" id="sbStage">
          <div class="m-canvas"></div>
          <svg class="sb-wires" id="sbWires">${wirePaths()}</svg>
          ${nodes.map(n => `<div class="sb-cnode" data-nid="${n.id}" style="left:${n.x}px;top:${n.y}px">${esc(n.label)}<i></i></div>`).join('')}
          <span class="m-cursor" style="--c:#E2952C;left:132px;top:124px">花花</span>
          <span class="m-cursor" style="--c:#7C5CFF;left:315px;top:18px;animation-delay:-3s">影策</span>
        </div>
      </div>`;
    }
    const onDown = e => {
      const el = e.target.closest('.sb-cnode'); if (!el) return;
      const n = nodes.find(x => x.id === el.dataset.nid); if (!n) return;
      const st = root.querySelector('#sbStage').getBoundingClientRect();
      drag = { n, el, ox: e.clientX - st.left - n.x, oy: e.clientY - st.top - n.y, st };
      el.classList.add('dragging');
      e.preventDefault();
    };
    const onMove = e => {
      if (!drag) return;
      drag.n.x = Math.max(4, Math.min(drag.st.width - 114, e.clientX - drag.st.left - drag.ox));
      drag.n.y = Math.max(4, Math.min(drag.st.height - 54, e.clientY - drag.st.top - drag.oy));
      drag.el.style.left = drag.n.x + 'px';
      drag.el.style.top = drag.n.y + 'px';
      const svg = root.querySelector('#sbWires');
      if (svg) svg.innerHTML = wirePaths();
    };
    const onUp = () => { if (drag) { drag.el.classList.remove('dragging'); drag = null; } };
    const onClick = e => {
      if (e.target.closest('[data-add]')) {
        if (nodes.length >= 6) { toast('演示画布最多添加 6 个节点', '▧', 1800); return; }
        const id = 'n' + (nodes.length + 1);
        const labels = ['✨ 质感放大', '🎵 BGM 匹配'];
        nodes.push({ id, label: labels[(nodes.length - 4) % labels.length], x: 356, y: nodes.length === 4 ? 128 : 10 });
        edges.push(['n4', id]);
        render();
      }
    };
    root.addEventListener('pointerdown', onDown);
    root.addEventListener('click', onClick);
    addEventListener('pointermove', onMove);
    addEventListener('pointerup', onUp);
    render();
    return () => {
      root.removeEventListener('pointerdown', onDown);
      root.removeEventListener('click', onClick);
      removeEventListener('pointermove', onMove);
      removeEventListener('pointerup', onUp);
    };
  }

  /* ── 沙盒 5：TTS 配音 / BGM / 音效试听（真实 Web Audio API 温和合成） ── */
  function mountAudio(root) {
    const moods = [
      { id: 'tense', name: '紧张压迫', notes: [220, 261.6, 311.1, 220], tempo: 210 },
      { id: 'warm', name: '温柔治愈', notes: [261.6, 329.6, 392.0, 523.2], tempo: 290 },
      { id: 'epic', name: '热血高燃', notes: [293.7, 370.0, 440.0, 587.3], tempo: 180 },
      { id: 'mystery', name: '悬疑氛围', notes: [196.0, 233.1, 277.2, 311.1], tempo: 320 }
    ];
    let cur = moods[0], playing = false, timer = null, actx = null;

    function stopSound() {
      playing = false;
      clearInterval(timer); timer = null;
      if (actx) { try { actx.close(); } catch (e) { /* ignore */ } actx = null; }
    }
    function playSound() {
      stopSound();
      playing = true;
      try {
        const AC = window.AudioContext || window.webkitAudioContext;
        if (AC) {
          actx = new AC();
          let step = 0;
          const hit = () => {
            if (!playing || !actx) return;
            const osc = actx.createOscillator(), gain = actx.createGain();
            osc.type = cur.id === 'warm' ? 'sine' : 'triangle';
            osc.frequency.value = cur.notes[step % cur.notes.length];
            gain.gain.setValueAtTime(0.001, actx.currentTime);
            gain.gain.exponentialRampToValueAtTime(0.06, actx.currentTime + 0.03);
            gain.gain.exponentialRampToValueAtTime(0.001, actx.currentTime + cur.tempo / 1000);
            osc.connect(gain); gain.connect(actx.destination);
            osc.start(); osc.stop(actx.currentTime + cur.tempo / 1000 + 0.02);
            step++;
            if (step >= 8) { stopSound(); render(); }
          };
          hit();
          timer = setInterval(hit, cur.tempo);
        }
      } catch (e) { stopSound(); }
      render();
    }
    function render() {
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <button type="button" class="sb-act" data-aud>${playing ? '⏹ 停止试听' : '▶ 试听情绪节拍'}</button>
          <span class="sb-hint">当前情绪：<b>${esc(cur.name)}</b></span>
        </div>
        <div class="m-box" style="height:82px;margin-bottom:8px"><div class="m-wave${playing ? ' live' : ''}">${Array.from({ length: 48 }, (_, i) => `<i style="height:${(22 + Math.abs(Math.sin(i * .48) * 58)).toFixed(0)}%;animation-play-state:${playing ? 'running' : 'paused'};animation-delay:${(i % 8) * 70}ms"></i>`).join('')}</div></div>
        <div class="sb-seg full">${moods.map(m => `<button type="button" class="${m.id === cur.id ? 'on' : ''}" data-mood="${m.id}">${m.name}</button>`).join('')}</div>
      </div>`;
    }
    const onClick = e => {
      if (e.target.closest('[data-aud]')) { playing ? (stopSound(), render()) : playSound(); return; }
      const b = e.target.closest('[data-mood]');
      if (b) { cur = moods.find(m => m.id === b.dataset.mood) || moods[0]; if (playing) playSound(); else render(); }
    };
    root.addEventListener('click', onClick);
    render();
    return () => { stopSound(); root.removeEventListener('click', onClick); };
  }

  /* ── 沙盒 6：海外剧四维 BI 热力矩阵（平台切换 + 单元格交互解读） ── */
  function mountHeatmap(root) {
    const platforms = {
      ReelShort: { themes: ['复仇逆袭', '闪婚霸总', '狼人奇幻', '萌宝回归'], eps: ['40集', '60集', '80集', '100集'], vals: [[76, 94, 88, 62], [82, 91, 79, 58], [68, 86, 93, 74], [54, 71, 65, 48]] },
      DramaBox:  { themes: ['复仇逆袭', '闪婚霸总', '战神归来', '穿书重生'], eps: ['40集', '60集', '80集', '100集'], vals: [[84, 96, 85, 67], [79, 88, 81, 61], [72, 83, 90, 77], [65, 89, 76, 52]] },
      ShortMax:  { themes: ['复仇逆袭', '悬疑反转', '甜宠校园', '千金回归'], eps: ['40集', '60集', '80集', '100集'], vals: [[78, 92, 84, 60], [88, 95, 73, 49], [66, 77, 68, 44], [74, 86, 82, 63]] }
    };
    let plat = 'ReelShort', pick = [0, 1];
    function render() {
      const p = platforms[plat];
      const [ri, ci] = pick, score = p.vals[ri][ci];
      const advice = score >= 90 ? '🔥 核心蓝海 · 优先立项' : score >= 78 ? '✨ 高潜赛道 · 适合测试' : '⚖ 竞争平稳 · 控制成本';
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <div class="sb-seg">${Object.keys(platforms).map(k => `<button type="button" class="${k === plat ? 'on' : ''}" data-pl="${k}">${k}</button>`).join('')}</div>
          <span class="sb-hint"><b>${p.themes[ri]} × ${p.eps[ci]}</b> · 指数 ${score} (${advice})</span>
        </div>
        <div class="sb-hm">
          <div class="sb-hm-row sb-hm-hd"><span></span>${p.eps.map(e => `<span>${e}</span>`).join('')}</div>
          ${p.themes.map((th, r) => `<div class="sb-hm-row"><span class="sb-hm-lbl">${th}</span>${p.vals[r].map((v, c) => `<button type="button" class="sb-hm-cell${r === ri && c === ci ? ' on' : ''}" data-rc="${r},${c}" style="--op:${(v / 100).toFixed(2)}">${v}</button>`).join('')}</div>`).join('')}
        </div>
      </div>`;
    }
    const onClick = e => {
      const pl = e.target.closest('[data-pl]'); if (pl) { plat = pl.dataset.pl; pick = [0, 1]; render(); return; }
      const rc = e.target.closest('[data-rc]'); if (rc) { pick = rc.dataset.rc.split(',').map(Number); render(); }
    };
    root.addEventListener('click', onClick);
    render();
    return () => root.removeEventListener('click', onClick);
  }

  /* ── 沙盒 7：金渐层花花交互桌宠（摸头 / 喂小鱼干 / 导出报喜 / 自由缩放） ── */
  function mountPet(root) {
    let scale = 100, mood = 'idle', msg = '喵~ 摸摸我的头或喂小鱼干呀 🐾';
    const catSVG = `<svg viewBox="0 0 120 112" style="width:100%;height:100%;overflow:visible">
      <ellipse cx="58" cy="103" rx="30" ry="5" fill="rgba(60,36,12,.16)"/>
      <path d="M82 88 C100 86, 108 72, 103 60 C100 54, 93 55, 94 62 C95 70, 90 78, 80 80 Z" fill="#E3992E" stroke="#76420F" stroke-width="1.8"/>
      <path d="M32 88 C32 67, 41 60, 58 60 C75 60, 84 67, 84 88 C84 97, 75 101, 58 101 C41 101, 32 97, 32 88 Z" fill="#EBA940" stroke="#76420F" stroke-width="1.8"/>
      <ellipse cx="58" cy="84" rx="15" ry="13" fill="#FFF5DF"/>
      <path d="M28 36 L24 14 C23.5 11.5, 26.2 10, 28.4 11.4 L45 21 Z" fill="#DA8F28" stroke="#76420F" stroke-width="1.8"/>
      <path d="M30.5 31.5 L27.8 17 L40 24 Z" fill="#F6A6B2"/>
      <path d="M88 36 L92 14 C92.5 11.5, 89.8 10, 87.6 11.4 L71 21 Z" fill="#DA8F28" stroke="#76420F" stroke-width="1.8"/>
      <path d="M85.5 31.5 L88.2 17 L76 24 Z" fill="#F6A6B2"/>
      <ellipse cx="58" cy="46" rx="32" ry="26" fill="#F2B649" stroke="#76420F" stroke-width="1.8"/>
      <ellipse cx="44" cy="56" rx="13.5" ry="9.5" fill="#FFF5DE"/><ellipse cx="72" cy="56" rx="13.5" ry="9.5" fill="#FFF5DE"/><ellipse cx="58" cy="61" rx="14" ry="8" fill="#FFF8E8"/>
      <path d="M49 24.5 C51 29, 52 31.5, 52.5 34 M58 22.5 L58 33.5 M67 24.5 C65 29, 64 31.5, 63.5 34" fill="none" stroke="#9B5614" stroke-width="2.1" stroke-linecap="round" opacity=".7"/>
      <circle cx="44.5" cy="45.5" r="7.6" fill="#1FA86B" stroke="#4D2B0D" stroke-width="1.6"/>
      <circle cx="71.5" cy="45.5" r="7.6" fill="#1FA86B" stroke="#4D2B0D" stroke-width="1.6"/>
      <circle cx="44.8" cy="45.8" r="4.5" fill="#16211B"/><circle cx="71.2" cy="45.8" r="4.5" fill="#16211B"/>
      <circle cx="42.4" cy="43.2" r="2" fill="#FFF"/><circle cx="69" cy="43.2" r="2" fill="#FFF"/>
      <ellipse cx="34" cy="53.5" rx="4.2" ry="2.2" fill="#F47E96" opacity=".5"/><ellipse cx="82" cy="53.5" rx="4.2" ry="2.2" fill="#F47E96" opacity=".5"/>
      <path d="M54.8 53 L61.2 53 L58 56.5 Z" fill="#F07B93"/>
      <path d="M58 56.5 C58 60, 53 61.5, 50.2 58.8 M58 56.5 C58 60, 63 61.5, 65.8 58.8" fill="none" stroke="#6E3B10" stroke-width="1.8" stroke-linecap="round"/>
    </svg>`;
    function render() {
      root.innerHTML = `<div class="sb-wrap sb-pet-wrap">
        <div class="sb-bar" style="position:relative;z-index:3">
          <div class="sb-seg">
            <button type="button" data-pa="pet">👋 摸摸头</button>
            <button type="button" data-pa="fish">🐟 喂小鱼干</button>
            <button type="button" data-pa="done">🎬 导出报喜</button>
          </div>
          <label class="sb-scale">缩放 <input type="range" min="75" max="130" value="${scale}" id="sbPetScale" /> <b>${scale}%</b></label>
        </div>
        <div class="sb-pet-stage">
          <div class="sb-pet-bubble">${esc(msg)}</div>
          <div class="sb-pet-cat ${mood}" style="transform:scale(${(scale / 100).toFixed(2)})">${catSVG}</div>
        </div>
      </div>`;
    }
    const onClick = e => {
      const b = e.target.closest('[data-pa]'); if (!b) return;
      const a = b.dataset.pa;
      if (a === 'pet') { mood = 'happy'; msg = '呼噜呼噜~ 金渐层花花超喜欢被摸头！💛'; }
      else if (a === 'fish') { mood = 'jump'; msg = '咔嚓咔嚓！小鱼干太香啦，今天再肝十集！🐟'; }
      else { mood = 'jump'; msg = '叮咚！《闪婚总裁》全 80 集已无黑边导出完成 ✓'; }
      render();
    };
    const onInput = e => {
      if (e.target.id === 'sbPetScale') {
        scale = +e.target.value;
        const c = root.querySelector('.sb-pet-cat');
        const b = root.querySelector('.sb-scale b');
        if (c) c.style.transform = `scale(${(scale / 100).toFixed(2)})`;
        if (b) b.textContent = scale + '%';
      }
    };
    root.addEventListener('click', onClick);
    root.addEventListener('input', onInput);
    render();
    return () => { root.removeEventListener('click', onClick); root.removeEventListener('input', onInput); };
  }

  /* ── 沙盒 8：Skill 技能库与流程规范（SOP 模板切换 + JSON 导出） ── */
  function mountSkill(root, _tool, toast) {
    const sops = {
      roughcut: { name: '短剧粗剪 SOP', steps: [['🧩', 'Skill', 'done'], ['🎞', 'FunASR', 'done'], ['✂', '自动粗剪', 'run'], ['🖼', 'PSD封面', ''], ['🚀', '剪映草稿', '']], nodes: 5, time: '~3 分钟/集' },
      manga:    { name: '漫剧一致分镜 SOP', steps: [['📖', '拆场', 'done'], ['🎨', '角色三视图', 'done'], ['▧', '画布批生图', 'run'], ['🎬', '图生视频', ''], ['🎙', 'VoxCPM', '']], nodes: 5, time: '~8 分钟/集' },
      overseas: { name: '海外双语出片 SOP', steps: [['🌍', '选品BI', 'done'], ['🧼', '去硬字幕', 'done'], ['🔤', '双英对齐', 'run'], ['🎵', 'BGM卡点', ''], ['📦', '9:16交付', '']], nodes: 5, time: '~5 分钟/集' }
    };
    let cur = 'roughcut';
    function render() {
      const s = sops[cur];
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <div class="sb-seg">${Object.entries(sops).map(([k, v]) => `<button type="button" class="${k === cur ? 'on' : ''}" data-sop="${k}">${v.name}</button>`).join('')}</div>
          <button type="button" class="sb-act" data-exp>⬇ 导出 JSON</button>
        </div>
        <div class="m-flow" style="margin-top:14px">${s.steps.map((x, i) => `${i ? '<span class="m-arrow">→</span>' : ''}<div class="m-step ${x[2]}"><span>${x[0]}</span>${x[1]}</div>`).join('')}</div>
        <div class="sb-sop-meta"><span>节点数：<b>${s.nodes} 节点</b></span><span>预计耗时：<b>${s.time}</b></span><span style="color:var(--free);font-weight:700">✓ 可一键合成为影策画布节点图</span></div>
      </div>`;
    }
    const onClick = e => {
      const b = e.target.closest('[data-sop]'); if (b) { cur = b.dataset.sop; render(); return; }
      if (e.target.closest('[data-exp]')) {
        const s = sops[cur];
        const blob = new Blob([JSON.stringify({ schema: 'huahua.skill.sop/v1', id: cur, ...s }, null, 2)], { type: 'application/json' });
        const u = URL.createObjectURL(blob), a = document.createElement('a');
        a.href = u; a.download = `huahua-sop-${cur}.json`; document.body.appendChild(a); a.click(); a.remove();
        setTimeout(() => URL.revokeObjectURL(u), 5000);
        toast(`已导出「${s.name}」规范文件 (.json)`, '🧩', 2200);
      }
    };
    root.addEventListener('click', onClick);
    render();
    return () => root.removeEventListener('click', onClick);
  }

  /* ── 沙盒 9：游戏大厅（真实可玩迷你 2048） ── */
  function mount2048(root) {
    let grid = Array(16).fill(0), score = 0;
    function addTile() {
      const empty = grid.map((v, i) => v === 0 ? i : -1).filter(i => i >= 0);
      if (!empty.length) return;
      grid[empty[Math.floor(Math.random() * empty.length)]] = Math.random() < .85 ? 2 : 4;
    }
    function init() { grid = Array(16).fill(0); score = 0; addTile(); addTile(); }
    function slide(line) {
      const nz = line.filter(v => v);
      for (let i = 0; i < nz.length - 1; i++) {
        if (nz[i] === nz[i + 1]) { nz[i] *= 2; score += nz[i]; nz.splice(i + 1, 1); }
      }
      while (nz.length < 4) nz.push(0);
      return nz;
    }
    function move(dir) {
      const prev = grid.join(',');
      const g = [...grid];
      for (let i = 0; i < 4; i++) {
        let idxs = [0, 1, 2, 3].map(j => dir === 'L' ? i * 4 + j : dir === 'R' ? i * 4 + (3 - j) : dir === 'U' ? j * 4 + i : (3 - j) * 4 + i);
        const res = slide(idxs.map(k => g[k]));
        idxs.forEach((k, j) => { g[k] = res[j]; });
      }
      if (g.join(',') !== prev) { grid = g; addTile(); render(); }
    }
    function render() {
      root.innerHTML = `<div class="sb-wrap sb-2048">
        <div class="sb-bar">
          <span class="sb-hint">🏆 迷你 2048 · 得分 <b>${score}</b></span>
          <div class="sb-seg">
            <button type="button" data-mv="L">←</button><button type="button" data-mv="U">↑</button><button type="button" data-mv="D">↓</button><button type="button" data-mv="R">→</button>
            <button type="button" data-rst>重开</button>
          </div>
        </div>
        <div class="m-game" style="margin-top:8px">${grid.map(v => `<i style="${v ? `background:color-mix(in srgb,var(--gc) ${Math.min(92, Math.log2(v) * 10)}%,var(--surface));${v >= 64 ? 'color:#fff' : ''}` : ''};animation:none">${v || ''}</i>`).join('')}</div>
      </div>`;
    }
    const onClick = e => {
      const m = e.target.closest('[data-mv]'); if (m) { move(m.dataset.mv); return; }
      if (e.target.closest('[data-rst]')) { init(); render(); }
    };
    root.addEventListener('click', onClick);
    init(); render();
    return () => root.removeEventListener('click', onClick);
  }

  /* ── 沙盒 10：剧本查看器 & 文案处理（角色高亮 + 一键清洗时间码） ── */
  function mountScript(root) {
    const lines = [
      { role: '旁白', tc: '00:00:01,200 --> 00:00:04,100', text: '雨夜，总裁办公室落地窗外闪电划过。' },
      { role: '陆沉', tc: '00:00:04,200 --> 00:00:07,800', text: '把这份合同签了，明天起你就是星辰影业唯一的制片人。' },
      { role: '苏晚', tc: '00:00:08,000 --> 00:00:11,500', text: '陆总，三年前你也是这么说的——这次我只要拿回属于我的东西。' },
      { role: '陆沉', tc: '00:00:11,700 --> 00:00:14,200', text: '很好，那我们拭目以待。' }
    ];
    let role = '全部', clean = false;
    function render() {
      root.innerHTML = `<div class="sb-wrap">
        <div class="sb-bar">
          <div class="sb-seg">${['全部', '陆沉', '苏晚', '旁白'].map(r => `<button type="button" class="${r === role ? 'on' : ''}" data-rl="${r}">${r}</button>`).join('')}</div>
          <button type="button" class="sb-act" data-cln>${clean ? '显示时间码' : '🧼 一键清洗时间码'}</button>
        </div>
        <div class="sb-script">${lines.map(l => {
          const hit = role === '全部' || l.role === role;
          return `<div class="sb-sline${hit ? ' hit' : ' dim'}">${clean ? '' : `<code>${l.tc}</code>`}<b>${l.role}：</b><span>${esc(l.text)}</span></div>`;
        }).join('')}</div>
      </div>`;
    }
    const onClick = e => {
      const r = e.target.closest('[data-rl]'); if (r) { role = r.dataset.rl; render(); return; }
      if (e.target.closest('[data-cln]')) { clean = !clean; render(); }
    };
    root.addEventListener('click', onClick);
    render();
    return () => root.removeEventListener('click', onClick);
  }

  window.HHSandbox = { hasDemo, mount, cleanup, buildOfflineToolZip };
})();
