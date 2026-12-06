import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  Clock,
  Film,
  FolderX,
  Layers,
  Play,
  RefreshCw,
  Sparkles,
  Square,
  Users,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { useInterval } from "@/core/hooks";
import {
  Alert,
  Badge,
  Button,
  Card,
  Checkbox,
  EmptyState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  StatCard,
  Table,
  Tabs,
  Tag,
  toast,
} from "@/ui";
import { Remote831Bar } from "./Remote831Bar";
import {
  formatMinutesSeconds,
  useScriptStore,
  type BatchDurationSummary,
  type ChapterAnalysisRow,
  type MaterialChapterRow,
  type PersonAssignmentGroup,
  type RemoteMaterialJob,
  type RemoteMaterialOptions,
  type RemoteModelField,
  type RemoteSegmentJob,
  type RemoteSegmentOptions,
  type SegmentChapterRow,
} from "./scriptStore";
import s from "./script.module.css";

const MPP_PRESETS = [30, 35, 45, 60];
type MainTab = "duration" | "segment" | "material";

export default function BatchAnalysis({ tool }: ToolPageProps) {
  const session = useScriptStore((st) => st.remoteSession);
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const meta = useScriptStore((st) => st.meta);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedTemplateId = useScriptStore((st) => st.selectedTemplateId);
  const setSelectedTemplateId = useScriptStore((st) => st.setSelectedTemplateId);
  const analysisMpp = useScriptStore((st) => st.analysisMpp);
  const setAnalysisMpp = useScriptStore((st) => st.setAnalysisMpp);
  const sum = useScriptStore((st) => st.analysisResult);
  const setAnalysisResult = useScriptStore((st) => st.setAnalysisResult);

  const [mainTab, setMainTab] = useState<MainTab>("duration");

  // --- Tab 1: Duration Analysis ---
  const [startChapter, setStartChapter] = useState("");
  const [endChapter, setEndChapter] = useState("");
  const [runningDuration, setRunningDuration] = useState(false);
  const [durationSubTab, setDurationSubTab] = useState<"groups" | "chapters">("groups");

  // --- Tab 2: Segment Storyboard Analysis (/api/ai/chapter/shotRecord) ---
  const [segOpts, setSegOpts] = useState<RemoteSegmentOptions | null>(null);
  const [segLoading, setSegLoading] = useState(false);
  const [segPromptId, setSegPromptId] = useState("");
  const [segModelId, setSegModelId] = useState("");
  const [segSupplierId, setSegSupplierId] = useState("");
  const [segFields, setSegFields] = useState<RemoteModelField[]>([]);
  const [segForce, setSegForce] = useState(false);
  const [segJob, setSegJob] = useState<RemoteSegmentJob | null>(null);
  const [segStarting, setSegStarting] = useState(false);

  // --- Tab 3: Batch Extract Material (<=5 chapters, /api/ai/chapter/batchExtractMaterial) ---
  const [matOpts, setMatOpts] = useState<RemoteMaterialOptions | null>(null);
  const [matLoading, setMatLoading] = useState(false);
  const [matPromptId, setMatPromptId] = useState("");
  const [matModelId, setMatModelId] = useState("");
  const [matSupplierId, setMatSupplierId] = useState("");
  const [matJob, setMatJob] = useState<RemoteMaterialJob | null>(null);
  const [matStarting, setMatStarting] = useState<"" | "next-five" | "all">("");

  useEffect(() => {
    void loadMeta();
  }, [loadMeta]);

  // --- Load Segment Options & Dynamic Fields ---
  const loadSegmentFields = useCallback(async (pid: string) => {
    if (!pid) {
      setSegFields([]);
      return;
    }
    try {
      const res = await api.get<{ fields: RemoteModelField[] }>(
        `/api/v1/831/remote/analysis/segment/prompt-fields${qs({ promptId: pid })}`
      );
      setSegFields(res.fields || []);
    } catch {
      setSegFields([]);
    }
  }, []);

  const loadSegmentOptions = useCallback(
    async (cid: string) => {
      if (!cid) return;
      setSegLoading(true);
      try {
        const res = await api.get<{ options: RemoteSegmentOptions }>(
          `/api/v1/831/remote/analysis/segment/options${qs({ creationId: cid })}`
        );
        const o = res.options || null;
        setSegOpts(o);
        if (o) {
          const p0 = o.prompts[0]?.id || "";
          const m0 = o.models[0]?.id || "";
          const s0 = o.suppliers.find((x) => x.modelId === m0)?.supplierId || o.suppliers[0]?.supplierId || "";
          setSegPromptId(p0);
          setSegModelId(m0);
          setSegSupplierId(s0);
          if (p0) void loadSegmentFields(p0);
        }
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setSegLoading(false);
      }
    },
    [loadSegmentFields]
  );

  const loadMaterialOptions = useCallback(async (cid: string) => {
    if (!cid) return;
    setMatLoading(true);
    try {
      const res = await api.get<{ options: RemoteMaterialOptions }>(
        `/api/v1/831/remote/analysis/material/options${qs({ creationId: cid })}`
      );
      const o = res.options || null;
      setMatOpts(o);
      if (o) {
        setMatPromptId(o.prompts[0]?.id || "");
        const m0 = o.models[0]?.id || "";
        setMatModelId(m0);
        setMatSupplierId(o.suppliers.find((x) => x.modelId === m0)?.supplierId || o.suppliers[0]?.supplierId || "");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setMatLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!creationId || !session?.connected) return;
    if (mainTab === "segment") void loadSegmentOptions(creationId);
    if (mainTab === "material") void loadMaterialOptions(creationId);
  }, [mainTab, creationId, session?.connected, loadSegmentOptions, loadMaterialOptions]);

  // Poll segment & material background jobs
  useInterval(
    async () => {
      if (!segJob?.id) return;
      try {
        const res = await api.get<{ job: RemoteSegmentJob }>(
          `/api/v1/831/remote/analysis/segment/status${qs({ jobId: segJob.id })}`
        );
        if (res.job) setSegJob(res.job);
      } catch {
        // ignore transient
      }
    },
    segJob?.state === "running" ? 2000 : null
  );

  useInterval(
    async () => {
      if (!matJob?.id) return;
      try {
        const res = await api.get<{ job: RemoteMaterialJob }>(
          `/api/v1/831/remote/analysis/material/status${qs({ jobId: matJob.id })}`
        );
        if (res.job) setMatJob(res.job);
      } catch {
        // ignore transient
      }
    },
    matJob?.state === "running" ? 2000 : null
  );

  const runDurationAnalysis = async () => {
    if (!creationId) {
      toast.warning("请先在上方登录 831 并选择真实作品");
      return;
    }
    setRunningDuration(true);
    try {
      const mpp = Math.max(5, Math.min(240, Number(analysisMpp || 30)));
      setAnalysisMpp(mpp);
      const res = await api.post<{ summary: BatchDurationSummary }>("/api/v1/831/remote/analysis/duration", {
        creationId,
        templateId: selectedTemplateId,
        minutesPerPerson: mpp,
        startChapter: startChapter.trim() || undefined,
        endChapter: endChapter.trim() || undefined,
      });
      setAnalysisResult(res.summary);
      toast.success(`6路并发统计完成：总长 ${res.summary.formattedTotal}，分为 ${(res.summary.groups || []).length} 组`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunningDuration(false);
    }
  };

  const startSegmentJob = async () => {
    if (!creationId) return toast.warning("请先选择 831 作品");
    setSegStarting(true);
    try {
      const res = await api.post<{ job: RemoteSegmentJob }>("/api/v1/831/remote/analysis/segment/start", {
        creationId,
        promptId: segPromptId,
        modelId: segModelId,
        supplierId: segSupplierId,
        modelFields: segFields,
        force: segForce,
      });
      setSegJob(res.job);
      toast.success("已启动片段管理一键分镜分析任务");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSegStarting(false);
    }
  };

  const stopSegmentJob = async () => {
    if (!segJob?.id) return;
    try {
      const res = await api.post<{ job: RemoteSegmentJob }>("/api/v1/831/remote/analysis/segment/stop", { jobId: segJob.id });
      setSegJob(res.job);
      toast.info("已停止后续分镜分析提交");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const startMaterialJob = async (mode: "next-five" | "all") => {
    if (!creationId) return toast.warning("请先选择 831 作品");
    setMatStarting(mode);
    try {
      const res = await api.post<{ job: RemoteMaterialJob }>("/api/v1/831/remote/analysis/material/start", {
        creationId,
        promptId: matPromptId,
        modelId: matModelId,
        supplierId: matSupplierId,
        mode,
      });
      setMatJob(res.job);
      toast.success(mode === "next-five" ? "已启动接下来 5 章批量提取人设" : "已启动全剧自动按每批 5 章提取人设");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setMatStarting("");
    }
  };

  const stopMaterialJob = async () => {
    if (!matJob?.id) return;
    try {
      const res = await api.post<{ job: RemoteMaterialJob }>("/api/v1/831/remote/analysis/material/stop", { jobId: matJob.id });
      setMatJob(res.job);
      toast.info("将在当前批次结束后停止");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const templateOptions = (meta?.templates || [{ id: "831-general-7.2", name: "通用831专用分镜7.2版", supported: true }]).map((t) => ({
    value: t.id,
    label: `${t.name}${t.supported ? "（已适配）" : "（暂不支持）"}`,
  }));

  const segRows = segJob?.chapters || segOpts?.chapters || [];
  const matRows = matJob?.chapters || matOpts?.chapters || [];

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="三合一真实 831 批量分析中心：6 路并发时长统计与分组 / 片段管理一键分镜分析 / 剧本信息每批 ≤5 章批量提人设"
      />

      <Remote831Bar />

      <div className="hh-col hh-gap-4">
        <Tabs<MainTab>
          value={mainTab}
          onChange={setMainTab}
          items={[
            { value: "duration", label: "真实时长统计与分组", icon: <Clock size={14} /> },
            { value: "segment", label: "片段管理一键分镜分析", icon: <Layers size={14} /> },
            { value: "material", label: "每批 5 章批量提人设", icon: <Sparkles size={14} /> },
          ]}
        />

        {/* ==================== Tab 1: 真实时长统计与 30min 分组 ==================== */}
        {mainTab === "duration" && (
          <div className="hh-col hh-gap-4">
            <Panel
              title="6 路并发拉取真实 831 分镜并统计总长"
              subtitle="自动补拉 /api/ai/chapter/shotRecordList 恢复被截断的末秒，仅放行 831-general-7.2 模板"
              footer={
                <div className={s.actionRow} style={{ width: "100%" }}>
                  <div className={s.chips}>
                    <span className="hh-small hh-subtle" style={{ alignSelf: "center" }}>常用每人时长：</span>
                    {MPP_PRESETS.map((m) => (
                      <Tag key={m} active={analysisMpp === m} onClick={() => setAnalysisMpp(m)}>{m} 分钟</Tag>
                    ))}
                  </div>
                  <Button variant="primary" icon={<Play />} loading={runningDuration} onClick={runDurationAnalysis}>
                    从 w2.831xz.com 实时统计总长与分组
                  </Button>
                </div>
              }
            >
              <div className={s.formGrid}>
                <Field label="分镜模板（强校验）" required>
                  <Select value={selectedTemplateId} onChange={(e) => setSelectedTemplateId(e.target.value)} options={templateOptions} />
                </Field>
                <Field label="每人分配分钟数">
                  <Input type="number" min={5} max={240} value={analysisMpp} onChange={(e) => setAnalysisMpp(Number(e.target.value || 30))} />
                </Field>
                <Field label="起始章节（可选）">
                  <Input value={startChapter} onChange={(e) => setStartChapter(e.target.value)} placeholder="留空从首章开始" />
                </Field>
                <Field label="结束章节（可选）">
                  <Input value={endChapter} onChange={(e) => setEndChapter(e.target.value)} placeholder="留空至末章结束" />
                </Field>
              </div>
            </Panel>

            {sum ? (
              <>
                <div className={s.statGrid}>
                  <StatCard label="全剧已识别总时长" value={sum.formattedTotal} icon={<Clock />} hint={`合计 ${sum.totalSeconds} 秒`} />
                  <StatCard label="已计时 / 总镜头" value={`${sum.knownShots} / ${sum.totalShots}`} icon={<Film />} hint={`缺秒待核对：${sum.missingShots} 镜`} />
                  <StatCard label="空分镜章节数" value={(sum.emptyChapters || []).length} icon={<FolderX />} hint={(sum.emptyChapters || []).length ? sum.emptyChapters.join("、") : "无空章"} />
                  <StatCard label="连续不重叠分组" value={(sum.groups || []).length} unit="组" icon={<Users />} hint={`按每人 ${sum.minutesPerPerson} 分钟划分`} />
                </div>

                {(sum.pendingReviewNotes || []).length > 0 && (
                  <Alert tone="warning" title="待人工核对清单（绝不捏造缺失时长）" icon={<AlertTriangle />}>
                    <ul className={s.reviewList}>
                      {sum.pendingReviewNotes.map((note, idx) => <li key={idx}>{note}</li>)}
                    </ul>
                  </Alert>
                )}

                <Tabs
                  value={durationSubTab}
                  onChange={setDurationSubTab}
                  items={[
                    { value: "groups", label: "120/150/180 里程碑与人员分组", count: (sum.groups || []).length },
                    { value: "chapters", label: "分章时长明细", count: (sum.chapters || []).length },
                  ]}
                />

                {durationSubTab === "groups" ? (
                  <div className="hh-col hh-gap-4">
                    <div className={s.milestoneGrid}>
                      {(sum.targets || []).map((tg) => (
                        <Card key={tg.minutes} padding="default">
                          <div className="hh-between" style={{ marginBottom: 8 }}>
                            <span className="hh-strong hh-row" style={{ gap: 6 }}><Clock size={15} /> {tg.minutes} 分钟里程碑</span>
                            <Badge tone={tg.status === "short" ? "warning" : "success"} dot>
                              {tg.status === "short" ? "未满" : tg.status === "exact" ? "刚好达标" : "已达标"}
                            </Badge>
                          </div>
                          <p className="hh-small hh-muted" style={{ lineHeight: 1.6 }}>{tg.description}</p>
                        </Card>
                      ))}
                    </div>

                    <Panel title={`每人约 ${sum.minutesPerPerson} 分钟连续不重叠分组表`} flush>
                      <Table<PersonAssignmentGroup>
                        flush
                        data={sum.groups || []}
                        rowKey={(g) => g.groupIndex}
                        columns={[
                          { key: "assigneeLabel", title: "组别", width: 110, render: (g) => <span className="hh-strong">{g.assigneeLabel}</span> },
                          { key: "startChapter", title: "起始章节" },
                          { key: "endChapter", title: "结束章节" },
                          { key: "chapterCount", title: "有效章数", width: 100, numeric: true, render: (g) => `${g.chapterCount} 章` },
                          { key: "seconds", title: "组内总时长", width: 170, numeric: true, render: (g) => <span className={s.code}>{g.formattedTime}</span> },
                          { key: "uncertain", title: "状态", width: 120, render: (g) => <Badge tone={g.uncertain ? "warning" : "success"} dot>{g.uncertain ? "含待核对" : "完整可靠"}</Badge> },
                        ]}
                      />
                    </Panel>
                  </div>
                ) : (
                  <Panel title="分章时长与累计明细" flush>
                    <Table<ChapterAnalysisRow>
                      flush
                      compact
                      data={sum.chapters || []}
                      rowKey={(r, i) => r.chapterId || i}
                      columns={[
                        { key: "title", title: "章节名称", render: (r) => <span className="hh-strong">{r.title}</span> },
                        { key: "shots", title: "镜头数", width: 90, numeric: true, render: (r) => `${(r.shots || []).length} 镜` },
                        { key: "seconds", title: "本章时长", width: 120, numeric: true, render: (r) => formatMinutesSeconds(r.seconds) },
                        { key: "cumulativeSeconds", title: "累计时长", width: 120, numeric: true, render: (r) => formatMinutesSeconds(r.cumulativeSeconds) },
                        { key: "missingCount", title: "缺秒镜头", width: 90, numeric: true, render: (r) => (r.missingCount > 0 ? <span className="hh-warning hh-strong">{r.missingCount}</span> : "0") },
                      ]}
                    />
                  </Panel>
                )}
              </>
            ) : (
              <Panel>
                <EmptyState cat title="等待从 831 实时统计时长" description="连接 w2.831xz.com 选择作品后点击上方按钮，自动 6 路并发拉取真实分镜计算总长与分组" />
              </Panel>
            )}
          </div>
        )}

        {/* ==================== Tab 2: 片段管理一键分镜分析 ==================== */}
        {mainTab === "segment" && (
          <div className="hh-col hh-gap-4">
            <Panel
              title="片段管理一键分镜分析（/api/ai/chapter/shotRecord）"
              subtitle="读取 /api/modelDetail/getAll?type=3 与动态提示词参数，逐章轮询 shotAnalysisStatus 绝不并发重复扣费"
              actions={
                <Button size="sm" icon={<RefreshCw />} loading={segLoading} onClick={() => creationId && loadSegmentOptions(creationId)}>
                  重新识别章节与提示词
                </Button>
              }
              footer={
                <div className={s.actionRow} style={{ width: "100%" }}>
                  <Checkbox label="强制重跑已完成分镜的章节" checked={segForce} onChange={setSegForce} />
                  <div className={s.actionGroup}>
                    {segJob?.state === "running" && (
                      <Button variant="danger" icon={<Square />} onClick={stopSegmentJob}>停止分析</Button>
                    )}
                    <Button variant="primary" icon={<Play />} loading={segStarting} disabled={segJob?.state === "running"} onClick={startSegmentJob}>
                      一键开始批量分镜分析
                    </Button>
                  </div>
                </div>
              }
            >
              {segLoading && !segOpts ? (
                <LoadingBlock rows={3} label="正在加载 831 分镜分析提示词与模型…" />
              ) : (
                <div className="hh-col hh-gap-3">
                  <div className={s.formGrid}>
                    <Field label="分镜提示词模板 (type=3)" required>
                      <Select
                        value={segPromptId}
                        onChange={(e) => {
                          setSegPromptId(e.target.value);
                          void loadSegmentFields(e.target.value);
                        }}
                        options={(segOpts?.prompts || []).map((p) => ({ value: p.id, label: p.title }))}
                        placeholder="选择分镜提示词"
                      />
                    </Field>
                    <Field label="文本分析模型" required>
                      <Select
                        value={segModelId}
                        onChange={(e) => setSegModelId(e.target.value)}
                        options={(segOpts?.models || []).map((m) => ({ value: m.id, label: m.name }))}
                        placeholder="选择模型"
                      />
                    </Field>
                    <Field label="供应商通道" required>
                      <Select
                        value={segSupplierId}
                        onChange={(e) => setSegSupplierId(e.target.value)}
                        options={(segOpts?.suppliers || []).map((sp) => ({
                          value: sp.supplierId,
                          label: `${sp.supplierName}${sp.priceLabel ? ` (${sp.priceLabel})` : ""}`,
                        }))}
                        placeholder="选择供应商"
                      />
                    </Field>
                  </div>
                  {segFields.length > 0 && (
                    <div className={s.formGrid}>
                      {segFields.map((f, idx) => (
                        <Field key={f.id || idx} label={f.label || f.sign}>
                          <Input
                            value={f.content}
                            onChange={(e) => {
                              const next = [...segFields];
                              next[idx] = { ...f, content: e.target.value };
                              setSegFields(next);
                            }}
                            placeholder={f.placeholder || `填写 ${f.sign}`}
                          />
                        </Field>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </Panel>

            {segJob && (
              <Alert tone={segJob.state === "failed" ? "danger" : segJob.state === "completed" ? "success" : "info"} title={`任务状态：${segJob.state}`}>
                {segJob.message}
              </Alert>
            )}

            <Panel title={`章节分镜分析状态（共 ${segRows.length} 章）`} flush>
              <Table<SegmentChapterRow>
                flush
                compact
                data={segRows}
                rowKey={(r) => r.id}
                empty="请先连接 831 并点击「重新识别章节与提示词」"
                columns={[
                  { key: "title", title: "章节", render: (r) => <span className="hh-strong">{r.title}</span> },
                  { key: "wordCount", title: "字数", width: 100, numeric: true, render: (r) => `${r.wordCount} 字` },
                  {
                    key: "state",
                    title: "状态",
                    width: 140,
                    render: (r) => (
                      <Badge tone={r.state === "success" ? "success" : r.state === "running" ? "accent" : r.state === "failed" ? "danger" : "warning"} dot>
                        {r.status}
                      </Badge>
                    ),
                  },
                ]}
              />
            </Panel>
          </div>
        )}

        {/* ==================== Tab 3: 每批 <=5 章批量提人设 ==================== */}
        {mainTab === "material" && (
          <div className="hh-col hh-gap-4">
            <Panel
              title="剧本信息批量提取人设（每批严格 ≤5 章 · /api/ai/chapter/batchExtractMaterial）"
              subtitle="自动跳过已分析完成章节；存在排队/分析中章节时自动等待其完成后再提交下一批"
              actions={
                <Button size="sm" icon={<RefreshCw />} loading={matLoading} onClick={() => creationId && loadMaterialOptions(creationId)}>
                  刷新章节与提示词
                </Button>
              }
              footer={
                <div className={s.actionRow} style={{ width: "100%" }}>
                  <span className="hh-small hh-subtle">遵循 831 官网接口限制：每批最多提交 5 章</span>
                  <div className={s.actionGroup}>
                    {matJob?.state === "running" && (
                      <Button variant="danger" icon={<Square />} onClick={stopMaterialJob}>当前批完成后停止</Button>
                    )}
                    <Button icon={<Play />} loading={matStarting === "next-five"} disabled={matJob?.state === "running"} onClick={() => startMaterialJob("next-five")}>
                      分析接下来 5 章
                    </Button>
                    <Button variant="primary" icon={<Sparkles />} loading={matStarting === "all"} disabled={matJob?.state === "running"} onClick={() => startMaterialJob("all")}>
                      自动分批提取全部未完成章节
                    </Button>
                  </div>
                </div>
              }
            >
              {matLoading && !matOpts ? (
                <LoadingBlock rows={3} label="正在加载 831 提人设提示词（type=4）与模型…" />
              ) : (
                <div className={s.formGrid}>
                  <Field label="提人设提示词模板 (type=4)" required>
                    <Select
                      value={matPromptId}
                      onChange={(e) => setMatPromptId(e.target.value)}
                      options={(matOpts?.prompts || []).map((p) => ({ value: p.id, label: p.title }))}
                      placeholder="选择提示词"
                    />
                  </Field>
                  <Field label="文本模型" required>
                    <Select
                      value={matModelId}
                      onChange={(e) => setMatModelId(e.target.value)}
                      options={(matOpts?.models || []).map((m) => ({ value: m.id, label: m.name }))}
                      placeholder="选择模型"
                    />
                  </Field>
                  <Field label="供应商" required>
                    <Select
                      value={matSupplierId}
                      onChange={(e) => setMatSupplierId(e.target.value)}
                      options={(matOpts?.suppliers || []).map((sp) => ({
                        value: sp.supplierId,
                        label: `${sp.supplierName}${sp.priceLabel ? ` (${sp.priceLabel})` : ""}`,
                      }))}
                      placeholder="选择供应商"
                    />
                  </Field>
                </div>
              )}
            </Panel>

            {matJob && (
              <Alert tone={matJob.state === "failed" ? "danger" : matJob.state === "completed" ? "success" : "info"} title={`提取任务：${matJob.state}`}>
                {matJob.message}
              </Alert>
            )}

            <Panel title={`剧本章节人设提取状态（共 ${matRows.length} 章）`} flush>
              <Table<MaterialChapterRow>
                flush
                compact
                data={matRows}
                rowKey={(r) => r.id}
                empty="请先连接 831 并点击「刷新章节与提示词」"
                columns={[
                  { key: "title", title: "章节", render: (r) => <span className="hh-strong">{r.title}</span> },
                  { key: "wordCount", title: "字数", width: 100, numeric: true, render: (r) => `${r.wordCount} 字` },
                  {
                    key: "state",
                    title: "状态",
                    width: 140,
                    render: (r) => (
                      <Badge tone={r.state === "success" ? "success" : r.state === "running" || r.state === "queued" ? "accent" : r.state === "failed" ? "danger" : "neutral"} dot>
                        {r.status}
                      </Badge>
                    ),
                  },
                ]}
              />
            </Panel>
          </div>
        )}
      </div>
    </Page>
  );
}
