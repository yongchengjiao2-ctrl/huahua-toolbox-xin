document.getElementById('assistantVersion').textContent='v'+chrome.runtime.getManifest().version;
const scanEpisodesBtn = document.querySelector("#scanEpisodes");
const downloadSelectedEpisodesBtn = document.querySelector("#downloadSelectedEpisodes");
const downloadAllEpisodesBtn = document.querySelector("#downloadAllEpisodes");
const episodeListEl = document.querySelector("#episodeList");
const episodeActionsEl = document.querySelector("#episodeActions");
const episodeControlsEl = document.querySelector("#episodeControls");
const episodeProgressEl = document.querySelector("#episodeProgress");
const episodeProgressFillEl = document.querySelector("#episodeProgressFill");
const episodeProgressTextEl = document.querySelector("#episodeProgressText");
const collapsePanelBtn = document.querySelector("#collapsePanel");
const collapsedHintEl = document.querySelector("#collapsedHint");
const cancelTaskBtn = document.querySelector("#cancelTask");
const statusEl = document.querySelector("#status");
const folderNameEl = document.querySelector("#folderName");

const sourceTabId = Number(new URLSearchParams(location.search).get("sourceTab")) || 0;
let episodeDashboardActive = false;
let episodeProgressRows = [];
const nativeEpisodeRequests = new Map();
let lastEpisodeReport = null;
let activeFolderHandle = null;
const assetFileReservations = new WeakMap();
let activeSessionId = "";
let episodeRun = null;
let sessionSaved = 0;
let sessionFailed = 0;
let episodeSavedFingerprintOwners = new Map();
let scannedEpisodes = [];
let hostAssetRequest = null;
let hostEpisodeRequest = null;
let lastEpisodeScan = null;
let costLedgerSyncBusy = false;
let costLedgerSyncRequestId = "";
const EPISODE_DOWNLOAD_TASKS_KEY = "huahua831EpisodeDownloadTasksV1";

function roughCutPlannedEpisode(title){
  const plan=window.__huahuaRoughCutFlow;if(!plan)return true;
  const n=extractMainChapterNumber(title);return String(Array.isArray(plan.selectedEpisodes)?plan.selectedEpisodes.join(','):plan.episodes||'').replaceAll('，',',').replace(/[、；;\s]+/g,',').split(',').some(p=>{const[a,b]=p.trim().split('-').map(Number);return n>=a&&n<=(b||a)});
}
// Rough-cut wizard receives only the active download session, never an old report.
window.huahuaPublishRoughCutDownload = function(rows,phase,extra={}) {
  const flow=window.__huahuaRoughCutFlow;
  if(!flow?.id || !activeSessionId || !window.chrome?.webview)return;
  const message={type:'HUHUA_ROUGHCUT_DOWNLOAD',flowId:flow.id,drama:flow.drama,sessionId:activeSessionId,folderBinding:window.__roughCutBoundFlowId||'',phase,rows:rows||[],plannedChapters:scannedEpisodes.filter(ep=>roughCutPlannedEpisode(ep.title)).map(ep=>ep.title),...extra};
  chrome.webview.postMessage(message);
};

