import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowRightLeft,
  Coins,
  Copy,
  CreditCard,
  Crown,
  KeyRound,
  Plus,
  ReceiptText,
  RefreshCw,
  Settings2,
  ShieldCheck,
  Sliders,
  Trash2,
  UserPlus,
  Users,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { clsx, copyText, fmtDateTime, fmtPoints } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  Card,
  Dialog,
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
  confirm,
  toast,
  type Column,
} from "@/ui";
import {
  discountLabel,
  fen,
  type BillingPreferenceMode,
  type MembershipState,
  type TeamLedgerEntry,
  type TeamMember,
  type TeamSummaryView,
} from "@/features/account/commerce";

const TEAM_LEDGER_META: Record<
  string,
  { label: string; tone: "success" | "warning" | "danger" | "info" | "accent" | "neutral" }
> = {
  create: { label: "建组初始化", tone: "accent" },
  recharge: { label: "收银台直充", tone: "success" },
  transfer_in: { label: "负责人划入", tone: "success" },
  admin_grant: { label: "平台下发", tone: "accent" },
  reserve: { label: "算力预冻结", tone: "warning" },
  settle: { label: "实结退余", tone: "info" },
  refund: { label: "失败全退", tone: "success" },
};

function fmtCap(limitMicros: number, usedMicros: number, scale: number): string {
  const used = fmtPoints(usedMicros || 0, scale);
  if (!limitMicros || limitMicros <= 0) return `${used} / 不限`;
  return `${used} / ${fmtPoints(limitMicros, scale)}`;
}

interface TeamManagementPanelProps {
  membership: MembershipState;
  onReload: (silent?: boolean) => Promise<void>;
}

