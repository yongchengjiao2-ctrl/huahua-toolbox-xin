import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ClipboardPaste,
  Download,
  Eraser,
  ExternalLink,
  Film,
  FolderOpen,
  Layers,
  ListVideo,
  Loader2,
  Maximize2,
  Play,
  RefreshCw,
  Scissors,
  Sparkles,
  Trash2,
  Video,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  getCachedNativeCapabilities,
  getNativeCapabilities,
  hideEmbeddedOverlays,
  isInDesktopShell,
  measureElementBounds,
  onNativeCapabilities,
  onNativeOverlayState,
  openInExplorer,
  openTiktokDownloader,
  openTiktokDownloaderDock,
  updateOverlayBounds,
  type NativeCapabilities,
  type NativeOverlayState,
} from "@/core/desktop";
import { clsx, copyText, fmtBytes } from "@/core/format";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow, useWindowCtx, useWindows } from "@/core/window";
import { Badge, Input, Page, PathPicker, hasOpenLayer, toast } from "@/ui";
import { useSessionState } from "./shared";
import s from "./TiktokDownloader.module.css";

type StreamQuality = "hd_nowm" | "h264_compat" | "audio_only";

interface EpisodeDownloadItem {
  id: string;
  epNum: string;
  url: string;
  title: string;
  status: "queued" | "downloading" | "done" | "failed";
  savedPath?: string;
  streamUrl?: string;
  resolution?: string;
  sizeBytes?: number;
  durationSec?: number;
  errorMsg?: string;
}

