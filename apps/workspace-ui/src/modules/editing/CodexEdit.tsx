import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  Check,
  CheckCircle2,
  Cloud,
  Cpu,
  Flag,
  FlaskConical,
  GitCompareArrows,
  Music,
  Plus,
  Receipt,
  RefreshCw,
  Scissors,
  Settings2,
  Sparkles,
  Tag as TagIcon,
  Terminal,
  Trash2,
  Wand2,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { fmtPoints } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  PasswordInput,
  Select,
  Switch,
  Table,
  Tag,
  Textarea,
  Tooltip,
  confirm,
  toast,
} from "@/ui";
import { useEditStore } from "./editStore";
import {
  fmtUsToSec,
  rationalToUs,
  type CodexConnectionStatus,
  type CodexDriverMode,
  type CodexRunRecord,
  type EditProject,
} from "./editTypes";
import { SandboxBar } from "./SandboxBar";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const REVIEW_KIND_OPTIONS = [
  { value: "continuity", label: "连戏复核" },
  { value: "visual", label: "画面瑕疵" },
  { value: "cut", label: "待确认切点" },
];

const REVIEW_KIND_LABEL: Record<string, string> = {
  continuity: "连戏复核",
  visual: "画面瑕疵",
  cut: "待确认切点",
};

const DRIVER_MODE_OPTIONS = [
  { value: "auto", label: "自动优先 (CLI → 云端 API → 内置离线 NLE)" },
  { value: "cli", label: "强制本机 Codex CLI" },
  { value: "llm_api", label: "强制自有云端 LLM API" },
  { value: "builtin_nle", label: "内置离线中文 NLE 引擎（零配置秒回）" },
];

const PROVIDER_OPTIONS = [
  { value: "compatible", label: "OpenAI 兼容接口" },
  { value: "openai", label: "OpenAI" },
  { value: "deepseek", label: "DeepSeek" },
  { value: "claude", label: "Claude (Anthropic)" },
];

const DRIVER_LABEL: Record<string, string> = {
  cli: "本机 Codex CLI",
  llm_api: "云端 LLM API",
  builtin_nle: "内置离线中文 NLE",
};

const QUICK_CN_INSTRUCTIONS = [
  "收紧全片对白气口并自动铺设配乐与刀剑音效",
  "把全片播放速度加快到 1.15 倍",
  "切换画幅为 16:9 并防黑边缩放 105%",
  "添加叠化转场 500ms 并清洗双语字幕标点",
  "裁剪第 1 个镜头前 1 秒并保留完整对白",
  "撤销上一步",
];

const PRESETS = [
  { key: "rough_cut_preset", label: "一键节奏初剪", hint: "收紧气口 + 防黑边 105%", Icon: Zap },
  { key: "auto_bgm_sfx", label: "自动铺设 BGM 与音效", hint: "自动匹配全片配乐与重击音效", Icon: Music },
  { key: "auto_shot_size", label: "智能标注全片景别", hint: "自动识别特写/中景/全景", Icon: TagIcon },
  { key: "clean_captions", label: "双语字幕去标点清洗", hint: "去标点并将小数点转为点/point", Icon: Wand2 },
  { key: "simulate_fail", label: "模拟异常验证退款", hint: "验证失败时预扣积分 100% 原路秒退", Icon: FlaskConical },
] as const;

