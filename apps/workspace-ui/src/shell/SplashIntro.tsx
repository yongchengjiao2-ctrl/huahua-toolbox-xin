import { useCallback, useEffect, useRef, useState } from "react";
import { create } from "zustand";
import { authMediaUrl, useConn } from "@/core/conn";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { postDesktopShellMessage } from "@/core/desktop";
import { AuthCard } from "@/features/account/LoginDialog";
import { Minus, X } from "lucide-react";
import { hasCustomWindowChrome, windowClose, windowMinimize } from "./mac/WindowControls";

export type SplashPhase = "booting" | "needs-login" | "ready" | "error";

const SPLASH_SESSION_KEY = "hh_splash_played_v7";
const SPLASH_AUTOPLAY_KEY = "hh_stardust_splash_autoplay_v1";
const LOCAL_AVATAR_KEY = "hh-avatar";
const DEFAULT_DOTS_ART = "/splash/assets/dots2.jpg";

const TOTAL_D = 15400;
const BURST_B = 14000;
const EXIT_FADE_AT = 15060;
const SKIP_FADE_MS = 240;
const LOGIN_SHOT_AT = 8200;
/** 登录成功后的「确认身份 → 验证并载入工具箱」镜头起点 */
const VERIFY_SHOT_AT = 9800;

const LOADS: ReadonlyArray<readonly [string, number, number]> = [
  ["同步团队数据", 11400, 12100],
  ["载入剪辑素材", 11550, 12650],
  ["载入画布模板", 11900, 12950],
  ["载入文案库", 12250, 13300],
  ["连接协作服务", 12550, 13700],
];

function readAutoPlayPref(): boolean {
  if (typeof window === "undefined") return false;
  try {
    // 每次打开都播放花花星点开屏动画（可在设置里关闭）
    const raw = window.localStorage.getItem(SPLASH_AUTOPLAY_KEY);
    return raw !== "0";
  } catch {
    return true;
  }
}

function shouldPlayColdStart(form: string, autoPlayEnabled: boolean): boolean {
  if (typeof window === "undefined") return false;
  if (form !== "main") return false;
  try {
    const q = new URLSearchParams(window.location.search);
    if (q.get("splash") === "1") return true;
    if (q.get("splash") === "0") return false;
  } catch {
    /* ignore */
  }
  if (!autoPlayEnabled) return false;
  try {
    if (window.sessionStorage.getItem(SPLASH_SESSION_KEY) === "1") return false;
  } catch {
    /* ignore */
  }
  return true;
}

function markSplashPlayed() {
  try {
    window.sessionStorage.setItem(SPLASH_SESSION_KEY, "1");
  } catch {
    /* ignore */
  }
}

interface SplashStoreState {
  active: boolean;
  replayMode: boolean;
  runId: number;
  /** 从哪个时间点开始播放（退出登录后直接回到星空登录镜头） */
  startAt: number;
  showLogin: () => void;
  /** 登录成功但开屏未在播放时，补播「验证并载入工具箱」段落 */
  playVerify: () => void;
  autoPlayEnabled: boolean;
  setAutoPlayEnabled: (enabled: boolean) => void;
  replaySplash: () => void;
  closeSplash: () => void;
}

export const useSplashStore = create<SplashStoreState>((set) => {
  const autoPlayEnabled = readAutoPlayPref();
  const form = useRoute.getState().form;
  const coldOk = shouldPlayColdStart(form, autoPlayEnabled);
  if (coldOk) markSplashPlayed();
  return {
    active: coldOk,
    replayMode: false,
    runId: coldOk ? 1 : 0,
    startAt: 0,
    showLogin: () =>
      set((st) => (st.active ? st : { active: true, replayMode: false, startAt: LOGIN_SHOT_AT, runId: st.runId + 1 })),
    playVerify: () =>
      set((st) => (st.active ? st : { active: true, replayMode: false, startAt: VERIFY_SHOT_AT, runId: st.runId + 1 })),
    autoPlayEnabled,
    setAutoPlayEnabled: (enabled: boolean) => {
      try {
        window.localStorage.setItem(SPLASH_AUTOPLAY_KEY, enabled ? "1" : "0");
      } catch {
        /* ignore */
      }
      set({ autoPlayEnabled: enabled });
    },
    replaySplash: () =>
      set((st) => ({
        active: true,
        replayMode: true,
        startAt: 0,
        runId: st.runId + 1,
      })),
    closeSplash: () => set({ active: false, replayMode: false }),
  };
});

// 主窗口：从「需要登录」变成「已登录」时，无论用的是哪个登录入口，都播放验证并载入工具箱的动画
if (typeof window !== "undefined") {
  useSession.subscribe((st, prev) => {
    if (prev.phase !== "needs-login" || st.phase !== "ready") return;
    if (useRoute.getState().form !== "main") return;
    useSplashStore.getState().playVerify();
  });
}

/** 从工作台任意位置手动重播完整的 15.4 秒花花星点开屏动画 */
export function replaySplash() {
  useSplashStore.getState().replaySplash();
}

function ensureSplashFonts(onLoaded?: () => void) {
  if (typeof document === "undefined") return;
  let fired = false;
  const done = () => {
    if (fired) return;
    fired = true;
    onLoaded?.();
  };
  const fallbackTimer = window.setTimeout(done, 220);
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready
      .then(() => {
        window.clearTimeout(fallbackTimer);
        done();
      })
      .catch(() => {
        window.clearTimeout(fallbackTimer);
        done();
      });
  }
}

const clamp = (v: number, a = 0, b = 1) => Math.min(b, Math.max(a, v));
const seg = (t: number, a: number, b: number) => clamp((t - a) / (b - a));
const lerp = (a: number, b: number, k: number) => a + (b - a) * k;
const E = {
  out: (x: number) => 1 - Math.pow(1 - x, 3),
  in: (x: number) => x * x * x,
  io: (x: number) => (x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2),
  back: (x: number) => {
    const c = 1.70158;
    return 1 + (c + 1) * Math.pow(x - 1, 3) + c * Math.pow(x - 1, 2);
  },
};
const bell = (t: number, a: number, b: number) => Math.sin(seg(t, a, b) * Math.PI);

function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s += 0x6d2b79f5;
    let r = Math.imul(s ^ (s >>> 15), 1 | s);
    r ^= r + Math.imul(r ^ (r >>> 7), 61 | r);
    return ((r ^ (r >>> 14)) >>> 0) / 4294967296;
  };
}

const VS = `attribute vec4 a0;attribute vec4 a1;attribute vec4 a2;attribute vec3 aC;
uniform float uT,uSz,uReK,uB;uniform vec3 uH;uniform vec4 uA;varying vec3 vC;
float io(float x){return x<.5?4.*x*x*x:1.-pow(-2.*x+2.,3.)/2.;}
float oc(float x){return 1.-pow(1.-x,3.);}
void main(){
  vec2 l;float grow=1.;
  if(uT<3000.){float k=io(clamp((uT-250.-a1.z)/1900.,0.,1.));
    if(k<=0.){gl_Position=vec4(2.,2.,0.,1.);gl_PointSize=0.;vC=vec3(0.);return;}
    float ang=a0.z+(1.-k)*a1.y,rr=a0.w+(1.-k)*a1.x;l=vec2(cos(ang),sin(ang))*rr;grow=mix(.6,1.,k);}
  else{l=a0.xy+vec2(sin(uT/600.+a2.x),cos(uT/700.+a2.x))*.8;}
  vec2 p=uH.xy+l*uH.z;
  if(uT>=uB){float k=oc(clamp((uT-uB-a2.z)/550.,0.,1.));vec2 hp=uH.xy+a0.xy*uH.z;
    vec2 o=hp+vec2(cos(a2.x),sin(a2.x)*.75)*a2.y*k;p=mix(o,hp,uReK);}
  float al=a2.w<.5?uA.x:(a2.w<1.5?uA.y:(a2.w<2.5?uA.z:uA.w));
  vC=aC*al;
  vec2 c=p/vec2(640.,360.)-1.;gl_Position=vec4(c.x,-c.y,0.,1.);
  gl_PointSize=a1.w*uSz*grow*2.+1.2;
}`;

const FS = `precision mediump float;varying vec3 vC;
void main(){vec2 d=gl_PointCoord-.5;float r=length(d)*2.;float m=1.-smoothstep(.5,1.,r);if(m<=0.)discard;gl_FragColor=vec4(vC*m,m);}`;

interface DotParticle {
  hx: number;
  hy: number;
  rh: number;
  ah: number;
  col: [number, number, number];
  rad: number;
  R0: number;
  spin: number;
  dl: number;
  pg: number;
  bang: number;
  bd: number;
  bdl: number;
}

