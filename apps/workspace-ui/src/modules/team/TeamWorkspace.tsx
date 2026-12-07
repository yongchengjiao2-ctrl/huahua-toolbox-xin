import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import {
  AlertTriangle,
  ArrowRight,
  BookOpen,
  Check,
  ClipboardList,
  Copy,
  Database,
  Download,
  Edit3,
  FolderKanban,
  Headphones,
  KeyRound,
  Laptop,
  Lock,
  Plus,
  Puzzle,
  ReceiptText,
  RefreshCw,
  Save,
  ShieldCheck,
  Sparkles,
  Trash2,
  TrendingUp,
  UserPlus,
  Users,
  Wallet,
  Waypoints,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { clsx, copyText, fmtBytes, fmtDateTime, fmtMoney } from "@/core/format";
import { navigate } from "@/core/router";
import {
  useTeamStore,
  type ExpenseSummary,
  type LiveResourceBucket,
  type SharedResource,
  type SpendLedgerEntry,
  type TeamMember,
} from "@/core/team";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  SearchInput,
  Segmented,
  Select,
  Switch,
  Tabs,
  Textarea,
  confirm,
  toast,
} from "@/ui";
import s from "./team.module.css";

type SubTab = "overview" | "ledger" | "members" | "resources";
type RangeKey = "today" | "7d" | "30d" | "month" | "all";

const TOOL_PRESETS = [
  { value: "yingce-collab-canvas", label: "影策无限画布" },
  { value: "tts-studio", label: "TTS 配音工坊" },
  { value: "codex-edit", label: "花花剪辑" },
  { value: "drama-roughcut", label: "剧集粗剪" },
  { value: "series-workflow", label: "智能分集" },
  { value: "831-episode-download", label: "831 助手工作台" },
  { value: "ai-manga-assistant", label: "AI 漫剧助手" },
  { value: "subtitle-removal", label: "去字幕修复" },
  { value: "cover-generator", label: "封面生成" },
  { value: "general", label: "其他团队算力/素材费用" },
];

const RESOURCE_TYPE_OPTIONS = [
  { value: "drama", label: "剧集台账 / 成片" },
  { value: "audio", label: "配乐 / 音效库" },
  { value: "skill", label: "Skill / 提示词资产" },
  { value: "canvas", label: "影策画布房间" },
  { value: "script", label: "831 剧本 / 分镜" },
  { value: "asset", label: "通用共享素材" },
];

function roleBadge(role: string) {
  if (role === "owner") return <Badge tone="accent">管理员</Badge>;
  if (role === "admin") return <Badge tone="info">协管</Badge>;
  return <Badge tone="neutral">成员</Badge>;
}

function entryTypeBadge(t: string) {
  if (t === "topup") return <Badge tone="success">充值</Badge>;
  if (t === "refund") return <Badge tone="info">退款</Badge>;
  if (t === "adjust") return <Badge tone="warning">调账</Badge>;
  return <Badge tone="danger">消费</Badge>;
}

function bucketIcon(type: string) {
  switch (type) {
    case "dramas":
      return <ClipboardList size={18} />;
    case "audio":
      return <Headphones size={18} />;
    case "skills":
      return <Puzzle size={18} />;
    case "canvas":
      return <Waypoints size={18} />;
    case "scripts":
      return <BookOpen size={18} />;
    default:
      return <FolderKanban size={18} />;
  }
}