export default function CodexEdit({ tool }: ToolPageProps) {
  const projects = useEditStore((st) => st.projects);
  const activeProject = useEditStore((st) => st.activeProject);
  const codexStatus = useEditStore((st) => st.codexStatus);
  const loadProjects = useEditStore((st) => st.loadProjects);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const patchStore = useEditStore((st) => st.patch);

  const membership = useSession((st) => st.membership);
  const refreshMembership = useSession((st) => st.refreshMembership);
  const defaultByok = Boolean(membership?.user?.byokModeEnabled);

  const task = useEditTask();
  const [bootLoading, setBootLoading] = useState(!activeProject);
  const [bootError, setBootError] = useState<unknown>(null);

  const [prompt, setPrompt] = useState("");
  const [useByok, setUseByok] = useState(defaultByok);
  const [dryRun, setDryRun] = useState(false);

  // 三模连接配置与状态探测
  const [driverMode, setDriverMode] = useState<CodexDriverMode>("auto");
  const [showBridgeConfig, setShowBridgeConfig] = useState(false);
  const [cliPath, setCliPath] = useState("");
  const [apiProvider, setApiProvider] = useState("compatible");
  const [apiBaseUrl, setApiBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [apiModel, setApiModel] = useState("");
  const [probingStatus, setProbingStatus] = useState(false);
  const [latestRecord, setLatestRecord] = useState<CodexRunRecord | null>(null);

  // Duplicate resolution state
  const [dupFirstId, setDupFirstId] = useState("");
  const [dupAltId, setDupAltId] = useState("");
  const [dupKeep, setDupKeep] = useState<"first" | "alt">("first");
  const [dupEvidence, setDupEvidence] = useState("候选A人物拔剑眼神更凌厉、口型与原声重音严丝合缝，候选B末尾有轻微机位晃动");

  // Shot review form state
  const [srKind, setSrKind] = useState("continuity");
  const [srAtFrames, setSrAtFrames] = useState("30");
  const [srText, setSrText] = useState("");

  useEffect(() => {
    setUseByok(defaultByok);
  }, [defaultByok]);

  const probeCodexStatus = useCallback(
    async (opts?: { probeApi?: boolean; silent?: boolean }) => {
      setProbingStatus(true);
      try {
        const hasInline = Boolean(cliPath.trim() || apiKey.trim() || apiBaseUrl.trim() || apiModel.trim());
        let res: { ok: boolean; status: CodexConnectionStatus };
        if (hasInline) {
          res = await api<{ ok: boolean; status: CodexConnectionStatus }>("/api/v1/editing/codex/status", {
            method: "POST",
            body: {
              driverMode,
              cliPath: cliPath.trim() || undefined,
              provider: apiProvider,
              baseUrl: apiBaseUrl.trim() || undefined,
              apiKey: apiKey.trim() || undefined,
              model: apiModel.trim() || undefined,
              probeApi: Boolean(opts?.probeApi),
            },
          });
        } else {
          const qs = new URLSearchParams();
          qs.set("driverMode", driverMode);
          if (opts?.probeApi) qs.set("probeApi", "true");
          res = await api<{ ok: boolean; status: CodexConnectionStatus }>(`/api/v1/editing/codex/status?${qs.toString()}`);
        }
        if (res?.status) {
          patchStore({ codexStatus: res.status });
          if (!opts?.silent) {
            toast.success(
              `Codex 连通探测完成：当前驱动 ${DRIVER_LABEL[res.status.activeDriver] || res.status.activeDriver} (${res.status.latencyMs}ms)`
            );
          }
        }
      } catch (e: any) {
        if (!opts?.silent) {
          toast.error(e?.message || "探测 Codex 连通状态失败");
        }
      } finally {
        setProbingStatus(false);
      }
    },
    [driverMode, cliPath, apiProvider, apiBaseUrl, apiKey, apiModel, patchStore]
  );

  const reloadAll = useCallback(async () => {
    setBootError(null);
    setBootLoading(true);
    try {
      await Promise.all([loadProjects(), probeCodexStatus({ silent: true })]);
    } catch (e) {
      setBootError(e);
    } finally {
      setBootLoading(false);
    }
  }, [loadProjects, probeCodexStatus]);

  useEffect(() => {
    reloadAll();
  }, [reloadAll]);

  const tl = activeProject?.timeline || null;
  const videoClips = useMemo(() => (tl?.clips || []).filter((c) => c.track === "video"), [tl]);

  useEffect(() => {
    if (videoClips.length === 0) {
      setDupFirstId("");
      setDupAltId("");
      return;
    }
    setDupFirstId((prev) => (videoClips.some((c) => c.id === prev) ? prev : videoClips[1]?.id || videoClips[0].id));
    setDupAltId((prev) => (videoClips.some((c) => c.id === prev) ? prev : videoClips[2]?.id || videoClips[1]?.id || videoClips[0].id));
  }, [videoClips]);

  const switchProject = async (projectId: string) => {
    const res = await task.run("switch", "切换工程", () =>
      api<{ project: EditProject }>(`/api/v1/editing/projects/detail?projectId=${encodeURIComponent(projectId)}`)
    );
    if (res?.project) setActiveProject(res.project);
  };

  const runCodex = async (opts: { preset?: string; instruction?: string }, label: string) => {
    if (!activeProject) return;
    const res = await task.run(
      opts.preset ? `preset:${opts.preset}` : "prompt",
      label,
      async () => {
        try {
          return await api<{ project: EditProject; record: CodexRunRecord }>("/api/v1/editing/codex/execute", {
            method: "POST",
            body: {
              projectId: activeProject.id,
              preset: opts.preset,
              instruction: opts.instruction,
              useByok,
              driverMode,
              cliPath: cliPath.trim() || undefined,
              provider: apiProvider,
              baseUrl: apiBaseUrl.trim() || undefined,
              apiKey: apiKey.trim() || undefined,
              model: apiModel.trim() || undefined,
              dryRun,
            },
          });
        } finally {
          refreshMembership().catch(() => undefined);
        }
      },
      {
        success: (r) => {
          const drv = DRIVER_LABEL[r.record?.activeDriver || ""] || r.record?.activeDriver || "引擎";
          return `[${drv}] ${r.record?.replyText || r.record?.summary || "编排执行完成"}`;
        },
      }
    );
    if (res?.record) {
      setLatestRecord(res.record);
    }
    if (res?.project) {
      setActiveProject(res.project);
      if (opts.instruction) setPrompt("");
    } else {
      loadProjects().catch(() => undefined);
    }
  };

  const handleSubmitInstruction = (overrideInstruction?: string) => {
    const instruction = (overrideInstruction ?? prompt).trim();
    if (!instruction) return toast.warning("请输入自然语言剪辑指令");
    runCodex({ instruction }, dryRun ? "预览 Codex 剪辑动作" : "执行 Codex 中文剪辑指令");
  };

  const handleResolveDuplicate = async () => {
    if (!activeProject) return;
    const evidence = dupEvidence.trim();
    if (evidence.length < 12 || evidence.length > 350) {
      return toast.warning("取舍依据需在 12~350 字之间");
    }
    const keepClipId = dupKeep === "first" ? dupFirstId : dupAltId;
    const res = await task.run(
      "resolve-dup",
      "比对优选重复镜头",
      () =>
        api<{ project: EditProject; decision: { keptName: string; discardedName: string } }>("/api/v1/editing/codex/resolve-duplicate", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            firstClipId: dupFirstId,
            alternateClipId: dupAltId,
            keepClipId,
            evidence,
          },
        }),
      {
        success: (r) => `已保留「${r.decision?.keptName}」并移除重复候选「${r.decision?.discardedName}」`,
      }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const handleAddShotReview = async () => {
    if (!activeProject) return;
    const description = srText.trim();
    if (!description) return toast.warning("请填写换段或轴线复核说明");
    const res = await task.run(
      "sr-add",
      "添加复核标记",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/codex/shot-review", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            action: "add",
            kind: srKind,
            atFrames: Math.max(0, Number(srAtFrames || 0)),
            description,
          },
        }),
      { success: "已添加镜头复核标记" }
    );
    if (res?.project) {
      setActiveProject(res.project);
      setSrText("");
    }
  };

  const handleResolveShotReview = async (reviewId: string) => {
    if (!activeProject) return;
    const res = await task.run(
      `sr-resolve:${reviewId}`,
      "确认复核通过",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/codex/shot-review", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            action: "resolve",
            reviewId,
            decision: "resolved",
            evidence: "人工逐帧复核确认衔接顺畅",
          },
        }),
      { success: "该复核项已确认通过" }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const handleRemoveShotReview = async (reviewId: string) => {
    if (!activeProject) return;
    const ok = await confirm({ title: "移除这条复核标记？", message: "移除后将从时间线标记中删除。", danger: true });
    if (!ok) return;
    const res = await task.run(
      `sr-rm:${reviewId}`,
      "移除复核标记",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/codex/shot-review", {
          method: "POST",
          body: { projectId: activeProject.id, action: "remove", reviewId },
        }),
      { success: "已移除复核标记" }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const shotReviews = tl?.shotReviews || [];
  const codexLogs = activeProject?.codexLogs || [];
  const evidenceLen = dupEvidence.trim().length;
  const shownRecord = latestRecord || codexLogs[0] || null;

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="三模秒连（本机 Codex CLI / 自有云端 LLM API / 零配置离线中文 NLE 引擎），中文剪辑指令即连即回并支持失败 100% 退分"
        badge={
          <div className="hh-row hh-gap-1">
            {codexStatus && (
              <Badge tone={codexStatus.ready ? "success" : "warning"}>
                {DRIVER_LABEL[codexStatus.activeDriver] || codexStatus.activeDriver}
              </Badge>
            )}
            {tl && (
              <Badge tone="accent">
                {tl.name} · Rev #{tl.revision}
              </Badge>
            )}
            <Badge tone={useByok ? "success" : "info"}>{useByok ? "BYOK 零扣分" : "积分结算 · 8分/次"}</Badge>
          </div>
        }
        actions={
          <>
            {projects.length > 1 && activeProject && (
              <Select
                size="sm"
                style={{ width: 200 }}
                value={activeProject.id}
                onChange={(e) => switchProject(e.target.value)}
                options={projects.map((p) => ({ value: p.id, label: `${p.timeline.name} (Rev#${p.timeline.revision})` }))}
              />
            )}
            <Button size="sm" icon={<RefreshCw />} loading={probingStatus} onClick={() => probeCodexStatus({ probeApi: true })}>
              探测三模状态
            </Button>
            <Button size="sm" variant="soft" icon={<Scissors />} onClick={() => navigate("huahua-edit")}>
              打开 5 轨时间线
            </Button>
          </>
        }
      />

      <SandboxBar onChanged={reloadAll} />
      <TaskStatusPanel task={task} />

      {/* ============================================================ Codex 三模秒连连通状态面板 */}
      <Panel
        title="Codex 三模连通状态与驱动切换"
        icon={<Activity />}
        subtitle={
          codexStatus
            ? `当前激活：${DRIVER_LABEL[codexStatus.activeDriver] || codexStatus.activeDriver} · 探测耗时 ${codexStatus.latencyMs}ms`
            : "正在探测本机 CLI / 云端 API / 内置离线引擎…"
        }
        actions={
          <div className="hh-row hh-gap-2">
            <Button size="sm" variant="ghost" icon={<Settings2 />} onClick={() => setShowBridgeConfig((v) => !v)}>
              {showBridgeConfig ? "收起连接配置" : "自定义 CLI / LLM API"}
            </Button>
            <Button size="sm" variant="secondary" icon={<RefreshCw />} loading={probingStatus} onClick={() => probeCodexStatus({ probeApi: true })}>
              立即探测
            </Button>
          </div>
        }
      >
        <div className={s.formStack}>
          {/* 三模卡片总览 */}
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 10 }}>
            <Card variant={codexStatus?.activeDriver === "cli" ? "accent" : "inset"}>
              <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 4 }}>
                <span className="hh-row hh-gap-1 hh-strong hh-small">
                  <Terminal size={14} /> 模式 1 · 本机 Codex CLI
                </span>
                <Badge tone={codexStatus?.cliDetected ? "success" : "neutral"}>
                  {codexStatus?.cliDetected ? "已直连" : "未检测到"}
                </Badge>
              </div>
              <div className="hh-xs hh-muted">
                {codexStatus?.cliDetected
                  ? `${codexStatus.cliVersion || "ready"} (${codexStatus.cliPath || "PATH"})`
                  : codexStatus?.cliError || "本机未安装 codex CLI 时自动降级"}
              </div>
            </Card>

            <Card variant={codexStatus?.activeDriver === "llm_api" ? "accent" : "inset"}>
              <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 4 }}>
                <span className="hh-row hh-gap-1 hh-strong hh-small">
                  <Cloud size={14} /> 模式 2 · 自有云端 LLM API
                </span>
                <Badge tone={codexStatus?.apiConfigured && codexStatus?.apiReachable ? "success" : codexStatus?.apiConfigured ? "warning" : "neutral"}>
                  {codexStatus?.apiConfigured ? (codexStatus.apiReachable ? "已就绪" : "待核验") : "未配置"}
                </Badge>
              </div>
              <div className="hh-xs hh-muted">
                {codexStatus?.apiConfigured
                  ? `${codexStatus.apiProvider || "compatible"} · ${codexStatus.apiModel || "default"}${codexStatus.apiError ? ` (${codexStatus.apiError})` : ""}`
                  : "可随时填入任意 OpenAI / DeepSeek / Claude API Key"}
              </div>
            </Card>

            <Card variant={codexStatus?.activeDriver === "builtin_nle" ? "accent" : "inset"}>
              <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 4 }}>
                <span className="hh-row hh-gap-1 hh-strong hh-small">
                  <Cpu size={14} /> 模式 3 · 离线中文 NLE 兜底
                </span>
                <Badge tone="success">{codexStatus?.builtinReady !== false ? "永久就绪" : "待命"}</Badge>
              </div>
              <div className="hh-xs hh-muted">零配置、毫秒级即连即回，无需安装任何 CLI 或外部 Key，内置 14+ 类中文剪辑指令</div>
            </Card>
          </div>

          {codexStatus?.diagnosticMessage && (
            <Alert tone={codexStatus.ready ? "success" : "warning"} title={codexStatus.diagnosticMessage}>
              {codexStatus.recommendations && codexStatus.recommendations.length > 0 && (
                <div className="hh-xs hh-muted">{codexStatus.recommendations.join("；")}</div>
              )}
            </Alert>
          )}

          {/* 展开自定义驱动与 API 配置 */}
          {showBridgeConfig && (
            <Card variant="inset">
              <div className={s.formStack}>
                <FormGrid cols={3}>
                  <Field label="驱动路由模式">
                    <Select
                      size="sm"
                      value={driverMode}
                      options={DRIVER_MODE_OPTIONS}
                      onChange={(e) => setDriverMode(e.target.value as CodexDriverMode)}
                    />
                  </Field>
                  <Field label="云端 API 服务商">
                    <Select
                      size="sm"
                      value={apiProvider}
                      options={PROVIDER_OPTIONS}
                      onChange={(e) => setApiProvider(e.target.value)}
                    />
                  </Field>
                  <Field label="模型名称 (Model)">
                    <Input size="sm" value={apiModel} onChange={(e) => setApiModel(e.target.value)} placeholder="如 deepseek-chat / gpt-4o-mini" />
                  </Field>
                </FormGrid>
                <FormGrid cols={3}>
                  <Field label="API Base URL（可选）">
                    <Input size="sm" value={apiBaseUrl} onChange={(e) => setApiBaseUrl(e.target.value)} placeholder="https://api.deepseek.com/v1" />
                  </Field>
                  <Field label="API Key（仅随本次请求发送）">
                    <PasswordInput size="sm" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder="sk-..." />
                  </Field>
                  <Field label="本机 Codex CLI 路径（可选）">
                    <Input size="sm" value={cliPath} onChange={(e) => setCliPath(e.target.value)} placeholder="留空自动搜索 PATH" />
                  </Field>
                </FormGrid>
              </div>
            </Card>
          )}
        </div>
      </Panel>

      {bootLoading && !activeProject ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : bootError && !activeProject ? (
        <ErrorState error={bootError} onRetry={reloadAll} />
      ) : !activeProject || !tl ? (
        <Panel>
          <EmptyState
            cat
            title="当前没有绑定的剪辑工程"
            description="请先在花花剪辑中新建工程，或点击上方「初始化测试样片」自动创建演示工程。"
            action={
              <Button variant="primary" icon={<Scissors />} onClick={() => navigate("huahua-edit")}>
                前往花花剪辑
              </Button>
            }
          />
        </Panel>
      ) : (
        <div className={s.splitHost}>
          <div className={s.splitWide}>
            {/* -------------------------------------------------- Left Main Area */}
            <div className={s.splitCol}>
              <Panel
                title="中文自然语言剪辑编排 & 一键初剪预设"
                icon={<Sparkles />}
                subtitle="支持中文指令即连即回 · 预冻结 / 成功实结 / 失败 100% 退回"
              >
                <div className={s.formStack}>
                  <div className={s.chips}>
                    {PRESETS.map(({ key, label, hint, Icon }) => (
                      <Tooltip key={key} content={hint}>
                        <Button
                          size="sm"
                          variant={key === "simulate_fail" ? "ghost" : "secondary"}
                          icon={<Icon />}
                          loading={task.isBusy(`preset:${key}`)}
                          disabled={task.busy && !task.isBusy(`preset:${key}`)}
                          onClick={() => runCodex({ preset: key }, label)}
                        >
                          {label}
                        </Button>
                      </Tooltip>
                    ))}
                  </div>

                  <div className="hh-row hh-row-wrap hh-gap-2" style={{ alignItems: "center" }}>
                    <Input
                      className="hh-grow"
                      value={prompt}
                      onChange={(e) => setPrompt(e.target.value)}
                      placeholder="输入中文剪辑指令即连即回，例如：把整体节奏加快到 1.15 倍，或者切到 16:9 画幅并铺设古风配乐…"
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !e.shiftKey) {
                          e.preventDefault();
                          handleSubmitInstruction();
                        }
                      }}
                    />
                    <Switch label="仅预览(DryRun)" checked={dryRun} onChange={setDryRun} />
                    <Switch label="BYOK 零积分" checked={useByok} onChange={setUseByok} />
                    <Button variant="primary" icon={<Zap />} loading={task.isBusy("prompt")} onClick={() => handleSubmitInstruction()}>
                      {dryRun ? "预览动作" : "发送指令"}
                    </Button>
                  </div>

                  <div className="hh-col hh-gap-1">
                    <span className="hh-xs hh-muted">快捷中文指令（点击立即发送）：</span>
                    <div className={s.chips}>
                      {QUICK_CN_INSTRUCTIONS.map((cmd) => (
                        <Tag key={cmd} onClick={() => handleSubmitInstruction(cmd)}>
                          {cmd}
                        </Tag>
                      ))}
                    </div>
                  </div>

                  {/* 最新一次执行的结构化动作与时间线 Diff 回显 */}
                  {shownRecord && (shownRecord.plannedActions?.length || shownRecord.appliedDiff) && (
                    <Card variant="inset">
                      <div className="hh-col hh-gap-2">
                        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
                          <span className="hh-strong hh-small">最近一次智能执行回执</span>
                          <div className="hh-row hh-gap-1">
                            {shownRecord.activeDriver && (
                              <Badge tone="accent">{DRIVER_LABEL[shownRecord.activeDriver] || shownRecord.activeDriver}</Badge>
                            )}
                            {shownRecord.latencyMs !== undefined && <Badge>{shownRecord.latencyMs}ms</Badge>}
                          </div>
                        </div>
                        <div className="hh-small">{shownRecord.replyText || shownRecord.summary}</div>
                        {shownRecord.fallbackReason && <div className="hh-xs hh-muted">驱动说明：{shownRecord.fallbackReason}</div>}
                        {shownRecord.appliedDiff && (
                          <div className="hh-xs hh-mono hh-muted">
                            时间线变动：{shownRecord.appliedDiff.summaryText}（片段 {shownRecord.appliedDiff.beforeClipCount} →{" "}
                            {shownRecord.appliedDiff.afterClipCount}，画幅 {shownRecord.appliedDiff.beforeRatio} → {shownRecord.appliedDiff.afterRatio}，
                            Rev #{shownRecord.appliedDiff.beforeRevision} → #{shownRecord.appliedDiff.afterRevision}）
                          </div>
                        )}
                        {shownRecord.plannedActions && shownRecord.plannedActions.length > 0 && (
                          <div className={s.chips}>
                            {shownRecord.plannedActions.map((act, i) => (
                              <Badge key={`${act.type}-${i}`} tone={act.executed ? "success" : "info"}>
                                {act.description || act.type}
                              </Badge>
                            ))}
                          </div>
                        )}
                      </div>
                    </Card>
                  )}
                </div>
              </Panel>

              <Panel
                title="相邻重复候选镜头比对优选"
                icon={<GitCompareArrows />}
                subtitle="留存 12~350 字取舍依据，自动移除落选镜头并归档复核标记"
                footer={
                  <div className={s.actionsRow}>
                    <Button
                      variant="soft"
                      icon={<CheckCircle2 />}
                      loading={task.isBusy("resolve-dup")}
                      disabled={videoClips.length < 2}
                      onClick={handleResolveDuplicate}
                    >
                      执行优选并归档备选记录
                    </Button>
                  </div>
                }
              >
                {videoClips.length < 2 ? (
                  <EmptyState compact title="视频镜头不足 2 个" description="时间线中至少需要 2 个视频镜头才能执行重复镜头比对优选。" />
                ) : (
                  <div className={s.formStack}>
                    <FormGrid cols={3}>
                      <Field label="候选镜头 A">
                        <Select
                          value={dupFirstId}
                          onChange={(e) => setDupFirstId(e.target.value)}
                          options={videoClips.map((c, i) => ({ value: c.id, label: `#${i + 1} ${c.name} (${c.id})` }))}
                        />
                      </Field>
                      <Field label="相邻候选镜头 B">
                        <Select
                          value={dupAltId}
                          onChange={(e) => setDupAltId(e.target.value)}
                          options={videoClips.map((c, i) => ({ value: c.id, label: `#${i + 1} ${c.name} (${c.id})` }))}
                        />
                      </Field>
                      <Field label="决定保留版本">
                        <Select
                          value={dupKeep}
                          onChange={(e) => setDupKeep(e.target.value as "first" | "alt")}
                          options={[
                            { value: "first", label: "保留候选 A (移除 B)" },
                            { value: "alt", label: "保留候选 B (移除 A)" },
                          ]}
                        />
                      </Field>
                    </FormGrid>
                    <Field
                      label="画面与原声比对取舍依据"
                      required
                      hint={`当前 ${evidenceLen} 字（必填 12~350 字）`}
                      error={evidenceLen > 0 && (evidenceLen < 12 || evidenceLen > 350) ? "请输入 12~350 字之间的比对依据" : undefined}
                    >
                      <Textarea rows={2} value={dupEvidence} onChange={(e) => setDupEvidence(e.target.value)} />
                    </Field>
                  </div>
                )}
              </Panel>

              <Panel title="镜头换段复核标记" icon={<Flag />} subtitle={`共 ${shotReviews.length} 项`} flush>
                <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                  <div className="hh-row hh-row-wrap hh-gap-2">
                    <Select size="sm" style={{ width: 126 }} value={srKind} onChange={(e) => setSrKind(e.target.value)} options={REVIEW_KIND_OPTIONS} />
                    <Input
                      size="sm"
                      type="number"
                      min={0}
                      className={s.inlineNumSm}
                      value={srAtFrames}
                      onChange={(e) => setSrAtFrames(e.target.value)}
                      placeholder="帧位置"
                    />
                    <Input
                      size="sm"
                      className="hh-grow"
                      value={srText}
                      onChange={(e) => setSrText(e.target.value)}
                      placeholder="填写换段或轴线复核说明…"
                      onKeyDown={(e) => {
                        if (e.key === "Enter") handleAddShotReview();
                      }}
                    />
                    <Button size="sm" icon={<Plus />} loading={task.isBusy("sr-add")} onClick={handleAddShotReview}>
                      打标
                    </Button>
                  </div>
                </div>
                <Table
                  flush
                  compact
                  data={shotReviews}
                  rowKey={(r) => r.id}
                  empty="暂无待复核镜头标记"
                  columns={[
                    {
                      key: "at",
                      title: "位置",
                      width: 82,
                      numeric: true,
                      render: (r) => <span className="hh-mono">{fmtUsToSec(rationalToUs(r.at))}</span>,
                    },
                    {
                      key: "kind",
                      title: "类型",
                      width: 96,
                      render: (r) => <Badge>{REVIEW_KIND_LABEL[r.kind] || r.kind}</Badge>,
                    },
                    {
                      key: "text",
                      title: "复核说明",
                      render: (r) => (
                        <div>
                          <div>{r.text}</div>
                          {r.evidence && <div className="hh-xs hh-muted">依据：{r.evidence}</div>}
                        </div>
                      ),
                    },
                    {
                      key: "status",
                      title: "状态",
                      width: 90,
                      render: (r) => (r.decision ? <Badge tone="success">{r.decision}</Badge> : <Badge tone="warning">待复核</Badge>),
                    },
                    {
                      key: "act",
                      title: "操作",
                      width: 150,
                      render: (r) => (
                        <div className="hh-row hh-gap-1">
                          {!r.decision && (
                            <Button size="sm" variant="soft" icon={<Check />} loading={task.isBusy(`sr-resolve:${r.id}`)} onClick={() => handleResolveShotReview(r.id)}>
                              通过
                            </Button>
                          )}
                          <Button size="sm" variant="ghost" icon={<Trash2 />} onClick={() => handleRemoveShotReview(r.id)}>
                            移除
                          </Button>
                        </div>
                      ),
                    },
                  ]}
                />
              </Panel>
            </div>

            {/* -------------------------------------------------- Right Receipt Log */}
            <div className={s.splitCol}>
              <Panel title="算力结算与驱动回执流水" icon={<Receipt />} subtitle={`${codexLogs.length} 条`} flush>
                {codexLogs.length === 0 ? (
                  <EmptyState compact title="暂无回执流水" description="执行任一 Codex 指令后，将在此查看驱动路由、预冻结、实扣与退回记录。" />
                ) : (
                  <div className={s.listCol} style={{ maxHeight: 620, overflowY: "auto" }}>
                    {codexLogs.map((l) => (
                      <div key={l.id} className={s.logItem}>
                        <div className="hh-row hh-between hh-gap-2">
                          <span className="hh-strong hh-small hh-ellipsis">{l.instruction}</span>
                          <Badge tone={l.status === "refunded" ? "danger" : l.status === "byok_free" ? "info" : "success"}>
                            {l.status === "refunded" ? "已退款" : l.status === "byok_free" ? "BYOK 免扣" : "已实结"}
                          </Badge>
                        </div>
                        <div className="hh-xs hh-muted">{l.replyText || l.summary}</div>
                        <div className="hh-row hh-between hh-gap-2">
                          <span className="hh-xs hh-subtle hh-mono">
                            实扣 {fmtPoints(l.chargedMicros)} 积分 · 退回 {fmtPoints(l.refundedMicros)} 积分
                          </span>
                          {l.activeDriver && <Badge>{DRIVER_LABEL[l.activeDriver] || l.activeDriver}</Badge>}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </Panel>
            </div>
          </div>
        </div>
      )}
    </Page>
  );
}
