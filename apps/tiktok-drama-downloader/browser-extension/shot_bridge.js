if (!globalThis.asrShotBridgeAttached && document.getElementById("shot-review") &&
    location.origin.startsWith("http://127.0.0.1:") && /^\/[A-Za-z0-9_-]{32}\/$/.test(location.pathname)) {
  globalThis.asrShotBridgeAttached = true;

  async function forward(event) {
    if (event.source !== window || event.origin !== location.origin || event.data?.source !== "shot-review") return;
    try {
      const result = await chrome.runtime.sendMessage(event.data);
      if (result) window.postMessage({source:"shot-extension", ...result}, location.origin);
    } catch {
      // A reload can invalidate this world before sendMessage returns a promise.
      if (!chrome.runtime?.id) window.removeEventListener("message", forward);
    }
  }

  window.addEventListener("message", forward);
  chrome.runtime.onMessage.addListener(message => {
    if (message.source === "shot-extension") window.postMessage(message, location.origin);
  });
  void forward({source:window, origin:location.origin, data:{source:"shot-review", action:"ping"}});
}
