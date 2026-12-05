const PAGE_TYPES = {
  "character-manage": "角色管理",
  "props-manage": "道具管理",
  "creature-manage": "生物管理",
  "scene-manage": "场景管理"
};

const SITE_831_ORIGIN = "https://w2.831xz.com";

function canonical831Url(address) {
  try {
    const url = new URL(String(address || ""));
    if (url.protocol !== "https:" || url.port || url.username || url.password ||
        !["831xz.com", "www.831xz.com", "w1.831xz.com", "w2.831xz.com"].includes(url.hostname)) return null;
    url.hostname = "w2.831xz.com";
    return url;
  } catch (_) { return null; }
}

function chapterStoryboardUrl(address, projectId, chapterId, title) {
  const saved = canonical831Url(address);
  if (saved && /^\/video-storyboarding\/\d+\/storyboard\/\d+\/?$/i.test(saved.pathname)) return saved.href;
  if (!/^\d+$/.test(projectId) || !/^\d+$/.test(chapterId)) return "";
  const url = new URL(`/video-storyboarding/${projectId}/storyboard/${chapterId}`, SITE_831_ORIGIN);
  url.searchParams.set("lastFragmentId", chapterId);
  url.searchParams.set("title", title);
  return url.href;
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
let cancelRequested = false;
const cancelledEpisodeSessions = new Set();
const episodeTransferActivity = new Map();
const episodePageBatches = new Map();
const costScanPageBatches = new Map();
const COST_SCAN_CHECKPOINT_KEY = "huahua831CostScanCheckpointV1";
const COST_SCAN_PENDING_RESULTS_KEY = "huahua831CostPendingResultsV1";
const EPISODE_DOWNLOAD_TASKS_KEY = "huahua831EpisodeDownloadTasksV1";
const runningEpisodeDownloads = new Map();
const storageGetCompat = (key) => new Promise((resolve) => chrome.storage.local.get([key], (value) => resolve(value?.[key] || {})));
const storageSetCompat = (value) => new Promise((resolve) => chrome.storage.local.set(value, resolve));

async function saveEpisodeDownloadTask(sessionId, patch) {
  const id = String(sessionId || "").trim();
  if (!id) return;
  const root = await storageGetCompat(EPISODE_DOWNLOAD_TASKS_KEY);
  const previous = root[id] || {};
  root[id] = { ...previous, ...patch, sessionId: id, updatedAt: Date.now() };
  // 只保留最近 20 个批次，防止长期使用后本机存储无限增长。
  const entries = Object.entries(root).sort((left, right) => Number(right[1]?.updatedAt || 0) - Number(left[1]?.updatedAt || 0));
  const trimmed = Object.fromEntries(entries.slice(0, 20));
  await storageSetCompat({ [EPISODE_DOWNLOAD_TASKS_KEY]: trimmed });
}

function startEpisodeDownloadDetached(message, runner) {
  const sessionId = String(message?.sessionId || crypto.randomUUID());
  if (runningEpisodeDownloads.has(sessionId)) return sessionId;
  const task = (async () => {
    await saveEpisodeDownloadTask(sessionId, {
      state: "running",
      error: "",
      summary: [],
      startedAt: Date.now(),
      episodeCount: Array.isArray(message?.episodes) ? message.episodes.length : 0,
    });
    try {
      const result = await runner({ ...message, sessionId });
      await saveEpisodeDownloadTask(sessionId, { state: "complete", result, summary: result?.summary || [] });
      chrome.runtime.sendMessage({ type: "EPISODE_DOWNLOAD_FINISHED", sessionId, ok: true, result }).catch(() => {});
    } catch (error) {
      const reason = error?.message || String(error);
      await saveEpisodeDownloadTask(sessionId, { state: "error", error: reason });
      chrome.runtime.sendMessage({ type: "EPISODE_DOWNLOAD_FINISHED", sessionId, ok: false, error: reason }).catch(() => {});
    } finally {
      runningEpisodeDownloads.delete(sessionId);
    }
  })();
  runningEpisodeDownloads.set(sessionId, task);
  return sessionId;
}
const sendTabMessageCompat = (tabId, message, timeoutMs = 12000) => new Promise((resolve) => {
  const id = Number(tabId) || 0;
  if (!id) { resolve({ ok: false, error: "没有原片段管理页" }); return; }
  let settled = false;
  const finish = (value) => { if (settled) return; settled = true; resolve(value); };
  const timer = setTimeout(() => finish({ ok: false, error: "逐章结果回传超时" }), timeoutMs);
  try {
    chrome.tabs.sendMessage(id, message, (response) => {
      clearTimeout(timer);
      const error = chrome.runtime.lastError;
      finish(error ? { ok: false, error: error.message } : (response || { ok: true }));
    });
  } catch (error) {
    clearTimeout(timer);
    finish({ ok: false, error: error?.message || String(error) });
  }
});

function numberToChinese(value) {
  const digits = ["零", "一", "二", "三", "四", "五", "六", "七", "八", "九"];
  const units = ["", "十", "百", "千"];
  const chars = String(Math.max(0, Math.floor(Number(value)))).split("").map(Number);
  let result = "";
  let pendingZero = false;
  chars.forEach((digit, index) => {
    const unit = chars.length - index - 1;
    if (digit === 0) { pendingZero = result.length > 0; return; }
    if (pendingZero) { result += "零"; pendingZero = false; }
    if (!(digit === 1 && unit === 1 && result === "")) result += digits[digit];
    result += units[unit] || "";
  });
  return result || "零";
}

function normalizeChapterTitle(title, fallbackNumber) {
  const text = String(title || "").trim();
  const numeric = text.match(/^\s*(\d+)\s*[-－–—]\s*(\d+)(?:\s*[-－–—]\s*(\d+))?\s*$/);
  if (numeric) return numeric[3] ? `${numeric[1]}-${numeric[2]}-${numeric[3]}` : `${numeric[1]}-${numeric[2]}`;
  const arabic = text.match(/第?\s*(\d+)\s*[章节集]/);
  if (arabic) return `第${numberToChinese(Number(arabic[1]))}章`;
  const chinese = text.match(/第[零一二三四五六七八九十百千两]+章/);
  if (chinese) return chinese[0].replace("两", "二");
  return `第${numberToChinese(fallbackNumber)}章`;
}

function cleanName(value) {
  return String(value || "未命名")
    .replace(/[<>:"/\\|?*\x00-\x1f]/g, "_")
    .replace(/[. ]+$/g, "")
    .replace(/\s+/g, " ")
    .trim().slice(0, 120) || "未命名";
}

chrome.action.onClicked.addListener((tab) => {
  const sourceTab = tab?.id || "";
  chrome.windows.create({
    url: chrome.runtime.getURL(`popup.html?sourceTab=${sourceTab}`),
    type: "popup",
    width: 380,
    height: 600,
    focused: true
  });
});

// WebView2 的扩展运行时仍要求 tabs API 采用回调形式；统一封装后可同时兼容普通 Chrome。
function normalizeTabId(tabId) {
  const value = Number(tabId);
  if (!Number.isSafeInteger(value) || value < 0) {
    throw new Error(`内置浏览器未返回有效页面编号：${String(tabId)}`);
  }
  return value;
}

function getTabCompat(tabId) {
  const id = normalizeTabId(tabId);
  return new Promise((resolve, reject) => {
    chrome.tabs.get(id, (tab) => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message));
      else resolve(tab);
    });
  });
}

function queryTabsCompat(options) {
  return new Promise((resolve, reject) => {
    chrome.tabs.query(options, (tabs) => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message));
      else resolve(Array.isArray(tabs) ? tabs : []);
    });
  });
}

function createTabCompat(options) {
  return new Promise((resolve, reject) => {
    chrome.tabs.create(options, (tab) => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message));
      else {
        try { resolve({ ...tab, id: normalizeTabId(tab?.id) }); }
        catch (invalidId) {
          // WebView2 经 NewWindowRequested 创建的页面经常在 create 回调中不给 id，
          // 但页面随后会出现在 tabs.query 中。按目标 URL 轮询反查真实编号。
          (async () => {
            const target = String(options?.url || "").replace(/#.*$/, "");
            for (let attempt = 0; attempt < 40; attempt += 1) {
              await sleep(150);
              let tabs = [];
              try { tabs = await queryTabsCompat({}); } catch (_) { }
              const match = tabs.find((item) => {
                const candidate = String(item?.url || "").replace(/#.*$/, "");
                return Number.isSafeInteger(Number(item?.id)) && Number(item.id) >= 0
                  && (candidate === target || (target && candidate.startsWith(target)));
              });
              if (match) { resolve({ ...match, id: normalizeTabId(match.id) }); return; }
            }
            reject(invalidId);
          })();
        }
      }
    });
  });
}

