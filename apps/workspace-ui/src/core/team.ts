import { create } from "zustand";
import { api, errMsg, setTeamHeadersProvider } from "./api";
import { effectiveUserId } from "./conn";

export interface TeamConfig {
  id: string;
  ownerUserId: string;
  name: string;
  inviteCode: string;
  enabled: boolean;
  maxSeats: number;
  pointsPerYuan: number;
  monthlyBudgetFen: number;
  shareDramas: boolean;
  shareAudio: boolean;
  shareSkills: boolean;
  shareCanvas: boolean;
  shareScripts: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface TeamMember {
  id: string;
  teamId: string;
  displayName: string;
  role: "owner" | "admin" | "member" | string;
  seatCode: string;
  hasPin: boolean;
  boundUserId?: string;
  machineId?: string;
  monthlyBudgetFen: number;
  status: "active" | "disabled" | string;
  lastActiveAt?: string;
  createdAt: string;
  monthSpendFen: number;
  monthSpendYuan: number;
}

export interface DeviceSeat {
  teamId: string;
  machineId: string;
  memberId: string;
  memberName?: string;
  seatCode?: string;
  deviceLabel?: string;
  lastIp?: string;
  lastSeenAt: string;
}

export interface DatabaseStatus {
  engine: string;
  journalMode: string;
  path: string;
  fileName: string;
  sizeBytes: number;
  ready: boolean;
}

export interface SharedBalanceSnapshot {
  ownerUserId: string;
  planName: string;
  subAvailableMicros: number;
  topupAvailableMicros: number;
  totalAvailableMicros: number;
  totalPoints: number;
  estimatedYuan: number;
  giftBalanceFen: number;
  scale: number;
}

export interface TeamStateResponse {
  ok: boolean;
  enabled: boolean;
  personalMode?: boolean;
  team: TeamConfig | null;
  members: TeamMember[];
  activeSeat?: TeamMember | null;
  devices: DeviceSeat[];
  database: DatabaseStatus;
  sharedBalance?: SharedBalanceSnapshot | null;
  callerUserId: string;
  ownerUserId: string;
  isOwner: boolean;
}

export interface MemberSpendSummary {
  memberId: string;
  displayName: string;
  role: string;
  seatCode: string;
  status: string;
  spendFen: number;
  spendYuan: number;
  spendPoints: number;
  topupFen: number;
  refundFen: number;
  txCount: number;
  sharePct: number;
  monthlyBudgetFen: number;
  budgetUsedPct: number;
  overBudget: boolean;
  topTool: string;
  lastSpendAt?: string;
}

export interface ToolSpendSummary {
  toolId: string;
  toolName: string;
  spendFen: number;
  spendYuan: number;
  spendPoints: number;
  txCount: number;
  sharePct: number;
}

export interface DailySpendPoint {
  date: string;
  spendFen: number;
  spendYuan: number;
  topupFen: number;
  refundFen: number;
  txCount: number;
}

export interface ExpenseSummary {
  teamId: string;
  range: string;
  from?: string;
  to?: string;
  pointsPerYuan: number;
  totalSpendFen: number;
  totalSpendYuan: number;
  totalSpendPoints: number;
  totalTopupFen: number;
  totalTopupYuan: number;
  totalRefundFen: number;
  totalRefundYuan: number;
  netSpendFen: number;
  netSpendYuan: number;
  txCount: number;
  activeMemberCount: number;
  monthlyBudgetFen: number;
  budgetUsedPct: number;
  overBudget: boolean;
  members: MemberSpendSummary[];
  tools: ToolSpendSummary[];
  dailyTrend: DailySpendPoint[];
}

export interface SpendLedgerEntry {
  id: string;
  teamId: string;
  ownerUserId: string;
  memberId: string;
  memberName: string;
  seatCode?: string;
  machineId?: string;
  entryType: "spend" | "topup" | "refund" | "adjust" | string;
  toolId: string;
  toolName: string;
  scene: string;
  actionDesc: string;
  pointsMicros: number;
  points: number;
  amountFen: number;
  amountYuan: number;
  balanceAfterMicros: number;
  refId?: string;
  createdAt: string;
}

export interface LiveResourceBucket {
  type: string;
  title: string;
  description: string;
  count: number;
  enabled: boolean;
  toolId: string;
  extra?: string;
}

export interface SharedResource {
  id: string;
  teamId: string;
  resourceType: string;
  resourceId: string;
  title: string;
  ownerMemberId?: string;
  ownerMemberName?: string;
  metaJson?: string;
  updatedAt: string;
  createdAt: string;
}

export interface UpsertTeamPayload {
  name?: string;
  enabled?: boolean;
  maxSeats?: number;
  pointsPerYuan?: number;
  monthlyBudgetFen?: number;
  shareDramas?: boolean;
  shareAudio?: boolean;
  shareSkills?: boolean;
  shareCanvas?: boolean;
  shareScripts?: boolean;
}

interface StoredSeatCreds {
  memberId: string;
  seatToken: string;
}

function seatStorageKey(uid = effectiveUserId()): string {
  return `huahua_v6_team_seat_${uid || "local-admin"}`;
}

function personalModeStorageKey(uid = effectiveUserId()): string {
  return `huahua_v6_personal_mode_${uid || "local-admin"}`;
}

function loadStoredPersonalMode(uid = effectiveUserId()): boolean {
  try {
    return localStorage.getItem(personalModeStorageKey(uid)) === "1";
  } catch {
    return false;
  }
}

function saveStoredPersonalMode(personal: boolean, uid = effectiveUserId()) {
  try {
    if (personal) localStorage.setItem(personalModeStorageKey(uid), "1");
    else localStorage.removeItem(personalModeStorageKey(uid));
  } catch {
    /* ignore */
  }
}

function loadStoredSeat(uid = effectiveUserId()): StoredSeatCreds {
  try {
    const raw = localStorage.getItem(seatStorageKey(uid));
    if (raw) {
      const p = JSON.parse(raw);
      return {
        memberId: String(p?.memberId || ""),
        seatToken: String(p?.seatToken || ""),
      };
    }
  } catch {
    /* ignore */
  }
  return { memberId: "", seatToken: "" };
}

function saveStoredSeat(creds: StoredSeatCreds, uid = effectiveUserId()) {
  try {
    if (!creds.memberId && !creds.seatToken) {
      localStorage.removeItem(seatStorageKey(uid));
    } else {
      localStorage.setItem(seatStorageKey(uid), JSON.stringify(creds));
    }
  } catch {
    /* ignore */
  }
}

interface TeamStore {
  team: TeamConfig | null;
  /** 当前是否处于团队模式生效态（team 已开启且未切回个人模式） */
  enabled: boolean;
  /** 团队本身在服务端是否开启（即使当前切回个人模式仍保留，方便一键切回团队） */
  teamConfiguredEnabled: boolean;
  /** 用户显式切回个人独立模式 */
  personalMode: boolean;
  members: TeamMember[];
  activeSeat: TeamMember | null;
  activeMemberId: string;
  seatToken: string;
  devices: DeviceSeat[];
  database: DatabaseStatus | null;
  sharedBalance: SharedBalanceSnapshot | null;
  callerUserId: string;
  ownerUserId: string;
  isOwner: boolean;
  loading: boolean;
  loaded: boolean;
  error: string;

