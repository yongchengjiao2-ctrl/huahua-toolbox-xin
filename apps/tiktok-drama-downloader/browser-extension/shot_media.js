// Inspect the authorized episode in Chrome, where the player has its session.
function inspectEpisode(expectedId, expectedPath, author) {
  if (location.pathname.replace(/\/$/, "") !== expectedPath) return null;

  const isSplashAsset = (u) => /playback\d*\.mp4|ttwstatic\.com|\/obj\/tiktok-web|tiktok_web_login_static/i.test(u || "");

  function mediaIdentity(addr) {
    try {
      const u = new URL(addr);
      const p = u.pathname.replace(/\/media-(?:video|audio)-[^/]+\/?$/i, "").replace(/\/$/, "");
      const vid = u.searchParams.get("video_id") || u.searchParams.get("file_id") || u.searchParams.get("item_id") || "";
      return vid ? (p + "?vid=" + vid) : p;
    } catch {
      return String(addr || "");
    }
  }

  const bodyText = (document.body?.innerText || "").slice(0, 2600);
  if (/Something went wrong|Sorry about that|出错了|加载失败|Couldn't load/i.test(bodyText)) {
    const retryBtn = [...document.querySelectorAll("button")].find(b => /刷新|重试|Refresh|Retry|Try again/i.test((b.textContent || "").trim()));
    const now = Date.now();
    if (!window.__asrAutoRetryAt || now - window.__asrAutoRetryAt > 2500) {
      window.__asrAutoRetryAt = now;
      if (retryBtn) { retryBtn.click(); return { detail: "页面繁忙，已自动点击刷新重试…" }; }
    }
  }

  const videos = [...document.querySelectorAll("video")].filter(video => {
    const src = video.currentSrc || video.src || "";
    if (isSplashAsset(src)) return false;
    const box = video.getBoundingClientRect();
    return box.width >= 100 && box.height >= 100 && box.bottom > 0 && box.right > 0
      && box.top < innerHeight && box.left < innerWidth;
  });
  const player = videos.sort((a, b) => b.clientHeight * b.clientWidth - a.clientHeight * a.clientWidth)[0];
  if (player && !player.dataset.asrDownloadPrimed) {
    player.dataset.asrDownloadPrimed = "1";
    player.muted = true;
    void player.play().catch(() => {});
  }

  function hydration(node) {
    try { return JSON.parse(node?.textContent); } catch { return undefined; }
  }
  const consumed = window.__asrConsumedIdentities ??= new Set();
  const state = window.__asrToolsEpisodeSource ??= {};
  if (state.item !== expectedId) {
    if (state.lastChosenIdent) consumed.add(state.lastChosenIdent);
    state.item = expectedId;
    state.detail = null;
    state.lastChosenIdent = "";
    const path = /^[A-Za-z0-9_.]+$/.test(author || "") ?
      "/@" + author + "/video/" + expectedId : "/video/" + expectedId;
    void fetch(path, {credentials:"include", signal:AbortSignal.timeout(6500)})
      .then(response => response.ok ? response.text() : "")
      .then(html => {
        if (!html || state.item !== expectedId) return;
        const parsed = new DOMParser().parseFromString(html, "text/html");
        const data = hydration(parsed.querySelector("#__UNIVERSAL_DATA_FOR_REHYDRATION__"));
        const item = data?.__DEFAULT_SCOPE__?.["webapp.video-detail"]?.itemInfo?.itemStruct;
        if (String(item?.id) === expectedId) state.detail = item;
      }).catch(() => {});
  }

  const pageData = hydration(document.querySelector("#__UNIVERSAL_DATA_FOR_REHYDRATION__"));
  const matches = new Set();
  const seen = new Set();
  const skip = new Set(["return", "_owner", "stateNode", "ref", "_store", "alternate"]);
  function visit(roots, budget, maxDepth) {
    const queue = roots.map(value => [value, 0]);
    for (let cursor = 0; cursor < queue.length && budget > 0; cursor++) {
      const [value, depth] = queue[cursor];
      if (!value || typeof value !== "object" || seen.has(value)) continue;
      seen.add(value);
      budget--;
      const ids = [value.id, value.itemId, value.item_id, value.videoId, value.aweme_id, value.video?.id];
      if (ids.some(id => String(id) === expectedId)) matches.add(value.video ?? value);
      if (depth >= maxDepth || queue.length > 16000) continue;
      for (const key of Object.keys(value).slice(0, 160)) {
        if (!skip.has(key) && value[key] && typeof value[key] === "object") {
          queue.push([value[key], depth + 1]);
        }
      }
    }
  }

  const playerData = [];
  for (let node = player, depth = 0; node && depth < 8; node = node.parentElement, depth++) {
    const keys = Object.keys(node);
    playerData.push(node[keys.find(key => key.startsWith("__reactProps$"))]);
    const fiberKey = keys.find(key => key.startsWith("__reactFiber$"));
    for (let fiber = node[fiberKey], hops = 0; fiber && hops < 7; fiber = fiber.return, hops++) {
      playerData.push(fiber.memoizedProps, fiber.pendingProps, fiber.memoizedState, fiber.child);
    }
  }
  visit([state.detail], 100, 2);
  visit(playerData, 2500, 10);
  visit([pageData, window.__$UNIVERSAL_DATA$__, window.SIGI_STATE,
         hydration(document.querySelector("#SIGI_STATE"))], 2500, 12);

  const matchedDuration = [...matches].map(media => Number(media.duration ?? media.Duration)).find(n => Number.isFinite(n) && n >= 1);
  const duration = matchedDuration || (Number.isFinite(player?.duration) && player.duration >= 1 ? player.duration : 0);
  if (!duration) {
    return {detail:player ? "播放器已找到，但没有返回本集时长或媒体数据。" :
      "Chrome 未加载出本集播放器或可用媒体数据，请确认该集能正常播放。"};
  }

  function addresses(value) {
    if (Array.isArray(value)) return value.flatMap(addresses);
    if (typeof value === "string") return /^https:\/\/.{1,8184}$/.test(value) && !isSplashAsset(value) ? [value] : [];
    if (!value || typeof value !== "object") return [];
    return [value.url, value.urlList, value.UrlList, value.url_list].flatMap(addresses);
  }

  function trackKey(address, track) {
    try {
      const url = new URL(address);
      const suffix = new RegExp("/media-" + track + "-[^/]+/?$");
      const correlation = url.searchParams.get("l");
      if (url.protocol === "https:" && correlation && suffix.test(url.pathname)) {
        return correlation + "|" + url.pathname.replace(suffix, "");
      }
    } catch {}
    return null;
  }

  const resources = performance.getEntriesByType("resource").filter(r => !isSplashAsset(r.name));
  const audioByKey = new Map();
  for (const {name} of resources) {
    const key = trackKey(name, "audio");
    if (key) audioByKey.set(key, name);
  }
  const items = new Map();
  function add(address, audio) {
    if (!address || isSplashAsset(address)) return;
    const ident = mediaIdentity(address);
    if (ident && consumed.has(ident)) return;
    const key = trackKey(address, "video");
    audio = audioByKey.get(key) || audio;
    if ((!key || audio) && (!items.has(address) || audio)) items.set(address, {video:address, audio});
  }
  for (const media of matches) {
    const variants = media.bitrateInfo ?? media.BitrateInfo ?? media.bit_rate;
    const explicitAudio = addresses([media.audioAddr, media.AudioAddr, media.audio_addr])[0];
    const fields = [];
    if (Array.isArray(variants)) {
      const sorted = [...variants].sort((a, b) => (Number(b?.Bitrate || 0) - Number(a?.Bitrate || 0)));
      for (const variant of sorted) {
        fields.push(variant.PlayAddr, variant.playAddr, variant.play_addr);
      }
    }
    fields.push(media.playAddr, media.PlayAddr, media.PlayAddrStruct, media.play_addr,
                media.downloadAddr, media.DownloadAddr, media.download_addr);
    for (const address of addresses(fields)) add(address, explicitAudio);
  }

  if (videos.length === 1 && player.currentSrc?.startsWith("https://")) add(player.currentSrc);

  if (!items.size && videos.length === 1 && player.currentSrc?.startsWith("blob:") &&
      Number.isFinite(player.duration) && !player.paused) {
    const observed = new Map();
    for (const {name} of resources) {
      const key = trackKey(name, "video");
      const ident = mediaIdentity(name);
      if (key && audioByKey.has(key) && (!ident || !consumed.has(ident))) observed.set(key, name);
    }
    if (observed.size >= 1) add([...observed.values()].at(-1));
  }

  const candList = [...items.values()].slice(0, 6);
  if (candList.length > 0) {
    state.lastChosenIdent = mediaIdentity(candList[0].video);
  }

  return {duration, agent:navigator.userAgent, candidates:candList,
          detail:"本集已加载，但 Chrome 未找到可确认属于本集的媒体地址。"};
}