function parseTiktokUrls(raw: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const line of raw.split(/[\r\n]+/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const match = trimmed.match(/https?:\/\/[^\s"'<>]+/i);
    const candidate = (match ? match[0] : trimmed).trim();
    if (!candidate || seen.has(candidate)) continue;
    seen.add(candidate);
    out.push(candidate);
  }
  return out;
}

function padEpisode(num: number): string {
  return String(Math.max(1, num)).padStart(2, "0");
}

function sanitizeFolderName(raw: string): string {
  return raw.replace(/[<>:"/\\|?*]+/g, "_").trim();
}

export default function TiktokDownloader(_props: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActiveWindow = useIsActiveWindow();
  const winCtx = useWindowCtx();
  const winState = useWindows((st) => (winCtx ? st.wins.find((w) => w.id === winCtx.id) || null : null));
  const globalOverlayOpen = useUi(
    (st) =>
      st.login.open ||
      st.license.open ||
      Boolean(st.payOrder) ||
      st.paletteOpen ||
      st.chatDrawerOpen ||
      st.notifyOpen ||
      Boolean(st.sheet)
  );

  // 原生新版下载器（优先 D:\花花工具箱重构\build\tiktok-drama-downloader\dist 最新版）内嵌状态
  const [caps, setCaps] = useState<NativeCapabilities | null>(() => getCachedNativeCapabilities());
  const [overlayState, setOverlayState] = useState<NativeOverlayState | null>(null);
  const [preferNativeExe, setPreferNativeExe] = useSessionState<boolean>("tt_dl:preferNativeExe_v68", true);
  const [poppedOut, setPoppedOut] = useState(false);
  const [layerOpen, setLayerOpen] = useState(false);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const mountedDockRef = useRef(false);
  const lastRectKeyRef = useRef("");

  useEffect(() => {
    if (!inShell) return;
    const check = () => {
      const open = hasOpenLayer();
      setLayerOpen((prev) => (prev === open ? prev : open));
    };
    check();
    const timer = window.setInterval(check, 180);
    return () => window.clearInterval(timer);
  }, [inShell]);

  const refreshCaps = useCallback(async () => {
    if (!inShell) return null;
    const next = await getNativeCapabilities();
    if (next) setCaps(next);
    return next;
  }, [inShell]);

  useEffect(() => {
    if (!inShell) return;
    void refreshCaps();
    const unsubCaps = onNativeCapabilities((next) => setCaps(next));
    const unsubOverlay = onNativeOverlayState((st) => {
      if (st.target === "tiktok_downloader") {
        setOverlayState(st);
        if (st.mode === "window" && st.visible) {
          setPoppedOut(true);
        } else if (st.mode === "dock" && st.visible) {
          setPoppedOut(false);
        }
      }
    });
    return () => {
      unsubCaps();
      unsubOverlay();
      hideEmbeddedOverlays("tiktok_downloader");
    };
  }, [inShell, refreshCaps]);

  const detectedNativeExe = Boolean(
    caps?.tiktokDownloaderDetected || overlayState?.detected || caps?.tiktokDownloaderPath || overlayState?.path
  );
  const activeExePath = overlayState?.path || caps?.tiktokDownloaderPath || "";
  const showNativeStage = inShell && detectedNativeExe && preferNativeExe;
  const winMinimized = winState?.mode === "min";
  const blocked = globalOverlayOpen || layerOpen || !isActiveWindow || winMinimized;
  const shouldDock = showNativeStage && !poppedOut && !blocked;

  useEffect(() => {
    if (!inShell) return;
    const el = stageRef.current;

    if (!shouldDock || !el) {
      if (mountedDockRef.current) {
        hideEmbeddedOverlays("tiktok_downloader");
        mountedDockRef.current = false;
        lastRectKeyRef.current = "";
      }
      return;
    }

    let rafId = 0;
    let debounceTimer: number | null = null;
    let disposed = false;

    const syncBounds = (forceOpen: boolean) => {
      if (disposed || !stageRef.current) return;
      const b = measureElementBounds(stageRef.current);
      if (b.width < 40 || b.height < 40) {
        if (mountedDockRef.current) {
          hideEmbeddedOverlays("tiktok_downloader");
          mountedDockRef.current = false;
          lastRectKeyRef.current = "";
        }
        return;
      }
      const key = `${b.x},${b.y},${b.width},${b.height}`;
      if (!forceOpen && key === lastRectKeyRef.current) return;
      lastRectKeyRef.current = key;
      if (forceOpen || !mountedDockRef.current) {
        openTiktokDownloaderDock("dock", stageRef.current);
        mountedDockRef.current = true;
      } else {
        updateOverlayBounds("tiktok_downloader", stageRef.current);
      }
    };

    const scheduleSync = () => {
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => {
        debounceTimer = null;
        syncBounds(false);
      }, 24);
    };

    const initTimer = window.setTimeout(() => syncBounds(true), 36);
    const ro = new ResizeObserver(() => scheduleSync());
    ro.observe(el);
    if (document.documentElement) ro.observe(document.documentElement);

    window.addEventListener("resize", scheduleSync);
    window.addEventListener("scroll", scheduleSync, true);

    let lastTick = 0;
    const trackLoop = (ts: number) => {
      if (disposed) return;
      if (ts - lastTick >= 48) {
        lastTick = ts;
        syncBounds(false);
      }
      rafId = window.requestAnimationFrame(trackLoop);
    };
    rafId = window.requestAnimationFrame(trackLoop);

    return () => {
      disposed = true;
      window.clearTimeout(initTimer);
      if (debounceTimer !== null) window.clearTimeout(debounceTimer);
      window.cancelAnimationFrame(rafId);
      ro.disconnect();
      window.removeEventListener("resize", scheduleSync);
      window.removeEventListener("scroll", scheduleSync, true);
    };
  }, [inShell, shouldDock]);

  // 左栏输入状态：零预填假链接，保持干净占位提示
  const [urlsText, setUrlsText] = useState("");
  const [dramaName, setDramaName] = useSessionState<string>("tt_dl:dramaName", "");
  const [autoNumbering, setAutoNumbering] = useSessionState<boolean>("tt_dl:autoNum", true);
  const [startEp, setStartEp] = useSessionState<number>("tt_dl:startEp", 1);
  const [quality, setQuality] = useSessionState<StreamQuality>("tt_dl:quality", "hd_nowm");
  const [saveDir, setSaveDir] = useSessionState<string>("tt_dl:saveDir", "");

  // 右栏实时下载队列与预览状态
  const [queue, setQueue] = useState<EpisodeDownloadItem[]>([]);
  const [selectedId, setSelectedId] = useState<string>("");
  const [downloading, setDownloading] = useState(false);
  const [resolvedOutDir, setResolvedOutDir] = useState<string>("");

  const parsedUrls = useMemo(() => parseTiktokUrls(urlsText), [urlsText]);

  const activeItem = useMemo(() => {
    if (!queue.length) return null;
    return queue.find((item) => item.id === selectedId) || queue[0];
  }, [queue, selectedId]);

  const stats = useMemo(() => {
    let done = 0;
    let running = 0;
    let failed = 0;
    for (const q of queue) {
      if (q.status === "done") done += 1;
      else if (q.status === "downloading") running += 1;
      else if (q.status === "failed") failed += 1;
    }
    return { total: queue.length, done, running, failed };
  }, [queue]);

  const namingPreview = useMemo(() => {
    const cleanDrama = sanitizeFolderName(dramaName);
    const ext = quality === "audio_only" ? "mp3" : "mp4";
    const p1 = padEpisode(startEp || 1);
    const p2 = padEpisode((startEp || 1) + 1);
    if (!autoNumbering) {
      return cleanDrama ? `${cleanDrama}/原视频标题.${ext}` : `原视频标题.${ext}`;
    }
    return cleanDrama ? `${cleanDrama}/${p1}_${cleanDrama}.${ext}, ${p2}_...` : `${p1}.${ext}, ${p2}.${ext}, 03...`;
  }, [autoNumbering, dramaName, quality, startEp]);

  const handlePasteClipboard = async () => {
    try {
      const clip = await navigator.clipboard.readText();
      if (!clip.trim()) {
        toast.info("剪贴板中暂无链接内容");
        return;
      }
      setUrlsText((prev) => (prev.trim() ? `${prev.trim()}\n${clip.trim()}` : clip.trim()));
      toast.success("已从剪贴板粘贴链接");
    } catch {
      toast.warning("无法直接读取剪贴板，请在输入框按 Ctrl+V 粘贴");
    }
  };

  // 一键解析并批量下载（POST /api/v1/creation/tiktok/download）
  const handleBatchDownload = async () => {
    if (parsedUrls.length === 0) {
      toast.warning("请先粘贴至少一条短剧或 TikTok 视频链接（每行一条）");
      return;
    }

    const baseEp = Math.max(1, Number(startEp) || 1);
    const cleanDrama = sanitizeFolderName(dramaName);
    const initialQueue: EpisodeDownloadItem[] = parsedUrls.map((u, idx) => {
      const epStr = padEpisode(baseEp + idx);
      return {
        id: `tt_${Date.now()}_${idx}`,
        epNum: epStr,
        url: u,
        title: cleanDrama
          ? autoNumbering
            ? `${epStr}_${cleanDrama}`
            : `${cleanDrama}_${idx + 1}`
          : autoNumbering
            ? `第 ${epStr} 集 · TikTok 选片`
            : `TikTok 选片 #${idx + 1}`,
        status: "downloading",
        resolution: quality === "hd_nowm" ? "1080P 无水印" : quality === "h264_compat" ? "H.264 MP4" : "原声 MP3",
      };
    });

    setQueue(initialQueue);
    setSelectedId(initialQueue[0].id);
    setDownloading(true);

    try {
      const res = await api.post<any>("/api/v1/creation/tiktok/download", {
        urls: parsedUrls,
        rawText: urlsText,
        dramaName: cleanDrama,
        folderName: cleanDrama,
        autoNumber: autoNumbering,
        autoNumbering,
        startEpisode: baseEp,
        watermarkFree: quality !== "audio_only",
        hdStream: quality === "hd_nowm",
        audioOnly: quality === "audio_only",
        quality,
        outputDir: saveDir.trim(),
        saveDir: saveDir.trim(),
      });

      const targetOutDir = String(res?.outputDir || res?.saveDir || res?.folderPath || saveDir || "").trim();
      if (targetOutDir) setResolvedOutDir(targetOutDir);

      const rawItems: any[] =
        (Array.isArray(res?.items) && res.items) ||
        (Array.isArray(res?.episodes) && res.episodes) ||
        (Array.isArray(res?.results) && res.results) ||
        (Array.isArray(res?.files) && res.files) ||
        [];

      const updatedQueue: EpisodeDownloadItem[] = initialQueue.map((item, idx) => {
        const matched =
          rawItems.find((r) => r && (r.url === item.url || r.sourceUrl === item.url)) || rawItems[idx];
        if (!matched) {
          if (res?.ok === false && res?.error) {
            return { ...item, status: "failed", errorMsg: String(res.error) };
          }
          return {
            ...item,
            status: res ? "done" : "failed",
            savedPath: targetOutDir
              ? `${targetOutDir.replace(/[\\/]+$/, "")}/${item.epNum}${cleanDrama ? `_${cleanDrama}` : ""}.${
                  quality === "audio_only" ? "mp3" : "mp4"
                }`
              : item.savedPath,
          };
        }
        const hasErr = Boolean(
          matched.error ||
          matched.status === "failed" ||
          matched.status === "error" ||
          matched.ok === false
        );
        return {
          ...item,
          title: String(matched.title || matched.fileName || matched.name || item.title),
          status: hasErr ? "failed" : "done",
          savedPath: String(matched.savedPath || matched.filePath || matched.outputPath || matched.path || ""),
          streamUrl: String(
            matched.directUrl ||
            matched.streamUrl ||
            matched.videoUrl ||
            matched.mediaUrl ||
            matched.downloadUrl ||
            ""
          ),
          resolution: String(matched.resolution || item.resolution || "无水印 HD"),
          sizeBytes: typeof matched.sizeBytes === "number" ? matched.sizeBytes : matched.fileSize,
          durationSec: typeof matched.durationSec === "number" ? matched.durationSec : matched.duration,
          errorMsg: hasErr ? String(matched.error || "该集链接解析未成功") : undefined,
        };
      });

      setQueue(updatedQueue);
      const okCount = updatedQueue.filter((x) => x.status === "done").length;
      if (okCount > 0) {
        toast.success(`已完成 ${okCount}/${updatedQueue.length} 集无水印选片下载`);
      } else {
        toast.warning("部分链接暂未解析成功，请检查 TikTok 分享链接是否有效后重试");
      }
    } catch (e) {
      const msg = errMsg(e);
      setQueue((prev) =>
        prev.map((item) => ({
          ...item,
          status: "failed",
          errorMsg: msg,
        }))
      );
      toast.warning(`直连解析提示：${msg}`);
    } finally {
      setDownloading(false);
    }
  };

  const effectiveFolder = useMemo(() => {
    if (activeItem?.savedPath) {
      const clean = activeItem.savedPath.replace(/[\\/][^\\/]+$/, "");
      if (clean && clean !== activeItem.savedPath) return clean;
    }
    if (resolvedOutDir) return resolvedOutDir;
    const base = saveDir.trim();
    const cleanDrama = sanitizeFolderName(dramaName);
    if (base && cleanDrama) return `${base.replace(/[\\/]+$/, "")}\\${cleanDrama}`;
    return base;
  }, [activeItem, resolvedOutDir, saveDir, dramaName]);

  const handleOpenSaveFolder = async () => {
    const target = activeItem?.savedPath || effectiveFolder;
    if (!target) {
      toast.warning("请先在左侧选择目标保存目录或完成一集下载");
      return;
    }
    if (inShell) {
      const res = await openInExplorer(target, Boolean(activeItem?.savedPath));
      if (!res.ok && res.error) toast.warning(res.error);
      return;
    }
    await copyText(target);
    toast.info(`已复制保存路径：${target}（桌面客户端支持直接弹出资源管理器）`);
  };

  const handleSendToSubtitleRemoval = async () => {
    const targetPath = activeItem?.savedPath || effectiveFolder;
    if (targetPath) {
      try {
        sessionStorage.setItem("huahua:preselect:lastVideoPath", targetPath);
      } catch {
        /* ignore */
      }
      await copyText(targetPath).catch(() => {});
    }
    navigate("subtitle-removal", {
      sub: targetPath ? { inputPath: targetPath, sourceDir: effectiveFolder } : undefined,
    });
    toast.success(
      targetPath
        ? `已送入「去字幕」并同步选片路径：${targetPath}`
        : "已跳转至「去字幕」工作台"
    );
  };

  const handleSendToHuahuaEdit = () => {
    const targetDir = effectiveFolder || saveDir.trim();
    navigate("huahua-edit", {
      sub: targetDir ? { workDir: targetDir } : undefined,
    });
    toast.success("已送入「花花剪辑」工作台");
  };

  const previewMediaSrc = activeItem?.streamUrl
    ? /^https?:\/\//i.test(activeItem.streamUrl)
      ? activeItem.streamUrl
      : authMediaUrl(activeItem.streamUrl)
    : "";

  return (
    <Page width="flush">
      <div className={s.root}>
        {/* 1. 顶栏：桌面端优先无缝内嵌 D:\花花工具箱重构\build\tiktok-drama-downloader\dist 最新版下载器 */}
        <header className={s.topBar}>
          <div className={s.topIdentity}>
            <div className={s.topIconBox}>
              <Download size={19} />
            </div>
            <div className={s.topTitles}>
              <div className={s.topTitleRow}>
                <h1 className={s.topTitle}>前期选片 · TikTok 短剧无水印下载</h1>
                <span className={s.directBadge}>
                  <Sparkles size={11} />
                  <span>
                    {showNativeStage
                      ? "已原生内嵌最新本地下载器"
                      : "内置花花无水印高清直连批量引擎"}
                  </span>
                </span>
                {showNativeStage && activeExePath && (
                  <span className={s.nativePathChip} title={activeExePath}>
                    {activeExePath}
                  </span>
                )}
              </div>
              {!showNativeStage && (
                <p className={s.topSub}>
                  直接粘贴 TikTok 或海外短剧链接即可批量解析下载无水印高清剧集，自动按 01, 02, 03 归档编号并一键送入剪辑
                </p>
              )}
            </div>
          </div>

          {inShell && (
            <div className={s.topLaunchers}>
              {showNativeStage ? (
                <>
                  {poppedOut ? (
                    <button
                      type="button"
                      className={s.launcherPrimaryBtn}
                      onClick={() => {
                        setPoppedOut(false);
                        mountedDockRef.current = false;
                        lastRectKeyRef.current = "";
                        window.setTimeout(() => {
                          if (stageRef.current) {
                            openTiktokDownloaderDock("dock", stageRef.current);
                            mountedDockRef.current = true;
                          }
                        }, 30);
                      }}
                    >
                      <Layers size={13} />
                      <span>嵌回工作台</span>
                    </button>
                  ) : (
                    <button
                      type="button"
                      className={s.launcherPathBtn}
                      onClick={() => {
                        mountedDockRef.current = false;
                        lastRectKeyRef.current = "";
                        if (stageRef.current) {
                          openTiktokDownloaderDock("dock", stageRef.current);
                          mountedDockRef.current = true;
                        }
                      }}
                      title="重新对齐并刷新内嵌下载器视口"
                    >
                      <RefreshCw size={12} />
                      <span>刷新视口</span>
                    </button>
                  )}
                  <button
                    type="button"
                    className={s.launcherPathBtn}
                    onClick={() => {
                      setPoppedOut(true);
                      mountedDockRef.current = false;
                      openTiktokDownloaderDock("window");
                    }}
                    title="弹出为独立任务栏窗口运行"
                  >
                    <Maximize2 size={12} />
                    <span>独立窗口</span>
                  </button>
                  <button
                    type="button"
                    className={s.launcherPathBtn}
                    onClick={() => {
                      openTiktokDownloader(true);
                      window.setTimeout(() => void refreshCaps(), 1200);
                    }}
                    title="更换或指定新版下载器 exe 位置（如 D:\花花工具箱重构\build\tiktok-drama-downloader\dist）"
                  >
                    <FolderOpen size={12} />
                    <span>更换新版 .exe</span>
                  </button>
                  <button
                    type="button"
                    className={s.launcherPathBtn}
                    onClick={() => {
                      hideEmbeddedOverlays("tiktok_downloader");
                      mountedDockRef.current = false;
                      setPreferNativeExe(false);
                    }}
                  >
                    <span>切换直连面板</span>
                  </button>
                </>
              ) : (
                <>
                  {detectedNativeExe ? (
                    <button
                      type="button"
                      className={s.launcherPrimaryBtn}
                      onClick={() => {
                        setPoppedOut(false);
                        setPreferNativeExe(true);
                      }}
                    >
                      <Layers size={13} />
                      <span>切换新版下载器内嵌视图</span>
                    </button>
                  ) : (
                    <button
                      type="button"
                      className={s.launcherPrimaryBtn}
                      onClick={() => {
                        openTiktokDownloader(true);
                        window.setTimeout(() => {
                          void refreshCaps().then((c) => {
                            if (c?.tiktokDownloaderDetected) {
                              setPoppedOut(false);
                              setPreferNativeExe(true);
                            }
                          });
                        }, 1500);
                      }}
                    >
                      <ExternalLink size={13} />
                      <span>加载本地新版下载器 .exe</span>
                    </button>
                  )}
                </>
              )}
            </div>
          )}
        </header>

        {/* 2A. 桌面端检测到新版 tiktok-drama-downloader 时，直接原生内嵌在同一工作区 */}
        {showNativeStage ? (
          <div className={s.nativeStageCard}>
            <div ref={stageRef} className={s.nativeStageCanvas}>
              <div className={s.nativeStagePlaceholder}>
                <Download size={26} style={{ color: "#D97706" }} />
                <strong>
                  {poppedOut
                    ? "新版 TikTok 短剧下载器正在独立窗口中运行"
                    : "正在挂载新版 TikTok 短剧下载器原生界面…"}
                </strong>
                <span>
                  {activeExePath
                    ? `当前加载版本路径：${activeExePath}`
                    : "自动优先加载 D:\\花花工具箱重构\\build\\tiktok-drama-downloader\\dist 最新构建版本"}
                </span>
              </div>
            </div>
          </div>
        ) : (
          /* 2B. 内置双栏一屏直连下载工作台（Web 模式或无本地 exe 时零依赖可用） */
          <div className={s.bodyGrid}>
            {/* 左栏：批量链接输入与选片归档设置 */}
            <section className={s.panelCard} aria-label="批量选片下载配置">
              <div className={s.panelHeader}>
                <div className={s.panelTitleGroup}>
                  <Video size={15} style={{ color: "#D95D39" }} />
                  <h2 className={s.panelTitle}>批量链接与选片归档设置</h2>
                  <Badge tone={parsedUrls.length > 0 ? "accent" : "neutral"}>
                    已识别 {parsedUrls.length} 条链接
                  </Badge>
                </div>

                <div className={s.panelTools}>
                  <button type="button" className={s.miniBtn} onClick={() => void handlePasteClipboard()}>
                    <ClipboardPaste size={12} />
                    <span>粘贴链接</span>
                  </button>
                  <button
                    type="button"
                    className={s.miniBtn}
                    disabled={!urlsText}
                    onClick={() => setUrlsText("")}
                  >
                    <Trash2 size={12} />
                    <span>清空</span>
                  </button>
                </div>
              </div>

              <div className={s.urlBoxWrap}>
                <textarea
                  className={s.urlTextarea}
                  value={urlsText}
                  onChange={(e) => setUrlsText(e.target.value)}
                  placeholder={
                    "每行粘贴一条 TikTok 视频或短剧单集分享链接（零预填示例，直接粘贴真实选片链接即可）\n例如：https://www.tiktok.com/@channel/video/...\n支持一次性粘贴整部短剧多集链接自动按 01, 02, 03 顺序编号下载"
                  }
                />
              </div>

              <div className={s.formRows}>
                <div className={s.twoCols}>
                  <div className={s.fieldBlock}>
                    <label className={s.fieldLabel}>
                      <span>剧集归档文件夹名</span>
                      <span className={s.fieldHint}>自动建子目录</span>
                    </label>
                    <Input
                      size="sm"
                      value={dramaName}
                      onChange={(e) => setDramaName(e.target.value)}
                      placeholder="输入选片剧名（选填，如：豪门夜归_S01）"
                    />
                  </div>

                  <div className={s.fieldBlock}>
                    <label className={s.fieldLabel}>
                      <span>集数自动编号</span>
                      <span className={s.fieldHint}>01, 02, 03...</span>
                    </label>
                    <div className={s.numberingRow}>
                      <label className={s.numberingCheck}>
                        <input
                          type="checkbox"
                          checked={autoNumbering}
                          onChange={(e) => setAutoNumbering(e.target.checked)}
                        />
                        <span>自动编号</span>
                      </label>
                      <span style={{ fontSize: 11, color: "#8C8071", marginLeft: "auto" }}>起始集</span>
                      <input
                        type="number"
                        min={1}
                        max={999}
                        disabled={!autoNumbering}
                        value={startEp}
                        onChange={(e) => setStartEp(Math.max(1, Number(e.target.value) || 1))}
                        className={s.startEpInput}
                        aria-label="起始集数"
                      />
                    </div>
                  </div>
                </div>

                <div className={s.fieldBlock}>
                  <div className={s.fieldLabel}>
                    <span>无水印高清流偏好</span>
                    <span className={s.fieldHint} title={namingPreview}>
                      命名：{namingPreview}
                    </span>
                  </div>
                  <div className={s.streamPills} role="radiogroup" aria-label="画质流偏好">
                    <button
                      type="button"
                      className={clsx(s.streamPill, quality === "hd_nowm" && s.streamPillActive)}
                      onClick={() => setQuality("hd_nowm")}
                    >
                      <span>✨ 无水印原画 HD</span>
                    </button>
                    <button
                      type="button"
                      className={clsx(s.streamPill, quality === "h264_compat" && s.streamPillActive)}
                      onClick={() => setQuality("h264_compat")}
                    >
                      <span>🎬 剪辑高兼容 MP4</span>
                    </button>
                    <button
                      type="button"
                      className={clsx(s.streamPill, quality === "audio_only" && s.streamPillActive)}
                      onClick={() => setQuality("audio_only")}
                    >
                      <span>🎵 仅提取原声 MP3</span>
                    </button>
                  </div>
                </div>

                <div className={s.fieldBlock}>
                  <label className={s.fieldLabel}>
                    <span>目标保存目录</span>
                  </label>
                  <PathPicker
                    mode="folder"
                    size="sm"
                    value={saveDir}
                    onChange={setSaveDir}
                    title="选择全能短剧选片保存目录"
                    placeholder="选择或粘贴本地选片保存目录，留空默认保存至花花工作区选片库"
                  />
                </div>
              </div>

              <button
                type="button"
                className={s.downloadSubmitBtn}
                disabled={downloading || parsedUrls.length === 0}
                onClick={() => void handleBatchDownload()}
              >
                {downloading ? <Loader2 size={16} className="hh-spin" /> : <Download size={16} />}
                <span>
                  {downloading
                    ? `正在解析并批量下载 (${stats.done}/${stats.total})…`
                    : `一键解析并批量下载${parsedUrls.length > 0 ? ` (${parsedUrls.length} 集)` : ""}`}
                </span>
              </button>
            </section>

            {/* 右栏：实时下载队列 + 视频预览 + 一键流转下游工具 */}
            <section className={s.panelCard} aria-label="下载队列与选片流转">
              <div className={s.panelHeader}>
                <div className={s.panelTitleGroup}>
                  <ListVideo size={15} style={{ color: "#149B6E" }} />
                  <h2 className={s.panelTitle}>剧集下载队列与选片预览</h2>
                  {stats.total > 0 && (
                    <Badge tone={stats.failed > 0 ? "warning" : stats.done === stats.total ? "success" : "accent"}>
                      完成 {stats.done} / {stats.total}
                    </Badge>
                  )}
                </div>

                {queue.length > 0 && (
                  <button
                    type="button"
                    className={s.miniBtn}
                    disabled={downloading}
                    onClick={() => {
                      setQueue([]);
                      setSelectedId("");
                    }}
                  >
                    <Trash2 size={12} />
                    <span>清空队列</span>
                  </button>
                )}
              </div>

              {/* 紧凑选片视频预览 + 一键下游流转动作 */}
              <div className={s.previewStage}>
                <div className={s.videoBox}>
                  {previewMediaSrc ? (
                    <video
                      key={previewMediaSrc}
                      className={s.videoPlayer}
                      src={previewMediaSrc}
                      controls
                      playsInline
                      preload="metadata"
                    />
                  ) : (
                    <div className={s.videoPlaceholder}>
                      <Film size={22} />
                      <span>{activeItem ? `EP ${activeItem.epNum} 选片就绪` : "选片画面预览窗"}</span>
                    </div>
                  )}
                </div>

                <div className={s.previewMetaCol}>
                  <div>
                    <div className={s.previewTitle}>
                      {activeItem ? `${activeItem.epNum} · ${activeItem.title}` : "等待解析下载任务"}
                    </div>
                    <div className={s.previewSub}>
                      {activeItem
                        ? activeItem.errorMsg
                          ? `状态提示：${activeItem.errorMsg}`
                          : activeItem.savedPath
                            ? `保存位置：${activeItem.savedPath}`
                            : activeItem.url
                        : "下载完成后可在此直接预览成片，或一键打开目录、送入去字幕擦除硬字幕、直达花花剪辑二创。"}
                    </div>
                  </div>

                  <div className={s.downstreamBar}>
                    <button
                      type="button"
                      className={s.downstreamBtn}
                      onClick={() => void handleOpenSaveFolder()}
                    >
                      <FolderOpen size={13} />
                      <span>打开保存文件夹</span>
                    </button>

                    <button
                      type="button"
                      className={s.downstreamBtn}
                      onClick={() => void handleSendToSubtitleRemoval()}
                    >
                      <Eraser size={13} />
                      <span>送入去字幕</span>
                    </button>

                    <button
                      type="button"
                      className={clsx(s.downstreamBtn, s.downstreamBtnPrimary)}
                      onClick={handleSendToHuahuaEdit}
                    >
                      <Scissors size={13} />
                      <span>送入花花剪辑</span>
                    </button>
                  </div>
                </div>
              </div>

              {/* 实时剧集下载状态列表 */}
              <div className={s.queueList}>
                {queue.length === 0 ? (
                  <div className={s.queueEmpty}>
                    <Video size={24} style={{ color: "#C98A4B", opacity: 0.8 }} />
                    <strong>下载队列为空</strong>
                    <span>
                      在左侧粘贴短剧或 TikTok 单集 / 合集链接并点击「一键解析并批量下载」，各集无水印下载进度将实时显示在此处
                    </span>
                  </div>
                ) : (
                  queue.map((item) => {
                    const isSel = activeItem?.id === item.id;
                    return (
                      <div
                        key={item.id}
                        className={clsx(s.queueRow, isSel && s.queueRowActive)}
                        onClick={() => setSelectedId(item.id)}
                      >
                        <span className={s.epBadge}>EP {item.epNum}</span>

                        <div className={s.queueMain}>
                          <div className={s.queueTitle}>{item.title}</div>
                          <div className={s.queueUrl} title={item.savedPath || item.url}>
                            {item.errorMsg ? item.errorMsg : item.savedPath || item.url}
                          </div>
                        </div>

                        <div className={s.queueRight}>
                          {item.sizeBytes ? (
                            <span style={{ fontSize: 11, color: "#7C7062" }}>{fmtBytes(item.sizeBytes)}</span>
                          ) : item.resolution ? (
                            <span style={{ fontSize: 11, color: "#7C7062" }}>{item.resolution}</span>
                          ) : null}

                          {item.status === "downloading" ? (
                            <Badge tone="accent">
                              <Loader2 size={11} className="hh-spin" /> 解析中
                            </Badge>
                          ) : item.status === "done" ? (
                            <Badge tone="success">
                              <CheckCircle2 size={11} /> 已完成
                            </Badge>
                          ) : item.status === "failed" ? (
                            <Badge tone="warning">待重试</Badge>
                          ) : (
                            <Badge tone="neutral">排队中</Badge>
                          )}

                          {item.streamUrl && (
                            <button
                              type="button"
                              className={s.miniBtn}
                              title="预览本集画面"
                              onClick={(e) => {
                                e.stopPropagation();
                                setSelectedId(item.id);
                              }}
                            >
                              <Play size={11} />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>
            </section>
          </div>
        )}
      </div>
    </Page>
  );
}
