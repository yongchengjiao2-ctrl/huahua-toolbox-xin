import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { CheckCircle2, Download, FolderOpen, Play, Plus, Square, Trash2, XCircle } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, onDesktopMessage, openInExplorer, pickFiles, pickFolder, postDesktopShellMessage } from "@/core/desktop";
import { Button, EmptyState, Page, PageHeader, Progress, Segmented, Select, toast } from "@/ui";
import { useSessionState } from "./shared";
import v from "./vsr.module.css";

/** 去字幕：添加视频 → 框选字幕位置 → 选择模式 → 开始。处理在后台进行，不弹出其他窗口。 */

type Scene = "2d" | "3d";
type Method = "ai" | "erase" | "blur" | "cover";
type Speed = "fast" | "balanced" | "fine";
type AreaMode = "bottom" | "full" | "custom";

interface Area {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

interface VsrProbe {
  available: boolean;
  componentDir: string;
  pythonPath?: string;
}

interface InstallStatus {
  state: "idle" | "resolving" | "downloading" | "extracting" | "done" | "error";
  bytesDone: number;
  bytesTotal: number;
  progress: number;
  message: string;
  dir?: string;
  targetDir?: string;
  defaultDir?: string;
}

interface JobItem {
  input: string;
  output: string;
  state: "queued" | "running" | "done" | "error" | "cancelled";
  progress: number;
  message?: string;
}

interface Job {
  id: string;
  state: "running" | "done" | "error" | "cancelled";
  items: JobItem[];
  message?: string;
}

const VARIANTS = [
  { value: "auto", label: "自动匹配显卡" },
  { value: "nvidia-cuda-12.8", label: "N 卡 · RTX 50 系" },
  { value: "nvidia-cuda-11.8", label: "N 卡 · 其他型号" },
  { value: "directml", label: "A 卡 / 核显" },
  { value: "cpu", label: "仅 CPU" },
];

const BOTTOM_AREA: Area = { x0: 0.04, y0: 0.7, x1: 0.96, y1: 0.97 };
const ACTIVE_INSTALL = new Set(["resolving", "downloading", "extracting"]);
const VIDEO_EXT = ["mp4", "mov", "mkv", "avi", "flv", "wmv", "webm", "m4v", "ts"];

function fmtBytes(n: number): string {
  if (!n || n < 0) return "0 MB";
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`;
  return `${Math.round(n / (1 << 20))} MB`;
}

function baseName(p: string): string {
  return p.split(/[\\/]/).pop() || p;
}

function parentDir(p: string): string {
  const i = Math.max(p.lastIndexOf("\\"), p.lastIndexOf("/"));
  return i > 0 ? p.slice(0, i) : p;
}

const clamp01 = (n: number) => Math.max(0, Math.min(1, n));

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();

  const [scene, setScene] = useSessionState<Scene>("sub:vsrScene", "3d");
  const [method, setMethod] = useSessionState<Method>("sub:methodV2", "ai");
  const [expand, setExpand] = useSessionState<number>("sub:expand", -1);
  const [quality, setQuality] = useSessionState<Speed>("sub:quality", "fine");
  const [speed, setSpeed] = useSessionState<Speed>("sub:vsrSpeed", "balanced");
  const [variant, setVariant] = useSessionState<string>("sub:vsrVariant", "auto");
  const [areaMode, setAreaMode] = useSessionState<AreaMode>("sub:areaMode", "bottom");
  const [customArea, setCustomArea] = useSessionState<Area>("sub:customArea", BOTTOM_AREA);
  const [files, setFiles] = useSessionState<string[]>("sub:files", []);
  const [outputDir, setOutputDir] = useSessionState<string>("sub:outDir", "");

  const [probe, setProbe] = useState<VsrProbe | null>(null);
  const [install, setInstall] = useState<InstallStatus | null>(null);
  const [job, setJob] = useState<Job | null>(null);
  const [starting, setStarting] = useState(false);
  const [previewPath, setPreviewPath] = useState("");
  const [previewErr, setPreviewErr] = useState(false);
  const [installDir, setInstallDir] = useSessionState<string>("sub:vsrInstallDir", "");

  const ready = Boolean(probe?.available && probe?.pythonPath);
  const installing = Boolean(install && ACTIVE_INSTALL.has(install.state));
  const running = job?.state === "running";
  const presetId = `${scene}-${speed}`;
  const defaultExpand = speed === "fine" ? (scene === "2d" ? 20 : 15) : scene === "2d" && speed === "balanced" ? 15 : 10;
  const area: Area | null = areaMode === "full" ? null : areaMode === "bottom" ? BOTTOM_AREA : customArea;

  const refresh = useCallback(async () => {
    try {
      const p = await api.get<VsrProbe>("/api/v1/creation/vsr/probe", { skipAuthPrompt: true });
      setProbe(p);
    } catch {
      setProbe({ available: false, componentDir: "" });
    }
  }, []);

  useEffect(() => {
    if (!inShell) return;
    void refresh();
    api.get<InstallStatus>("/api/v1/creation/vsr/install/status", { skipAuthPrompt: true }).then(setInstall).catch(() => {});
    api.get<{ job: Job | null }>("/api/v1/creation/vsr/job", { skipAuthPrompt: true }).then((r) => setJob(r.job)).catch(() => {});
  }, [inShell, refresh]);

  // 安装进度
  useEffect(() => {
    if (!installing) return;
    const t = window.setInterval(async () => {
      try {
        const st = await api.get<InstallStatus>("/api/v1/creation/vsr/install/status", { skipAuthPrompt: true });
        setInstall(st);
        if (st.state === "done") {
          toast.success("安装完成");
          void refresh();
        } else if (st.state === "error") {
          toast.error(st.message || "安装失败");
        }
      } catch {
        /* keep polling */
      }
    }, 1000);
    return () => window.clearInterval(t);
  }, [installing, refresh]);

  // 处理进度
  useEffect(() => {
    if (!running) return;
    const t = window.setInterval(async () => {
      try {
        const r = await api.get<{ job: Job | null }>("/api/v1/creation/vsr/job", { skipAuthPrompt: true });
        setJob(r.job);
        if (r.job && r.job.state !== "running") {
          const ok = r.job.items.filter((x) => x.state === "done").length;
          if (r.job.state === "done") toast.success(`全部完成：${ok} 个视频`);
          else if (r.job.state === "cancelled") toast.info("已停止");
          else toast.warning(r.job.message || `完成 ${ok} / ${r.job.items.length}`);
        }
      } catch {
        /* keep polling */
      }
    }, 1000);
    return () => window.clearInterval(t);
  }, [running]);

  useEffect(() => {
    if (!previewPath || !files.includes(previewPath)) setPreviewPath(files[0] || "");
  }, [files, previewPath]);

  const addFiles = async () => {
    const res = await pickFiles({ title: "选择要去字幕的视频", filters: [{ name: "视频", extensions: VIDEO_EXT }] });
    if (!res.ok || !res.paths.length) return;
    setFiles((cur) => Array.from(new Set([...cur, ...res.paths])));
    setPreviewPath((cur) => cur || res.paths[0]);
  };

  const chooseOutput = async () => {
    const res = await pickFolder({ title: "选择保存位置" });
    if (res.ok && res.path) setOutputDir(res.path);
  };

  const startInstall = async () => {
    try {
      let dir = installDir;
      if (!dir) {
        // 安装前先让用户选择放在哪个盘 / 哪个文件夹
        const res = await pickFolder({ title: "选择去字幕组件安装到哪里（建议 D 盘等空间充足的盘）" });
        if (!res.ok || !res.path) return;
        dir = res.path;
        setInstallDir(dir);
      }
      setInstall(await api.post<InstallStatus>("/api/v1/creation/vsr/install", { variant, targetDir: dir }));
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const chooseInstallDir = async () => {
    const res = await pickFolder({ title: "选择去字幕组件的安装位置" });
    if (res.ok && res.path) setInstallDir(res.path);
  };

  const cancelInstall = async () => {
    try {
      setInstall(await api.post<InstallStatus>("/api/v1/creation/vsr/install", { cancel: true }));
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const start = async () => {
    if (!files.length) {
      toast.info("先添加视频");
      return;
    }
    if (method !== "ai" && !area) {
      toast.info("请先手动框选字幕区域");
      return;
    }
    setStarting(true);
    try {
      const r = await api.post<{ job: Job }>("/api/v1/creation/vsr/run", {
        inputs: files,
        outputDir,
        method,
        strength: quality === "balanced" ? "standard" : quality,
        presetId: method === "ai" ? presetId : undefined,
        expandPixel: method === "ai" && expand >= 0 ? expand : undefined,
        areas: area ? [area] : [],
      });
      setJob(r.job);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setStarting(false);
    }
  };

  const stop = async () => {
    try {
      const r = await api.post<{ job: Job | null }>("/api/v1/creation/vsr/job?cancel=1", {});
      setJob(r.job);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const linkFolder = () => {
    const requestId = `vsr_pick_${Date.now()}`;
    const unsub = onDesktopMessage("runtime_folder_picked", (msg) => {
      if (msg?.requestId && msg.requestId !== requestId) return;
      unsub();
      if (msg?.ok && msg?.path) void refresh();
      else if (!msg?.cancelled && msg?.error) toast.warning(String(msg.error));
    });
    postDesktopShellMessage({ type: "pick_runtime_folder", action: "pick_runtime_folder", component: "vsr", requestId });
  };

  const itemState = useMemo(() => {
    const m = new Map<string, JobItem>();
    for (const it of job?.items || []) m.set(it.input, it);
    return m;
  }, [job]);

  if (!inShell) {
    return (
      <Page width="full">
        <PageHeader icon={<tool.Icon />} title={tool.name} />
        <EmptyState title="请在花花桌面客户端中使用" icon={<tool.Icon />} />
      </Page>
    );
  }

  if (!ready && method === "ai") {
    const selectedDir = installDir.replace(/[\\/]+$/, "");
    const displayDir = selectedDir
      ? /[\\/]HuahuaComponents$/i.test(selectedDir) ? selectedDir : `${selectedDir}\\HuahuaComponents`
      : install?.defaultDir || "默认位置";
    return (
      <Page width="full" className={v.page}>
        <PageHeader icon={<tool.Icon />} title={tool.name} />
        <div className={v.center}>
          <div className={v.card}>
            <div className={v.cardIcon}>
              <tool.Icon />
            </div>
            <h2 className={v.cardTitle}>{installing ? "正在安装去字幕组件" : probe === null ? "检测中…" : "首次使用需要安装组件"}</h2>
            {installing && install ? (
              <>
                <Progress value={install.progress} indeterminate={install.state === "resolving"} />
                <div className={v.cardSub}>
                  {install.message}
                  {install.bytesTotal > 0 && ` · ${fmtBytes(install.bytesDone)} / ${fmtBytes(install.bytesTotal)}`}
                </div>
                {install.targetDir && (
                  <div className={v.installPath} title={install.targetDir}>
                    安装到：{install.targetDir}
                  </div>
                )}
                <Button size="sm" variant="ghost" icon={<Square size={12} />} onClick={() => void cancelInstall()}>
                  取消
                </Button>
              </>
            ) : probe !== null ? (
              <>
                {install?.state === "error" && <div className={v.err}>{install.message}</div>}
                {probe.available && !probe.pythonPath && <div className={v.err}>现有组件缺少内置 Python，请安装兼容版本</div>}
                <div className={v.installBox}>
                  <div className={v.installLabel}>安装位置</div>
                  <div className={v.installRow}>
                    <span className={v.installPath} title={displayDir}>
                      {displayDir}
                    </span>
                    <Button size="sm" icon={<FolderOpen size={13} />} onClick={() => void chooseInstallDir()}>
                      更换
                    </Button>
                  </div>
                  <div className={v.installHint}>组件和模型有几个 GB，建议选 D 盘等空间充足的盘</div>
                </div>
                <div className={v.row}>
                  <Select value={variant} onChange={(e) => setVariant(e.target.value)} options={VARIANTS} />
                  <Button variant="primary" icon={<Download size={14} />} onClick={() => void startInstall()}>
                    一键安装
                  </Button>
                </div>
                <Button size="sm" variant="link" onClick={linkFolder}>
                  已下载过？选择所在文件夹
                </Button>
                <Button size="sm" variant="ghost" onClick={() => { setAreaMode("custom"); setMethod("erase"); }}>
                  先用无痕擦除（仅需 FFmpeg）
                </Button>
              </>
            ) : null}
          </div>
        </div>
      </Page>
    );
  }

  return (
    <Page width="full" className={v.page}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        actions={
          <Button
            size="sm"
            variant="ghost"
            icon={<FolderOpen size={13} />}
            onClick={() => (probe?.componentDir ? openInExplorer(probe.componentDir) : linkFolder())}
            title={probe?.componentDir ? `组件安装在：${probe.componentDir}` : "选择组件所在文件夹"}
          >
            {probe?.componentDir ? "打开组件位置" : "组件目录"}
          </Button>
        }
      />

      <div className={v.layout}>
        {/* 左：预览与字幕区域 */}
        <section className={v.stageCol}>
          <AreaStage
            src={previewPath && !previewErr ? authMediaUrl(`/api/v1/studio/reviews/local-stream?path=${encodeURIComponent(previewPath)}&transcode=auto`) : ""}
            area={area}
            editable={areaMode === "custom" && !running}
            onChange={(a) => setCustomArea(a)}
            onError={() => setPreviewErr(true)}
            onEmptyClick={() => void addFiles()}
          />
          <div className={v.areaBar}>
            <span className={v.label}>字幕位置</span>
            <Segmented<AreaMode>
              value={areaMode}
              onChange={(m) => {
                setAreaMode(m);
                if (m === "custom" && areaMode !== "custom") setCustomArea(area || BOTTOM_AREA);
              }}
              items={[
                { value: "bottom", label: "底部字幕" },
                { value: "custom", label: "手动框选" },
                ...(method === "ai" ? [{ value: "full" as const, label: "全画面" }] : []),
              ]}
            />
            {areaMode === "custom" && <span className={v.hint}>在画面上拖动框选字幕所在区域</span>}
          </div>
        </section>

        {/* 右：设置与开始 */}
        <aside className={v.side}>
          <div className={v.group}>
            <span className={v.label}>修复方式</span>
            <Select value={method} disabled={running} onChange={(event) => {
              const value = event.target.value;
              setMethod(value as Method);
              if (value !== "ai" && areaMode !== "custom") setAreaMode("custom");
            }} options={[
              { value: "ai", label: "AI 修复" },
              { value: "erase", label: "无痕擦除" },
              { value: "blur", label: "柔化模糊" },
              { value: "cover", label: "压暗遮挡" },
            ]} />
          </div>
          {method === "ai" ? <>
          <div className={v.group}>
            <span className={v.label}>画面类型</span>
            <Segmented<Scene>
              value={scene}
              onChange={setScene}
              items={[
                { value: "3d", label: "真人 / 3D" },
                { value: "2d", label: "2D 动画" },
              ]}
            />
          </div>
          <div className={v.group}>
            <span className={v.label}>效果</span>
            <Segmented<Speed>
              value={speed}
              onChange={setSpeed}
              items={[
                { value: "fast", label: "快速" },
                { value: "balanced", label: "均衡" },
                { value: "fine", label: "精细" },
              ]}
            />
          </div>
          <div className={v.group}>
            <span className={v.label}>字幕边缘扩展</span>
            <Segmented<string> value={String(expand)} onChange={x => setExpand(Number(x))}
              items={[{ value: "-1", label: "自动" }, { value: "5", label: "5" },
                { value: "20", label: "20" }, { value: "28", label: "28" }]} />
            <span className={v.hint}>向外扩展 {expand < 0 ? defaultExpand : expand} 像素。描边有残留可调大，背景变糊可调小。</span>
          </div>
          </> : <>
          <div className={v.group}>
            <span className={v.label}>输出画质</span>
            <Segmented<Speed> value={quality} onChange={setQuality} items={[
              { value: "fast", label: "快速" }, { value: "balanced", label: "均衡" },
              { value: "fine", label: "高画质" },
            ]} />
            <span className={v.hint}>{method === "erase" ? "适合静态或纯色背景。紧贴字幕和描边框选，选区会逐帧填补。" : "全程处理框选区域，建议紧贴字幕框选。"}</span>
          </div>
          </>}
          <div className={v.group}>
            <span className={v.label}>保存到</span>
            <div className={v.outRow}>
              <span className={v.outPath} title={outputDir || "原视频所在文件夹"}>
                {outputDir ? baseName(outputDir) : "原视频旁边"}
              </span>
              <Button size="sm" variant="ghost" onClick={() => void chooseOutput()}>
                更改
              </Button>
              {outputDir && (
                <Button size="sm" variant="ghost" onClick={() => setOutputDir("")}>
                  默认
                </Button>
              )}
            </div>
          </div>
          <div className={v.grow} />
          {running ? (
            <Button variant="danger" block icon={<Square size={14} />} onClick={() => void stop()}>
              停止
            </Button>
          ) : (
            <Button variant="primary" block icon={<Play size={14} />} loading={starting} disabled={!files.length} onClick={() => void start()}>
              开始去字幕{files.length > 1 ? `（${files.length} 个）` : ""}
            </Button>
          )}
        </aside>
      </div>

      {/* 视频列表 */}
      <section className={v.list}>
        <div className={v.listHead}>
          <strong>视频</strong>
          <span className={v.muted}>{files.length} 个</span>
          <div className={v.grow} />
          <Button size="sm" icon={<Plus size={13} />} disabled={running} onClick={() => void addFiles()}>
            添加视频
          </Button>
          {files.length > 0 && !running && (
            <Button size="sm" variant="ghost" icon={<Trash2 size={13} />} onClick={() => setFiles([])}>
              清空
            </Button>
          )}
        </div>
        {files.length === 0 ? (
          <div className={v.listEmpty}>还没有视频，点「添加视频」开始</div>
        ) : (
          <ul className={v.items}>
            {files.map((f) => {
              const st = itemState.get(f);
              return (
                <li
                  key={f}
                  className={v.item + (f === previewPath ? ` ${v.itemActive}` : "")}
                  onClick={() => {
                    setPreviewErr(false);
                    setPreviewPath(f);
                  }}
                >
                  <span className={v.itemName} title={f}>
                    {baseName(f)}
                  </span>
                  <span className={v.itemState}>
                    {!st || st.state === "queued" ? (
                      st ? <span className={v.muted}>等待中</span> : null
                    ) : st.state === "running" ? (
                      <>
                        <Progress value={st.progress} className={v.itemProg} />
                        <span className={v.pct}>{st.progress}%</span>
                      </>
                    ) : st.state === "done" ? (
                      <button
                        type="button"
                        className={v.done}
                        onClick={(e) => {
                          e.stopPropagation();
                          void openInExplorer(st.output, true);
                        }}
                      >
                        <CheckCircle2 size={14} /> 完成 · 打开
                      </button>
                    ) : st.state === "error" ? (
                      <span className={v.fail} title={st.message}>
                        <XCircle size={14} /> 失败
                      </span>
                    ) : (
                      <span className={v.muted}>已停止</span>
                    )}
                  </span>
                  {!running && (
                    <button
                      type="button"
                      className={v.remove}
                      aria-label="移除"
                      onClick={(e) => {
                        e.stopPropagation();
                        setFiles((cur) => cur.filter((x) => x !== f));
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </li>
              );
            })}
          </ul>
        )}
        {job?.state === "running" && job.message && <div className={v.muted}>{job.message}</div>}
        {job?.state === "error" && job.message && <div className={v.err}>{job.message}</div>}
        {job && job.state !== "running" && job.items.some((x) => x.state === "done") && (
          <div className={v.listFoot}>
            <Button
              size="sm"
              variant="ghost"
              icon={<FolderOpen size={13} />}
              onClick={() => {
                const first = job.items.find((x) => x.state === "done");
                if (first) void openInExplorer(parentDir(first.output), false);
              }}
            >
              打开输出文件夹
            </Button>
          </div>
        )}
      </section>
    </Page>
  );
}

/* ---------------------------------------------------------------- 预览 + 字幕框 */

function AreaStage({
  src,
  area,
  editable,
  onChange,
  onError,
  onEmptyClick,
}: {
  src: string;
  area: Area | null;
  editable: boolean;
  onChange: (a: Area) => void;
  onError: () => void;
  onEmptyClick: () => void;
}) {
  const boxRef = useRef<HTMLDivElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [ratio, setRatio] = useState(16 / 9);
  const [dur, setDur] = useState(0);
  const [t, setT] = useState(0);
  const drag = useRef<{ x: number; y: number } | null>(null);

  const pos = (e: ReactPointerEvent) => {
    const r = boxRef.current!.getBoundingClientRect();
    return { x: clamp01((e.clientX - r.left) / r.width), y: clamp01((e.clientY - r.top) / r.height) };
  };

  const onDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!editable || !boxRef.current) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = pos(e);
  };
  const onMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    const p = pos(e);
    const s = drag.current;
    onChange({ x0: Math.min(s.x, p.x), y0: Math.min(s.y, p.y), x1: Math.max(s.x, p.x), y1: Math.max(s.y, p.y) });
  };
  const onUp = () => {
    drag.current = null;
  };

  if (!src) {
    return (
      <button type="button" className={v.stageEmpty} onClick={onEmptyClick}>
        <Plus size={22} />
        <span>添加视频</span>
      </button>
    );
  }

  return (
    <div className={v.stageWrap}>
      <div className={v.stage} style={{ ["--r" as any]: String(ratio) }}>
        <div
          ref={boxRef}
          className={v.stageInner + (editable ? ` ${v.editable}` : "")}
          onPointerDown={onDown}
          onPointerMove={onMove}
          onPointerUp={onUp}
          onPointerCancel={onUp}
        >
          <video
            ref={videoRef}
            key={src}
            src={src}
            muted
            preload="metadata"
            className={v.video}
            onLoadedMetadata={(e) => {
              const el = e.currentTarget;
              if (el.videoWidth && el.videoHeight) setRatio(el.videoWidth / el.videoHeight);
              setDur(el.duration || 0);
              el.currentTime = Math.min(3, (el.duration || 0) / 3);
            }}
            onTimeUpdate={(e) => setT(e.currentTarget.currentTime)}
            onError={onError}
          />
          {area ? (
            <div
              className={v.area}
              style={{
                left: `${area.x0 * 100}%`,
                top: `${area.y0 * 100}%`,
                width: `${(area.x1 - area.x0) * 100}%`,
                height: `${(area.y1 - area.y0) * 100}%`,
              }}
            >
              <span>字幕区域</span>
            </div>
          ) : (
            <div className={v.areaFull}>
              <span>全画面识别</span>
            </div>
          )}
        </div>
      </div>
      {dur > 0 && (
        <input
          className={v.scrub}
          type="range"
          min={0}
          max={dur}
          step={0.04}
          value={t}
          aria-label="预览位置"
          onChange={(e) => {
            const n = Number(e.target.value);
            setT(n);
            if (videoRef.current) videoRef.current.currentTime = n;
          }}
        />
      )}
    </div>
  );
}
