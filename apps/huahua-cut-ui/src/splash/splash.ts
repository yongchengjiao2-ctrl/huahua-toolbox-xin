// 花花剪辑开屏：粒子从四周旋入，汇聚成花瓣标志与「花花剪辑」字样；
// 底部光轨由宿主按真实预热步骤推进（window.splash.progress），完成后粒子迸发、窗口淡出。

type P = { x: number; y: number; vx: number; vy: number; tx: number; ty: number; c: string; r: number; d: number; tw: number };

const canvas = document.getElementById("fx") as HTMLCanvasElement;
const ctx = canvas.getContext("2d")!;
const bar = document.getElementById("bar")!;
const stepEl = document.getElementById("step")!;
const pctEl = document.getElementById("pct")!;
const stage = document.getElementById("stage")!;
const slow = document.getElementById("slow")!;

const COLORS = ["#ff5fa2", "#ff8fc0", "#a35bff", "#7c5cff", "#ffb020", "#ffd27a", "#22d3ee", "#ffffff"];
let W = 0, H = 0, DPR = 1;
let parts: P[] = [];
let t0 = performance.now();
let bursting = 0;
let target = 0, shown = 0;

function resize() {
  DPR = Math.min(window.devicePixelRatio || 1, 2);
  W = canvas.clientWidth; H = canvas.clientHeight;
  canvas.width = W * DPR; canvas.height = H * DPR;
  ctx.setTransform(DPR, 0, 0, DPR, 0, 0);
  build();
}

// 在离屏画布上画出花瓣 + 文字，按像素采样得到粒子目标点
function build() {
  const off = document.createElement("canvas");
  off.width = W; off.height = H;
  const o = off.getContext("2d")!;
  const cx = W / 2, cy = H * 0.4, R = Math.min(W, H) * 0.13;
  o.fillStyle = "#fff";
  for (let i = 0; i < 5; i++) {
    o.save();
    o.translate(cx, cy);
    o.rotate((i * Math.PI * 2) / 5);
    o.beginPath();
    o.ellipse(0, -R * 0.58, R * 0.32, R * 0.6, 0, 0, Math.PI * 2);
    o.fill();
    o.restore();
  }
  o.globalCompositeOperation = "destination-out";
  o.beginPath(); o.arc(cx, cy, R * 0.2, 0, Math.PI * 2); o.fill();
  o.globalCompositeOperation = "source-over";
  o.font = `900 ${Math.round(Math.min(W, H) * 0.12)}px "Smiley Sans","Microsoft YaHei UI",sans-serif`;
  o.textAlign = "center"; o.textBaseline = "middle";
  o.fillText("花花剪辑", cx, H * 0.69);
  const data = o.getImageData(0, 0, W, H).data;
  const gap = Math.max(3, Math.round(Math.min(W, H) / 150));
  const pts: [number, number][] = [];
  for (let y = 0; y < H; y += gap) for (let x = 0; x < W; x += gap) if (data[(y * W + x) * 4 + 3] > 128) pts.push([x, y]);
  parts = pts.map(([tx, ty], i) => {
    const a = Math.random() * Math.PI * 2, dist = Math.max(W, H) * (0.6 + Math.random() * 0.6);
    const isText = ty > H * 0.55;
    return {
      x: cx + Math.cos(a) * dist, y: cy + Math.sin(a) * dist, vx: 0, vy: 0, tx, ty,
      c: isText ? (Math.random() < 0.7 ? "#ffffff" : COLORS[i % 4]) : COLORS[(i * 7) % 6],
      r: isText ? 1.25 : 1.6, d: Math.random() * 0.9, tw: Math.random() * Math.PI * 2,
    };
  });
}