export function TeamManagementPanel({ membership, onReload }: TeamManagementPanelProps) {
  const scale = membership.scale || 1000000;
  const teams = membership.teams || [];
  const activeTeamId = membership.activeTeam?.id || membership.user?.activeTeamId || teams[0]?.id || "";
  const billingPref = (membership.user?.billingPreference || "team_first") as BillingPreferenceMode;

  const [selectedTeamId, setSelectedTeamId] = useState<string>(activeTeamId);
  const [detail, setDetail] = useState<TeamSummaryView | null>(membership.activeTeam || teams[0] || null);
  const [teamLedgers, setTeamLedgers] = useState<TeamLedgerEntry[]>(membership.teamLedgers || []);
  const [loadingDetail, setLoadingDetail] = useState(false);

  // 扣费策略切换
  const [savingPref, setSavingPref] = useState(false);

  // 新建小组弹窗
  const [showCreateModal, setShowCreateModal] = useState(false);
  const [newTeamName, setNewTeamName] = useState("");
  const [newTeamDesc, setNewTeamDesc] = useState("");
  const [initialTransferPts, setInitialTransferPts] = useState<string>("0");
  const [creatingTeam, setCreatingTeam] = useState(false);

  // 邀请码加入小组
  const [joinCode, setJoinCode] = useState("");
  const [joining, setJoining] = useState(false);

  // 负责人：划入个人永久积分
  const [fundPts, setFundPts] = useState("");
  const [fundNote, setFundNote] = useState("");
  const [funding, setFunding] = useState(false);

  // 负责人：直接拉人入组弹窗
  const [showAddMemberModal, setShowAddMemberModal] = useState(false);
  const [addMemberAccount, setAddMemberAccount] = useState("");
  const [addMemberDisplay, setAddMemberDisplay] = useState("");
  const [addDailyCap, setAddDailyCap] = useState("0");
  const [addMonthlyCap, setAddMonthlyCap] = useState("0");
  const [addTotalCap, setAddTotalCap] = useState("0");
  const [addingMember, setAddingMember] = useState(false);

  // 负责人：编辑组员配额弹窗
  const [editingMember, setEditingMember] = useState<TeamMember | null>(null);
  const [editDaily, setEditDaily] = useState("0");
  const [editMonthly, setEditMonthly] = useState("0");
  const [editTotal, setEditTotal] = useState("0");
  const [editEnabled, setEditEnabled] = useState(true);
  const [editNote, setEditNote] = useState("");
  const [savingQuota, setSavingQuota] = useState(false);

  // 负责人：移交负责人弹窗
  const [showTransferLeader, setShowTransferLeader] = useState(false);
  const [nextLeaderAccount, setNextLeaderAccount] = useState("");
  const [transferringLeader, setTransferringLeader] = useState(false);

  const [resettingInvite, setResettingInvite] = useState(false);
  const [togglingMemberId, setTogglingMemberId] = useState("");

  useEffect(() => {
    if (!selectedTeamId && activeTeamId) {
      setSelectedTeamId(activeTeamId);
    } else if (selectedTeamId && !teams.some((t) => t.id === selectedTeamId)) {
      setSelectedTeamId(teams[0]?.id || "");
    }
  }, [activeTeamId, teams, selectedTeamId]);

  const loadTeamDetail = useCallback(async (tid: string, silent = false) => {
    if (!tid) {
      setDetail(null);
      setTeamLedgers([]);
      return;
    }
    if (!silent) setLoadingDetail(true);
    try {
      const res = await api.get<{ team?: TeamSummaryView; ledgers?: TeamLedgerEntry[] }>(
        `/api/v1/teams/detail?teamId=${encodeURIComponent(tid)}`
      );
      if (res?.team) setDetail(res.team);
      if (Array.isArray(res?.ledgers)) setTeamLedgers(res.ledgers);
    } catch (e) {
      if (!silent) toast.error(errMsg(e));
    } finally {
      if (!silent) setLoadingDetail(false);
    }
  }, []);

  useEffect(() => {
    if (selectedTeamId) {
      void loadTeamDetail(selectedTeamId, true);
    } else {
      setDetail(null);
      setTeamLedgers([]);
    }
  }, [selectedTeamId, loadTeamDetail]);

  const handleUpdateBillingPref = async (nextTeamId: string, nextPref: BillingPreferenceMode) => {
    setSavingPref(true);
    try {
      const effectiveTeamId = nextPref === "personal_only" ? "" : nextTeamId;
      await api.post("/api/v1/teams/billing-preference", {
        activeTeamId: effectiveTeamId,
        billingPreference: nextPref,
      });
      const { useTeamStore } = await import("@/core/team");
      if (nextPref === "personal_only") {
        await useTeamStore.getState().switchToPersonalMode();
        toast.success("已切回个人独立模式（仅扣个人账本，工具箱与影策画布实时生效）");
      } else {
        await useTeamStore.getState().switchToTeamMode();
        toast.success("已同步团队算力扣费策略（工具箱与影策画布实时生效）");
      }
      await onReload(true);
      if (nextTeamId) await loadTeamDetail(nextTeamId, true);
    } catch (e) {
      toast.error(errMsg(e), { title: "切换扣费策略失败" });
    } finally {
      setSavingPref(false);
    }
  };

  const handleSelectActiveTeam = async (tid: string) => {
    setSelectedTeamId(tid);
    const nextPref = billingPref === "personal_only" ? "team_first" : billingPref;
    await handleUpdateBillingPref(tid, nextPref);
  };

  const handleCreateTeam = async () => {
    if (!newTeamName.trim()) {
      toast.warning("请填写小组名称");
      return;
    }
    setCreatingTeam(true);
    try {
      const pts = Math.max(0, parseInt(initialTransferPts || "0", 10) || 0);
      const res = await api.post<{ team?: TeamSummaryView }>("/api/v1/teams/create", {
        name: newTeamName.trim(),
        description: newTeamDesc.trim(),
        initialTransferPoints: pts,
      });
      toast.success(`已创建小组「${res?.team?.name || newTeamName}」，您已成为统一负责人`);
      setShowCreateModal(false);
      setNewTeamName("");
      setNewTeamDesc("");
      setInitialTransferPts("0");
      await onReload(true);
      if (res?.team?.id) {
        setSelectedTeamId(res.team.id);
        await loadTeamDetail(res.team.id, true);
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "创建小组失败" });
    } finally {
      setCreatingTeam(false);
    }
  };

  const handleJoinByCode = async () => {
    const code = joinCode.trim();
    if (!code) {
      toast.warning("请输入统一负责人提供的小组邀请码");
      return;
    }
    setJoining(true);
    try {
      const res = await api.post<{ team?: TeamSummaryView }>("/api/v1/teams/join", { inviteCode: code });
      toast.success(`已成功加入小组「${res?.team?.name || ""}」，算力金额联动已就绪`);
      setJoinCode("");
      await onReload(true);
      if (res?.team?.id) {
        setSelectedTeamId(res.team.id);
        await loadTeamDetail(res.team.id, true);
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "加入小组失败" });
    } finally {
      setJoining(false);
    }
  };

  const handleFundFromPersonal = async () => {
    if (!detail) return;
    const pts = parseInt(fundPts || "0", 10);
    if (!pts || pts <= 0) {
      toast.warning("请输入大于 0 的划转积分数");
      return;
    }
    setFunding(true);
    try {
      await api.post("/api/v1/teams/pool/fund", {
        teamId: detail.id,
        points: pts,
        note: fundNote.trim() || "统一负责人划入团队共享算力池",
      });
      toast.success(`已成功将 ${pts} 永久积分划入「${detail.name}」共享资金池`);
      setFundPts("");
      setFundNote("");
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e), { title: "划入资金池失败" });
    } finally {
      setFunding(false);
    }
  };

  const handleQuickToggleMember = async (m: TeamMember, enabled: boolean) => {
    if (!detail) return;
    setTogglingMemberId(m.userId);
    try {
      await api.post("/api/v1/teams/members/quota", {
        teamId: detail.id,
        memberUserId: m.userId,
        enabled,
      });
      toast.success(enabled ? `已恢复「${m.displayName}」的小组算力消费权限` : `已暂停「${m.displayName}」调用小组资金池`);
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setTogglingMemberId("");
    }
  };

  const openQuotaEditor = (m: TeamMember) => {
    setEditingMember(m);
    setEditEnabled(m.enabled);
    setEditDaily(String(Math.round((m.dailyLimitMicros || 0) / scale)));
    setEditMonthly(String(Math.round((m.monthlyLimitMicros || 0) / scale)));
    setEditTotal(String(Math.round((m.totalLimitMicros || 0) / scale)));
    setEditNote(m.note || "");
  };

  const handleSaveQuota = async () => {
    if (!detail || !editingMember) return;
    setSavingQuota(true);
    try {
      await api.post("/api/v1/teams/members/quota", {
        teamId: detail.id,
        memberUserId: editingMember.userId,
        enabled: editEnabled,
        dailyLimitPoints: Math.max(0, parseInt(editDaily || "0", 10) || 0),
        monthlyLimitPoints: Math.max(0, parseInt(editMonthly || "0", 10) || 0),
        totalLimitPoints: Math.max(0, parseInt(editTotal || "0", 10) || 0),
        note: editNote.trim(),
      });
      toast.success(`已更新成员「${editingMember.displayName}」的算力配额上限`);
      setEditingMember(null);
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e), { title: "保存配额失败" });
    } finally {
      setSavingQuota(false);
    }
  };

  const handleAddMemberDirect = async () => {
    if (!detail) return;
    const acc = addMemberAccount.trim();
    if (!acc) {
      toast.warning("请输入成员的登录用户名或用户 ID");
      return;
    }
    setAddingMember(true);
    try {
      await api.post("/api/v1/teams/members/add", {
        teamId: detail.id,
        memberUsername: acc,
        memberUserId: acc.startsWith("usr_") || acc === "local-admin" ? acc : "",
        memberDisplayName: addMemberDisplay.trim(),
        dailyLimitPoints: Math.max(0, parseInt(addDailyCap || "0", 10) || 0),
        monthlyLimitPoints: Math.max(0, parseInt(addMonthlyCap || "0", 10) || 0),
        totalLimitPoints: Math.max(0, parseInt(addTotalCap || "0", 10) || 0),
      });
      toast.success("已将该成员纳入小组并配置初始算力限额");
      setShowAddMemberModal(false);
      setAddMemberAccount("");
      setAddMemberDisplay("");
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e), { title: "添加成员失败" });
    } finally {
      setAddingMember(false);
    }
  };

  const handleRemoveMember = async (m: TeamMember, isSelfLeave: boolean) => {
    if (!detail) return;
    const ok = await confirm({
      title: isSelfLeave ? `退出小组「${detail.name}」？` : `将成员「${m.displayName}」移出小组？`,
      message: isSelfLeave
        ? "退出后将自动切回您的个人积分账本消费。"
        : "移出后该成员将立即停止消耗本小组共享算力池。",
      confirmText: isSelfLeave ? "确认退出" : "确认移出",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.post("/api/v1/teams/members/remove", {
        teamId: detail.id,
        memberUserId: isSelfLeave ? "" : m.userId,
      });
      toast.success(isSelfLeave ? "已退出小组" : `已移出成员「${m.displayName}」`);
      await onReload(true);
      if (!isSelfLeave) await loadTeamDetail(detail.id, true);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleResetInviteCode = async () => {
    if (!detail) return;
    const ok = await confirm({
      title: "重置小组邀请码？",
      message: "重置后旧邀请码立即作废，已入组成员不受影响。",
      confirmText: "立即重置",
    });
    if (!ok) return;
    setResettingInvite(true);
    try {
      await api.post("/api/v1/teams/settings", {
        teamId: detail.id,
        name: detail.name,
        description: detail.description || "",
        resetInviteCode: true,
      });
      toast.success("已生成全新小组邀请码");
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setResettingInvite(false);
    }
  };

  const handleTransferLeader = async () => {
    if (!detail || !nextLeaderAccount.trim()) {
      toast.warning("请填写新负责人的用户名或用户 ID");
      return;
    }
    setTransferringLeader(true);
    try {
      const acc = nextLeaderAccount.trim();
      await api.post("/api/v1/teams/leader/transfer", {
        teamId: detail.id,
        newLeaderUsername: acc,
        newLeaderUserId: acc.startsWith("usr_") ? acc : "",
      });
      toast.success("已成功移交小组统一负责人权限");
      setShowTransferLeader(false);
      setNextLeaderAccount("");
      await Promise.all([onReload(true), loadTeamDetail(detail.id, true)]);
    } catch (e) {
      toast.error(errMsg(e), { title: "移交负责人失败" });
    } finally {
      setTransferringLeader(false);
    }
  };

  const isLeader = Boolean(detail && detail.myRole === "leader");
  const members = useMemo(() => detail?.members || [], [detail?.members]);

  const memberColumns: Column<TeamMember>[] = [
    {
      key: "name",
      title: "成员 / 身份",
      render: (m) => (
        <div className="hh-col hh-gap-1">
          <span className="hh-row hh-gap-1">
            <strong>{m.displayName}</strong>
            {m.role === "leader" ? (
              <Badge tone="accent" icon={<Crown size={11} />}>
                统一负责人
              </Badge>
            ) : (
              <Badge tone="neutral">组员</Badge>
            )}
          </span>
          <span className="hh-xs hh-subtle">
            <code>{m.username || m.userId}</code>
            {m.note ? ` · ${m.note}` : ""}
          </span>
        </div>
      ),
    },
    {
      key: "enabled",
      title: "算力开关",
      width: 118,
      render: (m) =>
        isLeader ? (
          <Switch
            checked={m.enabled}
            disabled={togglingMemberId === m.userId}
            onChange={(v) => handleQuickToggleMember(m, v)}
            label={m.enabled ? "允许消费" : "已停用"}
          />
        ) : (
          <Badge tone={m.enabled ? "success" : "danger"} dot>
            {m.enabled ? "允许消费" : "已停用"}
          </Badge>
        ),
    },
    {
      key: "daily",
      title: "今日已用 / 日上限",
      numeric: true,
      render: (m) => <span className="hh-mono hh-xs">{fmtCap(m.dailyLimitMicros, m.dailyUsedMicros, scale)}</span>,
    },
    {
      key: "monthly",
      title: "本月已用 / 月上限",
      numeric: true,
      render: (m) => <span className="hh-mono hh-xs">{fmtCap(m.monthlyLimitMicros, m.monthlyUsedMicros, scale)}</span>,
    },
    {
      key: "total",
      title: "累计消耗 / 总配额",
      numeric: true,
      render: (m) => <span className="hh-mono hh-xs">{fmtCap(m.totalLimitMicros, m.totalUsedMicros, scale)}</span>,
    },
    {
      key: "actions",
      title: "管控操作",
      width: 158,
      render: (m) =>
        isLeader ? (
          <div className="hh-row hh-gap-1">
            <Button size="sm" variant="soft" icon={<Sliders size={13} />} onClick={() => openQuotaEditor(m)}>
              配额
            </Button>
            {m.role !== "leader" && (
              <Button
                size="sm"
                variant="danger-ghost"
                icon={<Trash2 size={13} />}
                onClick={() => handleRemoveMember(m, false)}
              >
                移出
              </Button>
            )}
          </div>
        ) : m.userId === membership.user.userId && m.role !== "leader" ? (
          <Button size="sm" variant="danger-ghost" onClick={() => handleRemoveMember(m, true)}>
            退出小组
          </Button>
        ) : (
          <span className="hh-xs hh-subtle">—</span>
        ),
    },
  ];

  const teamLedgerCols: Column<TeamLedgerEntry>[] = [
    {
      key: "createdAt",
      title: "时间",
      width: 150,
      render: (r) => <span className="hh-mono hh-small hh-muted">{fmtDateTime(r.createdAt, true)}</span>,
    },
    {
      key: "type",
      title: "动作",
      width: 108,
      render: (r) => {
        const meta = TEAM_LEDGER_META[r.type] || { label: r.type, tone: "neutral" as const };
        return <Badge tone={meta.tone}>{meta.label}</Badge>;
      },
    },
    {
      key: "actor",
      title: "执行成员",
      width: 120,
      render: (r) => <span className="hh-strong hh-small">{r.actorName || r.userId}</span>,
    },
    {
      key: "delta",
      title: "池变动积分",
      numeric: true,
      width: 112,
      render: (r) => (
        <span className={clsx("hh-strong", r.deltaMicros >= 0 ? "hh-success" : "hh-danger")}>
          {r.deltaMicros >= 0 ? "+" : ""}
          {fmtPoints(r.deltaMicros, scale)}
        </span>
      ),
    },
    {
      key: "poolAfter",
      title: "变动后小组池余额",
      numeric: true,
      width: 140,
      render: (r) => <span className="hh-mono hh-small">{fmtPoints(r.poolAfterMicros, scale)} 积分</span>,
    },
    {
      key: "note",
      title: "场景与审计摘要",
      render: (r) => (
        <span className="hh-small">
          {r.scene ? <code style={{ marginRight: 6 }}>{r.scene}</code> : null}
          {r.note}
        </span>
      ),
    },
  ];

  return (
    <div className="hh-col hh-gap-4">
      {/* 1. 全局算力扣费联动策略与建组/入组栏 */}
      <Panel
        title="小组算力池与影策画布实时金额联动"
        subtitle="全工具箱 AI 工具、云端协作画布与内嵌影策画布 v1.3.23 共享同一套小组算力池与官方 API 网关"
        icon={<Users />}
        actions={
          <div className="hh-row-wrap hh-gap-1">
            <Button size="sm" icon={<RefreshCw />} loading={loadingDetail} onClick={() => loadTeamDetail(selectedTeamId, false)}>
              刷新小组账本
            </Button>
            <Button size="sm" variant="primary" icon={<Plus />} onClick={() => setShowCreateModal(true)}>
              自助创建新小组（成为统一负责人）
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-row-wrap hh-gap-2">
              <span className="hh-small hh-muted">当前扣费策略：</span>
              <Segmented<BillingPreferenceMode>
                value={billingPref}
                onChange={(next) => handleUpdateBillingPref(selectedTeamId, next)}
                items={[
                  { value: "team_first", label: "优先扣小组池", disabled: savingPref },
                  { value: "team_only", label: "仅扣小组池", disabled: savingPref },
                  { value: "personal_only", label: "仅扣个人账本", disabled: savingPref },
                ]}
              />
            </div>

            {teams.length > 0 && (
              <div className="hh-row hh-gap-2">
                <span className="hh-small hh-muted">当前绑定小组：</span>
                <Select
                  size="sm"
                  value={selectedTeamId}
                  onChange={(e) => handleSelectActiveTeam(e.target.value)}
                  options={teams.map((t) => ({
                    value: t.id,
                    label: `${t.name}（池余 ${fmtPoints(t.poolAvailableMicros, scale)} 分 · ${
                      t.myRole === "leader" ? "统一负责人" : "成员"
                    }）`,
                  }))}
                />
              </div>
            )}
          </div>

          {/* 凭邀请码加入小组 */}
          <Card variant="inset" padding="default">
            <div className="hh-between hh-row-wrap hh-gap-2">
              <div className="hh-row hh-gap-2">
                <KeyRound size={15} style={{ color: "var(--accent-text)" }} />
                <span className="hh-small">
                  <strong>凭邀请码加入团队小组：</strong>输入小组统一负责人分享的邀请码即可共享团队算力池
                </span>
              </div>
              <div className="hh-row hh-gap-2" style={{ flex: "1 1 300px", maxWidth: 420 }}>
                <Input
                  mono
                  size="sm"
                  className="hh-grow"
                  value={joinCode}
                  onChange={(e) => setJoinCode(e.target.value)}
                  placeholder="例如 HHGRP-8F3K2A"
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void handleJoinByCode();
                  }}
                />
                <Button size="sm" variant="soft" loading={joining} onClick={handleJoinByCode}>
                  验证并加入小组
                </Button>
              </div>
            </div>
          </Card>
        </div>
      </Panel>

      {/* 2. 当前选中小组详情与统一负责人总控台 */}
      {!detail ? (
        <Panel>
          <EmptyState
            icon={<Users />}
            title="您尚未加入或创建任何小组"
            description="点击右上角「自助创建新小组」立即成为小组统一负责人，或在上方输入负责人发放的邀请码加入团队共享算力池"
            action={
              <Button variant="primary" icon={<Plus />} onClick={() => setShowCreateModal(true)}>
                立即创建我的团队小组
              </Button>
            }
          />
        </Panel>
      ) : (
        <>
          <div className="hh-grid-4">
            <StatCard
              icon={<Coins />}
              label="小组共享可用积分池"
              value={fmtPoints(detail.poolAvailableMicros, scale)}
              unit="积分"
              hint={
                detail.poolReservedMicros
                  ? `当前任务预冻中 ${fmtPoints(detail.poolReservedMicros, scale)} 积分`
                  : `累计入池 ${fmtPoints(detail.totalRechargedMicros, scale)} 积分`
              }
            />
            <StatCard
              icon={<Crown />}
              label="小组统一负责人"
              value={detail.leaderName}
              hint={`成员 ${detail.memberCount} 人 · 团队算力 ${discountLabel(detail.discountBps)}`}
            />
            <StatCard
              icon={<CreditCard />}
              label="团队累计算力消耗"
              value={fmtPoints(detail.totalConsumedMicros, scale)}
              unit="积分"
              hint={detail.giftBalanceFen ? `团队赠金余额 ¥${fen(detail.giftBalanceFen)}` : "全部走花花官方算力网关"}
            />
            <StatCard
              icon={<ShieldCheck />}
              label="我的组内配额状态"
              value={detail.myMember?.enabled === false ? "已暂停" : isLeader ? "负责人不限" : "正常启用"}
              hint={
                detail.myMember
                  ? `今日 ${fmtCap(detail.myMember.dailyLimitMicros, detail.myMember.dailyUsedMicros, scale)} · 本月 ${fmtCap(
                      detail.myMember.monthlyLimitMicros,
                      detail.myMember.monthlyUsedMicros,
                      scale
                    )}`
                  : "—"
              }
            />
          </div>

          {detail.status === "suspended" && (
            <Alert tone="danger" title="当前小组已被平台管理员停用">
              小组资金池暂时冻结不可发起新任务，请联系平台管理员恢复启用。
            </Alert>
          )}

          {/* 统一负责人专属资金池注入与邀请管理面板 */}
          {isLeader && (
            <Panel
              title={`统一负责人总控台 · ${detail.name}`}
              subtitle="由负责人统一充值、划入算力积分，并管控每位组员的消费开关与日/月/总配额上限"
              icon={<Settings2 />}
              actions={
                <div className="hh-row-wrap hh-gap-1">
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<CreditCard size={14} />}
                    onClick={() => navigate("recharge-center", { sub: { teamId: detail.id } })}
                  >
                    收银台直充本小组算力池
                  </Button>
                  <Button size="sm" icon={<UserPlus size={14} />} onClick={() => setShowAddMemberModal(true)}>
                    直接添加成员
                  </Button>
                  <Button size="sm" variant="ghost" icon={<ArrowRightLeft size={14} />} onClick={() => setShowTransferLeader(true)}>
                    移交负责人
                  </Button>
                </div>
              }
            >
              <div className="hh-col hh-gap-3">
                <FormGrid cols={2}>
                  <Card variant="inset" padding="default">
                    <div className="hh-col hh-gap-2">
                      <div className="hh-between">
                        <strong className="hh-small">小组入组邀请码（仅负责人可见完整码）</strong>
                        <Button size="sm" variant="ghost" loading={resettingInvite} onClick={handleResetInviteCode}>
                          重置邀请码
                        </Button>
                      </div>
                      <div className="hh-row hh-gap-2">
                        <code style={{ fontSize: 15, fontWeight: 700, letterSpacing: "0.04em" }}>
                          {detail.inviteCode || "—"}
                        </code>
                        {detail.inviteCode && (
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<Copy size={13} />}
                            onClick={async () => {
                              await copyText(detail.inviteCode || "");
                              toast.success(`已复制小组邀请码：${detail.inviteCode}`);
                            }}
                          >
                            复制发给组员
                          </Button>
                        )}
                      </div>
                      <div className="hh-xs hh-subtle">
                        组员加入后在工具箱或影策画布中使用官方算力时，将自动从本小组资金池扣减并受您设定的配额约束。
                      </div>
                    </div>
                  </Card>

                  <Card variant="inset" padding="default">
                    <div className="hh-col hh-gap-2">
                      <div className="hh-between">
                        <strong className="hh-small">从负责人个人永久积分划入小组池</strong>
                        <span className="hh-xs hh-subtle">
                          个人可用永久积分：{fmtPoints(membership.user.topupAvailableMicros, scale)}
                        </span>
                      </div>
                      <div className="hh-row hh-gap-2">
                        <Input
                          size="sm"
                          type="number"
                          min={1}
                          style={{ width: 130 }}
                          value={fundPts}
                          onChange={(e) => setFundPts(e.target.value)}
                          placeholder="划入积分数"
                        />
                        <Input
                          size="sm"
                          className="hh-grow"
                          value={fundNote}
                          onChange={(e) => setFundNote(e.target.value)}
                          placeholder="备注（如：本周短剧分镜预算）"
                        />
                        <Button size="sm" variant="primary" loading={funding} onClick={handleFundFromPersonal}>
                          立即划入
                        </Button>
                      </div>
                      <div className="hh-xs hh-subtle">
                        注：仅独立充值/卡密兑换的永久积分支持划入团队池；一机一码机器绑定附赠积分不可跨账号划转。
                      </div>
                    </div>
                  </Card>
                </FormGrid>
              </div>
            </Panel>
          )}

          {/* 3. 小组成员名册与配额上限表 */}
          <Panel
            title={`小组成员与算力配额列表 (${members.length})`}
            subtitle={isLeader ? "点击「配额」可为任意组员设置每日、每月及总累计积分消耗上限（0 表示不限额）" : "查看组内成员与消费状态"}
            icon={<Sliders />}
            flush
          >
            <Table flush compact columns={memberColumns} data={members} rowKey={(m) => m.userId} empty="暂无成员数据" />
          </Panel>

          {/* 4. 小组共享算力池实时流水账本 */}
          <Panel
            title={`小组共享资金池审计流水 (${teamLedgers.length})`}
            subtitle="记录负责人充值/划转与每位组员在影策画布及工具箱的预冻、实结与退回明细"
            icon={<ReceiptText />}
            flush
          >
            <Table
              flush
              compact
              columns={teamLedgerCols}
              data={teamLedgers}
              rowKey={(r) => r.id}
              empty="暂无小组资金池流水记录"
            />
          </Panel>
        </>
      )}

      {/* ==================== 弹窗 1：自助新建小组 ==================== */}
      {showCreateModal && (
        <Dialog
          open
          size="md"
          icon={<Users size={18} />}
          title="创建团队小组（成为小组统一负责人）"
          description="创建后您将作为本小组统一负责人管理共享资金池与成员配额"
          onClose={() => setShowCreateModal(false)}
          footer={
            <>
              <Button onClick={() => setShowCreateModal(false)}>取消</Button>
              <Button variant="primary" loading={creatingTeam} onClick={handleCreateTeam}>
                立即创建小组
              </Button>
            </>
          }
        >
          <div className="hh-col hh-gap-3">
            <Field label="小组名称" required hint="例如：影策短剧制作一组 / 后期精修二组">
              <Input
                autoFocus
                value={newTeamName}
                onChange={(e) => setNewTeamName(e.target.value)}
                placeholder="请输入 2 ~ 48 字的小组名称"
              />
            </Field>
            <Field label="小组职责说明（选填）">
              <Input
                value={newTeamDesc}
                onChange={(e) => setNewTeamDesc(e.target.value)}
                placeholder="例如：负责海外短剧剧本拆解与分镜生成"
              />
            </Field>
            <Field
              label="初始从个人永久积分划入小组池（选填，0 表示建组后再充值）"
              hint={`当前个人永久积分余额：${fmtPoints(membership.user.topupAvailableMicros, scale)} 积分`}
            >
              <Input
                type="number"
                min={0}
                value={initialTransferPts}
                onChange={(e) => setInitialTransferPts(e.target.value)}
              />
            </Field>
          </div>
        </Dialog>
      )}

      {/* ==================== 弹窗 2：负责人直接拉人入组 ==================== */}
      {showAddMemberModal && detail && (
        <Dialog
          open
          size="md"
          icon={<UserPlus size={18} />}
          title={`添加成员至「${detail.name}」`}
          onClose={() => setShowAddMemberModal(false)}
          footer={
            <>
              <Button onClick={() => setShowAddMemberModal(false)}>取消</Button>
              <Button variant="primary" loading={addingMember} onClick={handleAddMemberDirect}>
                确认加入并生效配额
              </Button>
            </>
          }
        >
          <div className="hh-col hh-gap-3">
            <Field label="成员登录用户名或用户 ID" required>
              <Input
                autoFocus
                value={addMemberAccount}
                onChange={(e) => setAddMemberAccount(e.target.value)}
                placeholder="请输入已注册的用户名或 usr_xxx"
              />
            </Field>
            <Field label="组内备注昵称（选填）">
              <Input
                value={addMemberDisplay}
                onChange={(e) => setAddMemberDisplay(e.target.value)}
                placeholder="留空自动使用账号昵称"
              />
            </Field>
            <FormGrid cols={3}>
              <Field label="每日上限 (0不限)">
                <Input type="number" min={0} value={addDailyCap} onChange={(e) => setAddDailyCap(e.target.value)} />
              </Field>
              <Field label="每月上限 (0不限)">
                <Input type="number" min={0} value={addMonthlyCap} onChange={(e) => setAddMonthlyCap(e.target.value)} />
              </Field>
              <Field label="总累计上限 (0不限)">
                <Input type="number" min={0} value={addTotalCap} onChange={(e) => setAddTotalCap(e.target.value)} />
              </Field>
            </FormGrid>
          </div>
        </Dialog>
      )}

      {/* ==================== 弹窗 3：编辑成员日/月/总配额 ==================== */}
      {editingMember && detail && (
        <Dialog
          open
          size="md"
          icon={<Sliders size={18} />}
          title={`成员算力配额管控 · ${editingMember.displayName}`}
          description="0 表示不设上限；超限或关闭开关后该成员无法继续消耗本小组资金池"
          onClose={() => setEditingMember(null)}
          footer={
            <>
              <Button onClick={() => setEditingMember(null)}>取消</Button>
              <Button variant="primary" loading={savingQuota} onClick={handleSaveQuota}>
                保存配额设置
              </Button>
            </>
          }
        >
          <div className="hh-col hh-gap-3">
            <Switch
              checked={editEnabled}
              onChange={setEditEnabled}
              label={editEnabled ? "允许该成员使用本小组共享算力池" : "暂停该成员使用本小组算力池"}
            />
            <FormGrid cols={3}>
              <Field label="每日积分上限 (0=不限)" hint={`今日已用 ${fmtPoints(editingMember.dailyUsedMicros, scale)}`}>
                <Input type="number" min={0} value={editDaily} onChange={(e) => setEditDaily(e.target.value)} />
              </Field>
              <Field label="每月积分上限 (0=不限)" hint={`本月已用 ${fmtPoints(editingMember.monthlyUsedMicros, scale)}`}>
                <Input type="number" min={0} value={editMonthly} onChange={(e) => setEditMonthly(e.target.value)} />
              </Field>
              <Field label="总累计上限 (0=不限)" hint={`累计已用 ${fmtPoints(editingMember.totalUsedMicros, scale)}`}>
                <Input type="number" min={0} value={editTotal} onChange={(e) => setEditTotal(e.target.value)} />
              </Field>
            </FormGrid>
            <Field label="岗位 / 预算备注（仅负责人可见）">
              <Input
                value={editNote}
                onChange={(e) => setEditNote(e.target.value)}
                placeholder="例如：分镜师日预算 200 分"
              />
            </Field>
          </div>
        </Dialog>
      )}

      {/* ==================== 弹窗 4：移交小组统一负责人 ==================== */}
      {showTransferLeader && detail && (
        <Dialog
          open
          size="sm"
          icon={<ArrowRightLeft size={18} />}
          title={`移交「${detail.name}」统一负责人`}
          description="移交后对方将接管本小组资金池充值、邀请码与成员配额管控权限，您保留组员身份"
          onClose={() => setShowTransferLeader(false)}
          footer={
            <>
              <Button onClick={() => setShowTransferLeader(false)}>取消</Button>
              <Button variant="primary" loading={transferringLeader} onClick={handleTransferLeader}>
                确认移交负责人
              </Button>
            </>
          }
        >
          <Field label="新负责人的用户名或用户 ID" required>
            <Input
              autoFocus
              value={nextLeaderAccount}
              onChange={(e) => setNextLeaderAccount(e.target.value)}
              placeholder="请输入组内成员或目标用户的用户名"
            />
          </Field>
        </Dialog>
      )}
    </div>
  );
}
