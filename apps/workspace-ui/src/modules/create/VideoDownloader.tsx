import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ClipboardPaste,
  Download,
  Eraser,
  FolderOpen,
  Globe,
  Loader2,
  LogIn,
  LogOut,
  RotateCcw,
  ScanSearch,
  Scissors,
  Sparkles,
  Trash2,
  XCircle,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, usesDesktopVideoEngine } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openExternalUrl, openInExplorer, openPlatformLogin } from "@/core/desktop";
import { clsx, copyText } from "@/core/format";
import { navigate } from "@/core/router";
import { Input, Page, PathPicker, toast } from "@/ui";
import { useSessionState } from "./shared";
import { parseLinks } from "./videoLinks";
import { failActions, isLoginFail, stopsQueue, type LoginState } from "./videoFailures";
import { TikTokProxy } from "./TikTokProxy";
import s from "./VideoDownloader.module.css";

/* ------------------------------------------------------------------ 平台 */
type PlatformKey =
  | "auto"
  | "douyin"
  | "hongguo"
  | "tiktok"
  | "bilibili"
  | "youtube"
  | "xiaohongshu"
  | "other";

interface PlatformDef {
  key: PlatformKey;
  label: string;
  mark: string;
  color: string;
  home?: string;
  hosts: string[];
}

const PLATFORMS: PlatformDef[] = [
  { key: "auto", label: "智能识别", mark: "AI", color: "linear-gradient(135deg,#ffb020,#ff7b3d)", hosts: [] },
  { key: "douyin", label: "抖音", mark: "抖", color: "#161823", home: "https://www.douyin.com/", hosts: ["douyin.com", "iesdouyin.com"] },
  { key: "hongguo", label: "红果短剧", mark: "红", color: "#e8262d", home: "https://www.hongguoduanju.com/", hosts: ["novelquickapp.com", "hongguoduanju.com"] },
  { key: "tiktok", label: "TikTok", mark: "T", color: "#111111", home: "https://www.tiktok.com/", hosts: ["tiktok.com"] },
  { key: "bilibili", label: "哔哩哔哩", mark: "B", color: "#fb7299", home: "https://www.bilibili.com/", hosts: ["bilibili.com", "b23.tv"] },
  { key: "youtube", label: "YouTube", mark: "▶", color: "#ff0033", home: "https://www.youtube.com/", hosts: ["youtube.com", "youtu.be"] },
  { key: "xiaohongshu", label: "小红书", mark: "书", color: "#ff2442", home: "https://www.xiaohongshu.com/", hosts: ["xiaohongshu.com", "xhslink.com"] },
  { key: "other", label: "其他网站", mark: "…", color: "#8c8071", hosts: [] },
];

const PLATFORM_BY_KEY = Object.fromEntries(PLATFORMS.map((p) => [p.key, p])) as Record<PlatformKey, PlatformDef>;

function detectPlatform(link: string): PlatformKey {
  try {
    const host = new URL(link).hostname.toLowerCase();
    for (const p of PLATFORMS) {
      if (p.hosts.some((h) => host === h || host.endsWith("." + h))) return p.key;
    }
  } catch {
    /* ignore */
  }
  return "other";
}

/* ------------------------------------------------------------------ 剧集 */
interface Episode {
  unavailableReason?: string;
  index: number;
  title: string;
  url: string;
  durationSec?: number;
  direct?: boolean;
  playUrl?: string;
  dramaPage?: string;
  mediaPlatform?: string;
}

/** 需要登录账号才能稳定识别的平台 */
type LoginPlatform = "tiktok" | "douyin" | "bilibili" | "hongguo" | "xiaohongshu";
const LOGIN_PLATFORMS: LoginPlatform[] = ["tiktok", "douyin", "bilibili", "hongguo", "xiaohongshu"];
const isLoginPlatform = (k: string): k is LoginPlatform => (LOGIN_PLATFORMS as string[]).includes(k);
type AccountState = Partial<Record<string, { loggedIn: boolean; state?: LoginState; updatedAt?: string }>>;

type DlStatus = "waiting" | "downloading" | "done" | "failed";
interface DlItem {
  index: number;
  title: string;
  status: DlStatus;
  savedPath?: string;
  error?: string;
  errorCode?: string;
  /** 重试时要用，链接改了也还能重试 */
  ep: Episode;
}

