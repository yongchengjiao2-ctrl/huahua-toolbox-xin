import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Crosshair,
  Film,
  MessageSquarePlus,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
  Wrench,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { useIsActiveWindow } from "@/core/window";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Toolbar,
  prompt,
  toast,
} from "@/ui";
import { fmtLocal } from "./shared";
import ws from "./ws.module.css";
import s from "./ReviewWorkspace.module.css";

interface ReviewAnnotation {
  id: string;
  timestampMs: number;
  frameNumber: number;
  timecode: string;
  category: string;
  content: string;
  authorId: string;
  authorName: string;
  status: "pending_fix" | "fixed" | "approved" | string;
  statusLabel: string;
  revisionNote?: string;
  createdAt?: string;
}

interface ReviewSession {
  id: string;
  dramaTitle: string;
  episodeLabel: string;
  videoPath?: string;
  mediaUrl?: string;
  fps: number;
  annotations?: ReviewAnnotation[];
}

interface SandboxFile {
  name: string;
  displayPath: string;
  streamUrl: string;
  kind: string;
}

type AnnFilter = "all" | "pending_fix" | "fixed" | "approved";

const CATEGORY_OPTIONS = [
  { value: "画面审片", label: "画面审片" },
  { value: "节奏剪辑", label: "节奏剪辑" },
  { value: "字幕文案", label: "字幕文案" },
  { value: "音效配音", label: "音效配音" },
  { value: "特效合成", label: "特效合成" },
];

const STATUS_OPTIONS = [
  { value: "pending_fix", label: "待修改" },
  { value: "fixed", label: "已返修" },
  { value: "approved", label: "核验通过" },
];

function fmtMsClock(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const m = Math.floor(safe / 60000);
  const sec = Math.floor((safe % 60000) / 1000);
  const rem = safe % 1000;
  return `${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}.${String(rem).padStart(3, "0")}`;
}

function statusTone(st: string): "warning" | "info" | "success" {
  if (st === "approved") return "success";
  if (st === "fixed") return "info";
  return "warning";
}

function markerColor(st: string): string {
  if (st === "approved") return "var(--success)";
  if (st === "fixed") return "var(--info)";
  return "var(--warning)";
}

