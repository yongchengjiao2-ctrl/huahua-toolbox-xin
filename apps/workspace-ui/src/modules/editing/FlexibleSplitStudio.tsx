import { useSessionState } from "@/modules/create/shared";
import { useEffect, useMemo, useState } from "react";
import {
  AudioLines,
  Bookmark,
  BookOpen,
  Building2,
  CheckCircle2,
  Clapperboard,
  Clock,
  Download,
  Film,
  FolderOpen,
  HardDrive,
  Hash,
  MessageSquareText,
  Play,
  Plus,
  Scissors,
  Search,
  ShieldCheck,
  Split,
  TableProperties,
  Trash2,
} from "lucide-react";
import { api } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Panel,
  Segmented,
  Select,
  StatCard,
  Switch,
  Table,
  Tag,
  Textarea,
  Tooltip,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import {
  fmtUsToTimecodeMs,
  type FlexibleEpisodeRow,
  type FlexibleSplitExecuteResult,
  type FlexibleSplitMode,
  type FlexibleSplitPlan,
} from "./editTypes";
import { BatchLayout, StepLabel } from "./BatchLayout";
import { InlineMediaUploadButton, useEditingRuntime } from "./SandboxBar";
import { SandboxPathInput, VIDEO_FILE_FILTERS } from "./SandboxPathInput";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

type ExtendedSplitMode = FlexibleSplitMode | "by_size" | "by_scene" | "by_dialogue";

interface ModeCardDef {
  value: ExtendedSplitMode;
  label: string;
  shortDesc: string;
  Icon: typeof Hash;
}

const SPLIT_MODES: ModeCardDef[] = [
  { value: "by_duration", label: "按单集时长切分", shortDesc: "自定义单集秒数 + 最小尾集保护 + VAD 防切嘴", Icon: Clock },
  { value: "by_count", label: "按目标集数均分", shortDesc: "指定总集数 N，自动 Silero VAD 语音间隙对齐", Icon: Hash },
  { value: "by_size", label: "按单集文件大小 (MB)", shortDesc: "按目标体积自动换算每集时长并 VAD 避让切嘴", Icon: HardDrive },
  { value: "by_scene", label: "按场景镜头切换", shortDesc: "FFmpeg gt(scene) 真实转场点 + VAD 气口切分", Icon: Clapperboard },
  { value: "by_dialogue", label: "按台词/语段句数", shortDesc: "按字幕或 Silero VAD 语段数切分绝不腰斩对话", Icon: MessageSquareText },
  { value: "by_markers", label: "按手动时间点标记", shortDesc: "自由添加 MM:SS / 秒数卡点切分", Icon: Bookmark },
  { value: "by_chapters", label: "按剧本场次/章节", shortDesc: "智能章节编号 / 正则 / 自定义片段组", Icon: BookOpen },
  { value: "by_company_preset", label: "按公司模板预设", shortDesc: "首集 1-2 续段合并 + 前 10 集加长", Icon: Building2 },
];

const FIRST_TEN_OPTIONS = [
  { value: "0", label: "常规 60~75s 分集" },
  { value: "120", label: "前 10 集 ≥ 120s" },
  { value: "150", label: "前 10 集 ≥ 150s" },
];

const SNAP_KIND_LABEL: Record<string, string> = {
  silence: "静音吸附",
  shot_seam: "镜头接缝",
  dialogue_gap: "对白气口",
  exact: "精确切点",
  chapter_boundary: "章节边界",
  company_rule: "公司模板",
};

const BAR_COLORS = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
];

const QUICK_DURATIONS = [45, 60, 90, 120, 180];
const QUICK_REGEX_PRESETS = [
  { label: "智能章节自动归组", value: "" },
  { label: "第N集", value: "第(\\d+)集" },
  { label: "EP编号", value: "EP(\\d+)" },
  { label: "场次编号", value: "场次?(\\d+)" },
];

export interface FlexibleSplitStudioProps {
  defaultMode?: FlexibleSplitMode;
  defaultSourceType?: "draft" | "video" | "project";
}

