(function () {
  "use strict";

  const tabAssetBtn = document.querySelector("#tabAsset");
  const tabEpisodeBtn = document.querySelector("#tabEpisode");
  const tabScriptBtn = document.querySelector("#tabScript");
  const sectionAssetEl = document.querySelector("#sectionAsset");
  const sectionEpisodeEl = document.querySelector("#sectionEpisode");
  const sectionScriptEl = document.querySelector("#sectionScript");
  const pathCardEl = document.querySelector(".path-card");
  const scriptFileEl = document.querySelector("#scriptFile");
  const fileNameEl = document.querySelector("#scriptFileName");
  const summaryEl = document.querySelector("#scriptSummary");
  const oversizedEl = document.querySelector("#scriptOversizedSummary");
  const oversizedTitleEl = document.querySelector("#scriptOversizedTitle");
  const oversizedListEl = document.querySelector("#scriptOversizedList");
  const sceneAuditEl = document.querySelector("#scriptSceneAudit");
  const sceneAuditTitleEl = document.querySelector("#scriptSceneAuditTitle");
  const sceneAuditListEl = document.querySelector("#scriptSceneAuditList");
  const previewEl = document.querySelector("#scriptPreview");
  const statusEl = document.querySelector("#scriptStatus");
  const uploadBtn = document.querySelector("#uploadScript");
  const cancelBtn = document.querySelector("#cancelScriptUpload");
  const targetUrlEl = document.querySelector("#scriptTargetUrl");
  const continueModeEl = document.querySelector("#scriptContinueMode");

  const preserveChaptersEl = document.querySelector("#scriptPreserveChapters");
  let rawScriptText = null;
  let fileReadVersion = 0;
  let parsedScript = null;
  let uploadCancelled = false;
  let uploadRunning = false;

  for (const [id, kind] of [["scriptExportText", "txt"], ["scriptExportImage", "png"]]) {
    const button = document.getElementById(id);
    button?.addEventListener("click", async () => {
      if (!parsedScript) return;
      button.disabled = true;
      try {
        const saved = await globalThis.HuahuaScriptExport.exportReport(parsedScript, scriptFileEl.files?.[0]?.name, kind);
        if (saved) setScriptStatus(kind === "png" ? "完整小节汇总长图已保存。" : "完整小节汇总清单已保存。", "success");
      } catch (error) { setScriptStatus("导出失败：" + error.message, "error"); }
      finally { button.disabled = false; }
    });
  }

  function setScriptStatus(text, kind = "") {
    statusEl.textContent = text;
    statusEl.className = `script-status ${kind}`.trim();
  }

  function setTabVisual(activeButton) {
    [tabAssetBtn, tabEpisodeBtn, tabScriptBtn].forEach((button) => {
      if (!button) return;
      const active = button === activeButton;
      button.style.background = active ? "#fff" : "transparent";
      button.style.color = active ? "#00b96b" : "#666";
      button.style.fontWeight = active ? "bold" : "normal";
      button.style.boxShadow = active ? "0 1px 3px rgba(0,0,0,0.1)" : "none";
    });
  }

  function showDownloadTab(button) {
    if (uploadRunning) return;
    sectionScriptEl.style.display = "none";
    pathCardEl.style.display = "block";
    setTabVisual(button);
  }


  tabEpisodeBtn.addEventListener("click", () => showDownloadTab(tabEpisodeBtn));
  tabScriptBtn.addEventListener("click", async () => {

    sectionEpisodeEl.style.display = "none";
    document.getElementById("sectionAnalysis").style.display = "none";
    sectionScriptEl.style.display = "block";
    pathCardEl.style.display = "none";
    setTabVisual(tabScriptBtn);
    try {
      await syncTargetToCurrentPage();
      if (!parsedScript) setScriptStatus("目标地址已与上方当前章节页同步。请选择剧本文件。", "success");
    } catch (error) {
      targetUrlEl.value = "";
      setScriptStatus(error?.message || String(error), "error");
    }
  });

  function decodeTextFile(buffer) {
    const bytes = new Uint8Array(buffer);
    try {
      return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch (_) {
      try {
        return new TextDecoder("gb18030").decode(bytes);
      } catch (_) {
        return new TextDecoder().decode(bytes);
      }
    }
  }

  function decodeRtf(buffer) {
    let text = new TextDecoder("windows-1252").decode(buffer);
    text = text.replace(/\\u(-?\d+)\??/g, (_, value) => {
      let code = Number(value);
      if (code < 0) code += 65536;
      return String.fromCharCode(code);
    });
    text = text.replace(/\\'([0-9a-f]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)));
    text = text.replace(/\\(?:par|line)\b/g, "\n");
    text = text.replace(/\\tab\b/g, "\t");
    text = text.replace(/\\[a-z]+-?\d* ?/gi, "");
    return text.replace(/[{}]/g, "");
  }

  async function readScriptFile(file) {
    const extension = (file.name.split(".").pop() || "").toLowerCase();
    const buffer = await file.arrayBuffer();
    if (extension === "doc" || extension === "docx") {
      return readWordFileInWorker(buffer);
    }
    if (extension === "rtf") return decodeRtf(buffer);
    const text = decodeTextFile(buffer);
    if (extension === "html" || extension === "htm") {
      return new DOMParser().parseFromString(text, "text/html").body?.innerText || "";
    }
    return text;
  }

  function readWordFileInWorker(buffer) {
    if (typeof Worker !== "function") {
      if (!globalThis.WordFileReader?.extract) throw new Error("Word 读取组件未加载，请重新打开插件。");
      return globalThis.WordFileReader.extract(buffer);
    }
    return new Promise((resolve, reject) => {
      const requestId = `${Date.now()}-${Math.random().toString(16).slice(2)}`;
      const worker = new Worker(chrome.runtime.getURL("word-file-worker.js"));
      const finish = (callback) => {
        worker.onmessage = null;
        worker.onerror = null;
        worker.terminate();
        callback();
      };
      worker.onmessage = (event) => {
        const result = event.data || {};
        if (result.requestId !== requestId) return;
        if (result.ok) finish(() => resolve(result.text || ""));
        else finish(() => reject(new Error(result.error || "Word 文件读取失败。")));
      };
      worker.onerror = (event) => finish(() => reject(new Error(event.message || "Word 文件读取组件启动失败。")));
      worker.postMessage({ requestId, buffer }, [buffer]);
    });
  }

  function renderPreview(result) {
    const { stats, chapters } = result;
    summaryEl.hidden = false;
    const limit = stats.maximumCount || 1500;
    const preserve = stats.preserveChapters === true;
    summaryEl.textContent = preserve
      ? `识别 ${stats.sourceUnits} 个原章节，将原样创建 ${stats.outputChapters} 章，不拆分；仅标注超过 2000 字的章节。合计 ${stats.totalWordCount} 字。`
      : `识别 ${stats.sourceUnits} 个小节，将创建 ${stats.outputChapters} 章；${stats.splitUnits} 个小节因超过 1500 字被拆分。合计 ${stats.totalWordCount} 字。`;
    const oversized = stats.oversizedUnits || [];
    oversizedEl.hidden = false;
    oversizedEl.open = false;
    oversizedTitleEl.textContent = oversized.length
      ? `超过 ${limit} 字的小节汇总（${oversized.length} 个，点击查看）`
      : `超过 ${limit} 字的小节汇总：无`;
    oversizedListEl.innerHTML = "";
    oversized.forEach((item) => {
      const row = document.createElement("div");
      row.className = "script-oversized-row";
      row.textContent = `${item.title}：${item.wordCount} 字${preserve ? "（超过 2000 字，保留整章）" : ` → 拆为 ${item.parts} 章`}`;
      oversizedListEl.appendChild(row);
    });
    const mappings = stats.sceneMappings || [];
    sceneAuditEl.hidden = false;
    sceneAuditEl.open = false;
    sceneAuditTitleEl.textContent = `原文场次标注核对（${mappings.length} 个，点击查看）`;
    sceneAuditListEl.innerHTML = "";
    mappings.forEach((item) => {
      const row = document.createElement("div");
      row.className = "script-audit-row";
      row.textContent = `${item.sourceMarker} → ${item.title}`;
      sceneAuditListEl.appendChild(row);
    });
    previewEl.hidden = false;
    previewEl.innerHTML = "";
    chapters.forEach((chapter, index) => {
      const row = document.createElement("div");
      row.className = "script-preview-row";
      row.dataset.index = String(index);
      const title = document.createElement("span");
      title.textContent = chapter.title;
      const count = document.createElement("span");
      count.className = "script-preview-count";
      count.textContent = `${chapter.wordCount} 字${preserve && chapter.wordCount > limit ? " · 超过 2000 字" : ""}`;
      if (preserve && chapter.wordCount > limit) count.style.color = "#c66a00";
      row.append(title, count);
      previewEl.appendChild(row);
    });
  }

  function markPreview(index, state) {
    const row = previewEl.querySelector(`[data-index="${index}"]`);
    if (!row) return;
    row.classList.remove("active", "done", "failed");
    if (state) row.classList.add(state);
    if (state === "active") row.scrollIntoView({ block: "nearest" });
  }

  function parseSelectedScript() {
    parsedScript = null;
    uploadBtn.disabled = true;
    if (rawScriptText === null) return;
    parsedScript = globalThis.ScriptParser.parseScript(rawScriptText, { preserveChapters: preserveChaptersEl.checked, maximumCount: 1500 });
    renderPreview(parsedScript);
    uploadBtn.disabled = false;
    setScriptStatus("解析检查通过。确认预览后可开始上传。", "success");
  }

  preserveChaptersEl.addEventListener("change", () => {
    if (uploadRunning) return;
    try { parseSelectedScript(); }
    catch (error) {
      summaryEl.hidden = oversizedEl.hidden = sceneAuditEl.hidden = previewEl.hidden = true;
      setScriptStatus(error?.message || String(error), "error");
    }
  });

  scriptFileEl.addEventListener("change", async () => {
    if (uploadRunning) return;
    const readVersion = ++fileReadVersion;
    rawScriptText = null;
    parsedScript = null;
    uploadBtn.disabled = true;
    summaryEl.hidden = true;
    oversizedEl.hidden = true;
    oversizedEl.open = false;
    oversizedListEl.innerHTML = "";
    sceneAuditEl.hidden = true;
    sceneAuditEl.open = false;
    sceneAuditListEl.innerHTML = "";
    previewEl.hidden = true;
    previewEl.innerHTML = "";
    const file = scriptFileEl.files?.[0];
    if (!file) {
      fileNameEl.textContent = "尚未选择（支持 .doc / .docx / .txt 等）";
      return;
    }
    fileNameEl.textContent = `${file.name} · 正在读取…`;
    setScriptStatus("正在读取并识别剧集、场次和字数…");
    try {
      const rawText = await readScriptFile(file);
      if (readVersion !== fileReadVersion) return;
      rawScriptText = rawText;
      fileNameEl.textContent = `${file.name} · ${(file.size / 1024).toFixed(1)} KB`;
      parseSelectedScript();
    } catch (error) {
      if (readVersion !== fileReadVersion) return;
      fileNameEl.textContent = file.name;
      setScriptStatus(error?.message || String(error), "error");
    }
  });

  continueModeEl.addEventListener("change", () => {
    if (uploadRunning) return;
    uploadBtn.textContent = continueModeEl.checked ? "继续添加剧本到网页" : "自动添加剧本到网页";
    if (parsedScript) {
      setScriptStatus(
        continueModeEl.checked
          ? "继续添加模式已开启：自动识别网页最大场次，跳过该场次及之前内容，只上传后续场次，无需删除旧文件。"
          : "解析检查通过。确认预览后可开始上传。",
        "success"
      );
    }
  });

  function parseTargetUrl() {
    let url;
    try {
      url = new URL(targetUrlEl.value.trim());
    } catch (_) {
      throw new Error("目标章节页地址无效。");
    }
    if (!/(^|\.)831xz\.com$/i.test(url.hostname) || url.pathname !== "/section" || !/^\d+$/.test(url.searchParams.get("id") || "")) {
      throw new Error("目标地址必须是 https://w2.831xz.com/section?id=数字");
    }
    return url;
  }

  function isSectionUrl(value) {
    try {
      const url = new URL(value);
      return /(^|\.)831xz\.com$/i.test(url.hostname)
        && url.pathname === "/section"
        && /^\d+$/.test(url.searchParams.get("id") || "");
    } catch (_) {
      return false;
    }
  }

  async function findCurrentSectionTab() {
    const sourceTabId = Number(new URLSearchParams(location.search).get("sourceTab")) || 0;
    if (sourceTabId) {
      try {
        const source = await chrome.tabs.get(sourceTabId);
        if (isSectionUrl(source?.url)) return source;
      } catch (_) {}
    }
    const tabs = await chrome.tabs.query({ url: ["*://*.831xz.com/section*", "*://831xz.com/section*"] });
    const candidates = tabs.filter((tab) => isSectionUrl(tab.url));
    if (!candidates.length) throw new Error("上方当前网页不是有效章节页，请先打开 https://w2.831xz.com/section?id=数字");
    candidates.sort((left, right) => Number(Boolean(right.active)) - Number(Boolean(left.active))
      || Number(right.lastAccessed || 0) - Number(left.lastAccessed || 0));
    return candidates[0];
  }

  async function syncTargetToCurrentPage() {
    const tab = await findCurrentSectionTab();
    const current = new URL(tab.url);
    const target = new URL("/section", current.origin);
    target.searchParams.set("id", current.searchParams.get("id"));
    targetUrlEl.value = target.href;
    return { tab: await waitForTabReady(tab.id), url: target };
  }

  function normalizeChapterName(value) {
    return String(value || "").replace(/\s+/g, "").trim();
  }

  async function auditBlankFirstChapterPage(tabId, expectedCreationId) {
    const audit = await runPageApi(tabId, "list");
    if (String(audit.creationId) !== String(expectedCreationId)) {
      throw new Error("已阻止添加：目标章节页与上方当前网址不一致。");
    }
    const list = Array.isArray(audit.list) ? audit.list : [];
    const validOnlyFirst = list.length === 1 && normalizeChapterName(list[0]?.name) === "第1章";
    if (!validOnlyFirst) {
      const names = list.slice(0, 8).map((item) => item?.name || "未命名章节").join("、") || "无章节";
      throw new Error(`已阻止添加：左侧必须恰好只有“第1章”。当前共 ${list.length} 章（${names}），存在其他章节时不允许添加。`);
    }
    return true;
  }

  async function waitForTabReady(tabId, timeoutMs = 30000) {
    const started = Date.now();
    while (Date.now() - started < timeoutMs) {
      const tab = await chrome.tabs.get(tabId);
      if (tab.status === "complete") return tab;
      await new Promise((resolve) => setTimeout(resolve, 300));
    }
    throw new Error("目标章节页加载超时。");
  }

  async function findOrOpenTargetTab(url) {
    const sourceTabId = Number(new URLSearchParams(location.search).get("sourceTab")) || 0;
    if (sourceTabId) {
      try {
        const source = await chrome.tabs.get(sourceTabId);
        if (source.url) {
          const sourceUrl = new URL(source.url);
          if (/(^|\.)831xz\.com$/i.test(sourceUrl.hostname) && sourceUrl.pathname === "/section" && sourceUrl.searchParams.get("id") === url.searchParams.get("id")) {
            return waitForTabReady(source.id);
          }
        }
      } catch (_) {}
    }
    const tabs = await chrome.tabs.query({ url: ["*://*.831xz.com/section*", "*://831xz.com/section*"] });
    const matching = tabs.find((tab) => {
      try {
        const candidate = new URL(tab.url);
        return candidate.pathname === "/section" && candidate.searchParams.get("id") === url.searchParams.get("id");
      } catch (_) {
        return false;
      }
    });
    if (matching) return waitForTabReady(matching.id);
    const created = await chrome.tabs.create({ url: url.href, active: true });
    return waitForTabReady(created.id);
  }

  async function runPageApi(tabId, operation, payload = {}) {
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: async ({ operation, payload }) => {
        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
        const canonical = (value) => String(value || "").replace(/\r\n?/g, "\n").trim();
        const pageWordCount = (value) => {
          const source = canonical(value);
          const compact = source.replace(/ /g, "").replace(/\n/g, "").replace(/\*\*/g, "");
          return Math.floor((new TextEncoder().encode(source).length - compact.length) / 2);
        };
        const query = new URLSearchParams(location.search);
        const creationId = query.get("id");
        let token = localStorage.getItem("token") || "";
        if (token.startsWith('"')) {
          try { token = JSON.parse(token); } catch (_) {}
        }
        if (location.pathname !== "/section" || !creationId) throw new Error("当前不是章节管理页。");
        if (!token) { try { token = JSON.parse(localStorage.getItem("user") || "{}").token || ""; } catch (_) {} }
        if (!token) throw new Error("章节页尚未登录，请先在网页中登录。");

        const request = async (path, options = {}) => {
          const response = await fetch(`/api${path}`, {
            method: options.method || "GET",
            credentials: "include",
            cache: "no-store",
            headers: {
              Authorization: `Bearer ${token}`,
              ...(options.body ? { "Content-Type": "application/json" } : {})
            },
            body: options.body ? JSON.stringify(options.body) : undefined
          });
          if (!response.ok) throw new Error(`网页接口请求失败（${response.status}）`);
          const json = await response.json();
          if (json.code !== 0) throw new Error(json.msg || `网页接口返回错误 ${json.code}`);
          return json.data;
        };
        const getAll = () => request(`/chapter/getAll?creationId=${encodeURIComponent(creationId)}&sortType=asc&_=${Date.now()}`);
        const getDetail = (id) => request(`/chapter/getDetail?id=${encodeURIComponent(id)}&_=${Date.now()}`);

        if (operation === "ping") return { creationId, ok: true };
        if (operation === "list") {
          const list = await getAll();
          if (!Array.isArray(list)) throw new Error("网页章节列表无效，已停止上传。");
          return { creationId, list: (list || []).map((item) => ({ id: item.id, name: item.name, wordCount: item.wordCount })) };
        }
        if (operation === "verifyExisting") {
          const name = canonical(payload.name);
          const content = canonical(payload.content);
          const expectedCount = pageWordCount(content);
          for (let attempt = 0; attempt < 20; attempt += 1) {
            const list = await getAll();
            const candidates = (list || []).filter((item) => canonical(item.name) === name);
            for (const candidate of candidates) {
              const detail = await getDetail(candidate.id);
              const detailOk = canonical(detail?.name) === name && canonical(detail?.content) === content;
              const countOk = Number(candidate.wordCount) === expectedCount;
              if (detailOk && countOk) {
                return { id: candidate.id, name, wordCount: expectedCount, verified: true };
              }
            }
            await sleep(150);
          }
          throw new Error(`${name} 刷新后回读失败，已停止且不会重复新建。`);
        }
        if (operation === "addFast") {
          const name = canonical(payload.name);
          const content = canonical(payload.content);
          const expectedCount = pageWordCount(content);
          if (!name || /^第\s*\d+\s*章$/.test(name) || !content || expectedCount <= 0 || (payload.preserveChapters !== true && expectedCount > 1500)) {
            throw new Error("已阻止 0 字符、默认名称或超过 1500 字的章节。");
          }
          const before = await getAll();
          if (!Array.isArray(before)) throw new Error("网页章节列表无效，已停止上传。");
          const nameKey = (value) => canonical(value).normalize("NFKC")
            .replace(/^(?:场次|场景)\s*[:：]\s*/, "").replace(/[‐‑‒–—−]/g, "-")
            .replace(/\s/g, "").replace(/\d+/g, (number) => String(Number(number)));
          if (before.some((item) => nameKey(item.name) === nameKey(name))) {
            throw new Error(`${name} 已存在，未重复创建。请使用继续添加重新识别续传位置。`);
          }
          const added = await request("/chapter/add", {
            method: "POST",
            body: { creationId, name, content }
          });
          const id = added && typeof added === "object" ? added.id : added;
          return { id: id ?? null, name, wordCount: expectedCount, submitted: true };
        }
        if (operation === "verifyBatch") {
          const items = Array.isArray(payload.items) ? payload.items.map((item) => ({
            id: item.id,
            name: canonical(item.name),
            content: canonical(item.content),
            wordCount: pageWordCount(item.content)
          })) : [];
          if (!items.length) return { verified: true, count: 0 };
          let lastProblem = "";
          for (let attempt = 0; attempt < 25; attempt += 1) {
            const list = await getAll();
            const resolved = items.map((item) => {
              const exactId = item.id === undefined || item.id === null ? null
                : (list || []).find((row) => String(row.id) === String(item.id));
              const row = exactId || (list || []).find((candidate) => canonical(candidate.name) === item.name);
              return { item, row };
            });
            if (resolved.every(({ row }) => Boolean(row))) {
              const details = await Promise.all(resolved.map(({ row }) => getDetail(row.id)));
              const problems = resolved.map(({ item, row }, index) => {
                const detail = details[index];
                if (canonical(detail?.name) !== item.name) return `${item.name} 标题不一致`;
                if (canonical(detail?.content) !== item.content) return `${item.name} 正文不一致`;
                if (Number(row.wordCount) !== item.wordCount) return `${item.name} 字数不一致`;
                return "";
              }).filter(Boolean);
              if (!problems.length) return { verified: true, count: items.length };
              lastProblem = problems[0];
            } else {
              lastProblem = `${resolved.find(({ row }) => !row)?.item.name || "章节"} 尚未出现在左侧列表`;
            }
            await sleep(160);
          }
          throw new Error(`批量刷新后校验失败：${lastProblem || "网页尚未同步"}。已停止且不会重复新增。`);
        }
        if (operation !== "addAndVerify") throw new Error("未知的上传操作。");

        const name = canonical(payload.name);
        const content = canonical(payload.content);
        const expectedCount = pageWordCount(content);
        if (!name || /^第\s*\d+\s*章$/.test(name) || !content || expectedCount <= 0 || (payload.preserveChapters !== true && expectedCount > 1500)) {
          throw new Error("已阻止 0 字符、默认名称或超过 1500 字的章节。");
        }
        const before = await getAll();
        const existingWithSameName = (before || []).filter((item) => canonical(item.name) === name);
        for (const existing of existingWithSameName) {
          const existingDetail = await getDetail(existing.id);
          const sameContent = canonical(existingDetail?.name) === name && canonical(existingDetail?.content) === content;
          const sameCount = Number(existing.wordCount) === expectedCount;
          if (sameContent && sameCount) {
            return { id: existing.id, name, wordCount: expectedCount, verified: true, skipped: true };
          }
        }
        if (existingWithSameName.length) {
          throw new Error(`${name} 已存在，但网页中的正文与本次剧本不同。请先核对或改名，扩展未创建重复章节。`);
        }
        const beforeIds = new Set((before || []).map((item) => String(item.id)));
        const added = await request("/chapter/add", {
          method: "POST",
          body: { creationId, name, content }
        });
        let createdId = added && typeof added === "object" ? added.id : added;
        let list = [];
        const findCreated = async () => {
          list = await getAll();
          if (createdId !== undefined && createdId !== null && String(createdId)) {
            return (list || []).find((item) => String(item.id) === String(createdId));
          }
          const candidate = (list || []).find((item) => !beforeIds.has(String(item.id)) && canonical(item.name) === name);
          if (candidate) createdId = candidate.id;
          return candidate;
        };
        let listItem = null;
        for (let attempt = 0; attempt < 30; attempt += 1) {
          listItem = await findCreated();
          if (listItem && createdId !== undefined && createdId !== null) break;
          await sleep(350);
        }
        if (!listItem || createdId === undefined || createdId === null) {
          throw new Error(`${name} 已提交，但网页未返回新章节编号，已安全停止。`);
        }

        let detail = await getDetail(createdId);
        if (canonical(detail?.name) !== name || canonical(detail?.content) !== content) {
          await request("/chapter/update", {
            method: "POST",
            body: { ...detail, id: createdId, creationId, name, content }
          });
        }

        for (let attempt = 0; attempt < 50; attempt += 1) {
          detail = await getDetail(createdId);
          list = await getAll();
          listItem = (list || []).find((item) => String(item.id) === String(createdId));
          const detailOk = canonical(detail?.name) === name && canonical(detail?.content) === content;
          const listNameOk = canonical(listItem?.name) === name;
          const listCount = Number(listItem?.wordCount);
          const countOk = Number.isFinite(listCount) && listCount === expectedCount;
          if (detailOk && listNameOk && countOk) {
            return { id: createdId, name, wordCount: expectedCount, verified: true };
          }
          await sleep(400);
        }
        throw new Error(`${name} 保存回读不一致（标题、正文或左侧字数未同步），已停止新建下一章。`);
      },
      args: [{ operation, payload }]
    });
    const first = results?.[0];
    if (!first) throw new Error("无法连接目标章节页。");
    return first.result;
  }

  function setUploadBusy(busy) {
    uploadRunning = busy;
    uploadBtn.disabled = busy || !parsedScript;
    scriptFileEl.disabled = busy;
    targetUrlEl.disabled = busy;
    continueModeEl.disabled = busy;
    preserveChaptersEl.disabled = busy;
    cancelBtn.hidden = !busy;

    tabEpisodeBtn.disabled = busy;
  }

  cancelBtn.addEventListener("click", () => {
    uploadCancelled = true;
    cancelBtn.disabled = true;
    cancelBtn.textContent = "正在安全停止（当前章校验后结束）…";
    setScriptStatus("已收到取消请求：不会再新建下一章，当前章仍会完成保存与校验。", "error");
  });

  uploadBtn.addEventListener("click", async () => {
    if (!parsedScript || uploadRunning) return;
    let entries = parsedScript.chapters.map((chapter, index) => ({ chapter, index }));
    let skippedCount = 0;
    const continueMode = continueModeEl.checked;
    uploadCancelled = false;
    cancelBtn.disabled = false;
    cancelBtn.textContent = "🛑 取消上传";
    setUploadBusy(true);
    let completed = 0;
    let activeIndex = -1;
    try {
      setScriptStatus(continueMode ? "正在同步上方网址并检查现有章节…" : "正在同步上方网址并审核左侧章节列表…");
      const currentTarget = await syncTargetToCurrentPage();
      const targetUrl = parseTargetUrl();
      const targetTab = currentTarget.tab;
      const ping = await runPageApi(targetTab.id, "ping");
      if (String(ping.creationId) !== targetUrl.searchParams.get("id")) throw new Error("目标作品编号与网页不一致。");
      if (continueMode) {
        const existing = await runPageApi(targetTab.id, "list");
        const plan = globalThis.ScriptParser.planContinuation(parsedScript.chapters, existing.list, { preserveChapters: parsedScript.stats.preserveChapters });
        entries = plan.pending;
        skippedCount = plan.skipped.length;
        plan.skipped.forEach(({ index }) => {
          markPreview(index, "done");
          const row = previewEl.children[index];
          if (row) row.title = "已跳过：不晚于网页已有最大场次";
        });
        setScriptStatus(`网页已有最大场次：${plan.latestTitle || "无"}；跳过 ${skippedCount} 章，待上传 ${entries.length} 章。`, "success");
        if (!entries.length) {
          setScriptStatus(`无需上传：网页已有最大场次 ${plan.latestTitle || "无"}，本地 ${skippedCount} 章均已跳过，没有后续新场次。`, "success");
          return;
        }
      } else {
        await auditBlankFirstChapterPage(targetTab.id, targetUrl.searchParams.get("id"));
        setScriptStatus("网址一致且左侧仅有第1章，审核通过，准备添加剧本…", "success");
      }

      const verifyBatchSize = 10;
      let pendingVerify = [];
      for (let index = 0; index < entries.length; index += 1) {
        if (uploadCancelled) break;
        activeIndex = entries[index].index;
        const chapter = entries[index].chapter;
        markPreview(activeIndex, "active");
        setScriptStatus(`已跳过 ${skippedCount} 章；正在${continueMode ? "继续添加" : "快速新建"} ${chapter.title}（${index + 1}/${entries.length}，本批 ${pendingVerify.length + 1}/${verifyBatchSize}）…`);
        try {
          // 普通添加和继续添加统一走快速提交；每 10 章刷新一次并批量回读校验。
          // 接口偶尔不返回新增 id 时保留 null，由 verifyBatch 按章节名兜底定位，避免空对象取 id 崩溃。
          const submitted = await runPageApi(targetTab.id, "addFast", { name: chapter.title, content: chapter.content, preserveChapters: parsedScript.stats.preserveChapters === true });
          pendingVerify.push({ index: activeIndex, id: submitted?.id ?? null, name: chapter.title, content: chapter.content });
        } catch (error) {
          markPreview(activeIndex, "failed");
          throw error;
        }

        const shouldVerify = pendingVerify.length >= verifyBatchSize || index === entries.length - 1 || uploadCancelled;
        if (shouldVerify) {
          const batch = pendingVerify;
          setScriptStatus(`已提交 ${index + 1}/${entries.length} 章，正在刷新并一次校验本批 ${batch.length} 章…`);
          try {
            await chrome.tabs.reload(targetTab.id);
            await waitForTabReady(targetTab.id, 30000);
            await runPageApi(targetTab.id, "verifyBatch", {
              items: batch.map((item) => ({ id: item.id, name: item.name, content: item.content }))
            });
            batch.forEach((item) => markPreview(item.index, "done"));
            completed += batch.length;
            pendingVerify = [];
          } catch (error) {
            batch.forEach((item) => markPreview(item.index, "failed"));
            throw error;
          }
        }
      }

      if (uploadCancelled) {
        setScriptStatus(`已安全取消：完成并校验 ${completed} 章，未再创建后续章节。`, "error");
      } else {
        const oversizedCount = parsedScript.stats.oversizedUnits?.length || 0;
        if (oversizedCount) oversizedEl.open = true;
        setScriptStatus(`${continueMode ? "继续添加完成" : "上传完成"}：跳过 ${skippedCount} 章，新上传 ${completed}/${entries.length} 章均已回读标题、正文和左侧字数。超过 ${parsedScript.stats.maximumCount || 1500} 字的原场次共 ${oversizedCount} 个，汇总见上方。`, "success");
      }
    } catch (error) {
      if (activeIndex >= 0) markPreview(activeIndex, "failed");
      setScriptStatus(`${error?.message || String(error)} 已停止，未新建下一章。`, "error");
    } finally {
      setUploadBusy(false);
      cancelBtn.disabled = false;
      cancelBtn.textContent = "🛑 取消上传";
    }
  });
})();
