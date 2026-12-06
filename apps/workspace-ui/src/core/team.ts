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
  enabled: boolean;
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

export const useTeamStore = create<TeamStore>((set, get) => ({
  team: null,
  enabled: false,
  members: [],
  activeSeat: null,
  activeMemberId: initialSeat.memberId,
  seatToken: initialSeat.seatToken,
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
    const stored = loadStoredSeat();
    set({ activeMemberId: stored.memberId, seatToken: stored.seatToken });
  },

  clearSeat: () => {
    saveStoredSeat({ memberId: "", seatToken: "" });
    set({ activeMemberId: "", seatToken: "", activeSeat: null });
  },

  loadState: async (opts = {}) => {
    if (!opts.silent) set({ loading: true, error: "" });
    try {
      const stored = loadStoredSeat();
      if (stored.memberId !== get().activeMemberId || stored.seatToken !== get().seatToken) {
        set({ activeMemberId: stored.memberId, seatToken: stored.seatToken });
      }
      const res = await api<TeamStateResponse>("/api/v1/team/state", { skipAuthPrompt: true });
      const members = Array.isArray(res.members) ? res.members : [];
      const activeFromServer = res.activeSeat || null;
      const curMemberId = get().activeMemberId;
      const matched =
        members.find((m) => m.id === curMemberId && m.status === "active") ||
        activeFromServer ||
        members.find((m) => m.status === "active") ||
        null;

      set({
        team: res.team || null,
        enabled: Boolean(res.enabled && res.team?.enabled),
        members,
        activeSeat: matched,
        activeMemberId: matched?.id || curMemberId,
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

  selectSeat: async (memberId, pin = "") => {
    const res = await api<{ ok: boolean; member: TeamMember; seatToken: string; devices?: DeviceSeat[] }>(
      "/api/v1/team/seat/select",
      {
        method: "POST",
        body: { memberId, pin },
      }
    );
    saveStoredSeat({ memberId: res.member.id, seatToken: res.seatToken });
    set((s) => ({
      activeSeat: res.member,
      activeMemberId: res.member.id,
      seatToken: res.seatToken,
      devices: Array.isArray(res.devices) ? res.devices : s.devices,
      members: s.members.map((m) => (m.id === res.member.id ? res.member : m)),
    }));
    return res.member;
  },

  enableTeam: async (payload) => {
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
    let nextActiveId = get().activeMemberId;
    let nextToken = get().seatToken;
    let nextSeat = get().activeSeat;
    if (res.ownerSeat && res.seatToken && (!nextActiveId || !nextMembers.some((m) => m.id === nextActiveId))) {
      nextActiveId = res.ownerSeat.id;
      nextToken = res.seatToken;
      nextSeat = res.ownerSeat;
      saveStoredSeat({ memberId: nextActiveId, seatToken: nextToken });
    }
    set({
      team: res.team,
      enabled: Boolean(res.team?.enabled),
      members: nextMembers,
      activeSeat: nextSeat || nextMembers[0] || null,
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
    set({
      team: res.team,
      enabled: Boolean(res.team?.enabled),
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

// Register live header provider with api.ts so every API request carries verified team seat headers.
setTeamHeadersProvider(() => {
  const st = useTeamStore.getState();
  if (st.activeMemberId || st.seatToken) {
    return { memberId: st.activeMemberId, seatToken: st.seatToken };
  }
  const stored = loadStoredSeat();
  if (stored.memberId || stored.seatToken) {
    return stored;
  }
  return null;
});
