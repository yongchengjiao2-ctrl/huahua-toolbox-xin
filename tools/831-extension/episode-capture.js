(function installHuahuaEpisodeCapture() {
  if (!/(^|\.)831xz\.com$/i.test(location.hostname) || window.__huahuaEpisodeCapture?.version >= 3) return;

  const store = window.__huahuaEpisodeCapture = {
    version: 3,
    entries: [],
    errors: [],
    installedAt: Date.now(),
  };
  const MAX_ENTRIES = 1200;
  const META_KEYS = /^(?:id|type|status|name|title|createTime|createdAt|updateTime|updatedAt|sort|sortIndex|order|index|chapterId|chapterSenceId|chapterSceneId|sceneId|senceId|fragmentId|clipId|videoType|materialType|selected|isSelected|cover|thumbnail|poster)$/i;
  const VIDEO_KEY = /video|play|stream|download|media|output/i;
  const IMAGE_EXT = /\.(?:jpe?g|png|gif|webp|avif|svg|ico)(?:$|[?#])/i;
  const VIDEO_EXT = /\.(?:mp4|webm|mov|m4v|flv|m3u8)(?:$|[?#])/i;
  let publishTimer = 0;

  function normalize(raw) {
    if (!raw || typeof raw !== "string") return "";
    try {
      const value = new URL(raw, location.href).href;
      return /^https?:/i.test(value) ? value : "";
    } catch {
      return "";
    }
  }

  function compactMeta(source, inherited = {}) {
    const result = { ...inherited };
    if (!source || typeof source !== "object" || Array.isArray(source)) return result;
    Object.keys(source).forEach((key) => {
      if (!META_KEYS.test(key)) return;
      const value = source[key];
      if (value === null || value === undefined || typeof value === "object") return;
      result[key] = String(value).slice(0, 180);
    });
    return result;
  }

  function ensureBridge() {
    if (!document.documentElement) return null;
    let bridge = document.getElementById("__huahua_episode_capture_bridge");
    if (!bridge) {
      bridge = document.createElement("script");
      bridge.id = "__huahua_episode_capture_bridge";
      bridge.type = "application/json";
      bridge.hidden = true;
      (document.head || document.documentElement).appendChild(bridge);
    }
    return bridge;
  }

  function publish() {
    clearTimeout(publishTimer);
    publishTimer = setTimeout(() => {
      try {
        const bridge = ensureBridge();
        if (bridge) bridge.textContent = JSON.stringify({ version: store.version, entries: store.entries.slice(-800) });
      } catch (error) {
        store.errors.push(String(error?.message || error).slice(0, 200));
      }
    }, 30);
  }

  function add(rawUrl, source, context = {}) {
    const url = normalize(rawUrl);
    if (!url || IMAGE_EXT.test(url)) return;
    const sourceText = String(source || "");
    const keyText = String(context.key || "");
    const looksLikeVideo = VIDEO_EXT.test(url)
      || /\/oss\/videos?\//i.test(url)
      || VIDEO_KEY.test(keyText)
      || /video|media|player|source/i.test(sourceText);
    if (!looksLikeVideo) return;
    const entry = {
      url,
      at: Date.now(),
      source: sourceText.slice(0, 80),
      requestUrl: normalize(context.requestUrl) || "",
      key: keyText.slice(0, 80),
      path: String(context.path || "").slice(0, 300),
      meta: compactMeta(context.meta),
    };
    const identity = `${entry.url}|${entry.source}|${entry.path}|${JSON.stringify(entry.meta)}`;
    const recent = store.entries.slice(-12).some((item) => item.identity === identity && entry.at - item.at < 400);
    if (recent) return;
    entry.identity = identity;
    store.entries.push(entry);
    if (store.entries.length > MAX_ENTRIES) store.entries.splice(0, store.entries.length - MAX_ENTRIES);
    publish();
  }

  function scanJson(value, context = {}, depth = 0, seen = new WeakSet()) {
    if (depth > 9 || value === null || value === undefined) return;
    if (typeof value === "string") {
      if (context.key && (VIDEO_KEY.test(context.key) || VIDEO_EXT.test(value))) add(value, "api-json", context);
      return;
    }
    if (typeof value !== "object" || seen.has(value)) return;
    seen.add(value);
    const inheritedMeta = compactMeta(value, context.meta || {});
    if (Array.isArray(value)) {
      value.slice(0, 2000).forEach((item, index) => scanJson(item, {
        ...context,
        path: `${context.path || "$"}[${index}]`,
        meta: inheritedMeta,
      }, depth + 1, seen));
      return;
    }
    Object.keys(value).slice(0, 500).forEach((key) => {
      const child = value[key];
      const next = {
        requestUrl: context.requestUrl || "",
        key,
        path: `${context.path || "$"}.${key}`,
        meta: inheritedMeta,
      };
      if (typeof child === "string" && (VIDEO_KEY.test(key) || VIDEO_EXT.test(child))) add(child, "api-json", next);
      if (child && typeof child === "object") scanJson(child, next, depth + 1, seen);
    });
  }

  async function inspectResponse(response, requestUrl, source) {
    try {
      const contentType = String(response?.headers?.get?.("content-type") || "");
      if (/^video\//i.test(contentType) || VIDEO_EXT.test(String(response?.url || requestUrl || ""))) {
        add(response?.url || requestUrl, `${source}-video-response`, { requestUrl, key: "videoResponseUrl" });
      }
      if (!/json|text/i.test(contentType) && !/\/api\//i.test(String(requestUrl || response?.url || ""))) return;
      const clone = response.clone();
      const text = await clone.text();
      if (!text || text.length > 8 * 1024 * 1024) return;
      const trimmed = text.trim();
      if (!/^[\[{]/.test(trimmed)) return;
      scanJson(JSON.parse(trimmed), { requestUrl: requestUrl || response.url || "", path: "$", meta: {} });
    } catch (error) {
      store.errors.push(String(error?.message || error).slice(0, 200));
    }
  }

  try {
    const originalFetch = window.fetch;
    if (typeof originalFetch === "function") {
      window.fetch = function huahuaCapturedFetch(...args) {
        const requestUrl = typeof args[0] === "string" ? args[0] : (args[0]?.url || "");
        return originalFetch.apply(this, args).then((response) => {
          inspectResponse(response, requestUrl, "fetch");
          return response;
        });
      };
    }
  } catch (error) {
    store.errors.push(`fetch:${error?.message || error}`.slice(0, 200));
  }

  try {
    const originalOpen = XMLHttpRequest.prototype.open;
    const originalSend = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.open = function huahuaCapturedOpen(method, url, ...rest) {
      this.__huahuaCaptureUrl = String(url || "");
      return originalOpen.call(this, method, url, ...rest);
    };
    XMLHttpRequest.prototype.send = function huahuaCapturedSend(...args) {
      this.addEventListener("load", () => {
        try {
          const contentType = String(this.getResponseHeader?.("content-type") || "");
          if (/^video\//i.test(contentType) || VIDEO_EXT.test(String(this.responseURL || this.__huahuaCaptureUrl || ""))) {
            add(this.responseURL || this.__huahuaCaptureUrl, "xhr-video-response", {
              requestUrl: this.__huahuaCaptureUrl,
              key: "videoResponseUrl",
            });
          }
          let payload = this.response;
          if (typeof payload === "string") {
            const trimmed = payload.trim();
            if (payload.length <= 8 * 1024 * 1024 && /^[\[{]/.test(trimmed)) payload = JSON.parse(trimmed);
            else payload = null;
          }
          if (payload && typeof payload === "object") {
            scanJson(payload, { requestUrl: this.__huahuaCaptureUrl, path: "$", meta: {} });
          }
        } catch (error) {
          store.errors.push(`xhr:${error?.message || error}`.slice(0, 200));
        }
      }, { once: true });
      return originalSend.apply(this, args);
    };
  } catch (error) {
    store.errors.push(`xhr-install:${error?.message || error}`.slice(0, 200));
  }

  function captureMediaElement(element, source) {
    if (!element) return;
    add(element.currentSrc || element.src || element.getAttribute?.("src"), source, { key: "mediaSrc" });
    if (element.tagName === "VIDEO") {
      element.querySelectorAll("source[src]").forEach((item) => add(item.src, source, { key: "sourceSrc" }));
    }
  }

  document.addEventListener("loadstart", (event) => {
    if (event.target?.tagName === "VIDEO" || event.target?.tagName === "AUDIO") captureMediaElement(event.target, "media-loadstart");
  }, true);
  document.addEventListener("loadedmetadata", (event) => {
    if (event.target?.tagName === "VIDEO" || event.target?.tagName === "AUDIO") captureMediaElement(event.target, "media-loadedmetadata");
  }, true);

  try {
    const observer = new PerformanceObserver((list) => {
      list.getEntries().forEach((entry) => add(entry.name, `performance-${entry.initiatorType || "resource"}`, {
        requestUrl: entry.name,
        key: entry.initiatorType || "resource",
      }));
    });
    observer.observe({ type: "resource", buffered: true });
  } catch {}

  const startObserver = () => {
    if (!document.documentElement) return setTimeout(startObserver, 0);
    ensureBridge();
    const observer = new MutationObserver((mutations) => {
      mutations.forEach((mutation) => {
        if (mutation.type === "attributes") captureMediaElement(mutation.target, "media-attribute");
        mutation.addedNodes.forEach((node) => {
          if (!(node instanceof Element)) return;
          if (/^(VIDEO|SOURCE|AUDIO)$/.test(node.tagName)) captureMediaElement(node, "media-added");
          node.querySelectorAll?.("video,source,audio").forEach((element) => captureMediaElement(element, "media-added"));
        });
      });
    });
    observer.observe(document.documentElement, { subtree: true, childList: true, attributes: true, attributeFilter: ["src"] });
    publish();
  };
  startObserver();
})();
