const CATEGORY_DEFS = [
  { key: "character", label: "角色", routeHint: "character-manage" },
  { key: "background", label: "场景", routeHint: "scene-manage" },
  { key: "prop", label: "道具", routeHint: "props-manage" },
  { key: "creature", label: "生物", routeHint: "creature-manage", aliases: ["biology", "animal", "monster"] },
];

function wait(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function throwIfEpisodeDownloadCancelled() {
  if (typeof window !== "undefined" && window.__huahuaEpisodeCancelRequested) {
    throw new Error("用户取消了剧集下载任务");
  }
}

function getEpisodeCardClickTargets(card, label, ownerDocument = document, mode = "material") {
  const targets = [];
  const add = (element) => {
    if (element && !targets.includes(element)) targets.push(element);
  };
  if (!card) return targets;
  const visual = card.querySelector?.("video, img, [style*='background-image']");
  if (mode === "shot") {
    // 底部分镜卡的标题/正文和悬浮按钮会打开“修改分镜”。只允许点击缩略图
    // 或视频预览本身；其外层容器仅在确实包住预览且没有编辑语义时作为备用。
    add(visual);
    let visualParent = visual?.parentElement;
    for (let depth = 0; visualParent && visualParent !== card && depth < 2; depth += 1, visualParent = visualParent.parentElement) {
      const marker = `${visualParent.className || ""} ${visualParent.getAttribute?.("title") || ""} ${visualParent.getAttribute?.("aria-label") || ""} ${visualParent.textContent || ""}`;
      if (!/修改分镜|编辑|edit|pencil/i.test(marker)) add(visualParent);
    }
    // 尚未生成视频的分镜经常只有一块空白预览区，没有 img/video 节点。
    // 旧逻辑会因此找不到任何可点击目标，并在同一分镜重试到整章超时。
    // 使用卡片上半部预览区的命中元素作为兜底；明确排除按钮、输入框和编辑语义，
    // 既能选中空分镜，又不会误开“修改分镜”弹窗。
    if (!targets.length) {
      try {
        const rect = card.getBoundingClientRect();
        const x = rect.left + Math.max(1, rect.width) * 0.5;
        const y = rect.top + Math.min(Math.max(24, rect.height * 0.32), Math.max(24, rect.height - 24));
        let candidate = ownerDocument.elementFromPoint?.(x, y);
        if (candidate && card.contains(candidate)) {
          const marker = `${candidate.tagName || ""} ${candidate.className || ""} ${candidate.getAttribute?.("title") || ""} ${candidate.getAttribute?.("aria-label") || ""} ${candidate.textContent || ""}`;
          if (!/^(?:BUTTON|INPUT|TEXTAREA|SELECT)$/i.test(candidate.tagName || "")
              && !/修改分镜|编辑|edit|pencil|删除|delete/i.test(marker)) add(candidate);
        }
      } catch {}
    }
    return targets;
  }
  try { add(card.querySelector(":scope > div.group")); } catch {}
  add(card.children?.[1]);
  if (visual) {
    try {
      const rect = visual.getBoundingClientRect();
      if (rect.width > 1 && rect.height > 1) {
        add(ownerDocument.elementFromPoint?.(rect.left + rect.width / 2, rect.top + rect.height / 2));
      }
    } catch {}
    add(visual);
  }
  add(label);
  add(card);
  return targets;
}

function dispatchEpisodeCardClick(element) {
  if (!element) return false;
  let rect = { left: 0, top: 0, width: 1, height: 1 };
  try { rect = element.getBoundingClientRect() || rect; } catch {}
  const clientX = Math.round(rect.left + Math.max(1, rect.width) / 2);
  const clientY = Math.round(rect.top + Math.max(1, rect.height) / 2);
  const mouseOptions = { bubbles: true, cancelable: true, composed: true, view: window, button: 0, buttons: 1, clientX, clientY };
  try {
    if (typeof PointerEvent === "function") {
      element.dispatchEvent(new PointerEvent("pointerdown", { ...mouseOptions, pointerId: 1, pointerType: "mouse", isPrimary: true }));
    }
    element.dispatchEvent(new MouseEvent("mousedown", mouseOptions));
    if (typeof PointerEvent === "function") {
      element.dispatchEvent(new PointerEvent("pointerup", { ...mouseOptions, buttons: 0, pointerId: 1, pointerType: "mouse", isPrimary: true }));
    }
    element.dispatchEvent(new MouseEvent("mouseup", { ...mouseOptions, buttons: 0 }));
    element.dispatchEvent(new MouseEvent("click", { ...mouseOptions, buttons: 0 }));
    return true;
  } catch {
    try { element.click(); return true; } catch { return false; }
  }
}

function closeAccidentalEpisodeEditDialog(ownerDocument = document) {
  let dialogs = [];
  try {
    dialogs = [...ownerDocument.querySelectorAll("[role='dialog'], .ant-modal, .el-dialog, [class*='modal-content']")];
  } catch {}
  const dialog = dialogs.find((candidate) => {
    const text = String(candidate?.innerText || candidate?.textContent || "").replace(/\s+/g, " ");
    if (!text.includes("修改分镜")) return false;
    try {
      const rect = candidate.getBoundingClientRect();
      return rect.width > 20 && rect.height > 20;
    } catch { return true; }
  });
  if (!dialog) return false;
  let controls = [];
  try { controls = [...dialog.querySelectorAll("button, [role='button']")]; } catch {}
  const accessible = (node) => `${node?.getAttribute?.("aria-label") || ""} ${node?.getAttribute?.("title") || ""} ${node?.textContent || ""}`.trim();
  const closeControl = controls.find((node) => /^(?:关闭|close|×|✕|✖)$/i.test(accessible(node)))
    || controls.find((node) => /取消/.test(accessible(node)));
  if (!closeControl || /确定|保存/.test(accessible(closeControl))) return false;
  dispatchEpisodeCardClick(closeControl);
  return true;
}

function hasEpisodeSelectionMarker(node) {
  if (!node) return false;
  const state = String(node.getAttribute?.("data-state") || "").toLowerCase();
  const marker = String(node.className || "").toLowerCase();
  if (node.getAttribute?.("aria-selected") === "true" || node.getAttribute?.("aria-current") === "true") return true;
  if (/^(selected|active|checked|current)$/.test(state)) return true;
  if (/(^|\s)(selected|active)(\s|$)|border-(?:blue|primary)(?:-|\s|$)|ring-(?:blue|primary)(?:-|\s|$)|bg-blue-50/.test(marker)) return true;
  try {
    const style = getComputedStyle(node);
    const width = Math.max(Number.parseFloat(style.borderTopWidth) || 0, Number.parseFloat(style.outlineWidth) || 0);
    const color = `${style.borderTopColor || ""} ${style.outlineColor || ""}`;
    const matches = [...color.matchAll(/rgba?\(\s*(\d+)\D+(\d+)\D+(\d+)/gi)];
    if (width > 0 && matches.some((match) => {
      const red = Number(match[1]), green = Number(match[2]), blue = Number(match[3]);
      return blue >= 140 && blue >= red + 35 && blue >= green + 15;
    })) return true;
  } catch {}
  return false;
}

function isEpisodeCardExplicitlySelected(element) {
  if (!element) return false;
  for (let node = element, depth = 0; node && depth < 7; node = node.parentElement, depth += 1) {
    if (hasEpisodeSelectionMarker(node)) return true;
  }
  return false;
}

function isEpisodeShotSelected(card, label, ownerDocument = document) {
  if (!card) return false;
  // 只检查卡片本身以及缩略图到卡片之间的真实选择容器。旧逻辑扫描全部后代，
  // 标题角标、视频标签等任一蓝色子元素都可能被误判成“当前分镜已选中”，
  // 从而把 #3 尚未切换完的素材当成 #4 保存。
  const nodes = [card];
  const visual = card.querySelector?.("video, img, [style*='background-image']");
  for (let node = visual, depth = 0; node && depth < 6; node = node.parentElement, depth += 1) {
    if (!nodes.includes(node)) nodes.push(node);
    if (node === card) break;
  }
  getEpisodeCardClickTargets(card, label, ownerDocument, "shot").forEach((candidate) => {
    for (let node = candidate, depth = 0; node && depth < 4; node = node.parentElement, depth += 1) {
      if (!nodes.includes(node)) nodes.push(node);
      if (node === card) break;
    }
  });
  return nodes.some((node) => hasEpisodeSelectionMarker(node));
}

function isEpisodeMaterialSnapshotFullyMounted(snapshot) {
  const count = Number(snapshot?.materialCount);
  const cards = snapshot?.cards || [];
  return count > 0 && cards.length === count
    && new Set(cards.map((card) => card.key).filter(Boolean)).size === count;
}

function isEpisodeMaterialSnapshotEmpty(snapshot) {
  return Boolean(snapshot?.panel && snapshot?.emptyEvidence === true && !(snapshot?.cards?.length));
}

function isEpisodeShotPanelConfirmed(beforeSnapshot, currentSnapshot, wasSelected, targetSelected, allowStableEmpty = false) {
  const beforeFingerprint = String(beforeSnapshot?.fingerprint || "");
  const currentFingerprint = String(currentSnapshot?.fingerprint || "");
  const changedPanel = Boolean(currentFingerprint && currentFingerprint !== beforeFingerprint);
  const beforeFirstCard = beforeSnapshot?.cards?.[0]?.card || null;
  const currentFirstCard = currentSnapshot?.cards?.[0]?.card || null;
  const replacedPanelCard = Boolean(currentFirstCard && beforeFirstCard && currentFirstCard !== beforeFirstCard);
  const beforePlayer = String(beforeSnapshot?.playerSignature || "");
  const currentPlayer = String(currentSnapshot?.playerSignature || "");
  const changedPlayer = Boolean(currentPlayer && currentPlayer !== beforePlayer);
  return Boolean(targetSelected && (wasSelected || changedPanel || replacedPanelCard || changedPlayer || allowStableEmpty));
}

function getEpisodeCapturedEntryBinding(entry, material, shotNumber, clickWallTime, beforeCaptureKeys = new Set()) {
  const materialTime = String(material?.time || "").replace("T", " ").trim();
  const materialThumb = String(material?.thumbnail || "").split(/[?#]/)[0].split("/").pop() || "";
  const metaText = `${entry?.key || ""}|${entry?.path || ""}|${Object.values(entry?.meta || {}).join("|")}`;
  const normalizedMeta = metaText.replace(/T/g, " ");
  const timeMatch = Boolean(materialTime && normalizedMeta.includes(materialTime));
  const thumbMatch = Boolean(materialThumb && normalizedMeta.includes(materialThumb));
  const explicitOrders = [entry?.meta?.sortIndex, entry?.meta?.sort, entry?.meta?.order, entry?.meta?.index]
    .map((value) => Number(value)).filter(Number.isFinite);
  // 序号只作为加分，不能单独绑定：单条数据无法可靠判断接口使用 0 基还是 1 基。
  const shotMatch = explicitOrders.some((value) => value === shotNumber)
    || new RegExp(`(?:分镜|镜头|#)\\s*${shotNumber}(?:[^0-9]|$)`, "i")
      .test(`${entry?.meta?.name || ""}|${entry?.meta?.title || ""}`);
  const identity = String(entry?.identity || `${entry?.url || ""}|${entry?.source || ""}|${entry?.path || ""}|${JSON.stringify(entry?.meta || {})}`);
  const isNew = !beforeCaptureKeys.has(identity);
  const recent = Number(entry?.at) >= Number(clickWallTime || 0) - 100;
  const source = String(entry?.source || "").toLowerCase();
  const trustedMediaEvent = /^(?:media-|(?:fetch|xhr)-video-response|performance-(?:video|media))/.test(source);
  const cardBound = timeMatch || thumbMatch;
  const clickedMediaEvent = isNew && recent && trustedMediaEvent;
  return { admitted: cardBound || clickedMediaEvent, timeMatch, thumbMatch, shotMatch, clickedMediaEvent, identity };
}

function episodeVideoResourceIdentity(rawUrl) {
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
    return `${url.protocol.toLowerCase()}//${url.host.toLowerCase()}${url.pathname}${query ? `?${query}` : ""}`;
  } catch {
    return String(rawUrl || "");
  }
}

function chooseUniqueEpisodeVideoCandidates(rows) {
  const byIdentity = new Map();
  (Array.isArray(rows) ? rows : []).forEach((row) => {
    if (!row?.url) return;
    const identity = episodeVideoResourceIdentity(row.url);
    if (!identity) return;
    const previous = byIdentity.get(identity);
    if (!previous || (Number(previous.score) || 0) < (Number(row.score) || 0)) byIdentity.set(identity, row);
  });
  return byIdentity.size === 1 ? [...byIdentity.values()] : [];
}

function chooseEpisodeBoundVideoCandidate(directRows, capturedRows, material, shotNumber, previousUrl) {
  // 快速路径只接收当前原视频卡自己的直链，或时间与缩略图同时匹配的唯一记录。
  // 只有序号/单个时间相同、泛用缩略图、多个不同视频候选时一律回退点击核验。
  const stronglyBound = (capturedRows || []).filter((row) => {
    const meta = row?.meta || {};
    const time = String(material?.time || "").replace("T", " ").trim();
    const thumbnail = String(material?.thumbnail || "").split(/[?#]/)[0];
    const timeMatch = time && [meta.createTime, meta.createdAt].some(value => String(value || "").replace("T", " ").trim() === time);
    const thumbMatch = thumbnail && [meta.cover, meta.thumbnail, meta.poster].some(value => String(value || "").split(/[?#]/)[0] === thumbnail);
    return timeMatch && thumbMatch;
  });
  const candidates = chooseUniqueEpisodeVideoCandidates([...(directRows || []), ...stronglyBound]);
  const selected = candidates[0];
  if (!selected || episodeVideoResourceIdentity(selected.url) === episodeVideoResourceIdentity(previousUrl)) return null;
  return { videoUrl: selected.url, identity: episodeVideoResourceIdentity(selected.url), source: "card-bound-fast" };
}

function chooseEpisodeCapturedCandidates(rows) {
  const candidates = Array.isArray(rows) ? rows.filter((row) => row?.binding?.admitted && row?.url) : [];
  const cardBound = candidates.filter((row) => row.binding.timeMatch || row.binding.thumbMatch);
  if (cardBound.length) return chooseUniqueEpisodeVideoCandidates(cardBound);
  const clicked = candidates.filter((row) => row.binding.clickedMediaEvent);
  // blob 播放器只能依赖媒体捕获时，必须恰好只有一个新视频地址；多候选宁可重试，也不误绑。
  return chooseUniqueEpisodeVideoCandidates(clicked);
}

async function runEpisodeShotQueue(shotNumbers, processShot, maxPasses = 3, onProgress = null) {
  const ordered = [...new Set((shotNumbers || []).map(Number).filter((number) => Number.isFinite(number) && number > 0))]
    .sort((left, right) => left - right);
  const pending = new Set(ordered);
  const attempts = [];
  for (let pass = 0; pass < Math.max(1, Number(maxPasses) || 1) && pending.size; pass += 1) {
    throwIfEpisodeDownloadCancelled();
    for (const shotNumber of ordered.filter((number) => pending.has(number))) {
      throwIfEpisodeDownloadCancelled();
      let completed = false;
      try { completed = Boolean(await processShot(shotNumber, pass)); } catch (error) {
        throwIfEpisodeDownloadCancelled();
        completed = false;
      }
      attempts.push({ shotNumber, pass: pass + 1, completed });
      if (completed) pending.delete(shotNumber);
      if (onProgress) try { onProgress({ current: ordered.indexOf(shotNumber) + 1, total: ordered.length, completed: ordered.length - pending.size, shotNumber }); } catch {}
    }
    if (pending.size && pass + 1 < maxPasses) await wait(650);
  }
  return {
    completed: ordered.filter((number) => !pending.has(number)),
    pending: ordered.filter((number) => pending.has(number)),
    attempts,
  };
}

function textOf(value) {
  return String(value || "").replace(/\s+/g, " ").trim();
}

function readVideoDurationSeconds(node, ...rawValues) {
  for (const value of rawValues) {
    const number = Number(value);
    if (Number.isFinite(number) && number > 0 && number <= 3600000) {
      // 常见接口以毫秒返回 duration；超过一小时数值按毫秒折算。
      return Math.round((number > 3600 ? number / 1000 : number) * 100) / 100;
    }
  }
  const media = node?.querySelectorAll ? [...node.querySelectorAll("video,audio")] : [];
  const metadataDuration = media.map((item) => Number(item.duration)).find((value) => Number.isFinite(value) && value > 0);
  if (metadataDuration) return Math.round(metadataDuration * 100) / 100;
  const text = textOf(node?.innerText || node?.textContent || "");
  const secondLabel = text.match(/(?:时长|视频长度)?\s*(\d+(?:\.\d+)?)\s*秒/);
  if (secondLabel) return Number(secondLabel[1]);
  const clockValues = [...text.matchAll(/(?:^|\D)([0-5]?\d):([0-5]\d)(?!\d)/g)]
    .map((match) => Number(match[1]) * 60 + Number(match[2]))
    .filter((value) => value > 0 && value <= 360);
  return clockValues.length ? Math.max(...clockValues) : 0;
}

function normalizeUrl(rawUrl) {
  if (!rawUrl) return null;
  try {
    return new URL(rawUrl, location.href).href;
  } catch {
    return null;
  }
}

function getProjectId() {
  const match = location.pathname.match(/\/(?:video-generation|video-storyboarding)\/(\d+)(?:\/|$)/);
  if (match?.[1]) return match[1];

  const queryId =
    new URLSearchParams(location.search).get("creationId") ||
    new URLSearchParams(location.search).get("projectId") ||
    new URLSearchParams(location.search).get("workId");
  if (queryId && /^\d+$/.test(queryId)) return queryId;

  const link = [...document.querySelectorAll("a[href]")]
    .map((item) => item.href || "")
    .find((href) => /\/video-generation\/\d+\//.test(href) || /\/video-storyboarding\/\d+\//.test(href));
  const linkMatch = link?.match(/\/(?:video-generation|video-storyboarding)\/(\d+)(?:\/|$)/);
  if (linkMatch?.[1]) return linkMatch[1];

  return "";
}

function buildStoryboardUrl(chapter) {
  if (!chapter || !chapter.id) return "";
  const projectId = getProjectId();
  if (!projectId) return "";
  const chapterId = textOf(chapter.id);
  const title = encodeURIComponent(textOf(chapter.name || chapterId)).replace(/%20/g, "+");
  return `${location.origin}/video-storyboarding/${projectId}/storyboard/${chapterId}?lastFragmentId=${chapterId}&title=${title}`;
}

function getProjectName() {
  const title = textOf(document.title).replace(/\s*[-|_].*$/, "");
  return title || `project-${getProjectId() || "831xz"}`;
}

function emitProgress(progress) {
  try {
    chrome.runtime.sendMessage({ type: "SCAN_PROGRESS", progress });
  } catch {}
}

function getAuthHeaders() {
  let token = "";
  try {
    token = localStorage.getItem("token") || "";
    if (!token) {
      const userRaw = localStorage.getItem("user");
      if (userRaw) {
        const user = JSON.parse(userRaw);
        token = user?.token || user?.value?.token || user?.state?.token || "";
      }
    }
  } catch {}

  try { if (token.startsWith('"')) token = JSON.parse(token); } catch {}
  return token ? { Authorization: `Bearer ${token}` } : {};
}

async function apiFetch(path, params = {}) {
  const url = new URL(path, location.origin);
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== null && value !== "") {
      url.searchParams.set(key, String(value));
    }
  });

  const controller=new AbortController(), timer=setTimeout(()=>controller.abort(),45000);
  try {
  const response = await fetch(url.href, {
    signal:controller.signal, cache:"no-store",
    method: "GET",
    credentials: "include",
    headers: {
      Accept: "application/json, text/plain, */*",
      ...getAuthHeaders(),
    },
  });

  const requireLogin = () => Object.assign(new Error("831 登录已失效，请在 w2.831xz.com 重新登录后继续。"), { requiresLogin: true });
  if (response.status === 401 || new URL(response.url || url.href).pathname.startsWith("/login")) throw requireLogin();
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`);
  }

  const json = await response.json();

  // Robust parsing:
  // 1. Array responses
  if (Array.isArray(json)) {
    return json;
  }

  if (json && typeof json === "object") {
    // 2. Custom status codes (0, 200 are standard success codes)
    const code = json.code;
    if (String(code) === "30007") throw requireLogin();
    if (code === 0 || code === 200 || code === "0" || code === "200") {
      return json.data !== undefined ? json.data : json;
    }

    // 3. Success boolean flag
    if (json.success === true) {
      return json.data !== undefined ? json.data : json;
    }

    // 4. Raw response without code or success fields
    if (!("code" in json) && !("success" in json)) {
      return json;
    }

    // 5. Explicit data field presence
    if (json.data !== undefined) {
      return json.data;
    }
  }

  throw new Error(json?.msg || "API request failed");
  } finally {clearTimeout(timer);}
}

function parseImages(raw) {
  let list = [];
  if (typeof raw === "string" && raw.trim()) {
    try {
      list = JSON.parse(raw);
    } catch {
      list = [];
    }
  } else if (Array.isArray(raw)) {
    list = raw;
  }

  return list
    .map((item) => {
      const url = normalizeUrl(item?.url || item?.thumbnail || item?.selectedImg);
      const thumbnail = normalizeUrl(item?.thumbnail || item?.url || item?.selectedImg);
      return {
        ...item,
        url,
        thumbnail,
        status: item?.status,
        type: item?.type || "image",
      };
    })
    .filter((item) => item.url || item.thumbnail);
}

function chooseDisplayImage(entity) {
  const images = parseImages(entity?.imgs || entity?.images);
  const selected = normalizeUrl(entity?.selectedImg);

  if (selected) {
    const matched = images.find((image) => image.thumbnail === selected || image.url === selected);
    if (matched) return matched.url || matched.thumbnail;
    return selected;
  }

  const finished = images.find((image) => image.status === 2 || image.status === "done" || !image.status);
  return finished?.url || finished?.thumbnail || images[0]?.url || images[0]?.thumbnail || null;
}

function buildAssetItem(entity, category, projectName, parentName = "") {
  const displayUrl = chooseDisplayImage(entity);
  if (!displayUrl) return null;

  const entityName = textOf(entity?.name || entity?.title || entity?.description || parentName || category.label);
  const combinedName = parentName && entityName && parentName !== entityName ? `${parentName}_${entityName}` : entityName;

  return {
    url: displayUrl,
    projectName: combinedName || `${category.label}_${entity?.id || "item"}`,
    alt: entityName || category.label,
    assetType: category.key,
    assetTypeLabel: category.label,
    source: "api",
    materialId: entity?.id || null,
    parentName: parentName || "",
    pageUrl: location.href,
    projectLabel: projectName,
  };
}

async function fetchCategoryList(projectId, category) {
  // Try the primary key first, then fall back to aliases
  const typeKeys = category.aliases
    ? [category.key, ...category.aliases]
    : [category.key];

  for (const typeKey of typeKeys) {
    try {
      const result = await apiFetch("/api/chapterMaterial/queryByType", {
        creationId: projectId,
        type: typeKey,
      });
      // If we got a valid response (even empty array), return it
      if (result !== undefined && result !== null) return result;
    } catch (error) {
      // If this is the last alias, re-throw; otherwise try next
      if (typeKey === typeKeys[typeKeys.length - 1]) throw error;
    }
  }

  return [];
}

async function fetchSceneChildren(groupId) {
  const candidates = [
    { path: "/api/chapterMaterial/getDetail", listPath: ["data"] },
    { path: "/api/chapterSence/queryById", listPath: ["data"] },
  ];

  for (const candidate of candidates) {
    try {
      const payload = await apiFetch(candidate.path, { id: groupId });
      if (Array.isArray(payload)) return payload;
      if (Array.isArray(payload?.data)) return payload.data;
      if (Array.isArray(payload?.list)) return payload.list;
      if (Array.isArray(payload?.materials)) return payload.materials;
    } catch {}
  }

  return [];
}

async function collectViaApi() {
  const projectId = getProjectId();
  if (!projectId) {
    throw new Error("未能识别当前项目 ID");
  }

  const projectName = getProjectName();
  const items = [];
  const seen = new Set();
  const failures = [];

  emitProgress({
    phase: "start",
    message: "正在通过项目接口采集全部资产",
  });

  for (const category of CATEGORY_DEFS) {
    emitProgress({
      phase: "category",
      category: category.label,
      message: `正在读取${category.label}资产`,
    });

    let rows = [];
    try {
      const list = await fetchCategoryList(projectId, category);
      rows = Array.isArray(list) ? list : Array.isArray(list?.data) ? list.data : [];
    } catch (error) {
      failures.push(category.label);
      emitProgress({
        phase: "category",
        category: category.label,
        message: `${category.label}采集失败：${error?.message || error}，继续下一分类`,
      });
      continue;
    }

    if (category.key !== "background") {
      rows.forEach((row) => {
        const asset = buildAssetItem(row, category, projectName);
        if (!asset || seen.has(asset.url)) return;
        seen.add(asset.url);
        items.push(asset);
      });
      continue;
    }

    for (const group of rows) {
      emitProgress({
        phase: "entry",
        category: category.label,
        entry: textOf(group?.name || group?.title || "未命名分组"),
        collected: items.length,
      });

      try {
        const children = await fetchSceneChildren(group?.id);
        if (children.length) {
          children.forEach((child) => {
            const asset = buildAssetItem(child, category, projectName, textOf(group?.name));
            if (!asset || seen.has(asset.url)) return;
            seen.add(asset.url);
            items.push(asset);
          });
        } else {
          const asset = buildAssetItem(group, category, projectName);
          if (!asset || seen.has(asset.url)) continue;
          seen.add(asset.url);
          items.push(asset);
        }
      } catch {
        // Single scene group failed, continue with next
        const asset = buildAssetItem(group, category, projectName);
        if (asset && !seen.has(asset.url)) {
          seen.add(asset.url);
          items.push(asset);
        }
      }
    }
  }

  return {
    ok: true,
    pageTitle: document.title,
    pageUrl: location.href,
    assetName: projectName,
    items,
    failures,
  };
}

function isVisible(element) {
  if (!element) return false;
  const style = getComputedStyle(element);
  const rect = element.getBoundingClientRect();
  return style.display !== "none" && style.visibility !== "hidden" && Number(style.opacity || "1") > 0 && rect.width > 20 && rect.height > 20;
}

function getCenterDisplayImages() {
  return [...document.images]
    .filter((image) => {
      const url = normalizeUrl(image.currentSrc || image.src);
      if (!url || !isVisible(image)) return false;
      const rect = image.getBoundingClientRect();
      return rect.left > window.innerWidth * 0.2 && rect.left < window.innerWidth * 0.82 && rect.width * rect.height > 12000;
    })
    .sort((left, right) => {
      const a = left.getBoundingClientRect();
      const b = right.getBoundingClientRect();
      return b.width * b.height - a.width * a.height;
    });
}

async function collectViaDomFallback() {
  const projectName = getProjectName();
  const seen = new Set();
  const items = [];
  const originalHref = location.href;

  emitProgress({
    phase: "start",
    message: "接口采集失败，正在降级为页面扫描",
  });

  for (const category of CATEGORY_DEFS) {
    const route = location.href.includes(category.routeHint)
      ? location.href
      : location.href.replace(/(character-manage|scene-manage|props-manage|creature-manage)/, category.routeHint);

    emitProgress({
      phase: "category",
      category: category.label,
      message: `降级扫描 ${category.label}`,
    });

    if (route !== location.href) {
      history.pushState({}, "", route);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await wait(700);
    }

    getCenterDisplayImages().forEach((image, index) => {
      const url = normalizeUrl(image.currentSrc || image.src);
      if (!url || seen.has(url)) return;
      seen.add(url);
      items.push({
        url,
        projectName: `${category.label}_${String(index + 1).padStart(2, "0")}`,
        alt: category.label,
        assetType: category.key,
        assetTypeLabel: category.label,
        source: "dom-fallback",
        projectLabel: projectName,
      });
    });
  }

  // Restore original URL after DOM fallback scanning
  if (location.href !== originalHref) {
    history.pushState({}, "", originalHref);
    window.dispatchEvent(new PopStateEvent("popstate"));
  }

  return {
    ok: true,
    pageTitle: document.title,
    pageUrl: originalHref,
    assetName: projectName,
    items,
  };
}

async function scanProjectAssets() {
  try {
    const result = await collectViaApi();
    emitProgress({ phase: "done", total: result.items.length, message: `扫描完成，共 ${result.items.length} 张` });
    return result;
  } catch (error) {
    emitProgress({
      phase: "category",
      category: "降级",
      message: `接口扫描失败，开始页面兜底：${error?.message || error}`,
    });
    const result = await collectViaDomFallback();
    emitProgress({ phase: "done", total: result.items.length, message: `兜底扫描完成，共 ${result.items.length} 张` });
    return result;
  }
}

/* =====================================================================
   VIDEO — Step 1: Scan Chapters from 片段管理 page
   ===================================================================== */

/**
 * Inject into MAIN world to read chapter data from Vue/React state.
 */
async function readChapterState() {
  return new Promise((resolve) => {
    const script = document.createElement("script");
    script.textContent = `
      (function() {
        const result = { chapters: [], source: "" };

        function looksLikeChapter(obj) {
          if (!obj || typeof obj !== "object") return false;
          return (obj.id || obj._id) && (
            (typeof obj.name === "string" && /第.+章|chapter/i.test(obj.name)) ||
            (typeof obj.title === "string" && /第.+章|chapter/i.test(obj.title)) ||
            obj.chapterName !== undefined ||
            obj.senceList !== undefined ||
            obj.clipList !== undefined
          );
        }

        function findChapterArrays(obj, depth) {
          if (depth > 4 || !obj) return [];
          const found = [];
          if (Array.isArray(obj)) {
            if (obj.length > 0 && obj.some(item => looksLikeChapter(item))) {
              found.push(obj);
            }
          } else if (typeof obj === "object") {
            for (const key of Object.keys(obj)) {
              if (key.startsWith("_") && key !== "_data") continue;
              try { found.push(...findChapterArrays(obj[key], depth + 1)); } catch {}
            }
          }
          return found;
        }

        function tryExtract(obj, label) {
          const arrays = findChapterArrays(obj, 0);
          if (arrays.length) {
            const best = arrays.sort((a, b) => b.length - a.length)[0];
            result.chapters = best.map(ch => ({
              id: ch.id || ch._id || null,
              name: ch.name || ch.title || ch.chapterName || "",
              status: ch.status || ch.statusText || null,
            }));
            result.source = label;
            return true;
          }
          return false;
        }

        // Vue 3
        try {
          const app = (document.querySelector("#app") || document.querySelector("[data-v-app]"))?.__vue_app__;
          if (app) {
            const store = app.config?.globalProperties?.$store;
            if (store?.state && tryExtract(store.state, "vue3-store")) {}
            if (!result.chapters.length) {
              const pinia = app._context?.provides?.pinia || app.config?.globalProperties?.$pinia;
              if (pinia?._s) {
                for (const [, s] of pinia._s) {
                  if (tryExtract(s.$state || s, "pinia")) break;
                }
              }
            }
          }
        } catch {}

        // Vue 2
        if (!result.chapters.length) {
          try {
            let vue = document.querySelector("#app")?.__vue__;
            if (vue) {
              let root = vue;
              while (root.$parent) root = root.$parent;
              tryExtract(root._data || root.$data || root, "vue2-data");
              if (!result.chapters.length && root.$store?.state) {
                tryExtract(root.$store.state, "vue2-store");
              }
            }
          } catch {}
        }

        // Globals
        if (!result.chapters.length) {
          try {
            for (const key of ["__INITIAL_STATE__", "__NUXT__", "pageData", "chapterData"]) {
              if (window[key] && tryExtract(window[key], "window." + key)) break;
            }
          } catch {}
        }

        try {
          const safe = JSON.parse(JSON.stringify(result, (k, v) =>
            typeof v === "function" || v instanceof HTMLElement ? undefined : v
          ));
          window.postMessage({ type: "__831XZ_CHAPTERS__", payload: safe }, "*");
        } catch {
          window.postMessage({ type: "__831XZ_CHAPTERS__", payload: result }, "*");
        }
      })();
    `;
    document.documentElement.appendChild(script);
    script.remove();

    const handler = (event) => {
      if (event.data?.type === "__831XZ_CHAPTERS__") {
        window.removeEventListener("message", handler);
        resolve(event.data.payload || { chapters: [], source: "" });
      }
    };
    window.addEventListener("message", handler);
    setTimeout(() => {
      window.removeEventListener("message", handler);
      resolve({ chapters: [], source: "timeout" });
    }, 3000);
  });
}

/**
 * Scrape chapter cards from the visible DOM on 片段管理 page.
 */
function scrapeChapterCardsFromDom() {
  const chapters = [];
  const seen = new Set();

  // Strategy 1: Find elements containing "第N章" pattern
  const allEls = document.querySelectorAll(
    ".chapter-card, [id^='chapter-'], [class*='card'], [class*='item'], [class*='chapter'], [class*='list'] > div, [class*='list'] > li, .shadow, [class*='rounded']"
  );

  for (const el of allEls) {
    const rect = el.getBoundingClientRect();
    const className = String(el.className || "");
    const looksLikeCard =
      /chapter-card/.test(className) ||
      (rect.width >= 180 && rect.width <= 520 && rect.height >= 70 && rect.height <= 260);
    if (!looksLikeCard) continue;

    const text = (el.textContent || "").trim();
    const normalizedText = text.replace(/[－—–]/g, "-");
    const numberTitleMatch =
      normalizedText.match(/^\s*(\d{1,3})\s*[-_]\s*(\d{1,2})(?:\s*[-_]\s*(\d{1,2}))?(?=\s|20\d{2}[-/]\d{1,2}[-/]\d{1,2}|[^\d]|$)/) ||
      normalizedText.match(/(?:^|\s)(\d{1,3})\s*[-_]\s*(\d{1,2})(?:\s*[-_]\s*(\d{1,2}))?(?=\s|20\d{2}[-/]\d{1,2}[-/]\d{1,2}|[^\d]|$)/);
    const chapterTitleMatch =
      !numberTitleMatch && (
        normalizedText.match(/^\s*(第\s*[零〇一二三四五六七八九十百两\d]+\s*章(?:\s*[-_]\s*\d{1,2}){0,2})/) ||
        normalizedText.match(/(?:^|\s)(第\s*[零〇一二三四五六七八九十百两\d]+\s*章(?:\s*[-_]\s*\d{1,2}){0,2})/)
      );
    if (!numberTitleMatch && !chapterTitleMatch) continue;

    const chapterName = numberTitleMatch
      ? [numberTitleMatch[1], numberTitleMatch[2], numberTitleMatch[3]].filter(Boolean).join("-")
      : textOf(chapterTitleMatch[1]).replace(/\s+/g, "").replace(/_/g, "-");
    const key = `${chapterName}-${text.slice(0, 40)}`;
    if (seen.has(key)) continue;
    seen.add(key);

    // Try to find ID from links or data attributes
    let chapterId = null;
    const link = el.querySelector("a[href]");
    if (link?.href) {
      const idMatch = link.href.match(/\/(\d+)(?:\?|#|$)/);
      if (idMatch) chapterId = idMatch[1];
    }
    if (!chapterId && el.id) {
      const idMatch = el.id.match(/chapter-(\d+)/i);
      if (idMatch) chapterId = idMatch[1];
    }
    // Also try data attributes
    if (!chapterId) {
      chapterId = el.dataset?.id || el.dataset?.chapterId || null;
    }
    // Try to find an ID from onClick or from the card's structure
    if (!chapterId) {
      const idEls = el.querySelectorAll("[data-id], [data-chapter-id]");
      for (const idEl of idEls) {
        chapterId = idEl.dataset.id || idEl.dataset.chapterId;
        if (chapterId) break;
      }
    }

    // Extract status
    const statusTexts = [];
    el.querySelectorAll("[class*='tag'], [class*='badge'], [class*='status']").forEach((tag) => {
      const t = textOf(tag.textContent);
      if (t) statusTexts.push(t);
    });

    chapters.push({
      name: chapterName,
      id: chapterId,
      storyboardUrl: buildStoryboardUrl({ id: chapterId, name: chapterName }),
      status: statusTexts.join(" · ") || null,
      text: text.slice(0, 240),
    });
  }

  return chapters;
}

/**
 * Try API endpoints to get chapter list for a project.
 */
function normalizeChapterList(chapters, projectId) {
  const unique = new Map();
  for (const chapter of chapters || []) {
    if (!chapter || typeof chapter !== "object") continue;
    const owner = chapter.creationId ?? chapter.projectId;
    if (owner != null && String(owner) !== String(projectId)) continue;
    const rawId = chapter.id ?? chapter._id;
    if (typeof rawId === "number" && !Number.isSafeInteger(rawId)) continue;
    const id = String(rawId ?? "").trim();
    if (!id) continue;
    const name = textOf(chapter.name || chapter.title || chapter.chapterName || `章节${id}`);
    if (!unique.has(id)) unique.set(id, { ...chapter, id, name,
      storyboardUrl: buildStoryboardUrl({ id, name }) });
  }
  return [...unique.values()];
}

function chapterPage(data) {
  for (const value of [data, data?.data]) {
    if (Array.isArray(value)) return { list: value, total: 0 };
    if (!value || typeof value !== "object") continue;
    const list = value.list || value.records;
    if (Array.isArray(list)) return { list, total: Number(value.total ?? value.totalCount) || 0 };
  }
  return { list: [], total: 0 };
}

async function fetchChapterListViaApi(projectId, expectedCount = 0) {
  const endpoints = [
    { path: "/api/chapter/getAll", params: { creationId: projectId, sortType: "asc" } },
    { path: "/api/chapter/queryByPage", params: { creationId: projectId, pageNum: 1, pageSize: 1000 } },
    { path: "/api/chapter/queryByCreationId", params: { creationId: projectId } },
    { path: "/api/chapter/list", params: { creationId: projectId } },
    { path: "/api/chapter/getList", params: { creationId: projectId } },
    { path: "/api/creation/chapter/list", params: { creationId: projectId } },
  ];
  let best = [];
  for (const { path, params } of endpoints) {
    try {
      let page = chapterPage(await apiFetch(path, params));
      let rows = normalizeChapterList(page.list, projectId);
      const wanted = Math.max(expectedCount, page.total);
      if (params.pageNum) {
        for (let pageNum = 2; pageNum <= 100 && page.list.length && (!wanted || rows.length < wanted); pageNum++) {
          page = chapterPage(await apiFetch(path, { ...params, pageNum }));
          const merged = normalizeChapterList([...rows, ...page.list], projectId);
          if (merged.length === rows.length) break; // endpoint ignored pagination
          rows = merged;
        }
      }
      if (rows.length > best.length) best = rows;
      if (rows.length && (!wanted || rows.length >= wanted)) return rows;
    } catch {} // Try another read-only list endpoint.
  }
  return best;
}

async function scanChapters() {
  const projectId = getProjectId();
  if (!projectId) throw new Error("未能识别当前项目 ID，请确认在项目页面中");
  const projectName = getProjectName();
  // Only explicit totals count; “第130章” in script content is not a total.
  const expectedChapterCount = Math.max(0, ...[...textOf(document.body?.textContent || "")
    .matchAll(/共\s*(\d{1,4})\s*章/g)].map(match => Number(match[1])));
  emitProgress({ phase: "start", message: "正在扫描完整章节列表..." });
  const page = chapterPage(await apiFetch("/api/chapter/getAll", {creationId: projectId, sortType: "asc"}));
  const chapters = normalizeChapterList(page.list, projectId);
  const incomplete = () => chapters.length !== page.list.length || chapters.length < Math.max(expectedChapterCount, page.total);
  if (incomplete()) throw new Error("章节接口返回不完整或归属不一致，请刷新页面后重试。");
  if (String(getProjectId()) !== String(projectId)) throw new Error("扫描期间项目已切换，请重新扫描。");
  // Read only the visible chapter card's video statistic; never infer it from shot count.
  for (const chapter of chapters) {
    const name = textOf(chapter.name).replace(/\s+/g, "");
    const cards = [...document.querySelectorAll('[class*="chapter-card"]')].filter(card => {
      const title = textOf(card.textContent).match(/^\s*(第\s*[零〇一二三四五六七八九十百两\d]+\s*章(?:\s*[-_]\s*\d+){0,2}|\d+\s*[-_]\s*\d+(?:\s*[-_]\s*\d+)?)/);
      return title && title[1].replace(/\s+/g, "") === name && /视频/.test(card.innerText || "");
    });
    if (cards.length === 1) {
      const visible = textOf(cards[0].innerText || "");
      const stat = visible.match(/视频\s*成功\s*失败\s*等待\s*(\d+)/) || visible.match(/视频\s*(\d+)/);
      if (stat) chapter.displayedVideoCount = Number(stat[1]);
    }
  }
  emitProgress({ phase: "done", total: chapters.length,
    message: incomplete() ? `章节列表尚未完整：已识别 ${chapters.length} 章` : `找到 ${chapters.length} 个章节` });
  return { ok: true, projectName, projectId, expectedChapterCount,
    pageTitle: document.title, pageUrl: location.href, chapters };
}

/* =====================================================================
   VIDEO — Step 2: Fetch Videos for a Specific Chapter
   ===================================================================== */

function extractVideoUrl(obj) {
  if (!obj) return null;

  // Direct fields
  const direct = [
    obj.videoUrl, obj.video_url, obj.videoURL,
    obj.selectedVideo, obj.selectedVideoUrl,
    obj.outputUrl, obj.output_url,
    obj.resultUrl, obj.result_url,
    obj.mp4Url, obj.mp4_url,
    obj.hlsUrl, obj.playUrl, obj.play_url,
    obj.downloadUrl, obj.download_url,
    obj.url,
  ];
  for (const raw of direct) {
    const url = normalizeUrl(raw);
    if (url) return url;
  }

  // Nested
  const nested = [
    obj.video?.url, obj.video?.videoUrl,
    obj.result?.url, obj.result?.videoUrl,
    obj.output?.url, obj.output?.videoUrl,
    obj.media?.url, obj.media?.videoUrl,
  ];
  for (const raw of nested) {
    const url = normalizeUrl(raw);
    if (url) return url;
  }

  // Deep scan for video-like URLs in any string property
  if (typeof obj === "object") {
    for (const key of Object.keys(obj)) {
      const val = obj[key];
      if (typeof val === "string" && /https?:\/\/.+\.(mp4|webm|mov|m3u8|flv)/i.test(val)) {
        return normalizeUrl(val);
      }
    }
  }

  return null;
}

function collectVideoItemsDeep(source, options = {}) {
  const videos = [];
  const seenUrls = new Set();
  const seenObjects = new WeakSet();
  const maxDepth = options.maxDepth ?? 7;

  function getName(obj, fallbackIndex) {
    return textOf(
      obj?.name ||
      obj?.title ||
      obj?.senceName ||
      obj?.sceneName ||
      obj?.clipName ||
      obj?.chapterName ||
      `视频_${fallbackIndex}`
    );
  }

  function walk(value, depth) {
    if (depth > maxDepth || value === null || value === undefined) return;

    if (typeof value === "string") {
      const directUrl = normalizeUrl(value);
      if (directUrl && isVideoLikeUrl(directUrl) && !seenUrls.has(directUrl)) {
        seenUrls.add(directUrl);
        videos.push({
          name: `视频_${videos.length + 1}`,
          videoUrl: directUrl,
          thumbnail: null,
        });
      }
      return;
    }

    if (typeof value !== "object") return;
    if (seenObjects.has(value)) return;
    seenObjects.add(value);

    const videoUrl = extractVideoUrl(value);
    if (videoUrl && isVideoLikeUrl(videoUrl) && !seenUrls.has(videoUrl)) {
      seenUrls.add(videoUrl);
      videos.push({
        name: getName(value, videos.length + 1),
        videoUrl,
        thumbnail: extractThumbnail(value),
      });
    }

    if (Array.isArray(value)) {
      value.forEach((item) => walk(item, depth + 1));
      return;
    }

    Object.keys(value).forEach((key) => {
      if (/^(parent|childrenMap)$/i.test(key)) return;
      walk(value[key], depth + 1);
    });
  }

  walk(source, 0);
  return videos;
}

function isVideoLikeUrl(url) {
  return /\.(mp4|webm|mov|m3u8|flv|m4v)(?:[?#].*)?$/i.test(url) || /\/video\/|video|media|stream|play/i.test(url);
}

function collectVisibleVideosFromDom() {
  const videos = [];
  const seen = new Set();

  function add(rawUrl, name, thumbnail = null) {
    const videoUrl = normalizeUrl(rawUrl);
    if (!videoUrl || seen.has(videoUrl)) return;
    if (!isVideoLikeUrl(videoUrl)) return;
    seen.add(videoUrl);
    videos.push({
      name: textOf(name || `视频_${videos.length + 1}`),
      videoUrl,
      thumbnail: normalizeUrl(thumbnail) || null,
    });
  }

  document.querySelectorAll("video").forEach((video, index) => {
    const poster = video.getAttribute("poster");
    add(video.currentSrc || video.src, video.getAttribute("title") || `页面视频_${index + 1}`, poster);
    video.querySelectorAll("source[src]").forEach((source) => add(source.src, source.getAttribute("title") || `页面视频_${index + 1}`, poster));
  });

  document.querySelectorAll("a[href], source[src], [data-url], [data-src]").forEach((element, index) => {
    const rawUrl = element.href || element.src || element.dataset?.url || element.dataset?.src;
    add(rawUrl, element.getAttribute("download") || element.getAttribute("title") || textOf(element.textContent) || `页面视频_${index + 1}`);
  });

  return videos;
}

function collectVideoMaterialPanelVideos(chapterName = "") {
  const videos = [];
  const seen = new Set();
  const viewportWidth = window.innerWidth || document.documentElement.clientWidth || 0;
  const viewportHeight = window.innerHeight || document.documentElement.clientHeight || 0;
  const epMatch = String(chapterName || location.search).match(/\d+/);
  const episodeNumber = epMatch ? Number.parseInt(epMatch[0], 10) : 1;
  const sceneMatch = String(chapterName || "").replace(/[－—–]/g, "-").match(/\d+\s*[-_]\s*(\d{1,2})/);
  const sceneOrder = sceneMatch ? Number.parseInt(sceneMatch[1], 10) || 1 : 1;

  function looksLikeMaterialVideo(video) {
    const rect = video.getBoundingClientRect();
    if (!rect.width || !rect.height) return false;
    if (video.closest(".shot-card")) return false;
    const card = video.closest(".group, [class*='group'], [class*='rounded']");
    const cardText = textOf(card?.textContent || "");
    const isRightPanel = viewportWidth ? rect.left > viewportWidth * 0.55 : true;
    const isAboveTimeline = viewportHeight ? rect.top < viewportHeight * 0.72 : true;
    const looksLikeMaterialCard =
      /原视频|增强视频|视频素材|上传素材|刷新/.test(cardText) ||
      /h-\[150px\]|border-blue|cursor-pointer/.test(String(card?.className || ""));
    return isRightPanel && isAboveTimeline && looksLikeMaterialCard;
  }

  [...document.querySelectorAll("video")].forEach((video) => {
    if (!looksLikeMaterialVideo(video)) return;
    const videoUrl = normalizeUrl(video.currentSrc || video.src);
    if (!videoUrl || !isVideoLikeUrl(videoUrl) || seen.has(videoUrl)) return;
    seen.add(videoUrl);
    const card = video.closest(".group, [class*='group'], [class*='rounded']");
    const cardText = textOf(card?.textContent || "");
    const typeLabel = cardText.match(/原视频|增强视频|视频/)?.[0] || "视频素材";
    videos.push({
      name: `${typeLabel}_${videos.length + 1}`,
      videoUrl,
      thumbnail: normalizeUrl(video.getAttribute("poster")) || null,
      sceneName: chapterName || "视频素材区",
      episodeNumber,
      sceneOrder,
      sceneVideoIndex: videos.length + 1,
      source: "video-material-panel",
    });
  });

  return videos;
}

function collectStoryboardShotVideos(chapterName = "") {
  const videos = [];
  const seen = new Set();
  const epMatch = String(chapterName || location.search).match(/\d+/);
  const episodeNumber = epMatch ? Number.parseInt(epMatch[0], 10) : 1;
  const sceneMatch = String(chapterName || "").replace(/[－—–]/g, "-").match(/\d+\s*[-_]\s*(\d{1,2})/);
  const sceneOrder = sceneMatch ? Number.parseInt(sceneMatch[1], 10) || 1 : 1;

  function readShotOrder(card, fallbackIndex) {
    if (!card) return fallbackIndex;
    const candidates = [card, ...card.querySelectorAll("*")];
    for (const element of candidates) {
      if (element !== card && element.children.length > 0) continue;
      const label = String(element.textContent || "").trim();
      const exact = label.match(/^#\s*(\d{1,3})$/);
      if (exact) return Number.parseInt(exact[1], 10) || fallbackIndex;
      const accessible = String(element.getAttribute?.("aria-label") || element.getAttribute?.("title") || "").trim();
      const accessibleMatch = accessible.match(/^#\s*(\d{1,3})$/);
      if (accessibleMatch) return Number.parseInt(accessibleMatch[1], 10) || fallbackIndex;
    }
    const merged = textOf(card.textContent || "").match(/#\s*(\d{1,3})/);
    let value = merged ? Number.parseInt(merged[1], 10) || fallbackIndex : fallbackIndex;
    // 某些卡片把“#1”和时间文本“00”无分隔拼成“#100”。
    if (value >= 100 && value % 100 === 0 && value / 100 < 100) value /= 100;
    return value;
  }

  function add(rawUrl, card, fallbackIndex) {
    const videoUrl = normalizeUrl(rawUrl);
    if (!videoUrl || !isVideoLikeUrl(videoUrl) || seen.has(videoUrl)) return;
    seen.add(videoUrl);
    const cardText = textOf(card?.textContent || "");
    const order = readShotOrder(card, fallbackIndex);
    const title = textOf(cardText.split("#")[0] || `分镜${order}`).slice(0, 40);
    videos.push({
      name: title || `分镜${order}`,
      videoUrl,
      thumbnail: normalizeUrl(card?.querySelector("img")?.src || card?.querySelector("video")?.poster) || null,
      sceneName: chapterName || "分镜视频",
      episodeNumber,
      sceneOrder,
      sceneVideoIndex: order,
      source: "storyboard-shot-card",
    });
  }

  [...document.querySelectorAll(".shot-card")].forEach((card, index) => {
    const video = card.querySelector("video");
    if (!video) return;
    add(video.currentSrc || video.src, card, index + 1);
    video.querySelectorAll("source[src]").forEach((source) => add(source.src, card, index + 1));
  });

  if (!videos.length) {
    [...document.querySelectorAll("[class*='shot-card'], [class*='timeline'] video")].forEach((element, index) => {
      const video = element.tagName === "VIDEO" ? element : element.querySelector?.("video");
      if (!video) return;
      const card = video.closest("[class*='shot-card'], [class*='timeline'], [class*='group']");
      add(video.currentSrc || video.src, card, index + 1);
    });
  }

  return videos.sort((left, right) => (left.sceneVideoIndex || 0) - (right.sceneVideoIndex || 0));
}

async function collectVideosByCurrentApi(chapterName, onVideoReady, options) {
  const chapterId = location.pathname.match(/\/storyboard\/(\d+)(?:\/|$)/)?.[1];
  const projectId = String(getProjectId() || "");
  if (!chapterId || !projectId) throw new Error("请打开当前章节的分镜页面后再下载。");
  const guard = row => {
    throwIfEpisodeDownloadCancelled();
    if (String(getProjectId()) !== projectId || location.pathname.match(/\/storyboard\/(\d+)(?:\/|$)/)?.[1] !== chapterId) throw new Error("下载期间页面已切换，请重新扫描。");
    if (row?.chapterId != null && String(row.chapterId) !== chapterId) throw new Error("分镜章节归属不一致");
    if (row?.creationId != null && String(row.creationId) !== projectId) throw new Error("分镜项目归属不一致");
  };
  async function retryShot(action) {
    for (let attempt=1; ; attempt++) {
      guard();
      try { return await action(attempt); }
      catch (e) {
        guard();
        if (attempt>=3 || e.requiresLogin || e.name==='AbortError' && e.cancelled) throw e;
        await new Promise(resolve=>setTimeout(resolve,500*attempt*attempt));
      }
    }
  }
  const raw = await retryShot(()=>apiFetch('/api/chapterSence/queryByChapterId', {chapterId}));
  const shots = Array.isArray(raw) ? raw : raw?.list;
  if (!Array.isArray(shots)) throw new Error("分镜接口格式已变化");
  if (typeof options.onProgress === 'function') await options.onProgress({ phase: 'start', completedShots: 0, totalShots: shots.length });
  const result = {videos:[],complete:false,shotNumbers:shots.map((_,i)=>i+1),shotCount:shots.length,completedShots:0,expectedVideos:0,completedVideos:0,emptyShots:[],failedShots:[],failedMaterials:[],unavailableMaterials:[],shotResults:[],failureReason:'',debug:{chapterId,source:'current-api'}};
  const seen = new Set();
  for (let i=0;i<shots.length;i++) {
    throwIfEpisodeDownloadCancelled();
    const number=i+1, shot=shots[i];let expected=0, completed=0, error='';
    try {
      guard(shot);
      if (shot.id==null || seen.has(String(shot.id))) throw new Error('分镜编号缺失或重复');
      seen.add(String(shot.id));
      const originals=await retryShot(async () => {
        const detail=await apiFetch('/api/chapterSence/queryById',{id:shot.id});
        guard(detail);
        if (!detail || String(detail.id)!==String(shot.id)) throw new Error('分镜详情不匹配');
        const records=typeof detail.videoUrls==='string' ? JSON.parse(detail.videoUrls || '[]') : detail.videoUrls || [];
        if (!Array.isArray(records)) throw new Error('原视频列表格式异常');
        const originals=records.filter(v=>Number(v.type)===1);
        if(originals.length && !originals.some(v=>Number(v.status)===2)) throw new Error('本分镜尚无生成成功的原视频');
        return originals;
      });
      const usable=originals.filter(item=>Number(item.status)===2);
      originals.forEach((item,index)=>{guard(item);if(Number(item.status)!==2)result.unavailableMaterials.push(`#${number}-${index+1}（未生成成功，状态${Number(item.status)}）`);});
      expected=usable.length;result.expectedVideos+=expected;
      if (!originals.length)result.emptyShots.push(number);
      else if(!expected)throw new Error('本分镜尚无生成成功的原视频');
      for(let j=0;j<originals.length;j++) {
        const item=originals[j];guard(item);
        if(Number(item.status)!==2)continue;
        try {
          const url=new URL(item.videoUrl);
          if(!['https:','http:'].includes(url.protocol))throw new Error('原视频地址无效');
          const row={name:`分镜${number}_原视频${j+1}`,videoUrl:url.href,thumbnail:item.thumbnail||'',sceneName:chapterName||`分镜${number}`,sceneOrder:number,sceneVideoIndex:j+1,sceneExpectedVideoCount:expected,timeMs:Date.parse(item.createTime)||0,durationSeconds:Number(item.duration)||15,durationEstimated:!Number(item.duration),source:'storyboard-original-video-api'};
          if(typeof onVideoReady==='function') {
            await retryShot(async deliveryAttempt=>{
              const delivery=await onVideoReady(row,{shotNumber:number,materialIndex:j+1,materialCount:expected,deliveryAttempt});
              if(delivery===false||delivery?.ok===false)throw new Error(delivery?.error||'保存失败');
            });
          }
          result.videos.push(row);completed++;
        }catch(e){result.failedMaterials.push(`#${number}-${j+1}（${e.message}）`);error=e.message;}
      }
    } catch(e){guard(); if(e.requiresLogin)throw e; error=e.message||String(e);}
    if(error)result.failedShots.push(number);else result.completedShots++;
    result.shotResults.push({shotNumber:number,status:error?'failed':expected?'downloaded':'empty',expectedVideos:expected,completedVideos:completed,message:!expected&&!error?'没有内容下载':'',error});
    if(typeof options.onProgress==='function')await options.onProgress({phase:'shot',shotNumber:number,completedShots:result.completedShots,totalShots:shots.length});
  }
  result.completedVideos=result.videos.length;
  result.complete=result.failedShots.length===0;
  result.failureReason=result.complete?'':result.shotResults.filter(r=>r.error).map(r=>`#${r.shotNumber} ${r.error}`).join('；');
  return result;
}

async function collectVideosByShotMaterialPanel(chapterName = "", onVideoReady = null, options = {}) {
  if (!options.costOnly) return collectVideosByCurrentApi(chapterName, onVideoReady, options);
  throw new Error("章节一键扫描功能已移除。");
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const costOnly = options?.costOnly === true;
  const shotLabelPattern = /^#\s*(\d{1,3})$/;
  const datePattern = /^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}$/;
  const ownText = (element) => textOf([...element.childNodes]
    .filter((node) => node.nodeType === Node.TEXT_NODE)
    .map((node) => node.textContent || "")
    .join(" "));
  const elementLabel = (element) => ownText(element)
    || (element.children.length === 0 ? textOf(element.textContent || "") : "");
  const semanticLabel = (element) => textOf(element?.innerText || element?.textContent || "").replace(/\s+/g, "");
  const isOriginalLabel = (element) => elementLabel(element).replace(/\s+/g, "") === "原视频"
    || (element?.children?.length === 0 && semanticLabel(element) === "原视频");
  const descendants = (root = document.body) => [root, ...root.querySelectorAll("*")];
  const isVisible = (element) => {
    if (!element?.isConnected) return false;
    const rect = element.getBoundingClientRect();
    const style = getComputedStyle(element);
    return rect.width > 1 && rect.height > 1 && style.display !== "none" && style.visibility !== "hidden";
  };
  const click = (element) => dispatchEpisodeCardClick(element);
  const backgroundUrl = (element) => {
    if (!element) return "";
    const candidates = [element, ...element.querySelectorAll("*")].slice(0, 80);
    for (const candidate of candidates) {
      try {
        const value = getComputedStyle(candidate).backgroundImage || "";
        const match = value.match(/url\(["']?(.+?)["']?\)/i);
        if (match?.[1]) return normalizeUrl(match[1]) || "";
      } catch {}
    }
    return "";
  };
  const looksClickable = (element) => {
    if (!element) return false;
    const marker = `${element.tagName || ""} ${element.className || ""} ${element.getAttribute?.("role") || ""}`.toLowerCase();
    if (/button|cursor-pointer|clickable|role.*button/.test(marker) || element.hasAttribute?.("onclick")) return true;
    try { return getComputedStyle(element).cursor === "pointer"; } catch { return false; }
  };

  const getShots = () => {
    const labels = descendants().filter((element) => shotLabelPattern.test(elementLabel(element)) && isVisible(element));
    const shots = [];
    const seenNumbers = new Set();
    labels.forEach((label) => {
      const number = Number(elementLabel(label).match(shotLabelPattern)?.[1]);
      if (!number || seenNumbers.has(number)) return;
      let card = label;
      let best = null;
      for (let depth = 0; card && depth < 10; depth += 1, card = card.parentElement) {
        const ownLabels = descendants(card).filter((element) => shotLabelPattern.test(elementLabel(element)));
        const rect = card.getBoundingClientRect();
        const reasonableCard = rect.width >= 80 && rect.width <= 700 && rect.height >= 55 && rect.height <= 500;
        if (ownLabels.length === 1 && reasonableCard) {
          best = card;
          const hasVisual = Boolean(card.querySelector("video, img")) || Boolean(backgroundUrl(card));
          if (hasVisual || looksClickable(card)) break;
        }
      }
      card = best;
      if (!card) return;
      seenNumbers.add(number);
      shots.push({ number, card, label });
    });
    return shots.sort((left, right) => left.number - right.number);
  };

  const getReportedShotCount = () => {
    const text = String(document.body?.innerText || document.body?.textContent || "");
    const counts = [...text.matchAll(/可播放\s*(\d{1,3})\s*镜头/g)]
      .map((match) => Number(match[1])).filter((value) => value > 0 && value <= 300);
    return counts.length ? Math.max(...counts) : 0;
  };

  const getShotScrollHosts = () => descendants().filter((element) => {
    if (!element || element === document.body) return false;
    const rect = element.getBoundingClientRect();
    return element.scrollWidth > element.clientWidth + 120
      && element.clientWidth > 360
      && rect.width > 360
      && rect.bottom > (window.innerHeight || 900) * 0.55;
  });

  const revealShotNumber = async (shotNumber, reportedCount = 0) => {
    for (let attempt = 0; attempt < 5; attempt += 1) {
      throwIfEpisodeDownloadCancelled();
      const found = getShots().find((shot) => shot.number === shotNumber);
      if (found) return found;
      const ratio = reportedCount > 1 ? Math.min(1, Math.max(0, (shotNumber - 1) / (reportedCount - 1))) : attempt / 4;
      getShotScrollHosts().forEach((host) => {
        host.scrollLeft = Math.round(Math.max(0, host.scrollWidth - host.clientWidth) * ratio);
      });
      await sleep(260);
    }
    return getShots().find((shot) => shot.number === shotNumber) || null;
  };

  let cachedMaterialPanel = null;
  const findMaterialPanel = () => {
    if (cachedMaterialPanel?.isConnected) return cachedMaterialPanel;
    cachedMaterialPanel = null;
    const elements = descendants();
    const heading = elements.find((element) => elementLabel(element).replace(/\s+/g, "") === "视频素材区"
      || semanticLabel(element) === "视频素材区");
    if (!heading) return null;
    const countElement = elements.find((element) => /^共\d+个素材$/.test(semanticLabel(element)));
    let panel = heading;
    for (let depth = 0; panel && depth < 10; depth += 1, panel = panel.parentElement) {
      const hasHeading = panel.contains(heading);
      const hasCount = !countElement || panel.contains(countElement);
      const rect = panel.getBoundingClientRect();
      // 空分镜本来就没有“原视频”标签，不能用 hasOriginal 作为
      // 素材区存在的前提；标题 + 数量/空状态即可确认面板。
      const panelText = semanticLabel(panel);
      const hasMaterialState = hasCount || /共\s*\d+\s*个素材|暂无(?:数据|内容|素材|视频)|无素材/.test(panelText);
      if (hasHeading && hasMaterialState && rect.width > 180) {
        cachedMaterialPanel = panel;
        return panel;
      }
    }
    return heading.parentElement;
  };

  const readOriginalMaterialCards = () => {
    const panel = findMaterialPanel();
    if (!panel) return { panel: null, cards: [], originalLabelCount: 0, fingerprint: "", stateFingerprint: "", emptyEvidence: false };
    const labels = descendants(panel).filter((element) => isOriginalLabel(element) && isVisible(element));
    const cards = [];
    const seenCards = new Set();
    labels.forEach((label) => {
      let node = label.parentElement;
      let card = null;
      let fallback = null;
      for (let depth = 0; node && node !== panel && depth < 8; depth += 1, node = node.parentElement) {
        const originalLabels = descendants(node).filter(isOriginalLabel);
        if (originalLabels.length !== 1) continue;
        const rect = node.getBoundingClientRect();
        if (rect.width < 45 || rect.height < 45 || rect.width > 700 || rect.height > 650) continue;
        fallback = node;
        const dateElement = descendants(node).find((element) => datePattern.test(elementLabel(element)));
        const hasVisual = Boolean(node.querySelector("img, video")) || Boolean(backgroundUrl(node));
        if (dateElement || hasVisual || looksClickable(node)) {
          card = node;
          if (dateElement || (hasVisual && looksClickable(node))) break;
        }
      }
      card = card || fallback;
      if (!card || seenCards.has(card)) return;
      seenCards.add(card);
      const dateElement = descendants(card).find((element) => datePattern.test(elementLabel(element)));
      const time = dateElement ? elementLabel(dateElement) : "";
      const media = card.querySelector("img, video");
      const thumbnail = normalizeUrl(media?.currentSrc || media?.src || media?.getAttribute?.("data-src") || "")
        || backgroundUrl(card) || null;
      cards.push({ card, time, timeMs: new Date(time.replace(" ", "T")).getTime() || 0, thumbnail });
    });
    cards.sort((left, right) => (left.timeMs || 0) - (right.timeMs || 0));
    cards.forEach((item, index) => {
      item.index = index;
      // 不把当前 DOM 序号写入身份键。素材区横向滚动或虚拟化后，同一张卡的
      // 可见序号会变化；使用序号会导致找不到目标后错误回退到相邻卡。
      item.key = `${item.time}|${item.thumbnail || ""}`;
    });
    const panelText = semanticLabel(panel).slice(0, 1200);
    const countLabels = descendants(panel).map((element) => semanticLabel(element))
      .filter((label) => /^共\d+个素材$/.test(label));
    const countMatch = countLabels[0]?.match(/^共(\d+)个素材$/);
    const materialCount = countMatch ? Number(countMatch[1]) : null;
    const nonOriginalLabels = descendants(panel).filter((element) => {
      if (!isVisible(element) || element.children?.length) return false;
      return /^(?:增强视频|增强素材|失败视频|生成失败)$/.test(semanticLabel(element));
    });
    const explicitlyEmptyText = /暂无(?:数据|内容|素材|视频)|没有(?:内容|素材|视频)|无(?:内容|素材|视频)|生成失败|空状态/.test(panelText);
    const stillLoading = /正在(?:加载|读取|生成|处理)|加载中|读取中|生成中|处理中/.test(panelText);
    // “共0个素材”、明确空状态，或素材区已给出稳定数量但没有任何“原视频”，都属于
    // 当前分镜没有可下载内容。加载中的瞬态不能提前判空。
    const emptyEvidence = cards.length === 0 && !stillLoading
      && (materialCount !== null || explicitlyEmptyText);
    // 831 的选中卡角标有时被“…”菜单遮住，DOM 里只能识别到 1 个“原视频”，
    // 但素材区顶部仍准确显示“共2个素材”。当面板没有任何增强/失败标签时，
    // 这个总数就是本分镜应计费的原视频卡片数，不能继续按可见角标少算一半。
    const originalCardCount = Math.max(
      cards.length,
      labels.length,
      materialCount > 0 && labels.length > 0 && nonOriginalLabels.length === 0
        && !/增强视频|增强素材|生成失败|失败视频/.test(panelText) ? materialCount : 0
    );
    const fingerprint = cards.map((item) => `${item.time}|${item.thumbnail || ""}`).join("||");
    return {
      panel,
      cards,
      originalLabelCount: labels.length,
      originalCardCount,
      materialCount,
      emptyEvidence,
      emptyReason: materialCount === 0
        ? "视频素材区显示0个素材"
        : (explicitlyEmptyText ? "视频素材区没有可下载的原视频" : "视频素材区没有原视频内容"),
      // “共 N 个素材”包含增强/失败素材；完整性必须以实际“原视频”卡片数为准。
      fingerprint,
      stateFingerprint: `${fingerprint}|count:${materialCount === null ? "?" : materialCount}|empty:${emptyEvidence ? 1 : 0}|${panelText.slice(0, 240)}`,
    };
  };

  const getMaterialScrollHosts = (panel = findMaterialPanel()) => {
    if (!panel) return [];
    const candidates = [panel, ...descendants(panel)];
    return candidates.filter((element, index) => {
      if (!element || candidates.indexOf(element) !== index) return false;
      try {
        const rect = element.getBoundingClientRect();
        return element.scrollWidth > element.clientWidth + 30
          && element.clientWidth > 90 && rect.width > 90 && rect.height > 40;
      } catch { return false; }
    });
  };

  const mergeOriginalMaterialSnapshots = (snapshots) => {
    const usable = (snapshots || []).filter((snapshot) => snapshot?.panel);
    if (!usable.length) return readOriginalMaterialCards();
    const base = usable[usable.length - 1];
    const cardsByKey = new Map();
    usable.forEach((snapshot) => (snapshot.cards || []).forEach((item) => {
      if (item?.key && !cardsByKey.has(item.key)) cardsByKey.set(item.key, item);
    }));
    const cards = [...cardsByKey.values()].sort((left, right) =>
      (left.timeMs || 0) - (right.timeMs || 0) || String(left.key).localeCompare(String(right.key)));
    cards.forEach((item, index) => { item.index = index; });
    const fingerprint = cards.map((item) => item.key).join("||");
    return {
      ...base,
      cards,
      originalLabelCount: Math.max(cards.length, ...usable.map((snapshot) => Number(snapshot.originalLabelCount) || 0)),
      originalCardCount: Math.max(cards.length, ...usable.map((snapshot) => Number(snapshot.originalCardCount) || 0)),
      fingerprint,
      stateFingerprint: `${fingerprint}|count:${base.materialCount === null ? "?" : base.materialCount}|empty:${base.emptyEvidence ? 1 : 0}`,
      emptyEvidence: cards.length === 0 && base.emptyEvidence === true,
    };
  };

  const collectAllOriginalMaterialCards = async () => {
    const initial = readOriginalMaterialCards();
    // 页面明确报告全部素材数，且原视频卡已全部挂载时无需再横向扫四遍。
    // 数量未知或存在其他素材时仍完整遍历，不能仅凭可见卡数推测完整。
    if (isEpisodeMaterialSnapshotFullyMounted(initial)) return initial;
    const hosts = getMaterialScrollHosts(initial.panel);
    if (!hosts.length) return initial;
    const snapshots = [initial];
    const positions = hosts.map((host) => host.scrollLeft);
    for (const ratio of [0, 0.34, 0.67, 1]) {
      throwIfEpisodeDownloadCancelled();
      hosts.forEach((host) => {
        host.scrollLeft = Math.round(Math.max(0, host.scrollWidth - host.clientWidth) * ratio);
      });
      await sleep(180);
      snapshots.push(readOriginalMaterialCards());
    }
    hosts.forEach((host, index) => { host.scrollLeft = positions[index] || 0; });
    await sleep(100);
    return mergeOriginalMaterialSnapshots(snapshots);
  };

  const revealOriginalMaterialCard = async (materialKey) => {
    let current = readOriginalMaterialCards();
    let material = current.cards.find((item) => item.key === materialKey);
    if (material) return { snapshot: current, material };
    const hosts = getMaterialScrollHosts(current.panel);
    for (const ratio of [0, 0.25, 0.5, 0.75, 1]) {
      hosts.forEach((host) => {
        host.scrollLeft = Math.round(Math.max(0, host.scrollWidth - host.clientWidth) * ratio);
      });
      await sleep(160);
      current = readOriginalMaterialCards();
      material = current.cards.find((item) => item.key === materialKey);
      if (material) return { snapshot: current, material };
    }
    return { snapshot: current, material: null };
  };

  const httpVideoCandidate = (rawUrl, source = "") => {
    const url = normalizeUrl(rawUrl);
    if (!url || !/^https?:/i.test(url)) return null;
    let parsed;
    try { parsed = new URL(url); } catch { return null; }
    const path = parsed.pathname.toLowerCase();
    if (/\.(?:jpe?g|png|gif|webp|avif|svg|css|js|json|woff2?|ttf|ico|ts|m4s)(?:$|[?#])/i.test(path)) return null;
    // 播放列表不是最终视频文件，不能直接保存成 mp4；等待其对应的真实媒体地址。
    if (/\.m3u8(?:$|[?#])/i.test(path)) return null;
    if (/\/video-storyboarding\/\d+\/storyboard\//i.test(path)) return null;
    if (/\/api\//i.test(path) && !/\.(?:mp4|webm|mov|m4v|flv)(?:$|[?#])/i.test(path)
      && !/\/oss\/videos?\//i.test(path)) return null;
    let score = 0;
    if (/\.(?:mp4|webm|mov|m4v|flv)(?:$|[?#])/i.test(path)) score += 140;
    if (/\/oss\/videos?\//i.test(path)) score += 110;
    if (/player|media-element/.test(source)) score += 100;
    if (/card-data/.test(source)) score += 90;
    if (/resource-video/.test(source)) score += 75;
    if (/capture-(?:api|media|fetch|xhr)|api-video/.test(source)) score += 115;
    if (/(?:^|[\/_-])(video|media|stream|play|download)(?:[\/_-]|$)/i.test(path)) score += 45;
    if (/cdn|aliyun|oss|cos|s3/i.test(parsed.hostname)) score += 25;
    return score >= 70 ? { url, score, source } : null;
  };

  const readCardCandidates = (card) => {
    if (!card) return [];
    const candidates = [];
    descendants(card).forEach((element) => {
      if (element.tagName === "IMG") return;
      const values = [
        element.currentSrc, element.src, element.href,
        element.getAttribute?.("data-video-url"), element.getAttribute?.("data-play-url"),
        element.getAttribute?.("data-download-url"), element.getAttribute?.("data-url"), element.getAttribute?.("data-src"),
      ];
      values.forEach((value) => {
        const candidate = httpVideoCandidate(value, element.tagName === "VIDEO" || element.tagName === "SOURCE" ? "player" : "card-data");
        if (candidate) candidates.push(candidate);
      });
    });
    return candidates;
  };

  const readCentralPlayerCandidates = (panel) => {
    const rows = [];
    [...document.querySelectorAll("video")].forEach((video) => {
      if (!isVisible(video) || panel?.contains(video)) return;
      const rect = video.getBoundingClientRect();
      if (rect.width < 180 || rect.height < 90) return;
      if (rect.top > (window.innerHeight || 900) * 0.72 && rect.height < 260) return;
      const area = rect.width * rect.height;
      const values = [video.currentSrc, video.src, ...[...video.querySelectorAll("source[src]")].map((source) => source.src)];
      values.forEach((value) => {
        const candidate = httpVideoCandidate(value, "player-media-element");
        if (candidate) rows.push({ ...candidate, score: candidate.score + Math.min(60, area / 10000), area });
      });
    });
    return rows.sort((left, right) => right.score - left.score);
  };

  const resourceSnapshot = () => {
    try {
      return performance.getEntriesByType("resource").map((entry) => ({
        key: `${entry.name}|${entry.startTime}`,
        name: entry.name,
        startTime: Number(entry.startTime) || 0,
        initiatorType: String(entry.initiatorType || ""),
      }));
    } catch {
      return [];
    }
  };

  const readCapturedEntries = () => {
    try {
      if (Array.isArray(window.__huahuaEpisodeCapture?.entries)) {
        return window.__huahuaEpisodeCapture.entries.slice(-1000);
      }
    } catch {}
    try {
      const bridge = document.getElementById("__huahua_episode_capture_bridge");
      const payload = bridge?.textContent ? JSON.parse(bridge.textContent) : null;
      return Array.isArray(payload?.entries) ? payload.entries : [];
    } catch {
      return [];
    }
  };

  const apiFallbackEntries = [];
  const chapterId = String(location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || "");
  const addApiFallback = (rawUrl, key, meta, path) => {
    const candidate = httpVideoCandidate(rawUrl, "api-video");
    if (!candidate) return;
    apiFallbackEntries.push({
      url: candidate.url,
      at: 0,
      source: "api-video",
      key: String(key || ""),
      path: String(path || ""),
      meta: { ...(meta || {}) },
    });
  };
  const walkApiFallback = (value, inheritedMeta = {}, path = "$", depth = 0, seen = new WeakSet()) => {
    if (depth > 9 || value === null || value === undefined || typeof value !== "object" || seen.has(value)) return;
    seen.add(value);
    const meta = { ...inheritedMeta };
    if (!Array.isArray(value)) {
      Object.keys(value).forEach((key) => {
        const child = value[key];
        if (/^(?:id|type|status|name|title|createTime|createdAt|updateTime|updatedAt|sort|sortIndex|order|index|chapterId|chapterSenceId|chapterSceneId|sceneId|senceId|fragmentId|clipId|videoType|materialType|selected|isSelected|cover|thumbnail|poster)$/i.test(key)
          && child !== null && child !== undefined && typeof child !== "object") {
          meta[key] = String(child).slice(0, 180);
        }
      });
    }
    if (Array.isArray(value)) {
      value.slice(0, 2000).forEach((child, index) => walkApiFallback(child, meta, `${path}[${index}]`, depth + 1, seen));
      return;
    }
    Object.keys(value).slice(0, 500).forEach((key) => {
      const child = value[key];
      const childPath = `${path}.${key}`;
      if (typeof child === "string" && (/video|play|stream|download|media|output/i.test(key)
        || /\.(?:mp4|webm|mov|m4v|flv|m3u8)(?:$|[?#])/i.test(child))) {
        addApiFallback(child, key, meta, childPath);
      }
      if (child && typeof child === "object") walkApiFallback(child, meta, childPath, depth + 1, seen);
    });
  };
  const loadApiFallbackEntries = async () => {
    if (!chapterId) return;
    const requests = [
      ["/api/chapterSence/queryByChapterId", { chapterId }],
      ["/api/chapterSence/queryById", { id: chapterId }],
      ["/api/chapterVideo/queryByChapterId", { chapterId }],
      ["/api/chapterClip/queryByChapterId", { chapterId }],
    ];
    const results = await Promise.allSettled(requests.map(([path, params]) => apiFetch(path, params)));
    results.forEach((result, index) => {
      if (result.status === "fulfilled") walkApiFallback(result.value, {}, requests[index][0]);
    });
    const seen = new Set();
    for (let index = apiFallbackEntries.length - 1; index >= 0; index -= 1) {
      const entry = apiFallbackEntries[index];
      const identity = `${entry.url}|${entry.key}|${JSON.stringify(entry.meta)}`;
      if (seen.has(identity)) apiFallbackEntries.splice(index, 1);
      else seen.add(identity);
    }
  };

  const episodeEntryCandidates = (material, shotNumber, clickWallTime, beforeCaptureKeys) => {
    const entries = [...readCapturedEntries(), ...apiFallbackEntries];
    const rows = [];
    entries.forEach((entry) => {
      const source = `capture-${String(entry?.source || "resource")}`.toLowerCase();
      const candidate = httpVideoCandidate(entry?.url, source);
      if (!candidate) return;
      const binding = getEpisodeCapturedEntryBinding(entry, material, shotNumber, clickWallTime, beforeCaptureKeys);
      // API 序号可能是 0 基或 1 基，不能仅凭 order/index 把相邻分镜绑定；
      // 必须匹配当前红框卡的时间/缩略图，或确实是本次点击后新触发的媒体加载。
      if (!binding.admitted) return;
      rows.push({
        ...candidate,
        binding,
        score: candidate.score + (binding.clickedMediaEvent ? 90 : 0)
          + (binding.timeMatch ? 260 : 0) + (binding.thumbMatch ? 180 : 0) + (binding.shotMatch ? 40 : 0),
      });
    });
    return chooseEpisodeCapturedCandidates(rows);
  };

  // 每个分镜独立累计交互等待，不包含文件下载 ACK；长章不会耗尽后续分镜预算。
  const maxInteractionWaitMs = costOnly ? 42000 : 90000;
  let interactionWaitMs = 0;
  let fastBoundVideos = 0;
  const hasInteractionBudget = (startedAt = Date.now()) =>
    interactionWaitMs + Math.max(0, Date.now() - startedAt) < maxInteractionWaitMs;

  const chooseClickedVideoUrl = async (materialKey, materialIndex, previousUrl, shotNumber) => {
    for (let attempt = 0; attempt < 2; attempt += 1) {
      throwIfEpisodeDownloadCancelled();
      if (!hasInteractionBudget()) return null;
      const interactionStarted = Date.now();
      const located = await revealOriginalMaterialCard(materialKey);
      const snapshot = located.snapshot;
      let material = located.material;
      if (!material) {
        interactionWaitMs += Date.now() - interactionStarted;
        return null;
      }
      const boundEntries = [...readCapturedEntries(), ...apiFallbackEntries]
        .filter((entry) => httpVideoCandidate(entry?.url, "api-video"));
      const bound = chooseEpisodeBoundVideoCandidate(readCardCandidates(material.card), boundEntries, material, shotNumber, previousUrl);
      if (bound) {
        fastBoundVideos++;
        interactionWaitMs += Date.now() - interactionStarted;
        return bound;
      }
      material.card.scrollIntoView({ block: "center", inline: "center", behavior: "auto" });
      await sleep(180);
      const beforePlayer = readCentralPlayerCandidates(snapshot.panel)[0]?.url || "";
      const beforeResources = resourceSnapshot();
      const beforeKeys = new Set(beforeResources.map((entry) => entry.key));
      const beforeCaptureKeys = new Set(readCapturedEntries().map((entry) => getEpisodeCapturedEntryBinding(
        entry, material, shotNumber, Number.MAX_SAFE_INTEGER, new Set()
      ).identity));
      const clickStart = performance.now();
      const clickWallTime = Date.now();
      const materialClickTargets = getEpisodeCardClickTargets(material.card, null);
      click(materialClickTargets[attempt % Math.max(1, materialClickTargets.length)] || material.card);

      const previousIdentity = episodeVideoResourceIdentity(previousUrl);
      let lastCandidateIdentity = "";
      let stablePasses = 0;
      const started = Date.now();
      while (Date.now() - started < 6000 && hasInteractionBudget(interactionStarted)) {
        throwIfEpisodeDownloadCancelled();
        await sleep(220);
        const current = readOriginalMaterialCards();
        material = current.cards.find((item) => item.key === materialKey) || material;
        const directCandidates = [
          ...readCardCandidates(material.card),
          ...readCentralPlayerCandidates(current.panel),
        ];
        const hasFreshDirect = directCandidates.some((candidate) => candidate?.url
          && episodeVideoResourceIdentity(candidate.url) !== previousIdentity);
        const candidates = [...directCandidates];
        // 卡片或中央播放器已有明确直链时优先使用；捕获/API/Performance 只在 blob 播放器
        // 或旧地址尚未切换时兜底，避免无关后台响应压过当前红框卡片。
        if (!hasFreshDirect) {
          candidates.push(...episodeEntryCandidates(material, shotNumber, clickWallTime, beforeCaptureKeys));
          const resourceCandidates = [];
          resourceSnapshot().forEach((entry) => {
            if (beforeKeys.has(entry.key) || entry.startTime + 50 < clickStart) return;
            const source = /video|media/i.test(entry.initiatorType) ? "resource-video" : "resource";
            const candidate = httpVideoCandidate(entry.name, source);
            if (candidate) resourceCandidates.push(candidate);
          });
          candidates.push(...chooseUniqueEpisodeVideoCandidates(resourceCandidates));
        }
        // 首张卡片可能在进入页面时已经选中，播放器又使用 blob:；此时重新点击可能命中缓存，
        // Performance 不会产生新记录。仅对首个尚无旧地址的选中卡，回看最近的强视频资源。
        if (!hasFreshDirect && !previousUrl && Date.now() - started > 900 && isEpisodeCardExplicitlySelected(material.card)) {
          const existingCandidates = [];
          beforeResources.slice(-20).reverse().forEach((entry) => {
            const source = /video|media/i.test(entry.initiatorType) ? "resource-video-existing" : "resource-existing";
            const candidate = httpVideoCandidate(entry.name, source);
            if (candidate) existingCandidates.push(candidate);
          });
          candidates.push(...chooseUniqueEpisodeVideoCandidates(existingCandidates));
        }
        candidates.sort((left, right) => right.score - left.score);
        const selected = candidates.find((candidate) => {
          if (!candidate.url || episodeVideoResourceIdentity(candidate.url) === previousIdentity) return false;
          const changedPlayer = candidate.url !== beforePlayer;
          const belongsToClickedCard = /card-data|resource|capture-|api-video/.test(candidate.source)
            || isEpisodeCardExplicitlySelected(material.card);
          return changedPlayer || belongsToClickedCard || (!beforePlayer && Date.now() - started > 700);
        });
        const candidateUrl = selected?.url || "";
        const candidateIdentity = episodeVideoResourceIdentity(candidateUrl);
        stablePasses = candidateIdentity && candidateIdentity === lastCandidateIdentity ? stablePasses + 1 : 0;
        lastCandidateIdentity = candidateIdentity;
        // 相邻分镜必须取得新的播放器地址；不能把 #3 的旧地址再次记到 #4。
        if (stablePasses >= 2 && candidateUrl && candidateIdentity && candidateIdentity !== previousIdentity) {
          interactionWaitMs += Date.now() - interactionStarted;
          return { videoUrl: candidateUrl, identity: candidateIdentity, source: selected.source };
        }
      }
      interactionWaitMs += Date.now() - interactionStarted;
      await sleep(500);
    }
    return null;
  };

  let shots = [];
  const observedShotNumbers = new Set();
  let reportedShotCount = getReportedShotCount();
  // 接口兜底与 DOM 分镜发现并行进行，不额外拖慢页面扫描。
  const apiFallbackReady = Promise.race([
    loadApiFallbackEntries(),
    sleep(1500),
  ]).catch(() => undefined);
  let previousShellSignature = "";
  let stableShellPasses = 0;
  let stableChapterEmptyPasses = 0;
  let confirmedChapterEmpty = false;
  let storyboardShellSeen = false;
  const discoveryStarted = Date.now();
  let discoveryRound = 0;
  if (options?.onlyActiveShot !== true) getShotScrollHosts().forEach((host) => { host.scrollLeft = 0; });
  // NavigationCompleted 只表示 HTML 导航结束；分镜卡和“视频素材区”由 React
  // 随后异步挂载。必须在同一文档里耐心等待两边都出现并连续稳定，不能急着让宿主刷新。
  while (Date.now() - discoveryStarted < (costOnly ? 20000 : 60000)) {
    throwIfEpisodeDownloadCancelled();
    shots = getShots();
    shots.forEach((shot) => observedShotNumbers.add(shot.number));
    reportedShotCount = Math.max(reportedShotCount, getReportedShotCount());
    // 即使页面没有“可播放 N 镜头”文字，也从最左到最右完整扫过
    // 虚拟化分镜条，避免页面初始停在后段时漏掉中间分镜。
    if (options?.onlyActiveShot !== true) {
      const sweep = [0, .25, .5, .75, 1][discoveryRound++ % 5];
      getShotScrollHosts().forEach((host) => { host.scrollLeft = Math.round(Math.max(0, host.scrollWidth - host.clientWidth) * sweep); });
      await sleep(180);
      getShots().forEach((shot) => observedShotNumbers.add(shot.number));
    }
    if (options?.onlyActiveShot !== true && reportedShotCount > observedShotNumbers.size) {
      getShotScrollHosts().forEach((host) => {
        const remaining = Math.max(0, host.scrollWidth - host.clientWidth);
        host.scrollLeft = Math.min(remaining, host.scrollLeft + Math.max(240, Math.round(host.clientWidth * 0.7)));
      });
      await sleep(260);
      getShots().forEach((shot) => observedShotNumbers.add(shot.number));
    }
    const materialPanelReady = Boolean(findMaterialPanel());
    const shellMaterial = materialPanelReady ? readOriginalMaterialCards() : null;
    const explicitEmptyChapter = observedShotNumbers.size === 0 && reportedShotCount === 0
      && shellMaterial?.emptyEvidence === true && shellMaterial?.materialCount === 0
      && Date.now() - discoveryStarted >= 3500;
    stableChapterEmptyPasses = explicitEmptyChapter ? stableChapterEmptyPasses + 1 : 0;
    if (stableChapterEmptyPasses >= 3) {
      confirmedChapterEmpty = true;
      storyboardShellSeen = true;
      break;
    }
    const observedSignature = [...observedShotNumbers].sort((left, right) => left - right).join(",");
    const allReportedShotsSeen = options?.onlyActiveShot === true
      ? getShots().some((shot) => isEpisodeShotSelected(shot.card, shot.label))
      : (!reportedShotCount || observedShotNumbers.size >= reportedShotCount);
    const signature = `${observedSignature}|${reportedShotCount}|${materialPanelReady ? 1 : 0}`;
    stableShellPasses = observedShotNumbers.size && allReportedShotsSeen && materialPanelReady && signature === previousShellSignature
      ? stableShellPasses + 1
      : (observedShotNumbers.size && allReportedShotsSeen && materialPanelReady ? 1 : 0);
    previousShellSignature = signature;
    if (stableShellPasses >= 5) {
      storyboardShellSeen = true;
      break;
    }
    await sleep(450);
  }
  // 再留一个短暂静置窗口，让 React 绑定完点击事件和首个素材请求。
  if (storyboardShellSeen) {
    await sleep(1200);
    shots = getShots();
    shots.forEach((shot) => observedShotNumbers.add(shot.number));
  }
  if (options?.onlyActiveShot !== true && reportedShotCount > 0 && reportedShotCount <= 300) {
    for (let shotNumber = 1; shotNumber <= reportedShotCount; shotNumber += 1) observedShotNumbers.add(shotNumber);
  }
  if (options?.onlyActiveShot !== true && observedShotNumbers.size) {
    const observedMax = Math.max(...observedShotNumbers);
    if (observedMax <= 300) for (let shotNumber = 1; shotNumber <= observedMax; shotNumber += 1) observedShotNumbers.add(shotNumber);
  }
  let shotNumbers = [...observedShotNumbers].sort((left, right) => left - right);
  if (options?.onlyActiveShot === true) {
    const selectedShot = getShots().find((shot) => isEpisodeShotSelected(shot.card, shot.label));
    if (selectedShot?.number) {
      shotNumbers = [selectedShot.number];
      reportedShotCount = 1;
    } else {
      shotNumbers = [];
      reportedShotCount = 0;
    }
  }
  const initialSelectedShotNumber = options?.onlyActiveShot === true ? 0
    : (getShots().find((shot) => isEpisodeShotSelected(shot.card, shot.label))?.number || 0);
  await apiFallbackReady;

  // 有些章节尚未生成任何分镜视频：页面会稳定显示“视频素材区 / 共0个素材”，
  // 但底部分镜卡也为空。它是合法的 0 元章节，不应继续等到扫描超时。
  if (confirmedChapterEmpty) {
    return {
      videos: [], complete: true, shotNumbers: [], shotCount: 0, completedShots: 0,
      expectedVideos: 0, completedVideos: 0, emptyShots: [], failedShots: [], failedMaterials: [],
      shotResults: [], failureReason: "", emptyChapter: true,
      debug: { chapterId, storyboardShellSeen: true, shellWaitMs: Date.now() - discoveryStarted,
        materialPanelFound: true, visibleOriginalCards: 0, reportedShotCount: 0,
        observedShotNumbers: [], traversalAttempts: 0, interactionWaitMs: 0 }
    };
  }

  const videoByBusinessKey = new Map();
  const expectedMaterialsByShot = new Map();
  const emptyShotReasons = new Map();
  const failedMaterialByBusinessKey = new Map();
  const failedShotReasons = new Map();
  const acceptedIdentityOwners = new Map();
  let lastAcceptedSignature = "";

  const activateShotAndReadMaterials = async (shotNumber) => {
    let materialSnapshot = null;
    for (let attempt = 0; attempt < 3 && !materialSnapshot; attempt += 1) {
      throwIfEpisodeDownloadCancelled();
      if (!hasInteractionBudget()) return null;
      const interactionStarted = Date.now();
      const currentShot = await revealShotNumber(shotNumber, reportedShotCount || shotNumbers.length);
      if (!currentShot) {
        interactionWaitMs += Date.now() - interactionStarted;
        continue;
      }
      currentShot.card.scrollIntoView({ block: "center", inline: "center", behavior: "auto" });
      await sleep(140);
      const before = readOriginalMaterialCards();
      before.playerSignature = readCentralPlayerCandidates(before.panel).map((item) => item.url).join("|");
      const clickTargets = getEpisodeCardClickTargets(currentShot.card, currentShot.label, document, "shot");
      if (!clickTargets.length) {
        interactionWaitMs += Date.now() - interactionStarted;
        failedShotReasons.set(shotNumber, "底部分镜缺少可安全点击的缩略图或视频预览");
        continue;
      }
      const wasSelected = isEpisodeShotSelected(currentShot.card, currentShot.label);
      const clickTarget = clickTargets[attempt % Math.max(1, clickTargets.length)] || currentShot.card;
      click(clickTarget);
      await sleep(160);
      if (closeAccidentalEpisodeEditDialog()) {
        await sleep(220);
        interactionWaitMs += Date.now() - interactionStarted;
        continue;
      }
      let lastFingerprint = "";
      let stable = 0;
      const started = Date.now();
      const timeout = attempt === 0 ? 4200 : 5600;
      while (Date.now() - started < timeout && hasInteractionBudget(interactionStarted)) {
        throwIfEpisodeDownloadCancelled();
        await sleep(220);
        if (closeAccidentalEpisodeEditDialog()) {
          await sleep(180);
          break;
        }
        const current = readOriginalMaterialCards();
        current.playerSignature = readCentralPlayerCandidates(current.panel).map((item) => item.url).join("|");
        const selectedShot = currentShot.card?.isConnected
          ? currentShot
          : getShots().find((shot) => shot.number === shotNumber);
        const currentStateFingerprint = current.stateFingerprint || current.fingerprint;
        stable = currentStateFingerprint && currentStateFingerprint === lastFingerprint ? stable + 1 : 0;
        lastFingerprint = currentStateFingerprint;
        const targetSelected = isEpisodeShotSelected(selectedShot?.card, selectedShot?.label);
        // 默认已选中的分镜可沿用当前稳定面板；从其他分镜切换时，即使蓝框已经出现，
        // 仍须等待右侧原视频卡实际变化/重建，避免网络稍慢时把上一分镜重复保存。
        const emptySnapshot = isEpisodeMaterialSnapshotEmpty(current);
        const emptyWaitMs = current.materialCount === 0 ? 320 : 1600;
        const stableEmpty = emptySnapshot && stable >= (current.materialCount === 0 ? 1 : 2) && Date.now() - started >= emptyWaitMs;
        const confirmedCurrentShot = isEpisodeShotPanelConfirmed(before, current, wasSelected, targetSelected, stableEmpty);
        if ((current.cards.length && stable >= 2 && confirmedCurrentShot) || (stableEmpty && confirmedCurrentShot)) {
          current.empty = stableEmpty;
          materialSnapshot = current;
          break;
        }
      }
      interactionWaitMs += Date.now() - interactionStarted;
      if (!materialSnapshot) await sleep(320);
    }
    // 素材栏可能横向虚拟化。确认分镜后完整扫过素材栏，避免 #3 有 3 个原视频
    // 却只看到/保存当前挂载的 2 个。
    if (materialSnapshot?.cards?.length) {
      const expanded = await collectAllOriginalMaterialCards();
      if (expanded.cards.length >= materialSnapshot.cards.length) materialSnapshot = expanded;
    }
    return materialSnapshot;
  };

  const processShot = async (shotNumber) => {
    if (!costOnly) interactionWaitMs = 0;
    if (typeof options?.onProgress === "function") {
      try { options.onProgress({ current: shotNumbers.indexOf(shotNumber) + 1, total: shotNumbers.length, shotNumber }); } catch {}
    }
    const materialSnapshot = await activateShotAndReadMaterials(shotNumber);
    const activeShot = getShots().find((shot) => shot.number === shotNumber);
    const shotDurationSeconds = readVideoDurationSeconds(activeShot?.card);
    if (materialSnapshot?.empty === true) {
      expectedMaterialsByShot.set(shotNumber, 0);
      emptyShotReasons.set(shotNumber, materialSnapshot.emptyReason || "没有内容可下载");
      failedShotReasons.delete(shotNumber);
      return true;
    }
    if (!materialSnapshot?.cards.length) {
      failedShotReasons.set(shotNumber, "未能确认下方分镜卡已切换到右侧原视频素材区");
      return false;
    }
    emptyShotReasons.delete(shotNumber);
    const expectedForShot = Math.max(
      expectedMaterialsByShot.get(shotNumber) || 0,
      materialSnapshot.cards.length,
      Number(materialSnapshot.originalLabelCount) || 0,
      Number(materialSnapshot.originalCardCount) || 0
    );
    expectedMaterialsByShot.set(shotNumber, expectedForShot);

    let shotCompleted = true;
    // 费用扫描不能用“预计数量”补造素材。虚拟列表尚未展开时，旧逻辑会把
    // 不存在的卡片按 15 秒写入账本，造成视频数量和分钟数同时虚高。
    if (costOnly && expectedForShot > materialSnapshot.cards.length) {
      failedShotReasons.set(shotNumber, `原视频卡片未完整展开（应有 ${expectedForShot} 个，实际读取 ${materialSnapshot.cards.length} 个）`);
      shotCompleted = false;
    }
    const materialsToProcess = materialSnapshot.cards.length;
    for (let materialIndex = 0; materialIndex < materialsToProcess; materialIndex += 1) {
      const material = materialSnapshot.cards[materialIndex] || {};
      const businessKey = `${shotNumber}|${materialIndex + 1}`;
      if (videoByBusinessKey.has(businessKey)) continue;
      if (costOnly) {
        // 费用扫描只需要右侧“原视频”卡片的数量和秒数，不需要取得或去重
        // 下载地址。优先使用下方分镜卡显示的时长（例如 00:15），因为中央
        // 播放器有时只加载到 13 秒预览，不能据此少算一次 15 秒生成费用。
        const materialDurationSeconds = readVideoDurationSeconds(material.card);
        const rawDurationSeconds = shotDurationSeconds || materialDurationSeconds || 15;
        const durationSeconds = Math.max(1, Math.round(rawDurationSeconds));
        videoByBusinessKey.set(businessKey, {
          name: `分镜${shotNumber}_原视频${materialIndex + 1}`,
          videoUrl: `huahua-cost://${chapterId}/${shotNumber}/${materialIndex + 1}`,
          thumbnail: material.thumbnail,
          sceneName: chapterName || `分镜${shotNumber}`,
          sceneOrder: shotNumber,
          sceneVideoIndex: materialIndex + 1,
          sceneExpectedVideoCount: materialSnapshot.cards.length,
          durationSeconds,
          durationEstimated: !shotDurationSeconds && !materialDurationSeconds,
          source: "storyboard-cost-original-card",
        });
        continue;
      }
      let materialSaved = false;
      let blockedSignature = lastAcceptedSignature;
      let lastDeliveryError = "";
      // 地址过期或保存端拒绝时，重新点击同一张红框卡片以取得新签名地址。
      for (let deliveryAttempt = 0; deliveryAttempt < 3 && !materialSaved; deliveryAttempt += 1) {
        throwIfEpisodeDownloadCancelled();
        const accepted = await chooseClickedVideoUrl(material.key, materialIndex, blockedSignature, shotNumber);
        if (!accepted?.videoUrl) break;
        const acceptedIdentity = accepted.identity || episodeVideoResourceIdentity(accepted.videoUrl);
        const previousOwner = acceptedIdentityOwners.get(acceptedIdentity);
        if (!acceptedIdentity || (previousOwner && previousOwner !== businessKey)) {
          lastDeliveryError = previousOwner
            ? `该原视频已属于分镜素材 ${previousOwner.replace("|", "-")}，正在重新读取当前卡片`
            : "当前原视频地址无法建立稳定标识";
          blockedSignature = accepted.videoUrl;
          await sleep(500);
          continue;
        }
        const materialDurationSeconds = readVideoDurationSeconds(material.card) || shotDurationSeconds;
        const row = {
          name: `分镜${shotNumber}_原视频${materialIndex + 1}`,
          videoUrl: accepted.videoUrl,
          thumbnail: material.thumbnail,
          sceneName: chapterName || `分镜${shotNumber}`,
          sceneOrder: shotNumber,
          sceneVideoIndex: materialIndex + 1,
          sceneExpectedVideoCount: materialSnapshot.cards.length,
          timeMs: material.timeMs,
          durationSeconds: materialDurationSeconds || 15,
          durationEstimated: !materialDurationSeconds,
          source: `storyboard-original-video-card:${accepted.source || "unknown"}`,
        };
        if (typeof onVideoReady !== "function") {
          videoByBusinessKey.set(businessKey, row);
          acceptedIdentityOwners.set(acceptedIdentity, businessKey);
          lastAcceptedSignature = accepted.videoUrl;
          materialSaved = true;
          break;
        }
        try {
          const delivery = await onVideoReady(row, {
            shotNumber,
            materialIndex: materialIndex + 1,
            materialCount: materialSnapshot.cards.length,
            deliveryAttempt: deliveryAttempt + 1,
          });
          if (delivery !== false && delivery?.ok !== false) {
            videoByBusinessKey.set(businessKey, row);
            acceptedIdentityOwners.set(acceptedIdentity, businessKey);
            lastAcceptedSignature = accepted.videoUrl;
            materialSaved = true;
            break;
          }
          lastDeliveryError = delivery?.error || "保存端拒绝了该视频地址";
        } catch (error) {
          lastDeliveryError = error?.message || String(error);
        }
        blockedSignature = accepted.videoUrl;
        await sleep(700);
      }
      if (!materialSaved) {
        shotCompleted = false;
        failedMaterialByBusinessKey.set(businessKey,
          `#${shotNumber}-${materialIndex + 1}${lastDeliveryError ? `（${lastDeliveryError}）` : ""}`);
      } else {
        failedMaterialByBusinessKey.delete(businessKey);
      }
    }
    const savedForShot = [...videoByBusinessKey.keys()].filter((key) => key.startsWith(`${shotNumber}|`)).length;
    shotCompleted = shotCompleted && expectedForShot > 0 && savedForShot >= expectedForShot;
    if (shotCompleted) failedShotReasons.delete(shotNumber);
    else failedShotReasons.set(shotNumber, `该分镜网页显示${expectedForShot}个原视频，但严格识别到${savedForShot}个`);
    return shotCompleted;
  };

  // 严格按 #1、#2……顺序逐张处理；失败项留在当前页定向补扫，成功项不重复。
  const traversal = await runEpisodeShotQueue(shotNumbers, processShot, 2, options.onProgress);
  if (initialSelectedShotNumber) {
    try {
      const originalShot = await revealShotNumber(initialSelectedShotNumber, reportedShotCount || shotNumbers.length);
      const target = getEpisodeCardClickTargets(originalShot?.card, originalShot?.label, document, "shot")[0];
      if (target) {
        target.scrollIntoView({ block: "center", inline: "center", behavior: "auto" });
        click(target);
        await sleep(180);
      }
    } catch {}
  }
  const videos = [...videoByBusinessKey.values()].sort((left, right) =>
    (left.sceneOrder - right.sceneOrder) || (left.sceneVideoIndex - right.sceneVideoIndex));
  const failedShots = traversal.pending;
  const failedMaterials = [...failedMaterialByBusinessKey.values()];
  const emptyShots = [...emptyShotReasons.keys()].sort((left, right) => left - right);
  const shotCount = Math.max(reportedShotCount, shotNumbers.length);
  const completedShots = traversal.completed.length;
  const knownExpectedVideos = [...expectedMaterialsByShot.values()].reduce((total, value) => total + value, 0);
  // 空分镜是正常结果，不强制虚构一个应有视频；只有实际出现的“原视频”才计入应下载数。
  const expectedVideos = knownExpectedVideos;
  const complete = shotCount > 0
    && completedShots >= shotCount
    && videos.length >= expectedVideos
    && failedShots.length === 0
    && failedMaterials.length === 0;
  const failureDetails = failedShots.map((shotNumber) => `#${shotNumber} ${failedShotReasons.get(shotNumber) || "未完成"}`).join("；");
  const finalMaterialSnapshot = readOriginalMaterialCards();
  return {
    videos,
    complete,
    shotNumbers,
    shotCount,
    completedShots,
    expectedVideos,
    completedVideos: videos.length,
    emptyShots,
    failedShots,
    failedMaterials,
    shotResults: shotNumbers.map((shotNumber) => ({
      shotNumber,
      status: emptyShotReasons.has(shotNumber) ? "empty" : (failedShotReasons.has(shotNumber) ? "failed" : "downloaded"),
      expectedVideos: expectedMaterialsByShot.has(shotNumber) ? expectedMaterialsByShot.get(shotNumber) : 0,
      completedVideos: [...videoByBusinessKey.keys()].filter((key) => key.startsWith(`${shotNumber}|`)).length,
      message: emptyShotReasons.has(shotNumber) ? "没有内容下载" : "",
      error: failedShotReasons.get(shotNumber) || "",
    })),
    failureReason: shotCount === 0
      ? "未找到分镜卡片；页面尚未完成加载或页面结构已变化"
      : (!complete ? `页面共有 ${shotCount} 个可播放分镜，仅完成 ${completedShots} 个；${failureDetails || "存在未完成分镜"}` : ""),
    debug: {
      capturedEntries: readCapturedEntries().length,
      apiFallbackEntries: apiFallbackEntries.length,
      chapterId,
      storyboardShellSeen,
      shellWaitMs: Date.now() - discoveryStarted,
      materialPanelFound: Boolean(finalMaterialSnapshot.panel),
      visibleOriginalCards: finalMaterialSnapshot.cards.length,
      reportedShotCount,
      observedShotNumbers: shotNumbers,
      traversalAttempts: traversal.attempts,
      interactionWaitMs,
      fastBoundVideos,
    },
  };
}
function collectResourceVideosFromPerformance() {
  const videos = [];
  const seen = new Set();
  try {
    performance.getEntriesByType("resource").forEach((entry) => {
      const url = normalizeUrl(entry.name);
      if (!url || seen.has(url) || !isVideoLikeUrl(url)) return;
      seen.add(url);
      videos.push({
        name: `资源视频_${videos.length + 1}`,
        videoUrl: url,
        thumbnail: null,
      });
    });
  } catch {}
  return videos;
}

function parseSceneOrder(scene, fallback) {
  const text = textOf(scene?.name || scene?.title || scene?.senceName || scene?.sceneName || scene?.content || "");
  const dashMatch = text.replace(/[－—–]/g, "-").match(/(?:^|[^\d])\d{1,3}\s*[-_]\s*(\d{1,2})(?:[^\d]|$)/);
  if (dashMatch) return Number.parseInt(dashMatch[1], 10) || fallback;
  const sceneMatch = text.match(/第\s*(\d{1,2})\s*场/);
  if (sceneMatch) return Number.parseInt(sceneMatch[1], 10) || fallback;
  const sortValue = Number.parseInt(scene?.sortIndex || scene?.sort || scene?.order || scene?.index, 10);
  return Number.isFinite(sortValue) && sortValue > 0 && sortValue <= 10 ? sortValue : fallback;
}

function collectScopedSceneVideos(scene, sceneName, sceneOrder) {
  const rows = [];
  const add = (rawUrl, name, thumbnail = null) => {
    const videoUrl = normalizeUrl(rawUrl);
    if (!videoUrl || !isVideoLikeUrl(videoUrl)) return;
    rows.push({
      name: textOf(name || sceneName || `视频_${rows.length + 1}`),
      videoUrl,
      thumbnail: normalizeUrl(thumbnail) || null,
      sceneName,
      sceneOrder,
      sceneVideoIndex: rows.length + 1,
    });
  };

  add(scene?.selectedVideo, scene?.title || scene?.name || sceneName, scene?.selectedImg || scene?.cover || scene?.thumbnail);
  add(scene?.videoUrl || scene?.video_url || scene?.playUrl || scene?.downloadUrl, scene?.title || scene?.name || sceneName, scene?.cover || scene?.thumbnail);

  const candidateLists = [
    scene?.videos,
    scene?.videoList,
    scene?.senceVideos,
    scene?.chapterSenceVideos,
    scene?.resourceList,
  ];
  candidateLists.forEach((list) => {
    if (!Array.isArray(list)) return;
    list.forEach((item) => {
      add(
        item?.selectedVideo || item?.videoUrl || item?.url || item?.playUrl || item?.downloadUrl,
        item?.name || item?.title || sceneName,
        item?.cover || item?.thumbnail || item?.poster
      );
    });
  });

  return rows;
}

/* =====================================================================
   VIDEO — Fetch Videos & Message Listener
   ===================================================================== */

async function fetchChapterVideos(chapterId, chapterName = "", onVideoReady = null, onProgress = null) {
  if (!chapterId) {
    return { ok: false, error: "缺少章节 ID", videos: [] };
  }

  const projectId = getProjectId();
  const currentPathChapter = location.pathname.match(/\/storyboard\/(\d+)(?:\/|$)/)?.[1];
  const isOnRequestedStoryboard = !currentPathChapter || String(currentPathChapter) === String(chapterId);

  function isCurrentChapterVideo(url) {
    const value = String(url || "");
    if (!value) return false;
    if (projectId && chapterId && value.includes(`/oss/videos/${projectId}/${chapterId}/`)) return true;
    if (chapterId && value.includes(`/videos/`) && value.includes(`/${chapterId}/`)) return true;
    if (projectId && value.includes(`/oss/videos/${projectId}/`)) return true;
    return false;
  }

  function keepCurrentChapterVideos(videos, { trustScopedApi = false } = {}) {
    const seen = new Set();
    return (videos || []).filter((video) => {
      if (!video?.videoUrl || seen.has(video.videoUrl)) return false;
      if (!trustScopedApi && !isCurrentChapterVideo(video.videoUrl)) return false;
      seen.add(video.videoUrl);
      return true;
    });
  }

  const endpoints = [
    { path: "/api/chapterSence/queryByChapterId", params: { chapterId }, scoped: true },
    { path: "/api/chapterSence/queryById", params: { id: chapterId }, scoped: false },
    { path: "/api/chapterClip/queryByChapterId", params: { chapterId } },
    { path: "/api/chapter/getDetail", params: { id: chapterId } },
    { path: "/api/chapterVideo/queryByChapterId", params: { chapterId } },
    { path: "/api/chapterSence/list", params: { chapterId } },
    { path: "/api/chapterClip/list", params: { chapterId } },
    { path: "/api/chapter/sence/list", params: { chapterId } },
    { path: "/api/segment/queryByChapterId", params: { chapterId } },
    { path: "/api/chapterSegment/list", params: { chapterId } },
  ];

  const epMatch = String(chapterName).match(/\d+/);
  const episodeNumber = epMatch ? Number.parseInt(epMatch[0], 10) : 1;

  if (isOnRequestedStoryboard) {
    // 分镜页只认右侧“视频素材区”中精确标记为“原视频”的卡片。
    // 旧的整页 DOM/API 扫描会读到中央播放器旧地址，造成 #3/#4 重复或误报 0 个。
    const interactive = await collectVideosByShotMaterialPanel(chapterName, onVideoReady, { onProgress });
    const videos = keepCurrentChapterVideos(interactive.videos, { trustScopedApi: true });
    const failedShots = Array.isArray(interactive.failedShots) ? interactive.failedShots : [];
    const failedMaterials = Array.isArray(interactive.failedMaterials) ? interactive.failedMaterials : [];
    const emptyShots = Array.isArray(interactive.emptyShots) ? interactive.emptyShots : [];
    const expectedShots = Number(interactive.shotCount) || 0;
    const completedShots = Number(interactive.completedShots) || 0;
    const expectedVideos = Number(interactive.expectedVideos) || 0;
    const error = !expectedShots
      ? "未找到底部分镜卡片，页面可能尚未加载完成"
      : (!videos.length && emptyShots.length < expectedShots
        ? "未能从右侧“视频素材区”的原视频卡片读取到视频"
        : (failedShots.length || videos.length < expectedVideos
          ? interactive.failureReason || `分镜 ${failedShots.join(", ") || "未知"} 的原视频读取不完整` : ""));
    return {
      ok: interactive.complete === true,
      complete: interactive.complete === true,
      videos,
      shotNumbers: Array.isArray(interactive.shotNumbers) ? interactive.shotNumbers : [],
      expectedShots,
      completedShots,
      expectedVideos,
      completedVideos: videos.length,
      emptyShots,
      failedShots,
      failedMaterials,
      unavailableMaterials: Array.isArray(interactive.unavailableMaterials) ? interactive.unavailableMaterials : [],
      shotResults: Array.isArray(interactive.shotResults) ? interactive.shotResults : [],
      failureReason: interactive.failureReason || "",
      debug: interactive.debug || {},
      error,
    };
  }

  for (const { path, params, scoped } of endpoints) {
    try {
      const data = await apiFetch(path, params);
      let scenes = [];

      if (Array.isArray(data)) {
        scenes = data;
      } else if (data && typeof data === "object") {
        if (Array.isArray(data.data)) scenes = data.data;
        else if (Array.isArray(data.list)) scenes = data.list;
        else if (Array.isArray(data.records)) scenes = data.records;
        else if (Array.isArray(data.senceList)) scenes = data.senceList;
        else if (Array.isArray(data.clipList)) scenes = data.clipList;
        else scenes = [data]; 
      }

      if (scenes.length > 0) {
        const videos = [];
        
        scenes.forEach((scene, sceneIndex) => {
          const sceneName = textOf(scene.name || scene.title || scene.senceName || scene.sceneName || `场次_${sceneIndex + 1}`);
          const sceneOrder = parseSceneOrder(scene, sceneIndex + 1);
          let sceneVideosRaw = collectScopedSceneVideos(scene, sceneName, sceneOrder);
          if (!sceneVideosRaw.length && scoped) {
            sceneVideosRaw = collectVideoItemsDeep(scene).map((item, itemIndex) => ({
              ...item,
              sceneName,
              sceneOrder,
              sceneVideoIndex: itemIndex + 1,
            }));
          }
          
          sceneVideosRaw.forEach((sv, vIndex) => {
            videos.push({
              name: sv.name,
              videoUrl: sv.videoUrl,
              thumbnail: sv.thumbnail,
              sceneName: sceneName,
              episodeNumber: episodeNumber,
              sceneOrder,
              sceneVideoIndex: sv.sceneVideoIndex || vIndex + 1
            });
          });
        });

        const filteredVideos = keepCurrentChapterVideos(videos, { trustScopedApi: Boolean(scoped) });
        if (filteredVideos.length > 0) {
          return { ok: true, videos: filteredVideos };
        }
      }
    } catch {}
  }

  // Fallback to flat scan if api failed
  const domVideos = keepCurrentChapterVideos(collectVisibleVideosFromDom());
  if (domVideos.length > 0) {
    return { 
      ok: true, 
      videos: domVideos.map((v, i) => ({
        ...v, 
        sceneName: "页面视频",
        episodeNumber: episodeNumber,
        sceneVideoIndex: i + 1
      })) 
    };
  }

  return { ok: false, error: "未能从接口或页面获取到章节视频", videos: [] };
}

async function runStandaloneEpisodePageJob() {
  const params = new URLSearchParams(location.search);
  const batchId = params.get("huahuaDownloadBatch");
  if (!batchId) return;
  const index = Number(params.get("huahuaDownloadIndex"));
  const chapterId = String(params.get("huahuaChapterId") || location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || "");
  const chapterName = String(params.get("huahuaChapterName") || params.get("title") || "");
  let payload;
  try {
    // 仅做很短的组内错峰；页面加载和接口本身已有就绪判断，不再固定空等数秒。
    await new Promise((resolve) => setTimeout(resolve, 250 + (Math.max(0, index) % 4) * 120));
    const result = await fetchChapterVideos(chapterId, chapterName, async (video) => {
      const response = await chrome.runtime.sendMessage({ type: "EPISODE_PAGE_VIDEO", batchId, index, chapterId, video });
      if (!response?.ok) throw new Error(response?.error || "原视频未能加入下载队列");
      return response;
    }, progress => { chrome.runtime.sendMessage({ type: "EPISODE_PAGE_SCAN_PROGRESS", batchId, index, ...progress }).catch(() => {}); });
    payload = {
      type: "EPISODE_PAGE_RESULT",
      batchId,
      index,
      chapterId,
      chapterName,
      videos: result.videos || [],
      complete: result.complete === true,
      shotNumbers: Array.isArray(result.shotNumbers) ? result.shotNumbers : [],
      expectedShots: Number(result.expectedShots) || 0,
      completedShots: Number(result.completedShots) || 0,
      expectedVideos: Number(result.expectedVideos) || 0,
      completedVideos: Number(result.completedVideos) || 0,
      emptyShots: Array.isArray(result.emptyShots) ? result.emptyShots : [],
      failedShots: Array.isArray(result.failedShots) ? result.failedShots : [],
      failedMaterials: Array.isArray(result.failedMaterials) ? result.failedMaterials : [],
      unavailableMaterials: Array.isArray(result.unavailableMaterials) ? result.unavailableMaterials : [],
      shotResults: Array.isArray(result.shotResults) ? result.shotResults : [],
      error: result.ok === false ? (result.error || "章节视频识别失败") : ""
    };
  } catch (error) {
    payload = { type: "EPISODE_PAGE_RESULT", batchId, index, chapterId, chapterName, videos: [], error: error?.message || String(error) };
  }
  await new Promise((resolve) => {
    chrome.runtime.sendMessage(payload, () => resolve());
  });
  setTimeout(() => { window.postMessage({ type: 'HUHUA_EPISODE_WORKER_DONE' }, location.origin); window.close(); }, 250);
}

async function runStandaloneCostScanPageJob() {
  const params = new URLSearchParams(location.search);
  const batchId = params.get("huahuaCostScanBatch");
  if (!batchId) return;
  let returnUrl = "";
  try {
    const candidate = new URL(String(params.get("huahuaCostReturnUrl") || ""), location.href);
    if (candidate.origin === location.origin
        && /\/video-generation\/\d+\/clip-manage/i.test(candidate.pathname)) returnUrl = candidate.href;
  } catch {}
  const index = Number(params.get("huahuaCostScanIndex"));
  const chapterId = String(params.get("huahuaChapterId") || location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || "");
  const chapterName = String(params.get("huahuaChapterName") || params.get("title") || "");
  let payload;
  try {
    await new Promise((resolve) => setTimeout(resolve, 300));
    const result = await collectVideosByShotMaterialPanel(chapterName, null, { costOnly: true });
    payload = {
      type: "COST_SCAN_PAGE_RESULT", batchId, index, chapterId, chapterName,
      videos: (result.videos || []).map((video) => ({
        sceneOrder: Number(video.sceneOrder) || 0,
        sceneVideoIndex: Number(video.sceneVideoIndex) || 1,
        durationSeconds: Math.max(1, Math.round(Number(video.durationSeconds) || 15)),
        durationEstimated: video.durationEstimated === true,
        videoUrl: String(video.videoUrl || "")
      })),
      shotResults: Array.isArray(result.shotResults) ? result.shotResults : [],
      error: result.complete === false ? (result.failureReason || "章节视频识别不完整") : ""
    };
  } catch (error) {
    payload = { type: "COST_SCAN_PAGE_RESULT", batchId, index, chapterId, chapterName, videos: [], error: error?.message || String(error) };
  }
  // 消息一经派发就允许页面收尾；部分 WebView2 版本不会调用扩展消息回调，
  // 旧逻辑会因此永远停在最后一章。
  await Promise.race([
    new Promise((resolve) => chrome.runtime.sendMessage(payload, () => resolve())),
    new Promise((resolve) => setTimeout(resolve, 1500))
  ]);
  // 工具箱内置浏览器可能把扫描页放进独立 WebView 容器，window.close 和
  // chrome.tabs.remove/update 都无法改变当前可见容器。扫描页自己替换回原
  // 片段管理地址，才是用户界面层面的确定返回；后台仍会持久化本次结果。
  setTimeout(() => {
    if (returnUrl) location.replace(returnUrl);
    else window.close();
  }, 180);
}

globalThis.HuahuaEpisodeCostScanner = {
  listChapters: async () => scanChapters(),
  scanCurrent: async (chapterName = "", onProgress = null) => {
    const result = await collectVideosByShotMaterialPanel(chapterName, null, { costOnly: true, onProgress });
    return {
      ok: result.complete === true,
      chapterId: String(location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || ""),
      chapterName,
      videos: (result.videos || []).map((video) => ({
        sceneOrder: Number(video.sceneOrder) || 0,
        sceneVideoIndex: Number(video.sceneVideoIndex) || 1,
        durationSeconds: Math.max(1, Math.round(Number(video.durationSeconds) || 15)),
        durationEstimated: video.durationEstimated === true,
      })),
      shotResults: Array.isArray(result.shotResults) ? result.shotResults : [],
      error: result.complete === true ? "" : (result.failureReason || "当前剧集扫描不完整"),
    };
  },
  scanActive: async (chapterName = "") => {
    const result = await collectVideosByShotMaterialPanel(chapterName, null, { costOnly: true, onlyActiveShot: true });
    return {
      ok: result.complete === true,
      chapterId: String(location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || ""),
      chapterName,
      videos: (result.videos || []).map((video) => ({
        sceneOrder: Number(video.sceneOrder) || 0,
        sceneVideoIndex: Number(video.sceneVideoIndex) || 1,
        durationSeconds: Math.max(1, Math.round(Number(video.durationSeconds) || 15)),
        durationEstimated: video.durationEstimated === true,
      })),
      shotResults: Array.isArray(result.shotResults) ? result.shotResults : [],
      error: result.complete === true ? "" : (result.failureReason || "当前分镜核算不完整"),
    };
  },
};

if (new URLSearchParams(location.search).has("huahuaDownloadBatch")) {
  runStandaloneEpisodePageJob();
}
// 旧版遗留的批量扫描链接不再自动执行；只有新版“首次整剧推算”明确附带
// 一次性标记时才运行。后续新增视频统一走单章节核算。
if (new URLSearchParams(location.search).has("huahuaCostScanBatch")
    && new URLSearchParams(location.search).get("huahuaInitialProjectScan") === "1") {
  runStandaloneCostScanPageJob();
} else if (new URLSearchParams(location.search).has("huahuaCostScanBatch")) {
  const clean = new URL(location.href);
  ["huahuaCostScanBatch", "huahuaCostScanIndex", "huahuaChapterId", "huahuaChapterName"].forEach((key) => clean.searchParams.delete(key));
  history.replaceState(null, "", clean.href);
}

// 工具箱后台定时核算桥：宿主隐藏 WebView 直接打开片段管理页，通过页面
// postMessage 请求内容脚本扫描。由内容脚本发 runtime 消息时 sender.tab.id
// 是 WebView2 提供的真实编号，不再依赖 tabs.create 回调中的缺失 id。
window.addEventListener("message", (event) => {
  const request = event?.data;
  if (event.source !== window || event.origin !== location.origin
      || request?.__huahuaScheduledCostRequest !== true
      || request?.type !== "HUHUA_SCHEDULED_PROJECT_SCAN_PAGE") return;
  const requestId = String(request.requestId || "");
  const reply = (result) => window.postMessage({
    __huahuaScheduledCostResponse: true, requestId, result,
  }, location.origin);
  (async () => {
    const listed = await scanChapters();
    const episodes = Array.isArray(listed?.chapters) ? listed.chapters : [];
    if (!episodes.length) return { ok: true, projectId: String(request.projectId || ""), chapterCount: 0, chapters: [], skipped: true, skipReason: "项目没有章节" };
    const dateKey = /^\d{4}-\d{2}-\d{2}$/.test(String(request.activityDate || ""))
      ? String(request.activityDate) : new Date().toLocaleDateString("sv-SE");
    const hasActivity = (chapter) => [chapter?.updatedAt, chapter?.updateTime, chapter?.createdAt, chapter?.createTime, chapter?.text, chapter?.status]
      .some((value) => String(value || "").replace(/\//g, "-").includes(dateKey));
    if (request.onlyIfActiveToday && !episodes.some(hasActivity))
      return { ok: true, projectId: String(request.projectId || ""), chapterCount: episodes.length, chapters: [], skipped: true, skipReason: `${dateKey} 没有制作数据` };
    return await new Promise((resolve) => chrome.runtime.sendMessage({
      type: "START_COST_SCAN", episodes, projectId: String(request.projectId || ""),
      forceRescan: Boolean(request.forceRescan), operationId: `scheduled-${String(request.slotKey || "")}-${String(request.projectId || "")}`,
      sourceUrl: location.href, returnEpisode: "", rangeKey: "",
    }, (result) => {
      const error = chrome.runtime.lastError;
      resolve(error ? { ok: false, error: error.message } : (result || { ok: false, error: "扩展没有返回扫描结果" }));
    }));
  })().then(reply).catch((error) => reply({ ok: false, error: `${error?.message || String(error)}；当前网址=${location.href}` }));
});

if (globalThis.chrome?.runtime?.onMessage) chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type === "PING_831XZ_CONTENT") {
    sendResponse({ ok: true });
    return true;
  }

  if (message?.type === "SCAN_PROJECT_ASSETS") {
    scanProjectAssets().then(sendResponse).catch((err) => {
      sendResponse({ ok: false, error: err?.message || String(err), items: [] });
    });
    return true;
  }

  if (message?.type === "SCAN_CHAPTERS") {
    if (typeof scanChapters !== "undefined") {
      scanChapters().then(sendResponse).catch((err) => {
        sendResponse({ ok: false, requiresLogin: err?.requiresLogin === true || location.pathname.startsWith("/login"), error: err?.message || String(err), chapters: [] });
      });
      return true;
    }
  }

  if (message?.type === "SCAN_CURRENT_CHAPTER_COST") {
    const chapterName = String(message?.chapterName || new URLSearchParams(location.search).get("title") || "");
    collectVideosByShotMaterialPanel(chapterName, null, { costOnly: true }).then((result) => {
      sendResponse({
        ok: result.complete === true,
        chapterId: String(location.pathname.match(/\/storyboard\/(\d+)/)?.[1] || ""),
        chapterName,
        videos: (result.videos || []).map((video) => ({
          sceneOrder: Number(video.sceneOrder) || 0,
          sceneVideoIndex: Number(video.sceneVideoIndex) || 1,
          durationSeconds: Math.max(1, Math.round(Number(video.durationSeconds) || 15)),
          durationEstimated: video.durationEstimated === true,
        })),
        shotResults: Array.isArray(result.shotResults) ? result.shotResults : [],
        error: result.complete === true ? "" : (result.failureReason || "当前剧集扫描不完整"),
      });
    }).catch((err) => sendResponse({ ok: false, error: err?.message || String(err), videos: [] }));
    return true;
  }

  if (message?.type === "FETCH_CHAPTER_VIDEOS_INTERACTIVE" || message?.type === "COLLECT_CURRENT_PAGE_VIDEOS") {
    const chapterId = String(message?.chapter?.id || "").trim();
    const chapterName = String(message?.chapter?.name || "");
    fetchChapterVideos(chapterId, chapterName).then(sendResponse).catch((err) => {
      sendResponse({ ok: false, error: err?.message || String(err), videos: [] });
    });
    return true;
  }
});


