import { useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCircle2,
  Film,
  FlaskConical,
  Globe,
  ListOrdered,
  Palette,
  Scissors,
  Search,
  Sparkles,
  Subtitles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Page,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Table,
  Tabs,
  Textarea,
  Tooltip,
  toast,
} from "@/ui";
import { DOMESTIC_SCRIPT, OVERSEAS_SCRIPT, useEditStore } from "./editStore";
import {
  RATIO_OPTIONS,
  fmtMsToSrtTime,
  resolveCanvasDimensions,
  type EditProject,
  type SubtitleStyleConfig,
} from "./editTypes";
import { SandboxBar } from "./SandboxBar";
import { SandboxPathInput } from "./SandboxPathInput";
import { SubtitleStyleStudio } from "./SubtitleStyleStudio";
import { TaskStatusPanel } from "./TaskStatusPanel";
import { useEditTask } from "./useEditTask";
import s from "./editing.module.css";

const DEFAULT_TITLES = {
  domestic: "风雪破庙_第04集粗剪",
  overseas: "FrostCrown_Ep04_双语粗剪",
} as const;

function buildSrtFromAlignedItems(items: any[], field: "textZh" | "textEn"): string {
  const blocks: string[] = [];
  let idx = 1;
  for (const it of items || []) {
    const text = String(it?.[field] || "").trim();
    if (!text) continue;
    const st = Number(it.startMs || 0);
    const ed = Math.max(st + 400, Number(it.endMs || st + 1500));
    blocks.push(`${idx}\n${fmtMsToSrtTime(st)} --> ${fmtMsToSrtTime(ed)}\n${text}`);
    idx++;
  }
  return blocks.join("\n\n");
}