export default function ReviewWorkspace({ tool }: ToolPageProps) {
  const activeWin = useIsActiveWindow();
  const videoRef = useRef<HTMLVideoElement | null>(null);

  const [activeId, setActiveId] = useState("");
  const [annFilter, setAnnFilter] = useState<AnnFilter>("all");
  const [selectedAnnId, setSelectedAnnId] = useState("");
  const [currentMs, setCurrentMs] = useState(0);
  const [durationMs, setDurationMs] = useState(0);
  const [playing, setPlaying] = useState(false);

  // 打点表单
  const [inputMs, setInputMs] = useState("1500");
  const [category, setCategory] = useState("画面审片");
  const [content, setContent] = useState("");
  const [addingAnn, setAddingAnn] = useState(false);
  const [seeding, setSeeding] = useState(false);

  // 新建审片单弹窗
  const [createOpen, setCreateOpen] = useState(false);
  const [newDrama, setNewDrama] = useState("");
  const [newEp, setNewEp] = useState("第02集");
  const [newVideo, setNewVideo] = useState("");
  const [newFps, setNewFps] = useState("30");
  const [creating, setCreating] = useState(false);

  const req = useAsync(async () => {
    const [revRes, sbRes] = await Promise.all([
      api<{ sessions: ReviewSession[] }>("/api/v1/studio/reviews"),
      api<{ files: SandboxFile[] }>("/api/v1/sandbox/files", { skipAuthPrompt: true }).catch(() => ({ files: [] })),
    ]);
    return {
      sessions: revRes.sessions || [],
      videos: (sbRes.files || []).filter((f) => f.kind === "video"),
    };
  }, []);

  const sessions = req.data?.sessions || [];
  const videos = req.data?.videos || [];

  useEffect(() => {
    if (!sessions.length) {
      setActiveId("");
      return;
    }
    if (!activeId || !sessions.some((x) => x.id === activeId)) {
      setActiveId(sessions[0].id);
    }
  }, [sessions, activeId]);

  const sess = useMemo(() => sessions.find((x) => x.id === activeId) || null, [sessions, activeId]);
  const fps = sess?.fps || 30;

  const activeVideoUrl = useMemo(() => {
    if (sess?.mediaUrl) return authMediaUrl(sess.mediaUrl);
    if (sess?.videoPath) return authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(sess.videoPath)}`);
    if (videos[0]?.streamUrl) return authMediaUrl(videos[0].streamUrl);
    return "";
  }, [sess, videos]);

  const annotations = sess?.annotations || [];
  const annCounts = useMemo(() => {
    let pending = 0;
    let fixed = 0;
    let approved = 0;
    for (const a of annotations) {
      if (a.status === "approved") approved++;
      else if (a.status === "fixed") fixed++;
      else pending++;
    }
    return { all: annotations.length, pending, fixed, approved };
  }, [annotations]);

  const visibleAnnotations = useMemo(() => {
    if (annFilter === "all") return annotations;
    return annotations.filter((a) => a.status === annFilter);
  }, [annotations, annFilter]);

  const seekToMs = useCallback((ms: number) => {
    const v = videoRef.current;
    const clamped = Math.max(0, ms);
    if (v) {
      v.currentTime = clamped / 1000;
      v.pause();
    }
    setCurrentMs(clamped);
    setInputMs(String(Math.round(clamped)));
  }, []);

  const stepFrame = useCallback(
    (deltaFrames: number) => {
      const v = videoRef.current;
      if (!v) return;
      v.pause();
      const stepSec = deltaFrames / Math.max(1, fps);
      const next = Math.max(0, Math.min(v.duration || 999999, (v.currentTime || 0) + stepSec));
      v.currentTime = next;
      const ms = Math.round(next * 1000);
      setCurrentMs(ms);
      setInputMs(String(ms));
    },
    [fps]
  );

  const togglePlay = useCallback(() => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) void v.play();
    else v.pause();
  }, []);

  // 窗口激活时支持帧步进与空格播放/暂停快捷键
  useEffect(() => {
    if (!activeWin) return;
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el?.isContentEditable) return;
      if (!videoRef.current) return;
      if (e.code === "Space") {
        e.preventDefault();
        togglePlay();
      } else if (e.key === "ArrowLeft" || e.key === ",") {
        e.preventDefault();
        stepFrame(-1);
      } else if (e.key === "ArrowRight" || e.key === ".") {
        e.preventDefault();
        stepFrame(1);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [activeWin, stepFrame, togglePlay]);

  function captureCurrentTime() {
    const v = videoRef.current;
    const ms = Math.round(((v && v.currentTime) || 0) * 1000);
    setCurrentMs(ms);
    setInputMs(String(ms));
  }

  async function handleSeedSandbox() {
    setSeeding(true);
    try {
      await api("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
      toast.success("已在专属沙箱生成标准演示成片素材");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSeeding(false);
    }
  }

  async function handleCreateSession() {
    setCreating(true);
    try {
      const res = await api<{ session?: ReviewSession }>("/api/v1/studio/reviews", {
        method: "POST",
        body: {
          dramaTitle: newDrama.trim() || "风雪断魂刀",
          episodeLabel: newEp.trim() || "第01集",
          videoPath: newVideo,
          fps: Math.max(1, Number(newFps || 30)),
        },
      });
      setCreateOpen(false);
      setNewDrama("");
      await req.reload({ silent: true });
      if (res.session?.id) setActiveId(res.session.id);
      toast.success("审片单已创建");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  }

  async function handleAddAnnotation() {
    if (!sess) return;
    if (!content.trim()) {
      toast.warning("请填写逐帧修改意见");
      return;
    }
    const v = videoRef.current;
    const timestampMs = inputMs.trim() !== "" ? Number(inputMs) : Math.round(((v && v.currentTime) || 0) * 1000);
    setAddingAnn(true);
    try {
      const res = await api<{ session?: ReviewSession; annotation?: ReviewAnnotation }>("/api/v1/studio/reviews/annotate", {
        method: "POST",
        body: {
          sessionId: sess.id,
          timestampMs: Math.max(0, Number.isFinite(timestampMs) ? Math.round(timestampMs) : 0),
          category,
          content: content.trim(),
        },
      });
      setContent("");
      if (res.annotation?.id) setSelectedAnnId(res.annotation.id);
      toast.success("帧精确批注已记录");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAddingAnn(false);
    }
  }

  async function handleUpdateStatus(ann: ReviewAnnotation, nextStatus: string, revisionNote?: string) {
    if (!sess) return;
    try {
      await api("/api/v1/studio/reviews/status", {
        method: "POST",
        body: {
          sessionId: sess.id,
          annotationId: ann.id,
          status: nextStatus,
          revisionNote: revisionNote ?? ann.revisionNote ?? "",
        },
      });
      toast.success("返修核验状态已更新");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleEditRevisionNote(ann: ReviewAnnotation) {
    const val = await prompt({
      title: `返修说明 · ${ann.timecode}`,
      message: ann.content,
      defaultValue: ann.revisionNote || "",
      placeholder: "记录修改方案或已返修版本号…",
      multiline: true,
    });
    if (val === null) return;
    await handleUpdateStatus(ann, ann.status, val.trim());
  }

  const currentFrame = Math.round((currentMs / 1000) * fps);

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="逐帧步进预览成片，精确到毫秒与帧号打点批注，闭环追踪待修改、已返修与核验通过状态"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<Sparkles />} loading={seeding} onClick={handleSeedSandbox}>
              生成沙箱样片
            </Button>
            <Button variant="primary" icon={<Plus />} onClick={() => setCreateOpen(true)}>
              新建审片单
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        <Toolbar>
          <Select
            size="sm"
            style={{ minWidth: 260, maxWidth: 380 }}
            value={activeId}
            onChange={(e) => setActiveId(e.target.value)}
            placeholder={sessions.length ? undefined : "暂无审片单"}
            options={sessions.map((x) => ({
              value: x.id,
              label: `《${x.dramaTitle}》${x.episodeLabel}（${x.annotations?.length || 0} 条批注）`,
            }))}
          />
          <Toolbar.Spacer />
          <Segmented<AnnFilter>
            value={annFilter}
            onChange={setAnnFilter}
            items={[
              { value: "all", label: "全部", count: annCounts.all },
              { value: "pending_fix", label: "待修改", count: annCounts.pending },
              { value: "fixed", label: "已返修", count: annCounts.fixed },
              { value: "approved", label: "已通过", count: annCounts.approved },
            ]}
          />
        </Toolbar>

        {req.loading && !req.data ? (
          <Panel>
            <LoadingBlock rows={5} />
          </Panel>
        ) : req.error ? (
          <ErrorState error={req.error} onRetry={() => req.reload()} />
        ) : !sess ? (
          <Panel>
            <EmptyState
              cat
              title="还没有审片会话"
              description="点击右上角「新建审片单」关联沙箱成片，开始逐帧审片与返修打点"
              action={
                <Button variant="primary" icon={<Plus />} onClick={() => setCreateOpen(true)}>
                  新建审片单
                </Button>
              }
            />
          </Panel>
        ) : (
          <div className={ws.splitWide}>
            {/* 左侧播放器与打点台 */}
            <Panel
              title={`《${sess.dramaTitle}》${sess.episodeLabel}`}
              icon={<Film />}
              subtitle={`${fps} FPS · 空格播放 / 左右键逐帧`}
            >
              <div className={ws.sectionGap}>
                <div className={s.playerShell}>
                  {activeVideoUrl ? (
                    <video
                      ref={videoRef}
                      key={activeVideoUrl}
                      src={activeVideoUrl}
                      controls
                      className={s.video}
                      onTimeUpdate={(e) => setCurrentMs(Math.round(e.currentTarget.currentTime * 1000))}
                      onLoadedMetadata={(e) => setDurationMs(Math.round((e.currentTarget.duration || 0) * 1000))}
                      onPlay={() => setPlaying(true)}
                      onPause={() => setPlaying(false)}
                    />
                  ) : (
                    <EmptyState
                      cat
                      compact
                      title="尚未关联可播放的成片视频"
                      description="点击下方按钮一键生成沙箱演示 MP4，或新建审片单时选择已有成片"
                      action={
                        <Button size="sm" variant="soft" icon={<Sparkles />} loading={seeding} onClick={handleSeedSandbox}>
                          生成沙箱演示样片
                        </Button>
                      }
                    />
                  )}
                </div>

                {/* 逐帧控制条 */}
                <div className={s.frameBar}>
                  <div className="hh-row hh-gap-1">
                    <Button size="sm" icon={<ChevronLeft />} onClick={() => stepFrame(-1)} disabled={!activeVideoUrl}>
                      -1 帧
                    </Button>
                    <Button
                      size="sm"
                      variant="soft"
                      icon={playing ? <Pause /> : <Play />}
                      onClick={togglePlay}
                      disabled={!activeVideoUrl}
                    >
                      {playing ? "暂停" : "播放"}
                    </Button>
                    <Button size="sm" iconRight={<ChevronRight />} onClick={() => stepFrame(1)} disabled={!activeVideoUrl}>
                      +1 帧
                    </Button>
                  </div>
                  <div className={s.timeReadout}>
                    {fmtMsClock(currentMs)} · F{currentFrame}
                  </div>
                  <Button size="sm" icon={<Crosshair />} onClick={captureCurrentTime}>
                    取当前帧
                  </Button>
                </div>

                {/* 问题打点时间轴轨道 */}
                {durationMs > 0 && (
                  <div
                    className={s.markerTrack}
                    title="点击时间轨或标记点跳转画面"
                    onClick={(e) => {
                      const rect = e.currentTarget.getBoundingClientRect();
                      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                      seekToMs(ratio * durationMs);
                    }}
                  >
                    <div className={s.markerFill} style={{ width: `${Math.min(100, (currentMs / durationMs) * 100)}%` }} />
                    {annotations.map((a) => {
                      const leftPct = Math.max(1, Math.min(99, (a.timestampMs / durationMs) * 100));
                      return (
                        <button
                          key={a.id}
                          type="button"
                          className={s.markerDot}
                          style={{ left: `${leftPct}%`, background: markerColor(a.status) }}
                          title={`${a.timecode} [${a.statusLabel}] ${a.content}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            setSelectedAnnId(a.id);
                            seekToMs(a.timestampMs);
                          }}
                        />
                      );
                    })}
                  </div>
                )}

                {/* 新增帧批注表单 */}
                <div className={s.annotateForm}>
                  <Input
                    type="number"
                    min={0}
                    mono
                    value={inputMs}
                    onChange={(e) => setInputMs(e.target.value)}
                    placeholder="毫秒 ms"
                    title="时间点（毫秒）"
                  />
                  <Select value={category} onChange={(e) => setCategory(e.target.value)} options={CATEGORY_OPTIONS} />
                  <Input
                    className={s.annotateInput}
                    value={content}
                    onChange={(e) => setContent(e.target.value)}
                    placeholder="输入精确到毫秒/帧的修改意见…"
                    onKeyDown={(e) => e.key === "Enter" && handleAddAnnotation()}
                  />
                  <Button variant="primary" icon={<MessageSquarePlus />} loading={addingAnn} onClick={handleAddAnnotation}>
                    打点批注
                  </Button>
                </div>
              </div>
            </Panel>

            {/* 右侧批注闭环清单 */}
            <Panel
              title="逐帧批注与返修清单"
              icon={<Clock />}
              subtitle="点击任意条目直接跳至对应帧"
              flush
            >
              {visibleAnnotations.length === 0 ? (
                <EmptyState
                  cat
                  compact
                  title={annotations.length ? "当前状态下没有批注" : "还没有打点批注"}
                  description={
                    annotations.length
                      ? "切换上方状态筛选查看其他批注"
                      : "播放视频并点击「取当前帧 → 打点批注」记录问题画面"
                  }
                />
              ) : (
                <div className={s.annList}>
                  {visibleAnnotations.map((a) => (
                    <div
                      key={a.id}
                      className={clsx(s.annItem, selectedAnnId === a.id && s.annActive)}
                      onClick={() => {
                        setSelectedAnnId(a.id);
                        seekToMs(a.timestampMs);
                      }}
                    >
                      <div className="hh-between hh-row hh-gap-2 hh-row-wrap">
                        <div className="hh-row hh-gap-2">
                          <span className={s.timeChip}>
                            <Play size={11} />
                            {a.timecode}
                            {a.frameNumber ? ` · F${a.frameNumber}` : ""}
                          </span>
                          <Badge tone="neutral">{a.category || "画面审片"}</Badge>
                          <Badge
                            tone={statusTone(a.status)}
                            icon={a.status === "approved" ? <CheckCircle2 size={11} /> : <Wrench size={11} />}
                          >
                            {a.statusLabel}
                          </Badge>
                        </div>

                        <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                          <Select
                            size="sm"
                            value={a.status}
                            options={STATUS_OPTIONS}
                            onChange={(e) => void handleUpdateStatus(a, e.target.value)}
                          />
                          <Button size="sm" variant="ghost" onClick={() => void handleEditRevisionNote(a)}>
                            备注
                          </Button>
                        </div>
                      </div>

                      <div style={{ lineHeight: 1.55 }}>{a.content}</div>
                      {a.revisionNote && <div className={s.revNote}>返修说明：{a.revisionNote}</div>}

                      <div className="hh-xs hh-subtle">
                        批注人：{a.authorName}
                        {a.createdAt ? ` · ${fmtLocal(a.createdAt)}` : ""}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </Panel>
          </div>
        )}
      </div>

      {/* 新建审片单弹窗 */}
      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新建审片单"
        description="关联沙箱成片视频并设置帧率，支持团队成员跨终端审片与返修打点"
        icon={<Film />}
        size="md"
        footer={
          <>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button variant="primary" loading={creating} onClick={handleCreateSession}>
              创建审片单
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="审片剧名" required>
            <Input value={newDrama} onChange={(e) => setNewDrama(e.target.value)} placeholder="如：风雪断魂刀" />
          </Field>
          <Field label="集数标签" required>
            <Input value={newEp} onChange={(e) => setNewEp(e.target.value)} placeholder="如：第02集" />
          </Field>
          <Field label="关联沙箱成片">
            <Select
              value={newVideo}
              onChange={(e) => setNewVideo(e.target.value)}
              placeholder="不关联 / 默认预览首个样片"
              options={videos.map((v) => ({ value: v.displayPath, label: v.name }))}
            />
          </Field>
          <Field label="视频帧率 (FPS)">
            <Input type="number" min={1} max={120} value={newFps} onChange={(e) => setNewFps(e.target.value)} />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
