import { useMemo, useState } from "react";
import {
  CalendarDays,
  CheckCheck,
  CheckCircle2,
  ClipboardCheck,
  FileCheck2,
  LayoutTemplate,
  PackageCheck,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  Sun,
  User,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { effectiveUserId, isAdmin } from "@/core/conn";
import { clsx } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Checkbox,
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
  SearchInput,
  Segmented,
  Select,
  StatCard,
  Toolbar,
  toast,
} from "@/ui";
import { fmtClockTime, fmtLocal, todayStr } from "./shared";
import ws from "./ws.module.css";
import s from "./DailyWork.module.css";

interface DailyTask {
  id: string;
  date: string;
  assigneeId: string;
  assigneeName: string;
  title: string;
  detail?: string;
  dramaName?: string;
  phase?: string;
  scheduleTime?: string;
  resultText?: string;
  episodes?: string;
  checkedAt?: string | null;
  morningSubmittedAt?: string | null;
  afternoonVerifiedAt?: string | null;
  assetSubmittedAt?: string | null;
  receiptAcked?: boolean;
  receiptAckedBy?: string;
  approved?: boolean;
  statusLabel?: string;
}

interface DailyTemplateItem {
  id: string;
  roleType: string;
  phase: string;
  scheduleTime: string;
  title: string;
  detail?: string;
}

interface DailyReceiptItem {
  id: string;
  date: string;
  userId: string;
  userName: string;
  phase: "morning" | "afternoon" | "asset" | string;
  resultText: string;
  episodes?: string;
  submittedAt: string;
  readByAdmin: boolean;
  readByName?: string;
  readAt?: string | null;
}

type StageKey = "check" | "morning_submit" | "afternoon_verify" | "asset_submit";
type StatusFilter = "all" | "pending" | "approved";

const PHASE_LABEL: Record<string, string> = {
  morning: "上午阶段",
  afternoon: "下午核对",
  asset: "资产交付",
};