export default function DramaRoughCut({ tool }: ToolPageProps) {
  const roughCut = useEditStore((st) => st.roughCut);
  const styleConfig = useEditStore((st) => st.subtitleStyleConfig);
  const setStyleConfig = useEditStore((st) => st.setSubtitleStyleConfig);
  const activeProject = useEditStore((st) => st.activeProject);
  const patchStore = useEditStore((st) => st.patch);
  const setActiveProject = useEditStore((st) => st.setActiveProject);
  const refreshMembership = useSession((st) => st.refreshMembership);

  const task = useEditTask();

  const mode = roughCut.mode || "domestic";
  const sess = roughCut.session;

  const [viewTab, setViewTab] = useState<"roughcut" | "subtitles">("roughcut");
  const [title, setTitle] = useState<string>(DEFAULT_TITLES[mode]);
  const [mediaDir, setMediaDir] = useState("media");
  const [ratio, setRatio] = useState(styleConfig.aspectRatio || "9:16");
  const [reviewEdits, setReviewEdits] = useState<Record<string, { startMs: string; endMs: string }>>({});
  const [injectedZhSrt, setInjectedZhSrt] = useState<string | undefined>(undefined);
  const [injectedEnSrt, setInjectedEnSrt] = useState<string | undefined>(undefined);

  useEffect(() => {
    if (styleConfig.aspectRatio && styleConfig.aspectRatio !== ratio) {
      setRatio(styleConfig.aspectRatio);
    }
  }, [styleConfig.aspectRatio]);

  const unresolvedReviews = useMemo(() => (sess?.reviewItems || []).filter((r: any) => !r.resolved), [sess]);

  useEffect(() => {
    if (!unresolvedReviews.length) return;
    setReviewEdits((prev) => {
      const next = { ...prev };
      unresolvedReviews.forEach((r: any, idx: number) => {
        if (!next[r.id]) {
          const st = Number(r.suggestedMs || 2200) + idx * 1500;
          next[r.id] = { startMs: String(st), endMs: String(st + 1200) };
        }
      });
      return next;
    });
  }, [unresolvedReviews]);

  const switchMode = (nextMode: "domestic" | "overseas") => {
    if (nextMode === mode) return;
    patchStore({
      roughCut: {
        ...roughCut,
        mode: nextMode,
        scriptText: nextMode === "overseas" ? OVERSEAS_SCRIPT : DOMESTIC_SCRIPT,
      },
    });
    setTitle(DEFAULT_TITLES[nextMode]);
  };

  const handleRatioChange = (nextRatio: string) => {
    setRatio(nextRatio);
    const dims =
      nextRatio === "custom"
        ? resolveCanvasDimensions("custom", styleConfig.canvasWidth, styleConfig.canvasHeight)
        : resolveCanvasDimensions(nextRatio);
    setStyleConfig({
      ...styleConfig,
      aspectRatio: dims.ratio,
      canvasWidth: dims.width,
      canvasHeight: dims.height,
    });
  };

  const setScriptText = (val: string) => {
    patchStore({ roughCut: { ...roughCut, scriptText: val } });
  };

  const executeRoughCut = async (inspectOnly: boolean, withAnomalyDemo: boolean) => {
    const payload: Record<string, any> = {
      mode,
      title: title.trim() || DEFAULT_TITLES[mode],
      mediaDir: mediaDir.trim() || "media",
      ratio,
      scriptText: roughCut.scriptText,
      inspectOnly,
    };
    if (withAnomalyDemo) {
      payload.asrCues = [
        { index: 1, startMs: 0, endMs: 2100, confidence: 0.96 },
        { index: 2, startMs: 1600, endMs: 3200, confidence: 0.91 },
      ];
    }

    const key = inspectOnly ? "inspect" : withAnomalyDemo ? "anomaly" : "run";
    const label = inspectOnly ? "预检章节与台词" : withAnomalyDemo ? "模拟 ASR 异常核验" : "执行 AI 粗剪对齐";

    const res = await task.run(
      key,
      label,
      async () => {
        const r = await api<any>("/api/v1/editing/roughcut/run", { method: "POST", body: payload });
        if (!inspectOnly) refreshMembership().catch(() => undefined);
        return r;
      },
      {
        success: (r) => (inspectOnly ? "章节自然排序与 7.2 台词预检完成" : `粗剪对齐完成 (${r.billingStatus || "已完成"})`),
      }
    );

    if (res?.session) {
      setReviewEdits({});
      patchStore({ roughCut: { ...roughCut, session: res.session } });
    }
  };

  const confirmReview = async (reviewId: string) => {
    if (!sess) return;
    const ed = reviewEdits[reviewId];
    const startMs = Number(ed?.startMs || 0);
    const endMs = Number(ed?.endMs || 1000);
    const res = await task.run(
      `fix:${reviewId}`,
      "核对放行异常台词",
      () =>
        api<any>("/api/v1/editing/roughcut/review-fix", {
          method: "POST",
          body: { sessionId: sess.id, reviewId, startMs, endMs },
        }),
      { success: "已核对确认并并入正式字幕轨" }
    );
    if (res?.session) {
      patchStore({ roughCut: { ...roughCut, session: res.session } });
    }
  };

  const transferToTimeline = async (alsoExport: boolean) => {
    if (!sess) return;
    const res = await task.run(
      alsoExport ? "transfer-export" : "transfer",
      "转入花花剪辑时间线",
      async () => {
        const transferred = await api<{ project?: EditProject; draftExport?: any }>("/api/v1/editing/roughcut/transfer", {
          method: "POST",
          body: { sessionId: sess.id, exportDraftDir: "" },
        });
        let finalProj = transferred.project;
        let finalExport = transferred.draftExport;
        // 将当前画幅比例与双行独立字幕样式写入新工程
        if (finalProj) {
          try {
            const styled = await api<{ project: EditProject }>("/api/v1/editing/projects/op", {
              method: "POST",
              body: {
                projectId: finalProj.id,
                op: "set_settings",
                ratio: styleConfig.aspectRatio,
                aspectRatio: styleConfig.aspectRatio,
                canvasWidth: styleConfig.canvasWidth,
                canvasHeight: styleConfig.canvasHeight,
                styleConfig,
              },
            });
            if (styled?.project) finalProj = styled.project;
          } catch {
            /* 保留已转入的工程 */
          }
          if (alsoExport) {
            const exported = await api<{ export: any }>("/api/v1/editing/projects/export-jianying", {
              method: "POST",
              body: {
                projectId: finalProj.id,
                draftName: finalProj.timeline?.name || title.trim() || DEFAULT_TITLES[mode],
                outputParentDir: "drafts",
                allowOverwrite: true,
                allowWhileRunning: false,
                aspectRatio: styleConfig.aspectRatio,
                canvasWidth: styleConfig.canvasWidth,
                canvasHeight: styleConfig.canvasHeight,
                styleConfig,
              },
            });
            if (exported?.export) finalExport = exported.export;
          }
        }
        return { project: finalProj, draftExport: finalExport };
      },
      {
        success: alsoExport
          ? `已生成帧精确时间线工程及剪映专业版草稿（${styleConfig.aspectRatio} · ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}），正在跳转花花剪辑`
          : "已生成帧精确时间线工程并同步双行字幕样式，正在跳转花花剪辑",
      }
    );
    if (res?.project) {
      setActiveProject(res.project);
      if (res.draftExport) patchStore({ lastExportDraft: res.draftExport });
      navigate("huahua-edit");
    }
  };

  const openAlignedInSubtitleStudio = () => {
    const items = sess?.alignedItems || [];
    if (items.length > 0) {
      const zhSrt = buildSrtFromAlignedItems(items, "textZh");
      const enSrt = buildSrtFromAlignedItems(items, "textEn");
      if (zhSrt) setInjectedZhSrt(zhSrt);
      if (enSrt) setInjectedEnSrt(enSrt);
      toast.success(`已将 ${items.length} 条粗剪对白载入双行字幕工作室`);
    }
    setViewTab("subtitles");
  };

  const saveStyleToActiveProject = async (cfg: SubtitleStyleConfig) => {
    setStyleConfig(cfg);
    if (!activeProject) {
      toast.success(`已保存画幅 ${cfg.aspectRatio} (${cfg.canvasWidth}×${cfg.canvasHeight}) 与双行独立样式，转入花花剪辑时自动生效`);
      return;
    }
    const res = await task.run(
      "sync-style",
      "同步样式到当前工程",
      () =>
        api<{ project: EditProject }>("/api/v1/editing/projects/op", {
          method: "POST",
          body: {
            projectId: activeProject.id,
            op: "set_settings",
            ratio: cfg.aspectRatio,
            aspectRatio: cfg.aspectRatio,
            canvasWidth: cfg.canvasWidth,
            canvasHeight: cfg.canvasHeight,
            styleConfig: cfg,
          },
        }),
      { success: `已将画幅与双行字幕样式同步到工程「${activeProject.timeline.name}」` }
    );
    if (res?.project) setActiveProject(res.project);
  };

  const alignedItems = sess?.alignedItems || [];
  const chapters: string[] = sess?.chapters || [];

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按自然章节顺序扫描素材、解析分镜或双语对照台词，自由配置画幅比例与双行独立高度字幕并导出剪映草稿"
        badge={
          <Badge tone="accent">
            {styleConfig.aspectRatio} · {styleConfig.canvasWidth}×{styleConfig.canvasHeight}
          </Badge>
        }
        actions={
          <Segmented
            value={mode}
            onChange={switchMode}
            items={[
              { value: "domestic", label: "普通短剧粗剪", icon: <Film size={14} /> },
              { value: "overseas", label: "海外漫剧双模", icon: <Globe size={14} /> },
            ]}
          />
        }
      />

      <SandboxBar />
      <TaskStatusPanel task={task} />

      <Tabs
        value={viewTab}
        onChange={setViewTab}
        items={[
          { value: "roughcut", label: "章节粗剪与台词对齐", icon: <Film size={14} />, count: alignedItems.length || undefined },
          { value: "subtitles", label: "自由画幅与双行字幕精排工作室", icon: <Palette size={14} /> },
        ]}
        trailing={
          viewTab === "roughcut" ? (
            <Button size="sm" variant="soft" icon={<Subtitles />} onClick={openAlignedInSubtitleStudio}>
              {alignedItems.length > 0 ? "导入当前对白到双行字幕工作室" : "打开自由画幅与双行字幕工作室"}
            </Button>
          ) : undefined
        }
      />

      {viewTab === "subtitles" ? (
        <SubtitleStyleStudio
          styleConfig={styleConfig}
          onStyleConfigChange={(next) => {
            setStyleConfig(next);
            setRatio(next.aspectRatio);
          }}
          projectId={activeProject?.id}
          onSaveToProject={saveStyleToActiveProject}
          onProjectApplied={(proj) => {
            if (proj) setActiveProject(proj);
          }}
          initialZhSrt={injectedZhSrt}
          initialEnSrt={injectedEnSrt}
          previewLine1Text={alignedItems[0]?.textZh || undefined}
          previewLine2Text={alignedItems[0]?.textEn || undefined}
          defaultMode={mode === "overseas" ? "bilingual" : "zh_only"}
        />
      ) : (
        <>
          <div className={s.splitHost}>
            <div className={s.splitWide}>
              {/* -------------------------------------------------- Left Config */}
              <Panel
                title={mode === "overseas" ? "海外漫剧双语粗剪配置" : "7.2 分镜剧本智能粗剪配置"}
                icon={mode === "overseas" ? <Globe /> : <Film />}
                subtitle={mode === "overseas" ? "英音中字 / 中英双语对照稿对齐" : "章节自然排序 + 7.2 分镜台词提取"}
                footer={
                  <div className="hh-row hh-row-wrap hh-between hh-gap-2">
                    <div className="hh-row hh-row-wrap hh-gap-2">
                      <Button size="sm" icon={<Search />} loading={task.isBusy("inspect")} onClick={() => executeRoughCut(true, false)}>
                        免费预检章节与台词
                      </Button>
                      <Tooltip content="模拟部分 ASR 缺失或重叠以验证待核对复核队列">
                        <Button size="sm" variant="ghost" icon={<FlaskConical />} loading={task.isBusy("anomaly")} onClick={() => executeRoughCut(false, true)}>
                          模拟 ASR 异常核验
                        </Button>
                      </Tooltip>
                    </div>
                    <Button variant="primary" icon={<Sparkles />} loading={task.isBusy("run")} onClick={() => executeRoughCut(false, false)}>
                      执行 AI 粗剪对齐 (15 积分)
                    </Button>
                  </div>
                }
              >
                <div className={s.formStack}>
                  <FormGrid cols={3}>
                    <Field label="剧集粗剪名称">
                      <Input value={title} onChange={(e) => setTitle(e.target.value)} />
                    </Field>
                    <Field label="章节素材目录" hint="自然章节排序">
                      <SandboxPathInput value={mediaDir} onChange={setMediaDir} />
                    </Field>
                    <Field label="自由目标画幅" hint={`当前 ${styleConfig.canvasWidth}×${styleConfig.canvasHeight}`}>
                      <Select value={ratio} onChange={(e) => handleRatioChange(e.target.value)} options={RATIO_OPTIONS} />
                    </Field>
                  </FormGrid>

                  <Field
                    label={mode === "overseas" ? "中英双语对照稿" : "7.2 分镜剧本原文"}
                    hint={
                      mode === "overseas"
                        ? "自动过滤 [On-screen text] 与动作括号，支持英文 | 中文双语行"
                        : "自动排除【屏幕字/道具字】与音效括号，提取纯角色对白"
                    }
                  >
                    <Textarea rows={7} value={roughCut.scriptText} onChange={(e) => setScriptText(e.target.value)} />
                  </Field>
                </div>
              </Panel>

              {/* -------------------------------------------------- Right Chapters & Transfer */}
              <Panel
                title="扫描章节自然排序结果"
                icon={<ListOrdered />}
                subtitle={chapters.length ? `${chapters.length} 个章节` : undefined}
                footer={
                  sess ? (
                    <div className="hh-col hh-gap-2">
                      <Button
                        variant="soft"
                        block
                        icon={<Scissors />}
                        iconRight={<ArrowRight />}
                        loading={task.isBusy("transfer-export")}
                        onClick={() => transferToTimeline(true)}
                      >
                        转入花花剪辑并导出剪映草稿
                      </Button>
                      <Button size="sm" variant="ghost" block loading={task.isBusy("transfer")} onClick={() => transferToTimeline(false)}>
                        仅转入花花剪辑时间线（携带当前画幅与双行字幕样式）
                      </Button>
                    </div>
                  ) : undefined
                }
              >
                <div className="hh-xs hh-muted" style={{ marginBottom: 10 }}>
                  主章（如 <code className="hh-mono">第4章</code>）严格排在续章（<code className="hh-mono">4-1</code>、<code className="hh-mono">4-2</code>、
                  <code className="hh-mono">4-10</code>）之前，<code className="hh-mono">-2</code> 排在 <code className="hh-mono">-10</code> 之前。
                </div>
                <div className="hh-xs hh-muted" style={{ marginBottom: 10 }}>
                  当前双行字幕预设：第一行 <code className="hh-mono">{styleConfig.line1.fontFamily} {styleConfig.line1.fontSize}pt (Y {styleConfig.line1.posY.toFixed(2)})</code> · 第二行{" "}
                  <code className="hh-mono">{styleConfig.line2.fontFamily} {styleConfig.line2.fontSize}pt (Y {styleConfig.line2.posY.toFixed(2)})</code>
                </div>
                {chapters.length > 0 ? (
                  <ol style={{ margin: 0, paddingLeft: 20, display: "flex", flexDirection: "column", gap: 6 }}>
                    {chapters.map((c, idx) => (
                      <li key={`${c}-${idx}`} className="hh-small hh-mono">
                        {c}
                      </li>
                    ))}
                  </ol>
                ) : (
                  <EmptyState compact title="尚未扫描章节" description="点击左侧「免费预检」或「执行 AI 粗剪」查看章节自然排序。" />
                )}
              </Panel>
            </div>
          </div>

          {/* -------------------------------------------------- Aligned & Review Results */}
          {sess && (
            <div className={s.splitHost}>
              <div className={s.splitHalf}>
                <Panel
                  title="已对齐字幕轴线"
                  icon={<CheckCircle2 />}
                  subtitle={`${alignedItems.length} 条`}
                  actions={
                    <Button size="sm" variant="ghost" icon={<Palette />} onClick={openAlignedInSubtitleStudio}>
                      精排双行高度与 ASS
                    </Button>
                  }
                  flush
                >
                  <Table
                    flush
                    compact
                    data={alignedItems}
                    rowKey={(a: any, i) => a.id || `${a.lineIndex}-${i}`}
                    empty="暂无已对齐项"
                    columns={[
                      { key: "line", title: "行号", width: 64, numeric: true, render: (a: any) => <span className="hh-mono">#{a.lineIndex}</span> },
                      { key: "speaker", title: "角色", width: 88, render: (a: any) => a.speaker || "—" },
                      {
                        key: "text",
                        title: "对白内容",
                        render: (a: any) => (
                          <div>
                            <div className="hh-strong">{a.textZh || ""}</div>
                            {a.textEn && <div className="hh-xs hh-muted">{a.textEn}</div>}
                          </div>
                        ),
                      },
                      {
                        key: "range",
                        title: "时间区间 (ms)",
                        width: 140,
                        numeric: true,
                        render: (a: any) => (
                          <span className="hh-mono">
                            {a.startMs} ~ {a.endMs}
                          </span>
                        ),
                      },
                    ]}
                  />
                </Panel>

                <Panel
                  title="待核对异常复核列表"
                  icon={<AlertTriangle />}
                  subtitle="绝不伪造重叠字幕"
                  actions={
                    <Badge tone={unresolvedReviews.length > 0 ? "warning" : "success"}>
                      {unresolvedReviews.length > 0 ? `待核对 ${unresolvedReviews.length} 条` : "全部精准对齐"}
                    </Badge>
                  }
                  flush
                >
                  {unresolvedReviews.length === 0 ? (
                    <div style={{ padding: 16 }}>
                      <Alert tone="success" title="无异常待核对项">
                        当前全部对白均已精准对齐，可以直接转入花花剪辑时间线或切到「自由画幅与双行字幕精排工作室」调整样式。
                      </Alert>
                    </div>
                  ) : (
                    <Table
                      flush
                      compact
                      data={unresolvedReviews}
                      rowKey={(r: any) => r.id}
                      columns={[
                        { key: "line", title: "行号", width: 58, numeric: true, render: (r: any) => <span className="hh-mono">#{r.lineIndex}</span> },
                        {
                          key: "detail",
                          title: "待核对台词 & 异常原因",
                          render: (r: any) => (
                            <div>
                              <div className="hh-strong">{r.textZh || r.textEn}</div>
                              <div className="hh-xs hh-warning" style={{ marginTop: 2 }}>
                                [{r.reasonCode}] {r.reasonDetail}
                              </div>
                            </div>
                          ),
                        },
                        {
                          key: "fix",
                          title: "人工指定毫秒并放行",
                          width: 220,
                          render: (r: any) => {
                            const ed = reviewEdits[r.id] || { startMs: String(r.suggestedMs || 2200), endMs: String(Number(r.suggestedMs || 2200) + 1200) };
                            return (
                              <div className="hh-row hh-gap-1">
                                <Input
                                  size="sm"
                                  type="number"
                                  style={{ width: 72 }}
                                  value={ed.startMs}
                                  onChange={(e) => setReviewEdits((prev) => ({ ...prev, [r.id]: { ...ed, startMs: e.target.value } }))}
                                />
                                <Input
                                  size="sm"
                                  type="number"
                                  style={{ width: 72 }}
                                  value={ed.endMs}
                                  onChange={(e) => setReviewEdits((prev) => ({ ...prev, [r.id]: { ...ed, endMs: e.target.value } }))}
                                />
                                <Button size="sm" variant="soft" icon={<Check />} loading={task.isBusy(`fix:${r.id}`)} onClick={() => confirmReview(r.id)}>
                                  确认
                                </Button>
                              </div>
                            );
                          },
                        },
                      ]}
                    />
                  )}
                </Panel>
              </div>
            </div>
          )}
        </>
      )}
    </Page>
  );
}