export function FlexibleSplitStudio({
  defaultMode = "by_duration",
  defaultSourceType = "draft",
}: FlexibleSplitStudioProps) {
  useEditingRuntime();

  const projects = useEditStore((st) => st.projects);
  const activeProject = useEditStore((st) => st.activeProject);
  const loadProjects = useEditStore((st) => st.loadProjects);
  const storedPlan = useEditStore((st) => st.flexibleSplitPlan);
  const storedResult = useEditStore((st) => st.flexibleSplitResult);
  const patchStore = useEditStore((st) => st.patch);
  const addRecentPath = useEditStore((st) => st.addRecentPath);

  const task = useEditTask();

  // 数据源：剪映母草稿目录 / 直连视频文件 / 花花剪辑工程
  const [sourceType, setSourceType] = useState<"draft" | "video" | "project">(defaultSourceType);
  const [draftDir, setDraftDir] = useSessionState("flexsplit:draftDir", "drafts/风雪长歌_合集母稿");
  const [videoPath, setVideoPath] = useState("media/第1章_初入宫门.mp4");
  const [selectedProjectId, setSelectedProjectId] = useState<string>(activeProject?.id || "");
  const [dramaTitle, setDramaTitle] = useState("风雪长歌");
  const [startEpisodeNumber, setStartEpisodeNumber] = useState("1");
  const [outputDir, setOutputDir] = useSessionState("flexsplit:outputDir", "drafts_flexible_split");
  const [allowOverwrite, setAllowOverwrite] = useState(true);
  const [enableVad, setEnableVad] = useState(true);
  const [exportVideos, setExportVideos] = useState(true);
  const [previewMp4, setPreviewMp4] = useState<string>("");

  // 全模式状态
  const [mode, setMode] = useState<ExtendedSplitMode>(defaultMode);

  // 通用吸附 & 对白保护
  const [disableSnap, setDisableSnap] = useState(false);
  const [snapToSilenceMs, setSnapToSilenceMs] = useState("3000");
  const [protectDialogueMs, setProtectDialogueMs] = useState("60");

  // Mode 1: by_count
  const [targetCount, setTargetCount] = useState("6");

  // Mode 2: by_duration
  const [targetDurationSec, setTargetDurationSec] = useState("90");
  const [minTailSec, setMinTailSec] = useState("15");

  // Extended Modes: by_size / by_scene / by_dialogue
  const [targetSizeMb, setTargetSizeMb] = useState("50");
  const [sceneThreshold, setSceneThreshold] = useState("0.32");
  const [linesPerEpisode, setLinesPerEpisode] = useState("20");

  // Mode 3: by_markers
  const [markers, setMarkers] = useState<string[]>(["01:00", "02:30", "04:00"]);
  const [markerInput, setMarkerInput] = useState("");
  const [snapMarkers, setSnapMarkers] = useState(true);

  // Mode 4: by_chapters
  const [chapterStrategy, setChapterStrategy] = useState<"auto" | "regex" | "groups">("auto");
  const [chapterRegex, setChapterRegex] = useState("第(\\d+)集");
  const [customGroupsText, setCustomGroupsText] = useState("");

  // Mode 5: by_company_preset
  const [firstTenMinSec, setFirstTenMinSec] = useState("0");
  const [mergeFirstContinuation, setMergeFirstContinuation] = useState(true);

  // 可微调的分集清单
  const [editableEpisodes, setEditableEpisodes] = useState<FlexibleEpisodeRow[]>(() =>
    storedPlan?.episodes ? storedPlan.episodes.map((ep) => ({ ...ep })) : []
  );

  useEffect(() => {
    if (projects.length === 0) {
      loadProjects().catch(() => undefined);
    }
  }, [projects.length, loadProjects]);

  useEffect(() => {
    if (!selectedProjectId && activeProject?.id) {
      setSelectedProjectId(activeProject.id);
    }
  }, [activeProject?.id, selectedProjectId]);

  useEffect(() => {
    setEditableEpisodes(storedPlan?.episodes ? storedPlan.episodes.map((ep) => ({ ...ep })) : []);
  }, [storedPlan]);

  const addMarker = () => {
    const raw = markerInput.trim();
    if (!raw) return;
    const parts = raw
      .split(/[,，;\n\s]+/)
      .map((x) => x.trim())
      .filter(Boolean);
    if (parts.length === 0) return;
    setMarkers((prev) => Array.from(new Set([...prev, ...parts])));
    setMarkerInput("");
  };

  const removeMarker = (idx: number) => {
    setMarkers((prev) => prev.filter((_, i) => i !== idx));
  };

  const buildRequestPayload = (): Record<string, any> | null => {
    const payload: Record<string, any> = {
      mode,
      dramaTitle: dramaTitle.trim() || "自由分集工程",
      startEpisodeNumber: Math.max(1, Number(startEpisodeNumber || 1)),
      disableSnap,
      enableVad,
      snapToSilenceMs: disableSnap ? 0 : Math.max(0, Number(snapToSilenceMs || 3000)),
      protectDialogueMs: Math.max(0, Number(protectDialogueMs || 60)),
    };

    if (sourceType === "project") {
      if (!selectedProjectId) {
        toast.warning("请先选择一个花花剪辑工程作为分集来源");
        return null;
      }
      payload.projectId = selectedProjectId;
    } else if (sourceType === "video") {
      const vp = videoPath.trim();
      if (!vp) {
        toast.warning("请通过浏览选择要切分的原视频文件");
        return null;
      }
      payload.videoPath = vp;
    } else {
      const dir = draftDir.trim();
      if (!dir) {
        toast.warning("请填写长合集母草稿目录路径");
        return null;
      }
      payload.draftDir = dir;
    }

    switch (mode) {
      case "by_count":
        payload.targetCount = Math.max(1, Math.min(500, Number(targetCount || 6)));
        break;
      case "by_duration":
        payload.targetDurationSec = Math.max(1, Math.min(7200, Number(targetDurationSec || 90)));
        payload.minTailSec = Math.max(0, Number(minTailSec || 0));
        break;
      case "by_size":
        payload.targetSizeMb = Math.max(0.1, Number(targetSizeMb || 50));
        break;
      case "by_scene":
        payload.sceneThreshold = Math.max(0.05, Math.min(0.95, Number(sceneThreshold || 0.32)));
        payload.targetDurationSec = Math.max(5, Number(targetDurationSec || 60));
        break;
      case "by_dialogue":
        payload.linesPerEpisode = Math.max(1, Number(linesPerEpisode || 20));
        break;
      case "by_markers": {
        if (markers.length === 0) {
          toast.warning("请至少添加 1 个时间点标记（如 01:30 或 90s）");
          return null;
        }
        payload.markers = markers;
        payload.snapMarkers = snapMarkers;
        break;
      }
      case "by_chapters":
        if (chapterStrategy === "regex" && chapterRegex.trim()) {
          payload.chapterRegex = chapterRegex.trim();
        } else if (chapterStrategy === "groups") {
          const groups = customGroupsText
            .split("\n")
            .map((line) =>
              line
                .split(/[,，]+/)
                .map((x) => x.trim())
                .filter(Boolean)
            )
            .filter((g) => g.length > 0);
          if (groups.length === 0) {
            toast.warning("请按每行一组输入要聚合的片段名或 ID（逗号分隔）");
            return null;
          }
          payload.customGroups = groups;
        }
        break;
      case "by_company_preset":
        payload.mergeFirstContinuation = mergeFirstContinuation;
        payload.firstTenMinSec = Number(firstTenMinSec || 0);
        break;
    }

    return payload;
  };

  // 1. 实时分集预览 (POST /api/v1/editing/flexible-split/plan)
  const previewSplitPlan = async () => {
    const payload = buildRequestPayload();
    if (!payload) return;
    const res = await task.run(
      "plan",
      "生成自由分集预览计划",
      () =>
        api<{ ok: boolean; plan: FlexibleSplitPlan }>("/api/v1/editing/flexible-split/plan", {
          method: "POST",
          body: payload,
        }),
      {
        success: (r) =>
          `自由分集规划完成：共 ${r.plan?.episodeCount ?? 0} 集（总时长 ${r.plan?.totalDurationSec ?? 0}s，对白保护 ${r.plan?.dialogueProtectedCount ?? 0} 处）`,
      }
    );
    if (res?.plan) {
      patchStore({ flexibleSplitPlan: res.plan });
    }
  };

  // 2. 一键执行真实输出分集草稿与清单 (POST /api/v1/editing/flexible-split/execute)
  const executeFlexibleSplit = async () => {
    const payload = buildRequestPayload();
    if (!payload) return;
    if (editableEpisodes.length === 0) {
      return toast.warning("请先点击「预览分集计划」生成切点核对表");
    }
    const out = outputDir.trim() || "drafts_flexible_split";
    const res = await task.run(
      "execute",
      "执行自由分集与真实输出",
      () =>
        api<{ ok: boolean; result: FlexibleSplitExecuteResult }>("/api/v1/editing/flexible-split/execute", {
          method: "POST",
          body: {
            ...payload,
            outputDir: out,
            episodes: editableEpisodes,
            exportVideos: sourceType === "video" ? true : exportVideos,
            allowOverwrite,
            allowWhileRunning: false,
          },
        }),
      {
        success: (r) => {
          const anyRes = r.result as any;
          const vidNote = anyRes?.videoCount ? ` + ${anyRes.videoCount} 个真实 MP4 分集视频` : "";
          return `成功生成 ${r.result?.generatedCount ?? 0} 集独立无损剪映草稿${vidNote}及核对清单！`;
        },
      }
    );
    if (res?.result) {
      patchStore({ flexibleSplitResult: res.result });
      addRecentPath(res.result.outputRoot || out);
    }
  };

  const updateEpisodeBoundary = (index: number, field: "startUs" | "endUs" | "title", raw: string) => {
    setEditableEpisodes((prev) =>
      prev.map((ep, i) => {
        if (i !== index) return ep;
        if (field === "title") {
          return { ...ep, title: raw };
        }
        const val = Math.max(0, Math.round(Number(raw || 0)));
        const next = { ...ep, [field]: val };
        next.startTimecode = fmtUsToTimecodeMs(next.startUs);
        next.endTimecode = fmtUsToTimecodeMs(next.endUs);
        next.durationSec = Math.max(0, Math.round(((next.endUs - next.startUs) / 1000000) * 100) / 100);
        return next;
      })
    );
  };

  const plan = storedPlan;
  const execRes = storedResult;
  const totalPlanUs = useMemo(() => Math.max(1, plan?.totalUs || editableEpisodes.reduce((acc, e) => Math.max(acc, e.endUs), 1)), [plan, editableEpisodes]);

  return (
    <BatchLayout
      paramsWidth={390}
      params={
        <Panel title="全模式自由分集配置" icon={<Split />} subtitle="Silero VAD 防切嘴 · 无损草稿 + 真实 MP4">
          <div className={s.formStack}>
            <StepLabel n={1}>选择分集模式</StepLabel>
            <div style={{ display: "grid", gridTemplateColumns: "1fr", gap: 6 }}>
              {SPLIT_MODES.map((m) => {
                const Icon = m.Icon;
                const active = mode === m.value;
                return (
                  <button
                    key={m.value}
                    type="button"
                    onClick={() => setMode(m.value)}
                    style={{
                      display: "flex",
                      alignItems: "center",
                      gap: 10,
                      padding: "8px 10px",
                      borderRadius: "var(--r-md)",
                      border: `1px solid ${active ? "var(--accent)" : "var(--border)"}`,
                      background: active ? "var(--accent-soft)" : "var(--surface-2)",
                      color: active ? "var(--accent-text)" : "var(--text)",
                      textAlign: "left",
                      cursor: "pointer",
                    }}
                  >
                    <Icon size={16} style={{ flexShrink: 0 }} />
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <div style={{ fontSize: "var(--fs-12)", fontWeight: 600 }}>{m.label}</div>
                      <div style={{ fontSize: 11, opacity: 0.78 }}>{m.shortDesc}</div>
                    </div>
                    <Badge tone={active ? "accent" : "neutral"}>{m.value}</Badge>
                  </button>
                );
              })}
            </div>

            <StepLabel n={2}>分集来源与输出</StepLabel>
            <Segmented
              value={sourceType}
              onChange={setSourceType}
              items={[
                { value: "draft", label: "剪映母草稿", icon: <FolderOpen size={13} /> },
                { value: "video", label: "直连视频", icon: <Clapperboard size={13} /> },
                { value: "project", label: "花花工程", icon: <Film size={13} /> },
              ]}
            />

            {sourceType === "draft" ? (
              <Field label="长合集母草稿目录">
                <SandboxPathInput
                  mode="folder"
                  size="sm"
                  value={draftDir}
                  onChange={setDraftDir}
                  title="选择长合集剪映母草稿目录"
                  suggestions={["drafts/风雪长歌_合集母稿"]}
                />
              </Field>
            ) : sourceType === "video" ? (
              <Field label="原长视频文件" hint="支持直接用 Silero VAD 探测语段间隙并 FFmpeg 真实分集切出 MP4">
                <div className="hh-col hh-gap-2">
                  <SandboxPathInput
                    mode="file"
                    filters={VIDEO_FILE_FILTERS}
                    size="sm"
                    value={videoPath}
                    onChange={setVideoPath}
                    title="选择要自由分集的源视频文件"
                  />
                  <InlineMediaUploadButton
                    label="上传本地视频"
                    subdir="media"
                    accept=".mp4,.mov,.m4v,.mkv,.webm"
                    multiple={false}
                    onUploaded={(p) => setVideoPath(p)}
                  />
                </div>
              </Field>
            ) : (
              <Field label="选择花花剪辑时间线工程">
                <Select
                  size="sm"
                  value={selectedProjectId}
                  onChange={(e) => setSelectedProjectId(e.target.value)}
                  options={
                    projects.length > 0
                      ? projects.map((p) => ({
                          value: p.id,
                          label: `${p.timeline.name} (${p.timeline.ratio} · Rev#${p.timeline.revision})`,
                        }))
                      : [{ value: "", label: "暂无剪辑工程，请先在花花剪辑中新建工程" }]
                  }
                />
              </Field>
            )}

            <FormGrid cols={2}>
              <Field label="分集剧名">
                <Input size="sm" value={dramaTitle} onChange={(e) => setDramaTitle(e.target.value)} />
              </Field>
              <Field label="起始集号">
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={999}
                  value={startEpisodeNumber}
                  onChange={(e) => setStartEpisodeNumber(e.target.value)}
                />
              </Field>
            </FormGrid>

            <Field label="分集输出根目录">
              <SandboxPathInput
                mode="folder"
                size="sm"
                value={outputDir}
                onChange={setOutputDir}
                title="选择分集草稿与视频输出根目录"
                suggestions={["drafts_flexible_split"]}
              />
            </Field>

            <StepLabel n={3}>当前模式专属参数</StepLabel>

            {/* Mode 1: by_count */}
            {mode === "by_count" && (
              <Field label="目标总集数 (1~500 集)" hint="系统将在理论均分点附近自动寻找静音/镜头接缝与安全对白气口">
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={500}
                  mono
                  value={targetCount}
                  onChange={(e) => setTargetCount(e.target.value)}
                />
              </Field>
            )}

            {/* Mode 2: by_duration */}
            {mode === "by_duration" && (
              <div className={s.formStack}>
                <Field label="目标单集时长 (秒，1~7200s)">
                  <div className="hh-col hh-gap-2">
                    <Input
                      size="sm"
                      type="number"
                      min={1}
                      max={7200}
                      mono
                      value={targetDurationSec}
                      onChange={(e) => setTargetDurationSec(e.target.value)}
                    />
                    <div className={s.chips}>
                      {QUICK_DURATIONS.map((sec) => (
                        <Tag key={sec} active={Number(targetDurationSec) === sec} onClick={() => setTargetDurationSec(String(sec))}>
                          {sec}s
                        </Tag>
                      ))}
                    </div>
                  </div>
                </Field>
                <Field label="最小尾集保护时长 (秒)" hint="片尾不足此时长将自动并入上一集，避免碎集">
                  <Input
                    size="sm"
                    type="number"
                    min={0}
                    max={600}
                    mono
                    value={minTailSec}
                    onChange={(e) => setMinTailSec(e.target.value)}
                  />
                </Field>
              </div>
            )}

            {/* Mode 3: by_markers */}
            {mode === "by_markers" && (
              <div className={s.formStack}>
                <Field label="添加分集时间点标记" hint="支持 HH:MM:SS.mmm / MM:SS / 秒数 (如 90.5 / 90s)，可用逗号批量添加">
                  <div className="hh-row hh-gap-1">
                    <Input
                      size="sm"
                      className="hh-grow"
                      mono
                      value={markerInput}
                      onChange={(e) => setMarkerInput(e.target.value)}
                      placeholder="例如 01:30 或 120.5"
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          addMarker();
                        }
                      }}
                    />
                    <Button size="sm" icon={<Plus />} onClick={addMarker}>
                      添加
                    </Button>
                  </div>
                </Field>
                <div className={s.chips}>
                  {markers.map((mk, idx) => (
                    <Tag key={`${mk}-${idx}`} active onRemove={() => removeMarker(idx)}>
                      {mk}
                    </Tag>
                  ))}
                  {markers.length === 0 && <span className="hh-xs hh-muted">暂无时间点标记，请先添加</span>}
                </div>
                <Switch label="允许在标记点附近轻微吸附到对白气口避免腰斩" checked={snapMarkers} onChange={setSnapMarkers} />
              </div>
            )}

            {/* Mode 4: by_chapters */}
            {mode === "by_chapters" && (
              <div className={s.formStack}>
                <Segmented
                  value={chapterStrategy}
                  onChange={setChapterStrategy}
                  items={[
                    { value: "auto", label: "智能章节识别" },
                    { value: "regex", label: "自定义正则" },
                    { value: "groups", label: "手动分组" },
                  ]}
                />
                {chapterStrategy === "auto" && (
                  <Alert tone="info" title="自动识别主章与续章">
                    自动按片段名称中的章节号（如 第1章、1-1、1-2）自然归组，每章输出为一集。
                  </Alert>
                )}
                {chapterStrategy === "regex" && (
                  <Field label="章节分组正则表达式" hint="第 1 个捕获组将作为章节键名">
                    <div className="hh-col hh-gap-2">
                      <Input size="sm" mono value={chapterRegex} onChange={(e) => setChapterRegex(e.target.value)} />
                      <div className={s.chips}>
                        {QUICK_REGEX_PRESETS.filter((p) => p.value).map((p) => (
                          <Tag key={p.label} active={chapterRegex === p.value} onClick={() => setChapterRegex(p.value)}>
                            {p.label}
                          </Tag>
                        ))}
                      </div>
                    </div>
                  </Field>
                )}
                {chapterStrategy === "groups" && (
                  <Field label="手动自定义片段分组" hint="每行代表 1 集，同一行内用逗号分隔片段 ID 或素材名">
                    <Textarea
                      rows={4}
                      mono
                      value={customGroupsText}
                      onChange={(e) => setCustomGroupsText(e.target.value)}
                      placeholder={"clip_1, clip_2\nclip_3, clip_4\nclip_5"}
                    />
                  </Field>
                )}
              </div>
            )}

            {/* Mode 5: by_company_preset */}
            {mode === "by_company_preset" && (
              <div className={s.formStack}>
                <Field label="前 10 集加长档位">
                  <Select size="sm" value={firstTenMinSec} options={FIRST_TEN_OPTIONS} onChange={(e) => setFirstTenMinSec(e.target.value)} />
                </Field>
                <Switch label="自动合并首集与 1-2 / 下半部分续段镜头" checked={mergeFirstContinuation} onChange={setMergeFirstContinuation} />
              </div>
            )}

            {/* Mode: by_size */}
            {mode === "by_size" && (
              <Field label="目标单集大小 (MB)" hint="按视频真实文件体积与码率自动换算时长并对齐 VAD 静音缝">
                <Input
                  size="sm"
                  type="number"
                  step="0.5"
                  min={0.5}
                  max={4096}
                  mono
                  value={targetSizeMb}
                  onChange={(e) => setTargetSizeMb(e.target.value)}
                />
              </Field>
            )}

            {/* Mode: by_scene */}
            {mode === "by_scene" && (
              <FormGrid cols={2}>
                <Field label="转场敏感度 (0.1~0.8)" hint="默认 0.32，越小越敏感">
                  <Input
                    size="sm"
                    type="number"
                    step="0.02"
                    min={0.05}
                    max={0.9}
                    mono
                    value={sceneThreshold}
                    onChange={(e) => setSceneThreshold(e.target.value)}
                  />
                </Field>
                <Field label="参考单集最短 (秒)">
                  <Input
                    size="sm"
                    type="number"
                    min={5}
                    max={3600}
                    mono
                    value={targetDurationSec}
                    onChange={(e) => setTargetDurationSec(e.target.value)}
                  />
                </Field>
              </FormGrid>
            )}

            {/* Mode: by_dialogue */}
            {mode === "by_dialogue" && (
              <Field label="每集包含台词/VAD语段数" hint="自动在完整台词句末或 Silero VAD 静音处分集">
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={500}
                  mono
                  value={linesPerEpisode}
                  onChange={(e) => setLinesPerEpisode(e.target.value)}
                />
              </Field>
            )}

            {/* 静音/镜头缝吸附与 Silero VAD 防切嘴 */}
            <Switch label="启用 Silero v5.1.2 VAD 防切嘴语音间隙探测（未装时自动 FFmpeg silencedetect）" checked={enableVad} onChange={setEnableVad} />
            {(mode === "by_count" || mode === "by_duration" || mode === "by_size" || mode === "by_scene" || mode === "by_dialogue" || mode === "by_markers") && (
              <>
                <FormGrid cols={2}>
                  <Field label="吸附搜索窗 (ms)">
                    <Input
                      size="sm"
                      type="number"
                      min={0}
                      max={15000}
                      mono
                      disabled={disableSnap}
                      value={snapToSilenceMs}
                      onChange={(e) => setSnapToSilenceMs(e.target.value)}
                    />
                  </Field>
                  <Field label="对白气口保护 (ms)">
                    <Input
                      size="sm"
                      type="number"
                      min={0}
                      max={2000}
                      mono
                      value={protectDialogueMs}
                      onChange={(e) => setProtectDialogueMs(e.target.value)}
                    />
                  </Field>
                </FormGrid>
                <Switch label="禁用自动吸附（严格按理论时间点切分）" checked={disableSnap} onChange={setDisableSnap} />
              </>
            )}

            <Switch label="同步调用 FFmpeg 切出每集真实可播放 MP4 视频文件" checked={sourceType === "video" ? true : exportVideos} onChange={setExportVideos} />
            <Switch label="允许覆盖同名分集草稿目录" checked={allowOverwrite} onChange={setAllowOverwrite} />

            <StepLabel n={4}>预览与一键执行</StepLabel>
            <Button
              variant={plan ? "secondary" : "primary"}
              block
              icon={<Search />}
              loading={task.isBusy("plan")}
              onClick={previewSplitPlan}
            >
              预览自由分集与 VAD 切点
            </Button>
            {editableEpisodes.length > 0 && (
              <Button variant="primary" block icon={<Scissors />} loading={task.isBusy("execute")} onClick={executeFlexibleSplit}>
                一键输出 {editableEpisodes.length} 集{sourceType === "video" || exportVideos ? "（无损草稿 + 真实 MP4）" : "独立无损草稿与清单"}
              </Button>
            )}
          </div>
        </Panel>
      }
      results={
        <>
          <TaskStatusPanel task={task} />

          {/* 执行导出成功卡片 */}
          {execRes && (
            <Alert
              tone="success"
              icon={<CheckCircle2 />}
              title={`已真实生成 ${execRes.generatedCount} 集独立剪映草稿${(execRes as any).videoCount ? ` + ${(execRes as any).videoCount} 个 FFmpeg 切分 MP4 视频` : ""}（模式：${execRes.mode}${(execRes as any).losslessDrafts ? " · 100% 无损 Raw JSON" : ""}）`}
            >
              <div className="hh-col hh-gap-1" style={{ marginBottom: 8 }}>
                <div className="hh-xs hh-muted">
                  输出根目录：<code className="hh-mono">{execRes.outputRoot}</code>
                </div>
                {execRes.manifestJsonPath && (
                  <div className="hh-xs hh-muted">
                    JSON 核对清单：<code className="hh-mono">{execRes.manifestJsonPath}</code>
                  </div>
                )}
                {execRes.manifestCsvPath && (
                  <div className="hh-xs hh-muted">
                    CSV 核对表：<code className="hh-mono">{execRes.manifestCsvPath}</code>
                  </div>
                )}
                {((execRes as any).videoOutputs || []).length > 0 && (
                  <div className="hh-col hh-gap-2" style={{ marginTop: 6 }}>
                    <div className="hh-xs hh-strong">FFmpeg 真实切分视频（点击试看或下载）：</div>
                    <div className={s.chips}>
                      {((execRes as any).videoOutputs as string[]).map((vp) => {
                        const fileName = vp.split(/[\\/]/).pop() || vp;
                        const mediaUrl = authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(vp)}`);
                        return (
                          <div key={vp} className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                            <Button
                              size="sm"
                              variant={previewMp4 === vp ? "primary" : "soft"}
                              icon={<Play size={12} />}
                              onClick={() => setPreviewMp4(previewMp4 === vp ? "" : vp)}
                            >
                              {fileName}
                            </Button>
                            <a
                              href={mediaUrl}
                              download={fileName}
                              className="hh-btn hh-btn--ghost hh-btn--sm"
                              title={`下载 ${fileName}`}
                            >
                              <Download size={12} />
                            </a>
                          </div>
                        );
                      })}
                    </div>
                    {previewMp4 && (
                      <video
                        key={previewMp4}
                        controls
                        src={authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(previewMp4)}`)}
                        style={{
                          width: "100%",
                          maxHeight: 320,
                          borderRadius: "var(--r-sm)",
                          background: "#000",
                          marginTop: 4,
                        }}
                      />
                    )}
                  </div>
                )}
              </div>
              <div className={s.chips}>
                {(execRes.draftNames || []).map((n) => (
                  <Badge key={n} tone="accent">
                    {n}
                  </Badge>
                ))}
              </div>
            </Alert>
          )}

          {/* 分集预览统计 + VAD 防切嘴切点提示 + 时间轴色块可视化 + 可编辑核对表 */}
          {plan ? (
            <>
              <div className={s.statsRow}>
                <StatCard label="规划分集数" value={`${editableEpisodes.length} 集`} hint={`模式：${plan.mode}`} />
                <StatCard label="母工程总时长" value={`${plan.totalDurationSec.toFixed(2)}s`} hint={`${plan.totalClips} 个视频片段`} />
                <StatCard
                  label="VAD 防切嘴引擎"
                  value={(plan as any).vadEngine || "字幕/接缝"}
                  hint={(plan as any).vadSilenceCount ? `安全间隙 ${(plan as any).vadSilenceCount} 处` : plan.sourceName}
                />
                <StatCard label="对白防腰斩微调" value={plan.dialogueProtectedCount} hint="气口自动避让" />
              </div>

              {((plan as any).vadNote || ((plan as any).vadAvoidedCuts || []).length > 0) && (
                <Alert
                  tone="info"
                  icon={<AudioLines />}
                  title={`语音防切嘴检测：${(plan as any).vadNote || (plan as any).vadEngine}`}
                >
                  {((plan as any).vadAvoidedCuts || []).length > 0 ? (
                    <div className={s.chips} style={{ marginTop: 4 }}>
                      {((plan as any).vadAvoidedCuts as any[]).map((c, idx) => (
                        <Badge key={`${c.episodeNumber}-${idx}`} tone="success">
                          第{c.episodeNumber}集 {c.cutTimecode} ({c.snapShiftMs >= 0 ? `+${c.snapShiftMs}` : c.snapShiftMs}ms · {SNAP_KIND_LABEL[c.snapKind] || c.snapKind})
                        </Badge>
                      ))}
                    </div>
                  ) : (
                    <span className="hh-xs hh-muted">已核验全部理论切点均位于安全语音间隙或镜头接缝。</span>
                  )}
                </Alert>
              )}

              {/* 可视化时间轴分集占比色块条 */}
              <Panel title="分集时长与卡点分布预览" icon={<ShieldCheck />} subtitle="鼠标悬停可查看每集起止时间码与时长">
                <div
                  style={{
                    display: "flex",
                    width: "100%",
                    height: 30,
                    borderRadius: "var(--r-md)",
                    overflow: "hidden",
                    border: "1px solid var(--border)",
                    background: "var(--surface-2)",
                  }}
                >
                  {editableEpisodes.map((ep, idx) => {
                    const durUs = Math.max(1, ep.endUs - ep.startUs);
                    const pct = Math.max(2, (durUs / totalPlanUs) * 100);
                    return (
                      <Tooltip
                        key={`${ep.episodeNumber}-${idx}`}
                        content={`第 ${ep.episodeNumber} 集 (${ep.startTimecode} ~ ${ep.endTimecode} · ${ep.durationSec.toFixed(1)}s) · ${ep.reason}`}
                      >
                        <div
                          style={{
                            width: `${pct}%`,
                            height: "100%",
                            display: "flex",
                            alignItems: "center",
                            justifyContent: "center",
                            fontSize: 11,
                            fontWeight: 600,
                            fontFamily: "var(--font-mono)",
                            color: "#fff",
                            background: BAR_COLORS[idx % BAR_COLORS.length],
                            borderRight: idx < editableEpisodes.length - 1 ? "1px solid rgba(0,0,0,0.28)" : undefined,
                            overflow: "hidden",
                            whiteSpace: "nowrap",
                            padding: "0 4px",
                          }}
                        >
                          E{ep.episodeNumber}
                        </div>
                      </Tooltip>
                    );
                  })}
                </div>
              </Panel>

              <Panel
                title="逐集起止时间与卡点核对表"
                icon={<TableProperties />}
                subtitle={`支持直接微调微秒边界或单集标题 · 来源 ${plan.sourcePath || plan.sourceName}`}
                actions={
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Trash2 />}
                    onClick={() => {
                      patchStore({ flexibleSplitPlan: null, flexibleSplitResult: null });
                      setEditableEpisodes([]);
                    }}
                  >
                    清空预览
                  </Button>
                }
                flush
              >
                <Table
                  flush
                  compact
                  data={editableEpisodes}
                  rowKey={(ep, i) => `${ep.episodeNumber}-${i}`}
                  empty="未规划出有效分集"
                  columns={[
                    {
                      key: "ep",
                      title: "集号 / 标题",
                      width: 170,
                      render: (ep, idx) => (
                        <div className="hh-col" style={{ gap: 4 }}>
                          <div className="hh-row hh-gap-1" style={{ alignItems: "center" }}>
                            <span className="hh-strong">第 {ep.episodeNumber} 集</span>
                            {ep.chapterKey && <Badge>{ep.chapterKey}</Badge>}
                          </div>
                          <Input
                            size="sm"
                            value={ep.title}
                            onChange={(e) => updateEpisodeBoundary(idx, "title", e.target.value)}
                          />
                        </div>
                      ),
                    },
                    {
                      key: "tc",
                      title: "起止时间码",
                      width: 175,
                      render: (ep) => (
                        <div className="hh-col" style={{ gap: 2 }}>
                          <span className="hh-mono hh-xs">
                            {ep.startTimecode} ~ {ep.endTimecode}
                          </span>
                          <span className="hh-xs hh-muted">
                            {ep.durationSec.toFixed(2)}s · {ep.clipCount} 片段
                          </span>
                        </div>
                      ),
                    },
                    {
                      key: "us",
                      title: "微秒边界微调 (Start / End μs)",
                      width: 230,
                      render: (ep, idx) => (
                        <div className="hh-row hh-gap-1">
                          <Input
                            size="sm"
                            type="number"
                            mono
                            value={ep.startUs}
                            onChange={(e) => updateEpisodeBoundary(idx, "startUs", e.target.value)}
                          />
                          <Input
                            size="sm"
                            type="number"
                            mono
                            value={ep.endUs}
                            onChange={(e) => updateEpisodeBoundary(idx, "endUs", e.target.value)}
                          />
                        </div>
                      ),
                    },
                    {
                      key: "snap",
                      title: "卡点与保护",
                      width: 135,
                      render: (ep) => (
                        <div className="hh-row hh-gap-1" style={{ flexWrap: "wrap" }}>
                          <Badge tone={ep.dialogueProtected ? "info" : "neutral"}>
                            {SNAP_KIND_LABEL[ep.snapKind || ""] || ep.snapKind || "精确"}
                            {ep.snapShiftMs ? ` ${ep.snapShiftMs > 0 ? "+" : ""}${ep.snapShiftMs}ms` : ""}
                          </Badge>
                          {ep.dialogueProtected && <Badge tone="success">对白保护</Badge>}
                          {ep.tailMerged && <Badge tone="warning">尾集合并</Badge>}
                        </div>
                      ),
                    },
                    {
                      key: "state",
                      title: "状态",
                      width: 95,
                      render: (ep) => (
                        <Badge tone={ep.state === "预检通过" ? "success" : ep.state === "已保护微调" ? "info" : "warning"}>
                          {ep.state}
                        </Badge>
                      ),
                    },
                    {
                      key: "reason",
                      title: "卡点说明",
                      render: (ep) => <span className={clsx("hh-muted hh-xs")}>{ep.reason}</span>,
                    },
                  ]}
                />
              </Panel>
            </>
          ) : (
            <Panel>
              <EmptyState
                cat
                title="选择任一分集模式并预览切点"
                description="支持按集数均分、按单集时长、按手动标记点、按剧本章节及按公司模板 5 种完全自由分集模式。点击左侧「预览自由分集计划」立即查看每集起止时间与卡点！"
              />
            </Panel>
          )}
        </>
      }
    />
  );
}
