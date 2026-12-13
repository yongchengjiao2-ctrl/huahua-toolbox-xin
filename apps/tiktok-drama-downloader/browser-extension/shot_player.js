let activeVideo;
let allowed = false;
let ready = false;
let ended = false;
let playRequested = false;
let checkedUrl = '';
let checking = false;

async function send(event, detail = {}) {
  try {
    return await chrome.runtime.sendMessage({source:"shot-player",event,...detail});
  } catch {
    return null;
  }
}

function playerRect(video) {
  const box=video.getBoundingClientRect();
  let {x,y,width,height}=box;
  if (video.videoWidth && video.videoHeight && getComputedStyle(video).objectFit === "contain") {
    const scale=Math.min(width/video.videoWidth,height/video.videoHeight);
    const w=video.videoWidth*scale, h=video.videoHeight*scale;
    x+=(width-w)/2; y+=(height-h)/2; width=w; height=h;
  }
  const left=Math.max(0,x), top=Math.max(0,y);
  const right=Math.min(innerWidth,x+width), bottom=Math.min(innerHeight,y+height);
  return {x:left/innerWidth,y:top/innerHeight,w:(right-left)/innerWidth,h:(bottom-top)/innerHeight};
}

function emitEnd(video) {
  if (allowed && playRequested && !ended) {
    ended = true;
    void send("ended",{duration:video.duration});
  }
}

async function findVideo() {
  if (location.href !== checkedUrl && !checking) {
    checking = true;
    const checked = location.href;
    const permission = await send("check");
    checking = false;
    if (location.href !== checked) return;
    checkedUrl = checked;
    allowed = !!permission?.owned;
  }
  if (!allowed || checking) return;
  const candidates = [...document.querySelectorAll("video")];
  const video = candidates.filter(v => v.getBoundingClientRect().height > 100)
    .sort((a,b) => b.getBoundingClientRect().height - a.getBoundingClientRect().height)[0];
  if (!video) return;
  if (video !== activeVideo) {
    activeVideo = video;
    ready = false;
    ended = false;
    video.addEventListener("ended", () => { if (video === activeVideo) emitEnd(video); });
    video.addEventListener("timeupdate", () => {
      if (video === activeVideo && Number.isFinite(video.duration) &&
          video.duration > 1 && video.currentTime >= video.duration - .15) emitEnd(video);
    });
    video.addEventListener("playing", () => {
      if (video === activeVideo && playRequested) void send("playing",{duration:video.duration,rate:video.playbackRate,rect:playerRect(video)});
    });
  }
  if (!playRequested && !video.paused) video.pause();
  if (!ready && video.readyState >= 1 && Number.isFinite(video.duration) && video.duration > 0) {
    ready = true;
    video.currentTime = 0;
    void send("ready",{duration:video.duration,rect:playerRect(video)});
  }
}
const check = setInterval(() => void findVideo(), 750);
setTimeout(() => clearInterval(check), 1200000);
chrome.runtime.onMessage.addListener(message => {
  if (!allowed || !activeVideo) return;
  if (message.action === "shot-pause") {
    activeVideo.pause();
    allowed = false;
    clearInterval(check);
  } else if (message.action === "shot-play") {
    playRequested = true;
    activeVideo.muted = false;
    activeVideo.preservesPitch = true;
    activeVideo.playbackRate = [1,1.5,2].includes(message.rate) ? message.rate : 1;
    void activeVideo.play().catch(() => send("blocked",{detail:"Chrome 要求手动播放。请在这次打开的剧集页点一次播放。"}));
  }
});