export default function DailyWork({ tool }: ToolPageProps) {
  const admin = isAdmin();
  const myUid = effectiveUserId();

  const [date, setDate] = useState(() => todayStr());
  const [assignee, setAssignee] = useState("");
  const debouncedAssignee = useDebounced(assignee, 280);
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");

  // 新增排期表单
  const [newTitle, setNewTitle] = useState("");
  const [newDetail, setNewDetail] = useState("");
  const [newDrama, setNewDrama] = useState("");
  const [creating, setCreating] = useState(false);

  // 内联编辑（失败保留输入）
  const [editingId, setEditingId] = useState("");
  const [editTitle, setEditTitle] = useState("");
  const [editDetail, setEditDetail] = useState("");
  const [savingEdit, setSavingEdit] = useState(false);
  const [busyStageKey, setBusyStageKey] = useState("");

  // 日报模板弹窗
  const [tplOpen, setTplOpen] = useState(false);
  const [tplRole, setTplRole] = useState<"animator" | "asset">("animator");
  const [tplItems, setTplItems] = useState<DailyTemplateItem[]>([]);
  const [loadingTpl, setLoadingTpl] = useState(false);
  const [applyingTpl, setApplyingTpl] = useState(false);

  // 阶段回执提交弹窗
  const [receiptOpen, setReceiptOpen] = useState(false);
  const [recPhase, setRecPhase] = useState<"morning" | "afternoon" | "asset">("morning");
  const [recResult, setRecResult] = useState("");
  const [recEpisodes, setRecEpisodes] = useState("");
  const [submittingRec, setSubmittingRec] = useState(false);
  const [ackingId, setAckingId] = useState("");

  const req = useAsync(async () => {
    const [taskRes, recRes] = await Promise.all([
      api<{ tasks: DailyTask[] }>(`/api/v1/studio/daily-work${qs({ date, assignee: debouncedAssignee })}`),
      api<{ receipts: DailyReceiptItem[] }>(`/api/v1/studio/daily-work/v2/receipt${qs({ date })}`).catch(() => ({ receipts: [] })),
    ]);
    return {
      tasks: taskRes.tasks || [],
      receipts: recRes.receipts || [],
    };
  }, [date, debouncedAssignee]);

  const tasks = req.data?.tasks || [];
  const receipts = req.data?.receipts || [];

  const shownTasks = useMemo(() => {
    if (statusFilter === "approved") return tasks.filter((t) => Boolean(t.approved));
    if (statusFilter === "pending") return tasks.filter((t) => !t.approved);
    return tasks;
  }, [tasks, statusFilter]);

  const counts = useMemo(() => {
    let checked = 0;
    let morning = 0;
    let verified = 0;
    let asset = 0;
    for (const t of tasks) {
      if (t.checkedAt) checked++;
      if (t.morningSubmittedAt) morning++;
      if (t.afternoonVerifiedAt || t.approved) verified++;
      if (t.assetSubmittedAt) asset++;
    }
    return { total: tasks.length, checked, morning, verified, asset };
  }, [tasks]);

  async function openTemplatesModal(roleType: "animator" | "asset" = tplRole) {
    setTplRole(roleType);
    setTplOpen(true);
    setLoadingTpl(true);
    try {
      const res = await api<{ templates: DailyTemplateItem[] }>(
        `/api/v1/studio/daily-work/v2/templates${qs({ roleType })}`
      );
      setTplItems(res.templates || []);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoadingTpl(false);
    }
  }

  async function handleSaveTemplates() {
    setApplyingTpl(true);
    try {
      await api("/api/v1/studio/daily-work/v2/templates", {
        method: "POST",
        body: { roleType: tplRole, apply: false, items: tplItems },
      });
      toast.success("个人每日排期模板已保存");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setApplyingTpl(false);
    }
  }

  async function handleApplyTemplatesToday() {
    setApplyingTpl(true);
    try {
      await api("/api/v1/studio/daily-work/v2/templates", {
        method: "POST",
        body: { roleType: tplRole, apply: false, items: tplItems },
      });
      const res = await api<{ count: number }>("/api/v1/studio/daily-work/v2/templates", {
        method: "POST",
        body: { roleType: tplRole, date: date || todayStr(), apply: true },
      });
      setTplOpen(false);
      toast.success(res.count > 0 ? `已按模板生成 ${res.count} 条排期任务` : "当日排期已包含模板全部任务");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setApplyingTpl(false);
    }
  }

  async function handleSubmitReceipt() {
    if (!recResult.trim()) {
      toast.warning("请填写作品位置或工作结果说明");
      return;
    }
    if (recPhase === "afternoon" && !recEpisodes.trim()) {
      toast.warning("下午核对回执需填写已核对视频集数");
      return;
    }
    setSubmittingRec(true);
    try {
      await api("/api/v1/studio/daily-work/v2/receipt", {
        method: "POST",
        body: {
          date: date || todayStr(),
          phase: recPhase,
          resultText: recResult.trim(),
          episodes: recEpisodes.trim(),
        },
      });
      setReceiptOpen(false);
      setRecResult("");
      setRecEpisodes("");
      toast.success("阶段回执已提交，等待负责人/管理员已读确认");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmittingRec(false);
    }
  }

  async function handleAckReceipt(receiptId: string) {
    setAckingId(receiptId);
    try {
      await api("/api/v1/studio/daily-work/v2/receipt/ack", {
        method: "POST",
        body: { receiptId },
      });
      toast.success("已标记该日报回执为已读确认");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAckingId("");
    }
  }

  async function handleCreate() {
    const title = newTitle.trim();
    if (!title) {
      toast.warning("请填写工作排期标题");
      return;
    }
    setCreating(true);
    try {
      await api("/api/v1/studio/daily-work", {
        method: "POST",
        body: {
          date: date || todayStr(),
          title,
          detail: newDetail.trim(),
          dramaName: newDrama.trim(),
        },
      });
      setNewTitle("");
      setNewDetail("");
      setNewDrama("");
      toast.success("工作排期已创建");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  }

  function startEdit(t: DailyTask) {
    if (editingId === t.id) {
      setEditingId("");
      return;
    }
    setEditingId(t.id);
    setEditTitle(t.title);
    setEditDetail(t.detail || "");
  }

  async function handleSaveInline(t: DailyTask) {
    setSavingEdit(true);
    try {
      await api("/api/v1/studio/daily-work", {
        method: "POST",
        body: {
          id: t.id,
          date: t.date,
          assigneeId: t.assigneeId,
          assigneeName: t.assigneeName,
          title: editTitle,
          detail: editDetail,
          dramaName: t.dramaName,
        },
      });
      setEditingId("");
      toast.success("排期修改已保存");
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(`保存未成功（输入已保留）：${errMsg(e)}`);
    } finally {
      setSavingEdit(false);
    }
  }

  async function handleTriggerStage(taskId: string, stage: StageKey) {
    const k = `${taskId}:${stage}`;
    setBusyStageKey(k);
    try {
      await api("/api/v1/studio/daily-work/stage", {
        method: "POST",
        body: { taskId, stage },
      });
      await req.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyStageKey("");
    }
  }

  return (
    <Page className={ws.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按天管理团队排期与日报模板，员工本人可独立完成全阶段勾选与核对提交（已根治权限倒置），管理员跟踪已读回执"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => req.reload()}>
              刷新
            </Button>
            <Button icon={<LayoutTemplate />} onClick={() => void openTemplatesModal("animator")}>
              每日模板
            </Button>
            <Button variant="primary" icon={<Send />} onClick={() => setReceiptOpen(true)}>
              提交阶段回执
            </Button>
          </>
        }
      />

      <div className={ws.sectionGap}>
        {/* 阶段完成统计 */}
        <div className={ws.statGrid}>
          <StatCard label="当前排期总数" value={counts.total} unit="项" icon={<CalendarDays />} />
          <StatCard label="已勾选" value={counts.checked} unit={`/ ${counts.total}`} icon={<CheckCircle2 />} />
          <StatCard label="上午提交" value={counts.morning} unit={`/ ${counts.total}`} icon={<Sun />} />
          <StatCard label="下午核对通过" value={counts.verified} unit={`/ ${counts.total}`} icon={<CheckCheck />} />
          <StatCard label="已提交回执" value={receipts.length} unit="份" icon={<FileCheck2 />} />
        </div>

        {/* 回执与已读追踪面板 */}
        {receipts.length > 0 && (
          <Panel title={`阶段回执与管理员已读追踪（${receipts.length} 条）`} icon={<FileCheck2 />}>
            <div className="hh-col hh-gap-2">
              {receipts.map((rec) => (
                <div
                  key={rec.id}
                  className="hh-between hh-row hh-row-wrap hh-gap-2"
                  style={{ padding: "8px 12px", borderRadius: 8, background: "var(--surface-2)" }}
                >
                  <div className="hh-row hh-gap-2 hh-row-wrap">
                    <Badge tone="accent">{PHASE_LABEL[rec.phase] || rec.phase}</Badge>
                    <span className="hh-strong">{rec.userName}</span>
                    <span className="hh-small">{rec.resultText}</span>
                    {rec.episodes && <Badge tone="neutral">集数：{rec.episodes}</Badge>}
                    <span className="hh-xs hh-subtle">{fmtLocal(rec.submittedAt)}</span>
                  </div>
                  <div className="hh-row hh-gap-2">
                    {rec.readByAdmin ? (
                      <Badge tone="success" icon={<CheckCheck size={11} />}>
                        已读确认 · {rec.readByName || "负责人"}
                      </Badge>
                    ) : admin ? (
                      <Button
                        size="sm"
                        variant="soft"
                        loading={ackingId === rec.id}
                        onClick={() => void handleAckReceipt(rec.id)}
                      >
                        标记已读确认
                      </Button>
                    ) : (
                      <Badge tone="warning">待负责人已读</Badge>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </Panel>
        )}

        {/* 筛选工具栏 */}
        <Toolbar>
          <div className="hh-row hh-gap-2">
            <Input
              size="sm"
              type="date"
              style={{ width: 146 }}
              value={date}
              onChange={(e) => setDate(e.target.value)}
            />
            <Button size="sm" variant={date === todayStr() ? "soft" : "ghost"} onClick={() => setDate(todayStr())}>
              今天
            </Button>
            <Button
              size="sm"
              variant={date === "" ? "soft" : "ghost"}
              onClick={() => {
                setDate("");
                setAssignee("");
              }}
            >
              全部日期
            </Button>
          </div>
          <Toolbar.Sep />
          <SearchInput
            size="sm"
            style={{ width: 190 }}
            value={assignee}
            onChange={setAssignee}
            placeholder="按负责人筛选…"
          />
          <Toolbar.Spacer />
          <Segmented<StatusFilter>
            value={statusFilter}
            onChange={setStatusFilter}
            items={[
              { value: "all", label: "全部", count: tasks.length },
              { value: "pending", label: "进行中", count: tasks.length - counts.verified },
              { value: "approved", label: "已通过", count: counts.verified },
            ]}
          />
        </Toolbar>

        {/* 快速新增排期 */}
        <Panel title="新增工作排期" icon={<Plus />} subtitle={date ? `排期日期：${date}` : `默认记入今日 (${todayStr()})`}>
          <div className={s.quickAdd}>
            <Input
              value={newTitle}
              onChange={(e) => setNewTitle(e.target.value)}
              placeholder="排期事项标题（如：第35集粗剪双语字幕核对）"
              onKeyDown={(e) => e.key === "Enter" && handleCreate()}
            />
            <Input
              value={newDetail}
              onChange={(e) => setNewDetail(e.target.value)}
              placeholder="交付标准与备注说明…"
              onKeyDown={(e) => e.key === "Enter" && handleCreate()}
            />
            <Input
              value={newDrama}
              onChange={(e) => setNewDrama(e.target.value)}
              placeholder="关联剧名（可选）"
              onKeyDown={(e) => e.key === "Enter" && handleCreate()}
            />
            <Button variant="primary" icon={<Plus />} loading={creating} onClick={handleCreate}>
              添加任务
            </Button>
          </div>
        </Panel>

        {/* 任务列表 */}
        {req.loading && !req.data ? (
          <Panel>
            <LoadingBlock rows={4} />
          </Panel>
        ) : req.error ? (
          <ErrorState error={req.error} onRetry={() => req.reload()} />
        ) : shownTasks.length === 0 ? (
          <Panel>
            <EmptyState
              cat
              title="当前筛选条件下暂无排期"
              description="可点击右上角「每日模板」一键套用动画师/资产排期模板，或在上方快速添加事项"
              action={
                <Button variant="soft" icon={<LayoutTemplate />} onClick={() => void openTemplatesModal("animator")}>
                  套用每日排期模板
                </Button>
              }
            />
          </Panel>
        ) : (
          <div className={s.taskList}>
            {shownTasks.map((t) => {
              const expanded = editingId === t.id;
              const canOperate = admin || t.assigneeId === myUid || t.assigneeId === "local-admin";
              const stages: { key: StageKey; label: string; ts?: string | null; icon: React.ReactNode }[] = [
                { key: "check", label: "勾选", ts: t.checkedAt, icon: <CheckCircle2 size={14} /> },
                { key: "morning_submit", label: "上午提交", ts: t.morningSubmittedAt, icon: <Sun size={14} /> },
                { key: "afternoon_verify", label: "下午核对", ts: t.afternoonVerifiedAt, icon: <ClipboardCheck size={14} /> },
                { key: "asset_submit", label: "资产提交", ts: t.assetSubmittedAt, icon: <PackageCheck size={14} /> },
              ];
              return (
                <article key={t.id} className={clsx(s.taskCard, t.approved && s.taskApproved)}>
                  <div className={s.taskHead}>
                    <div className="hh-row hh-gap-3" style={{ alignItems: "flex-start", minWidth: 0, flex: 1 }}>
                      <div style={{ paddingTop: 2 }}>
                        <Checkbox
                          checked={Boolean(t.checkedAt)}
                          disabled={!canOperate || busyStageKey === `${t.id}:check`}
                          onChange={() => handleTriggerStage(t.id, "check")}
                        />
                      </div>
                      <div style={{ minWidth: 0 }}>
                        <div className="hh-strong" style={{ fontSize: 14 }}>
                          {t.scheduleTime ? `[${t.scheduleTime}] ` : ""}
                          {t.title}
                        </div>
                        <div className="hh-row hh-row-wrap hh-gap-2 hh-xs hh-subtle" style={{ marginTop: 4 }}>
                          <span className="hh-row hh-gap-1">
                            <User size={12} />
                            {t.assigneeName}
                          </span>
                          <span>·</span>
                          <span className={ws.mono}>{t.date}</span>
                          {t.dramaName && (
                            <>
                              <span>·</span>
                              <Badge tone="accent">《{t.dramaName}》</Badge>
                            </>
                          )}
                          {t.receiptAcked && <Badge tone="success">回执已读 · {t.receiptAckedBy || "负责人"}</Badge>}
                        </div>
                      </div>
                    </div>

                    <div className="hh-row hh-gap-2">
                      {t.approved ? (
                        <Badge tone="success" icon={<CheckCheck size={12} />}>
                          已通过
                        </Badge>
                      ) : (
                        <Badge tone="warning">{t.statusLabel || "待核对"}</Badge>
                      )}
                      {canOperate && (
                        <Button size="sm" variant="ghost" icon={<Pencil />} onClick={() => startEdit(t)}>
                          {expanded ? "收起" : "编辑"}
                        </Button>
                      )}
                    </div>
                  </div>

                  {t.detail && !expanded && <div className={s.taskDetail}>{t.detail}</div>}
                  {t.resultText && (
                    <div className="hh-xs hh-muted">
                      交付回执：{t.resultText}
                      {t.episodes ? `（集数：${t.episodes}）` : ""}
                    </div>
                  )}

                  {expanded && (
                    <div className={s.inlineEdit}>
                      <Input value={editTitle} onChange={(e) => setEditTitle(e.target.value)} placeholder="排期标题" />
                      <Input value={editDetail} onChange={(e) => setEditDetail(e.target.value)} placeholder="备注与交付标准" />
                      <div className="hh-row hh-gap-2">
                        <Button size="sm" onClick={() => setEditingId("")}>
                          取消
                        </Button>
                        <Button size="sm" variant="primary" loading={savingEdit} onClick={() => handleSaveInline(t)}>
                          保存
                        </Button>
                      </div>
                    </div>
                  )}

                  <div className={s.stageBar}>
                    {stages.map((st) => {
                      const recorded = Boolean(st.ts);
                      const busy = busyStageKey === `${t.id}:${st.key}`;
                      return (
                        <button
                          key={st.key}
                          type="button"
                          disabled={!canOperate || busy}
                          className={clsx(s.stageBtn, recorded && s.stageDone)}
                          onClick={() => handleTriggerStage(t.id, st.key)}
                        >
                          <span className="hh-row hh-gap-1">
                            {st.icon}
                            <span>{st.label}</span>
                          </span>
                          <span className={s.stageTime}>{fmtClockTime(st.ts) || "未记录"}</span>
                        </button>
                      );
                    })}
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>

      {/* 每日排期模板管理弹窗 */}
      <Dialog
        open={tplOpen}
        onClose={() => setTplOpen(false)}
        title="每日工作模板管理与一键套用"
        description="支持按「动画师 / 资产岗」预设每日标准排期并一键生成今日任务清单"
        icon={<LayoutTemplate />}
        size="lg"
        footer={
          <>
            <Button onClick={() => setTplOpen(false)}>取消</Button>
            <Button loading={applyingTpl} onClick={handleSaveTemplates}>
              仅保存模板
            </Button>
            <Button variant="primary" loading={applyingTpl} onClick={handleApplyTemplatesToday}>
              保存并生成今日排期
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <div className="hh-between hh-row hh-gap-2">
            <Segmented<"animator" | "asset">
              value={tplRole}
              onChange={(v) => void openTemplatesModal(v)}
              items={[
                { value: "animator", label: "动画 / 剪辑岗模板" },
                { value: "asset", label: "资产岗模板" },
              ]}
            />
            <Button
              size="sm"
              icon={<Plus />}
              onClick={() =>
                setTplItems((prev) => [
                  ...prev,
                  {
                    id: `tpl_new_${Date.now()}`,
                    roleType: tplRole,
                    phase: tplRole === "asset" ? "asset" : "morning",
                    scheduleTime: "09:00—12:00",
                    title: "",
                  },
                ])
              }
            >
              添加一条模板项
            </Button>
          </div>
          {loadingTpl ? (
            <LoadingBlock rows={3} />
          ) : (
            <div className="hh-col hh-gap-2">
              {tplItems.map((it, idx) => (
                <div key={it.id || idx} className="hh-row hh-gap-2">
                  <Input
                    size="sm"
                    style={{ width: 145 }}
                    value={it.scheduleTime}
                    onChange={(e) =>
                      setTplItems((prev) => prev.map((x, i) => (i === idx ? { ...x, scheduleTime: e.target.value } : x)))
                    }
                    placeholder="时间段"
                  />
                  <Input
                    size="sm"
                    style={{ flex: 1 }}
                    value={it.title}
                    onChange={(e) =>
                      setTplItems((prev) => prev.map((x, i) => (i === idx ? { ...x, title: e.target.value } : x)))
                    }
                    placeholder="标准工作任务标题…"
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setTplItems((prev) => prev.filter((_, i) => i !== idx))}
                  >
                    删
                  </Button>
                </div>
              ))}
            </div>
          )}
        </div>
      </Dialog>

      {/* 阶段回执提交弹窗 */}
      <Dialog
        open={receiptOpen}
        onClose={() => setReceiptOpen(false)}
        title="提交今日工作阶段回执"
        description="填写作品存放位置/结果及视频集数，提交后同步更新排期状态并推送负责人/管理员已读确认"
        icon={<Send />}
        size="md"
        footer={
          <>
            <Button onClick={() => setReceiptOpen(false)}>取消</Button>
            <Button variant="primary" loading={submittingRec} onClick={handleSubmitReceipt}>
              提交回执
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="提交阶段" required>
            <Select
              value={recPhase}
              onChange={(e) => setRecPhase(e.target.value as "morning" | "afternoon" | "asset")}
              options={[
                { value: "morning", label: "上午提交" },
                { value: "afternoon", label: "下午核对通过" },
                { value: "asset", label: "资产交付提交" },
              ]}
            />
          </Field>
          <Field label="已核对视频集数" required={recPhase === "afternoon"} hint="下午核对必填，如 34-36集">
            <Input value={recEpisodes} onChange={(e) => setRecEpisodes(e.target.value)} placeholder="如：34-36集" />
          </Field>
          <Field label="作品存放位置 / 工作结果" required className="hh-span-all">
            <Input
              value={recResult}
              onChange={(e) => setRecResult(e.target.value)}
              placeholder="如：\\192.168.110.221\短剧项目\风雪断魂刀\第36集成片"
            />
          </Field>
        </FormGrid>
      </Dialog>
    </Page>
  );
}