  loadState: (opts?: { silent?: boolean }) => Promise<TeamStateResponse | null>;
  syncSeatFromStorage: () => void;
  selectSeat: (memberId: string, pin?: string) => Promise<TeamMember>;
  enableTeam: (payload: UpsertTeamPayload) => Promise<TeamConfig>;
  switchToPersonalMode: () => Promise<void>;
  switchToTeamMode: (memberId?: string) => Promise<void>;
  leaveTeam: () => Promise<string>;
  rotateInviteCode: () => Promise<string>;
  joinByInviteCode: (inviteCode: string, displayName?: string) => Promise<{ team: TeamConfig; member: TeamMember }>;
  addMember: (payload: { displayName: string; role?: string; pin?: string; monthlyBudgetFen?: number }) => Promise<TeamMember>;
  updateMember: (
    memberId: string,
    payload: { displayName?: string; role?: string; pin?: string; clearPin?: boolean; monthlyBudgetFen?: number; status?: string }
  ) => Promise<TeamMember>;
  removeMember: (memberId: string) => Promise<{ deleted: boolean; message: string }>;
  clearSeat: () => void;
}

const initialSeat = loadStoredSeat();
const initialPersonal = loadStoredPersonalMode();

export const useTeamStore = create<TeamStore>((set, get) => ({
  team: null,
  enabled: false,
  teamConfiguredEnabled: false,
  personalMode: initialPersonal,
  members: [],
  activeSeat: null,
  activeMemberId: initialPersonal ? "" : initialSeat.memberId,
  seatToken: initialPersonal ? "" : initialSeat.seatToken,
  devices: [],
  database: null,
  sharedBalance: null,
  callerUserId: "",
  ownerUserId: "",
  isOwner: true,
  loading: false,
  loaded: false,
  error: "",

  syncSeatFromStorage: () => {
    const personal = loadStoredPersonalMode();
    const stored = personal ? { memberId: "", seatToken: "" } : loadStoredSeat();
    set({ personalMode: personal, activeMemberId: stored.memberId, seatToken: stored.seatToken });
  },

  clearSeat: () => {
    saveStoredSeat({ memberId: "", seatToken: "" });
    set({ activeMemberId: "", seatToken: "", activeSeat: null });
  },

  loadState: async (opts = {}) => {
    if (!opts.silent) set({ loading: true, error: "" });
    try {
      const localPersonal = loadStoredPersonalMode();
      const stored = localPersonal ? { memberId: "", seatToken: "" } : loadStoredSeat();
      if (
        localPersonal !== get().personalMode ||
        stored.memberId !== get().activeMemberId ||
        stored.seatToken !== get().seatToken
      ) {
        set({
          personalMode: localPersonal,
          activeMemberId: stored.memberId,
          seatToken: stored.seatToken,
        });
      }
      const res = await api<TeamStateResponse>("/api/v1/team/state", { skipAuthPrompt: true });
      const members = Array.isArray(res.members) ? res.members : [];
      const isPersonal = Boolean(localPersonal || res.personalMode);
      if (res.personalMode && !localPersonal) {
        saveStoredPersonalMode(true);
      }

      const activeFromServer = isPersonal ? null : res.activeSeat || null;
      const curMemberId = isPersonal ? "" : get().activeMemberId;
      const matched = isPersonal
        ? null
        : members.find((m) => m.id === curMemberId && m.status === "active") ||
          activeFromServer ||
          members.find((m) => m.status === "active") ||
          null;

      const teamEnabledOnServer = Boolean(res.enabled && res.team?.enabled);

      set({
        team: res.team || null,
        teamConfiguredEnabled: teamEnabledOnServer,
        personalMode: isPersonal,
        enabled: Boolean(teamEnabledOnServer && !isPersonal),
        members,
        activeSeat: matched,
        activeMemberId: isPersonal ? "" : matched?.id || curMemberId,
        devices: Array.isArray(res.devices) ? res.devices : [],
        database: res.database || null,
        sharedBalance: res.sharedBalance || null,
        callerUserId: res.callerUserId || "",
        ownerUserId: res.ownerUserId || "",
        isOwner: Boolean(res.isOwner),
        loading: false,
        loaded: true,
        error: "",
      });
      return res;
    } catch (e) {
      set({ loading: false, loaded: true, error: opts.silent ? "" : errMsg(e) });
      return null;
    }
  },

  switchToPersonalMode: async () => {
    saveStoredPersonalMode(true);
    saveStoredSeat({ memberId: "", seatToken: "" });
    set({
      personalMode: true,
      enabled: false,
      activeSeat: null,
      activeMemberId: "",
      seatToken: "",
    });
    await Promise.all([
      api.post("/api/v1/team/personal-mode", { personal: true }, { skipAuthPrompt: true }).catch(() => null),
      api
        .post(
          "/api/v1/teams/billing-preference",
          { activeTeamId: "", billingPreference: "personal_only" },
          { skipAuthPrompt: true }
        )
        .catch(() => null),
    ]);
    await get().loadState({ silent: true });
  },

  switchToTeamMode: async (memberId) => {
    saveStoredPersonalMode(false);
    set((s) => ({
      personalMode: false,
      enabled: Boolean(s.teamConfiguredEnabled || s.team?.enabled),
    }));
    await Promise.all([
      api.post("/api/v1/team/personal-mode", { personal: false }, { skipAuthPrompt: true }).catch(() => null),
      api
        .post(
          "/api/v1/teams/billing-preference",
          { activeTeamId: "", billingPreference: "team_first" },
          { skipAuthPrompt: true }
        )
        .catch(() => null),
    ]);
    const st = get();
    if (st.team && !st.team.enabled && st.isOwner) {
      await st.enableTeam({ enabled: true });
      return;
    }
    const targetId =
      memberId ||
      st.members.find((m) => m.status === "active" && !m.hasPin)?.id ||
      st.members.find((m) => m.status === "active")?.id ||
      "";
    if (targetId) {
      const target = st.members.find((m) => m.id === targetId);
      if (target && !target.hasPin) {
        await st.selectSeat(targetId, "").catch(() => null);
      }
    }
    await st.loadState({ silent: true });
  },

  leaveTeam: async () => {
    const res = await api<{ ok: boolean; message?: string }>("/api/v1/team/leave", {
      method: "POST",
      body: {},
    });
    saveStoredPersonalMode(true);
    saveStoredSeat({ memberId: "", seatToken: "" });
    set({
      team: null,
      enabled: false,
      teamConfiguredEnabled: false,
      personalMode: true,
      activeSeat: null,
      activeMemberId: "",
      seatToken: "",
      members: [],
    });
    await get().loadState({ silent: true });
    return res.message || "已退出团队并切回个人模式";
  },

  selectSeat: async (memberId, pin = "") => {
    saveStoredPersonalMode(false);
    await api.post("/api/v1/team/personal-mode", { personal: false }, { skipAuthPrompt: true }).catch(() => null);
    const res = await api<{ ok: boolean; member: TeamMember; seatToken: string; devices?: DeviceSeat[] }>(
      "/api/v1/team/seat/select",
      {
        method: "POST",
        body: { memberId, pin },
      }
    );
    saveStoredSeat({ memberId: res.member.id, seatToken: res.seatToken });
    set((s) => ({
      personalMode: false,
      enabled: Boolean(s.teamConfiguredEnabled || s.team?.enabled),
      activeSeat: res.member,
      activeMemberId: res.member.id,
      seatToken: res.seatToken,
      devices: Array.isArray(res.devices) ? res.devices : s.devices,
      members: s.members.map((m) => (m.id === res.member.id ? res.member : m)),
    }));
    return res.member;
  },

  enableTeam: async (payload) => {
    const turningOff = payload.enabled === false;
    saveStoredPersonalMode(turningOff);
    if (turningOff) {
      saveStoredSeat({ memberId: "", seatToken: "" });
    }
    const res = await api<{
      ok: boolean;
      team: TeamConfig;
      ownerSeat?: TeamMember;
      seatToken?: string;
      members?: TeamMember[];
      devices?: DeviceSeat[];
      database?: DatabaseStatus;
      sharedBalance?: SharedBalanceSnapshot | null;
    }>("/api/v1/team/enable", {
      method: "POST",
      body: payload,
    });
    const nextMembers = Array.isArray(res.members) ? res.members : get().members;
    let nextActiveId = turningOff ? "" : get().activeMemberId;
    let nextToken = turningOff ? "" : get().seatToken;
    let nextSeat = turningOff ? null : get().activeSeat;
    if (!turningOff && res.ownerSeat && res.seatToken && (!nextActiveId || !nextMembers.some((m) => m.id === nextActiveId))) {
      nextActiveId = res.ownerSeat.id;
      nextToken = res.seatToken;
      nextSeat = res.ownerSeat;
      saveStoredSeat({ memberId: nextActiveId, seatToken: nextToken });
    }
    const cfgOn = Boolean(res.team?.enabled);
    set({
      team: res.team,
      teamConfiguredEnabled: cfgOn,
      personalMode: turningOff,
      enabled: Boolean(cfgOn && !turningOff),
      members: nextMembers,
      activeSeat: turningOff ? null : nextSeat || nextMembers[0] || null,
      activeMemberId: nextActiveId,
      seatToken: nextToken,
      devices: Array.isArray(res.devices) ? res.devices : get().devices,
      database: res.database || get().database,
      sharedBalance: res.sharedBalance !== undefined ? res.sharedBalance : get().sharedBalance,
      loaded: true,
    });
    return res.team;
  },

  rotateInviteCode: async () => {
    const res = await api<{ ok: boolean; inviteCode: string }>("/api/v1/team/invite/rotate", { method: "POST" });
    set((s) => ({
      team: s.team ? { ...s.team, inviteCode: res.inviteCode } : s.team,
    }));
    return res.inviteCode;
  },

  joinByInviteCode: async (inviteCode, displayName) => {
    saveStoredPersonalMode(false);
    const res = await api<{
      ok: boolean;
      team: TeamConfig;
      member: TeamMember;
      seatToken: string;
      members?: TeamMember[];
    }>("/api/v1/team/join", {
      method: "POST",
      body: { inviteCode, displayName },
    });
    saveStoredSeat({ memberId: res.member.id, seatToken: res.seatToken });
    const cfgOn = Boolean(res.team?.enabled);
    set({
      team: res.team,
      teamConfiguredEnabled: cfgOn,
      personalMode: false,
      enabled: cfgOn,
      members: Array.isArray(res.members) ? res.members : [res.member],
      activeSeat: res.member,
      activeMemberId: res.member.id,
      seatToken: res.seatToken,
      loaded: true,
    });
    void get().loadState({ silent: true });
    return { team: res.team, member: res.member };
  },

  addMember: async (payload) => {
    const res = await api<{ ok: boolean; member: TeamMember }>("/api/v1/team/members", {
      method: "POST",
      body: payload,
    });
    set((s) => ({ members: [...s.members, res.member] }));
    return res.member;
  },

  updateMember: async (memberId, payload) => {
    const res = await api<{ ok: boolean; member: TeamMember }>(`/api/v1/team/members/${encodeURIComponent(memberId)}`, {
      method: "PUT",
      body: payload,
    });
    set((s) => ({
      members: s.members.map((m) => (m.id === memberId ? res.member : m)),
      activeSeat: s.activeSeat?.id === memberId ? res.member : s.activeSeat,
    }));
    return res.member;
  },

  removeMember: async (memberId) => {
    const res = await api<{ ok: boolean; deleted: boolean; message: string }>(
      `/api/v1/team/members/${encodeURIComponent(memberId)}`,
      { method: "DELETE" }
    );
    await get().loadState({ silent: true });
    return { deleted: Boolean(res.deleted), message: res.message || "操作成功" };
  },
}));

// Register live header provider with api.ts so every API request carries verified team seat or personal mode headers.
setTeamHeadersProvider(() => {
  const st = useTeamStore.getState();
  if (st.personalMode || loadStoredPersonalMode()) {
    return { workspaceMode: "personal" };
  }
  if (st.activeMemberId || st.seatToken) {
    return { memberId: st.activeMemberId, seatToken: st.seatToken, workspaceMode: "team" };
  }
  const stored = loadStoredSeat();
  if (stored.memberId || stored.seatToken) {
    return { ...stored, workspaceMode: "team" };
  }
  return null;
});