interface TextParticle {
  x: number;
  y: number;
  a: number;
  R: number;
  dl: number;
  s: number;
  c: string;
}

/**
 * 花花星点开屏动画（WebGL 11,500 粒子 + CPU 降级 + 身份核验与工作台加载）：
 * - 已登录冷启动 / 手动重播：完整演绎 01 星尘汇聚 → 02 注视 → 03 品牌 → 04 登录 → 05 确认身份（真实头像与昵称）→ 06 加载工作台 → 07 星点散开进入工作台；
 * - 未登录冷启动：演绎 01～03 后，花花驻留星空顶部，升起真实可交互毛玻璃登录卡，登录成功后无缝衔接 05 确认身份 → 06 加载工作台 → 07 进入工作台；
 * - 独立工具窗口 (?detached=1) / 独立聊天 / 桌宠浮窗严禁播放；支持 Esc 或右上角按钮随时跳过。
 */
export function SplashIntro({ phase }: { phase: SplashPhase }) {
  const form = useRoute((s) => s.form);
  const active = useSplashStore((s) => s.active);
  const replayMode = useSplashStore((s) => s.replayMode);
  const runId = useSplashStore((s) => s.runId);
  const closeSplash = useSplashStore((s) => s.closeSplash);
  const startAt = useSplashStore((s) => s.startAt);
  const startAtRef = useRef(startAt);
  startAtRef.current = startAt;

  const connUser = useConn((s) => s.user);
  const membership = useSession((s) => s.membership);

  const [leaving, setLeaving] = useState(false);
  const [soundOn, setSoundOn] = useState(false);
  const [interactiveLogin, setInteractiveLogin] = useState(false);
  const [avatarFallback, setAvatarFallback] = useState(false);

  const wrapRef = useRef<HTMLDivElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const cvRef = useRef<HTMLCanvasElement | null>(null);
  const glRef = useRef<HTMLCanvasElement | null>(null);
  const fxRef = useRef<HTMLCanvasElement | null>(null);

  const wmRef = useRef<HTMLDivElement | null>(null);
  const wmCnRef = useRef<HTMLDivElement | null>(null);
  const sweepRef = useRef<HTMLElement | null>(null);
  const wmEnRef = useRef<HTMLDivElement | null>(null);
  const hlRef = useRef<HTMLElement | null>(null);
  const hrRef = useRef<HTMLElement | null>(null);

  const cardRef = useRef<HTMLDivElement | null>(null);
  const vFormRef = useRef<HTMLDivElement | null>(null);
  const vIdRef = useRef<HTMLDivElement | null>(null);
  const vLoadRef = useRef<HTMLDivElement | null>(null);
  const inURef = useRef<HTMLElement | null>(null);
  const cURef = useRef<HTMLElement | null>(null);
  const barURef = useRef<HTMLElement | null>(null);
  const inPRef = useRef<HTMLElement | null>(null);
  const cPRef = useRef<HTMLElement | null>(null);
  const barPRef = useRef<HTMLElement | null>(null);
  const btnRef = useRef<HTMLDivElement | null>(null);
  const btnTRef = useRef<HTMLSpanElement | null>(null);
  const spinRef = useRef<HTMLSpanElement | null>(null);
  const pawRef = useRef<SVGSVGElement | null>(null);

  const scanArcRef = useRef<SVGCircleElement | null>(null);
  const ringRef = useRef<SVGCircleElement | null>(null);
  const checkGRef = useRef<SVGGElement | null>(null);
  const chipRef = useRef<HTMLSpanElement | null>(null);
  const welcomeRef = useRef<HTMLDivElement | null>(null);
  const ckRefs = useRef<Array<HTMLDivElement | null>>([null, null, null]);
  const icRefs = useRef<Array<HTMLSpanElement | null>>([null, null, null]);

  const leRefs = useRef<Array<HTMLElement | null>>([]);
  const luRefs = useRef<Array<HTMLElement | null>>([]);
  const pNumRef = useRef<HTMLSpanElement | null>(null);
  const pEtaRef = useRef<HTMLSpanElement | null>(null);
  const pFillRef = useRef<HTMLElement | null>(null);

  const endTxtRef = useRef<HTMLDivElement | null>(null);
  const markRef = useRef<HTMLDivElement | null>(null);
  const hudRightRef = useRef<HTMLDivElement | null>(null);

  const phaseRef = useRef<SplashPhase>(phase);
  phaseRef.current = phase;
  const replayModeRef = useRef<boolean>(replayMode);
  replayModeRef.current = replayMode;
  const soundOnRef = useRef<boolean>(soundOn);
  soundOnRef.current = soundOn;
  const leavingRef = useRef<boolean>(false);
  const timelineRef = useRef<{ t: number; holdClock: number; wasWaitingLogin: boolean }>({
    t: 0,
    holdClock: 0,
    wasWaitingLogin: false,
  });
  const actxRef = useRef<AudioContext | null>(null);

  // 解析展示给动画的真实用户头像、账号、昵称与团队信息（同时兼容 ?avatar=&name=&team=&account= 参数）
  const queryParams = typeof window !== "undefined" ? new URLSearchParams(window.location.search) : null;
  const qAvatar = queryParams?.get("avatar") || "";
  const qName = queryParams?.get("name") || "";
  const qTeam = queryParams?.get("team") || "";
  const qAccount = queryParams?.get("account") || "";

  let savedLocalAvatar = "";
  if (typeof window !== "undefined") {
    try {
      savedLocalAvatar = window.localStorage.getItem(LOCAL_AVATAR_KEY) || "";
    } catch {
      /* ignore */
    }
  }

  const resolvedAccount = (qAccount || connUser?.username || "huahua.studio").trim() || "huahua.studio";
  const resolvedTeamName = (membership?.activeTeam?.name || "剪辑一组").trim() || "剪辑一组";
  const resolvedDisplayName = (qName || connUser?.displayName || connUser?.username || "花花的主人").trim();
  const resolvedWhoTeam = (qTeam || `${resolvedAccount} · ${resolvedTeamName}`).trim();
  const customAvatarUrl =
    !avatarFallback && (qAvatar || (connUser?.avatarUrl ? authMediaUrl(connUser.avatarUrl) : "") || savedLocalAvatar);
  // 全站头像统一为花花 logo
  void customAvatarUrl;
  const resolvedAvatarSrc = avatarFallback ? DEFAULT_DOTS_ART : "/brand/huahua-logo-128.png";
  const isOwnAvatar = !avatarFallback;

  const userAccountRef = useRef<string>(resolvedAccount);
  userAccountRef.current = resolvedAccount;

  useEffect(() => {
    setAvatarFallback(false);
  }, [connUser?.avatarUrl, qAvatar, runId]);

  const finishSplash = useCallback(
    (immediate = false) => {
      if (immediate) {
        leavingRef.current = false;
        setLeaving(false);
        setInteractiveLogin(false);
        closeSplash();
        return;
      }
      if (leavingRef.current) return;
      leavingRef.current = true;
      setLeaving(true);
      window.setTimeout(() => {
        leavingRef.current = false;
        setLeaving(false);
        setInteractiveLogin(false);
        closeSplash();
      }, SKIP_FADE_MS);
    },
    [closeSplash]
  );

  // 遇到后端连接错误时立即让位给错误重连界面
  useEffect(() => {
    if (!active || replayMode) return;
    if (phase === "error") {
      finishSplash(true);
    }
  }, [active, replayMode, phase, finishSplash]);

  // 未登录状态在交互登录卡完成真实登录后，无缝推进至 Shot 05（确认身份 9800ms）
  useEffect(() => {
    if (!active || replayMode) return;
    if (phase === "ready" && timelineRef.current.wasWaitingLogin) {
      timelineRef.current.wasWaitingLogin = false;
      timelineRef.current.t = 9800;
      setInteractiveLogin(false);
    }
  }, [active, replayMode, phase]);

  const handleSkipAction = useCallback(() => {
    if (!active) return;
    // 未登录且尚未到达登录卡：跳过前序镜头直达星空登录卡
    if (!replayModeRef.current && phaseRef.current === "needs-login") {
      if (timelineRef.current.t < 8200) {
        timelineRef.current.t = 8200;
        timelineRef.current.wasWaitingLogin = true;
        setInteractiveLogin(true);
      }
      return;
    }
    finishSplash(false);
  }, [active, finishSplash]);

  // Esc 快捷键跳过（焦点在输入框内时不拦截用户正常编辑）
  useEffect(() => {
    if (!active) return;
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target && target.closest("input, textarea, select, [contenteditable='true']")) {
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        handleSkipAction();
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [active, handleSkipAction]);

  // 核心 60fps 星点动画渲染引擎
  useEffect(() => {
    if (!active || form !== "main") return;

    leavingRef.current = false;
    setLeaving(false);
    setInteractiveLogin(false);
    // 星空登录镜头（未登录时）或登录成功后的验证镜头，都从指定时间点开始
    const t0 = replayModeRef.current
      ? 0
      : phaseRef.current === "needs-login"
        ? startAtRef.current
        : startAtRef.current >= VERIFY_SHOT_AT
          ? startAtRef.current
          : 0;
    timelineRef.current = { t: t0, holdClock: 0, wasWaitingLogin: phaseRef.current === "needs-login" && t0 > 0 };

    const wrapEl = wrapRef.current;
    const stageEl = stageRef.current;
    const cvEl = cvRef.current;
    const glEl = glRef.current;
    const fxEl = fxRef.current;
    if (!wrapEl || !stageEl || !cvEl || !glEl || !fxEl) return;

    const ctx = cvEl.getContext("2d");
    const fx = fxEl.getContext("2d");
    if (!ctx || !fx) return;

    let disposed = false;
    let rafId = 0;

    // 1. 响应式等比缩放 1280×720 舞台（居中铺满且不裁切）
    const fitStage = () => {
      if (!wrapEl || !stageEl) return;
      const vw = wrapEl.clientWidth || window.innerWidth || 1280;
      const vh = wrapEl.clientHeight || window.innerHeight || 720;
      const scale = Math.max(0.2, Math.min(vw / 1280, vh / 720));
      stageEl.style.transform = `translate(-50%, -50%) scale(${scale.toFixed(5)})`;
    };
    fitStage();
    const ro = new ResizeObserver(fitStage);
    ro.observe(wrapEl);

    // 2. 艺术参数与静态夜空底图
    const V = {
      src: DEFAULT_DOTS_ART,
      bg: [20, 9, 22] as const,
      n: 11500,
      gamma: 1.25,
      eyes: [
        [315, 425],
        [615, 430],
      ] as const,
      hi: [
        [280, 400],
        [585, 403],
      ] as const,
      ear: [835, 60] as const,
      overlay: 0.17,
    };
    const CW = 920;
    const CH = 820;
    const OX = 460;
    const OY = 410;
    const PASS_LEN = 10;

    const DUST = Array.from({ length: 120 }, (_, i) => {
      const r = rng(i * 17 + 3);
      return {
        x: r() * 1280,
        y: r() * 720,
        s: 0.4 + r() * 1.2,
        v: 3 + r() * 10,
        ph: r() * 6.28,
        a: 0.12 + r() * 0.4,
      };
    });
    const TRAIL = Array.from({ length: 60 }, (_, i) => {
      const r = rng(i * 29 + 1);
      return {
        off: r() * 2600,
        life: 1400 + r() * 1400,
        dx: 20 + r() * 120,
        dy: -(40 + r() * 140),
        s: 0.5 + r() * 1.3,
        sw: r() * 6.28,
      };
    });

    const P: DotParticle[] = [];
    let IMG: HTMLCanvasElement | null = null;
    let TXT: TextParticle[] = [];
    let ready = false;
    let txtReady = false;

    // 3. WebGL GPU 粒子渲染器 + CPU 软渲染降级
    let gl: WebGLRenderingContext | null = null;
    let glp: WebGLProgram | null = null;
    let glBuf: WebGLBuffer | null = null;
    let glN = 0;
    const U: Record<string, WebGLUniformLocation | null> = {};

    const initGL = () => {
      try {
        gl = glEl.getContext("webgl", {
          premultipliedAlpha: true,
          alpha: true,
          antialias: false,
          preserveDrawingBuffer: false,
        });
      } catch {
        gl = null;
      }
      if (!gl) return false;
      const compile = (type: number, src: string) => {
        if (!gl) throw new Error("no gl");
        const sh = gl.createShader(type);
        if (!sh) throw new Error("createShader failed");
        gl.shaderSource(sh, src);
        gl.compileShader(sh);
        if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
          const info = gl.getShaderInfoLog(sh) || "shader compile error";
          gl.deleteShader(sh);
          throw new Error(info);
        }
        return sh;
      };
      try {
        const vs = compile(gl.VERTEX_SHADER, VS);
        const fs = compile(gl.FRAGMENT_SHADER, FS);
        glp = gl.createProgram();
        if (!glp) throw new Error("createProgram failed");
        gl.attachShader(glp, vs);
        gl.attachShader(glp, fs);
        gl.linkProgram(glp);
        gl.deleteShader(vs);
        gl.deleteShader(fs);
        if (!gl.getProgramParameter(glp, gl.LINK_STATUS)) {
          throw new Error(gl.getProgramInfoLog(glp) || "link error");
        }
      } catch {
        gl = null;
        glp = null;
        return false;
      }
      gl.useProgram(glp);
      ["uT", "uSz", "uReK", "uB", "uH", "uA"].forEach((n) => {
        if (gl && glp) U[n] = gl.getUniformLocation(glp, n);
      });
      gl.enable(gl.BLEND);
      gl.blendFunc(gl.ONE, gl.ONE);
      gl.viewport(0, 0, 1280, 720);
      gl.clearColor(0, 0, 0, 0);
      return true;
    };

    const uploadGL = () => {
      if (!gl || !glp) return;
      const S = 15;
      const d = new Float32Array(P.length * S);
      P.forEach((p, i) => {
        d.set(
          [
            p.hx,
            p.hy,
            p.ah,
            p.rh,
            p.R0,
            p.spin,
            p.dl,
            p.rad,
            p.bang,
            p.bd,
            p.bdl,
            p.pg,
            p.col[0] / 255,
            p.col[1] / 255,
            p.col[2] / 255,
          ],
          i * S
        );
      });
      glBuf = gl.createBuffer();
      gl.bindBuffer(gl.ARRAY_BUFFER, glBuf);
      gl.bufferData(gl.ARRAY_BUFFER, d, gl.STATIC_DRAW);
      (
        [
          ["a0", 4, 0],
          ["a1", 4, 4],
          ["a2", 4, 8],
          ["aC", 3, 12],
        ] as const
      ).forEach(([n, sz, off]) => {
        if (!gl || !glp) return;
        const loc = gl.getAttribLocation(glp, n);
        if (loc >= 0) {
          gl.enableVertexAttribArray(loc);
          gl.vertexAttribPointer(loc, sz, gl.FLOAT, false, S * 4, off * 4);
        }
      });
      glN = P.length;
    };

    const useGL = initGL();
    let cpu: {
      c: HTMLCanvasElement;
      x: CanvasRenderingContext2D;
      img: ImageData;
      buf: Uint8ClampedArray;
      ker: Map<number, { o: number[]; n: number }>;
    } | null = null;

    if (!useGL) {
      const c = document.createElement("canvas");
      c.width = 1280;
      c.height = 720;
      const x = c.getContext("2d");
      if (x) {
        const img = x.createImageData(1280, 720);
        cpu = { c, x, img, buf: img.data, ker: new Map() };
      }
      glEl.style.display = "none";
    } else {
      glEl.style.display = "block";
    }

    const cpuDots = (
      tNow: number,
      H: { x: number; y: number; s: number },
      sz: number,
      alphaFor: number[],
      reK: number
    ) => {
      if (!cpu) return;
      const { buf, ker } = cpu;
      buf.fill(0);
      const kern = (q: number) => {
        let k = ker.get(q);
        if (k) return k;
        const r = q / 4;
        const n = Math.ceil(r + 0.5);
        const o: number[] = [];
        for (let dy = -n; dy <= n; dy++) {
          for (let dx = -n; dx <= n; dx++) {
            const w = r + 0.5 - Math.hypot(dx, dy);
            if (w > 0) o.push((dy * 1280 + dx) * 4, w > 1 ? 1 : w);
          }
        }
        k = { o, n };
        ker.set(q, k);
        return k;
      };
      for (const p of P) {
        let lx: number;
        let ly: number;
        let g = 1;
        if (tNow < 3000) {
          const k = E.io(seg(tNow, 250 + p.dl, 250 + p.dl + 1900));
          if (k <= 0) continue;
          const ang = p.ah + (1 - k) * p.spin;
          const rr = p.rh + (1 - k) * p.R0;
          lx = Math.cos(ang) * rr;
          ly = Math.sin(ang) * rr;
          g = lerp(0.6, 1, k);
        } else {
          lx = p.hx;
          ly = p.hy;
        }
        let x = H.x + lx * H.s;
        let y = H.y + ly * H.s;
        if (tNow >= BURST_B) {
          const k = E.out(seg(tNow, BURST_B + p.bdl, BURST_B + 550 + p.bdl));
          const hx = H.x + p.hx * H.s;
          const hy = H.y + p.hy * H.s;
          x = lerp(hx + Math.cos(p.bang) * p.bd * k, hx, reK);
          y = lerp(hy + Math.sin(p.bang) * p.bd * k * 0.75, hy, reK);
        }
        const a = alphaFor[p.pg];
        const k = kern(Math.max(1, Math.round(p.rad * sz * g * 4)));
        const xi = x | 0;
        const yi = y | 0;
        if (xi < k.n || yi < k.n || xi >= 1280 - k.n || yi >= 720 - k.n) continue;
        const base = (yi * 1280 + xi) * 4;
        const o = k.o;
        for (let j = 0; j < o.length; j += 2) {
          const idx = base + o[j];
          const w = o[j + 1] * a;
          buf[idx] += p.col[0] * w;
          buf[idx + 1] += p.col[1] * w;
          buf[idx + 2] += p.col[2] * w;
          buf[idx + 3] = 255;
        }
      }
      cpu.x.putImageData(cpu.img, 0, 0);
      ctx.globalCompositeOperation = "lighter";
      ctx.globalAlpha = 1;
      ctx.drawImage(cpu.c, 0, 0);
      ctx.globalCompositeOperation = "source-over";
    };

    // 4. 采样字标轮廓生成 2800 颗金色字尘
    const buildText = () => {
      if (disposed || !stageRef.current || !wmCnRef.current) return;
      const wmChars = Array.from(wmCnRef.current.querySelectorAll("span"));
      if (wmChars.length === 0) return;
      const sr = stageRef.current.getBoundingClientRect();
      const k = sr.width / 1280;
      if (!k || k <= 0.01) return;

      const c = document.createElement("canvas");
      c.width = 1280;
      c.height = 720;
      const x = c.getContext("2d");
      if (!x) return;

      const cs = getComputedStyle(wmCnRef.current);
      const fs = parseFloat(cs.fontSize) || 92;
      x.font = `${fs}px ${cs.fontFamily}`;
      x.textAlign = "center";
      x.textBaseline = "middle";
      x.fillStyle = "#fff";

      const saved = wmChars.map((s) => s.style.transform);
      wmChars.forEach((s) => {
        s.style.transform = "none";
      });
      wmChars.forEach((s) => {
        const b = s.getBoundingClientRect();
        x.fillText(
          s.textContent || "",
          (b.left - sr.left) / k + b.width / k / 2 - fs * 0.08,
          (b.top - sr.top) / k + b.height / k / 2
        );
      });
      wmChars.forEach((s, i) => {
        s.style.transform = saved[i];
      });

      const y0 = 300;
      const h = 220;
      const d = x.getImageData(0, y0, 1280, h).data;
      const r = rng(99);
      const nextTxt: TextParticle[] = [];
      let tries = 0;
      while (nextTxt.length < 2800 && tries < 500000) {
        tries++;
        const X = Math.floor(r() * 1280);
        const Y = Math.floor(r() * h);
        if (d[(Y * 1280 + X) * 4 + 3] < 140) continue;
        nextTxt.push({
          x: X,
          y: y0 + Y,
          a: r() * 6.283,
          R: 110 + r() * 300,
          dl: ((X - 360) / 560) * 520 + r() * 260,
          s: 0.6 + r() * 1,
          c: Y < 100 ? "#ffe7b8" : Y < 130 ? "#ffc878" : "#f39a45",
        });
      }
      if (nextTxt.length > 0) {
        TXT = nextTxt;
        txtReady = true;
      }
    };

    ensureSplashFonts(() => {
      window.setTimeout(buildText, 30);
    });
    const textTimer = window.setTimeout(buildText, 40);

    // 5. 加载花花星点原图并采样 11,500 颗粒子（附带 1.5s 离线程序化粒子兜底，杜绝任何资源异常导致卡屏）
    const initProceduralFallbackParticles = () => {
      if (disposed || ready) return;
      const r = rng(2026);
      while (P.length < 7200) {
        const ang = r() * 6.2831853;
        const radNorm = Math.pow(r(), 0.62);
        const hx = Math.cos(ang) * radNorm * 310;
        const hy = Math.sin(ang) * radNorm * 290;
        const rh = Math.hypot(hx, hy);
        const ah = Math.atan2(hy, hx);
        const warm = 0.65 + 0.35 * r();
        const col: [number, number, number] = [
          Math.min(255, Math.round(255 * warm)),
          Math.min(255, Math.round(188 * warm)),
          Math.min(255, Math.round(98 * warm)),
        ];
        P.push({
          hx,
          hy,
          rh,
          ah,
          col,
          rad: 0.6 + 1.2 * r(),
          R0: 700 + r() * 900,
          spin: 2 + r() * 2.6,
          dl: r() * 900 * (rh / 520) + r() * 250,
          pg: P.length % 4,
          bang: r() * 6.283,
          bd: 300 + r() * 800,
          bdl: r() * 200,
        });
      }
      if (useGL) uploadGL();
      ready = true;
      drawFrame(timelineRef.current.t, 0);
    };

    const imgFallbackTimer = window.setTimeout(initProceduralFallbackParticles, 1500);
    const im = new Image();
    im.onerror = () => {
      window.clearTimeout(imgFallbackTimer);
      initProceduralFallbackParticles();
    };
    im.onload = () => {
      window.clearTimeout(imgFallbackTimer);
      if (disposed || ready) return;
      const c = document.createElement("canvas");
      c.width = CW;
      c.height = CH;
      const x = c.getContext("2d");
      if (!x) {
        initProceduralFallbackParticles();
        return;
      }
      x.drawImage(im, 0, 0);
      const d = x.getImageData(0, 0, CW, CH).data;

      const m = document.createElement("canvas");
      m.width = CW;
      m.height = CH;
      const mx = m.getContext("2d");
      if (mx) {
        mx.drawImage(im, 0, 0);
        mx.globalCompositeOperation = "destination-in";
        const g = mx.createRadialGradient(OX, OY, 340, OX, OY, 620);
        g.addColorStop(0, "#000");
        g.addColorStop(1, "rgba(0,0,0,0)");
        mx.fillStyle = g;
        mx.fillRect(0, 0, CW, CH);
      }
      IMG = m;

      const r = rng(2007);
      let tries = 0;
      while (P.length < V.n && tries < 900000) {
        tries++;
        const X = Math.floor(r() * CW);
        const Y = Math.floor(r() * CH);
        const i = (Y * CW + X) * 4;
        const R = d[i];
        const G = d[i + 1];
        const Bl = d[i + 2];
        const L = Math.max(R, G, Bl) / 255;
        if (L < 0.16 || r() > Math.pow(L, V.gamma)) continue;
        const k = 1.12;
        const col: [number, number, number] = [
          Math.min(255, R * k) | 0,
          Math.min(255, G * k) | 0,
          Math.min(255, Bl * k) | 0,
        ];
        const hx = X - OX;
        const hy = Y - OY;
        const rh = Math.hypot(hx, hy);
        const ah = Math.atan2(hy, hx);
        P.push({
          hx,
          hy,
          rh,
          ah,
          col,
          rad: 0.55 + 1.35 * L,
          R0: 700 + r() * 900,
          spin: 2 + r() * 2.6,
          dl: r() * 900 * (rh / 520) + r() * 250,
          pg: P.length % 4,
          bang: r() * 6.283,
          bd: 300 + r() * 800,
          bdl: r() * 200,
        });
      }
      if (P.length === 0) {
        initProceduralFallbackParticles();
        return;
      }
      if (useGL) uploadGL();
      ready = true;
      drawFrame(timelineRef.current.t, 0);
    };
    im.src = V.src;

    // 6. WebAudio 合成音效（与原版 CUES 完全一致，默认静音，可点击右上角开启）
    const getAudioCtx = () => {
      if (!actxRef.current) {
        const Ctor = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
        if (!Ctor) return null;
        actxRef.current = new Ctor();
      }
      return actxRef.current;
    };
    const tone = (
      f: number,
      d: number,
      { type = "sine" as OscillatorType, g = 0.05, slide = null as number | null, at = 0 } = {}
    ) => {
      const a = getAudioCtx();
      if (!a) return;
      const o = a.createOscillator();
      const v = a.createGain();
      const t0 = a.currentTime + at;
      o.type = type;
      o.frequency.setValueAtTime(f, t0);
      if (slide) o.frequency.exponentialRampToValueAtTime(slide, t0 + d);
      v.gain.setValueAtTime(0, t0);
      v.gain.linearRampToValueAtTime(g, t0 + 0.01);
      v.gain.exponentialRampToValueAtTime(0.0001, t0 + d);
      o.connect(v).connect(a.destination);
      o.start(t0);
      o.stop(t0 + d + 0.02);
    };
    const noise = (
      d: number,
      { g = 0.04, f = 1500, q = 0.8, type = "bandpass" as BiquadFilterType, at = 0 } = {}
    ) => {
      const a = getAudioCtx();
      if (!a) return;
      const n = Math.floor(a.sampleRate * d);
      const b = a.createBuffer(1, n, a.sampleRate);
      const c = b.getChannelData(0);
      for (let i = 0; i < n; i++) c[i] = (Math.random() * 2 - 1) * (1 - i / n);
      const s = a.createBufferSource();
      const fl = a.createBiquadFilter();
      const v = a.createGain();
      const t0 = a.currentTime + at;
      s.buffer = b;
      fl.type = type;
      fl.frequency.value = f;
      fl.Q.value = q;
      v.gain.value = g;
      s.connect(fl).connect(v).connect(a.destination);
      s.start(t0);
    };
    const CUES: Array<[number, () => void]> = [
      [
        250,
        () => {
          noise(2.4, { g: 0.02, f: 4000, q: 0.3, type: "highpass" });
          tone(220, 2.4, { g: 0.025, slide: 440 });
        },
      ],
      [2700, () => [784, 988, 1175, 1568].forEach((f, i) => tone(f, 1.2, { g: 0.03, at: i * 0.07 }))],
      [2950, () => tone(2093, 0.4, { g: 0.025 })],
      [4200, () => tone(1760, 0.4, { g: 0.02 })],
      [5800, () => noise(1.2, { g: 0.02, f: 5000, q: 0.4, type: "highpass" })],
      [6500, () => [523, 659, 784, 1047, 1319].forEach((f, i) => tone(f, 1.3, { g: 0.028, at: i * 0.11 }))],
      [9600, () => noise(0.05, { g: 0.05, f: 1300, q: 1.5 })],
      [9950, () => tone(300, 1, { g: 0.02, slide: 900 })],
      [10390, () => tone(1175, 0.12, { g: 0.03 })],
      [10560, () => tone(1319, 0.12, { g: 0.03 })],
      [
        10620,
        () => {
          tone(880, 0.25, { g: 0.045 });
          tone(1319, 0.5, { g: 0.045, at: 0.12 });
          tone(1760, 0.6, { g: 0.03, at: 0.24 });
        },
      ],
      [
        BURST_B,
        () => {
          noise(1, { g: 0.04, f: 3000, q: 0.3, type: "highpass" });
          [523, 784, 1047, 1568].forEach((f, i) => tone(f, 1.4, { g: 0.03, at: 0.3 + i * 0.08 }));
        },
      ],
    ];
    for (let i = 0; i < 16; i++) CUES.push([8350 + i * 40, () => noise(0.025, { g: 0.025, f: 3800, q: 2 })]);
    for (let i = 0; i < PASS_LEN; i++) CUES.push([8940 + i * 38, () => noise(0.025, { g: 0.025, f: 3400, q: 2 })]);
    LOADS.forEach(([, , e], i) => CUES.push([e, () => tone(900 + i * 90, 0.08, { g: 0.02 })]));
    CUES.sort((a, b) => a[0] - b[0]);

    const fireCues = (a: number, b: number) => {
      if (!soundOnRef.current || b <= a || b - a > 400) return;
      for (const [c, fn] of CUES) {
        if (c > a && c <= b) fn();
      }
    };

    // 7. 绘制辅助函数
    const headT = (tNow: number, ambientNow: number) => {
      let x = 640;
      let y = 352;
      let s = 0.52;
      s = lerp(s, 0.56, E.io(seg(tNow, 3200, 5200)));
      const a = E.io(seg(tNow, 5200, 6000));
      y = lerp(y, 216, a);
      s = lerp(s, 0.34, a);
      const b = E.io(seg(tNow, 7600, 8150));
      y = lerp(y, 142, b);
      s = lerp(s, 0.185, b);
      const e = E.out(seg(tNow, BURST_B + 350, BURST_B + 900));
      y = lerp(y, 330, e);
      s = lerp(s, 0.42, e);
      const breathClock = tNow + ambientNow;
      return {
        x,
        y: y + Math.sin(breathClock / 900) * 2,
        s: s * (1 + Math.sin(breathClock / 700) * 0.006),
      };
    };

    const L2S = (H: { x: number; y: number; s: number }, px: number, py: number): [number, number] => [
      H.x + px * H.s,
      H.y + py * H.s,
    ];

    const drawStar = (c: CanvasRenderingContext2D, x: number, y: number, r: number, a: number) => {
      if (a <= 0) return;
      c.save();
      c.globalAlpha = a;
      c.translate(x, y);
      const g = c.createRadialGradient(0, 0, 0, 0, 0, r);
      g.addColorStop(0, "rgba(255,255,240,1)");
      g.addColorStop(0.25, "rgba(220,255,200,.5)");
      g.addColorStop(1, "rgba(200,255,180,0)");
      c.fillStyle = g;
      c.beginPath();
      c.arc(0, 0, r, 0, 6.283);
      c.fill();
      c.fillStyle = "rgba(255,255,235,.9)";
      for (const rot of [0, Math.PI / 2]) {
        c.save();
        c.rotate(rot + 0.2);
        c.beginPath();
        c.ellipse(0, 0, r * 1.6, 1.3, 0, 0, 6.283);
        c.fill();
        c.restore();
      }
      c.restore();
    };

    const renderCanvases = (tNow: number, holdClock: number) => {
      const ambientT = tNow + holdClock;
      ctx.globalCompositeOperation = "source-over";
      ctx.globalAlpha = 1;
      // 底色交给整屏背景（铺满任意屏幕比例，不再出现上下/左右的暗边）
      ctx.clearRect(0, 0, 1280, 720);

      ctx.globalCompositeOperation = "lighter";
      ctx.fillStyle = "#ffc47a";
      for (const m of DUST) {
        const y = (((m.y - (ambientT / 1000) * m.v) % 740) + 740) % 740 - 10;
        const x = m.x + Math.sin(ambientT / 2000 + m.ph) * 14;
        ctx.globalAlpha = m.a * (0.5 + 0.5 * Math.sin(ambientT / 600 + m.ph)) * (tNow < BURST_B + 350 ? 1 : 0.4);
        ctx.fillRect(x - m.s / 2, y - m.s / 2, m.s, m.s);
      }
      ctx.globalCompositeOperation = "source-over";
      ctx.globalAlpha = 1;
      fx.clearRect(0, 0, 1280, 720);

      if (!ready) {
        if (useGL && gl) gl.clear(gl.COLOR_BUFFER_BIT);
        return;
      }

      const H = headT(tNow, holdClock);
      const reK = E.io(seg(tNow, BURST_B + 450, BURST_B + 950));

      // 原图柔和浮现
      const imgA =
        E.io(seg(tNow, 2300, 3100)) * (1 - seg(tNow, BURST_B, BURST_B + 150)) +
        E.out(seg(tNow, BURST_B + 800, BURST_B + 1000));
      if (imgA > 0 && IMG) {
        ctx.globalAlpha = imgA * 0.92;
        ctx.drawImage(IMG, H.x - OX * H.s, H.y - OY * H.s, CW * H.s, CH * H.s);
        ctx.globalAlpha = 1;
      }

      // 绿瞳荧光呼吸
      const ign = seg(tNow, 2700, 2900);
      const flare = bell(tNow, 2700, 3400);
      if (ign > 0 && tNow < BURST_B + 100) {
        ctx.globalCompositeOperation = "lighter";
        for (const [ex, ey] of V.eyes) {
          const [sx, sy] = L2S(H, ex - OX, ey - OY);
          const R = ((64 + flare * 50) * H.s) / 0.52;
          const g = ctx.createRadialGradient(sx, sy, 0, sx, sy, R);
          const a =
            (0.08 + flare * 0.32 + Math.sin(ambientT / 500) * 0.025) * ign * (1 - seg(tNow, BURST_B, BURST_B + 100));
          g.addColorStop(0, `rgba(130,240,110,${a.toFixed(3)})`);
          g.addColorStop(1, "rgba(130,240,110,0)");
          ctx.fillStyle = g;
          ctx.fillRect(sx - R, sy - R, R * 2, R * 2);
        }
        ctx.globalCompositeOperation = "source-over";
      }

      // 11,500 颗星尘光点
      const alphaFor = [0, 1, 2, 3].map((pg) => {
        const tw = 0.55 + 0.45 * Math.sin(ambientT / 260 + pg * 1.7);
        let a = tNow < 3100 ? 1 - (1 - V.overlay) * seg(tNow, 2300, 3100) : V.overlay * (0.45 + 0.55 * tw * tw);
        if (tNow >= BURST_B) a = lerp(0.9, 0.55, reK);
        return a;
      });
      const sz = Math.max(0.55, H.s / 0.52);
      const hide = tNow > BURST_B + 1000;
      const shaderT = holdClock > 0 && tNow >= 3100 && tNow < BURST_B ? 3500 + ((tNow + holdClock) % 9000) : tNow;

      if (useGL && gl) {
        gl.clear(gl.COLOR_BUFFER_BIT);
        if (!hide) {
          gl.uniform1f(U.uT, shaderT);
          gl.uniform1f(U.uSz, sz);
          gl.uniform1f(U.uReK, reK);
          gl.uniform1f(U.uB, BURST_B);
          gl.uniform3f(U.uH, H.x, H.y, H.s);
          gl.uniform4f(U.uA, alphaFor[0], alphaFor[1], alphaFor[2], alphaFor[3]);
          gl.drawArrays(gl.POINTS, 0, glN);
        }
      } else if (!hide) {
        cpuDots(tNow, H, sz, alphaFor, reK);
      }

      // 眼瞳十字星芒、耳尖飘尘与字标汇聚粒子
      if (tNow > 2900 && tNow < BURST_B) {
        V.hi.forEach(([hx, hy], i) => {
          const [sx, sy] = L2S(H, hx - OX, hy - OY);
          const holdGlint = holdClock > 0 ? bell((holdClock + i * 120) % 3600, 400, 1050) * 0.72 : 0;
          const a =
            Math.max(
              bell(tNow, 2950 + i * 80, 3500 + i * 80),
              bell(tNow, 4200 + i * 90, 4700 + i * 90),
              bell(tNow, 6600 + i * 90, 7100 + i * 90) * 0.7,
              bell(tNow, 11000 + i * 90, 11400 + i * 90) * 0.6,
              holdGlint
            ) * 0.85;
          drawStar(fx, sx, sy, (24 * H.s) / 0.52, a);
        });
      }
      if (tNow > 2600 && tNow < BURST_B) {
        const [ex, ey] = L2S(H, V.ear[0] - OX, V.ear[1] - OY);
        fx.fillStyle = "#ffc06a";
        for (const q of TRAIL) {
          const life = (((ambientT - 2600 + q.off) % q.life) + q.life) % q.life / q.life;
          fx.globalAlpha = Math.sin(life * Math.PI) * 0.7 * seg(tNow, 2600, 3200);
          const s = q.s * (1 - life * 0.5);
          fx.fillRect(
            ex + (q.dx * life * H.s) / 0.52 + Math.sin(life * 6 + q.sw) * 6 - s / 2,
            ey + (q.dy * life * H.s) / 0.52 - s / 2,
            s,
            s
          );
        }
      }
      if (txtReady && tNow > 5700 && tNow < 7200) {
        const ta = 1 - seg(tNow, 6750, 7150);
        if (ta > 0) {
          fx.globalAlpha = ta;
          for (const col of ["#ffe7b8", "#ffc878", "#f39a45"]) {
            fx.fillStyle = col;
            fx.beginPath();
            for (const q of TXT) {
              if (q.c !== col) continue;
              const k = E.io(seg(tNow, 5800 + q.dl, 5800 + q.dl + 850));
              if (k <= 0) continue;
              const ang = q.a + (1 - k) * 1.6;
              const rr = (1 - k) * q.R;
              const x = q.x + Math.cos(ang) * rr;
              const y = q.y + Math.sin(ang) * rr * 0.55;
              fx.moveTo(x + q.s, y);
              fx.arc(x, y, q.s, 0, 6.283);
            }
            fx.fill();
          }
        }
      }
      fx.globalAlpha = 1;
    };

    const renderWM = (tNow: number) => {
      const wm = wmRef.current;
      const wmCn = wmCnRef.current;
      const sweep = sweepRef.current;
      const wmEn = wmEnRef.current;
      const hl = hlRef.current;
      const hr = hrRef.current;
      if (!wm || !wmCn || !sweep || !wmEn || !hl || !hr) return;

      const vis = tNow > 6200 && tNow < 7950;
      wm.style.visibility = vis ? "visible" : "hidden";
      if (!vis) return;
      const out = 1 - seg(tNow, 7550, 7900);
      const chars = Array.from(wmCn.querySelectorAll("span"));
      chars.forEach((s, i) => {
        const q = E.out(seg(tNow, 6500 + i * 110, 7000 + i * 110));
        s.style.opacity = (q * out).toFixed(3);
        s.style.transform = `translateY(${((1 - q) * 14).toFixed(1)}px) scale(${(1.08 - 0.08 * q).toFixed(3)})`;
      });
      sweep.style.backgroundPosition = `${lerp(130, -40, E.io(seg(tNow, 7050, 7600))).toFixed(1)}% 0`;
      sweep.style.opacity = String(out);
      const en = E.out(seg(tNow, 6950, 7400));
      wmEn.style.opacity = (en * out).toFixed(3);
      hl.style.transform = hr.style.transform = `scaleX(${en.toFixed(3)})`;
      wm.style.transform = `translateY(${(-(1 - out) * 12).toFixed(1)}px)`;
    };

    const renderCard = (T: number, waitingRealLogin: boolean) => {
      const card = cardRef.current;
      const paw = pawRef.current;
      if (!card || !paw) return;

      if (waitingRealLogin || T < 7700 || T > BURST_B + 150) {
        card.style.opacity = "0";
        card.style.pointerEvents = "none";
        paw.style.opacity = "0";
        return;
      }

      const a = E.out(seg(T, 7700, 8200));
      const out = E.in(seg(T, 13850, 14100));
      card.style.opacity = (a * (1 - out)).toFixed(3);
      card.style.transform = `translateY(${((1 - a) * 44).toFixed(1)}px) scale(${(1 - out * 0.06).toFixed(3)})`;

      const acct = userAccountRef.current;
      const t = T + 800;
      const nu = Math.floor(clamp((t - 9150) / 40, 0, acct.length));
      const np = Math.floor(clamp((t - 9740) / 38, 0, PASS_LEN));
      if (inURef.current) inURef.current.textContent = acct.slice(0, nu);
      if (inPRef.current) inPRef.current.textContent = "●".repeat(np);
      const bl = Math.floor(t / 420) % 2 === 0;
      if (cURef.current) cURef.current.style.opacity = t > 9080 && t < 9700 && (bl || t < 9680) ? "1" : "0";
      if (cPRef.current) cPRef.current.style.opacity = t > 9700 && t < 10200 && (bl || t < 10140) ? "1" : "0";
      if (barURef.current) {
        barURef.current.style.width = `${(E.out(seg(t, 9060, 9260)) * (1 - seg(t, 9680, 9800)) * 100).toFixed(1)}%`;
      }
      if (barPRef.current) {
        barPRef.current.style.width = `${(E.out(seg(t, 9700, 9900)) * (1 - seg(t, 10380, 10480)) * 100).toFixed(1)}%`;
      }
      paw.style.opacity =
        t > 8950 && t < 10650 ? (seg(t, 8950, 9100) * (1 - seg(t, 10500, 10650))).toFixed(3) : "0";

      let px: number;
      let py: number;
      if (t < 9700) {
        const k = E.io(seg(t, 8950, 9150));
        px = lerp(990, 700, k);
        py = lerp(650, 374, k);
      } else if (t < 10220) {
        const k = E.io(seg(t, 9700, 9880));
        px = lerp(700, 712, k);
        py = lerp(374, 448, k);
      } else {
        const k = E.io(seg(t, 10220, 10400));
        px = lerp(712, 676, k);
        py = lerp(448, 538, k);
      }
      const pr = bell(t, 10400, 10520);
      paw.style.transform = `translate(${px.toFixed(1)}px,${py.toFixed(1)}px) scale(${(1 - pr * 0.2).toFixed(3)})`;
      if (btnRef.current) btnRef.current.style.transform = `scale(${(1 - pr * 0.04).toFixed(3)})`;
      const ld = t > 10500;
      if (btnTRef.current) btnTRef.current.style.opacity = ld ? "0" : "1";
      if (spinRef.current) {
        spinRef.current.style.opacity = ld ? "1" : "0";
        spinRef.current.style.transform = `rotate(${(t * 0.6) % 360}deg)`;
      }

      const f1 = E.io(seg(T, 9800, 10050));
      const f2 = E.io(seg(T, 11150, 11400));
      if (vFormRef.current) {
        vFormRef.current.style.opacity = (1 - f1).toFixed(3);
        vFormRef.current.style.transform = `translateY(${(-f1 * 10).toFixed(1)}px)`;
      }
      if (vIdRef.current) {
        vIdRef.current.style.opacity = (f1 * (1 - f2)).toFixed(3);
        vIdRef.current.style.transform = `translateY(${((1 - f1) * 12 - f2 * 10).toFixed(1)}px)`;
      }
      if (vLoadRef.current) {
        vLoadRef.current.style.opacity = f2.toFixed(3);
        vLoadRef.current.style.transform = `translateY(${((1 - f2) * 12).toFixed(1)}px)`;
      }

      // 身份光环扫描与三项绿勾核验
      const r = E.io(seg(T, 9950, 10500));
      const idDone = T >= 10620;
      if (scanArcRef.current) {
        scanArcRef.current.setAttribute("transform", `rotate(${(-90 + T * 0.5) % 360})`);
        scanArcRef.current.style.opacity = T < 10500 ? "1" : "0";
      }
      if (ringRef.current) {
        ringRef.current.setAttribute("stroke-dashoffset", (1 - r).toFixed(3));
        ringRef.current.setAttribute("stroke", T >= 10500 ? "#7fd36a" : "#ffbf66");
      }
      if (checkGRef.current) {
        checkGRef.current.setAttribute("opacity", E.out(seg(T, 10500, 10600)).toFixed(3));
        checkGRef.current.setAttribute(
          "transform",
          `translate(29,29) scale(${E.back(seg(T, 10500, 10700)).toFixed(3)}) translate(-29,-29)`
        );
      }
      [10000, 10170, 10340].forEach((s, i) => {
        const run = T >= s;
        const done = T >= s + 220;
        const ck = ckRefs.current[i];
        const ic = icRefs.current[i];
        if (ck) ck.style.opacity = run ? "1" : "0.35";
        if (ic) {
          ic.className = "hh-sd-ic" + (done ? " done" : run ? " run" : "");
          ic.style.transform = run && !done ? `rotate(${(T * 0.8) % 360}deg)` : "none";
        }
      });
      if (chipRef.current) {
        chipRef.current.textContent = idDone ? "已确认" : "核验中";
        chipRef.current.className = "hh-sd-chip" + (idDone ? " ok" : "");
      }
      if (welcomeRef.current) {
        const w = E.out(seg(T, 10620, 10790));
        welcomeRef.current.style.opacity = w.toFixed(3);
        welcomeRef.current.style.transform = `translateY(${((1 - w) * 6).toFixed(1)}px)`;
      }

      // 五项工作台加载进度条
      let sum = 0;
      LOADS.forEach(([, s, e], i) => {
        const k = seg(T, s, e);
        const q = E.io(k);
        sum += q;
        const lu = luRefs.current[i];
        const le = leRefs.current[i];
        if (lu) lu.style.width = `${(q * 100).toFixed(1)}%`;
        if (le) {
          if (k >= 1) {
            le.textContent = "完成";
            le.className = "ok";
          } else if (k > 0) {
            le.textContent = `${String(Math.round(q * 100)).padStart(2, "0")}%`;
            le.className = "";
          } else {
            le.textContent = "等待";
            le.className = "";
          }
        }
      });
      const p = sum / LOADS.length;
      if (pFillRef.current) pFillRef.current.style.width = `${(p * 100).toFixed(2)}%`;
      if (pNumRef.current) pNumRef.current.textContent = String(Math.round(p * 100));
      if (pEtaRef.current) {
        pEtaRef.current.textContent = p >= 1 ? "全部就绪" : `预计 ${Math.max(1, Math.ceil((13700 - T) / 1000))} 秒`;
      }
    };

    const renderHud = (tNow: number) => {
      if (endTxtRef.current) {
        const e = E.out(seg(tNow, BURST_B + 750, BURST_B + 1000));
        endTxtRef.current.style.opacity = e.toFixed(3);
        endTxtRef.current.style.transform = `translateY(${((1 - e) * 10).toFixed(1)}px)`;
      }
      const hud = Math.min(seg(tNow, 300, 900), 1 - seg(tNow, BURST_B - 100, BURST_B + 100));
      if (markRef.current) markRef.current.style.opacity = hud.toFixed(3);
      if (hudRightRef.current) hudRightRef.current.style.opacity = hud.toFixed(3);
    };

    let shownInteractiveState = false;
    const drawFrame = (tNow: number, holdClock: number) => {
      const waitingRealLogin = !replayModeRef.current && phaseRef.current === "needs-login" && tNow >= 7700;
      if (waitingRealLogin !== shownInteractiveState) {
        shownInteractiveState = waitingRealLogin;
        setInteractiveLogin(waitingRealLogin);
      }
      renderCanvases(tNow, holdClock);
      renderWM(tNow);
      renderCard(tNow, waitingRealLogin);
      renderHud(tNow);
    };

    let last = performance.now();
    const loop = (now: number) => {
      if (disposed) return;
      const dt = Math.min(50, Math.max(0, now - last));
      last = now;

      if (ready) {
        const curPhase = phaseRef.current;
        const isReplay = replayModeRef.current;
        const prevT = timelineRef.current.t;

        if (!isReplay && curPhase === "booting" && prevT >= 7650) {
          // 后端会话仍在握手中：暂驻于品牌展示尾帧，保持星空呼吸不断帧
          timelineRef.current.t = 7650;
          timelineRef.current.holdClock += dt;
        } else if (!isReplay && curPhase === "needs-login" && prevT >= 8200) {
          // 未登录态：花花驻留星空上方，等待真实登录卡片完成认证
          timelineRef.current.t = 8200;
          timelineRef.current.holdClock += dt;
          timelineRef.current.wasWaitingLogin = true;
        } else {
          const nextT = Math.min(TOTAL_D, prevT + dt);
          if (!isReplay && curPhase === "needs-login" && nextT >= 7700) {
            timelineRef.current.wasWaitingLogin = true;
          }
          timelineRef.current.t = nextT;
          fireCues(prevT, nextT);

          if (nextT >= EXIT_FADE_AT && !leavingRef.current) {
            leavingRef.current = true;
            setLeaving(true);
          }
          if (nextT >= TOTAL_D) {
            drawFrame(nextT, timelineRef.current.holdClock);
            leavingRef.current = false;
            setLeaving(false);
            setInteractiveLogin(false);
            closeSplash();
            return;
          }
        }
        drawFrame(timelineRef.current.t, timelineRef.current.holdClock);
      }
      rafId = window.requestAnimationFrame(loop);
    };

    drawFrame(0, 0);
    rafId = window.requestAnimationFrame(loop);

    return () => {
      disposed = true;
      window.cancelAnimationFrame(rafId);
      window.clearTimeout(textTimer);
      window.clearTimeout(imgFallbackTimer);
      ro.disconnect();
      try {
        if (gl) {
          if (glBuf) gl.deleteBuffer(glBuf);
          if (glp) gl.deleteProgram(glp);
        }
      } catch {
        /* ignore */
      }
    };
  }, [active, form, runId, closeSplash]);

  // 组件卸载时关闭音频上下文
  useEffect(() => {
    if (active) return;
    if (actxRef.current) {
      actxRef.current.close().catch(() => {});
      actxRef.current = null;
    }
  }, [active]);

  const toggleSound = (e: React.MouseEvent) => {
    e.stopPropagation();
    const next = !soundOn;
    setSoundOn(next);
    if (next) {
      const Ctor = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (Ctor) {
        if (!actxRef.current) actxRef.current = new Ctor();
        actxRef.current.resume?.().catch(() => {});
      }
    }
  };

  // 开屏动画、登录、验证全程铺满整屏；进入工作台后还原窗口
  const wantImmersive = form === "main" && (active || phase === "booting" || phase === "needs-login");
  useEffect(() => {
    if (form !== "main") return;
    postDesktopShellMessage({ type: "window_immersive", on: wantImmersive });
  }, [form, wantImmersive]);

  if (!active || form !== "main") return null;

  const skipLabel =
    !replayMode && phase === "needs-login"
      ? interactiveLogin
        ? "请先登录进入工作台"
        : "ESC 直达登录"
      : "ESC 跳过";

  return (
    <div
      ref={wrapRef}
      className={clsx("hh-sd-splash", leaving && "hh-sd-splash--leaving")}
      role="dialog"
      aria-label="花花工具箱星点开屏动画"
      data-appearance="dark"
      data-accent="warm"
    >
      <svg width="0" height="0" style={{ position: "absolute" }} aria-hidden="true">
        <defs>
          <g id="hhPawG">
            <circle cx="19" cy="23" r="12" fill="#fff1dc" />
            <ellipse cx="19" cy="25.5" rx="7.5" ry="5.5" fill="#f3a0a0" />
            <circle cx="8" cy="11" r="5.2" fill="#fff1dc" />
            <circle cx="19" cy="6.5" r="5.2" fill="#fff1dc" />
            <circle cx="30" cy="11" r="5.2" fill="#fff1dc" />
            <circle cx="8" cy="11" r="2.8" fill="#f3a0a0" />
            <circle cx="19" cy="6.5" r="2.8" fill="#f3a0a0" />
            <circle cx="30" cy="11" r="2.8" fill="#f3a0a0" />
          </g>
        </defs>
      </svg>

      <div ref={stageRef} className="hh-sd-stage">
        <canvas ref={cvRef} className="hh-sd-layer" width={1280} height={720} />
        <canvas ref={glRef} className="hh-sd-layer hh-sd-layer--add" width={1280} height={720} />
        <canvas ref={fxRef} className="hh-sd-layer hh-sd-layer--add" width={1280} height={720} />

        {/* 03 品牌字标 */}
        <div ref={wmRef} className="hh-sd-wm">
          <div ref={wmCnRef} className="hh-sd-wm-cn">
            <span>花</span>
            <span>花</span>
            <span>工</span>
            <span>具</span>
            <span>箱</span>
            <i ref={sweepRef} className="hh-sd-sweep" aria-hidden="true">
              花花工具箱
            </i>
          </div>
          <div ref={wmEnRef} className="hh-sd-wm-en">
            <i ref={hlRef} className="l" />
            <svg viewBox="-5 -5 10 10" aria-hidden="true">
              <path
                d="M0,-5 L1.2,-1.2 L5,0 L1.2,1.2 L0,5 L-1.2,1.2 L-5,0 L-1.2,-1.2 Z"
                fill="#ffd08a"
              />
            </svg>
            <b>HUAHUA TOOLBOX</b>
            <svg viewBox="-5 -5 10 10" aria-hidden="true">
              <path
                d="M0,-5 L1.2,-1.2 L5,0 L1.2,1.2 L0,5 L-1.2,1.2 L-5,0 L-1.2,-1.2 Z"
                fill="#ffd08a"
              />
            </svg>
            <i ref={hrRef} className="r" />
          </div>
        </div>

        {/* 04 登录 / 05 确认身份 / 06 加载工作台 电影分镜卡 */}
        <div ref={cardRef} className="hh-sd-card">
          <div ref={vFormRef} className="hh-sd-view" style={{ opacity: 1 }}>
            <div className="hh-sd-vtitle">登录花花工具箱</div>
            <div className="hh-sd-vsub">本机已信任 · {resolvedTeamName}</div>
            <div className="hh-sd-field">
              <span>账号</span>
              <div className="hh-sd-input">
                <b ref={inURef} />
                <i ref={cURef} className="hh-sd-caret" />
                <i ref={barURef} className="hh-sd-bar" />
              </div>
            </div>
            <div className="hh-sd-field">
              <span>密码</span>
              <div className="hh-sd-input">
                <b ref={inPRef} className="pw" />
                <i ref={cPRef} className="hh-sd-caret" />
                <i ref={barPRef} className="hh-sd-bar" />
              </div>
            </div>
            <div ref={btnRef} className="hh-sd-btn">
              <span ref={btnTRef}>登录</span>
              <span ref={spinRef} className="hh-sd-spin" />
            </div>
          </div>

          <div ref={vIdRef} className="hh-sd-view">
            <div className="hh-sd-who">
              <div className="hh-sd-av">
                <div className="clip">
                  <img
                    src={resolvedAvatarSrc}
                    alt=""
                    className={clsx(isOwnAvatar && "own")}
                    onError={() => setAvatarFallback(true)}
                  />
                </div>
                <svg viewBox="-44 -44 88 88">
                  <circle r="40" fill="none" stroke="rgba(251,239,224,.12)" strokeWidth="2.5" />
                  <circle
                    ref={scanArcRef}
                    r="40"
                    fill="none"
                    stroke="#ffbf66"
                    strokeWidth="2.5"
                    strokeLinecap="round"
                    pathLength={1}
                    strokeDasharray=".22 .78"
                  />
                  <circle
                    ref={ringRef}
                    r="40"
                    fill="none"
                    stroke="#ffbf66"
                    strokeWidth="2.5"
                    strokeLinecap="round"
                    pathLength={1}
                    strokeDasharray="1 1"
                    strokeDashoffset={1}
                    transform="rotate(-90)"
                  />
                  <g ref={checkGRef} opacity={0}>
                    <circle cx="29" cy="29" r="11" fill="#7fd36a" stroke="#1a0f1a" strokeWidth="2.5" />
                    <path
                      d="M24,29 L28,33 L34,25"
                      fill="none"
                      stroke="#14240f"
                      strokeWidth="2.6"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  </g>
                </svg>
              </div>
              <div className="hh-sd-who-t">
                <b>{resolvedDisplayName}</b>
                <span>{resolvedWhoTeam}</span>
              </div>
              <span ref={chipRef} className="hh-sd-chip">
                核验中
              </span>
            </div>

            <div className="hh-sd-checks">
              <div
                ref={(n) => {
                  ckRefs.current[0] = n;
                }}
                className="hh-sd-ck"
              >
                <span
                  ref={(n) => {
                    icRefs.current[0] = n;
                  }}
                  className="hh-sd-ic"
                />
                <span>账号与密码</span>
                <em>匹配</em>
              </div>
              <div
                ref={(n) => {
                  ckRefs.current[1] = n;
                }}
                className="hh-sd-ck"
              >
                <span
                  ref={(n) => {
                    icRefs.current[1] = n;
                  }}
                  className="hh-sd-ic"
                />
                <span>本机设备</span>
                <em>已信任</em>
              </div>
              <div
                ref={(n) => {
                  ckRefs.current[2] = n;
                }}
                className="hh-sd-ck"
              >
                <span
                  ref={(n) => {
                    icRefs.current[2] = n;
                  }}
                  className="hh-sd-ic"
                />
                <span>团队权限</span>
                <em>{resolvedTeamName} · 编辑者</em>
              </div>
            </div>

            <div ref={welcomeRef} className="hh-sd-welcome">
              <b>身份已确认 · 欢迎回来</b>
              <span>正在为你准备工作台…</span>
            </div>
          </div>

          <div ref={vLoadRef} className="hh-sd-view">
            <div className="hh-sd-vtitle">正在验证并载入工具箱</div>
            <div className="hh-sd-vsub">核对账号权限，逐项载入各项功能，请稍候</div>
            <div className="hh-sd-loads">
              {LOADS.map(([label], i) => (
                <div key={label} className="hh-sd-ld">
                  <span>{label}</span>
                  <em
                    ref={(n) => {
                      leRefs.current[i] = n;
                    }}
                  >
                    等待
                  </em>
                  <i>
                    <u
                      ref={(n) => {
                        luRefs.current[i] = n;
                      }}
                    />
                  </i>
                </div>
              ))}
            </div>
            <div className="hh-sd-total">
              <b>
                <span ref={pNumRef}>0</span>%
              </b>
              <span ref={pEtaRef}>预计 2 秒</span>
            </div>
            <div className="hh-sd-pbar">
              <i ref={pFillRef} />
            </div>
          </div>
        </div>

        <svg ref={pawRef} className="hh-sd-paw" viewBox="0 0 38 38">
          <use href="#hhPawG" />
        </svg>

        <div ref={endTxtRef} className="hh-sd-endtxt">
          <b>已进入工作台</b>
          <span>花花工具箱 · HUAHUA TOOLBOX</span>
        </div>

        <div ref={markRef} className="hh-sd-mark">
          <i />
          <span>HUAHUA TOOLBOX</span>
        </div>

        <div ref={hudRightRef} className="hh-sd-hud-right">
          <button
            type="button"
            className={clsx("hh-sd-pill", soundOn && "on")}
            aria-pressed={soundOn}
            onClick={toggleSound}
          >
            {soundOn ? "♪ 音效：开" : "♪ 音效：关"}
          </button>
          {(!interactiveLogin || replayMode) && (
            <button type="button" className="hh-sd-pill" onClick={handleSkipAction}>
              {skipLabel}
            </button>
          )}
          {hasCustomWindowChrome() && (
            <>
              <button type="button" className="hh-sd-pill hh-sd-pill--icon" onClick={windowMinimize} title="最小化" aria-label="最小化">
                <Minus size={14} strokeWidth={1.8} />
              </button>
              <button type="button" className="hh-sd-pill hh-sd-pill--icon hh-sd-pill--close" onClick={windowClose} title="关闭" aria-label="关闭">
                <X size={14} strokeWidth={1.8} />
              </button>
            </>
          )}
        </div>
      </div>

      {/* 未登录冷启动到达登录镜头时：在星空花花下方升起 1:1 清晰可交互的真实登录/注册卡片 */}
      {interactiveLogin && !replayMode && phase === "needs-login" && (
        <div className="hh-sd-auth-layer">
          <div className="hh-sd-auth-card">
            <div className="hh-sd-auth-head">
              <div className="hh-sd-auth-title">登录花花工具箱</div>
              <div className="hh-sd-auth-sub">微信扫码或账号密码，登录后自动进入工作台</div>
            </div>
            <AuthCard />
          </div>
        </div>
      )}
    </div>
  );
}