const pad2 = (n: number) => String(n).padStart(2, "0");
const fmtDur = (sec?: number) => {
  if (!sec || sec <= 0) return "";
  const m = Math.floor(sec / 60);
  const ss = Math.round(sec % 60);
  return `${m}:${String(ss).padStart(2, "0")}`;
};
const safeName = (raw: string) => raw.replace(/[<>:"/\\|?*]+/g, "_").trim();

/** 解析「1-10, 15, 20-22」这样的集数范围 */
function parseRange(text: string, max: number): Set<number> {
  const out = new Set<number>();
  for (const part of text.split(/[,，\s]+/)) {
    const m = part.match(/^(\d+)(?:\s*[-~到]\s*(\d+))?$/);
    if (!m) continue;
    const a = Number(m[1]);
    const b = m[2] ? Number(m[2]) : a;
    for (let i = Math.min(a, b); i <= Math.max(a, b) && i <= max; i++) if (i >= 1) out.add(i);
  }
  return out;
}

export default function VideoDownloader(_props: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [platform, setPlatform] = useSessionState<PlatformKey>("vdl:platform", "auto");
  const [linksText, setLinksText] = useState("");
  const [scanError, setScanError] = useState("");
  const [scanning, setScanning] = useState(false);
  const [episodes, setEpisodes] = useState<Episode[]>([]);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [rangeText, setRangeText] = useState("");
  const [scanPlatform, setScanPlatform] = useState<string>("");
  const [dramaName, setDramaName] = useState("");
  const [saveDir, setSaveDir] = useSessionState<string>("vdl:saveDir", "");
  const [audioOnly, setAudioOnly] = useSessionState<boolean>("vdl:audioOnly", false);
  const [items, setItems] = useState<DlItem[]>([]);
  const [downloading, setDownloading] = useState(false);
  const [outDir, setOutDir] = useState("");
  const [previewIdx, setPreviewIdx] = useState<number | null>(null);
  const stopRef = useRef(false);
  const [accounts, setAccounts] = useState<AccountState>({});
  const [loginFor, setLoginFor] = useState<LoginPlatform | null>(null);
  const [loggingIn, setLoggingIn] = useState(false);
  const [cookiesText, setCookiesText] = useState("");
  const [scanCode, setScanCode] = useState("");
  const [scanFailPlat, setScanFailPlat] = useState("");
  const [proxyOpenAt, setProxyOpenAt] = useState(0);
  const loginBox = useRef<HTMLDivElement>(null);
  const busyRef = useRef(false);
  /** 下载途中登录好的平台，等这一轮结束再接着下 */
  const loginDone = useRef<LoginPlatform | null>(null);
  const itemsRef = useRef<DlItem[]>([]);
  itemsRef.current = items;
  const saveOpts = useRef({ dramaName, saveDir, audioOnly });
  saveOpts.current = { dramaName, saveDir, audioOnly };

  const loadAccounts = useCallback(async () => {
    try {
      const res = await api.get<any>("/api/v1/creation/video/accounts");
      setAccounts(res?.accounts || {});
    } catch {
      /* 云端网页版没有本机账号 */
    }
  }, []);
  useEffect(() => {
    void loadAccounts();
  }, [loadAccounts]);

  const links = useMemo(() => parseLinks(linksText), [linksText]);
  const detected = useMemo(() => {
    const keys = Array.from(new Set(links.map(detectPlatform)));
    if (keys.length === 0) return null;
    if (keys.length > 1) return { key: "mixed" as const, label: "多个平台" };
    return { key: keys[0], label: PLATFORM_BY_KEY[keys[0]].label };
  }, [links]);
  const activePlat = PLATFORM_BY_KEY[platform];
  const findSite = platform === "auto" ? (detected && detected.key !== "mixed" ? PLATFORM_BY_KEY[detected.key] : null) : activePlat;

  const choosePlatform = (key: PlatformKey) => {
    setPlatform(key);
  };

  const accountPlat: LoginPlatform | null = isLoginPlatform(platform)
    ? platform
    : detected && isLoginPlatform(detected.key)
      ? detected.key
      : null;

  const isExpired = (plat: string) => accounts[plat]?.state === "expired";

  const saveLogin = async (plat: LoginPlatform, payload: { cookies?: unknown[]; cookiesTxt?: string; visitor?: boolean }) => {
    const res = await api.post<any>("/api/v1/creation/video/accounts", { platform: plat, ...payload });
    setAccounts(res?.accounts || {});
  };

  /** 登录成功：先接着下载刚才因登录失败的分集，没有的话重新扫描 */
  const afterLogin = async (plat: LoginPlatform) => {
    setLoginFor(null);
    toast.success(`${PLATFORM_BY_KEY[plat].label} 已登录`);
    if (busyRef.current) {
      loginDone.current = plat;
      return;
    }
    await resumeBlocked(plat);
  };

  const resumeBlocked = async (plat: LoginPlatform) => {
    const blocked = itemsRef.current.filter((it) => isLoginFail(it.errorCode) && detectPlatform(it.ep.url) === plat);
    if (blocked.length) await runDownload(blocked.map((it) => it.ep));
    else if (links.length && (!episodes.length || scanFailPlat === plat)) await scan();
  };

  /** 客户端里直接弹登录窗口，网页版展开导入框 */
  const relogin = (plat: LoginPlatform) => {
    setLoginFor(plat);
    if (inShell) void loginInApp(plat);
    else window.setTimeout(() => loginBox.current?.scrollIntoView({ block: "center", behavior: "smooth" }), 0);
  };

  const loginInApp = async (plat: LoginPlatform) => {
    setLoggingIn(true);
    try {
      const renew = (code?: string) => code === "login_expired" || code === "drama_access" || code === "drama_media";
      const blocked = (scanFailPlat === plat && renew(scanCode)) || itemsRef.current.some((it) => renew(it.errorCode) && detectPlatform(it.ep.url) === plat);
      const res = await openPlatformLogin(plat, undefined, isExpired(plat) || blocked);
      if (!res) return;
      if (!res.ok) {
        if (plat === "tiktok" && res.reason === "tiktok_network") {
          setProxyOpenAt(Date.now());
          return toast.info("请测试并保存这台电脑的代理设置，再重新打开 TikTok 登录。");
        }
        return toast.warning(res.reason === "unavailable" ? "登录窗口打不开，请重启客户端后再试" : "没有检测到有效登录，请在登录窗口登录成功后再点「完成登录」");
      }
      await saveLogin(plat, { cookies: res.cookies });
      void afterLogin(plat);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoggingIn(false);
    }
  };

  const importCookies = async (plat: LoginPlatform) => {
    if (!cookiesText.trim()) return toast.warning("先粘贴登录信息文件的内容");
    setLoggingIn(true);
    try {
      await saveLogin(plat, { cookiesTxt: cookiesText });
      setCookiesText("");
      void afterLogin(plat);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoggingIn(false);
    }
  };

  const logout = async (plat: LoginPlatform) => {
    try {
      const res = await api<any>(`/api/v1/creation/video/accounts?platform=${plat}`, { method: "DELETE" });
      setAccounts(res?.accounts || {});
      toast.info(`已退出 ${PLATFORM_BY_KEY[plat].label}`);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const editLinks = (text: string) => {
    setLinksText(text);
    setScanError("");
    setScanCode("");
    setEpisodes([]);
    setPicked(new Set());
    setLoginFor(null);
  };

  const pasteClipboard = async () => {
    try {
      const clip = (await navigator.clipboard.readText()).trim();
      if (!clip) return toast.info("剪贴板里没有链接");
      editLinks(linksText.trim() ? `${linksText.trim()}\n${clip}` : clip);
    } catch {
      toast.warning("请在输入框里按 Ctrl+V 粘贴");
    }
  };

  const scan = async () => {
    if (!links.length) return toast.warning("先粘贴视频或剧集链接");
    if (platform !== "auto" && platform !== "other") {
      const wrong = links.find((l) => detectPlatform(l) !== platform);
      if (wrong) {
        const real = PLATFORM_BY_KEY[detectPlatform(wrong)];
        toast.info(`链接是「${real.label}」的，已切换成智能识别`);
        setPlatform("auto");
      }
    }
    setScanError("");
    setScanCode("");
    setScanFailPlat("");
    setLoginFor(null);
    setScanning(true);
    setEpisodes([]);
    setPicked(new Set());
    setItems([]);
    try {
      const res = await api.post<any>("/api/v1/creation/video/scan", { urls: links });
      const eps: Episode[] = Array.isArray(res?.episodes) ? res.episodes : [];
      setEpisodes(eps);
      const mismatch = eps.find(e => e.unavailableReason?.startsWith("分享指向"));
      setPicked(new Set(mismatch ? [] : eps.filter(e => !e.unavailableReason).map(e => e.index)));
      if (mismatch) setScanError(mismatch.unavailableReason || "");
      setScanPlatform(String(res?.platform?.label || ""));
      if (res?.seriesTitle && !dramaName) setDramaName(String(res.seriesTitle));
      const failed = (Array.isArray(res?.links) ? res.links : []).filter((l: any) => l?.error);
      const coded = failed.find((l: any) => l.errorCode);
      setScanCode(String(coded?.errorCode || ""));
      setScanFailPlat(String(coded?.platform?.key || ""));
      if (failed.length) setScanError(failed.map((l: any) => `${l.platform?.label || "链接"} · ${l.error}`).join("；"));
      else if (!eps.length) setScanError("没有找到可下载的视频，请检查分享链接。");
      if (res?.needLogin && isLoginPlatform(String(res.needLogin))) {
        setLoginFor(res.needLogin as LoginPlatform);
      } else if (failed.length) toast.warning(failed[0].error);
      if (eps.length) toast.success(`扫描到 ${eps.length} 集`);
    } catch (e) {
      setScanError(errMsg(e));
    } finally {
      setScanning(false);
    }
  };

  const webPlatform = links.length === 1 ? detectPlatform(links[0]) : null;
  const scanInBrowser = async (plat: LoginPlatform) => {
    setScanning(true);
    setScanError("");
    try {
      const result = await openPlatformLogin(plat, links[0]);
      if (!result?.ok) return;
      if (result.cookies.length) await saveLogin(plat, { cookies: result.cookies, visitor: true });
      setLoginFor(null);
      if (!result.media) {
        toast.info("未发现完整视频直链，正在用网页登录状态重新扫描");
        await scan();
        return;
      }
      setScanPlatform(PLATFORM_BY_KEY[plat].label);
      setEpisodes([{ index: 1, title: "网页当前视频", url: result.media, mediaPlatform: plat, direct: true }]);
      setPicked(new Set([1]));
      setItems([]);
    } catch (err) {
      setScanError(errMsg(err));
    } finally {
      setScanning(false);
    }
  };

  const toggle = (idx: number) =>
    setPicked((prev) => {
      const next = new Set(prev);
      if (next.has(idx)) next.delete(idx);
      else next.add(idx);
      return next;
    });
  const pickAll = () => setPicked(new Set(episodes.filter(e => !e.unavailableReason).map((e) => e.index)));
  const pickNone = () => setPicked(new Set());
  const applyRange = () => {
    const range = parseRange(rangeText, Math.max(...episodes.map((ep) => ep.index)));
    const r = new Set(episodes.filter(ep => !(ep.dramaPage && ep.unavailableReason) && range.has(ep.index)).map(ep => ep.index));
    if (!r.size) return toast.warning("范围写法如：1-10, 15, 20-22");
    setPicked(r);
  };

  const download = async () => {
    const chosen = episodes.filter((e) => picked.has(e.index));
    if (!chosen.length) return toast.warning("先勾选要下载的集数");
    setItems(chosen.map((ep) => ({ index: ep.index, title: ep.title, status: "waiting", ep })));
    await runDownload(chosen);
  };

  /** 逐集下载；重试时只更新这几集，其他结果保留 */
  const runDownload = async (chosen: Episode[]) => {
    if (busyRef.current) return;
    busyRef.current = true;
    const { dramaName, saveDir, audioOnly } = saveOpts.current;
    const wanted = new Set(chosen.map((e) => e.index));
    setItems((prev) => prev.map((it) => (wanted.has(it.index) ? { ...it, status: "waiting", error: undefined, errorCode: undefined } : it)));
    setDownloading(true);
    stopRef.current = false;
    const name = safeName(dramaName);
    /** 登录或代理没弄好时，同平台后面的分集也下不了，不用逐集等到失败 */
    const blocked = new Map<string, { error: string; errorCode: string }>();
    let refresh = false;
    for (let i = 0; i < chosen.length; i++) {
      if (stopRef.current) break;
      const ep = chosen[i];
      const known = blocked.get(detectPlatform(ep.url));
      if (known) {
        setItems((prev) => prev.map((it) => (it.index === ep.index ? { ...it, status: "failed", ...known } : it)));
        continue;
      }
      setItems((prev) => prev.map((it) => (it.index === ep.index ? { ...it, status: "downloading" } : it)));
      try {
        const res = await api.post<any>("/api/v1/creation/video/download", {
          urls: [ep.url],
          titles: [ep.title || ""],
          directs: [Boolean(ep.direct)],
          playUrls: [ep.playUrl || ""],
          dramaPages: [ep.dramaPage || ""],
          mediaPlatforms: [ep.mediaPlatform || ""],
          dramaName: name,
          outputDir: saveDir.trim(),
          startEpisode: ep.index,
          autoNumbering: true,
          audioOnly,
        });
        if (res?.outputDir) setOutDir(String(res.outputDir));
        const r = Array.isArray(res?.items) ? res.items[0] : null;
        const ok = r && r.status === "downloaded";
        const errorCode = String((r && r.errorCode) || "");
        if (isLoginFail(errorCode)) refresh = true;
        if (!ok && stopsQueue(errorCode)) blocked.set(detectPlatform(ep.url), { error: r.error, errorCode });
        setItems((prev) =>
          prev.map((it) =>
            it.index === ep.index
              ? ok
                ? { ...it, status: "done", savedPath: r.savedPath, title: it.title || r.title }
                : { ...it, status: "failed", error: (r && r.error) || "下载失败", errorCode }
              : it,
          ),
        );
        if (ok && previewIdx === null) setPreviewIdx(ep.index);
      } catch (e) {
        setItems((prev) => prev.map((it) => (it.index === ep.index ? { ...it, status: "failed", error: errMsg(e) } : it)));
      }
    }
    busyRef.current = false;
    setDownloading(false);
    if (refresh) void loadAccounts();
    const plat = loginDone.current;
    loginDone.current = null;
    if (plat && !stopRef.current) window.setTimeout(() => void resumeBlocked(plat), 0);
  };

  const retryFailed = () => void runDownload(items.filter((it) => it.status === "failed").map((it) => it.ep));

  /** 失败提示对应的按钮：登录、代理设置、重试 */
  const actionButtons = (code: string | undefined, plat: string, retry: () => void) =>
    failActions(code).map((action) => {
      if (action === "login") {
        if (!isLoginPlatform(plat)) return null;
        return (
          <button key={action} type="button" className={s.mini} disabled={downloading || scanning || loggingIn} onClick={() => relogin(plat)}>
            <LogIn size={12} />
            {code === "login_required" ? "登录" : "重新登录"}
          </button>
        );
      }
      if (action === "proxy") {
        return (
          <button key={action} type="button" className={s.mini} onClick={() => setProxyOpenAt(Date.now())}>
            <Globe size={12} />
            代理设置
          </button>
        );
      }
      return (
        <button key={action} type="button" className={s.mini} disabled={downloading || scanning} onClick={retry}>
          <RotateCcw size={12} />
          重试
        </button>
      );
    });

  const stats = useMemo(() => {
    const done = items.filter((i) => i.status === "done").length;
    const failed = items.filter((i) => i.status === "failed").length;
    return { done, failed, total: items.length };
  }, [items]);

  const preview = items.find((i) => i.index === previewIdx && i.savedPath);
  const previewPath = preview?.savedPath
    ? `/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(preview.savedPath)}&transcode=auto`
    : "";
  const previewSrc = usesDesktopVideoEngine() ? previewPath : authMediaUrl(previewPath);

  const openFolder = async () => {
    const target = preview?.savedPath || outDir || saveDir;
    if (!target) return toast.info("下载完成后可以打开文件夹");
    if (inShell) {
      const res = await openInExplorer(target, Boolean(preview?.savedPath));
      if (!res.ok && res.error) toast.warning(res.error);
    } else {
      await copyText(target);
      toast.info(`已复制路径：${target}`);
    }
  };

  const sendToSubtitle = () => {
    const p = preview?.savedPath || outDir;
    navigate("subtitle-removal", { sub: p ? { inputPath: p, sourceDir: outDir } : undefined });
  };
  const sendToEdit = () => {
    navigate("huahua-edit", { sub: outDir ? { workDir: outDir } : undefined });
  };

  const step = episodes.length ? (items.length ? 4 : 3) : links.length ? 2 : 1;

  return (
    <Page width="flush">
      <div className={s.root}>
        <header className={s.top}>
          <div className={s.brand}>
            <span className={s.brandIcon}>
              <Download size={19} />
            </span>
            <div>
              <h1 className={s.title}>主流视频下载</h1>
              <div className={s.steps}>
                {["选平台", "贴链接", "选集数", "下载"].map((t, i) => (
                  <span key={t} className={clsx(s.stepDot, step >= i + 1 && s.stepOn)}>
                    <b>{i + 1}</b>
                    {t}
                  </span>
                ))}
              </div>
            </div>
          </div>
          {findSite?.home && (
            <button type="button" className={s.siteBtn} onClick={() => openExternalUrl(findSite.home!)}>
              <Globe size={14} />
              去{findSite.label}找剧
            </button>
          )}
        </header>

        {/* 1. 平台 */}
        <section className={s.platRow} aria-label="选择平台">
          {PLATFORMS.map((p) => (
            <button
              key={p.key}
              type="button"
              className={clsx(s.plat, platform === p.key && s.platOn)}
              onClick={() => choosePlatform(p.key)}
            >
              <span className={s.platMark} style={{ background: p.color }}>
                {p.key === "auto" ? <Sparkles size={14} /> : p.mark}
              </span>
              <span className={s.platName}>{p.label}</span>
            </button>
          ))}
        </section>

        <div className={s.body}>
          {/* 2. 链接 + 3. 集数 */}
          <section className={s.card}>
            <div className={s.cardHead}>
              <h2>粘贴链接</h2>
              {detected && (
                <span className={s.detect}>
                  识别为：<b>{detected.label}</b> · {links.length} 条
                </span>
              )}
              <div className={s.headTools}>
                {inShell && webPlatform && webPlatform !== "tiktok" && isLoginPlatform(webPlatform) && (
                  <button type="button" className={s.mini} disabled={scanning || downloading || loggingIn} onClick={() => void scanInBrowser(webPlatform)}>
                    <Globe size={12} /> 网页识别
                  </button>
                )}
                {accountPlat &&
                  (accounts[accountPlat]?.loggedIn ? (
                    <button type="button" className={clsx(s.mini, s.acctOn)} onClick={() => void logout(accountPlat)} title="退出登录">
                      <LogOut size={12} />
                      {PLATFORM_BY_KEY[accountPlat].label} 已登录
                    </button>
                  ) : isExpired(accountPlat) ? (
                    <button type="button" className={clsx(s.mini, s.acctBad)} disabled={loggingIn} onClick={() => relogin(accountPlat)}>
                      <LogIn size={12} />
                      {PLATFORM_BY_KEY[accountPlat].label} 登录已过期，请重新登录
                    </button>
                  ) : (
                    <button type="button" className={s.mini} onClick={() => setLoginFor(accountPlat)}>
                      <LogIn size={12} />
                      登录 {PLATFORM_BY_KEY[accountPlat].label}
                    </button>
                  ))}
                <button type="button" className={s.mini} disabled={scanning || downloading} onClick={() => void pasteClipboard()}>
                  <ClipboardPaste size={12} />
                  粘贴
                </button>
                <button type="button" className={s.mini} disabled={!linksText || scanning || downloading} onClick={() => editLinks("")}>
                  <Trash2 size={12} />
                  清空
                </button>
              </div>
            </div>
            {(platform === "auto" || platform === "tiktok" || loginFor === "tiktok" || links.some(link => detectPlatform(link) === "tiktok")) && <TikTokProxy disabled={scanning || downloading} openAt={proxyOpenAt} />}
            <textarea
              className={s.links}
              disabled={scanning || downloading}
              value={linksText}
              onChange={(e) => editLinks(e.target.value)}
              placeholder={
                platform === "auto"
                  ? "粘贴任意平台的剧集或视频链接，可以一次贴多条"
                  : `粘贴${activePlat.label}的剧集 / 合集 / 视频链接，可以一次贴多条`
              }
            />
            <button type="button" className={s.scanBtn} disabled={scanning || downloading || !links.length} onClick={() => void scan()}>
              {scanning ? <Loader2 size={16} className="hh-spin" /> : <ScanSearch size={16} />}
              {scanning ? "正在扫描剧集…" : "扫描剧集"}
            </button>

            {scanError && (
              <div role="alert" className={s.scanError}>
                {scanError}
                {scanCode && <span className={s.failActions}>{actionButtons(scanCode, scanFailPlat, () => void scan())}</span>}
              </div>
            )}
            {loginFor && (
              <div className={s.login} ref={loginBox}>
                <div className={s.loginHead}>
                  <span className={s.platMark} style={{ background: PLATFORM_BY_KEY[loginFor].color }}>
                    {PLATFORM_BY_KEY[loginFor].mark}
                  </span>
                  <div>
                    <b>{isExpired(loginFor) ? "重新登录" : "登录"} {PLATFORM_BY_KEY[loginFor].label}</b>
                    <p>{isExpired(loginFor) ? "登录已过期，重新登录后会自动继续" : "登录后才能识别和下载整部剧"}，账号只保存在这台电脑上</p>
                  </div>
                  <button type="button" className={s.loginClose} onClick={() => setLoginFor(null)} aria-label="关闭">
                    <XCircle size={16} />
                  </button>
                </div>
                {inShell ? (
                  <button type="button" className={s.loginBtn} disabled={loggingIn} onClick={() => void loginInApp(loginFor)}>
                    {loggingIn ? <Loader2 size={15} className="hh-spin" /> : <LogIn size={15} />}
                    {loggingIn ? "请在弹出的窗口里完成登录…" : `打开 ${PLATFORM_BY_KEY[loginFor].label} 登录窗口`}
                  </button>
                ) : (
                  <>
                    <textarea
                      className={s.cookieBox}
                      value={cookiesText}
                      onChange={(e) => setCookiesText(e.target.value)}
                      placeholder="粘贴浏览器导出的 cookies.txt 内容"
                    />
                    <button type="button" className={s.loginBtn} disabled={loggingIn} onClick={() => void importCookies(loginFor)}>
                      {loggingIn ? <Loader2 size={15} className="hh-spin" /> : <LogIn size={15} />}
                      保存登录
                    </button>
                  </>
                )}
              </div>
            )}

            {episodes.length > 0 && (
              <>
                <div className={s.cardHead} style={{ marginTop: 14 }}>
                  <h2>选择集数</h2>
                  <span className={s.detect}>
                    {scanPlatform && <>{scanPlatform} · </>}共 {episodes.length} 集，已选 <b>{picked.size}</b> 集
                  </span>
                  <div className={s.headTools}>
                    <button type="button" className={s.mini} onClick={pickAll}>
                      {episodes.some(e => e.unavailableReason) ? "全选可用" : "全选"}
                    </button>
                    <button type="button" className={s.mini} onClick={pickNone}>
                      全不选
                    </button>
                  </div>
                </div>
                <div className={s.rangeRow}>
                  <Input
                    size="sm"
                    value={rangeText}
                    onChange={(e) => setRangeText(e.target.value)}
                    onKeyDown={(e) => e.key === "Enter" && applyRange()}
                    placeholder="按范围选，如 1-20, 25, 30-35"
                  />
                  <button type="button" className={s.mini} onClick={applyRange}>
                    按范围选
                  </button>
                </div>
                <div className={s.epGrid}>
                  {episodes.map((ep) => (
                    <button
                      key={ep.index}
                      type="button"
                      className={clsx(s.ep, picked.has(ep.index) && s.epOn)}
                      disabled={Boolean(ep.dramaPage && ep.unavailableReason)}
                      onClick={() => toggle(ep.index)}
                      title={ep.unavailableReason || ep.title || ep.url}
                    >
                      <span className={s.epNo}>第 {pad2(ep.index)} 集</span>
                      <span className={s.epTitle}>{(ep.dramaPage && ep.unavailableReason) || ep.title || "未命名"}</span>
                      {fmtDur(ep.durationSec) && <span className={s.epDur}>{fmtDur(ep.durationSec)}</span>}
                    </button>
                  ))}
                </div>
              </>
            )}
          </section>

          {/* 4. 下载 */}
          <section className={s.card}>
            <div className={s.cardHead}>
              <h2>下载</h2>
              {stats.total > 0 && (
                <span className={s.detect}>
                  完成 <b>{stats.done}</b> / {stats.total}
                  {stats.failed > 0 && <>，失败 {stats.failed}</>}
                </span>
              )}
            </div>
            <div className={s.form}>
              <label className={s.lbl}>剧名（作为文件夹名）</label>
              <Input size="sm" value={dramaName} onChange={(e) => setDramaName(e.target.value)} placeholder="选填" />
              <label className={s.lbl}>保存到</label>
              <PathPicker mode="folder" size="sm" value={saveDir} onChange={setSaveDir} title="选择保存文件夹" placeholder="默认：下载 / HuahuaShortDramas" />
              <div className={s.seg}>
                <button type="button" className={clsx(!audioOnly && s.segOn)} onClick={() => setAudioOnly(false)}>
                  高清视频
                </button>
                <button type="button" className={clsx(audioOnly && s.segOn)} onClick={() => setAudioOnly(true)}>
                  只要音频
                </button>
              </div>
            </div>

            {downloading ? (
              <button type="button" className={clsx(s.dlBtn, s.dlStop)} onClick={() => (stopRef.current = true)}>
                <Loader2 size={16} className="hh-spin" />
                正在下载 {stats.done}/{stats.total}，点击停止
              </button>
            ) : (
              <button type="button" className={s.dlBtn} disabled={!picked.size} onClick={() => void download()}>
                <Download size={16} />
                {picked.size ? `下载选中的 ${picked.size} 集` : "先扫描并勾选集数"}
              </button>
            )}

            {!downloading && stats.failed > 1 && (
              <button type="button" className={clsx(s.mini, s.retryAll)} onClick={retryFailed}>
                <RotateCcw size={12} />
                重试失败的 {stats.failed} 集
              </button>
            )}

            {items.length > 0 && (
              <div className={s.queue}>
                {items.map((it) => (
                  <div key={it.index} className={clsx(s.qItem, previewIdx === it.index && s.qOn)}>
                    <button type="button" className={s.qMain} onClick={() => it.savedPath && setPreviewIdx(it.index)}>
                      <span className={s.qNo}>{pad2(it.index)}</span>
                      <span className={s.qTitle}>
                        {it.title || `第 ${it.index} 集`}
                        {it.status === "failed" && it.error && <span className={s.qReason}>{it.error}</span>}
                      </span>
                      {it.status === "done" && <CheckCircle2 size={15} className={s.qDone} />}
                      {it.status === "failed" && (
                        <span className={s.qFail} title={it.error}>
                          <XCircle size={15} />
                        </span>
                      )}
                      {it.status === "downloading" && <Loader2 size={15} className="hh-spin" />}
                      {it.status === "waiting" && <span className={s.qWait}>等待</span>}
                    </button>
                    {it.status === "failed" && (
                      <div className={s.failActions}>
                        {actionButtons(it.errorCode, detectPlatform(it.ep.url), () => void runDownload([it.ep]))}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {previewSrc && (
              <div className={s.preview}>
                {audioOnly ? <audio src={previewSrc} controls /> : <video src={previewSrc} controls preload="metadata" />}
              </div>
            )}

            {stats.done > 0 && (
              <div className={s.actions}>
                <button type="button" className={s.mini} onClick={() => void openFolder()}>
                  <FolderOpen size={12} />
                  打开文件夹
                </button>
                <button type="button" className={s.mini} onClick={sendToSubtitle}>
                  <Eraser size={12} />
                  去字幕
                </button>
                <button type="button" className={s.mini} onClick={sendToEdit}>
                  <Scissors size={12} />
                  花花剪辑
                </button>
              </div>
            )}
          </section>
        </div>
      </div>
    </Page>
  );
}
