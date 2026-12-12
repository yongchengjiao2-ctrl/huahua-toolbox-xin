importScripts("shot_media.js");
const token = (value) => /^[0-9]{10,24}$/.test(value);
const episode = (value) => Number.isInteger(value) && value >= 1 && value <= 9999;
const source = (drama, number) => "https://www.tiktok.com/shortdrama/episode/" + drama + "/" + number;
const controller = (url) => /^http:\/\/127\.0\.0\.1:\d+\/[A-Za-z0-9_-]{32}\/$/.test(url || "");

// Reconnect a waiting local task even if Chrome keeps the page open across a reload.
chrome.runtime.onInstalled.addListener(async () => {
  try {
    const tabs = await chrome.tabs.query({url:"http://127.0.0.1/*"});
    await Promise.allSettled(tabs.filter(tab => controller(tab.url)).map(tab =>
      chrome.scripting.executeScript({target:{tabId:tab.id}, files:["shot_bridge.js"]})));
  } catch {}
});

async function load() {
  return (await chrome.storage.session.get("shotJob")).shotJob;
}
async function save(job) {
  await chrome.storage.session.set({shotJob: job});
}
async function notice(job, event, detail = {}) {
  try {
    await chrome.tabs.sendMessage(job.controller, {source:"shot-extension", event, ...detail});
  } catch {}
}
async function request(message, sender) {
  const tab = sender.tab;
  if (!tab) return;
  if (message.source === "shot-review" && controller(sender.url)) {
    if (message.action === "ping") return {event:"extension-ready", download:2, pipe:true};
    if (message.action === "pipe" && typeof message.mediaUrl === "string" && typeof message.pipeUrl === "string" &&
        /^http:\/\/127\.0\.0\.1:\d+\/pipe\/[a-f0-9]{32}$/.test(message.pipeUrl)) {
      try {
        let resp = await fetch(message.mediaUrl, {
          credentials: "include",
          headers: message.referer ? { "Referer": message.referer } : {}
        });
        if (resp.status === 401 || resp.status === 403) {
          resp = await fetch(message.mediaUrl, { credentials: "omit" });
        }
        if (!resp.ok || !resp.body) return { event: "pipe-done", ok: false, status: resp.status };
        const total = Number(resp.headers.get("content-length") || 0);
        const reader = resp.body.getReader();
        let chunks = [], size = 0, sent = 0;
        const flush = async () => {
          if (!size) return;
          const merged = new Uint8Array(size);
          let off = 0;
          for (const c of chunks) { merged.set(c, off); off += c.byteLength; }
          chunks = []; size = 0;
          const pr = await fetch(message.pipeUrl + (total > 0 ? ("?total=" + total) : ""), {
            method: "POST",
            headers: { "Content-Type": "application/octet-stream" },
            body: merged
          });
          if (!pr.ok) throw Error("pipe closed");
          sent += merged.byteLength;
        };
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          chunks.push(value);
          size += value.byteLength;
          if (size >= 2097152) await flush();
        }
        await flush();
        return { event: "pipe-done", ok: true, bytes: sent, request: message.request };
      } catch (err) {
        return { event: "pipe-done", ok: false, error: String(err && err.message || err), request: message.request };
      }
    }
    const job = await load();
    if (message.action === "open" && token(message.drama) && episode(message.episode)) {
      if (job) {
        try {
          await chrome.tabs.get(job.controller);
          if (job.controller !== tab.id || job.drama !== message.drama || job.mode !== message.mode) {
            return {event:"error", detail:"另一个任务正在使用 Chrome 自动队列。"};
          }
          await chrome.tabs.get(job.target);
          job.episode = message.episode;
          await save(job);
          await chrome.tabs.update(job.target,{url:source(job.drama,job.episode)});
          return {event:"target-opened", episode:job.episode, mode:job.mode};
        } catch {}
      }
      const target = await chrome.tabs.create({url:"about:blank", active:false});
      await save({controller:tab.id, target:target.id, drama:message.drama, episode:message.episode, mode:message.mode});
      await chrome.tabs.update(target.id,{url:source(message.drama,message.episode)});
      return {event:"target-opened", episode:message.episode, mode:message.mode};
    }
    if (!job || job.controller !== tab.id) {
      if (message.action === "release") return;
      return {event:"error", detail:"自动队列尚未连接。"};
    }
    if (message.action === "next" && episode(message.episode)) {
      job.episode = message.episode;
      await save(job);
      await chrome.tabs.update(job.target,{url:source(job.drama,job.episode)});
      return;
    }
    if (message.action === "probe" && job.mode === "download" && message.episode === job.episode &&
        typeof message.item === "string" && token(message.item)) {
      const path = new URL(source(job.drama, job.episode)).pathname;
      let result;
      try {
        [{result}] = await chrome.scripting.executeScript({
          target:{tabId:job.target}, world:"MAIN", func:inspectEpisode, args:[message.item,path,message.author]
        });
        if (result && typeof result === "object") {
          const cookies = await chrome.cookies.getAll({ domain: "tiktok.com" }).catch(() => []);
          const pairs = cookies
            .filter(c => c && c.name && c.value && /^[!#$%&'*+\-.^_A-Za-z0-9|~]+$/.test(c.name))
            .map(c => c.name + "=" + c.value);
          if (pairs.length) result.cookieHeader = pairs.join("; ");
        }
      } catch {}
      return {event:"media-probe",episode:job.episode,request:message.request,media:result};
    }
    if (message.action === "play") {
      try { await chrome.tabs.sendMessage(job.target,{action:"shot-play", rate:[1,1.5,2].includes(message.rate)?message.rate:1}); }
      catch { await notice(job,"error",{detail:"无法连接 TikTok 播放器。"}); }
      return;
    }
    if (message.action === "release") {
      await chrome.storage.session.remove("shotJob");
      if (job.mode === "download") {
        try {
          if (message.keepTab) await chrome.tabs.update(job.target,{active:true});
          else await chrome.tabs.remove(job.target);
        } catch {}
      } else {
        try { await chrome.tabs.sendMessage(job.target,{action:"shot-pause"}); } catch {}
      }
    }
    return;
  }
  if (message.source !== "shot-player") return;
  const job = await load();
  if (!job || job.target !== tab.id || !sender.url) return {owned:false};
  const actual = new URL(sender.url);
  const expected = new URL(source(job.drama,job.episode));
  if (!["www.tiktok.com","tiktok.com"].includes(actual.hostname) ||
      actual.pathname.replace(/\/$/,"") !== expected.pathname) return {owned:false};
  if (job.mode !== "download" && ["ready","playing","ended","blocked","error"].includes(message.event)) {
    await notice(job,message.event,{episode:job.episode, duration:message.duration, detail:message.detail, rect:message.rect, rate:message.rate});
  }
  return {owned:job.mode !== "download"};
}

chrome.runtime.onMessage.addListener((message,sender,reply) => {
  request(message,sender).then(reply).catch(() => reply({event:"error",detail:"Chrome 自动队列连接中断。"}));
  return true;
});
chrome.tabs.onRemoved.addListener(tabId => {
  void (async () => {
    const job=await load();
    if (!job) return;
    if (tabId === job.target || tabId === job.controller) {
      await chrome.storage.session.remove("shotJob");
      if (tabId === job.target) await notice(job,"error",{detail:"播放标签页已关闭。"});
      else {
        try {
          if (job.mode === "download") await chrome.tabs.remove(job.target);
          else await chrome.tabs.sendMessage(job.target,{action:"shot-pause"});
        } catch {}
      }
    }
  })();
});