function removeTabCompat(tabId) {
  let id;
  try { id = normalizeTabId(tabId); }
  catch (_) { return Promise.resolve(); }
  return new Promise((resolve) => {
    chrome.tabs.remove(id, () => resolve());
  });
}

function updateTabCompat(tabId, options) {
  const id = normalizeTabId(tabId);
  return new Promise((resolve, reject) => {
    chrome.tabs.update(id, options, (tab) => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message));
      else resolve(tab || { id });
    });
  });
}

async function waitForTab(tabId, timeoutMs = 30000) {
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    if (cancelRequested) throw new Error("用户取消了任务");
    const tab = await getTabCompat(tabId);
    if (tab.status === "complete") return;
    await sleep(350);
  }
  throw new Error("页面加载超时");
}

async function requestScan(tabId, sessionId) {
  let lastError;
  for (let attempt = 0; attempt < 12; attempt += 1) {
    if (cancelRequested) throw new Error("用户取消了任务");
    try {
      const result = await chrome.tabs.sendMessage(tabId, { type: "SCAN_831_PAGE", allEntities: true, stream: true, sessionId });
      if (result?.ok) return result;
      lastError = new Error(result?.error || "页面扫描失败");
    } catch (error) {
      lastError = error;
    }
    await sleep(500);
  }
  throw lastError || new Error("无法连接素材页面");
}

async function batchCollect({ projectId, pageKeys, sessionId }) {
  const collectPage = async (pageKey, index) => {
    if (cancelRequested) throw new Error("用户取消了任务");
    const label = PAGE_TYPES[pageKey] || pageKey;
    chrome.runtime.sendMessage({ type: "BATCH_PROGRESS", text: `正在收集 ${label}（${index + 1}/${pageKeys.length}）…` }).catch(() => {});
    let tab;
    try {
      tab = await createTabCompat({
        url: `https://w2.831xz.com/video-generation/${encodeURIComponent(projectId)}/${pageKey}`,
        active: false
      });
      await waitForTab(tab.id);
      const scan = await requestScan(tab.id, sessionId);
      return { label, found: scan.found || 0, expected: scan.expected || 0, skipped: scan.skipped || 0, saved: scan.saved || 0, failures: scan.failures || 0, error: "" };
    } catch (error) {
      return { label, found: 0, saved: 0, failures: 0, error: error?.message || String(error) };
    } finally {
      if (tab?.id) await removeTabCompat(tab.id);
    }
  };

  // 两个分类同时识别和写盘，在共享盘与普通办公网络上兼顾速度和稳定性。
  const summary = new Array(pageKeys.length);
  let nextIndex = 0;
  const workers = Array.from({ length: Math.min(2, pageKeys.length) }, async () => {
    while (nextIndex < pageKeys.length) {
      const index = nextIndex++;
      summary[index] = await collectPage(pageKeys[index], index);
    }
  });
  await Promise.all(workers);
  return { summary };
}

function executeScriptCompat(options) {
  return new Promise((resolve, reject) => {
    chrome.scripting.executeScript(options, (results) => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message)); else resolve(Array.isArray(results) ? results : []);
    });
  });
}