async function waitForEpisodeDownloadTask(sessionId, timeoutMs = 5 * 60 * 1000) {
  const run = episodeRun;
  let lastActivity = Date.now();
  let lastSnapshot = "";
  let lastKeepaliveAt = 0;
  while (run || Date.now() - lastActivity < timeoutMs) {
    run?.assertActive();
    if (Date.now() - lastKeepaliveAt >= 10000) {
      lastKeepaliveAt = Date.now();
      // 短消息会刷新 MV3 service worker 的空闲计时；响应立即返回，
      // 不会触发旧版长任务的 message channel closed 问题。
      await chrome.runtime.sendMessage({ type: "KEEP_EPISODE_DOWNLOAD_ALIVE", sessionId }).catch(() => null);
    }
    const rows = await storageGetCompat(`huahua831EpisodeProgressV1:${sessionId}`);
    if (Array.isArray(rows)) {
      run?.assertActive();
      run?.observe(rows);
      const snapshot = JSON.stringify(rows);
      if (snapshot !== lastSnapshot) { lastActivity = Date.now(); lastSnapshot = snapshot; episodeProgressRows = rows; EpisodeProgress.render(rows); }
    }
    const task = await storageGetCompat(EPISODE_DOWNLOAD_TASKS_KEY).then((root) => root?.[sessionId] || null);
    run?.assertActive();
    if (task?.state === "complete") return { ok: true, ...(task.result || {}), summary: task.summary || task.result?.summary || [] };
    if (task?.state === "error") {
      const finalRows = await storageGetCompat(`huahua831EpisodeProgressV1:${sessionId}`);
      if (Array.isArray(finalRows)) episodeProgressRows = finalRows;
      throw new Error(task.error || "下载任务中断，已保存断点；再次点击会从断点继续。");
    }
    if (task?.state === "running" && !episodeDashboardActive) {
      const count = Number(task.episodeCount) || 0;
      setStatus(`下载任务正在后台执行${count ? `（共 ${count} 章）` : ""}，可从已保存断点继续…`);
    }
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  throw new Error("等待后台任务超时，已下载内容和断点均已保留；再次点击会自动续传。");
}

function queryAllTabsForCostSync() {
  return new Promise((resolve) => chrome.tabs.query({}, (tabs) => resolve(Array.isArray(tabs) ? tabs : [])));
}
function readCostStorage() {
  return new Promise((resolve) => chrome.storage.local.get([
    "huahua831CostLedgerV1", "huahua831CostAssignmentsV1", "huahua831StrictProjectScansV2"
  ], (value) => resolve(value || {})));
}
function writeCostStorage(value) {
  return new Promise((resolve) => chrome.storage.local.set(value, resolve));
}
async function syncCostLedgerThroughHost() {
  if (costLedgerSyncBusy || !window.chrome?.webview) return;
  costLedgerSyncBusy = true;
  try {
    const tabs = await queryAllTabsForCostSync();
    const tab = tabs.find((item) => /\/video-generation\/\d+\/clip-manage/i.test(String(item?.url || "")))
      || tabs.find((item) => /\/(?:video-generation|video-storyboarding)\/\d+/i.test(String(item?.url || "")));
    const projectId = String(tab?.url || "").match(/\/(?:video-generation|video-storyboarding)\/(\d+)/i)?.[1] || "";
    if (!projectId) return;
    const stored = await readCostStorage();
    const records = (stored.huahua831CostLedgerV1?.records || []).filter((item) => String(item?.projectId) === projectId);
    const assignments = stored.huahua831CostAssignmentsV1?.[projectId] || {};
    costLedgerSyncRequestId = crypto.randomUUID?.() || `${Date.now()}-${Math.random()}`;
    const pendingId = costLedgerSyncRequestId;
    window.chrome.webview.postMessage({ type: "HUHUA_COST_ASSISTANT_SYNC", requestId: costLedgerSyncRequestId, projectId, records, assignments });
    setTimeout(() => { if (costLedgerSyncBusy && costLedgerSyncRequestId === pendingId) costLedgerSyncBusy = false; }, 12000);
  } catch (_) {
    costLedgerSyncBusy = false;
  }
}
async function applyCostLedgerSyncResponse(message) {
  try {
    if (!message?.ok || !message?.data) return;
    const document = message.data;
    const projectId = String(document.projectId || "");
    if (!projectId) return;
    const stored = await readCostStorage();
    const chapters = document.chapters && typeof document.chapters === "object" ? document.chapters : {};
    const sharedEpisodes = new Set(Object.keys(chapters));
    const otherRecords = (stored.huahua831CostLedgerV1?.records || []).filter((item) =>
      String(item?.projectId) !== projectId || !sharedEpisodes.has(String(item?.episode || "")));
    const sharedRecords = [];
    const assignmentsRoot = { ...(stored.huahua831CostAssignmentsV1 || {}) };
    const projectAssignments = { ...(assignmentsRoot[projectId] || {}) };
    Object.entries(chapters).forEach(([episode, chapter]) => {
      (Array.isArray(chapter?.records) ? chapter.records : []).forEach((record) => sharedRecords.push({ ...record, projectId, episode }));
      if (chapter?.assignment) projectAssignments[episode] = String(chapter.assignment);
    });
    assignmentsRoot[projectId] = projectAssignments;
    const scans = { ...(stored.huahua831StrictProjectScansV2 || {}) };
    if (document.strictVerifiedAt) scans[projectId] = String(document.strictVerifiedAt); else delete scans[projectId];
    await writeCostStorage({
      huahua831CostLedgerV1: { schema: 1, updatedAt: new Date().toISOString(), records: [...otherRecords, ...sharedRecords] },
      huahua831CostAssignmentsV1: assignmentsRoot,
      huahua831StrictProjectScansV2: scans
    });
  } finally {
    costLedgerSyncBusy = false;
  }
}

if (window.chrome?.webview) {
  window.chrome.webview.addEventListener("message", (event) => {
    const message = event.data || {};
    if(message.type==='HUHUA_ROUGHCUT_AUTOSTART'&&message.flowId===window.__huahuaRoughCutFlow?.id){
      if(!episodeDashboardActive&&!scanEpisodesBtn.disabled){scannedEpisodes=[];lastEpisodeScan=null;window.__roughAutoStartPending=true;scanEpisodesBtn.click();}else if(window.chrome?.webview){window.chrome.webview.postMessage({type:'HUHUA_ROUGHCUT_AUTOSTART_ERROR',flowId:message.flowId,error:'章节扫描或下载尚在进行，请等待当前任务完成后重试。'});}return;
    }
    if(message.type==='HUHUA_ROUGHCUT_BIND'){
      window.__huahuaRoughCutFlow=message.flow;
      const handle=event.additionalObjects?.[0];
      if(handle?.kind==='directory'){
        activeFolderHandle=handle;window.__roughCutBoundFlowId=message.flow.id;chrome.webview.postMessage({type:'HUHUA_ROUGHCUT_BOUND',flowId:message.flow.id,kind:handle.kind});folderNameEl.textContent=message.flow.folder;folderNameEl.classList.add('success');
        document.querySelector('#chooseFolder').disabled=true;
        document.querySelector('#chooseFolder').title='保存位置来自粗剪第一步；请返回第一步修改';
        setStatus('粗剪任务：'+message.flow.drama+' · 计划集数 '+message.flow.episodes+' · 保存位置已自动关联。进入该剧的管理页后扫描章节。','success');
      }
      return;
    }
    if (message.type === "HUHUA_COST_ASSISTANT_SYNC_RESPONSE") {
      if (!costLedgerSyncRequestId || message.requestId === costLedgerSyncRequestId) applyCostLedgerSyncResponse(message);
      return;
    }
    if (message.type === "HUHUA_COST_HOST_RUNTIME") {
      const requestId = String(message.requestId || "");
      chrome.runtime.sendMessage(message.message || {}, (result) => {
        const error = chrome.runtime.lastError;
        window.chrome.webview.postMessage({
          type: "HUHUA_COST_SHARED_RESPONSE", requestId,
          ok: !error && result?.ok !== false,
          data: error ? null : (result || {}),
          error: error?.message || result?.error || ""
        });
      });
      return;
    }
    if (message.type === "HUHUA_ASSET_PROGRESS") {
      if (message.text) setStatus(message.text);
      return;
    }
    if (message.type === "HUHUA_EPISODE_PROGRESS") {
      if (hostEpisodeRequest && message.sessionId === hostEpisodeRequest.sessionId) armHostEpisodeWatchdog(hostEpisodeRequest);
      if (message.text) setStatus(message.text);
      if (message.total) setEpisodeProgress(message.current, message.total, message.text);
      return;
    }
    if (hostEpisodeRequest && message.sessionId === hostEpisodeRequest.sessionId) {
      armHostEpisodeWatchdog(hostEpisodeRequest);
      if (message.type === "HUHUA_EPISODE_VIDEO_READY") {
        const pending = hostEpisodeRequest;
        const chapterIndex = Number(message.index) || 0;
        const video = message.video;
        const operationId = String(message.operationId || "");
        const videoUrl = String(video?.videoUrl || "");
        const videoIdentity = episodeVideoIdentity(videoUrl);
        const businessKey = `${chapterIndex}|${Number(video?.sceneOrder) || 0}|${Number(video?.sceneVideoIndex) || 0}`;
        const streamKey = `${chapterIndex}|${videoUrl}`;
        if (!operationId || !videoUrl) {
          postEpisodeVideoAck(message, false, !operationId ? "下载操作编号为空" : "视频地址为空");
          return;
        }

        // 同一个操作重复投递时复用原结果；不同分镜/素材若拿到完全相同的 URL，
        // 说明中央播放器仍是上一张卡片，必须拒绝并让页面重新点击获取新地址。
        const previousOperation = pending.operationResults.get(operationId);
        if (previousOperation) {
          Promise.resolve(previousOperation.promise || previousOperation).then((result) =>
            postEpisodeVideoAck(message, result.ok, result.error || "")
          );
          return;
        }
        const urlOwner = pending.urlOwners.get(videoIdentity);
        if (urlOwner && urlOwner !== businessKey) {
          const stale = { ok: false, error: "该地址已属于另一张原视频卡片，正在重新读取当前卡片" };
          pending.operationResults.set(operationId, stale);
          postEpisodeVideoAck(message, stale.ok, stale.error);
          return;
        }
        const previousBusiness = pending.streamedBusiness.get(businessKey);
        // 同一“章节+分镜+原视频序号”已经真实保存成功后，即使重扫拿到新的签名 URL，
        // 也只确认成功而不重复覆盖、重复计数。
        if (previousBusiness?.status === "success") {
          const replay = { ok: true, error: "" };
          pending.operationResults.set(operationId, replay);
          postEpisodeVideoAck(message, true, "");
          return;
        }
        if (previousBusiness?.status === "saving") {
          pending.operationResults.set(operationId, { promise: previousBusiness.promise });
          previousBusiness.promise.then((result) => postEpisodeVideoAck(message, result.ok, result.error || ""));
          return;
        }

        const state = pending.streamStats.get(chapterIndex) || {
          title: message.title || `章节${chapterIndex + 1}`,
          planned: 0, success: 0, failed: 0, errors: [],
        };
        pending.streamStats.set(chapterIndex, state);
        if (!previousBusiness) state.planned += 1;
        pending.urlOwners.set(videoIdentity, businessKey);
        const saveTask = pending.saveQueue.then(async () => {
          const items = buildHostEpisodeItems({ ...message, videos: [video] });
          if (!items.length) throw new Error("原视频地址无效");
          setStatus(`${state.title}：正在逐个保存分镜 #${Number(video.sceneOrder) || 1} 的原视频…`);
          const written = await saveItemsSequentially(items);
          if (written.failures.length) {
            const reason = written.failures.map((item) => `${item.filename}：${item.reason}`).join("；");
            state.errors.push(reason);
            return { ok: false, error: reason, written };
          }
          state.success += written.completed;
          sessionSaved += written.completed;
          pending.streamedUrls.add(streamKey);
          return { ok: true, error: "", written };
        }).catch((error) => {
          const reason = error?.message || String(error);
          state.errors.push(reason);
          return { ok: false, error: reason, written: { completed: 0, failures: [{ filename: video?.name || "原视频", reason }] } };
        });
        const businessRecord = { url: videoUrl, status: "saving", promise: saveTask };
        pending.streamedBusiness.set(businessKey, businessRecord);
        pending.operationResults.set(operationId, { promise: saveTask });
        saveTask.then((result) => {
          businessRecord.status = result.ok ? "success" : "failed";
          pending.operationResults.set(operationId, result);
          if (!result.ok && pending.urlOwners.get(videoIdentity) === businessKey) pending.urlOwners.delete(videoIdentity);
          postEpisodeVideoAck(message, result.ok, result.error || "");
        });
        pending.saveQueue = saveTask.then(() => undefined);
        pending.saveTasks.push(saveTask);
        return;
      }
      if (message.type === "HUHUA_EPISODE_CHAPTER_READY") {
        const pending = hostEpisodeRequest;
        const saveTask = pending.saveQueue.then(async () => {
          const chapterIndex = Number(message.index) || 0;
          const streamed = pending.streamStats.get(chapterIndex) || {
            title: message.title || `章节${chapterIndex + 1}`,
            planned: 0, success: 0, failed: 0, errors: [],
          };
          const remainingVideos = (Array.isArray(message.videos) ? message.videos : []).filter((video) => {
            if (!video?.videoUrl) return false;
            const businessKey = `${chapterIndex}|${Number(video?.sceneOrder) || 0}|${Number(video?.sceneVideoIndex) || 0}`;
            return pending.streamedBusiness.get(businessKey)?.status !== "success";
          });
          const items = buildHostEpisodeItems({ ...message, videos: remainingVideos });
          let written = { completed: 0, failures: [] };
          if (items.length) {
            setStatus(`${message.title || "章节"} 已识别 ${items.length} 个补充视频，正在逐个保存…`);
            written = await saveItemsSequentially(items);
            sessionSaved += written.completed;
          }
          const expectedVideos = Number(message.expectedVideos) || 0;
          const finalBusinesses = [...pending.streamedBusiness.entries()]
            .filter(([key]) => key.startsWith(`${chapterIndex}|`));
          const successfulBusinesses = finalBusinesses.filter(([, value]) => value.status === "success");
          const unresolvedBusinesses = finalBusinesses.filter(([, value]) => value.status !== "success");
          const plannedFiles = Math.max(expectedVideos, streamed.planned + items.length);
          const success = successfulBusinesses.length + written.completed;
          const failedFiles = Math.max(
            unresolvedBusinesses.length + written.failures.length,
            Math.max(0, plannedFiles - success)
          );
          const shotNumbers = [...new Set((Array.isArray(message.shotNumbers) ? message.shotNumbers : [])
            .map(Number).filter((number) => Number.isFinite(number) && number > 0))];
          const emptyShotNumbers = [...new Set((Array.isArray(message.emptyShots) ? message.emptyShots : [])
            .map(Number).filter((number) => Number.isFinite(number) && number > 0))]
            .sort((left, right) => left - right);
          const emptyShotSet = new Set(emptyShotNumbers);
          const successfulShotNumbers = new Set(successfulBusinesses.map(([key]) => Number(key.split("|")[1]) || 0));
          for(const item of written.savedItems||[]){const match=String(item.filename).match(/-#(\d+)-/);if(match)successfulShotNumbers.add(Number(match[1]));}
          emptyShotNumbers.forEach((number) => successfulShotNumbers.add(number));
          const missingShots = shotNumbers.filter((number) => !successfulShotNumbers.has(number));
          const reportedFailedShots = Array.isArray(message.failedShots)
            ? message.failedShots.map(Number).filter((number) => number && !emptyShotSet.has(number)) : [];
          const allFailedShots = [...new Set([...reportedFailedShots, ...missingShots])].filter(number=>!successfulShotNumbers.has(number)).sort((left, right) => left - right);
          const expectedShots = Math.max(Number(message.expectedShots) || 0, shotNumbers.length);
          const completedShots = successfulShotNumbers.size;
          const chapterComplete = expectedShots > 0
            && completedShots >= expectedShots
            && allFailedShots.length === 0;
          streamed.failed = failedFiles;
          sessionFailed += failedFiles;
          const zeroVideoError = plannedFiles === 0 && emptyShotNumbers.length < expectedShots
            ? "未读取到右侧“视频素材区”红框位置的原视频" : "";
          const saveError = failedFiles > 0 ? "部分原视频保存失败，请查看下载报告。" : "";
          const incompleteError = chapterComplete ? ""
            : `章节完整性校验未通过：应完成 ${expectedShots} 个分镜，实际真实落盘 ${completedShots} 个`;
          const summary = {
            title: message.title || `章节${chapterIndex + 1}`,
            complete: chapterComplete,
            success,
            plannedFiles,
            failedFiles,
            expectedShots,
            completedShots,
            savedShotNumbers:[...successfulShotNumbers].filter(n=>!emptyShotSet.has(n)),
            expectedVideos,
            completedVideos: success,
            emptyShots: emptyShotNumbers.join(", "),
            failedMaterials: Array.isArray(message.failedMaterials) ? message.failedMaterials.join(", ") : "",
            failedShots: allFailedShots.join(", "),
            skipped: false,
            skipReason: "",
            error: chapterComplete ? "" : (message.error || message.failureReason || zeroVideoError || saveError
              || incompleteError || (unresolvedBusinesses.length ? streamed.errors[streamed.errors.length - 1] : "") || ""),
          };
          pending.summaries.set(chapterIndex, summary);
          return summary;
        }).catch((error) => {
          const summary = { title: message.title || "章节", complete: false, success: 0, plannedFiles: 0, failedFiles: 0, error: error?.message || String(error) };
          pending.summaries.set(Number(message.index), summary);
          return summary;
        });
        pending.saveQueue = saveTask;
        pending.saveTasks.push(saveTask);
        return;
      }
      if (message.type === "HUHUA_EPISODE_BATCH_READY") {
        const pending = hostEpisodeRequest;
        hostEpisodeRequest = null;
        clearTimeout(pending.timer);
        Promise.all(pending.saveTasks).then(() => {
          pending.resolve({ ok: true, summary: [...pending.summaries.entries()].sort((a, b) => a[0] - b[0]).map((entry) => entry[1]) });
        }).catch(pending.reject);
        return;
      }
      if (message.type === "HUHUA_EPISODE_BATCH_ERROR") {
        const pending = hostEpisodeRequest;
        hostEpisodeRequest = null;
        clearTimeout(pending.timer);
        pending.reject(new Error(message.error || "内置浏览器读取剧集失败。"));
        return;
      }
    }
    if (!hostAssetRequest) return;
    if (message.type === "HUHUA_ASSET_CATEGORY_READY" && message.sessionId === hostAssetRequest.sessionId) {
      const pending = hostAssetRequest;
      const items = Array.isArray(message.items) ? message.items : [];
      if (!items.length) return;
      setStatus(`已识别${message.label || "资产"} ${items.length} 张，正在边扫描边保存…`);
      const saveTask = pending.saveQueue.then(() => saveItemsConcurrently(items)).then((written) => {
        sessionSaved += written.completed;
        sessionFailed += written.failures.length;
        pending.streamErrors.push(...written.failures.map(item => `${item.filename}：${item.reason}`));
        return written;
      }).catch((error) => {
        sessionFailed += items.length;
        pending.streamErrors.push(`${message.label || "资产"}写入失败：${error?.message || error}`);
        return { completed: 0, failures: items.map((item) => ({ filename: item.filename, reason: error?.message || String(error) })) };
      });
      pending.saveQueue = saveTask;
      pending.saveTasks.push(saveTask);
      return;
    }
    if (message.type === "HUHUA_ASSET_BATCH_READY" && message.sessionId === hostAssetRequest.sessionId) {
      const pending = hostAssetRequest;
      hostAssetRequest = null;
      clearTimeout(pending.timer);
      Promise.all(pending.saveTasks).then(() => {
        pending.resolve({ ...message, streamed: true, streamErrors: pending.streamErrors });
      }).catch(pending.reject);
    } else if (message.type === "HUHUA_ASSET_BATCH_ERROR") {
      const pending = hostAssetRequest;
      hostAssetRequest = null;
      clearTimeout(pending.timer);
      pending.reject(new Error(message.error || "内置浏览器读取资产失败。"));
    }
  });
}

function cleanEpisodeFilePart(value) {
  return String(value || "未命名")
    .replace(/[<>:"/\\|?*\x00-\x1f]/g, "_")
    .replace(/[. ]+$/g, "")
    .trim() || "未命名";
}

function episodeVideoIdentity(rawUrl) {
  try {
    const url = new URL(String(rawUrl || ""));
    const volatile = /^(?:x-oss-(?:signature|expires|security-token|access-key-id)|x-amz-(?:algorithm|credential|date|expires|signedheaders|signature|security-token)|signature|sign|expires?|expire|token|policy|key-pair-id)$/i;
    [...url.searchParams.keys()].forEach((name) => {
      if (volatile.test(name)) url.searchParams.delete(name);
    });
    url.hash = "";
    const remaining = [...url.searchParams.entries()]
      .sort(([leftName, leftValue], [rightName, rightValue]) =>
        leftName.localeCompare(rightName) || leftValue.localeCompare(rightValue));
    const query = new URLSearchParams(remaining).toString();
    // 只忽略签名和过期参数；id/key/file 等语义参数以及大小写敏感的对象路径必须保留。
    return `${url.protocol.toLowerCase()}//${url.host.toLowerCase()}${url.pathname}${query ? `?${query}` : ""}`;
  } catch {
    return String(rawUrl || "");
  }
}

function postEpisodeVideoAck(message, ok, error = "") {
  if (!window.chrome?.webview || !message?.operationId) return;
  window.chrome.webview.postMessage({
    type: "HUHUA_EPISODE_VIDEO_SAVED",
    sessionId: message.sessionId || "",
    operationId: message.operationId,
    ok: Boolean(ok),
    error: error || "",
  });
}

function buildHostEpisodeItems(message) {
  const title = cleanEpisodeFilePart(message.title || `章节${Number(message.index) + 1}`);
  const videos = Array.isArray(message.videos) ? message.videos.filter((video) => video?.videoUrl) : [];
  const groups = new Map();
  videos.forEach((video) => {
    const shot = Number(video.sceneOrder || video.clipIndex) || 1;
    if (!groups.has(shot)) groups.set(shot, []);
    groups.get(shot).push(video);
  });
  const items = [];
  [...groups.entries()].sort((a, b) => a[0] - b[0]).forEach(([shot, rows]) => {
    rows.sort((a, b) => (Number(a.timeMs) || 0) - (Number(b.timeMs) || 0));
    rows.forEach((video, videoIndex) => {
      const originalVideoIndex = Number(video.sceneVideoIndex) || videoIndex + 1;
      items.push({
        url: video.videoUrl,
        category: "剧集下载",
        group: title,
        filename: `${title}-#${shot}-${originalVideoIndex}`,
        forcedExtension: String(video.videoUrl).match(/\.(mp4|webm|mov|m4v|flv)(?:[?#]|$)/i)?.[1]?.toLowerCase() || "mp4",
        overwrite: true,
      });
    });
  });
  return items;
}

function armHostEpisodeWatchdog(pending) {
  if (!pending) return;
  clearTimeout(pending.timer);
  pending.timer = setTimeout(() => {
    if (hostEpisodeRequest !== pending) return;
    hostEpisodeRequest = null;
    try { window.chrome.webview.postMessage({ type: "HUHUA_EPISODE_BATCH_CANCEL", sessionId: pending.sessionId }); } catch {}
    pending.reject(new Error("连续20分钟未收到页面识别或下载进度，任务已安全终止；已完成文件和断点均已保留。"));
  }, 1200000);
}

function collectEpisodesThroughHost(episodes, sessionId) {
  if (!window.chrome?.webview) return Promise.reject(new Error("当前不是内置浏览器。"));
  if (hostEpisodeRequest) return Promise.reject(new Error("已有剧集下载任务正在运行。"));
  return new Promise((resolve, reject) => {
    hostEpisodeRequest = {
      sessionId, resolve, reject, timer: 0,
      saveTasks: [], saveQueue: Promise.resolve(), summaries: new Map(),
      streamedUrls: new Set(), streamStats: new Map(),
      operationResults: new Map(), streamedBusiness: new Map(), urlOwners: new Map(),
    };
    armHostEpisodeWatchdog(hostEpisodeRequest);
    window.chrome.webview.postMessage({ type: "HUHUA_EPISODE_BATCH_START", episodes, sessionId });
  });
}

function collectAssetsThroughHost(types, sessionId) {
  if (!window.chrome?.webview) return Promise.reject(new Error("当前不是内置浏览器。"));
  if (hostAssetRequest) return Promise.reject(new Error("已有资产读取任务正在运行。"));
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      if (hostAssetRequest?.sessionId === sessionId) hostAssetRequest = null;
      reject(new Error("资产页面读取超时，请检查网络后重试。"));
    // 大项目可能包含数百个角色，四分类逐页读取会超过四分钟。
    // 这里仅做真正的失联兜底，避免前面已读取的分类在写盘前被误判超时。
    }, 28800000);
    hostAssetRequest = { sessionId, resolve, reject, timer, saveTasks: [], saveQueue: Promise.resolve(), streamErrors: [] };
    window.chrome.webview.postMessage({ type: "HUHUA_ASSET_BATCH_START", types, sessionId });
  });
}

function getTabCompat(tabId) {
  return new Promise((resolve, reject) => {
    chrome.tabs.get(Number(tabId), (tab) => {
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

function setEpisodeProgress(current, total, text) {
  if (episodeDashboardActive) return;
  const safeTotal = Math.max(1, Number(total) || 1);
  const safeCurrent = Math.max(0, Math.min(safeTotal, Number(current) || 0));
  if (episodeProgressEl) episodeProgressEl.hidden = false;
  if (episodeProgressFillEl) episodeProgressFillEl.style.width = `${Math.round(safeCurrent * 100 / safeTotal)}%`;
  if (episodeProgressTextEl) episodeProgressTextEl.textContent = `${text || "处理中"}（${safeCurrent}/${safeTotal}）`;
}

function syncActiveTabPill(activeBtn) {
  const buttons = document.querySelectorAll(".tabs > button");
  buttons.forEach((btn) => {
    const isAct = btn === activeBtn;
    btn.classList.toggle("is-active", isAct);
    btn.setAttribute("aria-selected", isAct ? "true" : "false");
    btn.style.removeProperty("background");
    btn.style.removeProperty("color");
    btn.style.removeProperty("font-weight");
    btn.style.removeProperty("box-shadow");
  });
}

(function initHuahuaThemeBridge() {
  const THEME_KEY = "huahua831ExtensionThemeV1";
  const VAR_MAP = {
    "--bg": "--hh-bg",
    "--bg-app": "--hh-bg",
    "--surface": "--hh-surface",
    "--bg-elevated": "--hh-surface",
    "--surface-1": "--hh-card",
    "--surface-2": "--hh-card",
    "--surface-hover": "--hh-card-hover",
    "--border": "--hh-border",
    "--border-strong": "--hh-border-strong",
    "--text": "--hh-text",
    "--text-2": "--hh-muted",
    "--accent": "--hh-accent",
    "--accent-hover": "--hh-accent-hover",
    "--accent-soft": "--hh-accent-soft",
    "--on-accent": "--hh-on-accent",
  };

  function applyTheme(input) {
    if (!input || typeof input !== "object") return;
    const root = document.documentElement;
    const appearance = input.appearance || input.dataAppearance || input["data-appearance"];
    const accent = input.accent || input.dataAccent || input["data-accent"];
    if (appearance === "light" || appearance === "dark") {
      root.setAttribute("data-appearance", appearance);
    }
    if (accent === "warm" || accent === "green" || accent === "slate" || accent === "purple") {
      root.setAttribute("data-accent", accent);
    }
    const vars = input.vars && typeof input.vars === "object" ? input.vars : input;
    for (const [k, v] of Object.entries(vars)) {
      if (typeof v !== "string" || !v.trim()) continue;
      if (k.startsWith("--hh-")) {
        root.style.setProperty(k, v.trim());
      } else if (VAR_MAP[k]) {
        root.style.setProperty(VAR_MAP[k], v.trim());
      }
    }
    try {
      localStorage.setItem(
        THEME_KEY,
        JSON.stringify({
          appearance: root.getAttribute("data-appearance") || "dark",
          accent: root.getAttribute("data-accent") || "warm",
          vars: input.vars && typeof input.vars === "object" ? input.vars : undefined,
        })
      );
    } catch (_) {}
  }

  window.__huahuaApplyTheme = applyTheme;

  try {
    const saved = JSON.parse(localStorage.getItem(THEME_KEY) || "null");
    if (saved) applyTheme(saved);
    const sp = new URLSearchParams(location.search);
    const qApp = sp.get("appearance");
    const qAcc = sp.get("accent");
    if (qApp || qAcc) applyTheme({ appearance: qApp, accent: qAcc });
  } catch (_) {}

  window.addEventListener("message", (ev) => {
    const d = ev && ev.data;
    if (!d || typeof d !== "object") return;
    if (d.type === "huahua:theme" || d.type === "831_theme_sync" || d.action === "831_theme_sync") {
      applyTheme(d.theme || d);
    }
  });

  if (window.chrome?.webview?.addEventListener) {
    window.chrome.webview.addEventListener("message", (ev) => {
      let d = ev && ev.data;
      if (typeof d === "string") {
        try {
          d = JSON.parse(d);
        } catch (_) {
          return;
        }
      }
      if (!d || typeof d !== "object") return;
      if (d.type === "huahua:theme" || d.type === "831_theme_sync" || d.action === "831_theme_sync") {
        applyTheme(d.theme || d);
      }
    });
  }

  const tabsEl = document.querySelector(".tabs");
  if (tabsEl) {
    tabsEl.addEventListener(
      "click",
      (ev) => {
        const btn = ev.target && ev.target.closest ? ev.target.closest(".tabs > button") : null;
        if (!btn) return;
        window.setTimeout(() => syncActiveTabPill(btn), 0);
      },
      true
    );
    tabsEl.addEventListener(
      "wheel",
      (ev) => {
        if (Math.abs(ev.deltaY) > Math.abs(ev.deltaX)) {
          tabsEl.scrollLeft += ev.deltaY;
          ev.preventDefault();
        }
      },
      { passive: false }
    );
  }
})();

const tabEpisodeBtn = document.querySelector("#tabEpisode");
const sectionEpisode = document.querySelector("#sectionEpisode");
function switchTab() {
  for (const id of ["sectionScript", "sectionAssetUpload", "sectionAssetProcess", "sectionDuration", "generationSection"]) {
    const section = document.getElementById(id); if (section) section.style.display = "none";
  }
  sectionEpisode.style.display = "block";
  document.querySelector(".path-card").style.display = "block";
  syncActiveTabPill(tabEpisodeBtn);
}
tabEpisodeBtn.addEventListener("click", switchTab);
function setStatus(text, kind = "") {
  statusEl.textContent = text;
  statusEl.className = `status ${kind}`.trim();
  statusEl.style.removeProperty("color");
}

function setBusy(isBusy) {
  const btns = document.querySelectorAll("button:not(#collapsePanel):not(#cancelTask)");
  btns.forEach(btn => btn.disabled = isBusy);
  cancelTaskBtn.style.display = isBusy ? "block" : "none";
}

collapsePanelBtn?.addEventListener("click", () => {
  const main = document.querySelector("main");
  const collapsed = !main.classList.contains("panel-collapsed");
  main.classList.toggle("panel-collapsed", collapsed);
  collapsedHintEl.hidden = !collapsed;
  collapsePanelBtn.setAttribute("aria-label", collapsed ? "展开工具面板" : "收起工具面板");
  collapsePanelBtn.title = collapsed ? "展开工具面板" : "收起工具面板";
  try {
    window.chrome?.webview?.postMessage({ type: "HUHUA_ASSISTANT_COLLAPSE", collapsed });
  } catch (_) {
    // 在普通 Chrome 扩展里没有 WebView 通道时，保留页面内收起效果。
  }
});

// 扩展助手与工具箱宿主独立同步，不依赖 831 页面隔离世界是否能转发。
// v5.4.5: cost-tracker reads the shared snapshot directly.


cancelTaskBtn.addEventListener("click", () => {
  episodeRun?.stop("用户取消了下载任务，已保存文件和断点保留。");
  chrome.runtime.sendMessage({ type: "CANCEL_DOWNLOAD" });
  try { window.chrome?.webview?.postMessage({ type: "HUHUA_EPISODE_BATCH_CANCEL", sessionId: activeSessionId }); } catch (_) {}
  cancelTaskBtn.textContent = "正在取消...";
  cancelTaskBtn.disabled = true;
});

let folderSelection = null;
function selectOutputFolder() {
  const host = window.chrome?.webview;
  if (!window.__huahuaFolderPicker || !host) {
    return window.showDirectoryPicker({mode:'readwrite', startIn:'downloads'});
  }
  if (folderSelection) return folderSelection;
  folderSelection = new Promise((resolve, reject) => {
    const id = crypto.randomUUID();
    const onResult = event => {
      const result = event.data;
      if (result?.type !== 'HUHUA_OUTPUT_FOLDER_RESULT' || result.id !== id) return;
      host.removeEventListener('message', onResult);
      if (result.cancelled) return reject(new DOMException('已取消选择', 'AbortError'));
      const directory = event.additionalObjects?.[0];
      if (result.error || directory?.kind !== 'directory') {
        return reject(new Error(result.error || '未收到文件夹权限，请重新选择'));
      }
      resolve(directory);
    };
    host.addEventListener('message', onResult);
    try { host.postMessage({type:'HUHUA_PICK_OUTPUT_FOLDER', id}); }
    catch (e) { host.removeEventListener('message', onResult); reject(e); }
  }).finally(() => { folderSelection = null; });
  return folderSelection;
}

document.querySelector("#chooseFolder").addEventListener("click", async () => {
  const button = document.querySelector("#chooseFolder");
  if (button.disabled) return;
  button.disabled = true;
  try {
    activeFolderHandle = await selectOutputFolder();
    await FolderStore.set(activeFolderHandle).catch(() => {});
    folderNameEl.textContent = activeFolderHandle.name;
    folderNameEl.classList.add("success");
    setStatus("文件夹已授权！");
  } catch (error) {
    setStatus(error.name === "AbortError" ? "已取消，保存位置未更改" : "选择失败：" + error.message, "error");
  } finally { button.disabled = false; }
});

// 记住上次授权的目录句柄。意外退出后重新打开面板，只需在浏览器要求时确认权限，
// 即可在同一目录中按已落盘字节继续。
FolderStore.get().then(async (handle) => {
  if (!handle || activeFolderHandle || window.__huahuaRoughCutFlow) return;
  activeFolderHandle = handle;
  folderNameEl.textContent = handle.name;
  folderNameEl.classList.add("success");
  const permission = await handle.queryPermission({ mode: "readwrite" }).catch(() => "prompt");
  setStatus(permission === "granted" ? "已恢复上次保存位置。" : "已记住保存位置，下载时请确认写入权限。", "success");
}).catch(() => {});

document.querySelector("#testFolder").addEventListener("click", async () => {
  if (!activeFolderHandle) return setStatus("请先选择文件夹", "error");
  try {
    await ensureFolderPermission();
    const file = await activeFolderHandle.getFileHandle("831-test.txt", { create: true });
    const writable = await file.createWritable();
    await writable.write("Test file created by 831 Downloader Extension.");
    await writable.close();
    setStatus("测试成功！已写入 831-test.txt", "success");
  } catch (error) {
    setStatus("写入失败：" + error.message, "error");
  }
});

async function ensureFolderPermission(suppressError = false) {
  if (!activeFolderHandle) {
    if (!suppressError) setStatus("请先选择保存文件夹", "error");
    throw new Error("无文件夹");
  }
  const status = await activeFolderHandle.queryPermission({ mode: 'readwrite' });
  if (status !== 'granted') {
    if (window.__huahuaFolderPicker && window.chrome?.webview) {
      throw new Error('保存位置需要重新授权，请点击“选择位置”确认文件夹');
    }
    const newStatus = await activeFolderHandle.requestPermission({ mode: 'readwrite' });
    if (newStatus !== 'granted') {
      setStatus("没有写入权限", "error");
      throw new Error("无权限");
    }
  }
}

scanEpisodesBtn.addEventListener("click", async () => {
  if (scanEpisodesBtn.disabled) return;
  scanEpisodesBtn.disabled = true;
  try {
    setStatus("正在寻找页面...");
    setEpisodeProgress(0, 1, "正在扫描完整章节列表");
    const tabs = await chrome.tabs.query({ url: "https://w2.831xz.com/video-generation/*/*" });
    const inProject=t=>/\/video-generation\/\d+\//.test(t.url||'')&&(!window.__huahuaRoughCutFlow?.projectId||t.url.includes("/video-generation/"+window.__huahuaRoughCutFlow.projectId+"/"));
    const exact=window.__huahuaRoughCutFlow?.sourceUrl;
    const tab = (exact&&tabs.find(t=>inProject(t)&&t.url===exact))||tabs.find(t => inProject(t)&&(t.url.includes("clip-manage")||t.url.includes("fragment-manage")))||tabs.find(inProject);
    if (!tab) throw new Error("请在 w2.831xz.com 登录并打开本剧作品，再扫描章节。剧本信息页也可以使用。");
    
    setStatus("正在扫描章节，请稍候...");
    const cached = lastEpisodeScan && lastEpisodeScan.url === tab.url && Date.now() - lastEpisodeScan.time < 30000
      ? lastEpisodeScan.response
      : null;
    // 使用原 API + 页面状态双重扫描；数量不完整时自动刷新并轮询，避免偶发少一章。
    let response = null;
    if (cached) response = cached;
    for (let attempt = 0; attempt < 3; attempt += 1) {
      if (response?.ok && response.chapters?.length &&
          (!response.expectedChapterCount || response.chapters.length >= response.expectedChapterCount)) break;
      if (attempt > 0) {
        setStatus(`章节列表不完整，正在刷新后第 ${attempt + 1} 次识别...`);
        await chrome.tabs.reload(tab.id);
        await new Promise((resolve) => setTimeout(resolve, 300));
        for (let waited = 0; waited < 15000; waited += 500) {
          const current = await chrome.tabs.get(tab.id).catch(() => null);
          if (/^https:\/\/w2\.831xz\.com\/login(?:[/?#]|$)/i.test(current?.url || "")) throw new Error("831 登录已失效，请在 w2.831xz.com 重新登录后继续。");
          if (current?.status === "complete") break;
          await new Promise((resolve) => setTimeout(resolve, 500));
        }
      }
      const alreadyInjected = await chrome.tabs.sendMessage(tab.id, { type: "PING_831XZ_CONTENT" })
        .then((reply) => Boolean(reply?.ok)).catch(() => false);
      if (!alreadyInjected) {
        await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ["episode-content.js"] });
      }
      response = await chrome.tabs.sendMessage(tab.id, { type: "SCAN_CHAPTERS" }).catch(() => null);
      if (response?.requiresLogin) throw new Error("831 登录已失效，请在 w2.831xz.com 重新登录后继续。");
      const actual = response?.chapters?.length || 0;
      const expected = Number(response?.expectedChapterCount) || 0;
      if (response?.ok && actual > 0 && (!expected || actual >= expected)) break;
    }
    if (response?.ok && response.chapters?.length) lastEpisodeScan = { url: tab.url, time: Date.now(), response };
    if (!response) throw new Error("无法连接页面，请**刷新**动画助手页面后重试！");
    if (!response.ok) throw new Error(response.error || "未找到章节，请确认页面已加载完毕。");
    if (response.expectedChapterCount && response.chapters.length < response.expectedChapterCount) {
      throw new Error(`页面显示共 ${response.expectedChapterCount} 章，但只识别到 ${response.chapters.length} 章，请稍后再试。`);
    }
    
    const projectId = String(response.projectId || (tab.url || "").match(/\/video-generation\/(\d+)/)?.[1] || "");
    scannedEpisodes = (response.chapters || []).map((chapter, index) => {
      const title = chapter.name || chapter.title || `第${index + 1}章`;
      const id = String(chapter.id || chapter._id || "");
      const storyboardUrl = chapter.storyboardUrl || (projectId && id
        ? `https://w2.831xz.com/video-storyboarding/${projectId}/storyboard/${id}?lastFragmentId=${id}&title=${encodeURIComponent(title).replace(/%20/g, "+")}`
        : "");
      return { ...chapter, id, title, projectId, storyboardUrl, order: index + 1 };
    }).filter((chapter) => chapter.id && chapter.storyboardUrl);
    if (!scannedEpisodes.length) {
      setStatus("当前页面没有找到章节，或没有进入分镜按钮。", "error");
      return;
    }
    
    EpisodeProgress.initialize(scannedEpisodes);
    if(window.__huahuaRoughCutFlow){
      episodeListEl.querySelectorAll('input[type=checkbox]').forEach(cb=>{cb.checked=roughCutPlannedEpisode(scannedEpisodes[Number(cb.value)].title);cb.disabled=true});
      downloadSelectedEpisodesBtn.textContent='下载第一步计划的剧集';downloadAllEpisodesBtn.hidden=true;
    }
    episodeListEl.style.display = "block";
    episodeControlsEl.style.display = "block";
    episodeActionsEl.style.display = "flex";
    setEpisodeProgress(scannedEpisodes.length, scannedEpisodes.length, `章节识别完成：${scannedEpisodes.length} 集`);
    setStatus(`成功扫描到 ${scannedEpisodes.length} 个章节。`, "success");
  } catch (error) {
    setStatus(error?.message || String(error), "error");
  } finally {
    scanEpisodesBtn.disabled = false;
    if(window.__roughAutoStartPending){window.__roughAutoStartPending=false;if(scannedEpisodes.some(ep=>roughCutPlannedEpisode(ep.title)))downloadEpisodes(scannedEpisodes);else window.chrome?.webview?.postMessage({type:'HUHUA_ROUGHCUT_AUTOSTART_ERROR',flowId:window.__huahuaRoughCutFlow?.id,error:'没有找到计划中的章节，请检查下载集数'});}
  }
});

async function downloadEpisodes(episodes) {
  if(window.__huahuaRoughCutFlow&&window.__roughCutBoundFlowId!==window.__huahuaRoughCutFlow.id)return setStatus('保存文件夹尚未关联，不会开始下载，请重新打开下载页。','error');
  if(window.__huahuaRoughCutFlow)episodes=scannedEpisodes.filter(ep=>roughCutPlannedEpisode(ep.title));
  if (!episodes.length) return setStatus("没有选择任何章节。", "error");
  episodeRun = null;
  episodeProgressRows = episodes.map((ep, index) => ({ title: ep.title || ep.name || `第${index + 1}章`, complete: false }));
  EpisodeProgress.begin(episodes);
  episodeDashboardActive = true;
  setBusy(true);
  try {
    await ensureFolderPermission(true);
    
    activeSessionId = crypto.randomUUID();
    const sessionId = activeSessionId;
    window.huahuaPublishRoughCutDownload?.(episodeProgressRows,'starting');
    const run = episodeRun = new EpisodeWatchdog(() => {
      chrome.runtime.sendMessage({ type: "CANCEL_DOWNLOAD", sessionId }).catch(() => {});
      try { window.chrome?.webview?.postMessage({ type: "HUHUA_EPISODE_BATCH_CANCEL", sessionId }); } catch (_) {}
      for (const url of run.workerUrls) {
        try { window.chrome?.webview?.postMessage({ type: "HUHUA_EPISODE_WORKER_CLOSE", url }); } catch (_) {}
      }
    });
    run.sessionId = sessionId;
    sessionSaved = 0;
    sessionFailed = 0;
    episodeSavedFingerprintOwners = new Map();
    cancelTaskBtn.textContent = "🛑 取消当前下载任务";
    cancelTaskBtn.disabled = false;
    
    setStatus(`准备下载 ${episodes.length} 个章节，请勿关闭本窗口...`);
    setEpisodeProgress(0, episodes.length * 4, "准备打开章节页面");
    // WebView2 创建独立页面时不会可靠返回 Chrome tab.id；使用无页面编号的 V2 通道，
    // 由每个章节页自行识别并回传。管理页保持不动，也不再进入单页面宿主刷新流程。
    let result;
    if (window.chrome?.webview) {
      const accepted = await episodeRun.run(chrome.runtime.sendMessage({
        type: "START_EPISODE_DOWNLOAD_V2",
        nativeWorkers: true,
        episodes,
        sessionId: activeSessionId
      }));
      if (!accepted?.ok) throw new Error(accepted?.error || "后台未能接收下载任务");
      result = await episodeRun.run(waitForEpisodeDownloadTask(accepted.sessionId || activeSessionId));
    } else {
      const tabs = await chrome.tabs.query({ url: "https://w2.831xz.com/video-generation/*/*manage*" });
      const tab = tabs.find(t => t.url.includes("clip-manage") || t.url.includes("fragment-manage"));
      if (!tab) throw new Error("请先在 831 动画助手打开片段管理或剪辑管理页面。");
      const accepted = await episodeRun.run(chrome.runtime.sendMessage({
        type: "START_EPISODE_DOWNLOAD",
        episodes,
        sessionId: activeSessionId,
        sourceTabId: tab.id
      }));
      if (!accepted?.ok) throw new Error(accepted?.error || "后台未能接收下载任务");
      result = await episodeRun.run(waitForEpisodeDownloadTask(accepted.sessionId || activeSessionId));
    }
    if (!result?.ok) throw new Error(result?.error || "下载任务被取消或中断");
    
    episodeProgressRows = result.summary || episodeProgressRows;
    EpisodeProgress.render(episodeProgressRows, true);
    const report = await generateDownloadReport(episodeProgressRows, episodes.length);
    const finalSaved = (result.summary || []).reduce((total, item) => total + (Number(item.success) || 0), 0);
    const unavailableCount=(result.summary||[]).reduce((n,r)=>n+(String(r.unavailableMaterials||" ").match(/#\d+-\d+/g)||[]).length,0);
    const finalFailed = (result.summary || []).reduce((total, item) => total + (Number(item.failedFiles) || 0), 0);
    const finalEmptyShots = (result.summary || []).reduce((total, item) => total + String(item.emptyShots || "").split(",").filter((value) => value.trim()).length, 0);
    const failedChapters = (result.summary || []).filter(s =>
      !s.skipped && (s.complete !== true || s.error || s.failedShots || (Number(s.failedFiles) || 0) > 0 ||
      (Number(s.expectedShots) || 0) > (Number(s.completedShots) || 0) ||
      (Number(s.plannedFiles) || 0) > (Number(s.success) || 0)
      )
    );
    const allComplete = failedChapters.length === 0 && result.summary?.length === episodes.length;
    window.huahuaPublishRoughCutDownload?.(episodeProgressRows,'complete',{allComplete,reportFile:report.fileName,requestedCount:episodes.length});
    setStatus(
      allComplete
        ? `全部完成：成功保存 ${finalSaved} 个视频${unavailableCount ? `，另有${unavailableCount}个未生成成功候选已跳过` : ""}${finalEmptyShots ? `，${finalEmptyShots} 个分镜没有内容` : ""}，Excel 校验报告已生成。`
        : `下载结束：最终成功 ${finalSaved} 个，失败 ${finalFailed} 个；发现 ${failedChapters.length} 个异常章节，Excel 报告已生成。`,
      allComplete ? "success" : "error"
    );
  } catch (error) {
    const reason = error?.message || String(error);
    episodeRun?.stop(reason);
    window.huahuaPublishRoughCutDownload?.(episodeProgressRows,'error',{error:reason,allComplete:false});
    const rows = episodes.map((ep, i) => ({ ...(episodeProgressRows[i] || {}),
      title: ep.title || ep.name || `第${i + 1}章`,
      error: episodeProgressRows[i]?.complete ? "" : [episodeProgressRows[i]?.error, reason].filter(Boolean).join("；") }));
    episodeProgressRows = rows;
    EpisodeProgress.render(rows, true);
    try { const report = await generateDownloadReport(rows, episodes.length); window.huahuaPublishRoughCutDownload?.(rows,'error',{reportFile:report.fileName,allComplete:false,error:reason}); setStatus(`${reason}；报告：${report.fileName}`, "error"); }
    catch (reportError) { setStatus(`${reason}；报告写入失败：${reportError.message}，请点击“导出下载报告”重试。`, "error"); }
  } finally {
    episodeDashboardActive = false;
    setBusy(false);
  }
}

downloadSelectedEpisodesBtn.addEventListener("click", () => {
  const selectedIndexes = Array.from(episodeListEl.querySelectorAll('input:checked')).map(el => Number(el.value));
  const selectedEpisodes = selectedIndexes.map(i => scannedEpisodes[i]);
  downloadEpisodes(selectedEpisodes);
});

downloadAllEpisodesBtn.addEventListener("click", () => {
  downloadEpisodes(scannedEpisodes);
});

// --- 全选 / 取消全选 / 区间选择 ---

function getEpisodeCheckboxes() {
  return Array.from(episodeListEl.querySelectorAll('input[type="checkbox"]'));
}

document.querySelector("#selectAll").addEventListener("click", () => {
  getEpisodeCheckboxes().forEach(cb => cb.checked = true);
});

document.querySelector("#deselectAll").addEventListener("click", () => {
  getEpisodeCheckboxes().forEach(cb => cb.checked = false);
});

function extractMainChapterNumber(title) {
  // 匹配 "第1章", "第1-2章", "第 12 章", "第12-3章" 等格式，提取主章节号
  const normalized=String(title||"").normalize("NFKC").trim();
  const numeric = normalized.match(/^(?:第\s*)?(\d+)(?=\s*(?:[-－–—._]|集|章|$))/);
  if (numeric) return Number(numeric[1]);
  const chinese=normalized.match(/^第\s*([零〇一二两兩三四五六七八九十百千]+)\s*[章节集]/);
  if(chinese){const n=globalThis.ScriptParser?.chineseToNumber(chinese[1]);if(Number.isSafeInteger(n)&&n>0)return n;}
  const m = String(title || "").match(/第\s*(\d+)/)
  if (m) return Number(m[1]);
  return -1;
}

document.querySelector("#selectRange").addEventListener("click", () => {
  const start = Number(document.querySelector("#rangeStart").value) || 1;
  const end = Number(document.querySelector("#rangeEnd").value) || start;
  if (start > end) {
    setStatus("起始章节号不能大于结束章节号", "error");
    return;
  }
  const checkboxes = getEpisodeCheckboxes();
  let selectedCount = 0;
  checkboxes.forEach(cb => {
    const idx = Number(cb.value);
    const ep = scannedEpisodes[idx];
    if (!ep) return;
    const mainNum = extractMainChapterNumber(ep.title);
    if (mainNum >= start && mainNum <= end) {
      cb.checked = true;
      selectedCount++;
    } else {
      cb.checked = false;
    }
  });
  setStatus(`已选择 ${selectedCount} 个章节（第${start}章 ~ 第${end}章）`, "success");
});

function sixGroupDataUrlToBlob(dataUrl, contentType = "") {
  const [header, body] = String(dataUrl || "").split(",");
  const mime = contentType || header.match(/^data:([^;]+)/)?.[1] || "application/octet-stream";
  const binary = atob(body || "");
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new Blob([bytes], { type: mime });
}

async function fetchVideoBlobWithSixGroupFallback(url, signal) {
  try {
    const response = await fetch(url, { signal, cache: "no-store", credentials: "include" });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    return await response.blob();
  } catch (firstError) {
    if (firstError?.name === "AbortError") throw firstError;
    const tabs = await chrome.tabs.query({ url: ["*://*.831xz.com/*", "*://831xz.com/*"] });
    const tab = tabs.find((item) => item.active) || tabs[0];
    if (!tab?.id) throw firstError;
    const execution = chrome.scripting.executeScript({
      target: { tabId: tab.id },
      world: "MAIN",
      func: async (targetUrl) => {
        const response = await fetch(targetUrl, { credentials: "include", cache: "no-store" });
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        const blob = await response.blob();
        const dataUrl = await new Promise((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => resolve(reader.result);
          reader.onerror = () => reject(reader.error);
          reader.readAsDataURL(blob);
        });
        return { dataUrl, contentType: response.headers.get("content-type") || blob.type || "" };
      },
      args: [url],
    });
    const result = execution?.[0]?.result;
    if (!result?.dataUrl) throw firstError;
    return sixGroupDataUrlToBlob(result.dataUrl, result.contentType);
  }
}

// 32MB 分块显著减少大视频的 Range 往返次数；仍是流式写盘，断线会提交已收到的字节。
const RESUME_CHUNK_BYTES = 32 * 1024 * 1024;
const SITE_831_RESUME_CHUNK_BYTES = 2 * 1024 * 1024;

function storageGetCompat(key) {
  return new Promise((resolve) => {
    chrome.storage.local.get(key, (value) => {
      void chrome.runtime.lastError;
      resolve(value?.[key] || null);
    });
  });
}

function storageSetCompat(key, value) {
  return new Promise((resolve) => {
    chrome.storage.local.set({ [key]: value }, () => {
      void chrome.runtime.lastError;
      resolve();
    });
  });
}

function resumeKeyFor(item, finalName) {
  const path = [
    activeFolderHandle?.name || "",
    item.category || "",
    item.group || "",
    item.scene || "",
    finalName,
  ].join("/");
  return `huahua-episode-resume-v1:${encodeURIComponent(path)}`;
}

function contentRangeInfo(response) {
  const value = response.headers.get("content-range") || "";
  const match = value.match(/bytes\s+(\d+)-(\d+)\/(\d+|\*)/i);
  if (match) {
    return { start: Number(match[1]), end: Number(match[2]), total: match[3] === "*" ? 0 : Number(match[3]) };
  }
  const unsatisfied = value.match(/bytes\s+\*\/(\d+)/i);
  return { start: 0, end: 0, total: unsatisfied ? Number(unsatisfied[1]) : 0 };
}

function headerAscii(bytes, start, length) {
  let value = "";
  const end = Math.min(bytes.length, start + length);
  for (let index = start; index < end; index += 1) value += String.fromCharCode(bytes[index]);
  return value;
}

async function validateSavedVideoFile(file, declaredContentType = "") {
  if (!file || Number(file.size) < 12) throw new Error("下载结果为空或过小，不是有效视频");
  const headerBuffer = await file.slice(0, Math.min(file.size, 4096)).arrayBuffer();
  const bytes = new Uint8Array(headerBuffer);
  const prefix = headerAscii(bytes, 0, Math.min(bytes.length, 256)).replace(/^\uFEFF/, "").trimStart().toLowerCase();
  const contentType = String(declaredContentType || "").toLowerCase();
  if (/text\/html|application\/json|text\/plain|application\/(?:x-)?mpegurl/.test(contentType)
    || prefix.startsWith("<!doctype") || prefix.startsWith("<html") || prefix.startsWith("<?xml")
    || prefix.startsWith("{") || prefix.startsWith("[") || prefix.startsWith("#extm3u")) {
    throw new Error("服务器返回了网页、接口错误或播放列表，不是原视频文件");
  }

  const boxHeader = headerAscii(bytes, 0, Math.min(bytes.length, 512));
  if (boxHeader.includes("ftyp") || boxHeader.includes("styp") || boxHeader.includes("moov") || boxHeader.includes("mdat")) {
    return { format: "mp4", size: file.size };
  }
  if (bytes[0] === 0x1a && bytes[1] === 0x45 && bytes[2] === 0xdf && bytes[3] === 0xa3) {
    return { format: "webm", size: file.size };
  }
  if (headerAscii(bytes, 0, 3) === "FLV") return { format: "flv", size: file.size };
  if (headerAscii(bytes, 0, 4) === "OggS") return { format: "ogg", size: file.size };
  if (headerAscii(bytes, 0, 4) === "RIFF" && headerAscii(bytes, 8, 4) === "AVI ") {
    return { format: "avi", size: file.size };
  }
  if (bytes[0] === 0x00 && bytes[1] === 0x00 && bytes[2] === 0x01 && (bytes[3] === 0xba || bytes[3] === 0xb3)) {
    return { format: "mpeg", size: file.size };
  }
  // 个别对象存储会隐藏容器签名，但会给出可信 video/*；保留大于 1KB 的原始视频响应。
  if (contentType.startsWith("video/") && file.size >= 1024) return { format: "video", size: file.size };
  throw new Error("视频文件头校验失败，已拒绝保存损坏或伪装文件");
}

async function resetInvalidVideoFile(fileHandle, resumeKey, item, total = 0) {
  try {
    const writable = await fileHandle.createWritable();
    await writable.truncate(0);
    await writable.close();
  } finally {
    await storageSetCompat(resumeKey, {
      url: item.url, identity: episodeVideoIdentity(item.url), size: 0, total: Number(total) || 0, complete: false, updatedAt: Date.now(),
    });
  }
}

async function writeResponseStream(fileHandle, response, startOffset, onProgress = () => {}) {
  const writable = await fileHandle.createWritable({ keepExistingData: startOffset > 0 });
  let written = startOffset;
  try {
    if (startOffset <= 0) await writable.truncate(0);
    await writable.seek(startOffset);
    if (!response.body) {
      const buffer = await response.arrayBuffer();
      await writable.write(buffer);
      written += buffer.byteLength;
      onProgress(buffer.byteLength);
    } else {
      const reader = response.body.getReader();
      // 合并网络小片段，避免每个 16/64KB 包都跨进程写一次磁盘。
      // 固定 1MB 内存上限；读流中断时也先提交尚未满块的已接收字节。
      const buffer = new Uint8Array(1024 * 1024);
      let buffered = 0;
      const flush = async () => {
        if (!buffered) return;
        await writable.write(buffer.subarray(0, buffered));
        written += buffered;
        buffered = 0;
      };
      try {
        while (true) {
          let packet;
          try { packet = await reader.read(); }
          catch (error) { await flush(); throw error; }
          if (packet.done) break;
          const value = packet.value;
          if (!value?.byteLength) continue;
          onProgress(value.byteLength);
          for (let position = 0; position < value.byteLength;) {
            const count = Math.min(buffer.length - buffered, value.byteLength - position);
            buffer.set(value.subarray(position, position + count), buffered);
            buffered += count;
            position += count;
            if (buffered === buffer.length) await flush();
          }
        }
        await flush();
      } finally {
        try { await reader.cancel(); } catch (_) {}
        try { reader.releaseLock(); } catch (_) {}
      }
    }
    await writable.close();
    return written;
  } catch (error) {
    // close 会提交已经写好的字节，使网络中断或程序重开后仍可从这里续传。
    try { await writable.close(); } catch (_) {}
    throw error;
  }
}

async function saveVideoToDiskResumably(item, fileHandle, finalName) {
  const run = item._episodeRun;
  run?.assertActive();
  const resumeKey = resumeKeyFor(item, finalName);
  const previous = await storageGetCompat(resumeKey);
  const currentIdentity = episodeVideoIdentity(item.url);
  const previousIdentity = String(previous?.identity || episodeVideoIdentity(previous?.url || ""));
  const sameResource = Boolean(currentIdentity && previousIdentity && currentIdentity === previousIdentity);
  let currentFile = await fileHandle.getFile();
  let offset = sameResource ? currentFile.size : 0;

  if (sameResource && previous.complete && Number(previous.size) === currentFile.size) {
    try {
      const validation = await validateSavedVideoFile(currentFile, previous.contentType || "");
      return { resumed: currentFile.size > 0, skippedComplete: true, bytes: currentFile.size, format: validation.format };
    } catch (error) {
      await resetInvalidVideoFile(fileHandle, resumeKey, item, previous.total);
      currentFile = await fileHandle.getFile();
      offset = 0;
    }
  }

  if (offset === 0 && currentFile.size > 0) {
    const writable = await fileHandle.createWritable();
    await writable.truncate(0);
    await writable.close();
    currentFile = await fileHandle.getFile();
  }
  await storageSetCompat(resumeKey, { url: item.url, identity: currentIdentity, size: offset, complete: false, updatedAt: Date.now() });

  let total = Number(sameResource ? previous?.total : 0) || 0;
  let usedRange = offset > 0;
  let declaredContentType = String(sameResource ? previous?.contentType || "" : "");
  const chunkBytes = new URL(item.url).hostname === "w2.831xz.com" ? SITE_831_RESUME_CHUNK_BYTES : RESUME_CHUNK_BYTES;
  while (!total || offset < total) {
    run?.assertActive();
    const end = offset + chunkBytes - 1;
    const controller = new AbortController();
    run?.controllers.add(controller);
    let received = offset;
    let timer = 0;
    const resetIdleTimer = () => {
      clearTimeout(timer);
      timer = setTimeout(() => controller.abort(), 45000);
    };
    resetIdleTimer();
    let response;
    try {
      response = await fetch(item.url, {
        signal: controller.signal,
        cache: "no-store",
        credentials: "include",
        headers: { Range: `bytes=${offset}-${end}` },
      });
      resetIdleTimer();
      if (response.status === 416) {
        const info = contentRangeInfo(response);
        if (info.total && info.total === offset) {
          total = info.total;
          break;
        }
        throw new Error("服务器拒绝续传范围");
      }
      if (!response.ok) throw new Error(`HTTP ${response.status}`);

      const responseContentType = String(response.headers.get("content-type") || "").toLowerCase();
      if (/text\/html|application\/json|text\/plain|application\/(?:x-)?mpegurl/.test(responseContentType)
        || /\.m3u8(?:[?#]|$)/i.test(item.url)) {
        throw new Error("服务器没有返回原视频，而是返回了网页、错误信息或播放列表");
      }
      if (responseContentType) declaredContentType = responseContentType;

      const info = contentRangeInfo(response);
      if (response.status === 206) {
        if (info.start !== offset) throw new Error(`续传位置不一致（需要 ${offset}，返回 ${info.start}）`);
        total = info.total || total;
        usedRange = usedRange || offset > 0;
      } else {
        // 少数存储服务不支持 Range：安全地从头流式覆盖，仍避免整段视频进入内存。
        offset = 0;
        total = Number(response.headers.get("content-length")) || 0;
        usedRange = false;
      }

      received = offset;
      offset = await writeResponseStream(fileHandle, response, offset, bytes => {
        run?.assertActive();
        received += Number(bytes) || 0;
        if (run?.advance(`bytes:${item.businessKey || item.filename}`, received)
            && Date.now() - (run.lastByteNotice || 0) >= 1000) {
          run.lastByteNotice = Date.now();
          chrome.runtime.sendMessage({ type: "EPISODE_TRANSFER_PROGRESS", sessionId: run.sessionId }).catch(() => {});
        }
        resetIdleTimer();
      });
      run?.assertActive();
      await storageSetCompat(resumeKey, {
        url: item.url, identity: currentIdentity, size: offset, total, complete: false, contentType: declaredContentType, updatedAt: Date.now(),
      });
      if (response.status !== 206) break;
      if (total && offset >= total) break;
    } catch (error) {
      const actualSize = (await fileHandle.getFile()).size;
      await storageSetCompat(resumeKey, {
        url: item.url, identity: currentIdentity, size: actualSize, total, complete: false, contentType: declaredContentType, updatedAt: Date.now(),
      });
      const idle = error?.name === "AbortError";
      const disconnected = error?.name === "TypeError" && String(error.message).includes("Failed to fetch");
      run?.assertActive();
      // 有效的 206 响应已提交新字节时，继续当前文件，避免把有进展的断流计作整文件失败。
      if (response?.status === 206 && (idle || disconnected) && actualSize > offset && (!total || actualSize <= total)) {
        offset = actualSize;
        usedRange = true;
        continue;
      }
      if (idle) throw new Error("连续45秒没有收到下载数据，已保存断点并准备重试");
      if (disconnected) throw new Error("831原视频连接中断，已保留下载断点");
      throw error;
    } finally {
      clearTimeout(timer);
      run?.controllers.delete(controller);
    }
  }

  run?.assertActive();
  const finalFile = await fileHandle.getFile();
  const finalSize = finalFile.size;
  if (total && finalSize !== total) throw new Error(`文件大小校验失败（${finalSize}/${total}）`);
  let validation;
  try {
    validation = await validateSavedVideoFile(finalFile, declaredContentType);
  } catch (error) {
    await resetInvalidVideoFile(fileHandle, resumeKey, item, total);
    throw error;
  }
  await storageSetCompat(resumeKey, {
    url: item.url, identity: currentIdentity, size: finalSize, total: total || finalSize, complete: true,
    contentType: declaredContentType, format: validation.format, updatedAt: Date.now(),
  });
  return { resumed: usedRange, skippedComplete: false, bytes: finalSize, format: validation.format };
}

async function fingerprintSavedVideoFile(file) {
  const sampleSize = 256 * 1024;
  const head = await file.slice(0, Math.min(file.size, sampleSize)).arrayBuffer();
  const tailStart = Math.max(0, file.size - sampleSize);
  const tail = await file.slice(tailStart, file.size).arrayBuffer();
  const combined = new Uint8Array(head.byteLength + tail.byteLength + 16);
  combined.set(new Uint8Array(head), 0);
  combined.set(new Uint8Array(tail), head.byteLength);
  const view = new DataView(combined.buffer);
  view.setBigUint64(combined.byteLength - 16, BigInt(file.size), true);
  view.setBigUint64(combined.byteLength - 8, BigInt(tailStart), true);
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", combined));
  return `${file.size}:${[...digest].map((value) => value.toString(16).padStart(2, "0")).join("")}`;
}

async function rejectCrossShotDuplicate(item, saveResult) {
  if (item?.category !== "剧集下载" || !item?.businessKey || !saveResult?.contentFingerprint) return;
  const owner = episodeSavedFingerprintOwners.get(saveResult.contentFingerprint);
  if (!owner || owner === item.businessKey) {
    episodeSavedFingerprintOwners.set(saveResult.contentFingerprint, item.businessKey);
    return;
  }
  await resetInvalidVideoFile(saveResult.fileHandle, saveResult.resumeKey, item, saveResult.bytes || 0);
  const error = new Error(`检测到视频内容与 ${owner.replace(/\|/g, "-")} 完全重复，已拒绝把旧分镜充当当前文件`);
  error.code = "EPISODE_CROSS_SHOT_DUPLICATE";
  throw error;
}

async function saveItemToDisk(item) {
  item._episodeRun?.assertActive();
  if (!activeFolderHandle) throw new Error("无文件夹权限");

  const extMatch = item.url.match(/\.([a-z0-9]+)(?:[?#]|$)/i);
  const ext = item.forcedExtension || (extMatch ? extMatch[1]
    : (item.category === "剧集下载" || item.url.includes("mp4") ? "mp4" : "png"));
  const fileName = `${item.filename}.${ext}`;

  // 分类目录内的图片统一平铺保存；角色和场景不再创建名称子目录。
  let targetFolder = activeFolderHandle;
  if (!item.direct && item.category) {
    targetFolder = await targetFolder.getDirectoryHandle(item.category, { create: true });
  }
  const flatImageCategories = new Set(["角色管理", "道具管理", "生物管理", "场景管理"]);
  if (!item.direct && item.group && !flatImageCategories.has(item.category)) {
    targetFolder = await targetFolder.getDirectoryHandle(item.group, { create: true });
  }
  if (!item.direct && item.scene) {
    targetFolder = await targetFolder.getDirectoryHandle(item.scene, { create: true });
  }
  
  // 六组参考下载器使用固定命名并覆盖同名文件；其他素材仍保留原防覆盖逻辑。
  let finalName = fileName;
  let reservations = assetFileReservations.get(activeFolderHandle);
  if (!reservations) { reservations = new Set(); assetFileReservations.set(activeFolderHandle, reservations); }
  const reservationPrefix = `${item.direct ? '' : item.category || ''}|${item.direct || flatImageCategories.has(item.category) ? '' : item.group || ''}|${item.direct ? '' : item.scene || ''}|`;
  for (let index = 2; !item.overwrite && index < 10000; index++) {
    const key = (reservationPrefix + finalName).toLowerCase();
    try {
      // Reserve before the async existence check: concurrent image writers may
      // otherwise choose the same suffix when old files already exist.
      if (reservations.has(key)) throw Object.assign(new Error('reserved'), { name: 'ReservedName' });
      reservations.add(key);
      await targetFolder.getFileHandle(finalName);
    } catch (error) {
      if (error?.name === "NotFoundError") break;
      if (error?.name !== 'ReservedName') throw error;
    }
      const dot = fileName.lastIndexOf(".");
      finalName = dot > 0
        ? `${fileName.slice(0, dot)} (${index})${fileName.slice(dot)}`
        : `${fileName} (${index})`;
      if (index === 9999) throw new Error('同名文件过多，请选择新的保存目录');
  }
  const isVideo = item.category === "剧集下载" ||
    /^(mp4|webm|mov|avi|mkv|flv|m4v)$/i.test(ext);
  if (isVideo) {
    const fileHandle = await targetFolder.getFileHandle(finalName, { create: true });
    // 视频按 32MB Range 流式写盘，不再先把整个 Blob 堆在内存中；断线会提交已接收字节作为断点。
    const result = await saveVideoToDiskResumably(item, fileHandle, finalName);
    const savedFile = await fileHandle.getFile();
    return {
      ...result,
      fileHandle,
      resumeKey: resumeKeyFor(item, finalName),
      contentFingerprint: await fingerprintSavedVideoFile(savedFile),
    };
  }

  // Validate the original bytes before creating any output file.
  let blob = null;
  let lastError = null;
  for (let attempt = 1; attempt <= 2; attempt += 1) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 30000);
    try {
      const candidate = await fetchVideoBlobWithSixGroupFallback(item.url, controller.signal);
      await validateAssetImage(candidate);
      blob = candidate;
      break;
    } catch (error) {
      lastError = error?.name === "AbortError" ? new Error("网络响应超过30秒") : error;
      if (attempt < 2) await new Promise((resolve) => setTimeout(resolve, 800));
    } finally {
      clearTimeout(timer);
    }
  }
  if (!blob) throw lastError || new Error("文件下载失败");
  const fileHandle = await targetFolder.getFileHandle(finalName, { create: true });
  const writable = await fileHandle.createWritable();
  try {
    await writable.write(blob);
    await writable.close();
    const saved = await fileHandle.getFile();
    if (saved.size !== blob.size) throw new Error("图片写入不完整");
    const digest = async value => Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', await value.arrayBuffer()))).join(',');
    if (await digest(saved) !== await digest(blob)) throw new Error("图片写入校验失败");
  } catch (error) {
    try { await writable.abort(); } catch (_) {}
    throw error;
  }
}

async function validateAssetImage(blob) {
  if (!blob?.size || /text\/|application\/json/i.test(blob.type || '')) throw new Error('原图返回空内容或错误页面');
  let bitmap;
  try { bitmap = await createImageBitmap(blob); }
  catch (_) { throw new Error('原图损坏或未下载完整'); }
  try {
    if (Math.max(bitmap.width, bitmap.height) < 512) throw new Error('图片不足512像素，已拒绝保存小图，请先在831生成高清原图');
  } finally { bitmap.close(); }
}

function csvCell(value) {
  return `"${String(value ?? "").replace(/"/g, '""')}"`;
}

async function generateDownloadReport(summary, requestedCount) {
  const now = new Date();
  const rows = [["章节名称", "校验状态", "应有分镜数", "已识别分镜数", "应有原视频数", "实际保存视频数", "保存失败数", "没有内容的分镜", "缺失分镜", "缺失原视频", "错误原因", "生成时间", "未生成成功候选（不计入可下载数）"]];
  let abnormalCount = 0;

  summary.forEach(item => {
    const expectedShots = Number(item.expectedShots) || 0;
    const completedShots = Number(item.completedShots) || 0;
    const expectedVideos = Number(item.expectedVideos) || Number(item.plannedFiles) || 0;
    const completedVideos = Number(item.success) || 0;
    const failedFiles = Number(item.failedFiles) || 0;
    const skipped = Boolean(item.skipped);
    const emptyShots = String(item.emptyShots || "").trim();
    const abnormal = !skipped && Boolean(item.complete !== true || item.error || item.failedShots || item.failedMaterials
      || failedFiles > 0 || expectedShots > completedShots || expectedVideos > completedVideos);
    if (abnormal) abnormalCount += 1;
    rows.push([
      item.title,
      skipped ? "已跳过" : (abnormal ? "异常" : (emptyShots ? "完成（部分分镜没有内容）" : "完成")),
      expectedShots,
      completedShots,
      Number(item.expectedVideos) || Number(item.plannedFiles) || 0,
      Number(item.success) || 0,
      failedFiles,
      emptyShots ? `#${emptyShots.replace(/\s*,\s*/g, "、#")}` : "",
      item.failedShots ? `#${item.failedShots}` : "",
      item.failedMaterials || "",
      item.error || item.skipReason || "",
      now.toLocaleString(),
      item.unavailableMaterials || ""
    ]);
  });

  const allComplete = summary.length === requestedCount && abnormalCount === 0;
  rows.unshift(["总体结论", allComplete ? "全部完成" : `存在异常：${abnormalCount} 个章节`, "请求章节数", requestedCount, "完成记录数", summary.length, "", "", "", "", "", now.toLocaleString()]);
  const csv = "\uFEFF" + rows.map(row => row.map(csvCell).join(",")).join("\r\n");
  const stamp = `${now.getFullYear()}${String(now.getMonth() + 1).padStart(2, "0")}${String(now.getDate()).padStart(2, "0")}_${String(now.getHours()).padStart(2, "0")}${String(now.getMinutes()).padStart(2, "0")}${String(now.getSeconds()).padStart(2, "0")}`;
  const fileName = `剧集下载错误分析报告_${stamp}.xlsx`;

  lastEpisodeReport = { csv, fileName };
  document.getElementById('exportEpisodeReport').hidden = false;
  storageSetCompat('huahua831LastDownloadReportV1', lastEpisodeReport).catch(() => {});
  if (activeFolderHandle) {
    const fileHandle = await activeFolderHandle.getFileHandle(fileName, { create: true });
    const writable = await fileHandle.createWritable();
    await writable.write(EpisodeReport.toBlob(lastEpisodeReport));
    await writable.close();
  } else {
    const url = URL.createObjectURL(EpisodeReport.toBlob(lastEpisodeReport));
    const a = document.createElement("a");
    a.href = url;
    a.download = fileName;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  }
  return { allComplete, abnormalCount, fileName };
}

async function saveItemsConcurrently(sourceItems, workerLimit = 6) {
  const counts = new Map();
  const items = (sourceItems || []).map((item) => {
    const key = `${item.category || ""}|${item.group || ""}|${item.scene || ""}|${item.filename || "未命名"}`;
    const count = (counts.get(key) || 0) + 1;
    counts.set(key, count);
    return count === 1 ? item : { ...item, filename: `${item.filename || "未命名"}_${count}` };
  });
  let countSaved = 0;
  const failures = [], savedItems = [];
  let nextItem = 0;
  // 流式写盘后内存占用与文件大小无关，适度提高并发以吃满普通办公网络。
  const workers = Array.from({ length: Math.min(Math.max(1, Number(workerLimit) || 1), items.length) }, async () => {
    while (nextItem < items.length) {
      const itemIndex = nextItem++;
      const item = items[itemIndex];
      let saved = false;
      let lastError = null;
      let saveResult = null;
      for (let attempt = 1; attempt <= 3 && !saved; attempt += 1) {
        item._episodeRun?.assertActive();
        try {
          setStatus(`正在下载 ${item.category || item.group || "资产"}：${itemIndex + 1}/${items.length}`);
          saveResult = await saveItemToDisk(item);
          item._episodeRun?.assertActive();
          await rejectCrossShotDuplicate(item, saveResult);
          saved = true;
        } catch (error) {
          lastError = error;
          if (error?.code === "EPISODE_CROSS_SHOT_DUPLICATE") break;
          if (attempt < 3) await new Promise((resolve) => setTimeout(resolve, 500 * attempt));
        }
      }
      if (saved) {
        countSaved++;savedItems.push(item);
        const progressLabel = saveResult?.resumed || saveResult?.skippedComplete
          ? `断点续传完成：${countSaved}/${items.length}`
          : `正在下载资产：${countSaved}/${items.length}`;
        setEpisodeProgress(countSaved, items.length, progressLabel);
      } else {
        item._episodeRun?.assertActive();
        failures.push({ filename: item.filename, reason: lastError?.message || String(lastError) });
        setStatus(`${item.filename} 连续重试后仍下载失败，其他文件继续处理。`, "error");
        console.error("Save error:", lastError);
      }
    }
  });
  await Promise.all(workers);
  return { completed: countSaved, failures, savedItems };
}

async function saveItemsSequentially(sourceItems) {
  return saveItemsConcurrently(sourceItems, 1);
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type === "CLOSE_831_EPISODE_WORKER" && window.chrome?.webview && message.sessionId === activeSessionId) {
    window.chrome.webview.postMessage({ type: "HUHUA_EPISODE_WORKER_CLOSE", url: message.url });
    sendResponse({ ok: true }); return false;
  }
  if (message?.type === "OPEN_831_EPISODE_WORKER" && window.chrome?.webview && message.sessionId === activeSessionId) {
    if (episodeRun?.stopped) { sendResponse({ ok: false, error: episodeRun.reason }); return false; }
    episodeRun?.workerUrls.add(message.url);
    const requestId = crypto.randomUUID();
    const timer = setTimeout(() => { nativeEpisodeRequests.delete(requestId); sendResponse({ ok: false, error: "后台页面创建超时" }); }, 60000);
    nativeEpisodeRequests.set(requestId, value => { clearTimeout(timer); sendResponse(value); });
    window.chrome.webview.postMessage({ type: "HUHUA_EPISODE_WORKER_OPEN", requestId, url: message.url });
    return true;
  }
  if (message?.type === "BATCH_PROGRESS") {
    if (episodeRun?.stopped) return false;
    if (message.total) setEpisodeProgress(message.current, message.total, message.text);
    if (message.text) setStatus(message.text);
    return false;
  }
  if (message?.type === "STREAM_831_ITEMS") {
    if (!activeSessionId || message.sessionId !== activeSessionId) {
       return false;
    }
    
    const run = episodeRun;
    if (run?.stopped) { sendResponse({ ok: false, error: run.reason }); return false; }
    (async () => {
      try {
        // 分镜仍顺序识别；已确认地址按固定文件名以 3 路流式落盘。
        // 每章等待全部写盘确认后再推进，避免长项目累积下载队列。
        const written = await saveItemsConcurrently((message.items || []).map(item => ({ ...item, _episodeRun: run })), 3);
        run?.assertActive();
        sessionSaved += written.completed;
        sessionFailed += written.failures.length;
        sendResponse({ ok: true, completed: written.completed, failures: written.failures });
      } catch (error) {
        sendResponse({ ok: false, error: error.message });
      }
    })();
    return true;
  }
});

if (window.chrome?.webview) window.chrome.webview.addEventListener('message', event => {
  const message = event.data;
  if (message?.type !== 'HUHUA_EPISODE_WORKER_OPENED') return;
  const callback = nativeEpisodeRequests.get(message.requestId);
  nativeEpisodeRequests.delete(message.requestId); callback?.(message);
});
document.getElementById('exportEpisodeReport').addEventListener('click', async () => {
  const report = lastEpisodeReport || await storageGetCompat('huahua831LastDownloadReportV1');
  if (!report?.csv) return setStatus('暂无下载报告', 'error');
  try {
    await ensureFolderPermission(true);
    const fileName = EpisodeReport.fileName(report);
    const handle = await activeFolderHandle.getFileHandle(fileName, { create: true });
    const writer = await handle.createWritable(); await writer.write(EpisodeReport.toBlob(report)); await writer.close();
    setStatus(`报告已保存：${fileName}`, 'success');
  } catch (error) { setStatus(`报告保存失败：${error.message}`, 'error'); }
});
