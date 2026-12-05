import { useEffect, useState } from "react";
import { AlertTriangle, ChevronRight, Clock, Film, FolderX, Play, RefreshCw, Users } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  ErrorState,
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
import {
  formatMinutesSeconds,
  useScriptStore,
  type BatchDurationSummary,
  type ChapterAnalysisRow,
  type PersonAssignmentGroup,
} from "./scriptStore";
import s from "./script.module.css";

const MPP_PRESETS = [30, 35, 45, 60];

export default function BatchAnalysis({ tool }: ToolPageProps) {
  const meta = useScriptStore((st) => st.meta);
  const metaLoading = useScriptStore((st) => st.metaLoading);
  const metaError = useScriptStore((st) => st.metaError);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedProjectId = useScriptStore((st) => st.selectedProjectId);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);
  const selectedTemplateId = useScriptStore((st) => st.selectedTemplateId);
  const setSelectedTemplateId = useScriptStore((st) => st.setSelectedTemplateId);
  const analysisMpp = useScriptStore((st) => st.analysisMpp);
  const setAnalysisMpp = useScriptStore((st) => st.setAnalysisMpp);
  const sum = useScriptStore((st) => st.analysisResult);
  const setAnalysisResult = useScriptStore((st) => st.setAnalysisResult);

  const [startChapter, setStartChapter] = useState("");
  const [endChapter, setEndChapter] = useState("");
  const [running, setRunning] = useState(false);
  const [tab, setTab] = useState<"groups" | "chapters">("groups");

  useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  const runAnalysis = async () => {
    setRunning(true);
    try {
      const mpp = Math.max(5, Math.min(240, Number(analysisMpp || 35)));
      setAnalysisMpp(mpp);
      const res = await api.post<{ summary: BatchDurationSummary }>("/api/v1/831/analysis/run", {
        projectId: selectedProjectId,
        templateId: selectedTemplateId,
        minutesPerPerson: mpp,
        startChapter: startChapter.trim() || undefined,
        endChapter: endChapter.trim() || undefined,
      });
      setAnalysisResult(res.summary);
      toast.success(`统计完成：全剧已识别 ${res.summary.formattedTotal}，分为 ${(res.summary.groups || []).length} 组`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRunning(false);
    }
  };

  const projectOptions = (meta?.projects || []).map((p) => ({
    value: p.id,
    label: `${p.title} (${(p.chapters || []).length}章)`,
  }));
  const templateOptions = (meta?.templates || []).map((t) => ({
    value: t.id,
    label: `${t.name}${t.supported ? "（已适配）" : "（暂不支持）"}`,
  }));

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按 7.2 分镜规则精确识别每镜末秒时长，自动计算 120/150/180 分钟里程碑并连续不重叠分组"
        actions={
          <Button icon={<RefreshCw />} onClick={() => loadMeta({ force: true })}>
            刷新剧本文库
          </Button>
        }
      />

      {metaLoading && !meta ? (
        <Panel>
          <LoadingBlock rows={4} />
        </Panel>
      ) : metaError && !meta ? (
        <ErrorState error={metaError} onRetry={() => loadMeta({ force: true })} />
      ) : (
        <div className="hh-col hh-gap-4">
          <Panel
            title="统计参数配置"
            subtitle="仅「通用831专用分镜7.2版」放行，未适配模板将被严格拦截"
            footer={
              <div className={s.actionRow} style={{ width: "100%" }}>
                <div className={s.chips}>
                  <span className="hh-small hh-subtle" style={{ alignSelf: "center" }}>
                    常用每人时长：
                  </span>
                  {MPP_PRESETS.map((m) => (
                    <Tag key={m} active={analysisMpp === m} onClick={() => setAnalysisMpp(m)}>
                      {m} 分钟
                    </Tag>
                  ))}
                </div>
                <Button variant="primary" icon={<Play />} loading={running} onClick={runAnalysis}>
                  立即统计总长与分组
                </Button>
              </div>
            }
          >
            <div className="hh-col hh-gap-3">
              <div className={s.formGrid}>
                <Field label="选择剧本文库作品" required>
                  <Select
                    value={selectedProjectId}
                    onChange={(e) => setSelectedProjectId(e.target.value)}
                    options={projectOptions}
                    placeholder="请选择剧本作品"
                  />
                </Field>
                <Field label="分镜模板（强校验）" required>
                  <Select
                    value={selectedTemplateId}
                    onChange={(e) => setSelectedTemplateId(e.target.value)}
                    options={templateOptions}
                    placeholder="-- 请选择分镜模板 --"
                  />
                </Field>
                <Field label="每人分配分钟数" hint="范围 5 ~ 240 分钟，默认 30 或 35">
                  <Input
                    type="number"
                    min={5}
                    max={240}
                    value={analysisMpp}
                    onChange={(e) => setAnalysisMpp(Number(e.target.value || 35))}
                  />
                </Field>
              </div>

              <details className={s.advanced}>
                <summary>
                  <ChevronRight size={14} />
                  高级选项：按章节范围局部统计（留空统计全剧）
                </summary>
                <div className={s.advancedBody}>
                  <div className={s.formGrid}>
                    <Field label="起始章节（可选）" hint="如 30 或 40-1">
                      <Input
                        value={startChapter}
                        onChange={(e) => setStartChapter(e.target.value)}
                        placeholder="留空表示从首章开始"
                      />
                    </Field>
                    <Field label="结束章节（可选）" hint="如 40-3">
                      <Input
                        value={endChapter}
                        onChange={(e) => setEndChapter(e.target.value)}
                        placeholder="留空表示至末章结束"
                      />
                    </Field>
                  </div>
                </div>
              </details>
            </div>
          </Panel>

          {sum ? (
            <>
              <div className={s.statGrid}>
                <StatCard
                  label="全剧已识别总时长"
                  value={sum.formattedTotal}
                  icon={<Clock />}
                  hint={`合计 ${sum.totalSeconds} 秒`}
                />
                <StatCard
                  label="已计时 / 总镜头"
                  value={`${sum.knownShots} / ${sum.totalShots}`}
                  icon={<Film />}
                  hint={`缺秒待核对：${sum.missingShots} 镜`}
                />
                <StatCard
                  label="空分镜章节数"
                  value={(sum.emptyChapters || []).length}
                  icon={<FolderX />}
                  hint={(sum.emptyChapters || []).length ? sum.emptyChapters.join("、") : "无空章"}
                />
                <StatCard
                  label="连续不重叠分组"
                  value={(sum.groups || []).length}
                  unit="组"
                  icon={<Users />}
                  hint={`按每人 ${sum.minutesPerPerson} 分钟划分`}
                />
              </div>

              {(sum.pendingReviewNotes || []).length > 0 && (
                <Alert tone="warning" title="待人工核对清单（绝不捏造缺失时长）" icon={<AlertTriangle />}>
                  <ul className={s.reviewList}>
                    {sum.pendingReviewNotes.map((note, idx) => (
                      <li key={idx}>{note}</li>
                    ))}
                  </ul>
                </Alert>
              )}

              <Tabs
                value={tab}
                onChange={setTab}
                items={[
                  { value: "groups", label: "里程碑与人员分组", count: (sum.groups || []).length },
                  { value: "chapters", label: "分章时长明细", count: (sum.chapters || []).length },
                ]}
              />

              {tab === "groups" ? (
                <div className="hh-col hh-gap-4">
                  <div className={s.milestoneGrid}>
                    {(sum.targets || []).map((tg) => (
                      <Card key={tg.minutes} padding="default">
                        <div className="hh-between" style={{ marginBottom: 8 }}>
                          <span className="hh-strong hh-row" style={{ gap: 6 }}>
                            <Clock size={15} /> {tg.minutes} 分钟范围节点
                          </span>
                          <Badge tone={tg.status === "short" ? "warning" : "success"} dot>
                            {tg.status === "short" ? "未满" : tg.status === "exact" ? "刚好达标" : "已达标"}
                          </Badge>
                        </div>
                        <p className="hh-small hh-muted" style={{ lineHeight: 1.6 }}>
                          {tg.description}
                        </p>
                      </Card>
                    ))}
                  </div>

                  <Panel
                    title={`每人约 ${sum.minutesPerPerson} 分钟连续不重叠分组表`}
                    subtitle={`模板：${sum.templateName}`}
                    flush
                  >
                    <Table<PersonAssignmentGroup>
                      flush
                      data={sum.groups || []}
                      rowKey={(g) => g.groupIndex}
                      empty="暂无可划分的有效章节分组"
                      columns={[
                        {
                          key: "assigneeLabel",
                          title: "组别",
                          width: 120,
                          render: (g) => <span className="hh-strong">{g.assigneeLabel}</span>,
                        },
                        { key: "startChapter", title: "起始章节" },
                        { key: "endChapter", title: "结束章节" },
                        {
                          key: "chapterCount",
                          title: "有效章数",
                          width: 100,
                          numeric: true,
                          sortValue: (g) => g.chapterCount,
                          render: (g) => `${g.chapterCount} 章`,
                        },
                        {
                          key: "seconds",
                          title: "组内总时长",
                          width: 180,
                          numeric: true,
                          sortValue: (g) => g.seconds,
                          render: (g) => (
                            <span>
                              <span className={s.code}>{g.formattedTime}</span>{" "}
                              <span className="hh-xs hh-subtle">({g.seconds}s)</span>
                            </span>
                          ),
                        },
                        {
                          key: "uncertain",
                          title: "核对状态",
                          width: 130,
                          render: (g) => (
                            <Badge tone={g.uncertain ? "warning" : "success"} dot>
                              {g.uncertain ? "含待核对镜头" : "完整可靠"}
                            </Badge>
                          ),
                        },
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
                    empty="暂无章节明细"
                    columns={[
                      { key: "title", title: "章节名称", render: (r) => <span className="hh-strong">{r.title}</span> },
                      {
                        key: "shots",
                        title: "镜头数",
                        width: 90,
                        numeric: true,
                        sortValue: (r) => (r.shots || []).length,
                        render: (r) => `${(r.shots || []).length} 镜`,
                      },
                      {
                        key: "seconds",
                        title: "本章时长",
                        width: 130,
                        numeric: true,
                        sortValue: (r) => r.seconds,
                        render: (r) => formatMinutesSeconds(r.seconds),
                      },
                      {
                        key: "cumulativeSeconds",
                        title: "累计时长",
                        width: 130,
                        numeric: true,
                        sortValue: (r) => r.cumulativeSeconds,
                        render: (r) => formatMinutesSeconds(r.cumulativeSeconds),
                      },
                      {
                        key: "missingCount",
                        title: "缺秒镜头",
                        width: 100,
                        numeric: true,
                        sortValue: (r) => r.missingCount,
                        render: (r) =>
                          r.missingCount > 0 ? <span className="hh-warning hh-strong">{r.missingCount} 镜</span> : "0",
                      },
                      {
                        key: "status",
                        title: "状态",
                        width: 110,
                        render: (r) =>
                          r.emptyChapter ? (
                            <Badge tone="warning">空分镜章</Badge>
                          ) : r.missingCount > 0 ? (
                            <Badge tone="warning">待核对</Badge>
                          ) : (
                            <Badge tone="success">完整</Badge>
                          ),
                      },
                    ]}
                  />
                </Panel>
              )}
            </>
          ) : (
            <Panel>
              <EmptyState
                cat
                title="等待运行批量分析"
                description="点击上方「立即统计总长与分组」查看 120 / 150 / 180 分钟范围与分组明细；切换未适配模板可验证强拦截校验"
              />
            </Panel>
          )}
        </div>
      )}
    </Page>
  );
}