export function TeamWorkspace() {
  const team = useTeamStore((st) => st.team);
  const enabled = useTeamStore((st) => st.enabled);
  const personalMode = useTeamStore((st) => st.personalMode);
  const members = useTeamStore((st) => st.members);
  const activeSeat = useTeamStore((st) => st.activeSeat);
  const devices = useTeamStore((st) => st.devices);
  const database = useTeamStore((st) => st.database);
  const sharedBalance = useTeamStore((st) => st.sharedBalance);
  const isOwner = useTeamStore((st) => st.isOwner);
  const loadingState = useTeamStore((st) => st.loading);
  const loaded = useTeamStore((st) => st.loaded);

  const loadState = useTeamStore((st) => st.loadState);
  const enableTeam = useTeamStore((st) => st.enableTeam);
  const selectSeat = useTeamStore((st) => st.selectSeat);
  const switchToPersonalMode = useTeamStore((st) => st.switchToPersonalMode);
  const switchToTeamMode = useTeamStore((st) => st.switchToTeamMode);
  const leaveTeam = useTeamStore((st) => st.leaveTeam);
  const rotateInviteCode = useTeamStore((st) => st.rotateInviteCode);
  const joinByInviteCode = useTeamStore((st) => st.joinByInviteCode);
  const addMember = useTeamStore((st) => st.addMember);
  const updateMember = useTeamStore((st) => st.updateMember);
  const removeMember = useTeamStore((st) => st.removeMember);

  const [subTab, setSubTab] = useState<SubTab>("overview");
  const [switchingMode, setSwitchingMode] = useState(false);
  const [rangeKey, setRangeKey] = useState<RangeKey>("month");
  const [summary, setSummary] = useState<ExpenseSummary | null>(null);
  const [summaryLoading, setSummaryLoading] = useState(false);

  // Ledger tab state
  const [ledgerItems, setLedgerItems] = useState<SpendLedgerEntry[]>([]);
  const [ledgerTotal, setLedgerTotal] = useState(0);
  const [ledgerLoading, setLedgerLoading] = useState(false);
  const [ledgerMember, setLedgerMember] = useState("all");
  const [ledgerTool, setLedgerTool] = useState("all");
  const [ledgerType, setLedgerType] = useState("all");
  const [ledgerQuery, setLedgerQuery] = useState("");
  const [ledgerOffset, setLedgerOffset] = useState(0);
  const ledgerLimit = 30;

  // Resources tab state
  const [buckets, setBuckets] = useState<LiveResourceBucket[]>([]);
  const [resources, setResources] = useState<SharedResource[]>([]);
  const [resourcesLoading, setResourcesLoading] = useState(false);

  // Setup / config form state
  const [cfgName, setCfgName] = useState("花花短剧创作团队");
  const [cfgEnabled, setCfgEnabled] = useState(true);
  const [cfgMaxSeats, setCfgMaxSeats] = useState("10");
  const [cfgPointsPerYuan, setCfgPointsPerYuan] = useState("100");
  const [cfgBudgetYuan, setCfgBudgetYuan] = useState("500");
  const [cfgShareDramas, setCfgShareDramas] = useState(true);
  const [cfgShareAudio, setCfgShareAudio] = useState(true);
  const [cfgShareSkills, setCfgShareSkills] = useState(true);
  const [cfgShareCanvas, setCfgShareCanvas] = useState(true);
  const [cfgShareScripts, setCfgShareScripts] = useState(true);
  const [savingCfg, setSavingCfg] = useState(false);

  // Invite join form state
  const [joinCode, setJoinCode] = useState("");
  const [joinName, setJoinName] = useState("");
  const [joining, setJoining] = useState(false);
  const [rotating, setRotating] = useState(false);

  // Dialog: Record Expense
  const [recordOpen, setRecordOpen] = useState(false);
  const [recMemberId, setRecMemberId] = useState("");
  const [recEntryType, setRecEntryType] = useState<"spend" | "topup" | "refund">("spend");
  const [recToolId, setRecToolId] = useState("yingce-collab-canvas");
  const [recAmountYuan, setRecAmountYuan] = useState("");
  const [recPoints, setRecPoints] = useState("");
  const [recDesc, setRecDesc] = useState("");
  const [recording, setRecording] = useState(false);

  // Dialog: Add / Edit Member
  const [memberDlgOpen, setMemberDlgOpen] = useState(false);
  const [editingMember, setEditingMember] = useState<TeamMember | null>(null);
  const [memName, setMemName] = useState("");
  const [memRole, setMemRole] = useState("member");
  const [memBudgetYuan, setMemBudgetYuan] = useState("");
  const [memPin, setMemPin] = useState("");
  const [memClearPin, setMemClearPin] = useState(false);
  const [savingMember, setSavingMember] = useState(false);

  // Dialog: PIN prompt when switching seat from member cards
  const [pinSeatTarget, setPinSeatTarget] = useState<TeamMember | null>(null);
  const [pinSeatValue, setPinSeatValue] = useState("");
  const [switchingSeat, setSwitchingSeat] = useState(false);

  // Dialog: Register Shared Resource
  const [resDlgOpen, setResDlgOpen] = useState(false);
  const [resType, setResType] = useState("drama");
  const [resTitle, setResTitle] = useState("");
  const [resRefId, setResRefId] = useState("");
  const [resNotes, setResNotes] = useState("");
  const [savingRes, setSavingRes] = useState(false);

  // Sync team settings form when team loads
  useEffect(() => {
    if (!team) return;
    setCfgName(team.name || "花花短剧创作团队");
    setCfgEnabled(Boolean(team.enabled));
    setCfgMaxSeats(String(team.maxSeats || 10));
    setCfgPointsPerYuan(String(team.pointsPerYuan || 100));
    setCfgBudgetYuan(team.monthlyBudgetFen ? String(team.monthlyBudgetFen / 100) : "0");
    setCfgShareDramas(Boolean(team.shareDramas));
    setCfgShareAudio(Boolean(team.shareAudio));
    setCfgShareSkills(Boolean(team.shareSkills));
    setCfgShareCanvas(Boolean(team.shareCanvas));
    setCfgShareScripts(Boolean(team.shareScripts));
  }, [team]);

  const loadSummary = useCallback(async (rk: RangeKey) => {
    setSummaryLoading(true);
    try {
      const res = await api<{ ok: boolean; summary: ExpenseSummary }>(
        "/api/v1/team/expenses/summary" + qs({ range: rk })
      );
      setSummary(res.summary || null);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSummaryLoading(false);
    }
  }, []);

  const loadLedger = useCallback(async () => {
    setLedgerLoading(true);
    try {
      const res = await api<{ ok: boolean; items: SpendLedgerEntry[]; total: number }>(
        "/api/v1/team/expenses/ledger" +
          qs({
            memberId: ledgerMember === "all" ? "" : ledgerMember,
            toolId: ledgerTool === "all" ? "" : ledgerTool,
            entryType: ledgerType === "all" ? "" : ledgerType,
            q: ledgerQuery.trim(),
            limit: ledgerLimit,
            offset: ledgerOffset,
          })
      );
      setLedgerItems(Array.isArray(res.items) ? res.items : []);
      setLedgerTotal(Number(res.total || 0));
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLedgerLoading(false);
    }
  }, [ledgerMember, ledgerTool, ledgerType, ledgerQuery, ledgerOffset]);

  const loadResources = useCallback(async () => {
    setResourcesLoading(true);
    try {
      const res = await api<{ ok: boolean; buckets: LiveResourceBucket[]; resources: SharedResource[] }>(
        "/api/v1/team/resources"
      );
      setBuckets(Array.isArray(res.buckets) ? res.buckets : []);
      setResources(Array.isArray(res.resources) ? res.resources : []);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setResourcesLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadState();
  }, [loadState]);

  useEffect(() => {
    if (team && subTab === "overview") {
      void loadSummary(rangeKey);
    }
  }, [team, subTab, rangeKey, loadSummary]);

  useEffect(() => {
    if (team && subTab === "ledger") {
      void loadLedger();
    }
  }, [team, subTab, loadLedger]);

  useEffect(() => {
    if (subTab === "resources") {
      void loadResources();
    }
  }, [subTab, loadResources]);

  const refreshAll = async () => {
    await loadState();
    if (subTab === "overview") await loadSummary(rangeKey);
    if (subTab === "ledger") await loadLedger();
    if (subTab === "resources") await loadResources();
  };

  const handleSaveTeamConfig = async (e?: FormEvent, forceEnable?: boolean) => {
    e?.preventDefault();
    const maxSeats = Math.max(1, Math.min(200, Number.parseInt(cfgMaxSeats, 10) || 10));
    const pointsPerYuan = Math.max(1, Number.parseInt(cfgPointsPerYuan, 10) || 100);
    const budgetYuan = Math.max(0, Number.parseFloat(cfgBudgetYuan) || 0);
    setSavingCfg(true);
    try {
      await enableTeam({
        name: cfgName.trim() || "花花创作团队",
        enabled: forceEnable !== undefined ? forceEnable : cfgEnabled,
        maxSeats,
        pointsPerYuan,
        monthlyBudgetFen: Math.round(budgetYuan * 100),
        shareDramas: cfgShareDramas,
        shareAudio: cfgShareAudio,
        shareSkills: cfgShareSkills,
        shareCanvas: cfgShareCanvas,
        shareScripts: cfgShareScripts,
      });
      toast.success(team ? "团队配置已保存到 SQLite 数据库" : "团队模式已开启，已自动创建管理员席位 S01");
      await loadSummary(rangeKey);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSavingCfg(false);
    }
  };

  const handleJoinTeam = async (e: FormEvent) => {
    e.preventDefault();
    if (!joinCode.trim()) {
      toast.warning("请输入团队邀请码（格式 HHT-XXXX-XXXX）");
      return;
    }
    setJoining(true);
    try {
      const res = await joinByInviteCode(joinCode.trim(), joinName.trim() || undefined);
      toast.success(`已加入「${res.team.name}」，分配席位 ${res.member.seatCode} (${res.member.displayName})`);
      setJoinCode("");
      setJoinName("");
      await loadSummary(rangeKey);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setJoining(false);
    }
  };

  const handleRotateInvite = async () => {
    setRotating(true);
    try {
      const code = await rotateInviteCode();
      toast.success(`邀请码已重置为 ${code}`);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setRotating(false);
    }
  };

  const openRecordDialog = () => {
    setRecMemberId(activeSeat?.id || members[0]?.id || "");
    setRecEntryType("spend");
    setRecToolId("yingce-collab-canvas");
    setRecAmountYuan("");
    setRecPoints("");
    setRecDesc("");
    setRecordOpen(true);
  };

  const handleRecordExpense = async (e: FormEvent) => {
    e.preventDefault();
    const yuan = Number.parseFloat(recAmountYuan) || 0;
    const pts = Number.parseFloat(recPoints) || 0;
    if (yuan <= 0 && pts <= 0) {
      toast.warning("请填写消费金额（元）或消耗积分");
      return;
    }
    const preset = TOOL_PRESETS.find((p) => p.value === recToolId);
    setRecording(true);
    try {
      await api("/api/v1/team/expenses/record", {
        method: "POST",
        body: {
          memberId: recMemberId || undefined,
          entryType: recEntryType,
          toolId: recToolId,
          toolName: preset?.label || recToolId,
          actionDesc: recDesc.trim() || `${preset?.label || "团队费用"} 手动记账`,
          amountFen: yuan > 0 ? Math.round(yuan * 100) : 0,
          points: pts > 0 ? pts : 0,
        },
      });
      toast.success("费用已写入团队 SQLite 账本并同步统计");
      setRecordOpen(false);
      await loadState({ silent: true });
      await loadSummary(rangeKey);
      if (subTab === "ledger") await loadLedger();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setRecording(false);
    }
  };

  const handleExportCSV = async () => {
    try {
      await downloadFile(
        "/api/v1/team/expenses/export.csv" +
          qs({
            memberId: ledgerMember === "all" ? "" : ledgerMember,
            toolId: ledgerTool === "all" ? "" : ledgerTool,
            entryType: ledgerType === "all" ? "" : ledgerType,
            q: ledgerQuery.trim(),
          }),
        "huahua-team-expenses.csv"
      );
      toast.success("已导出 Excel 兼容 UTF-8 对账单 CSV");
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const openAddMemberDialog = () => {
    setEditingMember(null);
    setMemName("");
    setMemRole("member");
    setMemBudgetYuan("");
    setMemPin("");
    setMemClearPin(false);
    setMemberDlgOpen(true);
  };

  const openEditMemberDialog = (m: TeamMember) => {
    setEditingMember(m);
    setMemName(m.displayName);
    setMemRole(m.role);
    setMemBudgetYuan(m.monthlyBudgetFen ? String(m.monthlyBudgetFen / 100) : "");
    setMemPin("");
    setMemClearPin(false);
    setMemberDlgOpen(true);
  };

  const handleSaveMember = async (e: FormEvent) => {
    e.preventDefault();
    if (!memName.trim()) {
      toast.warning("请输入成员名称（如：剪辑师-小王）");
      return;
    }
    const budgetFen = Math.max(0, Math.round((Number.parseFloat(memBudgetYuan) || 0) * 100));
    setSavingMember(true);
    try {
      if (editingMember) {
        await updateMember(editingMember.id, {
          displayName: memName.trim(),
          role: editingMember.role === "owner" ? undefined : memRole,
          monthlyBudgetFen: budgetFen,
          pin: memPin.trim() || undefined,
          clearPin: memClearPin,
        });
        toast.success(`已更新成员「${memName.trim()}」`);
      } else {
        const created = await addMember({
          displayName: memName.trim(),
          role: memRole,
          monthlyBudgetFen: budgetFen,
          pin: memPin.trim() || undefined,
        });
        toast.success(`已新增席位 ${created.seatCode} · ${created.displayName}`);
      }
      setMemberDlgOpen(false);
      void loadSummary(rangeKey);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSavingMember(false);
    }
  };

  const handleSwitchMemberSeat = async (m: TeamMember) => {
    if (m.hasPin) {
      setPinSeatTarget(m);
      setPinSeatValue("");
      return;
    }
    setSwitchingSeat(true);
    try {
      await selectSeat(m.id, "");
      toast.success(`当前操作席位已切换为「${m.displayName}」`);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSwitchingSeat(false);
    }
  };

  const handleConfirmPinSwitch = async (e: FormEvent) => {
    e.preventDefault();
    if (!pinSeatTarget) return;
    setSwitchingSeat(true);
    try {
      await selectSeat(pinSeatTarget.id, pinSeatValue.trim());
      toast.success(`验证通过，已切换为「${pinSeatTarget.displayName}」`);
      setPinSeatTarget(null);
      setPinSeatValue("");
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSwitchingSeat(false);
    }
  };

  const handleRemoveMember = async (m: TeamMember) => {
    const ok = await confirm({
      title: `移除或停用席位「${m.displayName}」？`,
      message: "若该成员已有历史消费账单，系统会自动转为「已停用」以保留完整财务审计记录；若无消费流水则直接删除。",
      confirmText: "确认执行",
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await removeMember(m.id);
      toast.success(res.message);
      void loadSummary(rangeKey);
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const handleToggleMemberStatus = async (m: TeamMember) => {
    const nextStatus = m.status === "active" ? "disabled" : "active";
    try {
      await updateMember(m.id, { status: nextStatus });
      toast.success(nextStatus === "active" ? `已恢复席位「${m.displayName}」` : `已停用席位「${m.displayName}」`);
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const handleRegisterResource = async (e: FormEvent) => {
    e.preventDefault();
    if (!resTitle.trim()) {
      toast.warning("请输入共享资源名称");
      return;
    }
    setSavingRes(true);
    try {
      await api("/api/v1/team/resources", {
        method: "POST",
        body: {
          resourceType: resType,
          resourceId: resRefId.trim() || undefined,
          title: resTitle.trim(),
          metaJson: JSON.stringify({ note: resNotes.trim() }),
        },
      });
      toast.success("已登记至团队共享资源池");
      setResDlgOpen(false);
      setResTitle("");
      setResRefId("");
      setResNotes("");
      await loadResources();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSavingRes(false);
    }
  };

  const handleDeleteResource = async (r: SharedResource) => {
    try {
      await api(`/api/v1/team/resources/${encodeURIComponent(r.id)}`, { method: "DELETE" });
      toast.success("已移除该共享资源记录");
      await loadResources();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  // Derived KPI stats
  const activeMembers = useMemo(() => members.filter((m) => m.status === "active"), [members]);
  const topSpender = summary?.members?.[0] || null;
  const avgSpendYuan = useMemo(() => {
    if (!summary || !summary.members.length) return 0;
    const denom = summary.activeMemberCount > 0 ? summary.activeMemberCount : summary.members.length;
    return summary.totalSpendYuan / denom;
  }, [summary]);

  const maxDailySpend = useMemo(() => {
    if (!summary?.dailyTrend?.length) return 1;
    return Math.max(1, ...summary.dailyTrend.map((d) => d.spendFen));
  }, [summary]);

  if (!loaded && loadingState) {
    return <LoadingBlock rows={6} label="正在加载团队模式与 SQLite 账本..." />;
  }

  /* ============================================================================
     未创建团队时的 1 键开启 + 邀请码加入引导页
     ============================================================================ */
  const guidePanel = (
    <div
      className={s.card}
      style={{
        display: "grid",
        gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))",
        gap: 12,
        padding: 14,
      }}
    >
      <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
        <strong className="hh-sm">① 席位共享模式（同一主账号多机登录）</strong>
        <span className="hh-xs hh-subtle" style={{ lineHeight: 1.55 }}>
          开启团队后突破单机绑定，多台电脑用同一主账号或邀请码登录并切换个人席位（S01/S02），共用剧集台账、审片单、音频库、Skill 与积分池，每笔消耗按席位独立记账。
        </span>
      </div>
      <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
        <strong className="hh-sm">② 独立账号小组算力池（会员中心）</strong>
        <span className="hh-xs hh-subtle" style={{ lineHeight: 1.55 }}>
          每位成员使用各自独立账号，由统一负责人发放邀请码组建小组，共享负责人充值的团队积分池，并可对每人设置日/月额度上限，随时可切回「仅扣个人账本」。
        </span>
      </div>
      <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
        <strong className="hh-sm">③ 影策实时协同画布 & 审片协同</strong>
        <span className="hh-xs hh-subtle" style={{ lineHeight: 1.55 }}>
          通过房间邀请码多人同屏编辑无限分镜画布（实时光标与节点锁），以及在「审片工作台」共享剧本、逐帧时间轴问题打点与修改意见文档。
        </span>
      </div>
      <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
        <strong className="hh-sm">④ 局域网直连聊天 / 双活 NAS / 草稿库</strong>
        <span className="hh-xs hh-subtle" style={{ lineHeight: 1.55 }}>
          同一 Wi‑Fi / 局域网自动发现身边花花成员建群互传文件，挂载团队 SMB NAS 素材盘与剪映草稿共享库，个人与团队模式均可随时一键无损互切。
        </span>
      </div>
    </div>
  );

  if (!team) {
    return (
      <div className={s.root}>
        <div className={s.hero}>
          <div>
            <div className={s.heroTitle}>
              <Users size={22} style={{ color: "var(--accent)" }} />
              <span>团队模式 · 多人共享协同与独立账单</span>
              <Badge tone="neutral">当前：个人独立模式</Badge>
            </div>
            <p className={s.heroDesc}>
              当前处于个人模式，所有资产与积分均归属您个人空间。需要多人协同时，可开启团队席位共享或通过邀请码加入团队，随时可一键切回个人模式。
            </p>
          </div>
        </div>

        {guidePanel}

        <div className={s.setupGrid}>
          <form className={s.card} onSubmit={(e) => void handleSaveTeamConfig(e, true)}>
            <div className={s.cardHead}>
              <div className={s.cardTitle}>
                <Sparkles size={16} style={{ color: "var(--accent)" }} />
                一键开启本账号的团队模式
              </div>
              <Badge tone="accent">自动创建 S01 管理员席位</Badge>
            </div>
            <Field label="团队名称" required>
              <Input
                value={cfgName}
                onChange={(e) => setCfgName(e.target.value)}
                placeholder="例如：花花短剧一部 / 漫剧剪辑工作室"
              />
            </Field>
            <FormGrid cols={3}>
              <Field label="最大席位 / 设备数" hint="允许同时共享登录的设备上限">
                <Input
                  type="number"
                  min={1}
                  max={200}
                  value={cfgMaxSeats}
                  onChange={(e) => setCfgMaxSeats(e.target.value)}
                />
              </Field>
              <Field label="积分汇率 (1元 = 多少积分)" hint="默认 100 积分 = ¥1.00">
                <Input
                  type="number"
                  min={1}
                  value={cfgPointsPerYuan}
                  onChange={(e) => setCfgPointsPerYuan(e.target.value)}
                />
              </Field>
              <Field label="团队月度预算 (¥)" hint="0 表示不限制">
                <Input
                  type="number"
                  min={0}
                  step="0.01"
                  value={cfgBudgetYuan}
                  onChange={(e) => setCfgBudgetYuan(e.target.value)}
                />
              </Field>
            </FormGrid>

            <div className={s.switchGrid}>
              <div className={s.switchTile}>
                <span>共享剧集台账</span>
                <Switch checked={cfgShareDramas} onChange={setCfgShareDramas} />
              </div>
              <div className={s.switchTile}>
                <span>共享音乐音效库</span>
                <Switch checked={cfgShareAudio} onChange={setCfgShareAudio} />
              </div>
              <div className={s.switchTile}>
                <span>共享 Skill 技能</span>
                <Switch checked={cfgShareSkills} onChange={setCfgShareSkills} />
              </div>
              <div className={s.switchTile}>
                <span>共享影策画布</span>
                <Switch checked={cfgShareCanvas} onChange={setCfgShareCanvas} />
              </div>
              <div className={s.switchTile}>
                <span>共享 831 剧本</span>
                <Switch checked={cfgShareScripts} onChange={setCfgShareScripts} />
              </div>
            </div>

            <div className="hh-between hh-row-wrap">
              <span className="hh-xs hh-subtle">
                数据持久化于 <code className="hh-mono">{database?.fileName || "huahua_team_v6.db"}</code>（SQLite WAL）
              </span>
              <Button type="submit" variant="primary" icon={<Users size={15} />} loading={savingCfg}>
                立即开启团队模式
              </Button>
            </div>
          </form>

          <form className={s.card} onSubmit={(e) => void handleJoinTeam(e)}>
            <div className={s.cardHead}>
              <div className={s.cardTitle}>
                <UserPlus size={16} />
                通过邀请码加入已有团队
              </div>
            </div>
            <p className="hh-small hh-muted" style={{ lineHeight: 1.6 }}>
              如果你是团队成员，输入主账号管理员提供的团队邀请码（如 <code>HHT-XXXX-XXXX</code>），即可接入共享资源池并领取个人席位，也可随时退出切回个人模式。
            </p>
            <Field label="团队邀请码" required>
              <Input
                mono
                value={joinCode}
                onChange={(e) => setJoinCode(e.target.value.toUpperCase())}
                placeholder="HHT-XXXX-XXXX"
              />
            </Field>
            <Field label="你的成员名称" hint="将展示在团队费用排行榜与流水账单中">
              <Input
                value={joinName}
                onChange={(e) => setJoinName(e.target.value)}
                placeholder="例如：剪辑师-小王"
              />
            </Field>
            <div style={{ marginTop: "auto", display: "flex", justifyContent: "flex-end" }}>
              <Button type="submit" variant="secondary" icon={<ArrowRight size={14} />} loading={joining}>
                加入共享团队
              </Button>
            </div>
          </form>
        </div>
      </div>
    );
  }

  /* ============================================================================
     已创建团队的主控制台（4 大子页签 + 一键切回个人模式 / 退出团队）
     ============================================================================ */
  return (
    <div className={s.root}>
      {/* 顶部团队状态卡 */}
      <div className={s.hero}>
        <div style={{ minWidth: 0, flex: 1 }}>
          <div className={s.heroTitle}>
            <Users size={21} style={{ color: "var(--accent)" }} />
            <span>{team.name}</span>
            <Badge tone={enabled ? "success" : personalMode ? "info" : "warning"} dot>
              {enabled ? "团队模式运行中" : personalMode ? "已切回个人模式" : "团队模式已暂停"}
            </Badge>
            {enabled && activeSeat && (
              <Badge tone="accent">
                当前操作席位：{activeSeat.seatCode} · {activeSeat.displayName}
              </Badge>
            )}
          </div>
          <p className={s.heroDesc}>
            {enabled
              ? `当前处于团队共享模式 · 汇率 ${team.pointsPerYuan} 积分 = ¥1.00 · 如需单独使用个人资产与个人账本，点击右侧「切回个人模式」即可立即切换。`
              : "当前已切回个人独立模式（操作与扣费均归属您个人空间）；下方历史团队账单仍可随时查阅，也可一键恢复团队模式。"}
          </p>
        </div>
        <div className={s.heroActions}>
          <div className={s.inviteBox}>
            <span className="hh-xs hh-subtle">邀请码</span>
            <span className={s.inviteCode}>{team.inviteCode}</span>
            <Button
              size="sm"
              variant="ghost"
              icon={<Copy size={12} />}
              onClick={async () => {
                await copyText(team.inviteCode);
                toast.success(`已复制团队邀请码 ${team.inviteCode}`);
              }}
            >
              复制
            </Button>
          </div>
          {enabled ? (
            <Button
              size="sm"
              variant="secondary"
              loading={switchingMode}
              onClick={async () => {
                setSwitchingMode(true);
                try {
                  await switchToPersonalMode();
                  toast.success("已切回个人独立模式");
                } catch (err) {
                  toast.error(errMsg(err));
                } finally {
                  setSwitchingMode(false);
                }
              }}
            >
              切回个人模式
            </Button>
          ) : (
            <Button
              size="sm"
              variant="primary"
              loading={switchingMode}
              onClick={async () => {
                setSwitchingMode(true);
                try {
                  await switchToTeamMode();
                  toast.success("已切换回团队共享模式");
                } catch (err) {
                  toast.error(errMsg(err));
                } finally {
                  setSwitchingMode(false);
                }
              }}
            >
              恢复团队模式
            </Button>
          )}
          {!isOwner && (
            <Button
              size="sm"
              variant="danger-ghost"
              loading={switchingMode}
              onClick={async () => {
                const ok = await confirm({
                  title: `退出团队「${team.name}」？`,
                  message: "退出后将解除与该团队的席位绑定并回到您的个人独立空间，您的个人数据不受任何影响。",
                  confirmText: "确认退出并切回个人模式",
                  danger: true,
                });
                if (!ok) return;
                setSwitchingMode(true);
                try {
                  const msg = await leaveTeam();
                  toast.success(msg);
                } catch (err) {
                  toast.error(errMsg(err));
                } finally {
                  setSwitchingMode(false);
                }
              }}
            >
              退出团队
            </Button>
          )}
          <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void refreshAll()}>
            刷新
          </Button>
        </div>
      </div>

      {guidePanel}

      {!enabled && (
        <Alert
          tone="info"
          title={personalMode ? "当前已切回个人独立模式" : "团队模式当前处于暂停状态"}
          actions={
            <Button
              size="sm"
              variant="primary"
              loading={savingCfg || switchingMode}
              onClick={() => void switchToTeamMode()}
            >
              切回团队共享模式
            </Button>
          }
        >
          您现在的所有操作、资产保存与积分消耗均在个人独立空间进行，不再关联团队席位。
        </Alert>
      )}

      {/* 4 大功能页签 */}
      <Tabs<SubTab>
        value={subTab}
        onChange={(v) => setSubTab(v)}
        items={[
          { value: "overview", label: "费用总览与每人账单", icon: <TrendingUp size={14} /> },
          { value: "ledger", label: "逐笔消费流水", icon: <ReceiptText size={14} />, count: summary?.txCount || undefined },
          { value: "members", label: "成员席位与多设备共享", icon: <Users size={14} />, count: activeMembers.length },
          { value: "resources", label: "团队共享资源池", icon: <FolderKanban size={14} /> },
        ]}
      />

      {/* ===================== 子页签 1：费用总览与每人账单 ===================== */}
      {subTab === "overview" && (
        <>
          {/* 顶部 5 张 KPI 指标卡 */}
          <div className={s.kpiGrid}>
            <div className={clsx(s.kpiCard, s.kpiAccent)}>
              <div className={s.kpiLabel}>
                <Wallet size={13} />
                团队总花费
              </div>
              <div className={s.kpiValue}>{fmtMoney(summary?.totalSpendYuan ?? 0)}</div>
              <div className={s.kpiHint}>
                净花费 {fmtMoney(summary?.netSpendYuan ?? 0)} · {summary?.txCount ?? 0} 笔记录
              </div>
            </div>

            <div className={s.kpiCard}>
              <div className={s.kpiLabel}>
                <TrendingUp size={13} />
                人均 / 最高成员花费
              </div>
              <div className={s.kpiValue}>{fmtMoney(avgSpendYuan)}</div>
              <div className={s.kpiHint}>
                {topSpender && topSpender.spendFen > 0
                  ? `最高：${topSpender.displayName} ${fmtMoney(topSpender.spendYuan)}`
                  : "暂无成员消费记录"}
              </div>
            </div>

            <div className={s.kpiCard}>
              <div className={s.kpiLabel}>
                <Sparkles size={13} />
                共享账户余额
              </div>
              <div className={s.kpiValue}>
                {sharedBalance ? fmtMoney(sharedBalance.estimatedYuan) : "--"}
              </div>
              <div className={s.kpiHint}>
                {sharedBalance
                  ? `${sharedBalance.totalPoints.toFixed(0)} 积分 · ${sharedBalance.planName}`
                  : "主账号统一积分池"}
              </div>
            </div>

            <div className={s.kpiCard}>
              <div className={s.kpiLabel}>
                <Laptop size={13} />
                活跃成员与设备
              </div>
              <div className={s.kpiValue}>
                {activeMembers.length} / {team.maxSeats}
              </div>
              <div className={s.kpiHint}>
                已登设备 {devices.length} 台 · 本期消费 {summary?.activeMemberCount ?? 0} 人
              </div>
            </div>

            <div className={s.kpiCard}>
              <div className={s.kpiLabel}>
                <Database size={13} />
                SQLite 数据库
              </div>
              <div className={s.kpiValue} style={{ fontSize: 15 }}>
                {database?.journalMode?.toUpperCase() || "WAL"} 就绪
              </div>
              <div className={s.kpiHint} title={database?.path}>
                {database?.fileName || "huahua_team_v6.db"} · {fmtBytes(database?.sizeBytes || 0)}
              </div>
            </div>
          </div>

          {/* 周期筛选 + 操作按钮 */}
          <div className={s.toolbar}>
            <Segmented<RangeKey>
              value={rangeKey}
              onChange={(v) => setRangeKey(v)}
              items={[
                { value: "today", label: "今日" },
                { value: "7d", label: "近7天" },
                { value: "30d", label: "近30天" },
                { value: "month", label: "本月" },
                { value: "all", label: "全部" },
              ]}
            />
            <div className={s.toolbarGroup}>
              <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={openRecordDialog}>
                记一笔成员费用
              </Button>
              <Button size="sm" icon={<Download size={14} />} onClick={() => void handleExportCSV()}>
                导出 CSV 对账单
              </Button>
              <Button size="sm" variant="ghost" onClick={() => navigate("recharge-center")}>
                主账号充值
              </Button>
            </div>
          </div>

          {/* 团队整体预算告警 */}
          {summary && summary.overBudget && (
            <Alert tone="danger" icon={<AlertTriangle />} title="团队本期花费已超出月度预算">
              本期团队总花费 <strong>{fmtMoney(summary.totalSpendYuan)}</strong>，超出设定月预算{" "}
              <strong>{fmtMoney(summary.monthlyBudgetFen / 100)}</strong>（已用 {summary.budgetUsedPct.toFixed(1)}%）。
            </Alert>
          )}

          {/* 每人花费排行榜 */}
          <div className={s.card}>
            <div className={s.cardHead}>
              <div>
                <div className={s.cardTitle}>
                  <Users size={16} style={{ color: "var(--accent)" }} />
                  每人花费排行榜（点击成员可直达其逐笔消费流水）
                </div>
                <div className={s.cardSub}>
                  实时 SQLite GROUP BY 核算：精准展示团队每位成员消费金额（¥）、积分、笔数、占比与个人预算进度
                </div>
              </div>
              {summary && (
                <Badge tone="neutral">
                  充值合计 {fmtMoney(summary.totalTopupYuan)} · 退款 {fmtMoney(summary.totalRefundYuan)}
                </Badge>
              )}
            </div>

            {summaryLoading && !summary ? (
              <LoadingBlock rows={4} />
            ) : !summary || summary.members.length === 0 ? (
              <EmptyState
                compact
                title="暂无成员账单数据"
                description="添加团队成员席位或点击「记一笔成员费用」开始按成员统计消费"
                action={
                  <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={openRecordDialog}>
                    记一笔测试费用
                  </Button>
                }
              />
            ) : (
              <div className={s.rankList}>
                {summary.members.map((m, idx) => {
                  const barPct = summary.totalSpendFen > 0 ? Math.max(m.spendFen > 0 ? 4 : 0, m.sharePct) : 0;
                  return (
                    <div
                      key={m.memberId}
                      className={clsx(s.rankRow, m.overBudget && s.rankRowOver)}
                      role="button"
                      tabIndex={0}
                      onClick={() => {
                        setLedgerMember(m.memberId);
                        setLedgerOffset(0);
                        setSubTab("ledger");
                      }}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          setLedgerMember(m.memberId);
                          setLedgerOffset(0);
                          setSubTab("ledger");
                        }
                      }}
                    >
                      <div className={s.rankTop}>
                        <div className={s.rankIdentity}>
                          <span className={clsx(s.rankIdx, idx < 3 && m.spendFen > 0 && s.rankIdxTop)}>
                            {idx + 1}
                          </span>
                          <Avatar name={m.displayName} size={32} />
                          <div style={{ minWidth: 0 }}>
                            <div className={s.rankName}>
                              <span>{m.displayName}</span>
                              <Badge tone="neutral">{m.seatCode}</Badge>
                              {roleBadge(m.role)}
                              {m.status === "disabled" && <Badge tone="warning">已停用</Badge>}
                              {m.overBudget && (
                                <Badge tone="danger" icon={<AlertTriangle size={11} />}>
                                  超预算 {m.budgetUsedPct.toFixed(0)}%
                                </Badge>
                              )}
                            </div>
                            <div className={s.rankMeta}>
                              {m.txCount} 笔消费 · 主力工具：{m.topTool || "暂无"}
                              {m.lastSpendAt ? ` · 最近消费 ${fmtDateTime(m.lastSpendAt)}` : ""}
                            </div>
                          </div>
                        </div>

                        <div className={s.rankMoney}>
                          <div className={s.rankYuan}>{fmtMoney(m.spendYuan)}</div>
                          <div className={s.rankSub}>
                            {m.spendPoints.toFixed(2)} 积分 · 占比 {m.sharePct.toFixed(1)}%
                          </div>
                        </div>
                      </div>

                      <div className={s.barTrack}>
                        <div
                          className={clsx(s.barFill, m.overBudget && s.barFillDanger)}
                          style={{ width: `${Math.min(100, barPct)}%` }}
                        />
                      </div>

                      {m.monthlyBudgetFen > 0 && (
                        <div className={s.budgetFoot}>
                          <span>
                            个人月预算：{fmtMoney(m.monthlyBudgetFen / 100)}（已使用 {m.budgetUsedPct.toFixed(1)}%）
                          </span>
                          <span>
                            {m.overBudget
                              ? `已超支 ${fmtMoney((m.spendFen - m.monthlyBudgetFen) / 100)}`
                              : `剩余额度 ${fmtMoney((m.monthlyBudgetFen - m.spendFen) / 100)}`}
                          </span>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          {/* 按工具花费分布 + 每日消费趋势 */}
          <div className={s.twoCol}>
            <div className={s.card}>
              <div className={s.cardHead}>
                <div className={s.cardTitle}>按工具花费分布</div>
                <span className={s.cardSub}>SQL GROUP BY tool_id</span>
              </div>
              {!summary || summary.tools.length === 0 ? (
                <EmptyState compact title="本期暂无工具消费" description="影策画布、TTS 配音、花花剪辑等工具消费会自动汇总在这里" />
              ) : (
                <div>
                  {summary.tools.map((tl) => (
                    <div key={tl.toolId || tl.toolName} className={s.toolRow}>
                      <div className={s.toolTop}>
                        <span className={s.toolName}>
                          {tl.toolName}{" "}
                          <span className="hh-xs hh-subtle">({tl.txCount} 笔)</span>
                        </span>
                        <span className={s.toolVal}>
                          {fmtMoney(tl.spendYuan)}{" "}
                          <span className="hh-xs hh-subtle">· {tl.sharePct.toFixed(1)}%</span>
                        </span>
                      </div>
                      <div className={s.barTrack} style={{ height: 6 }}>
                        <div className={s.barFill} style={{ width: `${Math.min(100, Math.max(4, tl.sharePct))}%` }} />
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div className={s.card}>
              <div className={s.cardHead}>
                <div className={s.cardTitle}>每日花费趋势</div>
                <span className={s.cardSub}>按日汇总（元）</span>
              </div>
              {!summary || summary.dailyTrend.length === 0 ? (
                <EmptyState compact title="暂无按日消费曲线" description="产生消费记录后自动绘制每日费用柱状图" />
              ) : (
                <div className={s.trendWrap}>
                  {summary.dailyTrend.slice(-14).map((d) => {
                    const pct = Math.max(6, Math.round((d.spendFen / maxDailySpend) * 100));
                    return (
                      <div key={d.date} className={s.trendCol} title={`${d.date}: ${fmtMoney(d.spendYuan)} (${d.txCount} 笔)`}>
                        <span className={s.trendAmt}>¥{d.spendYuan.toFixed(d.spendYuan >= 10 ? 0 : 2)}</span>
                        <div className={s.trendBar} style={{ height: `${pct}%` }} />
                        <span className={s.trendDate}>{d.date.slice(5)}</span>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        </>
      )}

      {/* ===================== 子页签 2：逐笔消费流水 ===================== */}
      {subTab === "ledger" && (
        <>
          <div className={s.toolbar}>
            <div className={s.toolbarGroup}>
              <Select
                size="sm"
                value={ledgerMember}
                onChange={(e) => {
                  setLedgerMember(e.target.value);
                  setLedgerOffset(0);
                }}
                options={[
                  { value: "all", label: "全部成员" },
                  ...members.map((m) => ({ value: m.id, label: `${m.seatCode} · ${m.displayName}` })),
                ]}
              />
              <Select
                size="sm"
                value={ledgerType}
                onChange={(e) => {
                  setLedgerType(e.target.value);
                  setLedgerOffset(0);
                }}
                options={[
                  { value: "all", label: "全部类型" },
                  { value: "spend", label: "消费" },
                  { value: "topup", label: "充值" },
                  { value: "refund", label: "退款" },
                ]}
              />
              <Select
                size="sm"
                value={ledgerTool}
                onChange={(e) => {
                  setLedgerTool(e.target.value);
                  setLedgerOffset(0);
                }}
                options={[
                  { value: "all", label: "全部工具" },
                  ...TOOL_PRESETS,
                ]}
              />
              <SearchInput
                size="sm"
                value={ledgerQuery}
                onChange={(v) => {
                  setLedgerQuery(v);
                  setLedgerOffset(0);
                }}
                placeholder="搜成员 / 明细 / 单号…"
                style={{ width: 200 }}
              />
            </div>

            <div className={s.toolbarGroup}>
              <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={openRecordDialog}>
                记一笔
              </Button>
              <Button size="sm" icon={<Download size={14} />} onClick={() => void handleExportCSV()}>
                导出 CSV
              </Button>
            </div>
          </div>

          {ledgerLoading ? (
            <LoadingBlock rows={5} />
          ) : ledgerItems.length === 0 ? (
            <EmptyState
              title="没有符合条件的消费流水"
              description="切换筛选条件，或使用工具产生算力消费后即可在这里实时查看"
            />
          ) : (
            <>
              <div className={s.tableWrap}>
                <table className={s.table}>
                  <thead>
                    <tr>
                      <th>时间</th>
                      <th>成员 / 席位</th>
                      <th>类型</th>
                      <th>使用工具</th>
                      <th>操作明细</th>
                      <th>积分</th>
                      <th>费用 (¥)</th>
                      <th>关联单号 / 设备</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ledgerItems.map((it) => (
                      <tr key={it.id}>
                        <td className={s.mono} style={{ whiteSpace: "nowrap" }}>
                          {fmtDateTime(it.createdAt, true)}
                        </td>
                        <td style={{ whiteSpace: "nowrap" }}>
                          <span style={{ fontWeight: 600 }}>{it.memberName}</span>{" "}
                          {it.seatCode && <Badge tone="neutral">{it.seatCode}</Badge>}
                        </td>
                        <td>{entryTypeBadge(it.entryType)}</td>
                        <td style={{ whiteSpace: "nowrap" }}>{it.toolName}</td>
                        <td>{it.actionDesc}</td>
                        <td className={s.mono}>{it.points.toFixed(2)}</td>
                        <td
                          className={clsx(
                            s.mono,
                            it.entryType === "topup"
                              ? s.amtTopup
                              : it.entryType === "refund"
                              ? s.amtRefund
                              : s.amtSpend
                          )}
                          style={{ whiteSpace: "nowrap" }}
                        >
                          {it.entryType === "topup" || it.entryType === "refund" ? "+" : "-"}
                          {fmtMoney(it.amountYuan)}
                        </td>
                        <td className={s.mono} style={{ fontSize: 11, color: "var(--text-3)" }}>
                          {it.refId || "—"}
                          {it.machineId ? ` · ${it.machineId.slice(0, 12)}` : ""}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              <div className="hh-between hh-row-wrap">
                <span className="hh-xs hh-subtle">
                  共 {ledgerTotal} 条流水 · 当前显示 {ledgerOffset + 1}–{Math.min(ledgerOffset + ledgerLimit, ledgerTotal)}
                </span>
                <div className="hh-row hh-gap-2">
                  <Button
                    size="sm"
                    disabled={ledgerOffset === 0}
                    onClick={() => setLedgerOffset(Math.max(0, ledgerOffset - ledgerLimit))}
                  >
                    上一页
                  </Button>
                  <Button
                    size="sm"
                    disabled={ledgerOffset + ledgerLimit >= ledgerTotal}
                    onClick={() => setLedgerOffset(ledgerOffset + ledgerLimit)}
                  >
                    下一页
                  </Button>
                </div>
              </div>
            </>
          )}
        </>
      )}

      {/* ===================== 子页签 3：成员席位与多设备共享 ===================== */}
      {subTab === "members" && (
        <>
          {/* 团队配置卡 */}
          <form className={s.card} onSubmit={(e) => void handleSaveTeamConfig(e)}>
            <div className={s.cardHead}>
              <div className={s.cardTitle}>
                <ShieldCheck size={16} style={{ color: "var(--accent)" }} />
                团队共享策略与汇率设置
              </div>
              <div className="hh-row hh-gap-2">
                <span className="hh-xs hh-muted">启用团队模式</span>
                <Switch checked={cfgEnabled} onChange={setCfgEnabled} />
              </div>
            </div>

            <FormGrid cols={3}>
              <Field label="团队名称">
                <Input value={cfgName} onChange={(e) => setCfgName(e.target.value)} />
              </Field>
              <Field label="最大席位 / 同时在线设备数">
                <Input
                  type="number"
                  min={1}
                  max={200}
                  value={cfgMaxSeats}
                  onChange={(e) => setCfgMaxSeats(e.target.value)}
                />
              </Field>
              <Field label="积分换算汇率 (1元 = ? 积分)">
                <Input
                  type="number"
                  min={1}
                  value={cfgPointsPerYuan}
                  onChange={(e) => setCfgPointsPerYuan(e.target.value)}
                />
              </Field>
            </FormGrid>

            <FormGrid cols={2}>
              <Field label="团队月度预算上限 (¥)" hint="超预算时总览页显示红色预警；0 表示不限">
                <Input
                  type="number"
                  min={0}
                  step="0.01"
                  value={cfgBudgetYuan}
                  onChange={(e) => setCfgBudgetYuan(e.target.value)}
                />
              </Field>
              <Field label="团队邀请码（成员输入即可加入）">
                <div className="hh-row hh-gap-2">
                  <Input mono readOnly value={team.inviteCode} />
                  <Button
                    size="sm"
                    icon={<Copy size={13} />}
                    onClick={async () => {
                      await copyText(team.inviteCode);
                      toast.success("已复制邀请码");
                    }}
                  >
                    复制
                  </Button>
                  {isOwner && (
                    <Button size="sm" variant="ghost" loading={rotating} onClick={() => void handleRotateInvite()}>
                      重置
                    </Button>
                  )}
                </div>
              </Field>
            </FormGrid>

            <div className={s.switchGrid}>
              <div className={s.switchTile}>
                <span>共享剧集台账</span>
                <Switch checked={cfgShareDramas} onChange={setCfgShareDramas} />
              </div>
              <div className={s.switchTile}>
                <span>共享音乐音效库</span>
                <Switch checked={cfgShareAudio} onChange={setCfgShareAudio} />
              </div>
              <div className={s.switchTile}>
                <span>共享 Skill 技能</span>
                <Switch checked={cfgShareSkills} onChange={setCfgShareSkills} />
              </div>
              <div className={s.switchTile}>
                <span>共享影策画布</span>
                <Switch checked={cfgShareCanvas} onChange={setCfgShareCanvas} />
              </div>
              <div className={s.switchTile}>
                <span>共享 831 剧本</span>
                <Switch checked={cfgShareScripts} onChange={setCfgShareScripts} />
              </div>
            </div>

            <div className="hh-between hh-row-wrap">
              <span className="hh-xs hh-subtle">
                开启后，授权网关自动放行最多 {cfgMaxSeats || 10} 台设备共用同一花花账号登录
              </span>
              <Button type="submit" variant="primary" icon={<Save size={14} />} loading={savingCfg}>
                保存团队配置
              </Button>
            </div>
          </form>

          {/* 成员席位列表 */}
          <div className={s.card}>
            <div className={s.cardHead}>
              <div>
                <div className={s.cardTitle}>
                  <Users size={16} />
                  团队成员席位 ({activeMembers.length} / {team.maxSeats})
                </div>
                <div className={s.cardSub}>
                  为每位剪辑师、导演、后期创建独立席位，可选配 4–8 位 PIN 码防误切，消费自动归属对应成员
                </div>
              </div>
              <Button size="sm" variant="primary" icon={<UserPlus size={14} />} onClick={openAddMemberDialog}>
                新增成员席位
              </Button>
            </div>

            <div className={s.seatGrid}>
              {members.map((m) => {
                const isCur = activeSeat?.id === m.id;
                return (
                  <div key={m.id} className={clsx(s.seatCard, isCur && s.seatCardActive)}>
                    <div className={s.seatCardHead}>
                      <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                        <Avatar name={m.displayName} size={36} />
                        <div style={{ minWidth: 0 }}>
                          <div className={s.rankName}>
                            <span className="hh-ellipsis">{m.displayName}</span>
                            <Badge tone="neutral">{m.seatCode}</Badge>
                            {roleBadge(m.role)}
                            {m.hasPin && (
                              <Badge tone="neutral" icon={<Lock size={10} />}>
                                PIN
                              </Badge>
                            )}
                            {m.status === "disabled" && <Badge tone="warning">已停用</Badge>}
                          </div>
                          <div className={s.rankMeta}>
                            本月已消费 <strong className={s.mono}>{fmtMoney(m.monthSpendYuan)}</strong>
                            {m.monthlyBudgetFen > 0 ? ` / 预算 ${fmtMoney(m.monthlyBudgetFen / 100)}` : " · 预算不限"}
                          </div>
                        </div>
                      </div>
                      {isCur && (
                        <Badge tone="accent" icon={<Check size={11} />}>
                          使用中
                        </Badge>
                      )}
                    </div>

                    <div className={s.seatCardFoot}>
                      <div className="hh-row hh-gap-1">
                        {m.status === "active" && !isCur && (
                          <Button
                            size="sm"
                            variant="soft"
                            loading={switchingSeat}
                            onClick={() => void handleSwitchMemberSeat(m)}
                          >
                            切换为此席位
                          </Button>
                        )}
                        <Button size="sm" variant="ghost" icon={<Edit3 size={12} />} onClick={() => openEditMemberDialog(m)}>
                          编辑
                        </Button>
                      </div>
                      {m.role !== "owner" && (
                        <div className="hh-row hh-gap-1">
                          <Button size="sm" variant="ghost" onClick={() => void handleToggleMemberStatus(m)}>
                            {m.status === "active" ? "停用" : "恢复"}
                          </Button>
                          <Button size="sm" variant="danger-ghost" icon={<Trash2 size={12} />} onClick={() => void handleRemoveMember(m)}>
                            移除
                          </Button>
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>

          {/* 已登录共享设备表 + 邀请码加入卡片 */}
          <div className={s.twoCol}>
            <div className={s.card}>
              <div className={s.cardHead}>
                <div className={s.cardTitle}>
                  <Laptop size={16} />
                  已绑定共享设备 ({devices.length} / {team.maxSeats})
                </div>
                <span className={s.cardSub}>team_device_seats</span>
              </div>
              {devices.length === 0 ? (
                <EmptyState compact title="暂无已记录设备" description="成员切换席位或使用共享账号登录后自动记录设备机器码" />
              ) : (
                <div className={s.tableWrap}>
                  <table className={s.table}>
                    <thead>
                      <tr>
                        <th>设备机器码</th>
                        <th>当前席位</th>
                        <th>IP</th>
                        <th>最近活跃</th>
                      </tr>
                    </thead>
                    <tbody>
                      {devices.map((d) => (
                        <tr key={d.machineId}>
                          <td className={s.mono}>{d.machineId}</td>
                          <td>
                            {d.memberName || d.memberId}{" "}
                            {d.seatCode && <Badge tone="neutral">{d.seatCode}</Badge>}
                          </td>
                          <td className={s.mono}>{d.lastIp || "—"}</td>
                          <td className={s.mono}>{fmtDateTime(d.lastSeenAt)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            <form className={s.card} onSubmit={(e) => void handleJoinTeam(e)}>
              <div className={s.cardHead}>
                <div className={s.cardTitle}>
                  <KeyRound size={16} />
                  输入邀请码加入 / 切换团队
                </div>
              </div>
              <Field label="团队邀请码">
                <Input
                  mono
                  value={joinCode}
                  onChange={(e) => setJoinCode(e.target.value.toUpperCase())}
                  placeholder="HHT-XXXX-XXXX"
                />
              </Field>
              <Field label="成员昵称">
                <Input
                  value={joinName}
                  onChange={(e) => setJoinName(e.target.value)}
                  placeholder="例如：后期-小张"
                />
              </Field>
              <div style={{ display: "flex", justifyContent: "flex-end" }}>
                <Button type="submit" variant="secondary" loading={joining}>
                  使用邀请码加入
                </Button>
              </div>
            </form>
          </div>
        </>
      )}

      {/* ===================== 子页签 4：团队共享资源池 ===================== */}
      {subTab === "resources" && (
        <>
          <div className={s.toolbar}>
            <div>
              <div className={s.cardTitle}>主账号实时共享资源池</div>
              <div className={s.cardSub}>
                所有团队成员登录后自动共用同一套剧集台账、音乐音效库、Skill 技能、影策画布与 831 剧本资产
              </div>
            </div>
            <div className={s.toolbarGroup}>
              <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={() => setResDlgOpen(true)}>
                登记团队共享资源
              </Button>
              <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => void loadResources()}>
                刷新计数
              </Button>
            </div>
          </div>

          {resourcesLoading && buckets.length === 0 ? (
            <LoadingBlock rows={4} />
          ) : (
            <div className={s.bucketGrid}>
              {buckets.map((b) => (
                <div key={b.type} className={s.bucketCard}>
                  <div className={s.bucketTop}>
                    <span className={s.bucketIcon}>{bucketIcon(b.type)}</span>
                    <Badge tone={b.enabled ? "success" : "neutral"}>
                      {b.enabled ? "全队共享中" : "已关闭共享"}
                    </Badge>
                  </div>
                  <div className={s.bucketCount}>{b.count.toLocaleString("zh-CN")}</div>
                  <div className={s.bucketTitle}>{b.title}</div>
                  <div className={s.bucketDesc}>{b.description}</div>
                  <div className={s.bucketFoot}>
                    <span className="hh-xs hh-subtle hh-ellipsis">{b.extra || "实时联动"}</span>
                    <Button size="sm" variant="soft" iconRight={<ArrowRight size={12} />} onClick={() => navigate(b.toolId)}>
                      打开
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}

          {/* 团队手工登记的共享项目/资料清单 */}
          <div className={s.card}>
            <div className={s.cardHead}>
              <div>
                <div className={s.cardTitle}>团队共享资料登记簿 ({resources.length})</div>
                <div className={s.cardSub}>登记重要剧集路径、共享素材包、常用画布房间号或交接文档</div>
              </div>
              <Button size="sm" icon={<Plus size={13} />} onClick={() => setResDlgOpen(true)}>
                新增登记
              </Button>
            </div>

            {resources.length === 0 ? (
              <EmptyState
                compact
                title="还没有登记自定义共享资源"
                description="点击右上角「登记团队共享资源」把全队常用的剧集素材、画布房间或规范文档固定在这里"
              />
            ) : (
              <div className={s.tableWrap}>
                <table className={s.table}>
                  <thead>
                    <tr>
                      <th>类型</th>
                      <th>资源标题</th>
                      <th>资源编号 / 标识</th>
                      <th>登记成员</th>
                      <th>更新时间</th>
                      <th style={{ width: 80 }}>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {resources.map((r) => (
                      <tr key={r.id}>
                        <td>
                          <Badge tone="accent">
                            {RESOURCE_TYPE_OPTIONS.find((o) => o.value === r.resourceType)?.label || r.resourceType}
                          </Badge>
                        </td>
                        <td style={{ fontWeight: 600 }}>{r.title}</td>
                        <td className={s.mono}>{r.resourceId}</td>
                        <td>{r.ownerMemberName || "—"}</td>
                        <td className={s.mono}>{fmtDateTime(r.updatedAt)}</td>
                        <td>
                          <Button
                            size="sm"
                            variant="danger-ghost"
                            icon={<Trash2 size={12} />}
                            onClick={() => void handleDeleteResource(r)}
                          >
                            删除
                          </Button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </>
      )}

      {/* ===================== 弹窗 1：记一笔成员费用 ===================== */}
      <Dialog
        open={recordOpen}
        onClose={() => setRecordOpen(false)}
        title="记一笔团队成员费用"
        description={`实时写入 SQLite 账本 · 换算汇率 ${team.pointsPerYuan} 积分 = ¥1.00`}
        icon={<ReceiptText size={16} />}
      >
        <form className="hh-col hh-gap-3" onSubmit={(e) => void handleRecordExpense(e)}>
          <FormGrid cols={2}>
            <Field label="归属成员席位" required>
              <Select
                value={recMemberId}
                onChange={(e) => setRecMemberId(e.target.value)}
                options={members.map((m) => ({
                  value: m.id,
                  label: `${m.seatCode} · ${m.displayName}`,
                }))}
              />
            </Field>
            <Field label="账单类型" required>
              <Select
                value={recEntryType}
                onChange={(e) => setRecEntryType(e.target.value as any)}
                options={[
                  { value: "spend", label: "消费支出" },
                  { value: "topup", label: "充值入账" },
                  { value: "refund", label: "退款冲正" },
                ]}
              />
            </Field>
          </FormGrid>

          <Field label="使用工具 / 场景">
            <Select value={recToolId} onChange={(e) => setRecToolId(e.target.value)} options={TOOL_PRESETS} />
          </Field>

          <FormGrid cols={2}>
            <Field label="金额 (人民币 ¥)" hint="与右侧积分二选一即可">
              <Input
                type="number"
                step="0.01"
                min="0"
                placeholder="例如：12.50"
                value={recAmountYuan}
                onChange={(e) => setRecAmountYuan(e.target.value)}
              />
            </Field>
            <Field label="或消耗积分" hint="自动按汇率换算人民币">
              <Input
                type="number"
                step="0.01"
                min="0"
                placeholder="例如：250"
                value={recPoints}
                onChange={(e) => setRecPoints(e.target.value)}
              />
            </Field>
          </FormGrid>

          <Field label="操作明细 / 备注">
            <Input
              value={recDesc}
              onChange={(e) => setRecDesc(e.target.value)}
              placeholder="例如：第 1–5 集漫剧分镜批量出图 / 配音合成"
            />
          </Field>

          <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 4 }}>
            <Button variant="ghost" onClick={() => setRecordOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={recording}>
              写入账本
            </Button>
          </div>
        </form>
      </Dialog>

      {/* ===================== 弹窗 2：新增 / 编辑成员席位 ===================== */}
      <Dialog
        open={memberDlgOpen}
        onClose={() => setMemberDlgOpen(false)}
        title={editingMember ? `编辑席位 · ${editingMember.seatCode}` : "新增团队成员席位"}
        description="支持按成员单独设置月度预算与防误切 PIN 码"
        icon={<UserPlus size={16} />}
      >
        <form className="hh-col hh-gap-3" onSubmit={(e) => void handleSaveMember(e)}>
          <FormGrid cols={2}>
            <Field label="成员名称" required>
              <Input
                autoFocus
                maxLength={32}
                value={memName}
                onChange={(e) => setMemName(e.target.value)}
                placeholder="例如：剪辑师-小王"
              />
            </Field>
            <Field label="席位角色">
              <Select
                disabled={editingMember?.role === "owner"}
                value={memRole}
                onChange={(e) => setMemRole(e.target.value)}
                options={[
                  ...(editingMember?.role === "owner" ? [{ value: "owner", label: "管理员 (所有者)" }] : []),
                  { value: "member", label: "团队成员" },
                  { value: "admin", label: "团队协管" },
                ]}
              />
            </Field>
          </FormGrid>

          <FormGrid cols={2}>
            <Field label="个人月度预算 (¥)" hint="0 或留空表示不限；超支自动预警">
              <Input
                type="number"
                step="0.01"
                min="0"
                value={memBudgetYuan}
                onChange={(e) => setMemBudgetYuan(e.target.value)}
                placeholder="例如：200"
              />
            </Field>
            <Field
              label={editingMember?.hasPin ? "重置 PIN 码 (可选)" : "席位 PIN 码 (可选)"}
              hint="4–8 位数字或字母，切换席位时核验"
            >
              <Input
                type="password"
                maxLength={8}
                value={memPin}
                onChange={(e) => setMemPin(e.target.value)}
                placeholder={editingMember?.hasPin ? "留空保持原 PIN" : "留空则免密切换"}
              />
            </Field>
          </FormGrid>

          {editingMember?.hasPin && (
            <div className="hh-row hh-gap-2">
              <Switch checked={memClearPin} onChange={setMemClearPin} label="清除当前 PIN 码（改为免密切换）" />
            </div>
          )}

          <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 4 }}>
            <Button variant="ghost" onClick={() => setMemberDlgOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={savingMember}>
              {editingMember ? "保存修改" : "创建席位"}
            </Button>
          </div>
        </form>
      </Dialog>

      {/* ===================== 弹窗 3：切换 PIN 锁定席位 ===================== */}
      <Dialog
        open={Boolean(pinSeatTarget)}
        onClose={() => setPinSeatTarget(null)}
        title={`验证席位 PIN · ${pinSeatTarget?.displayName || ""}`}
        size="sm"
        icon={<Lock size={16} />}
      >
        <form className="hh-col hh-gap-3" onSubmit={(e) => void handleConfirmPinSwitch(e)}>
          <Field label="请输入 4–8 位席位 PIN 码" required>
            <Input
              autoFocus
              type="password"
              maxLength={8}
              value={pinSeatValue}
              onChange={(e) => setPinSeatValue(e.target.value)}
              placeholder="输入 PIN 码"
            />
          </Field>
          <div className="hh-row" style={{ justifyContent: "flex-end" }}>
            <Button variant="ghost" onClick={() => setPinSeatTarget(null)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={switchingSeat}>
              验证并切换
            </Button>
          </div>
        </form>
      </Dialog>

      {/* ===================== 弹窗 4：登记团队共享资源 ===================== */}
      <Dialog
        open={resDlgOpen}
        onClose={() => setResDlgOpen(false)}
        title="登记团队共享资源"
        description="写入团队 SQLite 共享资源表，全员可见"
        icon={<FolderKanban size={16} />}
      >
        <form className="hh-col hh-gap-3" onSubmit={(e) => void handleRegisterResource(e)}>
          <FormGrid cols={2}>
            <Field label="资源类型" required>
              <Select
                value={resType}
                onChange={(e) => setResType(e.target.value)}
                options={RESOURCE_TYPE_OPTIONS}
              />
            </Field>
            <Field label="资源编号 / 房间号 (可选)">
              <Input
                mono
                value={resRefId}
                onChange={(e) => setResRefId(e.target.value)}
                placeholder="例如：room_ep01 或自动生成"
              />
            </Field>
          </FormGrid>
          <Field label="资源标题" required>
            <Input
              value={resTitle}
              onChange={(e) => setResTitle(e.target.value)}
              placeholder="例如：《霸总归来》1-30集共享素材与分镜库"
            />
          </Field>
          <Field label="补充说明">
            <Textarea
              rows={3}
              value={resNotes}
              onChange={(e) => setResNotes(e.target.value)}
              placeholder="可填写网盘路径、审片交接备注或使用约定…"
            />
          </Field>
          <div className="hh-row" style={{ justifyContent: "flex-end" }}>
            <Button variant="ghost" onClick={() => setResDlgOpen(false)}>
              取消
            </Button>
            <Button type="submit" variant="primary" loading={savingRes}>
              确认登记
            </Button>
          </div>
        </form>
      </Dialog>
    </div>
  );
}
