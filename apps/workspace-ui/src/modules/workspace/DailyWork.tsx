import { useMemo, useState } from "react";
import {
  CalendarDays,
  CheckCheck,
  CheckCircle2,
  ClipboardCheck,
  PackageCheck,
  Pencil,
  Plus,
  RefreshCw,
  Sun,
  User,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { clsx } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Checkbox,
  EmptyState,
  ErrorState,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  StatCard,
  Toolbar,
  toast,
} from "@/ui";
import { fmtClockTime, todayStr } from "./shared";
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
  checkedAt?: string | null;
  morningSubmittedAt?: string | null;
  afternoonVerifiedAt?: string | null;
  assetSubmittedAt?: string | null;
  approved?: boolean;
  statusLabel?: string;
}

type StageKey = "check" | "morning_submit" | "afternoon_verify" | "asset_submit";
type StatusFilter = "all" | "pending" | "approved";

export default function DailyWork({ tool }: ToolPageProps) {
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

  const req = useAsync(async () => {
    const res = await api<{ tasks: DailyTask[] }>(
      `/api/v1/studio/daily-work${qs({ date, assignee: debouncedAssignee })}`
    );
    return res.tasks || [];
  }, [date, debouncedAssignee]);

  const tasks = req.data || [];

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
      // 保留用户输入，防止因权限或网络错误丢失编辑内容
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
        description="按天管理团队上下午排期清单，独立记录勾选、上午提交、下午核对通过与资产提交四阶段时间戳"
        actions={
          <Button icon={<RefreshCw />} onClick={() => req.reload()}>
            刷新
          </Button>
        }
      />

      <div className={ws.sectionGap}>
        {/* 阶段完成统计 */}
        <div className={ws.statGrid}>
          <StatCard label="当前排期总数" value={counts.total} unit="项" icon={<CalendarDays />} />
          <StatCard label="已勾选" value={counts.checked} unit={`/ ${counts.total}`} icon={<CheckCircle2 />} />
          <StatCard label="上午提交" value={counts.morning} unit={`/ ${counts.total}`} icon={<Sun />} />
          <StatCard label="下午核对通过" value={counts.verified} unit={`/ ${counts.total}`} icon={<CheckCheck />} />
          <StatCard label="资产已提交" value={counts.asset} unit={`/ ${counts.total}`} icon={<PackageCheck />} />
        </div>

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
            <Button size="sm" variant={date === "" ? "soft" : "ghost"} onClick={() => { setDate(""); setAssignee(""); }}>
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
              description="在上方输入标题即可快速添加今天的工作事项，或切换到「全部日期」查看历史记录"
            />
          </Panel>
        ) : (
          <div className={s.taskList}>
            {shownTasks.map((t) => {
              const expanded = editingId === t.id;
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
                          disabled={busyStageKey === `${t.id}:check`}
                          onChange={() => handleTriggerStage(t.id, "check")}
                        />
                      </div>
                      <div style={{ minWidth: 0 }}>
                        <div className="hh-strong" style={{ fontSize: 14 }}>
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
                      <Button size="sm" variant="ghost" icon={<Pencil />} onClick={() => startEdit(t)}>
                        {expanded ? "收起" : "编辑"}
                      </Button>
                    </div>
                  </div>

                  {t.detail && !expanded && <div className={s.taskDetail}>{t.detail}</div>}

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
                          disabled={busy}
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
    </Page>
  );
}
