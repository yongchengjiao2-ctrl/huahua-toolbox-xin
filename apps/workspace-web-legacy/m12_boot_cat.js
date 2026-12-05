/* ============================================================================
   M12: HUAHUA STUDIO 6.0 — Independent Golden Bauhaus Kinetic Cat Boot Splash
        & Split Editorial Boot Gateway (Login / Register / WeChat Bind-Phone)
   100% Offline · Pure Canvas + Vector SVG · Zero External CDN · Zero XSS
   ============================================================================ */
(function (global) {
  "use strict";

  const DURATION_MS = 4200;
  const REDUCED_DURATION_MS = 920;
  const SCENE_W = 1160;
  const SCENE_H = 720;
  const STORAGE_CONN_KEY = "huahua_v6_conn_state";
  const STORAGE_STYLE_KEY = "huahua_m12_boot_style";
  const STORAGE_BROWSER_MACHINE_KEY = "huahua_v6_browser_machine_id";
  const SESSION_BOOT_SEEN_KEY = "huahua_m12_boot_seen";

  const PALETTES = {
    "noir-gold": {
      id: "noir-gold",
      label: "暗调金猫",
      bg: "#111315",
      bgDeep: "#0B0D0F",
      dot: "rgba(236, 232, 222, 0.11)",
      slabFill: "#191C1F",
      slabEdge: "#272C31",
      orbit: "rgba(247, 196, 67, 0.12)",
      watermarkStroke: "rgba(244, 239, 228, 0.08)",
      frameLine: "rgba(244, 239, 228, 0.12)",
      cropGold: "#D4A346",
      ink: "#F4EFE4",
      inkOnGold: "#141517",
      muted: "#8F949B",
      railLine: "rgba(244, 239, 228, 0.17)",
      goldLight: "#FFDF73",
      goldMid: "#F7C443",
      goldDeep: "#DF8F1D",
      goldDark: "#B86E0F",
      earInner: "#E87A35",
      collar: "#D9522B",
      cream: "#FFF7E2",
      catInk: "#131517",
      panelBg: "rgba(24, 28, 33, 0.92)",
      panelBorder: "rgba(247, 196, 67, 0.28)",
      badgeBg: "#F4EFE4",
      badgeText: "#16181A",
      badgeIndex: "#8A6D2F",
      rulerTrack: "rgba(244, 239, 228, 0.18)",
    },
    "warm-paper": {
      id: "warm-paper",
      label: "暖纸金猫",
      bg: "#F3ECDE",
      bgDeep: "#E9DFC9",
      dot: "rgba(116, 86, 38, 0.16)",
      slabFill: "#EAE0CA",
      slabEdge: "#D6C6A6",
      orbit: "rgba(180, 114, 20, 0.16)",
      watermarkStroke: "rgba(130, 92, 34, 0.12)",
      frameLine: "rgba(42, 31, 16, 0.14)",
      cropGold: "#B57816",
      ink: "#1B1610",
      inkOnGold: "#181410",
      muted: "#6F614A",
      railLine: "rgba(42, 31, 16, 0.18)",
      goldLight: "#FFE17A",
      goldMid: "#F6BE35",
      goldDeep: "#DA8714",
      goldDark: "#A9620B",
      earInner: "#E26D2D",
      collar: "#C94624",
      cream: "#FFFDF6",
      catInk: "#1B1610",
      panelBg: "rgba(255, 252, 245, 0.92)",
      panelBorder: "rgba(180, 114, 20, 0.34)",
      badgeBg: "#1E1913",
      badgeText: "#F8F2E4",
      badgeIndex: "#F7C443",
      rulerTrack: "rgba(42, 31, 16, 0.18)",
    },
  };

  /* --------------------------------------------------------------------------
     Security & Utility Helpers (Strict XSS Escaping)
     -------------------------------------------------------------------------- */
  function escHtml(v) {
    return String(v ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function clamp(v, lo, hi) {
    return v < lo ? lo : v > hi ? hi : v;
  }

  function lerp(a, b, t) {
    return a + (b - a) * t;
  }

  function easeOutCubic(t) {
    const u = clamp(t, 0, 1);
    return 1 - Math.pow(1 - u, 3);
  }

  function easeOutBack(t) {
    const u = clamp(t, 0, 1);
    const c1 = 1.70158;
    const c3 = c1 + 1;
    return 1 + c3 * Math.pow(u - 1, 3) + c1 * Math.pow(u - 1, 2);
  }

  function easeInOutQuad(t) {
    const u = clamp(t, 0, 1);
    return u < 0.5 ? 2 * u * u : 1 - Math.pow(-2 * u + 2, 2) / 2;
  }

  function prefersReducedMotion() {
    try {
      return Boolean(global.matchMedia && global.matchMedia("(prefers-reduced-motion: reduce)").matches);
    } catch (_) {
      return false;
    }
  }

  function formatClockNow() {
    const d = new Date();
    const pad = (n) => String(n).padStart(2, "0");
    return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  }

  function getSavedStyle() {
    try {
      const s = localStorage.getItem(STORAGE_STYLE_KEY);
      if (s && PALETTES[s]) return s;
    } catch (_) {}
    return "noir-gold";
  }

  function saveStyle(style) {
    try {
      if (PALETTES[style]) localStorage.setItem(STORAGE_STYLE_KEY, style);
    } catch (_) {}
  }

  function resolveMachineId() {
    try {
      if (typeof global.resolveClientMachineId === "function") {
        const id = global.resolveClientMachineId();
        if (id) return String(id).trim().toUpperCase();
      }
      if (global.__HUAHUA_NATIVE_MACHINE_ID__) {
        return String(global.__HUAHUA_NATIVE_MACHINE_ID__).trim().toUpperCase();
      }
      if (global.state && global.state.licenseStatus && global.state.licenseStatus.machineId) {
        return String(global.state.licenseStatus.machineId).trim().toUpperCase();
      }
      const saved = localStorage.getItem(STORAGE_BROWSER_MACHINE_KEY);
      if (saved && /^HHM-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(saved)) {
        return saved;
      }
      const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";
      const bytes = new Uint8Array(16);
      if (global.crypto && global.crypto.getRandomValues) {
        global.crypto.getRandomValues(bytes);
      } else {
        for (let i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
      }
      let out = "HHM-";
      for (let i = 0; i < 16; i++) {
        if (i > 0 && i % 4 === 0) out += "-";
        out += chars[bytes[i] % chars.length];
      }
      localStorage.setItem(STORAGE_BROWSER_MACHINE_KEY, out);
      return out;
    } catch (_) {
      return "HHM-2026-CAT6-STDO-0001";
    }
  }

  function readConnState() {
    try {
      if (global.state && global.state.conn) {
        return {
          mode: global.state.conn.mode === "remote" ? "remote" : "local",
          remoteUrl: String(global.state.conn.remoteUrl || "").replace(/\/+$/, ""),
          token: String(global.state.conn.token || ""),
          user: global.state.conn.user || null,
        };
      }
      const raw = localStorage.getItem(STORAGE_CONN_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        return {
          mode: parsed.mode === "remote" ? "remote" : "local",
          remoteUrl: String(parsed.remoteUrl || "").replace(/\/+$/, ""),
          token: String(parsed.token || ""),
          user: parsed.user || null,
        };
      }
    } catch (_) {}
    return { mode: "local", remoteUrl: "", token: "", user: null };
  }

  function persistConnState(nextConn) {
    try {
      localStorage.setItem(
        STORAGE_CONN_KEY,
        JSON.stringify({
          mode: nextConn.mode === "remote" ? "remote" : "local",
          remoteUrl: String(nextConn.remoteUrl || "").replace(/\/+$/, ""),
          token: String(nextConn.token || ""),
          user: nextConn.user || null,
        })
      );
    } catch (_) {}
    if (global.state && global.state.conn) {
      global.state.conn.mode = nextConn.mode === "remote" ? "remote" : "local";
      global.state.conn.remoteUrl = String(nextConn.remoteUrl || "").replace(/\/+$/, "");
      global.state.conn.token = String(nextConn.token || "");
      global.state.conn.user = nextConn.user || null;
      if (typeof global.saveConn === "function") {
        try { global.saveConn(); } catch (_) {}
      }
      if (typeof global.updateConnBadges === "function") {
        try { global.updateConnBadges(); } catch (_) {}
      }
    }
  }

  function notifyHost(msg) {
    if (typeof global.toast === "function") {
      try {
        global.toast(msg);
        return;
      } catch (_) {}
    }
  }

  /* --------------------------------------------------------------------------
     Iconic Brand Golden Bauhaus Cat Vector SVG (Used in Sidebar & Topbar)
     -------------------------------------------------------------------------- */
  function getBrandCatSvg(size) {
    const s = Number(size) || 28;
    return (
      `<svg viewBox="0 0 64 64" width="${s}" height="${s}" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">` +
      `<defs>` +
      `<linearGradient id="m12CatG" x1="12" y1="8" x2="54" y2="58" gradientUnits="userSpaceOnUse">` +
      `<stop offset="0%" stop-color="#FFE380"/><stop offset="52%" stop-color="#F7C443"/><stop offset="100%" stop-color="#DF8F1D"/>` +
      `</linearGradient>` +
      `</defs>` +
      `<path d="M46 47 C54 47 59 41 58 33 C57 27 52 25 53 19" stroke="#151412" stroke-width="6.5" stroke-linecap="round"/>` +
      `<path d="M46 47 C54 47 59 41 58 33 C57 27 52 25 53 19" stroke="#F7C443" stroke-width="3.4" stroke-linecap="round"/>` +
      `<path d="M13 31 L11 11 L24 20 L40 20 L53 11 L51 31 C51 44 43 52 32 52 C21 52 13 44 13 31 Z" fill="url(#m12CatG)" stroke="#151412" stroke-width="3.2" stroke-linejoin="round"/>` +
      `<path d="M33 20 L40 20 L53 11 L51 31 C51 44 43 52 32 52 L32 20 Z" fill="#DF8F1D" opacity="0.34"/>` +
      `<polygon points="15,17 22,22 16,27" fill="#E87A35"/>` +
      `<polygon points="49,17 42,22 48,27" fill="#E87A35"/>` +
      `<path d="M29 22 L29 27 M32 21 L32 28 M35 22 L35 27" stroke="#B86B10" stroke-width="1.9" stroke-linecap="round"/>` +
      `<path d="M19 32 Q24 28.5 28 32 Q24 36.5 19 32 Z" fill="#151412"/>` +
      `<path d="M45 32 Q40 28.5 36 32 Q40 36.5 45 32 Z" fill="#151412"/>` +
      `<circle cx="22.4" cy="31.2" r="1.4" fill="#FFF8E6"/>` +
      `<circle cx="38.4" cy="31.2" r="1.4" fill="#FFF8E6"/>` +
      `<polygon points="30,37 34,37 32,40" fill="#D9522B"/>` +
      `<path d="M28.5 41.5 Q30.5 43.8 32 41.4 Q33.5 43.8 35.5 41.5" stroke="#151412" stroke-width="2" stroke-linecap="round" fill="none"/>` +
      `<path d="M8 35 L16 36 M7 40 L16 39.5 M56 35 L48 36 M57 40 L48 39.5" stroke="#151412" stroke-width="2" stroke-linecap="round"/>` +
      `</svg>`
    );
  }

  /* --------------------------------------------------------------------------
     Offline Deterministic Vector QR Matrix SVG (Zero External QR CDN)
     -------------------------------------------------------------------------- */
  function generateOfflineQrSvg(payloadText) {
    const str = String(payloadText || "https://huahua.studio/wechat-auth");
    const size = 25;
    let hash = 2166136261;
    for (let i = 0; i < str.length; i++) {
      hash ^= str.charCodeAt(i);
      hash = Math.imul(hash, 16777619) >>> 0;
    }
    const rand = () => {
      hash ^= hash << 13;
      hash ^= hash >>> 17;
      hash ^= hash << 5;
      return (hash >>> 0) / 4294967296;
    };

    const inFinder = (r, c) =>
      (r < 7 && c < 7) || (r < 7 && c >= size - 7) || (r >= size - 7 && c < 7);
    const inCenterBadge = (r, c) => r >= 9 && r <= 15 && c >= 9 && c <= 15;

    let rects = "";
    const drawFinder = (ox, oy) => {
      rects +=
        `<rect x="${ox}" y="${oy}" width="7" height="7" rx="1.2" fill="#15171A"/>` +
        `<rect x="${ox + 1}" y="${oy + 1}" width="5" height="5" rx="0.7" fill="#FFFFFF"/>` +
        `<rect x="${ox + 2}" y="${oy + 2}" width="3" height="3" rx="0.5" fill="#15171A"/>`;
    };
    drawFinder(0, 0);
    drawFinder(size - 7, 0);
    drawFinder(0, size - 7);

    for (let r = 0; r < size; r++) {
      for (let c = 0; c < size; c++) {
        if (inFinder(r, c) || inCenterBadge(r, c)) continue;
        if ((r === 7 && c < 8) || (c === 7 && r < 8)) continue;
        if ((r === 7 && c >= size - 8) || (c === size - 8 && r < 8)) continue;
        if ((r === size - 8 && c < 8) || (c === 7 && r >= size - 8)) continue;
        const timing = (r === 6 || c === 6) && (r + c) % 2 === 0;
        if (timing || rand() > 0.48) {
          rects += `<rect x="${c}" y="${r}" width="0.92" height="0.92" rx="0.18" fill="#15171A"/>`;
        }
      }
    }

    return (
      `<svg viewBox="-1 -1 ${size + 2} ${size + 2}" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="微信登录二维码">` +
      `<rect x="-1" y="-1" width="${size + 2}" height="${size + 2}" fill="#FFFFFF"/>` +
      rects +
      `<rect x="9.3" y="9.3" width="6.4" height="6.4" rx="1.4" fill="#F7C443" stroke="#15171A" stroke-width="0.55"/>` +
      `<path d="M10.7 12.6 L10.5 10.6 L11.8 11.5 L13.2 11.5 L14.5 10.6 L14.3 12.6 C14.3 13.9 13.5 14.6 12.5 14.6 C11.5 14.6 10.7 13.9 10.7 12.6 Z" fill="#15171A"/>` +
      `<circle cx="11.8" cy="12.6" r="0.35" fill="#FFDF73"/><circle cx="13.2" cy="12.6" r="0.35" fill="#FFDF73"/>` +
      `</svg>`
    );
  }

  /* --------------------------------------------------------------------------
     Hero Artwork Engine: Golden Bauhaus Kinetic Cat Renderer
     (Shared seamlessly by Fullscreen Boot Splash & Interactive Gateway Emblem)
     -------------------------------------------------------------------------- */
  function traceRoundRect(ctx, x, y, w, h, r) {
    const rad = Math.min(r, Math.abs(w) / 2, Math.abs(h) / 2);
    ctx.beginPath();
    ctx.moveTo(x + rad, y);
    ctx.lineTo(x + w - rad, y);
    ctx.quadraticCurveTo(x + w, y, x + w, y + rad);
    ctx.lineTo(x + w, y + h - rad);
    ctx.quadraticCurveTo(x + w, y + h, x + w - rad, y + h);
    ctx.lineTo(x + rad, y + h);
    ctx.quadraticCurveTo(x, y + h, x, y + h - rad);
    ctx.lineTo(x, y + rad);
    ctx.quadraticCurveTo(x, y, x + rad, y);
    ctx.closePath();
  }

  const CAT_TRACE_CONTOUR = [
    [-33, 62], [-33, 38], [-23, 18], [-37, 2], [-38, -22], [-38, -64],
    [-11, -43], [0, -45], [11, -43], [38, -64], [38, -22], [37, 2],
    [23, 18], [33, 38], [33, 62], [24, 52], [44, 46], [62, 34],
    [60, 12], [58, -8], [73, -28],
  ];

  function strokePolylineProgress(ctx, pts, progress, color, width, glowColor) {
    if (progress <= 0 || pts.length < 2) return null;
    const segLens = [];
    let total = 0;
    for (let i = 1; i < pts.length; i++) {
      const dx = pts[i][0] - pts[i - 1][0];
      const dy = pts[i][1] - pts[i - 1][1];
      const d = Math.hypot(dx, dy);
      segLens.push(d);
      total += d;
    }
    const target = total * clamp(progress, 0, 1);
    let acc = 0;
    let tip = pts[0];

    ctx.save();
    ctx.beginPath();
    ctx.moveTo(pts[0][0], pts[0][1]);
    for (let i = 0; i < segLens.length; i++) {
      const len = segLens[i];
      if (acc + len <= target) {
        ctx.lineTo(pts[i + 1][0], pts[i + 1][1]);
        tip = pts[i + 1];
        acc += len;
      } else {
        const rem = (target - acc) / (len || 1);
        const nx = lerp(pts[i][0], pts[i + 1][0], rem);
        const ny = lerp(pts[i][1], pts[i + 1][1], rem);
        ctx.lineTo(nx, ny);
        tip = [nx, ny];
        break;
      }
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    if (glowColor) {
      ctx.shadowColor = glowColor;
      ctx.shadowBlur = 14;
    }
    ctx.stroke();
    ctx.restore();
    return tip;
  }

  function drawGoldenBauhausCat(ctx, opts) {
    const {
      cx,
      cy,
      scale = 1,
      palette,
      timeSec = 0,
      traceProgress = 1,
      fillAlpha = 1,
      solarAlpha = 1,
      tailExtend = 1,
      blink = 0,
      earTwitchL = 0,
      earTwitchR = 0,
      lookX = 0,
      lookY = 0,
      headTilt = 0,
      breath = 0,
      particles = null,
      emitSpark = false,
    } = opts;

    ctx.save();
    ctx.translate(cx, cy);
    ctx.scale(scale, scale);

    // 1. Bauhaus Sun-Gold Solar Disc behind the cat
    if (solarAlpha > 0.01) {
      ctx.save();
      ctx.globalAlpha = clamp(solarAlpha, 0, 1);
      const discR = 67 + breath * 1.8;
      const rad = ctx.createRadialGradient(-10, -14, 8, 0, -2, discR + 18);
      rad.addColorStop(0, "rgba(255, 226, 122, 0.34)");
      rad.addColorStop(0.62, "rgba(247, 196, 67, 0.16)");
      rad.addColorStop(1, "rgba(247, 196, 67, 0)");
      ctx.fillStyle = rad;
      ctx.beginPath();
      ctx.arc(0, -2, discR + 18, 0, Math.PI * 2);
      ctx.fill();

      // Offset Bauhaus Graphic Sun Crescent
      ctx.fillStyle = palette.id === "warm-paper" ? "rgba(247, 196, 67, 0.28)" : "rgba(247, 196, 67, 0.13)";
      ctx.beginPath();
      ctx.arc(-8, -8, 52, 0, Math.PI * 2);
      ctx.fill();

      // Subtle architectural diagonal light beam across solar disc
      ctx.strokeStyle = palette.id === "warm-paper" ? "rgba(180, 114, 20, 0.28)" : "rgba(255, 223, 115, 0.25)";
      ctx.lineWidth = 1.2;
      ctx.beginPath();
      ctx.moveTo(-64, 42);
      ctx.lineTo(54, -64);
      ctx.stroke();

      // Bauhaus / Kandinsky Micro Geometric Satellites (vermilion square + hollow brass circle)
      const orbA = timeSec * 0.42;
      ctx.fillStyle = palette.collar;
      ctx.save();
      ctx.translate(-56 + Math.cos(orbA) * 3, -44 + Math.sin(orbA) * 3);
      ctx.rotate(Math.PI / 4);
      ctx.fillRect(-3.4, -3.4, 6.8, 6.8);
      ctx.restore();

      ctx.strokeStyle = palette.goldLight;
      ctx.lineWidth = 1.4;
      ctx.beginPath();
      ctx.arc(54 + Math.sin(orbA) * 3, -52 + Math.cos(orbA) * 2.5, 4.5, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    }

    // 2. Act I Luminous Vector Line-Art Trace
    if (traceProgress > 0 && fillAlpha < 0.98) {
      const traceAlpha = fillAlpha < 0.25 ? 1 : clamp(1 - (fillAlpha - 0.25) / 0.72, 0, 1);
      if (traceAlpha > 0.01) {
        ctx.save();
        ctx.globalAlpha = traceAlpha;
        const tip = strokePolylineProgress(
          ctx,
          CAT_TRACE_CONTOUR,
          traceProgress,
          palette.goldLight,
          2.8,
          "rgba(255, 223, 115, 0.85)"
        );
        if (tip && traceProgress < 0.99) {
          ctx.fillStyle = "#FFF9E4";
          ctx.shadowColor = "#F7C443";
          ctx.shadowBlur = 16;
          ctx.beginPath();
          ctx.arc(tip[0], tip[1], 4.2, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.restore();
      }
    }

    // 3. Full Golden Bauhaus Faceted Cat Artwork
    if (fillAlpha > 0.01) {
      ctx.save();
      ctx.globalAlpha = clamp(fillAlpha, 0, 1);
      const popScale = lerp(0.94, 1, easeOutCubic(fillAlpha));
      ctx.scale(popScale, popScale);

      // 3a. Kinetic S-Curve Geometric Tail (behind torso)
      if (tailExtend > 0.02) {
        const wave = Math.sin(timeSec * 2.75) * 9.5;
        const wave2 = Math.cos(timeSec * 2.15) * 5.5;
        const tEx = easeOutCubic(tailExtend);
        const startX = 24;
        const startY = 47;
        const cp1x = lerp(startX, 66 + wave * 0.45, tEx);
        const cp1y = lerp(startY, 45 + wave2 * 0.4, tEx);
        const cp2x = lerp(startX, 49 - wave * 0.38, tEx);
        const cp2y = lerp(startY, 4 - wave2 * 0.5, tEx);
        const endX = lerp(startX, 74 + wave * 0.9, tEx);
        const endY = lerp(startY, -28 + wave2 * 0.65, tEx);

        // Ink outer silhouette
        ctx.save();
        ctx.lineCap = "round";
        ctx.beginPath();
        ctx.moveTo(startX, startY);
        ctx.bezierCurveTo(cp1x, cp1y, cp2x, cp2y, endX, endY);
        ctx.strokeStyle = palette.catInk;
        ctx.lineWidth = 15.5;
        ctx.stroke();

        // Warm sun-gold ribbon fill
        const tailGrad = ctx.createLinearGradient(startX, startY, endX, endY);
        tailGrad.addColorStop(0, palette.goldDeep);
        tailGrad.addColorStop(0.5, palette.goldMid);
        tailGrad.addColorStop(1, palette.goldLight);
        ctx.strokeStyle = tailGrad;
        ctx.lineWidth = 10.6;
        ctx.stroke();

        // Sunlit dorsal edge highlight
        ctx.beginPath();
        ctx.moveTo(startX + 1, startY - 2);
        ctx.bezierCurveTo(cp1x - 1, cp1y - 2, cp2x - 1, cp2y - 2, endX - 1, endY - 1.5);
        ctx.strokeStyle = "rgba(255, 248, 224, 0.72)";
        ctx.lineWidth = 2.6;
        ctx.stroke();

        // Milk-cream dip at tail tip
        if (tEx > 0.75) {
          ctx.fillStyle = palette.cream;
          ctx.beginPath();
          ctx.arc(endX, endY, 4.4, 0, Math.PI * 2);
          ctx.fill();
          ctx.strokeStyle = palette.catInk;
          ctx.lineWidth = 2;
          ctx.stroke();
        }
        ctx.restore();

        // Emit micro gold dust from tail tip
        if (particles && emitSpark && tEx > 0.7 && Math.random() < 0.34) {
          particles.push({
            x: cx + endX * scale + (Math.random() - 0.5) * 6,
            y: cy + endY * scale + (Math.random() - 0.5) * 6,
            vx: (Math.random() - 0.35) * 18,
            vy: -16 - Math.random() * 24,
            size: 1.6 + Math.random() * 2.8,
            life: 0,
            maxLife: 0.75 + Math.random() * 0.65,
            shape: Math.random() < 0.45 ? "diamond" : Math.random() < 0.75 ? "dot" : "cross",
          });
        }
      }

      // 3b. Sculptural Bauhaus Seated Torso
      const bodyBreathY = breath * -1.4;
      ctx.save();
      ctx.translate(0, bodyBreathY);

      ctx.beginPath();
      ctx.moveTo(-22, 16);
      ctx.lineTo(22, 16);
      ctx.quadraticCurveTo(36, 36, 34, 59);
      ctx.quadraticCurveTo(33, 64, 26, 64);
      ctx.lineTo(-26, 64);
      ctx.quadraticCurveTo(-33, 64, -34, 59);
      ctx.quadraticCurveTo(-36, 36, -22, 16);
      ctx.closePath();

      const torsoGrad = ctx.createLinearGradient(-32, 18, 34, 64);
      torsoGrad.addColorStop(0, palette.goldLight);
      torsoGrad.addColorStop(0.55, palette.goldMid);
      torsoGrad.addColorStop(1, palette.goldDeep);
      ctx.fillStyle = torsoGrad;
      ctx.fill();

      // Bauhaus diagonal right shadow facet on torso
      ctx.save();
      ctx.clip();
      ctx.fillStyle = palette.goldDeep;
      ctx.globalAlpha = 0.55;
      ctx.beginPath();
      ctx.moveTo(4, 14);
      ctx.lineTo(42, 14);
      ctx.lineTo(42, 68);
      ctx.lineTo(-6, 68);
      ctx.closePath();
      ctx.fill();

      // Ivory cream chest bib triangle
      ctx.globalAlpha = 1;
      ctx.fillStyle = palette.cream;
      ctx.beginPath();
      ctx.moveTo(0, 18);
      ctx.lineTo(14, 46);
      ctx.quadraticCurveTo(0, 52, -14, 46);
      ctx.closePath();
      ctx.fill();

      // Subtle ivory rim highlight on left flank
      ctx.strokeStyle = "rgba(255, 250, 232, 0.65)";
      ctx.lineWidth = 2.6;
      ctx.beginPath();
      ctx.moveTo(-21, 20);
      ctx.quadraticCurveTo(-31, 38, -30, 56);
      ctx.stroke();
      ctx.restore();

      // Crisp calligraphic ink border on torso
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 3.2;
      ctx.lineJoin = "round";
      ctx.stroke();

      // Minimalist Vermilion-Gold Studio Collar & Bell Dot
      ctx.fillStyle = palette.collar;
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 2.2;
      traceRoundRect(ctx, -21, 14, 42, 7.5, 4);
      ctx.fill();
      ctx.stroke();

      ctx.fillStyle = palette.goldLight;
      ctx.beginPath();
      ctx.arc(0, 22.5, 4.4, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();

      // Neat Tucked Front Paws
      const drawPaw = (px) => {
        ctx.fillStyle = palette.cream;
        ctx.strokeStyle = palette.catInk;
        ctx.lineWidth = 2.6;
        traceRoundRect(ctx, px - 10, 54, 20, 11.5, 6);
        ctx.fill();
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(px - 3, 59.5);
        ctx.lineTo(px - 3, 64.5);
        ctx.moveTo(px + 3, 59.5);
        ctx.lineTo(px + 3, 64.5);
        ctx.lineWidth = 1.6;
        ctx.stroke();
      };
      drawPaw(-13);
      drawPaw(13);
      ctx.restore();

      // 3c. Iconic Geometric-Artistic Cat Head (with tilt, ear twitches & living gaze)
      ctx.save();
      ctx.translate(lookX * 3.2, -9 + bodyBreathY * 1.15 + lookY * 2.2);
      ctx.rotate(headTilt);

      // Left Triangular Bauhaus Ear (independent twitch pivot)
      ctx.save();
      ctx.translate(-26, -24);
      ctx.rotate(-earTwitchL * 0.24);
      ctx.beginPath();
      ctx.moveTo(-12, 13);
      ctx.lineTo(-12, -32);
      ctx.lineTo(15, -10);
      ctx.closePath();
      ctx.fillStyle = palette.goldMid;
      ctx.fill();
      // Inner terracotta-coral facet
      ctx.beginPath();
      ctx.moveTo(-7, 5);
      ctx.lineTo(-7, -21);
      ctx.lineTo(8, -7);
      ctx.closePath();
      ctx.fillStyle = palette.earInner;
      ctx.fill();
      // Outer ear ink outline
      ctx.beginPath();
      ctx.moveTo(-12, 13);
      ctx.lineTo(-12, -32);
      ctx.lineTo(15, -10);
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 3.2;
      ctx.lineJoin = "round";
      ctx.stroke();
      ctx.restore();

      // Right Triangular Bauhaus Ear (independent twitch pivot)
      ctx.save();
      ctx.translate(26, -24);
      ctx.rotate(earTwitchR * 0.22);
      ctx.beginPath();
      ctx.moveTo(12, 13);
      ctx.lineTo(12, -32);
      ctx.lineTo(-15, -10);
      ctx.closePath();
      ctx.fillStyle = palette.goldDeep;
      ctx.fill();
      ctx.beginPath();
      ctx.moveTo(7, 5);
      ctx.lineTo(7, -21);
      ctx.lineTo(-8, -7);
      ctx.closePath();
      ctx.fillStyle = palette.earInner;
      ctx.fill();
      ctx.beginPath();
      ctx.moveTo(12, 13);
      ctx.lineTo(12, -32);
      ctx.lineTo(-15, -10);
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 3.2;
      ctx.lineJoin = "round";
      ctx.stroke();
      ctx.restore();

      // Head Sculptural Architectural Contour
      ctx.beginPath();
      ctx.moveTo(-38, -14);
      ctx.quadraticCurveTo(-20, -37, 0, -36);
      ctx.quadraticCurveTo(20, -37, 38, -14);
      ctx.quadraticCurveTo(43, 6, 30, 19);
      ctx.quadraticCurveTo(15, 29, 0, 29);
      ctx.quadraticCurveTo(-15, 29, -30, 19);
      ctx.quadraticCurveTo(-43, 6, -38, -14);
      ctx.closePath();

      const headGrad = ctx.createLinearGradient(-38, -32, 36, 26);
      headGrad.addColorStop(0, palette.goldLight);
      headGrad.addColorStop(0.56, palette.goldMid);
      headGrad.addColorStop(1, palette.goldDeep);
      ctx.fillStyle = headGrad;
      ctx.fill();

      // Bauhaus Faceted Lighting Planes inside Head
      ctx.save();
      ctx.clip();
      // Right diagonal amber shadow facet
      ctx.fillStyle = palette.goldDeep;
      ctx.globalAlpha = 0.44;
      ctx.beginPath();
      ctx.moveTo(6, -42);
      ctx.lineTo(48, -42);
      ctx.lineTo(48, 34);
      ctx.lineTo(14, 34);
      ctx.closePath();
      ctx.fill();

      // Warm cream chin & muzzle accent
      ctx.globalAlpha = 0.92;
      ctx.fillStyle = palette.cream;
      ctx.beginPath();
      ctx.ellipse(0, 17, 17, 11.5, 0, 0, Math.PI * 2);
      ctx.fill();

      // Left sunlit cheek highlight arc
      ctx.strokeStyle = "rgba(255, 251, 236, 0.78)";
      ctx.lineWidth = 2.8;
      ctx.beginPath();
      ctx.arc(-21, -8, 14, Math.PI * 0.72, Math.PI * 1.28);
      ctx.stroke();
      ctx.restore();

      // Crisp Head Ink Contour
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 3.2;
      ctx.lineJoin = "round";
      ctx.stroke();

      // Bauhaus Forehead Tabby Triad (3 geometric amber bars)
      ctx.strokeStyle = palette.goldDark;
      ctx.lineCap = "round";
      ctx.lineWidth = 2.8;
      ctx.beginPath();
      ctx.moveTo(0, -33);
      ctx.lineTo(0, -21);
      ctx.moveTo(-7.5, -31);
      ctx.lineTo(-6.2, -23.5);
      ctx.moveTo(7.5, -31);
      ctx.lineTo(6.2, -23.5);
      ctx.stroke();

      // Expressive Living Graphic Eyes
      const drawEye = (ex, side) => {
        ctx.save();
        ctx.translate(ex + lookX * 1.6, -2 + lookY * 1.4);
        const openH = 1 - clamp(blink, 0, 1);
        if (openH < 0.22) {
          // Serene calligraphic closed crescent blink
          ctx.strokeStyle = palette.catInk;
          ctx.lineWidth = 2.8;
          ctx.lineCap = "round";
          ctx.beginPath();
          ctx.moveTo(-8.5, 1);
          ctx.quadraticCurveTo(0, -4.5, 8.5, 1.5);
          ctx.stroke();
        } else {
          // Almond graphic designer eye
          ctx.rotate(side * -0.09);
          ctx.scale(1, openH);
          ctx.beginPath();
          ctx.moveTo(-9.5, 0.5);
          ctx.quadraticCurveTo(0, -8.8, 9.5, 0.5);
          ctx.quadraticCurveTo(0, 8.2, -9.5, 0.5);
          ctx.closePath();
          ctx.fillStyle = palette.catInk;
          ctx.fill();

          // Warm golden inner crescent iris rim
          ctx.strokeStyle = palette.goldMid;
          ctx.lineWidth = 1.3;
          ctx.beginPath();
          ctx.arc(lookX * 1.8, 1.2 + lookY * 1.2, 4.3, 0.15 * Math.PI, 0.85 * Math.PI);
          ctx.stroke();

          // Crisp primary & secondary catchlight sparks
          ctx.fillStyle = "#FFFDF5";
          ctx.beginPath();
          ctx.arc(-2.5 + lookX * 2.2, -2 + lookY * 1.6, 2.3, 0, Math.PI * 2);
          ctx.fill();
          ctx.beginPath();
          ctx.arc(3.2 + lookX * 1.4, 1.8 + lookY * 1.2, 1.05, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.restore();
      };
      drawEye(-16.5, -1);
      drawEye(16.5, 1);

      // Subtle warm apricot cheek blush dots (graphic minimalist)
      ctx.fillStyle = "rgba(232, 122, 53, 0.28)";
      ctx.beginPath();
      ctx.ellipse(-25, 7.5, 5.2, 2.8, 0, 0, Math.PI * 2);
      ctx.ellipse(25, 7.5, 5.2, 2.8, 0, 0, Math.PI * 2);
      ctx.fill();

      // Geometric Inverted Triangle Nose + Graphic ω Mouth
      ctx.fillStyle = palette.collar;
      ctx.beginPath();
      ctx.moveTo(-4.4, 7.5);
      ctx.lineTo(4.4, 7.5);
      ctx.lineTo(0, 12.2);
      ctx.closePath();
      ctx.fill();

      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 2.1;
      ctx.lineCap = "round";
      ctx.beginPath();
      ctx.moveTo(0, 12);
      ctx.lineTo(0, 14.5);
      ctx.moveTo(-6.8, 15.2);
      ctx.quadraticCurveTo(-3.4, 19.2, 0, 14.8);
      ctx.quadraticCurveTo(3.4, 19.2, 6.8, 15.2);
      ctx.stroke();

      // 3 Crisp Calligraphic Whiskers per side with subtle kinetic sway
      const wSway = Math.sin(timeSec * 3.1) * 1.6;
      ctx.strokeStyle = palette.catInk;
      ctx.lineWidth = 1.9;
      ctx.lineCap = "round";
      const whiskerSpecs = [
        [-31, 4, -55, -1 + wSway],
        [-32, 9, -58, 9 + wSway * 0.6],
        [-30, 14, -52, 19 - wSway * 0.5],
        [31, 4, 55, -1 - wSway],
        [32, 9, 58, 9 - wSway * 0.6],
        [30, 14, 52, 19 + wSway * 0.5],
      ];
      ctx.beginPath();
      for (let i = 0; i < whiskerSpecs.length; i++) {
        const w = whiskerSpecs[i];
        ctx.moveTo(w[0], w[1]);
        ctx.lineTo(w[2], w[3]);
      }
      ctx.stroke();

      ctx.restore(); // end head
      ctx.restore(); // end fillAlpha
    }

    ctx.restore();
  }

  /* --------------------------------------------------------------------------
     Masterpiece I: 60fps Fullscreen Editorial Cinema Boot Splash Controller
     -------------------------------------------------------------------------- */
  function createSplashController(canvas, opts) {
    const ctx = canvas.getContext("2d");
    const reduced = prefersReducedMotion();
    const totalDur = reduced ? REDUCED_DURATION_MS : DURATION_MS;

    let styleId = PALETTES[opts.style] ? opts.style : getSavedStyle();
    let reviewMode = Boolean(opts.reviewMode);
    let rafId = 0;
    let startTs = 0;
    let lastTs = 0;
    let finished = false;
    let stopped = false;
    let particles = [];

    // Pre-computed barcode widths for Swiss editorial authenticity
    const barcodeWidths = [];
    for (let i = 0; i < 56; i++) {
      barcodeWidths.push((i * 7 + 3) % 5 === 0 ? 2.4 : (i * 11 + 1) % 3 === 0 ? 1.5 : 0.9);
    }

    function resize() {
      const dpr = Math.min(global.devicePixelRatio || 1, 2.5);
      const w = Math.max(320, canvas.clientWidth || global.innerWidth);
      const h = Math.max(240, canvas.clientHeight || global.innerHeight);
      if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
      }
      return { w, h, dpr };
    }

    function computeBlink(tSec) {
      // Natural asymmetric blinks in Act II (~1.55s) and Act III (~3.05s) + idle cycle
      const checkWindow = (center, dur) => {
        const d = Math.abs(tSec - center);
        if (d > dur) return 0;
        return Math.cos((d / dur) * (Math.PI / 2));
      };
      if (tSec < 1.18) return 1 - clamp((tSec - 1.02) / 0.16, 0, 1);
      let b = Math.max(checkWindow(1.58, 0.12), checkWindow(3.08, 0.11));
      if (tSec > 4.2) {
        const cyc = (tSec - 4.2) % 3.4;
        b = Math.max(b, checkWindow(tSec - cyc + 1.8, 0.11));
      }
      return clamp(b, 0, 1);
    }

    function computeEarTwitch(tSec, center, width) {
      const d = (tSec - center) / width;
      if (d < 0 || d > 1) return 0;
      return Math.sin(d * Math.PI) * Math.exp(-d * 1.4);
    }

    function updateParticles(dt) {
      for (let i = particles.length - 1; i >= 0; i--) {
        const p = particles[i];
        p.life += dt;
        if (p.life >= p.maxLife) {
          particles.splice(i, 1);
          continue;
        }
        p.x += p.vx * dt;
        p.y += p.vy * dt;
        p.vx *= 0.985;
      }
    }

    function drawParticles(c, pal) {
      for (let i = 0; i < particles.length; i++) {
        const p = particles[i];
        const alpha = Math.sin((p.life / p.maxLife) * Math.PI) * 0.9;
        c.save();
        c.globalAlpha = clamp(alpha, 0, 1);
        c.fillStyle = pal.goldLight;
        c.strokeStyle = pal.goldMid;
        c.translate(p.x, p.y);
        if (p.shape === "diamond") {
          c.rotate(Math.PI / 4);
          c.fillRect(-p.size, -p.size, p.size * 2, p.size * 2);
        } else if (p.shape === "cross") {
          c.lineWidth = 1.2;
          c.beginPath();
          c.moveTo(-p.size * 1.4, 0);
          c.lineTo(p.size * 1.4, 0);
          c.moveTo(0, -p.size * 1.4);
          c.lineTo(0, p.size * 1.4);
          c.stroke();
        } else {
          c.beginPath();
          c.arc(0, 0, p.size * 0.85, 0, Math.PI * 2);
          c.fill();
        }
        c.restore();
      }
    }

    function drawBackdrop(c, pal, viewW, viewH, ox, oy, sc, tSec) {
      // Seamless full-bleed editorial background
      const bgGrad = c.createRadialGradient(
        ox + 340 * sc,
        oy + 355 * sc,
        24 * sc,
        viewW * 0.52,
        viewH * 0.5,
        Math.max(viewW, viewH) * 0.78
      );
      bgGrad.addColorStop(0, pal.id === "warm-paper" ? "#FBF6EA" : "#181B1F");
      bgGrad.addColorStop(1, pal.bg);
      c.fillStyle = bgGrad;
      c.fillRect(0, 0, viewW, viewH);

      // Subtle architectural cutting-mat dot matrix across whole screen
      const dotStep = Math.max(18, Math.round(24 * sc));
      c.fillStyle = pal.dot;
      for (let x = dotStep / 2; x < viewW; x += dotStep) {
        for (let y = dotStep / 2; y < viewH; y += dotStep) {
          c.fillRect(x, y, 1.4, 1.4);
        }
      }

      // Scene-space architectural geometry (Inherited from SplashForm.cs & elevated)
      c.save();
      c.translate(ox, oy);
      c.scale(sc, sc);

      const drift = Math.sin(tSec * 0.55) * 4;
      c.fillStyle = pal.slabFill;
      c.strokeStyle = pal.slabEdge;
      c.lineWidth = 1;
      for (let row = 0; row < 11; row++) {
        for (let col = 0; col < 15; col++) {
          const x = 510 + col * 46 + row * 14 + drift * 0.4;
          const y = 195 + row * 44 - col * 8;
          c.beginPath();
          c.moveTo(x, y);
          c.lineTo(x + 31, y - 17);
          c.lineTo(x + 31, y + 12);
          c.lineTo(x + 4, y + 29);
          c.lineTo(x + 4, y + 62);
          c.lineTo(x, y + 65);
          c.closePath();
          c.fill();
          c.stroke();
        }
      }

      // Grand architectural compass arc
      c.strokeStyle = pal.orbit;
      c.lineWidth = 1.2;
      c.beginPath();
      c.arc(1090, 270, 515, 0, Math.PI * 2);
      c.stroke();

      // Monumental hollow blueprint HUAHUA watermark
      c.save();
      c.font = '900 144px "Arial Black", "Segoe UI", sans-serif';
      c.strokeStyle = pal.watermarkStroke;
      c.lineWidth = 1.6;
      c.strokeText("HUAHUA", 292, 658);
      c.restore();

      c.restore();
    }

    function drawEditorialChrome(c, pal, tMs, tSec) {
      const stage = tMs < 1100 ? 0 : tMs < 2400 ? 1 : tMs < 3500 ? 2 : 3;
      const pct = reduced ? 100 : Math.min(100, Math.round((tMs / 3650) * 100));

      // Top technical telemetry rail
      c.strokeStyle = pal.frameLine;
      c.lineWidth = 1;
      c.beginPath();
      c.moveTo(0, 38);
      c.lineTo(SCENE_W, 38);
      c.stroke();

      // Pulsing golden telemetry square
      const pulse = 0.68 + Math.sin(tSec * 6) * 0.32;
      c.fillStyle = pal.goldMid;
      c.globalAlpha = pulse;
      c.fillRect(42, 16, 6, 6);
      c.globalAlpha = 1;

      c.font = '700 10.5px Consolas, "Courier New", monospace';
      c.fillStyle = pal.muted;
      c.fillText("HUAHUA  /  GOLDEN CAT BOOT SEQUENCE", 58, 23);
      c.fillText(`${pal.label}   ·   ${formatClockNow()}`, 760, 23);

      // Top-left studio mark
      c.font = '800 21px "Microsoft YaHei UI", "PingFang SC", sans-serif';
      c.fillStyle = pal.ink;
      c.fillText("花花工具箱", 58, 78);
      c.font = '700 9.5px Consolas, "Courier New", monospace';
      c.fillStyle = pal.muted;
      c.fillText("CREATIVE WORKSPACE  ·  6.0", 59, 97);

      // Top-right Swiss serial number
      c.font = '800 17px Consolas, "Courier New", monospace';
      c.fillStyle = pal.ink;
      c.fillText("HH—06", 1018, 77);
      c.font = '700 10px Consolas, "Courier New", monospace';
      c.fillStyle = pal.goldMid;
      c.fillText("STUDIO EDITION", 1006, 95);

      // Four precision camera viewfinder corner crop brackets with micro-ticks
      const cropGrow = easeOutCubic(clamp(tMs / 480, 0, 1));
      const arm = 22 * cropGrow;
      const corners = [
        [22, 52, 1, 1],
        [SCENE_W - 22, 52, -1, 1],
        [22, SCENE_H - 22, 1, -1],
        [SCENE_W - 22, SCENE_H - 22, -1, -1],
      ];
      c.strokeStyle = pal.cropGold;
      c.lineWidth = 1.6;
      for (let i = 0; i < corners.length; i++) {
        const [x, y, dx, dy] = corners[i];
        c.beginPath();
        c.moveTo(x, y);
        c.lineTo(x + dx * arm, y);
        c.moveTo(x, y);
        c.lineTo(x, y + dy * arm);
        c.stroke();
      }

      // Left Vertical 4-Stage Luminous Sequence Rail
      const railLabels = ["序列唤醒", "金猫显影", "创作工坊", "准备就绪"];
      const railTop = 166;
      const railSpan = 372;
      c.strokeStyle = pal.railLine;
      c.lineWidth = 1.2;
      c.beginPath();
      c.moveTo(41, railTop);
      c.lineTo(41, railTop + railSpan);
      c.stroke();

      // Traveling golden laser progress beam along vertical spine
      const beamFrac = clamp(tMs / 3650, 0, 1);
      c.strokeStyle = pal.goldMid;
      c.lineWidth = 2.2;
      c.beginPath();
      c.moveTo(41, railTop);
      c.lineTo(41, railTop + railSpan * beamFrac);
      c.stroke();

      for (let i = 0; i < railLabels.length; i++) {
        const y = railTop + i * 124;
        const isActive = i === stage;
        const isPast = i < stage;
        const col = isActive ? pal.goldMid : isPast ? pal.ink : pal.muted;

        c.save();
        if (isActive) {
          c.shadowColor = pal.goldMid;
          c.shadowBlur = 10;
        }
        c.fillStyle = col;
        c.fillRect(37.5, y - 3.5, 7, 7);
        c.restore();

        c.font = `${isActive ? "800" : "600"} 11px "Microsoft YaHei UI", Consolas, sans-serif`;
        c.fillStyle = col;
        c.fillText(`0${i + 1}  /  ${railLabels[i]}`, 56, y + 3);

        c.strokeStyle = isActive ? pal.goldMid : pal.railLine;
        c.lineWidth = isActive ? 1.5 : 1;
        c.beginPath();
        c.moveTo(56, y + 14);
        c.lineTo(isActive ? 136 : 118, y + 14);
        c.stroke();
      }

      // Bottom-left Editorial Colophon & Swiss Barcode
      c.font = '700 10px Consolas, "Courier New", monospace';
      c.fillStyle = pal.ink;
      c.fillText("HH / CREATIVE TERMINAL", 58, 608);
      c.font = '400 11.5px "Microsoft YaHei UI", sans-serif';
      c.fillStyle = pal.muted;
      c.fillText("欢迎回来，让灵感开始工作。", 58, 628);

      let bx = 58;
      for (let i = 0; i < barcodeWidths.length; i++) {
        const bw = barcodeWidths[i];
        c.fillStyle = i % 7 === 0 ? pal.goldMid : i % 3 === 0 ? pal.muted : pal.ink;
        c.fillRect(bx, 646, bw, 20);
        bx += bw + 2.1;
      }

      // Bottom-center key hints
      c.font = '500 10.5px "Microsoft YaHei UI", Consolas, sans-serif';
      c.fillStyle = pal.muted;
      c.fillText(
        reviewMode
          ? "R 重播动画  ·  ESC / 空格切换  ·  独立艺术审片模式"
          : "ESC / 空格跳过动画  ·  R 重播  ·  随后进入创作终端",
        356,
        662
      );

      // Bottom-right Cinematic Progress Odometer + 30-tick Calibrated Ruler
      const stagePhrase =
        stage === 0 ? "光圈唤醒" : stage === 1 ? "金猫显影" : stage === 2 ? "工坊落版" : "准备就绪";
      c.font = '600 11px "Microsoft YaHei UI", sans-serif';
      c.fillStyle = pal.muted;
      c.fillText(stagePhrase, 846, 610);

      c.font = '800 30px Consolas, "Courier New", monospace';
      c.fillStyle = pal.ink;
      c.fillText(`${String(pct).padStart(3, "0")}%`, 986, 612);

      // Track & golden sweep
      const rx = 846;
      const rw = 256;
      const ry = 630;
      c.strokeStyle = pal.rulerTrack;
      c.lineWidth = 2;
      c.beginPath();
      c.moveTo(rx, ry);
      c.lineTo(rx + rw, ry);
      c.stroke();

      c.save();
      c.strokeStyle = pal.goldMid;
      c.lineWidth = 2.8;
      c.shadowColor = pal.goldMid;
      c.shadowBlur = 8;
      c.beginPath();
      c.moveTo(rx, ry);
      c.lineTo(rx + (rw * pct) / 100, ry);
      c.stroke();
      c.restore();

      for (let i = 0; i <= 30; i++) {
        const tx = rx + (i * rw) / 30;
        const major = i % 5 === 0;
        c.strokeStyle = i / 30 <= pct / 100 ? pal.goldMid : pal.muted;
        c.lineWidth = major ? 1.3 : 0.9;
        c.beginPath();
        c.moveTo(tx, ry + 6);
        c.lineTo(tx, ry + (major ? 14 : 10));
        c.stroke();
      }
    }

    function drawApertureAndCat(c, pal, tMs, tSec) {
      const cx = 342;
      const cy = 356;
      const radius = 104;
      const dialReveal = reduced ? 1 : easeOutCubic(clamp(tMs / 1050, 0, 1));
      const expandOut = !reviewMode && !reduced && tMs > 3500 ? easeInOutQuad((tMs - 3500) / 700) : 0;
      const effR = radius + expandOut * 34;

      c.save();
      c.globalAlpha = 1 - expandOut * 0.72;

      // Outer faint compass ring
      c.strokeStyle = pal.frameLine;
      c.lineWidth = 1;
      c.beginPath();
      c.arc(cx, cy, effR + 24, 0, Math.PI * 2);
      c.stroke();

      // Primary 60-tick precision camera aperture dial sweeping clockwise
      c.strokeStyle = pal.id === "warm-paper" ? "rgba(42, 31, 16, 0.35)" : "rgba(244, 239, 228, 0.28)";
      c.lineWidth = 1.25;
      c.beginPath();
      c.arc(cx, cy, effR, -Math.PI / 2, -Math.PI / 2 + Math.PI * 2 * dialReveal);
      c.stroke();

      const maxTicks = Math.floor(60 * dialReveal);
      for (let i = 0; i < maxTicks; i++) {
        const a = -Math.PI / 2 + (i * Math.PI) / 30;
        const major = i % 5 === 0;
        const len = major ? 11 : 4.5;
        c.strokeStyle = major ? pal.goldMid : pal.muted;
        c.lineWidth = major ? 1.6 : 1;
        c.beginPath();
        c.moveTo(cx + Math.cos(a) * (effR + 5), cy + Math.sin(a) * (effR + 5));
        c.lineTo(cx + Math.cos(a) * (effR + 5 + len), cy + Math.sin(a) * (effR + 5 + len));
        c.stroke();
      }

      // Counter-rotating dashed inner technical vernier
      c.save();
      c.translate(cx, cy);
      c.rotate(-tSec * 0.26);
      c.setLineDash([4, 9]);
      c.strokeStyle = pal.orbit;
      c.lineWidth = 1.2;
      c.beginPath();
      c.arc(0, 0, effR - 12, 0, Math.PI * 2);
      c.stroke();
      c.restore();

      // Sweeping golden optical arc
      const sweepAngle = -Math.PI / 2 + tSec * 1.45;
      c.save();
      c.strokeStyle = pal.goldMid;
      c.lineWidth = 3.2;
      c.shadowColor = pal.goldMid;
      c.shadowBlur = 12;
      c.beginPath();
      c.arc(cx, cy, effR, sweepAngle, sweepAngle + 0.72);
      c.stroke();
      c.restore();

      // Act I Iris geometric rays fading smoothly as cat appears
      const irisFade = reduced ? 0 : clamp(1 - (tMs - 850) / 550, 0, 1);
      if (irisFade > 0.01) {
        c.save();
        c.translate(cx, cy);
        c.rotate(tSec * 0.45);
        c.globalAlpha = irisFade * 0.28;
        c.strokeStyle = pal.goldLight;
        c.lineWidth = 1;
        for (let i = 0; i < 6; i++) {
          const a = (i * Math.PI) / 3;
          c.beginPath();
          c.moveTo(Math.cos(a) * 28, Math.sin(a) * 28);
          c.lineTo(Math.cos(a + 0.55) * effR, Math.sin(a + 0.55) * effR);
          c.stroke();
        }
        c.restore();
      }

      // Compute cat animation choreography across Acts I–IV
      const traceP = reduced ? 1 : easeInOutQuad(clamp((tMs - 140) / 960, 0, 1));
      const fillP = reduced ? 1 : easeOutCubic(clamp((tMs - 1040) / 560, 0, 1));
      const solarP = reduced ? 1 : easeOutCubic(clamp((tMs - 980) / 680, 0, 1));
      const tailP = reduced ? 1 : easeOutCubic(clamp((tMs - 1260) / 760, 0, 1));
      const blink = reduced ? 0 : computeBlink(tSec);
      const earL = reduced
        ? 0
        : computeEarTwitch(tSec, 1.42, 0.34) + (tSec > 4.5 ? computeEarTwitch((tSec - 4.5) % 4.6, 1.2, 0.32) : 0);
      const earR = reduced ? 0 : computeEarTwitch(tSec, 2.56, 0.32);

      // Curious glance toward the Editorial Title Card when Act III slides in!
      const glanceRight = reduced ? 0.45 : easeInOutQuad(clamp((tMs - 2250) / 550, 0, 1)) * 0.75;
      const headTilt = reduced ? 0.03 : glanceRight * 0.055 + Math.sin(tSec * 1.4) * 0.018;
      const breath = reduced ? 0 : Math.sin(tSec * 2.4);

      drawGoldenBauhausCat(c, {
        cx,
        cy: cy + 4,
        scale: 1.06,
        palette: pal,
        timeSec: tSec,
        traceProgress: traceP,
        fillAlpha: fillP,
        solarAlpha: solarP,
        tailExtend: tailP,
        blink,
        earTwitchL: earL,
        earTwitchR: earR,
        lookX: glanceRight,
        lookY: -0.12 + Math.sin(tSec * 1.1) * 0.08,
        headTilt,
        breath,
        particles,
        emitSpark: !reduced && fillP > 0.85,
      });

      drawParticles(c, pal);

      // Monospace specimen code below aperture dial
      c.font = '700 11px Consolas, "Courier New", monospace';
      c.fillStyle = pal.muted;
      c.textAlign = "center";
      c.fillText("H H  /  G O L D E N   C A T   0 6", cx, cy + effR + 40);
      c.textAlign = "left";

      c.restore();
    }

    function drawRightEditorialStage(c, pal, tMs, tSec) {
      const switchAt = 1950;
      const effectiveMs = reduced ? 3600 : tMs;

      if (effectiveMs < switchAt) {
        // Act I & early Act II: Clean Swiss Kinetic Wake-Up Telemetry
        const fadeOut = effectiveMs > switchAt - 280 ? clamp((switchAt - effectiveMs) / 280, 0, 1) : 1;
        const fadeIn = easeOutCubic(clamp(effectiveMs / 380, 0, 1));
        c.save();
        c.globalAlpha = fadeIn * fadeOut;
        c.translate((1 - fadeIn) * 18, 0);

        c.fillStyle = pal.goldMid;
        c.fillRect(528, 266, 6, 6);
        c.font = '700 12px Consolas, "Courier New", monospace';
        c.fillStyle = pal.goldMid;
        c.fillText("ACT 01–02  /  GOLDEN CAT INITIALIZATION", 544, 273);

        c.font = '800 34px "Microsoft YaHei UI", "PingFang SC", sans-serif';
        c.fillStyle = pal.ink;
        c.fillText(effectiveMs < 1050 ? "正在唤醒暖阳金猫" : "每一个灵感，都有回响。", 526, 326);

        c.font = '400 13.5px "Microsoft YaHei UI", sans-serif';
        c.fillStyle = pal.muted;
        c.fillText("正在绘制独立视觉片头 · 瑞士包豪斯暗房光圈已校准", 528, 362);

        const barW = 492 * easeOutCubic(clamp(effectiveMs / (switchAt - 120), 0, 1));
        c.strokeStyle = pal.frameLine;
        c.lineWidth = 2;
        c.beginPath();
        c.moveTo(528, 404);
        c.lineTo(1020, 404);
        c.stroke();

        c.save();
        c.strokeStyle = pal.goldMid;
        c.lineWidth = 2.6;
        c.shadowColor = pal.goldMid;
        c.shadowBlur = 10;
        c.beginPath();
        c.moveTo(528, 404);
        c.lineTo(528 + barW, 404);
        c.stroke();
        c.restore();

        // Subtle kinetic frequency markers
        for (let i = 0; i < 18; i++) {
          const h = 4 + Math.abs(Math.sin(tSec * 4.5 + i * 0.55)) * 12;
          c.fillStyle = i < 12 ? pal.goldMid : pal.muted;
          c.globalAlpha = fadeIn * fadeOut * 0.55;
          c.fillRect(528 + i * 11, 430 - h / 2, 3, h);
        }

        c.restore();
        return;
      }

      // Act III & IV: High-Tension Swiss Editorial Poster Lockup Card
      const slideT = reduced ? 1 : easeOutCubic(clamp((effectiveMs - switchAt) / 480, 0, 1));
      c.save();
      c.globalAlpha = slideT;
      c.translate((1 - slideT) * 34, 0);

      const px = 508;
      const py = 206;
      const pw = 576;
      const ph = 324;

      // Crisp Architectural Card Frame
      c.fillStyle = pal.panelBg;
      c.strokeStyle = pal.panelBorder;
      c.lineWidth = 1.25;
      traceRoundRect(c, px, py, pw, ph, 14);
      c.fill();
      c.stroke();

      // Top gold accent hairline
      c.fillStyle = pal.goldMid;
      c.fillRect(px + 28, py, 96, 3);

      // Eyebrow metadata
      c.fillStyle = pal.goldMid;
      c.fillRect(px + 28, py + 28, 6, 6);
      c.font = '700 10.5px Consolas, "Courier New", monospace';
      c.fillStyle = pal.goldMid;
      c.fillText("WELCOME TO YOUR CREATIVE SPACE", px + 44, py + 35);

      c.font = '700 10px Consolas, "Courier New", monospace';
      c.fillStyle = pal.muted;
      c.fillText("NO. 06 / CAT EDITION", px + pw - 156, py + 35);

      c.font = '700 16px "Microsoft YaHei UI", sans-serif';
      c.fillStyle = pal.ink;
      c.fillText("欢迎使用", px + 28, py + 66);

      // Bold Sun-Gold Reversed Title Slab: 花花工具箱 + vertical 金猫 seal
      const slabGrad = c.createLinearGradient(px + 28, py + 80, px + 548, py + 150);
      slabGrad.addColorStop(0, pal.goldLight);
      slabGrad.addColorStop(0.55, pal.goldMid);
      slabGrad.addColorStop(1, pal.goldDeep);
      c.fillStyle = slabGrad;
      traceRoundRect(c, px + 28, py + 82, 520, 68, 8);
      c.fill();

      c.font = '900 40px "Microsoft YaHei UI", "PingFang SC", sans-serif';
      c.fillStyle = pal.inkOnGold;
      c.fillText("花花工具箱", px + 46, py + 131);

      // Vertical Swiss Editorial Stamp inside slab
      c.strokeStyle = "rgba(20, 21, 23, 0.42)";
      c.lineWidth = 1.4;
      c.strokeRect(px + 482, py + 93, 48, 46);
      c.font = '800 12px "Microsoft YaHei UI", sans-serif';
      c.fillStyle = pal.inkOnGold;
      c.fillText("金猫", px + 494, py + 112);
      c.font = '700 10px Consolas, monospace';
      c.fillText("v6.0", px + 494, py + 130);

      // Bold Geometric Sans Lockup
      c.font = '900 22px "Segoe UI", "Arial", sans-serif';
      c.fillStyle = pal.ink;
      c.fillText("H U A H U A   S T U D I O   6 . 0", px + 30, py + 183);

      // Precision Golden Rule
      c.strokeStyle = pal.goldMid;
      c.lineWidth = 2;
      c.beginPath();
      c.moveTo(px + 28, py + 199);
      c.lineTo(px + 548, py + 199);
      c.stroke();

      c.font = '500 11.5px "Microsoft YaHei UI", sans-serif';
      c.fillStyle = pal.muted;
      c.fillText("剪辑   /   画布   /   榜单   /   聊天   /   创作", px + 30, py + 221);

      // 5 Sequentially Popping Workshop Badges
      const badges = ["剪辑", "画布", "榜单", "聊天", "创作"];
      for (let i = 0; i < badges.length; i++) {
        const startAt = 2420 + i * 118;
        const p = reduced ? 1 : clamp((effectiveMs - startAt) / 280, 0, 1);
        if (p <= 0) continue;
        const pop = easeOutBack(p);
        const bx = px + 28 + i * 106;
        const by = py + 242;

        c.save();
        c.globalAlpha = slideT * clamp(p * 1.4, 0, 1);
        c.translate(bx + 48, by + 26);
        c.scale(lerp(0.86, 1, pop), lerp(0.86, 1, pop));
        c.translate(-48, -26);

        c.fillStyle = pal.badgeBg;
        traceRoundRect(c, 0, 0, 96, 52, 8);
        c.fill();

        // Top subtle gold bar on each badge
        c.fillStyle = pal.goldMid;
        c.fillRect(0, 0, 96, 3.5);

        c.font = '800 9.5px Consolas, "Courier New", monospace';
        c.fillStyle = pal.badgeIndex;
        c.fillText(`0${i + 1}`, 10, 18);

        c.font = '800 17px "Microsoft YaHei UI", sans-serif';
        c.fillStyle = pal.badgeText;
        c.fillText(badges[i], 36, 36);
        c.restore();
      }

      c.restore();
    }

    function frame(now) {
      if (stopped) return;
      if (!startTs) {
        startTs = now;
        lastTs = now;
      }
      const dt = Math.min(0.05, Math.max(0.001, (now - lastTs) / 1000));
      lastTs = now;
      const elapsedMs = now - startTs;
      const tSec = elapsedMs / 1000;

      const { w, h, dpr } = resize();
      const pal = PALETTES[styleId] || PALETTES["noir-gold"];

      ctx.save();
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

      const sc = Math.min(w / SCENE_W, h / SCENE_H);
      const ox = (w - SCENE_W * sc) / 2;
      const oy = (h - SCENE_H * sc) / 2;

      updateParticles(dt);
      drawBackdrop(ctx, pal, w, h, ox, oy, sc, tSec);

      ctx.save();
      ctx.translate(ox, oy);
      ctx.scale(sc, sc);
      const clampedMs = reviewMode ? Math.min(elapsedMs, totalDur) : elapsedMs;
      drawEditorialChrome(ctx, pal, clampedMs, tSec);
      drawApertureAndCat(ctx, pal, clampedMs, tSec);
      drawRightEditorialStage(ctx, pal, clampedMs, tSec);
      ctx.restore();

      ctx.restore();

      if (!reviewMode && elapsedMs >= totalDur) {
        rafId = 0;
        if (!finished) {
          finished = true;
          if (typeof opts.onFinished === "function") opts.onFinished();
        }
        return;
      }
      rafId = global.requestAnimationFrame(frame);
    }

    rafId = global.requestAnimationFrame(frame);

    return {
      replay() {
        startTs = 0;
        lastTs = 0;
        finished = false;
        particles = [];
        if (!rafId && !stopped) {
          rafId = global.requestAnimationFrame(frame);
        }
      },
      setStyle(nextStyle) {
        if (PALETTES[nextStyle]) styleId = nextStyle;
      },
      setReviewMode(flag) {
        reviewMode = Boolean(flag);
      },
      destroy() {
        stopped = true;
        if (rafId) {
          global.cancelAnimationFrame(rafId);
          rafId = 0;
        }
      },
    };
  }

  /* --------------------------------------------------------------------------
     Interactive Gateway Golden Cat Emblem (Mouse Parallax + Click Sparkle)
     -------------------------------------------------------------------------- */
  function createGatewayCatController(canvas, getStyleFn) {
    const ctx = canvas.getContext("2d");
    let rafId = 0;
    let stopped = false;
    let targetX = 0;
    let targetY = 0;
    let curX = 0;
    let curY = 0;
    let excitedUntil = 0;
    let lastTs = 0;
    const particles = [];
    const reduced = prefersReducedMotion();

    function onMouseMove(ev) {
      const rect = canvas.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      const nx = ((ev.clientX - (rect.left + rect.width / 2)) / (global.innerWidth * 0.45));
      const ny = ((ev.clientY - (rect.top + rect.height / 2)) / (global.innerHeight * 0.45));
      targetX = clamp(nx, -1, 1);
      targetY = clamp(ny, -1, 1);
    }

    function celebrate() {
      excitedUntil = performance.now() + 950;
      const w = canvas.clientWidth || 224;
      const h = canvas.clientHeight || 224;
      for (let i = 0; i < 14; i++) {
        const a = (i / 14) * Math.PI * 2;
        const spd = 34 + Math.random() * 44;
        particles.push({
          x: w / 2 + Math.cos(a) * 32,
          y: h / 2 + Math.sin(a) * 32,
          vx: Math.cos(a) * spd,
          vy: Math.sin(a) * spd - 14,
          size: 2 + Math.random() * 2.5,
          life: 0,
          maxLife: 0.7 + Math.random() * 0.4,
          shape: i % 2 === 0 ? "diamond" : "dot",
        });
      }
    }

    canvas.addEventListener("click", celebrate);
    global.addEventListener("mousemove", onMouseMove, { passive: true });

    function tick(now) {
      if (stopped) return;
      if (!lastTs) lastTs = now;
      const dt = Math.min(0.05, Math.max(0.001, (now - lastTs) / 1000));
      lastTs = now;

      const dpr = Math.min(global.devicePixelRatio || 1, 2.5);
      const w = canvas.clientWidth || 224;
      const h = canvas.clientHeight || 224;
      if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
      }

      const pal = PALETTES[getStyleFn()] || PALETTES["noir-gold"];
      const tSec = now / 1000;
      curX = lerp(curX, targetX, Math.min(1, dt * 6));
      curY = lerp(curY, targetY, Math.min(1, dt * 6));

      ctx.save();
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);

      const cx = w / 2;
      const cy = h / 2;
      const r = Math.min(w, h) * 0.43;

      // Precision Mini Aperture Ring
      ctx.strokeStyle = pal.id === "warm-paper" ? "rgba(180, 114, 20, 0.34)" : "rgba(247, 196, 67, 0.32)";
      ctx.lineWidth = 1.2;
      ctx.beginPath();
      ctx.arc(cx, cy, r, 0, Math.PI * 2);
      ctx.stroke();

      for (let i = 0; i < 36; i++) {
        const a = (i * Math.PI) / 18;
        const major = i % 3 === 0;
        ctx.strokeStyle = major ? pal.goldMid : pal.muted;
        ctx.lineWidth = major ? 1.4 : 0.8;
        ctx.beginPath();
        ctx.moveTo(cx + Math.cos(a) * (r + 3), cy + Math.sin(a) * (r + 3));
        ctx.lineTo(cx + Math.cos(a) * (r + (major ? 9 : 6)), cy + Math.sin(a) * (r + (major ? 9 : 6)));
        ctx.stroke();
      }

      const excited = now < excitedUntil;
      const blinkCycle = tSec % 3.8;
      const blink = !reduced && blinkCycle > 3.55 ? Math.sin(((blinkCycle - 3.55) / 0.25) * Math.PI) : 0;
      const earL = excited ? Math.abs(Math.sin(tSec * 22)) * 0.9 : 0;
      const earR = excited ? Math.abs(Math.cos(tSec * 20)) * 0.75 : 0;

      drawGoldenBauhausCat(ctx, {
        cx,
        cy: cy + 3,
        scale: (Math.min(w, h) / 224) * 0.96,
        palette: pal,
        timeSec: reduced ? 0 : tSec,
        traceProgress: 1,
        fillAlpha: 1,
        solarAlpha: 1,
        tailExtend: 1,
        blink,
        earTwitchL: earL,
        earTwitchR: earR,
        lookX: curX * 0.85,
        lookY: curY * 0.75,
        headTilt: curX * 0.08,
        breath: reduced ? 0 : Math.sin(tSec * 2.3),
        particles,
        emitSpark: !reduced && Math.random() < 0.25,
      });

      for (let i = particles.length - 1; i >= 0; i--) {
        const p = particles[i];
        p.life += dt;
        if (p.life >= p.maxLife) {
          particles.splice(i, 1);
          continue;
        }
        p.x += p.vx * dt;
        p.y += p.vy * dt;
        const alpha = Math.sin((p.life / p.maxLife) * Math.PI);
        ctx.save();
        ctx.globalAlpha = clamp(alpha, 0, 1);
        ctx.fillStyle = pal.goldLight;
        ctx.translate(p.x, p.y);
        if (p.shape === "diamond") {
          ctx.rotate(Math.PI / 4);
          ctx.fillRect(-p.size, -p.size, p.size * 2, p.size * 2);
        } else {
          ctx.beginPath();
          ctx.arc(0, 0, p.size, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.restore();
      }

      ctx.restore();
      rafId = global.requestAnimationFrame(tick);
    }

    rafId = global.requestAnimationFrame(tick);

    return {
      celebrate,
      destroy() {
        stopped = true;
        canvas.removeEventListener("click", celebrate);
        global.removeEventListener("mousemove", onMouseMove);
        if (rafId) {
          global.cancelAnimationFrame(rafId);
          rafId = 0;
        }
      },
    };
  }

  /* --------------------------------------------------------------------------
     Masterpiece II + Orchestrator: Window.HuahuaBootExperience
     -------------------------------------------------------------------------- */
  const experience = {
    _root: null,
    _splashCtrl: null,
    _gwCatCtrl: null,
    _style: getSavedStyle(),
    _activeView: "none", // none | splash | gateway
    _gwTab: "login", // login | register | wechat
    _previewMode: false,
    _openGatewayAfter: false,
    _onComplete: null,
    _keyHandler: null,
    _smsTimers: { register: null, bind: null },
    _smsLeft: { register: 0, bind: 0 },
    _wxPollTimer: null,
    _wxState: {
      status: "idle", // idle | loading | pending | scanned | need_bind_phone | confirmed | expired | error
      sessionId: "",
      qrDataUrl: "",
      qrPayload: "",
      bindToken: "",
      wxNickname: "",
      message: "",
    },
    _remoteUrlDraft: "",
    _remoteDrawerOpen: false,
    _licenseSnap: null,

    getBrandCatSvg,

    setStyle(style) {
      if (!PALETTES[style]) return;
      this._style = style;
      saveStyle(style);
      if (this._root) {
        this._root.setAttribute("data-m12-style", style);
      }
      if (this._splashCtrl) {
        this._splashCtrl.setStyle(style);
      }
      const btn = this._root && this._root.querySelector("#m12ToggleStyleBtn");
      if (btn) {
        btn.textContent = style === "noir-gold" ? "☀ 暖纸金猫" : "🌙 暗调金猫";
      }
      const hudStyleBtn = this._root && this._root.querySelector("#m12HudStyleBtn");
      if (hudStyleBtn) {
        hudStyleBtn.textContent = style === "noir-gold" ? "🎨 切暖纸金猫" : "🎨 切暗调金猫";
      }
    },

    _apiBase() {
      const draft = String(this._remoteUrlDraft || "").trim().replace(/\/+$/, "");
      if (draft) return draft;
      const conn = readConnState();
      if (conn.mode === "remote" && conn.remoteUrl) return conn.remoteUrl;
      return "";
    },

    async _fetchJson(path, opts) {
      const base = this._apiBase();
      if (this._previewMode && !base && global.location && global.location.protocol === "file:") {
        const err = new Error("当前为离线预演页（未连接服务端）");
        err.isOfflinePreview = true;
        throw err;
      }
      const headers = Object.assign(
        {
          "Content-Type": "application/json",
          "X-Huahua-Machine-Id": resolveMachineId(),
        },
        (opts && opts.headers) || {}
      );
      const res = await fetch(base + path, Object.assign({}, opts || {}, { headers }));
      let data = {};
      try {
        data = await res.json();
      } catch (_) {}
      if (!res.ok) {
        const err = new Error(data.error || data.message || `请求失败 (${res.status})`);
        err.status = res.status;
        err.payload = data;
        throw err;
      }
      return data;
    },

    _ensureRoot() {
      if (this._root && document.body.contains(this._root)) {
        this._root.classList.remove("m12-leaving");
        this._root.setAttribute("data-m12-style", this._style);
        return this._root;
      }
      const root = document.createElement("div");
      root.id = "huahuaBootOverlay";
      root.className = "m12-boot-root";
      root.setAttribute("data-m12-style", this._style);
      root.setAttribute("role", "dialog");
      root.setAttribute("aria-modal", "true");
      root.setAttribute("aria-label", "花花工具箱开机动画与启航界面");
      document.body.appendChild(root);
      this._root = root;

      this._keyHandler = (ev) => {
        if (!this._root) return;
        const tag = ev.target && ev.target.tagName ? ev.target.tagName.toUpperCase() : "";
        const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
        if (this._activeView === "splash") {
          if (ev.key === "Escape" || ev.key === " ") {
            ev.preventDefault();
            this._finishSplash();
          } else if (ev.key === "r" || ev.key === "R") {
            ev.preventDefault();
            if (this._splashCtrl) this._splashCtrl.replay();
          }
        } else if (this._activeView === "gateway" && !inInput) {
          if (ev.key === "Escape" && !this._previewMode) {
            ev.preventDefault();
            this.close();
          }
        }
      };
      global.addEventListener("keydown", this._keyHandler);
      return root;
    },

    _clearTimers() {
      if (this._wxPollTimer) {
        clearInterval(this._wxPollTimer);
        this._wxPollTimer = null;
      }
      if (this._smsTimers.register) {
        clearInterval(this._smsTimers.register);
        this._smsTimers.register = null;
      }
      if (this._smsTimers.bind) {
        clearInterval(this._smsTimers.bind);
        this._smsTimers.bind = null;
      }
    },

    _finishSplash() {
      if (this._openGatewayAfter) {
        this.openGateway({
          style: this._style,
          previewMode: this._previewMode,
          tab: this._gwTab || "login",
          onComplete: this._onComplete,
        });
      } else {
        this.close();
      }
    },

    playSplash(options) {
      const opts = options || {};
      if (opts.style && PALETTES[opts.style]) {
        this._style = opts.style;
        saveStyle(opts.style);
      }
      this._previewMode = Boolean(opts.previewMode);
      this._openGatewayAfter = Boolean(opts.openGatewayAfter);
      this._onComplete = typeof opts.onComplete === "function" ? opts.onComplete : null;
      this._activeView = "splash";
      this._clearTimers();
      if (this._gwCatCtrl) {
        this._gwCatCtrl.destroy();
        this._gwCatCtrl = null;
      }
      if (this._splashCtrl) {
        this._splashCtrl.destroy();
        this._splashCtrl = null;
      }

      const root = this._ensureRoot();
      const altLabel = this._style === "noir-gold" ? "🎨 切暖纸金猫" : "🎨 切暗调金猫";
      const skipLabel = this._openGatewayAfter ? "进入启航登录 →" : "跳过动画 →";

      root.innerHTML =
        `<div class="m12-splash-layer" id="m12SplashLayer">` +
        `  <canvas class="m12-splash-canvas" id="m12SplashCanvas"></canvas>` +
        `  <div class="m12-splash-hud-top">` +
        `    <button type="button" class="m12-hud-pill" id="m12HudReplayBtn" title="重播开机动画 (R)">↻ 重播 (R)</button>` +
        `    <button type="button" class="m12-hud-pill" id="m12HudStyleBtn" title="切换暗调金猫 / 暖纸金猫视觉风格">${escHtml(altLabel)}</button>` +
        `    <button type="button" class="m12-hud-pill" id="m12HudGatewayBtn" title="直接进入开机登录 / 注册 / 微信扫码界面">🚪 开机登录</button>` +
        `    <button type="button" class="m12-hud-pill m12-hud-pill-primary" id="m12HudSkipBtn" title="ESC / 空格跳过">${escHtml(skipLabel)}</button>` +
        `  </div>` +
        `</div>`;

      const canvas = root.querySelector("#m12SplashCanvas");
      this._splashCtrl = createSplashController(canvas, {
        style: this._style,
        reviewMode: Boolean(opts.reviewMode),
        onFinished: () => this._finishSplash(),
      });

      const replayBtn = root.querySelector("#m12HudReplayBtn");
      const styleBtn = root.querySelector("#m12HudStyleBtn");
      const gatewayBtn = root.querySelector("#m12HudGatewayBtn");
      const skipBtn = root.querySelector("#m12HudSkipBtn");

      if (replayBtn) {
        replayBtn.addEventListener("click", () => {
          if (this._splashCtrl) this._splashCtrl.replay();
        });
      }
      if (styleBtn) {
        styleBtn.addEventListener("click", () => {
          this.setStyle(this._style === "noir-gold" ? "warm-paper" : "noir-gold");
        });
      }
      if (gatewayBtn) {
        gatewayBtn.addEventListener("click", () => {
          this.openGateway({
            style: this._style,
            previewMode: this._previewMode,
            tab: "login",
            onComplete: this._onComplete,
          });
        });
      }
      if (skipBtn) {
        skipBtn.addEventListener("click", () => this._finishSplash());
      }
    },

    async _fetchLicenseSummary() {
      if (global.state && global.state.licenseStatus) {
        this._licenseSnap = global.state.licenseStatus;
        this._updateGatewayMachineBox();
        return;
      }
      if (this._previewMode && !this._apiBase() && global.location && global.location.protocol === "file:") {
        this._licenseSnap = {
          machineId: resolveMachineId(),
          freeUsed: 2,
          freeTotal: 10,
          freeRemaining: 8,
          activated: false,
          accessLabel: "免费试用剩余 8/10 次",
        };
        this._updateGatewayMachineBox();
        return;
      }
      try {
        const uid = encodeURIComponent(
          typeof global.effectiveUserId === "function" ? global.effectiveUserId() : "local-admin"
        );
        const st = await this._fetchJson(`/api/v1/license/status?userId=${uid}`, { method: "GET" });
        this._licenseSnap = st;
      } catch (_) {
        this._licenseSnap = {
          machineId: resolveMachineId(),
          freeUsed: 0,
          freeTotal: 10,
          freeRemaining: 10,
          activated: false,
          accessLabel: "免费试用剩余 10/10 次",
        };
      }
      this._updateGatewayMachineBox();
    },

    _updateGatewayMachineBox() {
      if (!this._root) return;
      const st = this._licenseSnap;
      const mid = (st && st.machineId) || resolveMachineId();
      const codeEl = this._root.querySelector("#m12GwMachineCode");
      const labelEl = this._root.querySelector("#m12GwQuotaLabel");
      const countEl = this._root.querySelector("#m12GwQuotaCount");
      const fillEl = this._root.querySelector("#m12GwQuotaFill");
      if (codeEl) codeEl.textContent = `🖥 本机码 ${mid}`;

      const tot = Number((st && st.freeTotal) ?? 10);
      const rem = Number((st && st.freeRemaining) ?? tot);
      const pct = st && st.activated ? 100 : tot > 0 ? clamp(Math.round((rem / tot) * 100), 0, 100) : 0;

      if (labelEl) {
        labelEl.textContent =
          st && st.activated
            ? st.accessLabel || "已激活 · 一机一码"
            : `免费试用额度 · 剩余 ${rem}/${tot} 次`;
      }
      if (countEl) {
        countEl.textContent = st && st.activated ? "UNLIMITED" : `${pct}%`;
      }
      if (fillEl) {
        fillEl.style.width = `${pct}%`;
      }
    },

    openGateway(options) {
      const opts = options || {};
      if (opts.style && PALETTES[opts.style]) {
        this._style = opts.style;
        saveStyle(opts.style);
      }
      this._previewMode = Boolean(opts.previewMode);
      this._gwTab = opts.tab === "register" || opts.tab === "wechat" ? opts.tab : "login";
      if (typeof opts.onComplete === "function") this._onComplete = opts.onComplete;
      this._activeView = "gateway";

      this._clearTimers();
      if (this._splashCtrl) {
        this._splashCtrl.destroy();
        this._splashCtrl = null;
      }
      if (this._gwCatCtrl) {
        this._gwCatCtrl.destroy();
        this._gwCatCtrl = null;
      }

      const conn = readConnState();
      this._remoteUrlDraft = conn.remoteUrl || "";
      this._remoteDrawerOpen = conn.mode === "remote";
      this._wxState = {
        status: opts.forceBindPhonePreview ? "need_bind_phone" : "idle",
        sessionId: opts.forceBindPhonePreview ? "preview-wx-session" : "",
        qrDataUrl: "",
        qrPayload: "",
        bindToken: opts.forceBindPhonePreview ? "preview-bind-token" : "",
        wxNickname: opts.forceBindPhonePreview ? "暖阳小猫测试号" : "",
        message: "",
      };

      const root = this._ensureRoot();
      const mid = resolveMachineId();
      const styleToggleText = this._style === "noir-gold" ? "☀ 暖纸金猫" : "🌙 暗调金猫";

      root.innerHTML =
        `<div class="m12-gateway-layer" id="m12GatewayLayer">` +
        `  <div class="m12-gateway-card">` +
        `    <section class="m12-gw-art">` +
        `      <div class="m12-gw-serial-row">` +
        `        <span><span class="m12-gw-dot"></span>HH—06 / GATEWAY</span>` +
        `        <span>SWISS BAUHAUS EDITION</span>` +
        `      </div>` +
        `      <div class="m12-gw-cat-stage">` +
        `        <canvas class="m12-gw-cat-canvas" id="m12GwCatCanvas" width="224" height="224" title="点击或移动鼠标与暖阳金猫互动"></canvas>` +
        `      </div>` +
        `      <div class="m12-gw-headline">` +
        `        <div class="m12-gw-eyebrow">HUAHUA / CREATIVE TERMINAL</div>` +
        `        <h1 class="m12-gw-title">花花工具箱<span class="m12-gw-title-tag">6.0</span></h1>` +
        `        <p class="m12-gw-sub">43+ 创作工具 · 无线协作画布 · 三栏即时聊天 · 本机与云端双模启航</p>` +
        `      </div>` +
        `      <div class="m12-gw-machine-card">` +
        `        <div class="m12-gw-machine-top">` +
        `          <span class="m12-gw-machine-code" id="m12GwMachineCode">🖥 本机码 ${escHtml(mid)}</span>` +
        `          <button type="button" class="m12-gw-copy-btn" id="m12GwCopyMachineBtn">复制</button>` +
        `        </div>` +
        `        <div class="m12-gw-quota-row">` +
        `          <span id="m12GwQuotaLabel">检测本机免费试用额度…</span>` +
        `          <strong id="m12GwQuotaCount" style="font-variant-numeric:tabular-nums;">--</strong>` +
        `        </div>` +
        `        <div class="m12-gw-quota-track"><div class="m12-gw-quota-fill" id="m12GwQuotaFill" style="width:80%;"></div></div>` +
        `      </div>` +
        `      <div class="m12-gw-art-foot">` +
        `        <span>v6.0 · 独立暖阳金猫视觉系统</span>` +
        `        <button type="button" class="m12-gw-link-btn" id="m12GwReplaySplashBtn">↻ 重播开机动画</button>` +
        `      </div>` +
        `    </section>` +
        `    <section class="m12-gw-panel">` +
        `      <div class="m12-gw-panel-head">` +
        `        <div class="m12-gw-panel-title">启航身份验证</div>` +
        `        <div class="m12-gw-panel-tools">` +
        `          <button type="button" class="m12-gw-mini-btn" id="m12ToggleStyleBtn">${escHtml(styleToggleText)}</button>` +
        `          <button type="button" class="m12-gw-mini-btn" id="m12GwCloseBtn" title="进入工作台 / 关闭">✕</button>` +
        `        </div>` +
        `      </div>` +
        `      <div class="m12-gw-tabs" role="tablist">` +
        `        <button type="button" class="m12-gw-tab" data-m12-tab="login" role="tab">账号登录</button>` +
        `        <button type="button" class="m12-gw-tab" data-m12-tab="register" role="tab">自由注册</button>` +
        `        <button type="button" class="m12-gw-tab" data-m12-tab="wechat" role="tab">微信扫码登录</button>` +
        `      </div>` +
        `      <div id="m12GwNoticeHost"></div>` +
        `      <div class="m12-gw-form-body" id="m12GwTabBody"></div>` +
        `      <div class="m12-gw-footer">` +
        `        <div class="m12-gw-dual-row">` +
        `          <button type="button" class="m12-gw-mode-btn" id="m12DirectLocalBtn">⚡ 直进本机微内核工作台</button>` +
        `          <button type="button" class="m12-gw-mode-btn" id="m12ToggleRemoteBtn">☁ 连接云端 / 美国测试服</button>` +
        `        </div>` +
        `        <div class="m12-gw-remote-drawer ${this._remoteDrawerOpen ? "" : "m12-collapsed"}" id="m12RemoteDrawer">` +
        `          <div style="font-size:11.5px;font-weight:700;margin-bottom:6px;opacity:0.86;">云端协作 / 测试服务器地址（留空则连接当前源站）</div>` +
        `          <div class="m12-gw-input-row">` +
        `            <input type="url" class="m12-gw-input" id="m12RemoteUrlInput" placeholder="例如 https://us-test.huahua.studio" value="${escHtml(this._remoteUrlDraft)}" />` +
        `            <button type="button" class="m12-gw-sms-btn" id="m12TestRemoteBtn">测速连通</button>` +
        `          </div>` +
        `        </div>` +
        `      </div>` +
        `    </section>` +
        `  </div>` +
        `</div>`;

      const layer = root.querySelector("#m12GatewayLayer");
      global.requestAnimationFrame(() => {
        if (layer) layer.classList.add("m12-visible");
      });

      // Boot live interactive Golden Cat canvas
      const catCanvas = root.querySelector("#m12GwCatCanvas");
      if (catCanvas) {
        this._gwCatCtrl = createGatewayCatController(catCanvas, () => this._style);
      }

      // Wire left-panel controls
      const copyBtn = root.querySelector("#m12GwCopyMachineBtn");
      if (copyBtn) {
        copyBtn.addEventListener("click", async () => {
          const code = (this._licenseSnap && this._licenseSnap.machineId) || resolveMachineId();
          try {
            await navigator.clipboard.writeText(code);
          } catch (_) {}
          copyBtn.textContent = "已复制 ✓";
          notifyHost(`📋 已复制本机码：${code}`);
          setTimeout(() => {
            if (copyBtn) copyBtn.textContent = "复制";
          }, 1600);
        });
      }

      const replaySplashBtn = root.querySelector("#m12GwReplaySplashBtn");
      if (replaySplashBtn) {
        replaySplashBtn.addEventListener("click", () => {
          this.playSplash({
            style: this._style,
            previewMode: this._previewMode,
            openGatewayAfter: true,
            reviewMode: false,
            onComplete: this._onComplete,
          });
        });
      }

      const toggleStyleBtn = root.querySelector("#m12ToggleStyleBtn");
      if (toggleStyleBtn) {
        toggleStyleBtn.addEventListener("click", () => {
          this.setStyle(this._style === "noir-gold" ? "warm-paper" : "noir-gold");
        });
      }

      const closeBtn = root.querySelector("#m12GwCloseBtn");
      if (closeBtn) {
        closeBtn.addEventListener("click", () => {
          if (this._previewMode) {
            this.playSplash({
              style: this._style,
              previewMode: true,
              reviewMode: true,
              openGatewayAfter: false,
            });
          } else {
            this.close();
          }
        });
      }

      // Tabs
      root.querySelectorAll(".m12-gw-tab").forEach((tabBtn) => {
        tabBtn.addEventListener("click", () => {
          const nextTab = tabBtn.getAttribute("data-m12-tab");
          this._switchGatewayTab(nextTab);
        });
      });

      // Bottom dual-mode actions
      const localBtn = root.querySelector("#m12DirectLocalBtn");
      if (localBtn) {
        localBtn.addEventListener("click", () => {
          if (this._previewMode) {
            this._setNotice("ok", "✨ 预演模式提示：在正式工作台中点击此处将 0 延迟离线进入本机微内核工作台！");
            if (this._gwCatCtrl) this._gwCatCtrl.celebrate();
            return;
          }
          persistConnState({ mode: "local", remoteUrl: "", token: "", user: null });
          notifyHost("⚡ 已直进本机微内核工作台（离线即用）");
          if (typeof global.bootstrap === "function") {
            try { global.bootstrap(); } catch (_) {}
          }
          this.close();
        });
      }

      const toggleRemoteBtn = root.querySelector("#m12ToggleRemoteBtn");
      const remoteDrawer = root.querySelector("#m12RemoteDrawer");
      const remoteInput = root.querySelector("#m12RemoteUrlInput");
      const testRemoteBtn = root.querySelector("#m12TestRemoteBtn");

      if (toggleRemoteBtn && remoteDrawer) {
        toggleRemoteBtn.addEventListener("click", () => {
          this._remoteDrawerOpen = !this._remoteDrawerOpen;
          remoteDrawer.classList.toggle("m12-collapsed", !this._remoteDrawerOpen);
          if (this._remoteDrawerOpen && remoteInput) remoteInput.focus();
        });
      }

      if (remoteInput) {
        remoteInput.addEventListener("input", () => {
          this._remoteUrlDraft = remoteInput.value.trim().replace(/\/+$/, "");
        });
      }

      if (testRemoteBtn) {
        testRemoteBtn.addEventListener("click", async () => {
          const url = (remoteInput ? remoteInput.value.trim() : "").replace(/\/+$/, "");
          this._remoteUrlDraft = url;
          if (!url) {
            this._setNotice("info", "服务器地址已清空，将默认请求当前站点的本机/云端接口。");
            return;
          }
          if (!/^https?:\/\//i.test(url)) {
            this._setNotice("err", "服务器地址必须以 http:// 或 https:// 开头");
            return;
          }
          testRemoteBtn.disabled = true;
          testRemoteBtn.textContent = "检测中…";
          try {
            const health = await this._fetchJson("/api/v1/health", { method: "GET" });
            this._setNotice(
              "ok",
              `✅ 云端服务器已连通：${url}（模式：${health.mode || "server"}，版本：${health.version || "v6.0"}）`
            );
          } catch (e) {
            this._setNotice("err", `连接测试失败：${e.message}`);
          } finally {
            testRemoteBtn.disabled = false;
            testRemoteBtn.textContent = "测速连通";
          }
        });
      }

      this._switchGatewayTab(this._gwTab);
      this._fetchLicenseSummary();
    },

    _setNotice(kind, text) {
      if (!this._root) return;
      const host = this._root.querySelector("#m12GwNoticeHost");
      if (!host) return;
      if (!text) {
        host.innerHTML = "";
        return;
      }
      const cls = kind === "err" ? "m12-gw-notice m12-err" : kind === "ok" ? "m12-gw-notice m12-ok" : "m12-gw-notice";
      host.innerHTML = `<div class="${cls}">${escHtml(text)}</div>`;
    },

    _switchGatewayTab(tab) {
      if (!this._root) return;
      this._gwTab = tab === "register" || tab === "wechat" ? tab : "login";
      if (this._wxPollTimer) {
        clearInterval(this._wxPollTimer);
        this._wxPollTimer = null;
      }
      this._root.querySelectorAll(".m12-gw-tab").forEach((btn) => {
        const active = btn.getAttribute("data-m12-tab") === this._gwTab;
        btn.classList.toggle("active", active);
        btn.setAttribute("aria-selected", active ? "true" : "false");
      });
      this._setNotice("", "");

      const body = this._root.querySelector("#m12GwTabBody");
      if (!body) return;

      if (this._gwTab === "login") {
        this._renderLoginTab(body);
      } else if (this._gwTab === "register") {
        this._renderRegisterTab(body);
      } else {
        this._renderWechatTab(body);
      }
    },

    _onAuthSuccess(data, fallbackUsername) {
      const token = data.token || data.accessToken || "";
      const user = data.user || {
        id: data.userId || fallbackUsername || "user",
        username: fallbackUsername || "member",
        displayName: data.displayName || fallbackUsername || "创作成员",
        role: data.role || "member",
      };
      const remoteUrl = this._remoteUrlDraft || readConnState().remoteUrl;
      persistConnState({
        mode: remoteUrl ? "remote" : readConnState().mode,
        remoteUrl,
        token,
        user,
      });
      if (this._gwCatCtrl) this._gwCatCtrl.celebrate();
      this._setNotice("ok", `🎉 欢迎回来，${user.displayName || user.username}！正在进入花花创作工作台…`);
      notifyHost(`✅ 登录成功：${user.displayName || user.username}`);
      if (!this._previewMode) {
        setTimeout(() => {
          if (typeof global.bootstrap === "function") {
            try { global.bootstrap(); } catch (_) {}
          }
          this.close();
        }, 680);
      }
    },

    _renderLoginTab(container) {
      container.innerHTML =
        `<form id="m12LoginForm" autocomplete="on">` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12LoginAccount">用户名 / 手机号</label>` +
        `    <input class="m12-gw-input" id="m12LoginAccount" type="text" placeholder="输入账号名或 11 位手机号" required />` +
        `  </div>` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12LoginPassword">登录密码</label>` +
        `    <input class="m12-gw-input" id="m12LoginPassword" type="password" placeholder="输入密码" required />` +
        `  </div>` +
        `  <button type="submit" class="m12-gw-submit" id="m12LoginSubmitBtn">进入创作空间 →</button>` +
        `</form>`;

      const form = container.querySelector("#m12LoginForm");
      if (!form) return;
      form.addEventListener("submit", async (ev) => {
        ev.preventDefault();
        const account = container.querySelector("#m12LoginAccount").value.trim();
        const password = container.querySelector("#m12LoginPassword").value;
        const btn = container.querySelector("#m12LoginSubmitBtn");
        if (!account || !password) {
          this._setNotice("err", "请填写完整的账号与密码");
          return;
        }
        btn.disabled = true;
        btn.textContent = "验证身份中…";
        try {
          let data;
          try {
            data = await this._fetchJson("/api/v1/portal/auth/login", {
              method: "POST",
              body: JSON.stringify({
                account,
                username: account,
                phone: /^1\d{10}$/.test(account) ? account : "",
                password,
                machineId: resolveMachineId(),
              }),
            });
          } catch (e1) {
            if (e1.status === 404) {
              data = await this._fetchJson("/api/v1/auth/login", {
                method: "POST",
                body: JSON.stringify({ username: account, password, machineId: resolveMachineId() }),
              });
            } else {
              throw e1;
            }
          }
          this._onAuthSuccess(data, account);
        } catch (err) {
          if (err.isOfflinePreview) {
            this._setNotice("info", "当前处于离线静态预演页（file://）；在花花正式工作台内会自动连接后端鉴权。");
          } else {
            this._setNotice("err", `登录未通过：${err.message}`);
          }
        } finally {
          btn.disabled = false;
          btn.textContent = "进入创作空间 →";
        }
      });
    },

    async _sendSms(purpose, phone, btnEl) {
      if (!/^1[3-9]\d{9}$/.test(phone)) {
        this._setNotice("err", "请输入有效的 11 位中国大陆手机号");
        return;
      }
      const key = purpose === "bind_phone" ? "bind" : "register";
      if (this._smsLeft[key] > 0) return;

      btnEl.disabled = true;
      btnEl.textContent = "发送中…";
      try {
        const res = await this._fetchJson("/api/v1/portal/sms/send", {
          method: "POST",
          body: JSON.stringify({ phone, purpose, machineId: resolveMachineId() }),
        });
        const debugHint = res.debugCode || res.code ? `（测试验证码：${res.debugCode || res.code}）` : "";
        this._setNotice("ok", `📱 短信验证码已发送至 ${phone.slice(0, 3)}****${phone.slice(-4)}${debugHint}`);
        this._startSmsCooldown(key, btnEl, 60);
      } catch (err) {
        if (err.isOfflinePreview) {
          this._setNotice("ok", "✨ 离线预演模拟：短信验证码已发送（预演测试码：668899）");
          this._startSmsCooldown(key, btnEl, 60);
        } else {
          this._setNotice("err", `发送验证码失败：${err.message}`);
          btnEl.disabled = false;
          btnEl.textContent = "获取验证码";
        }
      }
    },

    _startSmsCooldown(key, btnEl, seconds) {
      if (this._smsTimers[key]) clearInterval(this._smsTimers[key]);
      this._smsLeft[key] = seconds;
      const update = () => {
        if (!btnEl || !document.body.contains(btnEl)) {
          clearInterval(this._smsTimers[key]);
          this._smsTimers[key] = null;
          return;
        }
        if (this._smsLeft[key] <= 0) {
          clearInterval(this._smsTimers[key]);
          this._smsTimers[key] = null;
          btnEl.disabled = false;
          btnEl.textContent = "重新获取";
          return;
        }
        btnEl.disabled = true;
        btnEl.textContent = `${this._smsLeft[key]}s 后重发`;
        this._smsLeft[key] -= 1;
      };
      update();
      this._smsTimers[key] = setInterval(update, 1000);
    },

    _renderRegisterTab(container) {
      container.innerHTML =
        `<form id="m12RegisterForm" autocomplete="off">` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12RegUser">用户名</label>` +
        `    <input class="m12-gw-input" id="m12RegUser" type="text" placeholder="设置您的创作昵称 / 登录名" required />` +
        `  </div>` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12RegPhone">手机号</label>` +
        `    <input class="m12-gw-input" id="m12RegPhone" type="tel" maxlength="11" placeholder="请输入 11 位手机号" required />` +
        `  </div>` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12RegSms">短信验证码</label>` +
        `    <div class="m12-gw-input-row">` +
        `      <input class="m12-gw-input" id="m12RegSms" type="text" maxlength="6" placeholder="6 位短信验证码" required />` +
        `      <button type="button" class="m12-gw-sms-btn" id="m12RegSmsBtn">获取验证码</button>` +
        `    </div>` +
        `  </div>` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12RegPass">设置密码</label>` +
        `    <input class="m12-gw-input" id="m12RegPass" type="password" minlength="6" placeholder="至少 6 位登录密码" required />` +
        `  </div>` +
        `  <button type="submit" class="m12-gw-submit" id="m12RegSubmitBtn">自由注册并立即启航 →</button>` +
        `</form>`;

      const smsBtn = container.querySelector("#m12RegSmsBtn");
      const phoneInput = container.querySelector("#m12RegPhone");
      if (smsBtn && phoneInput) {
        smsBtn.addEventListener("click", () => {
          this._sendSms("register", phoneInput.value.trim(), smsBtn);
        });
      }

      const form = container.querySelector("#m12RegisterForm");
      if (!form) return;
      form.addEventListener("submit", async (ev) => {
        ev.preventDefault();
        const username = container.querySelector("#m12RegUser").value.trim();
        const phone = phoneInput.value.trim();
        const smsCode = container.querySelector("#m12RegSms").value.trim();
        const password = container.querySelector("#m12RegPass").value;
        const btn = container.querySelector("#m12RegSubmitBtn");

        if (!username || !/^1[3-9]\d{9}$/.test(phone) || !smsCode || password.length < 6) {
          this._setNotice("err", "请完整填写用户名、有效手机号、验证码及至少 6 位密码");
          return;
        }
        btn.disabled = true;
        btn.textContent = "创建账号中…";
        try {
          let data;
          try {
            data = await this._fetchJson("/api/v1/portal/auth/register", {
              method: "POST",
              body: JSON.stringify({
                username,
                displayName: username,
                phone,
                smsCode,
                code: smsCode,
                password,
                machineId: resolveMachineId(),
              }),
            });
          } catch (e1) {
            if (e1.status === 404) {
              data = await this._fetchJson("/api/v1/auth/register", {
                method: "POST",
                body: JSON.stringify({
                  username,
                  displayName: username,
                  password,
                  machineId: resolveMachineId(),
                }),
              });
            } else {
              throw e1;
            }
          }
          this._onAuthSuccess(data, username);
        } catch (err) {
          if (err.isOfflinePreview) {
            this._onAuthSuccess({ user: { id: "preview", username, displayName: username } }, username);
          } else {
            this._setNotice("err", `注册失败：${err.message}`);
          }
        } finally {
          btn.disabled = false;
          btn.textContent = "自由注册并立即启航 →";
        }
      });
    },

    _renderWechatTab(container) {
      if (this._wxState.status === "need_bind_phone") {
        this._renderWechatBindPhone(container);
        return;
      }

      const safeImgUrl =
        this._wxState.qrDataUrl && /^(data:image\/|https?:\/\/|\/)/i.test(this._wxState.qrDataUrl)
          ? this._wxState.qrDataUrl
          : "";
      const qrMarkup = safeImgUrl
        ? `<img src="${escHtml(safeImgUrl)}" alt="微信登录二维码" />`
        : generateOfflineQrSvg(this._wxState.qrPayload || `huahua-wx:${resolveMachineId()}`);

      const statusText =
        this._wxState.status === "loading"
          ? "正在生成微信安全扫码会话…"
          : this._wxState.status === "scanned"
          ? "✅ 已扫码，请在微信客户端点击确认"
          : this._wxState.status === "expired"
          ? "二维码已过期，请点击下方刷新"
          : this._wxState.message || "打开微信扫一扫 · 一键安全登录花花工作台";

      container.innerHTML =
        `<div class="m12-wx-stage">` +
        `  <div class="m12-wx-qr-frame">` +
        `    ${qrMarkup}` +
        `    <div class="m12-wx-scan-beam"></div>` +
        `  </div>` +
        `  <div class="m12-wx-status-line" id="m12WxStatusLine">${escHtml(statusText)}</div>` +
        `  <div style="font-size:11.5px;opacity:0.68;margin-top:4px;">首次微信扫码后将引导完成手机号安全绑定</div>` +
        `  <div style="display:flex;gap:8px;margin-top:12px;flex-wrap:wrap;justify-content:center;">` +
        `    <button type="button" class="m12-gw-mini-btn" id="m12WxRefreshBtn">↻ 刷新二维码</button>` +
        (this._previewMode
          ? `<button type="button" class="m12-gw-mini-btn" id="m12WxDemoBindBtn">✨ 模拟扫码 → 预览『绑手机』</button>`
          : "") +
        `  </div>` +
        `</div>`;

      const refreshBtn = container.querySelector("#m12WxRefreshBtn");
      if (refreshBtn) {
        refreshBtn.addEventListener("click", () => this._startWechatQr(container));
      }
      const demoBindBtn = container.querySelector("#m12WxDemoBindBtn");
      if (demoBindBtn) {
        demoBindBtn.addEventListener("click", () => {
          this._wxState.status = "need_bind_phone";
          this._wxState.bindToken = "preview-bind-token";
          this._wxState.wxNickname = "暖阳小猫测试号";
          this._renderWechatBindPhone(container);
        });
      }

      if (this._wxState.status === "idle") {
        this._startWechatQr(container);
      } else if (this._wxState.sessionId && (this._wxState.status === "pending" || this._wxState.status === "scanned")) {
        this._beginWechatPoll(container);
      }
    },

    async _startWechatQr(container) {
      if (this._wxPollTimer) {
        clearInterval(this._wxPollTimer);
        this._wxPollTimer = null;
      }
      this._wxState.status = "loading";
      const line = container.querySelector("#m12WxStatusLine");
      if (line) line.textContent = "正在生成微信安全扫码会话…";

      try {
        let data;
        try {
          data = await this._fetchJson("/api/v1/portal/auth/wechat/start", {
            method: "POST",
            body: JSON.stringify({ machineId: resolveMachineId() }),
          });
        } catch (e1) {
          if (e1.status === 404 || e1.status === 405) {
            data = await this._fetchJson("/api/v1/portal/auth/wechat/qr", { method: "GET" });
          } else {
            throw e1;
          }
        }
        this._wxState.sessionId = String(data.sessionId || data.ticket || data.state || "");
        this._wxState.qrDataUrl = String(data.qrDataUrl || data.qrImageUrl || "");
        this._wxState.qrPayload = String(data.qrUrl || data.codeUrl || data.authUrl || this._wxState.sessionId);
        this._wxState.status = "pending";
        this._wxState.message = "请使用微信扫一扫登录";
        if (this._gwTab === "wechat") {
          this._renderWechatTab(container);
          this._beginWechatPoll(container);
        }
      } catch (err) {
        if (err.isOfflinePreview) {
          this._wxState.status = "pending";
          this._wxState.qrPayload = `huahua-preview-wx:${Date.now()}`;
          this._wxState.message = "离线预演二维码 · 可点击下方按钮预览『最后一步：绑手机』";
          if (this._gwTab === "wechat") this._renderWechatTab(container);
        } else {
          this._wxState.status = "error";
          this._wxState.message = `微信扫码暂不可用：${err.message}`;
          if (this._gwTab === "wechat") this._renderWechatTab(container);
        }
      }
    },

    _beginWechatPoll(container) {
      if (this._wxPollTimer) clearInterval(this._wxPollTimer);
      if (!this._wxState.sessionId) return;

      const sid = encodeURIComponent(this._wxState.sessionId);
      this._wxPollTimer = setInterval(async () => {
        if (this._gwTab !== "wechat" || this._activeView !== "gateway") {
          clearInterval(this._wxPollTimer);
          this._wxPollTimer = null;
          return;
        }
        try {
          const res = await this._fetchJson(`/api/v1/portal/auth/wechat/poll?sessionId=${sid}`, {
            method: "GET",
          });
          const st = String(res.status || "").toLowerCase();
          if (st === "need_bind_phone") {
            clearInterval(this._wxPollTimer);
            this._wxPollTimer = null;
            this._wxState.status = "need_bind_phone";
            this._wxState.bindToken = String(res.bindToken || res.tempToken || this._wxState.sessionId);
            this._wxState.wxNickname = String(
              (res.wechatProfile && res.wechatProfile.nickname) || res.nickname || "微信创作用户"
            );
            this._renderWechatBindPhone(container);
          } else if (st === "confirmed" || st === "authed" || st === "success" || res.token) {
            clearInterval(this._wxPollTimer);
            this._wxPollTimer = null;
            this._wxState.status = "confirmed";
            this._onAuthSuccess(res, "wechat-user");
          } else if (st === "scanned") {
            this._wxState.status = "scanned";
            const line = container.querySelector("#m12WxStatusLine");
            if (line) line.textContent = "✅ 已扫码，请在微信客户端点击确认…";
          } else if (st === "expired") {
            clearInterval(this._wxPollTimer);
            this._wxPollTimer = null;
            this._wxState.status = "expired";
            const line = container.querySelector("#m12WxStatusLine");
            if (line) line.textContent = "二维码已过期，请点击下方刷新";
          }
        } catch (_) {
          // Keep polling quietly on transient hiccups
        }
      }, 1600);
    },

    _renderWechatBindPhone(container) {
      const nick = this._wxState.wxNickname || "微信用户";
      container.innerHTML =
        `<div class="m12-wx-bind-card">` +
        `  <div class="m12-wx-bind-badge">✨ 最后一步：绑定手机号</div>` +
        `  <div style="font-size:12px;opacity:0.84;line-height:1.5;">` +
        `    已识别微信身份 <strong>${escHtml(nick)}</strong>。为保障一机一码授权与积分账本安全，请验证手机号完成首次绑定。` +
        `  </div>` +
        `</div>` +
        `<form id="m12WxBindForm" autocomplete="off">` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12BindPhoneInput">手机号</label>` +
        `    <input class="m12-gw-input" id="m12BindPhoneInput" type="tel" maxlength="11" placeholder="输入 11 位手机号" required />` +
        `  </div>` +
        `  <div class="m12-gw-field">` +
        `    <label for="m12BindSmsInput">短信验证码</label>` +
        `    <div class="m12-gw-input-row">` +
        `      <input class="m12-gw-input" id="m12BindSmsInput" type="text" maxlength="6" placeholder="输入 6 位短信验证码" required />` +
        `      <button type="button" class="m12-gw-sms-btn" id="m12BindSmsBtn">获取验证码</button>` +
        `    </div>` +
        `  </div>` +
        `  <button type="submit" class="m12-gw-submit" id="m12BindSubmitBtn">完成绑定并进入工作台 →</button>` +
        `  <div style="text-align:center;margin-top:8px;">` +
        `    <button type="button" class="m12-gw-link-btn" id="m12BackToQrBtn">← 返回重新微信扫码</button>` +
        `  </div>` +
        `</form>`;

      const phoneEl = container.querySelector("#m12BindPhoneInput");
      const smsBtn = container.querySelector("#m12BindSmsBtn");
      const backBtn = container.querySelector("#m12BackToQrBtn");

      if (smsBtn && phoneEl) {
        smsBtn.addEventListener("click", () => {
          this._sendSms("bind_phone", phoneEl.value.trim(), smsBtn);
        });
      }
      if (backBtn) {
        backBtn.addEventListener("click", () => {
          this._wxState.status = "idle";
          this._setNotice("", "");
          this._renderWechatTab(container);
        });
      }

      const form = container.querySelector("#m12WxBindForm");
      if (!form) return;
      form.addEventListener("submit", async (ev) => {
        ev.preventDefault();
        const phone = phoneEl.value.trim();
        const smsCode = container.querySelector("#m12BindSmsInput").value.trim();
        const btn = container.querySelector("#m12BindSubmitBtn");
        if (!/^1[3-9]\d{9}$/.test(phone) || !smsCode) {
          this._setNotice("err", "请输入有效的 11 位手机号与短信验证码");
          return;
        }
        btn.disabled = true;
        btn.textContent = "完成安全绑定中…";
        try {
          const data = await this._fetchJson("/api/v1/portal/auth/wechat/bind-phone", {
            method: "POST",
            body: JSON.stringify({
              sessionId: this._wxState.sessionId,
              bindToken: this._wxState.bindToken,
              phone,
              smsCode,
              code: smsCode,
              machineId: resolveMachineId(),
            }),
          });
          this._onAuthSuccess(data, nick);
        } catch (err) {
          if (err.isOfflinePreview) {
            this._onAuthSuccess({ user: { id: "wx-preview", username: phone, displayName: nick } }, nick);
          } else {
            this._setNotice("err", `手机号绑定失败：${err.message}`);
          }
        } finally {
          btn.disabled = false;
          btn.textContent = "完成绑定并进入工作台 →";
        }
      });
    },

    close() {
      this._clearTimers();
      if (this._splashCtrl) {
        this._splashCtrl.destroy();
        this._splashCtrl = null;
      }
      if (this._gwCatCtrl) {
        this._gwCatCtrl.destroy();
        this._gwCatCtrl = null;
      }
      if (this._keyHandler) {
        global.removeEventListener("keydown", this._keyHandler);
        this._keyHandler = null;
      }
      this._activeView = "none";
      const root = this._root;
      this._root = null;
      const doneCb = this._onComplete;
      this._onComplete = null;

      if (root) {
        root.classList.add("m12-leaving");
        setTimeout(() => {
          if (root.parentNode) root.parentNode.removeChild(root);
          if (typeof doneCb === "function") doneCb();
        }, 420);
      } else if (typeof doneCb === "function") {
        doneCb();
      }
    },

    /* ------------------------------------------------------------------------
       Workspace Non-Invasive Visual Upgrades (Brand Cat Logo + Topbar Button)
       ------------------------------------------------------------------------ */
    mountWorkspaceEnhancements() {
      if (typeof document === "undefined") return;
      if (document.body && document.body.classList.contains("standalone-chat-mode")) return;
      if (new URLSearchParams(global.location ? global.location.search : "").get("standaloneChat") === "1") return;

      // 1. Upgrade Sidebar Brand Logo to Bespoke Vector Golden Bauhaus Cat
      const brandLogo = document.querySelector(".sidebar .brand-logo");
      if (brandLogo && !brandLogo.dataset.m12CatMounted) {
        brandLogo.dataset.m12CatMounted = "1";
        brandLogo.innerHTML = getBrandCatSvg(30);
        brandLogo.title = "花花的工具箱 6.0 · 点击重播独立暖阳金猫开机动画";
        brandLogo.addEventListener("click", () => {
          this.playSplash({ openGatewayAfter: false, reviewMode: false });
        });
      }

      // 2. Inject Subtle Golden Cat Boot Replay Pill into Topbar Actions
      const actions = document.querySelector(".topbar-actions");
      if (actions && !document.getElementById("m12BootReplayBtn")) {
        const pill = document.createElement("button");
        pill.type = "button";
        pill.id = "m12BootReplayBtn";
        pill.className = "btn btn-sm top-quick-pill m12-topbar-cat-pill";
        pill.title = "重播黄色小猫开机动画 / 打开启航登录界面";
        pill.innerHTML = `${getBrandCatSvg(15)}<span>开屏</span>`;
        pill.addEventListener("click", () => {
          this.playSplash({ openGatewayAfter: true, reviewMode: false });
        });
        const rechargeBtn = document.getElementById("quickRechargeBtn");
        if (rechargeBtn && rechargeBtn.parentNode === actions) {
          actions.insertBefore(pill, rechargeBtn);
        } else {
          actions.appendChild(pill);
        }
      }
    },

    _autoBootOnWorkspaceReady() {
      const appShell = document.getElementById("app");
      if (!appShell) return;
      this.mountWorkspaceEnhancements();

      const params = new URLSearchParams(global.location ? global.location.search : "");
      if (params.get("standaloneChat") === "1" || params.get("skipBoot") === "1") return;
      if (document.body.classList.contains("standalone-chat-mode")) return;

      if (params.get("gateway") === "1") {
        this.openGateway({ tab: "login" });
        return;
      }
      if (params.get("boot") === "1") {
        this.playSplash({ openGatewayAfter: false });
        return;
      }

      // Friendly to headless E2E checks: skip unsolicited autoplay under navigator.webdriver
      if (global.navigator && global.navigator.webdriver) return;

      let alreadySeen = false;
      try {
        alreadySeen = sessionStorage.getItem(SESSION_BOOT_SEEN_KEY) === "1";
      } catch (_) {}
      if (!alreadySeen) {
        try {
          sessionStorage.setItem(SESSION_BOOT_SEEN_KEY, "1");
        } catch (_) {}
        this.playSplash({ openGatewayAfter: false });
      }
    },
  };

  global.HuahuaBootExperience = experience;

  if (typeof document !== "undefined") {
    if (document.readyState === "loading") {
      document.addEventListener("DOMContentLoaded", () => experience._autoBootOnWorkspaceReady());
    } else {
      experience._autoBootOnWorkspaceReady();
    }
  }
})(typeof window !== "undefined" ? window : globalThis);