async function discover831Projects() {
  let tab;
  try {
    tab = await createTabCompat({ url: "https://w2.831xz.com/works", active: false });
    await waitForTab(tab.id, 45000);
    await sleep(2500);
    const results = await executeScriptCompat({
      target: { tabId: tab.id },
      func: async () => {
        const found = new Map();
        const add = (id, name = "") => {
          const value = String(id || "").trim();
          if (!/^\d{2,12}$/.test(value)) return;
          const clean = String(name || "").replace(/\s+/g, " ").trim().slice(0, 160);
          if (!found.has(value) || (!found.get(value) && clean)) found.set(value, clean);
        };
        const scanDom = () => {
          document.querySelectorAll("a[href],[data-id],[data-creation-id],[data-project-id]").forEach((node) => {
            const href = node.getAttribute("href") || "";
            const match = href.match(/\/(?:video-generation|section)\/(\d+)|[?&](?:id|creationId)=(\d+)/i);
            if (match) add(match[1] || match[2], node.closest("[class*=card]")?.innerText || node.innerText || "");
            add(node.dataset?.creationId || node.dataset?.projectId, node.closest("[class*=card]")?.innerText || "");
          });
          const html = document.body?.innerHTML || "";
          for (const match of html.matchAll(/(?:video-generation\/|creationId[\\"':=\s]+|projectId[\\"':=\s]+)(\d{2,12})/gi)) add(match[1]);
          // 作品卡由 React 渲染时，项目编号通常只存在于按钮/卡片的
          // __reactProps / __reactFiber 私有对象中，DOM 上没有 href 或 data-*。
          // 限深遍历每个“作品管理”按钮及其祖先的 React 数据，直接读取真实编号。
          const seenObjects = new WeakSet();
          const visitReact = (value, depth = 0) => {
            if (!value || typeof value !== "object" || depth > 10 || seenObjects.has(value)) return;
            seenObjects.add(value);
            const name = value.creationName || value.workName || value.title || value.name || "";
            if (value.creationId || value.projectId || (value.id && (value.creationName || value.wordCount || value.chapterCount)))
              add(value.creationId || value.projectId || value.id, name);
            let entries = [];
            try { entries = Object.entries(value); } catch (_) { return; }
            for (const [key, child] of entries) {
              if (depth < 3 || /props|memoized|return|child|sibling|state|data|record|creation|project/i.test(key))
                visitReact(child, depth + 1);
            }
          };
          [...document.querySelectorAll("button")]
            .filter((button) => String(button.innerText || button.textContent || "").replace(/\s+/g, "") === "作品管理")
            .forEach((button) => {
              let node = button;
              for (let level = 0; node && level < 6; level += 1, node = node.parentElement) {
                for (const key of Object.getOwnPropertyNames(node)) {
                  if (/^__react(?:Props|Fiber|InternalInstance)/i.test(key)) visitReact(node[key]);
                }
              }
            });
        };
        for (let round = 0; round < 12; round += 1) {
          scanDom(); window.scrollTo(0, document.documentElement.scrollHeight); await new Promise((resolve) => setTimeout(resolve, 350));
        }
        scanDom();
        const endpoints = [
          "/api/creation/queryByPage?pageNum=1&pageSize=1000", "/api/creation/getAll", "/api/creation/list?pageNum=1&pageSize=1000"
        ];
        const visit = (value, depth = 0) => {
          if (!value || depth > 7) return;
          if (Array.isArray(value)) { value.forEach((item) => visit(item, depth + 1)); return; }
          if (typeof value !== "object") return;
          const name = value.creationName || value.workName || value.title || value.name || "";
          if (name && (value.creationId || value.projectId || (value.id && ("wordCount" in value || "chapterCount" in value || "creationName" in value))))
            add(value.creationId || value.projectId || value.id, name);
          Object.values(value).forEach((item) => visit(item, depth + 1));
        };
        for (const endpoint of endpoints) {
          try { const response = await fetch(endpoint, { credentials: "include" }); if (response.ok) visit(await response.json()); } catch (_) { }
        }
        return [...found].map(([id, name]) => ({ id, name: name.split("\n")[0] || "" }));
      }
    });
    const projects = Array.isArray(results[0]?.result) ? [...results[0].result] : [];
    const seen = new Set(projects.map((item) => String(item?.id || "")));
    // 831 作品卡的“作品管理”是 React 按钮，不一定存在 href。逐个触发按钮并读取
    // 实际跳转地址，得到权威项目编号；这比猜接口或 React 私有字段稳定。
    const cardInfo = await executeScriptCompat({
      target: { tabId: tab.id },
      func: () => [...document.querySelectorAll("button")]
        .filter((button) => String(button.innerText || button.textContent || "").replace(/\s+/g, "") === "作品管理")
        .map((button) => ({ name: String(button.closest("[class*=card]")?.innerText || "").split("\n")[0].trim() }))
    });
    const cardCount = Array.isArray(cardInfo[0]?.result) ? cardInfo[0].result.length : 0;
    for (let index = 0; index < cardCount; index += 1) {
      await updateTabCompat(tab.id, { url: "https://w2.831xz.com/works", active: false });
      await waitForTab(tab.id, 30000); await sleep(900);
      const clicked = await executeScriptCompat({
        target: { tabId: tab.id },
        args: [index],
        func: (targetIndex) => {
          const buttons = [...document.querySelectorAll("button")]
            .filter((button) => String(button.innerText || button.textContent || "").replace(/\s+/g, "") === "作品管理");
          const button = buttons[targetIndex];
          if (!button) return { clicked: false, name: "" };
          const card = button.closest("[class*=card]") || button.parentElement?.parentElement;
          const lines = String(card?.innerText || "").split("\n").map((line) => line.trim()).filter(Boolean);
          button.click(); return { clicked: true, name: lines.find((line) => !/^\d+\s*字$|^创建于/.test(line) && line !== "新建章节" && line !== "作品管理") || "" };
        }
      });
      const name = String(clicked[0]?.result?.name || "");
      let destination = "";
      for (let poll = 0; poll < 24; poll += 1) {
        await sleep(250);
        try { destination = String((await getTabCompat(tab.id))?.url || ""); } catch (_) { }
        if (/\/(?:video-generation|section)(?:\/|\?)/i.test(destination)) break;
      }
      const match = destination.match(/\/video-generation\/(\d+)|\/section(?:\/)?\?(?:[^#]*&)?id=(\d+)/i);
      const id = String(match?.[1] || match?.[2] || "");
      if (id && !seen.has(id)) { seen.add(id); projects.push({ id, name }); }
    }
    return { projects };
  } finally { if (tab?.id) await removeTabCompat(tab.id); }
}

function chapterHasActivityOn(chapter, dateKey) {
  const values = [chapter?.updatedAt, chapter?.updateTime, chapter?.createdAt, chapter?.createTime, chapter?.text, chapter?.status];
  return values.some((value) => String(value || "").replace(/\//g, "-").includes(dateKey));
}

async function scheduledProjectCostScan({ projectId, forceRescan = true, slotKey = "", onlyIfActiveToday = false, activityDate = "" }) {
  const id = String(projectId || "").trim();
  if (!/^\d+$/.test(id)) throw new Error("定时测算项目编号无效");
  let source;
  try {
    const sourceUrl = `https://w2.831xz.com/video-generation/${id}/clip-manage`;
    source = await createTabCompat({ url: sourceUrl, active: false });
    await waitForTab(source.id, 45000);
    let listed = null;
    for (let attempt = 0; attempt < 20; attempt += 1) {
      listed = await sendTabMessageCompat(source.id, { type: "SCAN_CHAPTERS" }, 15000);
      if (listed?.ok && Array.isArray(listed.chapters)) break;
      await sleep(700);
    }
    const episodes = Array.isArray(listed?.chapters) ? listed.chapters : [];
    if (!episodes.length) throw new Error(listed?.error || "项目没有读取到章节");
    const dateKey = /^\d{4}-\d{2}-\d{2}$/.test(String(activityDate || ""))
      ? String(activityDate) : new Date().toLocaleDateString("sv-SE");
    if (onlyIfActiveToday && !episodes.some((chapter) => chapterHasActivityOn(chapter, dateKey)))
      return { projectId: id, chapterCount: episodes.length, skipped: true, skipReason: `${dateKey} 没有制作数据` };
    const result = await scanProjectHistoricalCosts({
      episodes, projectId: id, forceRescan: Boolean(forceRescan), sourceTabId: source.id,
      sourceUrl, operationId: `scheduled-${slotKey}-${id}`, returnEpisode: "", rangeKey: ""
    });
    await sleep(3500);
    return { projectId: id, chapterCount: episodes.length, chapters: result.chapters || [] };
  } finally { if (source?.id) await removeTabCompat(source.id); }
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type === "KEEP_EPISODE_DOWNLOAD_ALIVE") {
    // MV3 后台会在空闲时回收；面板用短消息心跳维持正在运行的批次。
    // 每次都同步响应，绝不重新引入长时间悬挂的异步消息通道。
    sendResponse({ ok: true, running: runningEpisodeDownloads.has(String(message.sessionId || "")) });
    return false;
  }
  if (message?.type === "EPISODE_TRANSFER_PROGRESS") {
    if (runningEpisodeDownloads.has(message.sessionId) && !cancelledEpisodeSessions.has(message.sessionId))
      episodeTransferActivity.set(message.sessionId, Date.now());
    sendResponse({ ok: true }); return false;
  }
  if (message?.type === "CANCEL_DOWNLOAD") {
    cancelRequested = true;
    for (const id of runningEpisodeDownloads.keys()) cancelledEpisodeSessions.add(id);
    if (message.sessionId) cancelledEpisodeSessions.add(message.sessionId);
    sendResponse({ ok: true });
    return false;
  }
  if (message?.type === "EPISODE_PAGE_SCAN_PROGRESS") {
    episodePageBatches.get(message.batchId)?.onProgress?.(message);
    sendResponse({ ok: true }); return false;
  }
  if (message?.type === "EPISODE_PAGE_RESULT") {
    const batch = episodePageBatches.get(message.batchId);
    if (batch && Number.isInteger(Number(message.index))) {
      const index = Number(message.index);
      if (!batch.results.has(index)) {
        batch.results.set(index, message);
        const task = Promise.resolve(batch.onResult?.(message)).catch((error) => {
          message.processingError = error?.message || String(error);
        });
        batch.tasks.push(task);
        chrome.runtime.sendMessage({
          type: "BATCH_PROGRESS",
          text: `已识别章节页面：${batch.results.size}/${batch.expected}`,
          current: batch.results.size,
          total: batch.expected * 2
        }).catch(() => {});
      }
      if (batch.results.size >= batch.expected) {
        // 页面识别齐全后立刻放行下一组；视频写盘继续在后台执行。
        batch.resolve([...batch.results.values()]);
      }
    }
    sendResponse({ ok: true });
    return false;
  }
  if (message?.type === "EPISODE_PAGE_VIDEO") {
    const batch = episodePageBatches.get(message.batchId);
    if (!batch?.onVideo || cancelRequested) {
      sendResponse({ ok: false, error: "下载批次已结束或取消，请重新扫描" });
      return false;
    }
    Promise.resolve(batch.onVideo(message)).then(sendResponse, (error) =>
      sendResponse({ ok: false, error: error?.message || String(error) }));
    return true;
  }
  if (message?.type === "START_EPISODE_DOWNLOAD") {
    cancelRequested = false;
    const sessionId = startEpisodeDownloadDetached(message, downloadEpisodesLogic);
    // 批量任务可能持续数十分钟，不能让一次 sendMessage 的响应通道一直悬挂。
    // 立即确认接收，最终结果写入 storage，由下载面板轮询恢复。
    sendResponse({ ok: true, accepted: true, sessionId });
    return false;
  }
  if (message?.type === "START_EPISODE_DOWNLOAD_V2") {
    cancelRequested = false;
    const sessionId = startEpisodeDownloadDetached(message, downloadEpisodesWithChapterApi);
    sendResponse({ ok: true, accepted: true, sessionId });
    return false;
  }
});

async function scanProjectHistoricalCosts({ episodes, projectId, forceRescan = false, sourceTabId = 0, sourceUrl = "", operationId = "", returnEpisode = "", rangeKey = "" }) {
  const scanOperationId = String(operationId || crypto.randomUUID());
  const source = canonical831Url(sourceUrl);
  const returnUrl = source && /^\/video-generation\/\d+\/clip-manage\/?$/i.test(source.pathname)
    ? source.href
    : `https://w2.831xz.com/video-generation/${projectId}/clip-manage`;
  const pendingRoot = await storageGetCompat(COST_SCAN_PENDING_RESULTS_KEY);
  pendingRoot[String(projectId)] ||= {};
  const pending = pendingRoot[String(projectId)][scanOperationId] || {
    operationId: scanOperationId, projectId: String(projectId || ""), sourceUrl: returnUrl,
    returnEpisode: String(returnEpisode || ""), rangeKey: String(rangeKey || ""),
    chapters: {}, startedAt: new Date().toISOString(), complete: false,
  };
  const savePending = async () => {
    pending.updatedAt = new Date().toISOString();
    pendingRoot[String(projectId)][scanOperationId] = pending;
    await storageSetCompat({ [COST_SCAN_PENDING_RESULTS_KEY]: pendingRoot });
  };
  await savePending();
  const allJobs = (Array.isArray(episodes) ? episodes : []).map((chapter, index) => {
    const chapterId = String(chapter?.id || getStoryboardId(chapter?.storyboardUrl) || "").trim();
    const title = cleanName(chapter?.title || chapter?.name || `第${index + 1}章`);
    const storyboardUrl = chapterStoryboardUrl(chapter?.storyboardUrl, projectId, chapterId, title);
    return { index, chapterId, title, storyboardUrl, valid: Boolean(chapterId && storyboardUrl) };
  });
  const checkpointRoot = await storageGetCompat(COST_SCAN_CHECKPOINT_KEY);
  const checkpoint = checkpointRoot[String(projectId)] || { chapters: {} };
  checkpoint.chapters ||= {};
  if (forceRescan) {
    // 新一轮区间识别先清掉本区间旧断点；本轮每成功一章马上重新写入。
    // 若中断，下一次以 forceRescan=false 进入时只跳过本轮已成功的章节。
    allJobs.forEach((job) => { if (job.chapterId) delete checkpoint.chapters[job.chapterId]; });
    checkpointRoot[String(projectId)] = checkpoint;
    await storageSetCompat({ [COST_SCAN_CHECKPOINT_KEY]: checkpointRoot });
  }
  const chapters = new Array(allJobs.length);
  allJobs.forEach((job) => {
    if (!job.valid) chapters[job.index] = { chapterId: job.chapterId, chapterName: job.title, videos: [], error: "章节缺少有效分镜地址，未扫描" };
    const saved = checkpoint.chapters[job.chapterId];
    if (!forceRescan && job.valid && saved?.ok && saved?.chapterName === job.title && Array.isArray(saved?.videos)) chapters[job.index] = saved;
  });
  const jobs = allJobs.filter((job) => job.valid && !chapters[job.index]);
  // 每章互相独立，最多同时开 3 个扫描页。旧版完全串行，单章 55 秒超时
  // 会把几十/几百章拖成整天；并发也限制在较小范围，避免 831 页面抢资源。
  const concurrency = Math.min(3, Math.max(1, jobs.length));
  let nextJob = 0;
  let completedCount = allJobs.length - jobs.length;
  let persistChain = Promise.resolve();
  let streamChain = Promise.resolve();
  const enqueue = (chainRef, task) => {
    const next = chainRef.then(task, task);
    return next.catch(() => {});
  };
  const processJob = async (job) => {
    if (cancelRequested) throw new Error("用户取消了历史费用扫描");
    const batchId = crypto.randomUUID();
    let scanTabId = 0;
    chrome.runtime.sendMessage({ type: "COST_SCAN_PROGRESS", current: completedCount, total: allJobs.length, text: `正在统计 ${job.title}（${completedCount + 1}/${allJobs.length}）…` }).catch(() => {});
    const resultPromise = new Promise((resolve) => {
      const timer = setTimeout(() => {
        costScanPageBatches.delete(batchId);
        resolve({ chapterId: job.chapterId, chapterName: job.title, videos: [], error: "章节统计超时" });
      }, 55000);
      costScanPageBatches.set(batchId, { resolve, timer, tabId: 0, sourceTabId, sourceUrl: returnUrl });
    });
    const url = new URL(job.storyboardUrl);
    url.searchParams.set("huahuaCostScanBatch", batchId);
    url.searchParams.set("huahuaInitialProjectScan", "1");
    url.searchParams.set("huahuaCostScanIndex", String(job.index));
    url.searchParams.set("huahuaChapterId", job.chapterId);
    url.searchParams.set("huahuaChapterName", job.title);
    url.searchParams.set("huahuaCostReturnUrl", returnUrl);
    await new Promise((resolve) => {
      try { chrome.tabs.create({ url: url.href, active: false }, (tab) => {
        scanTabId = Number(tab?.id) || 0;
        const batch = costScanPageBatches.get(batchId); if (batch) batch.tabId = scanTabId;
        void chrome.runtime.lastError; resolve();
      }); } catch { resolve(); }
    });
    const result = await resultPromise;
    chapters[job.index] = result;
    completedCount += 1;
    persistChain = persistChain.then(async () => {
      pending.chapters[job.chapterId || `index-${job.index}`] = result;
      await savePending();
      if (!result?.error) {
        checkpoint.chapters[job.chapterId] = { ...result, ok: true, savedAt: new Date().toISOString() };
        checkpointRoot[String(projectId)] = checkpoint;
        await storageSetCompat({ [COST_SCAN_CHECKPOINT_KEY]: checkpointRoot });
      }
    });
    await persistChain;
    if (!result?.error) {
      // 账本页面只能串行接收结果，避免多个章节同时 merge/persist 导致分钟数丢失。
      streamChain = streamChain.then(async () => {
        const streamed = await sendTabMessageCompat(sourceTabId, {
          type: "COST_SCAN_CHAPTER_DONE", operationId: String(operationId || ""),
          projectId: String(projectId || ""), chapter: result,
          current: completedCount, total: allJobs.length,
        });
        result.streamed = streamed?.ok === true;
      });
      await streamChain;
    }
    // 扫描结果已经回传并持久化，及时回收工作页；旧版会不断累积隐藏标签页。
    if (scanTabId && Number(scanTabId) !== Number(sourceTabId)) {
      try { chrome.tabs.remove(scanTabId, () => void chrome.runtime.lastError); } catch (_) { }
    }
    await sleep(120);
  };
  const worker = async () => {
    while (true) {
      const index = nextJob++;
      if (index >= jobs.length) return;
      await processJob(jobs[index]);
    }
  };
  await Promise.all(Array.from({ length: concurrency }, () => worker()));
  const failed = chapters.filter((item) => item?.error).length;
  // 内置 WebView2 可能把 tabs.create 退化成“在原标签中导航”。此时原来的
  // cost-tracker 已经不存在，必须先把完整结果落到 storage，再把同一标签导航回去；
  // 新片段管理页加载后会自动领取并写入共享账本。
  pending.results = chapters.filter(Boolean);
  pending.complete = true;
  pending.failed = failed;
  pending.finishedAt = new Date().toISOString();
  await savePending();
  let returnTabId = Number(sourceTabId) || 0;
  if (!returnTabId) {
    try {
      const tabs = await queryTabsCompat({});
      returnTabId = Number(tabs.find((tab) => new RegExp(`/video-generation/${projectId}/clip-manage`, "i").test(String(tab?.url || "")))?.id) || 0;
    } catch (_) { }
  }
  if (returnTabId) {
    try {
      let returnTab = null;
      try { returnTab = await getTabCompat(returnTabId); } catch (_) { }
      const isStillClipManage = new RegExp(`/video-generation/${projectId}/clip-manage`, "i").test(String(returnTab?.url || ""));
      chrome.tabs.update(returnTabId, isStillClipManage ? { active: true } : { url: returnUrl, active: true }, () => void chrome.runtime.lastError);
    } catch (_) { }
  }
  chrome.runtime.sendMessage({ type: "COST_SCAN_PROGRESS", current: allJobs.length, total: allJobs.length, text: failed ? `扫描完成：${allJobs.length - failed}章成功，${failed}章待重试；下次从断点继续。` : `费用统计完成，共 ${allJobs.length} 章。` }).catch(() => {});
  return { chapters };
}

// 新版章节下载：直接进入章节分镜地址，由独立下载器的扫描逻辑从接口和页面双重提取视频。
// 这避免了旧版依赖“进入分镜”按钮、只能读取可见章节的问题。
async function downloadEpisodesWithChapterApi({ episodes, sessionId, sourceTabId, sourceUrl, nativeWorkers = false }) {
  // WebView2 的 tabs.create 回调可能没有 tab.id；本流程依靠章节页携带 batchId
  // 主动回传结果，不需要宿主页或新页面编号。
  const jobs = await Promise.all((episodes || []).map(async (chapter, index) => {
    const title = cleanName(chapter?.title || chapter?.name || `第${index + 1}章`);
    const chapterId = String(chapter?.id || getStoryboardId(chapter?.storyboardUrl) || "").trim();
    const projectId = String(chapter?.projectId || "").trim();
    const chapterInfo = { id: chapterId, name: title };
    // 分镜地址由扫描阶段直接传入；不再通过 tabs.get 读取页面，避免内置浏览器的标签页编号错误。
    const storyboardUrl = chapterStoryboardUrl(chapter?.storyboardUrl, projectId, chapterId, title);
    return { index, title, chapterInfo, storyboardUrl, tabId: 0 };
  }));
  const totalProgress = Math.max(1, jobs.length * 3);
  let progress = 0;
  const report = (text) => chrome.runtime.sendMessage({
    type: "BATCH_PROGRESS", text, current: progress, total: totalProgress
  }).catch(() => {});

  // 10个独立扫描页面滚动补位，视频逐个回传。
  const validJobs = jobs.filter((job) => {
    if (job.chapterInfo.id && job.storyboardUrl) return true;
    job.error = "章节缺少有效编号或分镜地址，请重新扫描。";
    return false;
  });
  const summary = jobs.map((job) => ({ title: job.title, complete: false, success: 0, plannedFiles: 0, failedFiles: 0, expectedShots: 0, completedShots: 0, expectedVideos: 0, completedVideos: 0, emptyShots: "", failedShots: "", failedMaterials: "", skipped: false, skipReason: "", error: job.error || "" }));
  const progressKey = `huahua831EpisodeProgressV1:${sessionId}`;
  let progressWrite = Promise.resolve();
  let lastProgressWrite = 0;
  let progressWriting = false;
  let progressDirty = false;
  const publishProgress = (force = false) => {
    if (!force && Date.now() - lastProgressWrite < 350) return progressWrite;
    lastProgressWrite = Date.now();
    progressDirty = true;
    if (progressWriting) return progressWrite;
    progressWriting = true;
    progressWrite = (async () => {
      try {
        while (progressDirty) {
          progressDirty = false;
          const snapshot = JSON.parse(JSON.stringify(summary));
          await new Promise(resolve => chrome.storage.local.set({ [progressKey]: snapshot }, resolve));
        }
      } finally { progressWriting = false; }
    })();
    return progressWrite;
  };
  publishProgress(true);
  const downloadTasks = [];
  // 内置浏览器的章节接口与媒体共用 w2 连接，给扫描和续传留出并发余量。
  const transferTails = Array.from({ length: nativeWorkers ? 4 : 10 }, () => Promise.resolve());
  let transferCursor = 0;
  const enqueueTransfer = (item) => {
    const slot = transferCursor++ % transferTails.length;
    const task = transferTails[slot].then(async () => {
      if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) return { ok: false, error: "用户取消了任务" };
      const written = await waitForEpisodeMessage(chrome.runtime.sendMessage({ type: "STREAM_831_ITEMS", items: [item], sessionId }), 5 * 60 * 1000, sessionId);
      return { ok: written?.ok === true && Number(written.completed) === 1 && !(written.failures?.length), error: written?.error || written?.failures?.map(f => `${f.filename || item.filename}: ${f.reason || f.error || "保存失败"}`).join("；") };
    }).catch(error => ({ ok: false, error: error?.message || String(error) }));
    transferTails[slot] = task;
    return task;
  };
  const buildStreamItem = (job, video) => {
    const chapterFolder = cleanName(job.title);
    const shotNumber = Number(video.sceneOrder || video.sceneIndex);
    const originalVideoIndex = Number(video.sceneVideoIndex || video.itemOrder);
    if (!video.videoUrl || !Number.isInteger(shotNumber) || shotNumber <= 0
      || !Number.isInteger(originalVideoIndex) || originalVideoIndex <= 0) throw new Error("原视频缺少明确分镜和素材序号");
    return { url: video.videoUrl, category: "剧集下载", group: chapterFolder,
      filename: `${chapterFolder}-#${shotNumber}-${originalVideoIndex}`,
      businessKey: `${chapterFolder}|${shotNumber}|${originalVideoIndex}`, chapterKey: chapterFolder,
      shotNumber, originalVideoIndex, overwrite: true,
      forcedExtension: String(video.videoUrl).match(/\.(mp4|webm|mov|m4v|flv)(?:[?#]|$)/i)?.[1]?.toLowerCase() || "mp4" };
  };
  const streamVideo = async (message, groupJobs) => {
    const job = groupJobs.find((entry) => entry.index === Number(message.index));
    if (!job) throw new Error("视频不属于当前扫描章节");
    if (!job.streamAccepting) throw new Error("章节扫描已结束");
    const item = buildStreamItem(job, message.video || {});
    // 地址先持久化再确认；慢磁盘/慢网络不会占用扫描页面。
    if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) throw new Error("用户取消了任务");
    if (!job.streamAccepting) throw new Error("章节扫描已结束");
    const previous = job.streamWrites.get(item.businessKey);
    if (previous) {
      if (previous.url !== item.url) throw new Error("同一素材的地址发生变化，请等待本章核验后补扫");
      return { ok: true, queued: true };
    }
    const queueKey = `huahua831QueuedVideoV1:${sessionId}:${job.index}:${item.shotNumber}:${item.originalVideoIndex}`;
    await new Promise((resolve, reject) => chrome.storage.local.set({ [queueKey]: item }, () => {
      const error = chrome.runtime.lastError;
      if (error) reject(new Error(error.message || "下载队列保存失败")); else resolve();
    }));
    const task = enqueueTransfer(item);
    job.streamTails.push(task);
    job.streamWrites.set(item.businessKey, { url: item.url, task });
    job.streamPending.add(task);
    const reportStream = () => { const row = summary[job.index];
      row.plannedFiles = job.streamWrites.size; row.success = job.streamSaved; publishProgress();
      return report(`${job.title} 边扫边下载：已识别 ${job.streamWrites.size} 个，已保存 ${job.streamSaved} 个，继续扫描…`); };
    reportStream();
    task.then((result) => {
      job.streamPending.delete(task);
      if (result.ok) {
        job.streamSaved++;
        chrome.storage.local.remove(queueKey, () => { void chrome.runtime.lastError; });
      }
      if (!result.ok) summary[job.index].error = result.error || "原视频保存失败";
      reportStream();
    });
    return { ok: true, queued: true };
  };
  const downloadChapterResult = async (result) => {
    if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) throw new Error("用户取消了任务");
    const job = jobs[Number(result.index)];
    const item = summary[Number(result.index)];
    if (!job || !item) return;
    job.streamAccepting = false;
    Object.assign(item, { scanDone: true, scanning: false, expectedShots: Number(result.expectedShots) || 0,
      completedShots: Number(result.completedShots) || 0, expectedVideos: Number(result.expectedVideos) || 0 });
    publishProgress(true);
    await Promise.all(job.streamTails || []);
    if (cancelledEpisodeSessions.has(sessionId)) return;
    // 补扫结果必须完整替换上一轮状态，不能让“上一轮超时”的错误残留，
    // 也不能把上一轮的成功数误当作本轮已完成。
    item.error = result.error || "";
    item.complete = false;
    item.success = job.streamSaved || 0;
    item.plannedFiles = job.streamWrites?.size || 0;
    item.failedFiles = 0;
    item.expectedShots = Number(result.expectedShots) || 0;
    item.completedShots = Number(result.completedShots) || 0;
    item.expectedVideos = Number(result.expectedVideos) || 0;
    item.completedVideos = Number(result.completedVideos) || 0;
    const emptyShots = Array.isArray(result.emptyShots) ? result.emptyShots.map(Number).filter(Boolean) : [];
    item.emptyShots = emptyShots.join(", ");
    item.failedShots = Array.isArray(result.failedShots) ? result.failedShots.join(", ") : "";
    item.failedMaterials = Array.isArray(result.failedMaterials) ? result.failedMaterials.join(", ") : "";
    item.unavailableMaterials = Array.isArray(result.unavailableMaterials) ? result.unavailableMaterials.join(", ") : "";
    if (result.error) item.error = result.error;

    const videos = Array.isArray(result.videos)
      ? result.videos.filter((video) => video?.videoUrl)
      : [];
    if (!videos.length) {
      item.plannedFiles = job.streamWrites?.size || 0;
      item.success = job.streamSaved || 0;
      item.complete = result.complete === true
        && item.plannedFiles === 0
        && item.expectedShots > 0
        && item.completedShots >= item.expectedShots
        && item.expectedVideos === 0
        && emptyShots.length >= item.expectedShots
        && !item.failedShots
        && !item.failedMaterials;
      item.skipped = false;
      if (!item.complete && !item.error) item.error = "未读取到右侧“视频素材区”的原视频，且未能确认分镜为空";
      return;
    }

    const items = [];
    videos.forEach((video, videoIndex) => {
      const chapterFolder = cleanName(job.title);
      const shotNumber = Number(video.sceneOrder || video.sceneIndex) || videoIndex + 1;
      const originalVideoIndex = Number(video.sceneVideoIndex || video.itemOrder) || 1;
      items.push({
        url: video.videoUrl,
        category: "剧集下载",
        group: chapterFolder,
        filename: `${chapterFolder}-#${shotNumber}-${originalVideoIndex}`,
        businessKey: `${chapterFolder}|${shotNumber}|${originalVideoIndex}`,
        chapterKey: chapterFolder,
        shotNumber,
        originalVideoIndex,
        forcedExtension: String(video.videoUrl).match(/\.(mp4|webm|mov|m4v|flv)(?:[?#]|$)/i)?.[1]?.toLowerCase() || "mp4",
        overwrite: true,
      });
    });
    item.plannedFiles = items.length;
    if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) throw new Error("用户取消了任务");
    const remainingItems = [];
    let streamedSuccess = 0;
    for (const file of items) {
      const streamed = job.streamWrites?.get(file.businessKey);
      if (streamed && streamed.url === file.url && (await streamed.task).ok) streamedSuccess++;
      else remainingItems.push(file);
    }
    chrome.runtime.sendMessage({ type: "BATCH_PROGRESS", text: `${job.title} 扫描完成：${streamedSuccess}/${items.length} 个已边扫边下载，正在核验剩余文件…` }).catch(() => {});
    const recovered = await Promise.all(remainingItems.map(file => enqueueTransfer(file)));
    if (cancelledEpisodeSessions.has(sessionId)) return;
    const writeResult = { ok: true, completed: recovered.filter(value => value.ok).length,
      failures: recovered.filter(value => !value.ok) };
    if (!writeResult?.ok) throw new Error(writeResult?.error || "保存失败");
    item.success = streamedSuccess + (Number(writeResult.completed) || 0);
    item.completedVideos = item.success;
    item.failedFiles = Array.isArray(writeResult.failures) ? writeResult.failures.length : 0;
    item.complete = result.complete === true
      && item.expectedShots > 0
      && item.completedShots >= item.expectedShots
      && item.success >= item.expectedVideos
      && item.failedFiles === 0
      && !item.failedShots
      && !item.failedMaterials;
    if (item.success < items.length && !item.error) item.error = recovered.filter(value => !value.ok).map(value => value.error || "保存失败").join("；") || "部分视频保存失败，请查看下载报告。";
    if (item.complete) {
      const keys = items.map(file => `huahua831QueuedVideoV1:${sessionId}:${job.index}:${file.shotNumber}:${file.originalVideoIndex}`);
      chrome.storage.local.remove(keys, () => { void chrome.runtime.lastError; });
    }
  };
  const processChapterResult = (result) => {
    if (cancelledEpisodeSessions.has(sessionId)) return Promise.resolve();
    const task = downloadChapterResult(result).catch((error) => {
      const item = summary[Number(result.index)];
      const message = error?.message || String(error);
      result.processingError = message;
      if (item) item.error = item.error || message;
      chrome.runtime.sendMessage({
        type: "BATCH_PROGRESS",
        text: `${result.chapterName || "章节"} 下载遇到卡顿：${message}；已继续后续任务。`
      }).catch(() => {});
    });
    task.finally(() => publishProgress(true));
    downloadTasks.push(task);
    return task;
  };
  const runPageGroups = async (targetJobs, groupSize, passLabel) => {
    const taskStart = downloadTasks.length;
    const groups = [];
    for (let offset = 0; offset < targetJobs.length; offset += groupSize) {
      groups.push(targetJobs.slice(offset, offset + groupSize));
    }
    let nextGroup = 0;
    const worker = async () => { while (nextGroup < groups.length) {
      const groupIndex = nextGroup++;
      if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) throw new Error("用户取消了任务");
      const groupJobs = groups[groupIndex];
      groupJobs.forEach((job) => {
        job.streamWrites = new Map(); job.streamPending = new Set();
        job.streamSaved = 0;
        Object.assign(summary[job.index], { scanning: true, scanDone: false, complete: false,
          success: 0, plannedFiles: 0, completedShots: 0, error: "" });
        publishProgress(true);
        job.streamAccepting = true;
        job.streamTails = []; job.streamNext = 0;
      });
      const batchId = crypto.randomUUID();
      const pageResultsPromise = new Promise((resolve) => {
        let cancelTimer;
        let lastScanProgress = Date.now();
        let bestScanned = -1;
        const startedAt = lastScanProgress;
        const checkCancel = () => {
          const batch = episodePageBatches.get(batchId);
          if (!batch) return;
          if ((cancelRequested || cancelledEpisodeSessions.has(sessionId)) || Date.now() - lastScanProgress >= 5 * 60 * 1000 ||
              (nativeWorkers && bestScanned < 0 && Date.now() - startedAt >= 75 * 1000)) {
            groupJobs.forEach(job => { job.streamAccepting = false; }); batch.resolve([...batch.results.values()]);
          }
          else cancelTimer = setTimeout(checkCancel, 500);
        };
        cancelTimer = setTimeout(checkCancel, 500);
        let timer = setTimeout(() => {
          const batch = episodePageBatches.get(batchId);
          episodePageBatches.delete(batchId);
          clearTimeout(cancelTimer);
          if (!batch) return resolve([]);
          groupJobs.forEach((job) => { job.streamAccepting = false; });
          resolve([...batch.results.values()]);
        }, 5 * 60 * 1000);
        episodePageBatches.set(batchId, {
          expected: groupJobs.length,
          results: new Map(),
          tasks: [],
          onResult: processChapterResult,
          onProgress: message => { const row = summary[Number(message.index)]; if (!row) return;
            const completed = Number(message.completedShots ?? message.completed);
            const total = Number(message.totalShots ?? message.total);
            if (Number.isFinite(completed) && completed > bestScanned) {
              bestScanned = completed; lastScanProgress = Date.now();
              clearTimeout(timer); // checkCancel now enforces inactivity, not total duration.
            }
            if (Number.isFinite(total)) row.expectedShots = Math.max(0, total);
            if (Number.isFinite(completed)) row.completedShots = Math.max(0, completed);
            publishProgress(true); },
          onVideo: (message) => streamVideo(message, groupJobs),
          resolve: (results) => {
            clearTimeout(timer);
            clearTimeout(cancelTimer);
            episodePageBatches.delete(batchId);
            resolve(results);
          }
        });
      });

      report(`${passLabel}：正在打开第 ${groupIndex + 1}/${groups.length} 组，共 ${groupJobs.length} 个章节…`);
      for (const job of groupJobs) {
        const url = new URL(job.storyboardUrl);
        url.searchParams.set("huahuaDownloadBatch", batchId);
        url.searchParams.set("huahuaDownloadIndex", String(job.index));
        url.searchParams.set("huahuaChapterId", job.chapterInfo.id);
        url.searchParams.set("huahuaChapterName", job.title);
        job.workerUrl = url.href;
        if (nativeWorkers) {
          const opened = await chrome.runtime.sendMessage({ type: "OPEN_831_EPISODE_WORKER", url: url.href, sessionId }).catch(error => ({ error: error.message }));
          if (!opened?.ok) {
            const failed = { index: job.index, chapterName: job.title, videos: [], error: opened?.error || "后台扫描页创建失败" };
            processChapterResult(failed);
            episodePageBatches.get(batchId)?.resolve([failed]);
          }
        } else await new Promise((resolve) => {
          try {
            chrome.tabs.create({ url: url.href, active: false }, () => {
              void chrome.runtime.lastError;
              resolve();
            });
          } catch { resolve(); }
        });
        await sleep(180);
      }

      report(`${passLabel}：第 ${groupIndex + 1}/${groups.length} 组正在识别，已识别章节同步写盘…`);
      const pageResults = await pageResultsPromise;
      if (nativeWorkers) for (const job of groupJobs) {
        await chrome.runtime.sendMessage({ type: "CLOSE_831_EPISODE_WORKER", url: job.workerUrl, sessionId }).catch(() => {});
      }
      // 仅等待页面结果，扫描槽立即补位；文件核验留在独立下载任务中。
      const resultByIndex = new Map(pageResults.map((result) => [Number(result.index), result]));
      groupJobs.forEach((job) => {
        if (resultByIndex.has(job.index)) return;
        summary[job.index].complete = false;
        summary[job.index].error ||= "章节分镜页长时间未响应，请确认已登录 w2.831xz.com 且当前账号能打开这一章。";
      });
    } };
    const scanOutcomes = await Promise.allSettled(Array.from({ length: Math.min(10, groups.length) }, worker));
    await Promise.allSettled(downloadTasks.slice(taskStart));
    await Promise.all(transferTails);
    await publishProgress(true);
    if ((cancelRequested || cancelledEpisodeSessions.has(sessionId))) throw new Error("用户取消了任务，已保存的内容保留");
    const scanError = scanOutcomes.find(value => value.status === 'rejected');
    if (scanError) throw scanError.reason;
    targetJobs.forEach(job => { job.streamWrites.clear(); job.streamPending.clear(); job.streamTails = []; });
  };

  // 只按扫描完成补位；所有页面扫描发出后才汇总等待独立下载队列。
  await runPageGroups(validJobs, 1, "十章滚动扫描");
  for (let retryPass = 1; retryPass <= 2; retryPass += 1) {
    const retryJobs = validJobs.filter((job) => isEpisodeDownloadIncomplete(summary[job.index]));
    if (!retryJobs.length) break;
    report(`发现 ${retryJobs.length} 个缺失或不完整章节，正在进行第 ${retryPass}/2 轮定向补扫…`);
    await runPageGroups(retryJobs, 1, `定向补扫 ${retryPass}/2`);
  }
  progress = jobs.length * 3;
  report("全部章节识别完成，后台下载队列已处理完毕。");
  await publishProgress(true);
  return { summary };
}

function sixGroupFirstNumber(...values) {
  for (const value of values) {
    const match = String(value || "").match(/\d+/);
    if (match) return Number.parseInt(match[0], 10);
  }
  return 0;
}

function sixGroupPadNumber(value, size = 2) {
  const num = Number.parseInt(value, 10);
  if (!Number.isFinite(num) || num <= 0) return String(value || "").padStart(size, "0");
  return String(num).padStart(size, "0");
}

function sixGroupVideoExtension(url, fallback = ".mp4") {
  try {
    const pathname = new URL(url).pathname.toLowerCase();
    const match = pathname.match(/\.(mp4|webm|mov|avi|mkv|flv|m4v)(?:$|[?#])/i);
    return match ? `.${match[1].toLowerCase()}` : fallback;
  } catch {
    return fallback;
  }
}

function buildSixGroupVideoSaveParts(video, fallbackIndex) {
  const chapterName = String(video.chapterName || "");
  const clipName = String(video.clipName || video.name || "");
  const combined = `${chapterName} ${clipName}`;
  let episode = sixGroupFirstNumber(
    combined.match(/(?:^|[^\d])E\s*(\d+)/i)?.[1],
    combined.match(/(?:^|[^\d])(\d+)\s*[-_]\s*\d+/)?.[1]
  );
  let scene = sixGroupFirstNumber(
    combined.match(/(?:^|[^\d])S\s*(\d+)/i)?.[1],
    combined.match(/(?:^|[^\d])\d+\s*[-_]\s*(\d+)/)?.[1]
  );
  if (!episode) episode = Number.parseInt(video.episodeOrder || video.chapterOrder || 1, 10) || 1;
  if (!scene) scene = Number.parseInt(video.sceneOrder || video.sceneIndex || 1, 10) || 1;
  const rawOrder = Number.parseInt(video.sceneVideoIndex || video.itemOrder || fallbackIndex, 10);
  const fallback = Number.parseInt(fallbackIndex, 10) || 1;
  const videoOrder = !Number.isFinite(rawOrder) || rawOrder <= 0
    ? fallback
    : (rawOrder >= 100 && rawOrder % 100 === 0 ? rawOrder / 100 : rawOrder);
  const ext = sixGroupVideoExtension(video.videoUrl, ".mp4");
  return {
    episodeFolder: `第${episode}集`,
    sceneFolder: `第${scene}场`,
    fileName: `${sixGroupPadNumber(episode, 2)}-${scene}-${videoOrder}${ext}`,
  };
}

function getStoryboardId(url) {
  const match = String(url || "").match(/\/storyboard\/(\d+)(?:\?|\/|$)/);
  return match?.[1] || "";
}

async function requestChapterVideos(tabId, chapter) {
  let lastError;
  for (let attempt = 0; attempt < 5; attempt += 1) {
    if (cancelRequested) throw new Error("用户取消了任务");
    try {
      const result = await waitForEpisodeMessage(
        chrome.tabs.sendMessage(tabId, { type: "FETCH_CHAPTER_VIDEOS_INTERACTIVE", chapter }),
        180000
      );
      if (result && Array.isArray(result.videos)
        && (result.ok || Number(result.expectedShots) > 0 || result.videos.length > 0)) return result;
      lastError = new Error(result?.error || "章节页面仍在加载视频");
    } catch (error) { lastError = error; }
    await sleep(900);
  }
  throw lastError || new Error("章节视频扫描器未响应");
}

function waitForEpisodeMessage(promise, timeoutMs, sessionId) {
  return new Promise((resolve, reject) => {
    let settled = false;
    const finish = (callback, value) => {
      if (settled) return;
      settled = true;
      clearInterval(cancelTimer);
      clearTimeout(timeoutTimer);
      callback(value);
    };
    const cancelTimer = setInterval(() => {
      if (cancelRequested || (sessionId && cancelledEpisodeSessions.has(sessionId))) finish(reject, new Error("用户取消了任务"));
    }, 150);
    const started = Date.now();
    const limit = Math.max(1000, Number(timeoutMs) || 180000);
    const checkTimeout = () => {
      const latest = sessionId ? Math.max(started, episodeTransferActivity.get(sessionId) || 0) : started;
      const remaining = limit - (Date.now() - latest);
      if (remaining > 0) timeoutTimer = setTimeout(checkTimeout, remaining);
      else finish(reject, new Error("章节扫描或文件保存等待超时，已安全终止本轮"));
    };
    let timeoutTimer = setTimeout(checkTimeout, limit);
    Promise.resolve(promise).then(
      (value) => finish(resolve, value),
      (error) => finish(reject, error)
    );
  });
}

async function buildStoryboardUrl(chapter, sourceTabId) {
  // 保留给旧功能的兼容入口；新版剧集下载不再读取标签页，直接使用扫描阶段提供的完整地址。
  return chapterStoryboardUrl(chapter?.storyboardUrl, String(chapter?.projectId || ""), String(chapter?.id || ""), chapter?.title || "");
}

function isEpisodeDownloadIncomplete(item) {
  return Boolean(
    item?.complete !== true || item?.error || item?.failedShots || item?.failedMaterials || (Number(item?.failedFiles) || 0) > 0 ||
    (Number(item?.expectedShots) || 0) > (Number(item?.completedShots) || 0) ||
    (Number(item?.plannedFiles) || 0) > (Number(item?.success) || 0)
  );
}

async function downloadEpisodesLogic({ episodes, sessionId, sourceTabId, retryPass = 0 }) {
  const summary = [];
  for (let index = 0; index < episodes.length; index += 1) {
    if (cancelRequested) throw new Error("用户取消了任务");
    const ep = episodes[index];
    const chapterTitle = normalizeChapterTitle(ep.title, index + 1);
    chrome.runtime.sendMessage({ type: "BATCH_PROGRESS", text: `正在抓取 ${chapterTitle} 的视频（${index + 1}/${episodes.length}）…` }).catch(() => {});
    
    let cloneTab;
    try {
      // 扫描阶段已经取得每章的完整分镜地址，直接打开它。
      // 不再复制片段管理页并模拟点击“进入分镜”，避免页面滚动位置、虚拟列表和按钮状态导致反复超时。
      const storyboardUrl = await buildStoryboardUrl(ep, sourceTabId);
      if (!storyboardUrl) {
        throw new Error("章节缺少有效分镜地址，请重新扫描章节列表");
      }
      cloneTab = await createTabCompat({ url: storyboardUrl, active: false });
      const targetTabId = cloneTab.id;
      chrome.runtime.sendMessage({
        type: "BATCH_PROGRESS",
        text: `${chapterTitle} 已进入分镜页面，正在等待视频列表…`
      }).catch(() => {});
      
      await waitForTab(targetTabId);
      
      // 页面完成后只等待分镜区域真正出现；已就绪时立即继续，不再固定空等 6 秒。
      let extractReady = false;
      for (let extractWaited = 0; extractWaited < 6000; extractWaited += 200) {
         if (cancelRequested) throw new Error("用户取消了任务");
         const ready = await chrome.scripting.executeScript({
           target: { tabId: targetTabId },
           func: () => Boolean(
             document.querySelector('.shot-card') ||
             Array.from(document.querySelectorAll('div, span')).some((el) => /^#\d+$/.test(el.textContent?.trim() || ''))
           )
         }).catch(() => []);
         if (ready?.[0]?.result) { extractReady = true; break; }
         await sleep(200);
      }
      if (!extractReady) throw new Error("分镜区域加载超时，请检查网络后重试");

       // 使用内容脚本中的唯一识别流程：逐个点击右侧“原视频”卡片并读取中央播放器。
       // 旧的整页日期/video 扫描保留在不可达分支中仅用于历史版本对照，不再参与下载。
       const interactiveScan = await requestChapterVideos(targetTabId, { id: ep?.id || "", name: chapterTitle });
       if (cancelRequested) throw new Error("用户取消了任务");
       const extractedVideos = (Array.isArray(interactiveScan?.videos) ? interactiveScan.videos : []).map((video, videoIndex) => ({
         url: video.videoUrl,
         clipIndex: Number(video.sceneOrder || video.clipIndex) || videoIndex + 1,
         sceneVideoIndex: Number(video.sceneVideoIndex) || 1,
         timeMs: Number(video.timeMs) || 0
       })).filter((video) => video.url);
       const failedShots = Array.isArray(interactiveScan?.failedShots) ? interactiveScan.failedShots : [];
       const failedMaterials = Array.isArray(interactiveScan?.failedMaterials) ? interactiveScan.failedMaterials : [];
       const emptyShots = Array.isArray(interactiveScan?.emptyShots) ? interactiveScan.emptyShots.map(Number).filter(Boolean) : [];
       const expectedShots = Number(interactiveScan?.expectedShots) || 0;
       const completedShots = Number(interactiveScan?.completedShots) || 0;
       const expectedVideos = Math.max(0, Number(interactiveScan?.expectedVideos) || 0);
       const scanComplete = interactiveScan?.complete === true;
       if (false) {
       const results = await chrome.scripting.executeScript({
         target: { tabId: targetTabId },
         func: async () => {
            const extractedVideos = [];
            const failedShots = [];
            const sleep = (ms) => new Promise(resolve => setTimeout(resolve, ms));
            const getShots = () => {
              const direct = Array.from(document.querySelectorAll('.shot-card'));
              if (direct.length) return direct;
              const labels = Array.from(document.querySelectorAll('div, span')).filter(el => /^#\d+$/.test(el.textContent?.trim() || ''));
              return [...new Set(labels.map(l =>
                l.closest('.bg-white, .group, [class*="card"], .rounded, .rounded-lg') || l.parentElement
              ).filter(Boolean))];
            };

            // 底部分镜可能横向懒加载：完整滚动一次，并等待数量连续稳定。
            let lastShotCount = -1;
            let stableShotCount = 0;
            const discoveryStarted = Date.now();
            while (Date.now() - discoveryStarted < 8000 && stableShotCount < 3) {
              const candidates = Array.from(document.querySelectorAll('*')).filter(el =>
                el.scrollWidth > el.clientWidth + 150 &&
                el.clientWidth > 400 &&
                el.getBoundingClientRect().bottom > window.innerHeight * 0.55
              );
              for (const host of candidates) {
                host.scrollLeft = host.scrollWidth;
              }
              await sleep(250);
              const count = getShots().length;
              stableShotCount = count === lastShotCount && count > 0 ? stableShotCount + 1 : 0;
              lastShotCount = count;
            }
            const shots = getShots();
            if (!shots.length) throw new Error('未找到底部带 #序号 的分镜卡片，页面内容可能尚未加载完成');

            const readMaterials = () => {
              const dates = Array.from(document.querySelectorAll('div, span')).filter(el =>
                el.children.length === 0 && /^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}$/.test(el.textContent?.trim() || '')
              );
              const seen = new Set();
              return dates.map(dateEl => {
                const card = dateEl.parentElement;
                const video = card?.querySelector('video[src]');
                const url = video?.currentSrc || video?.src || '';
                const time = dateEl.textContent.trim();
                const identity = `${time}|${url}`;
                if (!url || seen.has(identity)) return null;
                seen.add(identity);
                return { url, time, timeMs: new Date(time.replace(' ', 'T')).getTime() || 0 };
              }).filter(Boolean);
            };

            const signature = () => readMaterials().map(item => `${item.time}|${item.url}`).join('||');
            const processedShotNumbers = new Set();
            let lastAcceptedSignature = '';

            const processShot = async (shot, fallbackNumber) => {
               const numberLabel = Array.from(shot.querySelectorAll('div, span')).find(el => /^#\d+$/.test(el.textContent?.trim() || ''));
               const shotNumber = Number(numberLabel?.textContent?.trim().slice(1)) || fallbackNumber;
               if (processedShotNumbers.has(shotNumber)) return true;

               for (let attempt = 1; attempt <= 3; attempt++) {
                 shot.scrollIntoView({ block: 'center', inline: 'center', behavior: 'auto' });
                 await sleep(150);
                 const clickTarget = shot.querySelector(':scope > div.group') || shot.children[1] || shot;
                 clickTarget.click();

                 let last = '';
                 let stable = 0;
                 const started = Date.now();
                 while (Date.now() - started < 8000) {
                   await sleep(200);
                   const current = signature();
                   stable = current === last && current ? stable + 1 : 0;
                   last = current;
                   // 必须得到不同于上一分镜的稳定素材列表；不能把 #3 的结果再次记到 #4。
                   // 首个分镜允许页面初始状态已经选中，因此只要求列表非空且稳定。
                   const belongsToCurrentShot = !lastAcceptedSignature || current !== lastAcceptedSignature;
                   if (stable >= 3 && current && belongsToCurrentShot) {
                     const materials = readMaterials().sort((a, b) => a.timeMs - b.timeMs);
                     if (materials.length) {
                       for (const material of materials) {
                         extractedVideos.push({
                           url: material.url,
                           clipIndex: shotNumber,
                           timeMs: material.timeMs
                         });
                       }
                       lastAcceptedSignature = current;
                       processedShotNumbers.add(shotNumber);
                       return true;
                     }
                   }
                 }
                 await sleep(350);
               }
               failedShots.push(shotNumber);
               return false;
            };

            for (let i = 0; i < shots.length; i++) {
               await processShot(shots[i], i + 1);
            }

            // 去重，避免重试时同一个视频被重复保存。
            const uniqueVideos = [];
            const seenVideos = new Set();
            for (const video of extractedVideos) {
              const key = `${video.clipIndex}|${video.url}`;
              if (seenVideos.has(key)) continue;
              seenVideos.add(key);
              uniqueVideos.push(video);
            }

            return {
              videos: uniqueVideos,
              failedShots: [...new Set(failedShots)].filter(number => !processedShotNumbers.has(number)),
              expectedShots: shots.length,
              completedShots: processedShotNumbers.size
            };
         }
       });
       
       if (targetTabId !== cloneTab.id) {
          await removeTabCompat(targetTabId);
       }
       
       const injectionResult = results[0]?.result || {};
       const extractedVideos = injectionResult.videos || [];
       const failedShots = injectionResult.failedShots || [];
       const expectedShots = injectionResult.expectedShots || 0;
       const completedShots = injectionResult.completedShots || 0;
       }
       
       if (!extractedVideos.length && !failedShots.length && !scanComplete) {
          throw new Error(interactiveScan?.error || "未能从右侧“视频素材区”的原视频卡片提取到视频");
       }
      
      // Sort and group
      const clipGroups = {};
      extractedVideos.forEach(v => {
          if (!clipGroups[v.clipIndex]) clipGroups[v.clipIndex] = [];
          clipGroups[v.clipIndex].push(v);
      });
      
      const items = [];
      for (const clipIdx in clipGroups) {
          const group = clipGroups[clipIdx];
          // sort by time, oldest first
          group.sort((a, b) => a.timeMs - b.timeMs);
          group.forEach((v, vIdx) => {
              items.push({
                  url: v.url,
                  category: "剧集下载",
                  group: cleanName(ep.title),
                  filename: `${cleanName(ep.title)}-#${clipIdx}-${Number(v.sceneVideoIndex) || vIdx + 1}`,
                  overwrite: true
              });
          });
      }

      if (cancelRequested) throw new Error("用户取消了任务");
      const writeResult = await chrome.runtime.sendMessage({ type: "STREAM_831_ITEMS", items, sessionId });
      if (!writeResult?.ok) throw new Error(writeResult?.error || "保存失败");
      const savedFiles = Number(writeResult.completed) || 0;
      const failedFiles = Array.isArray(writeResult.failures) ? writeResult.failures.length : 0;
      const chapterComplete = scanComplete
        && expectedShots > 0
        && completedShots >= expectedShots
        && savedFiles >= expectedVideos
        && failedFiles === 0
        && failedShots.length === 0
        && failedMaterials.length === 0;
      
      summary.push({ 
        title: chapterTitle, 
        complete: chapterComplete,
        success: savedFiles,
        plannedFiles: items.length,
        failedFiles,
        failedShots: failedShots.length > 0 ? failedShots.join(", ") : null,
        failedMaterials: failedMaterials.length > 0 ? failedMaterials.join(", ") : null,
        expectedShots,
        completedShots,
        expectedVideos,
        completedVideos: savedFiles,
        emptyShots: emptyShots.join(", "),
        error: chapterComplete ? "" : (interactiveScan?.failureReason || interactiveScan?.error || "章节原视频尚未全部完成")
      });
    } catch (error) {
      if (cancelRequested && error.message === "用户取消了任务") break;
      summary.push({ title: ep.title, complete: false, error: error?.message || String(error) });
      chrome.runtime.sendMessage({ type: "BATCH_PROGRESS", text: `${ep.title} 失败: ${error?.message || String(error)}` }).catch(() => {});
    } finally {
      if (cloneTab?.id) await removeTabCompat(cloneTab.id);
    }

    // 本集有任何分镜或文件不完整时立即重新打开复查，确认本集最终结果后才进入下一集。
    // 固定文件名覆盖可避免复查产生重复文件，最多完整扫描三轮。
    const resultIndex = summary.length - 1;
    if (retryPass < 2 && isEpisodeDownloadIncomplete(summary[resultIndex])) {
      chrome.runtime.sendMessage({
        type: "BATCH_PROGRESS",
        text: `${ep.title} 下载不完整，正在进行第 ${retryPass + 2}/3 轮完整复查…`
      }).catch(() => {});
      await sleep(700);
      const retried = await downloadEpisodesLogic({
        episodes: [ep],
        sessionId,
        sourceTabId,
        retryPass: retryPass + 1
      });
      const replacement = retried.summary?.[0];
      if (replacement) summary[resultIndex] = replacement;
    }
    if (isEpisodeDownloadIncomplete(summary[resultIndex])) {
      chrome.runtime.sendMessage({
        type: "BATCH_PROGRESS",
        text: `${ep.title} 三轮复查后仍不完整，已记录异常并继续下一章。`
      }).catch(() => {});
      continue;
    }
    chrome.runtime.sendMessage({
      type: "BATCH_PROGRESS",
      text: `${ep.title} 下载完成，正在继续下一章（${index + 1}/${episodes.length}）。`
    }).catch(() => {});
  }
  return { summary };
}
