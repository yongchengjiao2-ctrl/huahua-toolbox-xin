import { useCallback, useEffect, useRef, useState } from "react";
import { AudioLines, CheckCircle2, Download, FolderOpen, Loader2, RefreshCw, XCircle, Film } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { isInDesktopShell, pickFile, pickFolder } from "@/core/desktop";
import { Badge, Button, Progress, toast } from "@/ui";
import w from "./DramaRoughCut.module.css";

interface ComponentStatus {
  status?: string;
  activePath?: string;
  defaultMirrorUrl?: string;
  activeTaskId?: string;
}

interface DownloadTask {
  taskId: string;
  component: string;
  downloadedBytes: number;
  totalBytes: number;
  percent: number;
  speedBytesPerSec: number;
  stage: string;
  errorMessage?: string;
}

interface EditingEnv {
  ffmpegAvailable?: boolean;
  ffmpegPath?: string;
  roughcut?: {
    available?: boolean;
    rootDir?: string;
    funasrReady?: boolean;
    whisperReady?: boolean;
    overseasReady?: boolean;
  };
}

export interface RoughCutEnvState {
  loaded: boolean;
  ffmpegReady: boolean;
  zhReady: boolean;
  enReady: boolean;
}

const ACTIVE = new Set(["queued", "downloading", "verifying_sha256", "extracting"]);
const STAGE_TEXT: Record<string, string> = {
  queued: "排队中",
  downloading: "下载中",
  verifying_sha256: "校验文件",
  extracting: "解压安装",
  ready: "安装完成",
  failed: "失败",
  cancelled: "已取消",
};
const COMP_FFMPEG = "ffmpeg";
const COMP_ASR = "drama-roughcut";

function mb(n: number) {
  return n > 0 ? `${(n / 1048576).toFixed(n > 104857600 ? 0 : 1)} MB` : "—";
}
function host(url?: string) {
  try {
    return url ? new URL(url).host : "";
  } catch {
    return "";
  }
}

