(function (root) {
  async function pageAction({ operation, payload = {} }) {
    const match = location.pathname.match(/^\/video-generation\/(\d+)\/clip-manage\/?$/);
    const creationId = match?.[1];
    if (!/^https:\/\/(?:[\w-]+\.)?831xz\.com\//.test(location.href) || !creationId ||
        (payload.creationId && String(payload.creationId) !== creationId)) throw Error('页面或作品已切换，请返回原片段管理页重新识别。');
    const check = () => { if (location.pathname.replace(/\/$/, '') !== `/video-generation/${creationId}/clip-manage`) throw Error('页面已切换，已停止提交。'); };
    let token = localStorage.getItem('token') || '';
    try { if (token.startsWith('"')) token = JSON.parse(token); if (!token) token = JSON.parse(localStorage.getItem('user') || '{}').token || ''; } catch (_) {}
    if (!token) throw Error('请先登录 831。');
    async function api(path, body) {
      check();
      const controller = new AbortController(), timer = setTimeout(() => controller.abort(), 90000);
      try {
        const response = await fetch('/api' + path, { method: body === undefined ? 'GET' : 'POST', credentials: 'include', cache: 'no-store', signal: controller.signal,
          headers: { Authorization: 'Bearer ' + token, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) }, body: body === undefined ? undefined : JSON.stringify(body) });
        const value = await response.json();
        if (!response.ok || Number(value.code) !== 0) throw Error(value.msg || value.message || '831 接口请求失败');
        check(); return value.data;
      } finally { clearTimeout(timer); }
    }
    const list = value => { if (Array.isArray(value)) return value; if (Array.isArray(value?.list)) return value.list; throw Error('831 列表格式变化，已停止。'); };
    const getChapters = async () => {
      const rows = list(await api('/chapter/getAll?creationId=' + creationId + '&sortType=asc'));
      const ids = new Set();
      return rows.map(row => {
        if (row.id == null || ids.has(String(row.id)) || (row.creationId != null && String(row.creationId) !== creationId)) throw Error('章节编号或所属作品异常。');
        ids.add(String(row.id));
        const shot = Number(row.shotAnalysisStatus), material = Number(row.analysisStatus), count = Number(row.wordCount) || 0;
        let state = 'unknown', status = '状态未知，未提交';
        if (shot === 1 || shot === 4 || Number(row.aiRunStatus) === 1) { state = 'running'; status = '排队 / 分镜分析中'; }
        else if (shot === 2) { state = 'success'; status = '分镜分析完成'; }
        else if (material !== 2) { state = 'blocked'; status = '剧本信息尚未分析完成'; }
        else if (count <= 0 || count > 4000) { state = 'blocked'; status = count <= 0 ? '正文为空' : '超过网站 4000 字限制'; }
        else if (shot === 0 || shot === 3) { state = shot === 3 ? 'failed' : 'waiting'; status = shot === 3 ? '分镜分析失败' : '待分析分镜'; }
        return { id: row.id, title: row.name || String(row.id), wordCount: count, state, status, analysisStatus: material };
      });
    };
    if (operation === 'status') {
      const chapters = await getChapters();
      let requestComplete = false;
      if (payload.requestId && payload.chapterId && chapters.some(c=>String(c.id)===String(payload.chapterId)&&c.state==='success')) {
        const records = list(await api('/ai/chapter/shotRecordList?chapterId=' + encodeURIComponent(payload.chapterId)));
        requestComplete = records.some(r=>String(r.requestId)===String(payload.requestId) && Boolean(r.content));
      }
      return { creationId, chapters, requestComplete };
    }
    if (operation === 'scan') {
      const [chapters, prompts, models, suppliers] = await Promise.all([getChapters(), api('/modelDetail/getAll?type=3'), api('/model/queryByType'), api('/supplierModelPrice/queryByType?type=3')]);
      return { creationId, url: location.href, chapters, prompts: list(prompts), models: list(models?.[3] || []), suppliers: list(suppliers) };
    }
    if (operation === 'prompt') {
      const detail = await api('/modelDetail/getDetail?id=' + encodeURIComponent(payload.promptId));
      if (detail?.modelFields != null && !Array.isArray(detail.modelFields)) throw Error('提示词字段格式异常。');
      return { fields: detail?.modelFields || [] };
    }
    if (operation !== 'start') throw Error('未知分镜操作');
    if (!payload.promptId || !payload.modelId || !payload.supplierId || !payload.requestId || !Array.isArray(payload.modelFields)) throw Error('请选择提示词、模型、供应商并填写提示词参数。');
    const chapters = await getChapters(), chapter = chapters.find(c => String(c.id) === String(payload.chapterId));
    if (!chapter) throw Error('章节已删除或不属于当前作品。');
    if (chapter.state === 'running') return { submitted: false, running: true };
    if (chapter.state === 'success' && !payload.force) return { submitted: false, complete: true };
    if (!['waiting', 'failed', ...(payload.force ? ['success'] : [])].includes(chapter.state) || chapter.analysisStatus !== 2 || chapter.wordCount > 4000 || chapter.wordCount <= 0) throw Error(chapter.title + ' 当前状态不可分析：' + chapter.status);
    if (chapters.some(c => c.state === 'running')) throw Error('仍有分镜任务运行，请等待完成后继续。');
    await api('/ai/chapter/shotRecord', { requestId: payload.requestId, chapterId: chapter.id, supplierId: payload.supplierId, modelId: payload.modelId, modelDetailId: payload.promptId,
      modelFields: payload.modelFields.map(f => ({ id: f.id, sign: f.sign, content: f.content })) });
    return { submitted: true, id: chapter.id };
  }

  async function runAll({ scan, settings, call, force = false, cancelled = () => false, onUpdate = () => {}, sleep = ms => new Promise(r => setTimeout(r, ms)), now = Date.now, timeout = 30 * 60 * 1000, requestId = () => crypto.randomUUID() }) {
    const failures = [], pending = [];
    let submitted = 0, completed = 0;
    const rows = scan.chapters;
    const todo = rows.filter(c => ['waiting', 'failed', 'running'].includes(c.state) || (force && c.state === 'success'));
    const scope = { ...settings, creationId: scan.creationId };
    async function status() { const value = await call('status', scope); onUpdate(value); return value.chapters; }
    async function settle(id, requireTransition = false, submittedRequestId = null) {
      const deadline = now() + timeout;
      let seenRunning = false;
      while (now() < deadline) {
        const value = await call('status', {...scope,chapterId:id,requestId:requireTransition ? submittedRequestId : undefined});
        onUpdate(value);
        const current = value.chapters.find(c => String(c.id) === String(id));
        if (!current) throw Error('章节已删除，停止批量分析。');
        if (current.state === 'running') seenRunning = true;
        if (current.state === 'success' && (!requireTransition || seenRunning || value.requestComplete)) return current;
        if (['failed','blocked','unknown'].includes(current.state) && (!requireTransition || seenRunning)) return current;
        await sleep(2500);
      }
      throw Error('等待分镜结果超时，未重复提交。请稍后重新识别状态。');
    }
    // Existing jobs must settle before new submissions; never resubmit running IDs.
    for (const row of rows.filter(c => c.state === 'running')) {
      const result = await settle(row.id);
      if (result.state === 'success') completed++; else failures.push(row.title + '：' + result.status);
    }
    for (const row of todo.filter(c => c.state !== 'running')) {
      if (cancelled()) break;
      const current = (await status()).find(c => String(c.id) === String(row.id));
      if (!current) throw Error('章节已删除，停止批量分析。');
      if (current.state === 'success' && !force) continue;
      if (current.state === 'running') { await settle(row.id); continue; }
      const id = requestId();
      // A transport error may occur after server acceptance. Do not retry POST.
      const result = await call('start', { ...scope, chapterId: row.id, requestId: id, force });
      if (result.complete) continue;
      if (result.submitted) submitted++;
      const terminal = await settle(row.id, result.submitted && (current.state === 'success' || current.state === 'failed'), id);
      if (terminal.state === 'success') completed++; else failures.push(row.title + '：' + terminal.status);
    }
    const final = await status();
    for (const row of final) if (row.state !== 'success') pending.push(row.title + '：' + row.status);
    return { submitted, completed, failures, pending, cancelled: cancelled() };
  }
  const api = { pageAction, runAll };
  root.HuahuaSegments = api;
  if (typeof module === 'object') module.exports = api;
})(globalThis);