function frame(now: number) {
  const t = (now - t0) / 1000;
  ctx.clearRect(0, 0, W, H);
  // 背景极光
  const g = ctx.createRadialGradient(W * (0.3 + 0.1 * Math.sin(t * 0.5)), H * 0.3, 0, W * 0.3, H * 0.3, W * 0.7);
  g.addColorStop(0, "rgba(255,95,162,0.16)"); g.addColorStop(1, "rgba(0,0,0,0)");
  ctx.fillStyle = g; ctx.fillRect(0, 0, W, H);
  const g2 = ctx.createRadialGradient(W * (0.75 + 0.08 * Math.cos(t * 0.4)), H * 0.75, 0, W * 0.75, H * 0.75, W * 0.6);
  g2.addColorStop(0, "rgba(124,92,255,0.18)"); g2.addColorStop(1, "rgba(0,0,0,0)");
  ctx.fillStyle = g2; ctx.fillRect(0, 0, W, H);

  ctx.globalCompositeOperation = "lighter";
  const cx = W / 2, cy = H * 0.4;
  for (const p of parts) {
    if (bursting) {
      const bt = (now - bursting) / 1000;
      const ang = Math.atan2(p.y - cy, p.x - cx);
      p.vx += Math.cos(ang) * 0.9 + (Math.random() - 0.5) * 0.4;
      p.vy += Math.sin(ang) * 0.9 + (Math.random() - 0.5) * 0.4;
      p.x += p.vx; p.y += p.vy;
      ctx.globalAlpha = Math.max(0, 1 - bt * 1.4);
    } else {
      const k = Math.min(1, Math.max(0, (t - p.d * 0.6) / 1.4));
      const ease = 1 - Math.pow(1 - k, 3);
      // 旋入：未到位时绕中心带一点切向速度
      const swirl = (1 - ease) * 0.9;
      const dx = p.tx - p.x, dy = p.ty - p.y;
      p.vx = p.vx * 0.82 + dx * 0.045 * (0.3 + ease) - dy * 0.01 * swirl;
      p.vy = p.vy * 0.82 + dy * 0.045 * (0.3 + ease) + dx * 0.01 * swirl;
      p.x += p.vx; p.y += p.vy;
      const settled = Math.abs(dx) + Math.abs(dy) < 2;
      ctx.globalAlpha = settled ? 0.75 + 0.25 * Math.sin(t * 3 + p.tw) : 0.9;
    }
    ctx.fillStyle = p.c;
    ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2); ctx.fill();
  }
  // 中心光晕
  if (!bursting && t > 1.6) {
    const pulse = 0.5 + 0.5 * Math.sin(t * 2.2);
    const hg = ctx.createRadialGradient(cx, cy, 0, cx, cy, Math.min(W, H) * 0.22);
    hg.addColorStop(0, `rgba(255,180,220,${0.18 + pulse * 0.12})`); hg.addColorStop(1, "rgba(0,0,0,0)");
    ctx.globalAlpha = 1; ctx.fillStyle = hg; ctx.fillRect(0, 0, W, H);
    // 扫光
    const sx = ((t * 0.35) % 1.4 - 0.2) * W;
    const sg = ctx.createLinearGradient(sx - 80, 0, sx + 80, 0);
    sg.addColorStop(0, "rgba(255,255,255,0)"); sg.addColorStop(0.5, "rgba(255,255,255,0.10)"); sg.addColorStop(1, "rgba(255,255,255,0)");
    ctx.fillStyle = sg; ctx.fillRect(0, H * 0.55, W, H * 0.3);
  }
  ctx.globalAlpha = 1;
  ctx.globalCompositeOperation = "source-over";

  shown += (target - shown) * 0.12;
  pctEl.textContent = `${Math.round(shown)}%`;
  requestAnimationFrame(frame);
}

let slowTimer = window.setTimeout(() => (slow.style.display = "block"), 8000);

function post(msg: unknown) {
  (window as any).chrome?.webview?.postMessage(msg);
}

slow.addEventListener("click", (ev) => {
  const act = (ev.target as HTMLElement).dataset.act;
  if (!act) return;
  slow.style.display = "none";
  window.clearTimeout(slowTimer);
  slowTimer = window.setTimeout(() => (slow.style.display = "block"), 15000);
  post({ type: "splash", action: act });
});

const api = {
  /** 宿主调用：推进到某个步骤 */
  progress(label: string, pct: number) {
    stepEl.textContent = label;
    target = Math.max(target, Math.min(100, pct));
    bar.style.width = `${target}%`;
  },
  version(v: string) {
    document.getElementById("ver")!.textContent = `v${v}`;
  },
  /** 宿主调用：预热完成，播放迸发后通知宿主关闭 */
  finish() {
    window.clearTimeout(slowTimer);
    api.progress("就绪", 100);
    window.setTimeout(() => {
      bursting = performance.now();
      stage.classList.add("out");
      window.setTimeout(() => post({ type: "splash", action: "done" }), 650);
    }, 250);
  },
};
(window as any).splash = api;

window.addEventListener("resize", resize);
resize();
requestAnimationFrame(frame);
post({ type: "splash", action: "ready" });

// 浏览器里直接打开时（没有宿主），模拟预热过程
if (!(window as any).chrome?.webview) {
  const steps: [string, number][] = [["启动引擎", 18], ["检查 FFmpeg", 34], ["显卡解码", 52], ["加载字体", 66], ["读取草稿", 82], ["AI 服务", 94]];
  steps.forEach(([l, p], i) => window.setTimeout(() => api.progress(l, p), 500 + i * 380));
  window.setTimeout(() => api.finish(), 3200);
}