/** 粗剪运行环境：FFmpeg + 本地语音识别模型。检测、一键下载（带进度）或关联本机已有目录。 */
export function RoughCutEnvCard({
  bilingual,
  onState,
  title = "运行环境",
  downloadAll = false,
}: {
  bilingual: boolean;
  onState?: (s: RoughCutEnvState) => void;
  title?: string;
  /** 标题栏显示「全部下载」：一次下载所有缺失且有下载地址的必备组件 */
  downloadAll?: boolean;
}) {
  const [env, setEnv] = useState<EditingEnv | null>(null);
  const [comps, setComps] = useState<Record<string, ComponentStatus>>({});
  const [tasks, setTasks] = useState<Record<string, DownloadTask>>({});
  const [busy, setBusy] = useState("");
  const [checking, setChecking] = useState(false);
  const onStateRef = useRef(onState);
  onStateRef.current = onState;

  const load = useCallback(async (rescan = false) => {
    setChecking(true);
    try {
      const statusReq = rescan
        ? api.post<{ status?: { components?: Record<string, ComponentStatus> } }>("/api/v1/runtimes/rescan", {}, { skipLicensePrompt: true })
        : api.get<{ status?: { components?: Record<string, ComponentStatus> } }>("/api/v1/runtimes/status", { skipLicensePrompt: true });
      const [st, ev, tk] = await Promise.all([
        statusReq.catch(() => null),
        api<{ env?: EditingEnv }>("/api/v1/editing/tools/env", { skipAuthPrompt: true, skipLicensePrompt: true }).catch(() => null),
        api.get<{ tasks?: DownloadTask[] }>("/api/v1/runtimes/tasks", { skipLicensePrompt: true }).catch(() => null),
      ]);
      if (st?.status?.components) setComps(st.status.components);
      setEnv(ev?.env || {});
      const map: Record<string, DownloadTask> = {};
      for (const t of tk?.tasks || []) if ((t.component === COMP_FFMPEG || t.component === COMP_ASR) && ACTIVE.has(t.stage) && !map[t.component]) map[t.component] = t;
      setTasks(map);
    } finally {
      setChecking(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const ffmpegReady = !!env?.ffmpegAvailable;
  const rc = env?.roughcut || {};
  const zhReady = !!(rc.available && rc.funasrReady);
  const enReady = !!(rc.available && rc.whisperReady && rc.overseasReady);

  useEffect(() => {
    onStateRef.current?.({ loaded: env !== null, ffmpegReady, zhReady, enReady });
  }, [env, ffmpegReady, zhReady, enReady]);

  // 有下载任务时每秒刷新进度，结束后重新扫描
  const activeIds = Object.values(tasks).map((t) => t.taskId).join(",");
  useEffect(() => {
    if (!activeIds) return;
    let stopped = false;
    const timer = window.setInterval(async () => {
      const res = await api.get<{ tasks?: DownloadTask[] }>("/api/v1/runtimes/tasks", { skipLicensePrompt: true, skipAuthPrompt: true }).catch(() => null);
      if (stopped || !res) return;
      const next: Record<string, DownloadTask> = {};
      let finished: DownloadTask[] = [];
      for (const id of activeIds.split(",")) {
        const t = (res.tasks || []).find((x) => x.taskId === id);
        if (!t) continue;
        if (ACTIVE.has(t.stage)) next[t.component] = t;
        else finished.push(t);
      }
      setTasks(next);
      if (finished.length) {
        for (const t of finished) {
          const name = t.component === COMP_FFMPEG ? "FFmpeg" : "语音识别模型";
          if (t.stage === "ready") toast.success(`${name} 已安装`);
          else if (t.stage === "failed") toast.error(t.errorMessage || `${name} 下载失败`);
        }
        finished = [];
        void load(true);
      }
    }, 1000);
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  }, [activeIds, load]);

  const download = async (component: string) => {
    const mirrorUrl = comps[component]?.defaultMirrorUrl || "";
    if (!mirrorUrl) return;
    setBusy(component + ":dl");
    try {
      const res = await api.post<{ task?: DownloadTask }>("/api/v1/runtimes/download", { component, mirrorUrl }, { skipLicensePrompt: true });
      if (res?.task) setTasks((prev) => ({ ...prev, [component]: res.task! }));
    } catch (e) {
      toast.error(`下载未开始：${errMsg(e)}`);
    } finally {
      setBusy("");
    }
  };

  const missingWithSource = [
    !ffmpegReady && !tasks[COMP_FFMPEG] && comps[COMP_FFMPEG]?.defaultMirrorUrl ? COMP_FFMPEG : "",
    !(zhReady && enReady) && !tasks[COMP_ASR] && comps[COMP_ASR]?.defaultMirrorUrl ? COMP_ASR : "",
  ].filter(Boolean);

  const downloadAllMissing = async () => {
    setBusy("all");
    try {
      const items = missingWithSource.map((component) => ({ component, mirrorUrl: comps[component]?.defaultMirrorUrl }));
      const res = await api.post<{ started?: DownloadTask[]; errors?: Array<{ component: string; error: string }> }>(
        "/api/v1/runtimes/batch-download",
        { items },
        { skipLicensePrompt: true },
      );
      const next: Record<string, DownloadTask> = {};
      for (const t of res?.started || []) next[t.component] = t;
      setTasks((prev) => ({ ...prev, ...next }));
      for (const e of res?.errors || []) toast.error(e.error);
    } catch (e) {
      toast.error(`下载未开始：${errMsg(e)}`);
    } finally {
      setBusy("");
    }
  };

  const cancel = async (component: string) => {
    const t = tasks[component];
    if (!t) return;
    await api.post("/api/v1/runtimes/tasks/cancel", { taskId: t.taskId }, { skipLicensePrompt: true }).catch(() => undefined);
  };

  const link = async (component: string) => {
    const picked =
      component === COMP_FFMPEG
        ? await pickFile({ title: "选择 ffmpeg.exe", filters: [{ name: "ffmpeg.exe", extensions: "exe" }] })
        : await pickFolder({ title: "选择语音识别粗剪包文件夹（含 roughcut.py）" });
    if (!picked?.ok || !picked.path) return;
    setBusy(component + ":link");
    try {
      await api.post("/api/v1/runtimes/link", { component, path: picked.path }, { skipLicensePrompt: true });
      toast.success("已关联");
      await load(true);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy("");
    }
  };

  const inShell = isInDesktopShell();

  const row = (opts: {
    component: string;
    icon: React.ReactNode;
    title: string;
    ready: boolean;
    readyText: string;
    missingText: string;
    extra?: React.ReactNode;
    linkLabel: string;
  }) => {
    const t = tasks[opts.component];
    const mirror = comps[opts.component]?.defaultMirrorUrl || "";
    return (
      <div className={w.envRow} data-ready={opts.ready ? "1" : "0"}>
        <span className={w.envIcon}>{opts.icon}</span>
        <div className={w.envMain}>
          <div className={w.envTitle}>
            <b>{opts.title}</b>
            {env === null ? (
              <Badge>检测中</Badge>
            ) : t ? (
              <Badge tone="warning">{STAGE_TEXT[t.stage] || t.stage}</Badge>
            ) : opts.ready ? (
              <Badge tone="success" icon={<CheckCircle2 size={12} />}>可用</Badge>
            ) : (
              <Badge tone="danger" icon={<XCircle size={12} />}>未安装</Badge>
            )}
          </div>
          {opts.extra}
          {t ? (
            <div className={w.envProgress}>
              <Progress value={t.stage === "downloading" ? t.percent : undefined} indeterminate={t.stage !== "downloading"} />
              <span>
                {t.stage === "downloading"
                  ? `${Math.round(t.percent)}% · ${mb(t.downloadedBytes)} / ${mb(t.totalBytes)} · ${mb(t.speedBytesPerSec)}/s`
                  : STAGE_TEXT[t.stage] || t.stage}
              </span>
            </div>
          ) : (
            <span className={w.envDetail}>{opts.ready ? opts.readyText : opts.missingText}</span>
          )}
        </div>
        <div className={w.envActions}>
          {t ? (
            <Button size="sm" variant="ghost" onClick={() => void cancel(opts.component)}>
              取消
            </Button>
          ) : opts.ready ? null : (
            <>
              {mirror ? (
                <Button size="sm" variant="primary" icon={<Download />} loading={busy === opts.component + ":dl"} onClick={() => void download(opts.component)} title={`下载源：${host(mirror)}`}>
                  一键下载
                </Button>
              ) : (
                <Button size="sm" disabled title="官方安装包还没有上架">
                  暂无官方下载
                </Button>
              )}
              {inShell && (
                <Button size="sm" variant="soft" icon={<FolderOpen />} loading={busy === opts.component + ":link"} onClick={() => void link(opts.component)}>
                  {opts.linkLabel}
                </Button>
              )}
            </>
          )}
        </div>
      </div>
    );
  };

  const ffMirrorHost = host(comps[COMP_FFMPEG]?.defaultMirrorUrl);
  return (
    <div className={w.envCard}>
      <div className={w.envHead}>
        <b>{title}</b>
        <span className="hh-grow" />
        {downloadAll && env !== null && missingWithSource.length > 0 && (
          <Button size="sm" variant="primary" icon={<Download />} loading={busy === "all"} onClick={() => void downloadAllMissing()}>
            全部下载
          </Button>
        )}
        <Button size="sm" variant="ghost" icon={checking ? <Loader2 style={{ animation: "hh-spin .8s linear infinite" }} /> : <RefreshCw />} onClick={() => void load(true)} disabled={checking}>
          重新检测
        </Button>
      </div>
      {row({
        component: COMP_FFMPEG,
        icon: <Film size={16} />,
        title: "FFmpeg",
        ready: ffmpegReady,
        readyText: env?.ffmpegPath || "已就绪",
        missingText: ffMirrorHost ? `必需。下载源：${ffMirrorHost}（约 90 MB）` : "必需",
        linkLabel: "选择 ffmpeg.exe",
      })}
      {row({
        component: COMP_ASR,
        icon: <AudioLines size={16} />,
        title: "语音识别模型",
        ready: bilingual ? zhReady && enReady : zhReady,
        readyText: rc.rootDir || "已就绪",
        missingText: "未安装时改用静音分段对齐，台词时间点精度较低",
        linkLabel: "选择本地模型包",
        extra: env !== null && (
          <div className={w.envModels}>
            <span data-on={zhReady ? "1" : "0"}>中文 FunASR</span>
            <span data-on={enReady ? "1" : "0"} data-muted={bilingual ? "0" : "1"}>
              英文 Whisper{bilingual ? "" : "（双语时需要）"}
            </span>
          </div>
        ),
      })}
    </div>
  );
}
