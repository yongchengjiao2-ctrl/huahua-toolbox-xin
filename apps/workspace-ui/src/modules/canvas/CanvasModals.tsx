import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Crown,
  ExternalLink,
  History,
  KeyRound,
  Link2,
  Package,
  Pin,
  Plug,
  Plus,
  Radar,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Trash2,
  XCircle,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { isAdmin, useConn } from "@/core/conn";
import { clsx, copyText, fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import {
  Alert,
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
  Panel,
  PasswordInput,
  SearchInput,
  Segmented,
  Select,
  Table,
  Tabs,
  Tag,
  Textarea,
  confirm,
  toast,
} from "@/ui";
import {
  extractDiagnostic,
  roleMeta,
  type CanvasModalState,
  type DiagnosticAlertState,
  type MediaPreviewState,
  type ProbeChannelResult,
  type RoomDetailResponse,
  type RoomInvite,
  type RoomMember,
  type RoomSnapshotSummary,
  type RoomState,
  type YingceMeta,
} from "./types";
import s from "./canvas.module.css";

interface CanvasModalsProps {
  modal: CanvasModalState;
  onClose: () => void;
  onOpenYingce: () => void;
  room: RoomState | null;
  canEdit: boolean;
  yingceMeta: YingceMeta;
  onReloadMeta: (preferredRoomId?: string) => Promise<void>;
  onRoomRestored: (restored: RoomState) => void;
  onAddComment: (x: number, y: number, content: string) => boolean;
  onMergeDiscoveredModels: (models: string[]) => void;
  onApplyProbedModel: (modelName: string) => void;
  onShowDiagnosticError: (err: any, title: string) => void;
}

export function CanvasModals(props: CanvasModalsProps) {
  const { modal, onClose } = props;
  if (!modal) return null;

  switch (modal.type) {
    case "comment":
      return (
        <CommentModal
          x={modal.x}
          y={modal.y}
          onClose={onClose}
          onSubmit={(content) => {
            if (props.onAddComment(modal.x, modal.y, content)) onClose();
          }}
        />
      );
    case "create-room":
    case "join-room":
      return (
        <RoomModal
          mode={modal.type === "create-room" ? "create" : "join"}
          onClose={onClose}
          onRoomEntered={async (roomId) => {
            onClose();
            await props.onReloadMeta(roomId);
          }}
        />
      );
    case "invite":
      return props.room ? <InviteModal roomId={props.room.id} onClose={onClose} /> : null;
    case "snapshots":
      return props.room ? (
        <SnapshotsModal
          roomId={props.room.id}
          canEdit={props.canEdit}
          onClose={onClose}
          onRestored={(restored) => {
            props.onRoomRestored(restored);
            onClose();
          }}
        />
      ) : null;
    case "yingce":
      return (
        <YingceModal
          initialTab={modal.tab || "channels"}
          yingceMeta={props.yingceMeta}
          onClose={onClose}
          onReloadMeta={() => props.onReloadMeta()}
          onMergeDiscoveredModels={props.onMergeDiscoveredModels}
          onApplyProbedModel={props.onApplyProbedModel}
          onShowDiagnosticError={props.onShowDiagnosticError}
        />
      );
    case "diagnostic":
      return (
        <DiagnosticModal
          data={modal.data}
          onClose={onClose}
          onOpenYingce={props.onOpenYingce}
        />
      );
    case "media":
      return <MediaLightboxModal data={modal.data} onClose={onClose} />;
    default:
      return null;
  }
}

/* ================================================================ 1. 添加批注图钉 */
function CommentModal({
  x,
  y,
  onClose,
  onSubmit,
}: {
  x: number;
  y: number;
  onClose: () => void;
  onSubmit: (content: string) => void;
}) {
  const [text, setText] = useState("");
  return (
    <Dialog
      open
      size="sm"
      icon={<Pin size={18} />}
      title="添加画布审片批注图钉"
      description={`目标世界坐标：(${x}, ${y})`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" icon={<Pin />} onClick={() => onSubmit(text)}>
            钉在画布上
          </Button>
        </>
      }
    >
      <Field label="批注意见内容" required>
        <Textarea
          autoFocus
          rows={3}
          value={text}
          placeholder="例如：第 2 秒拔剑火光偏暗，建议切换 Seedance 2.0 补强逆光粒子…"
          onChange={(e) => setText(e.target.value)}
        />
      </Field>
    </Dialog>
  );
}

/* ================================================================ 2. 新建 / 邀请码加入房间 */
function RoomModal({
  mode,
  onClose,
  onRoomEntered,
}: {
  mode: "create" | "join";
  onClose: () => void;
  onRoomEntered: (roomId: string) => Promise<void>;
}) {
  const [name, setName] = useState("短剧新分集协同画布");
  const [inviteCode, setInviteCode] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setBusy(true);
    try {
      if (mode === "create") {
        const res = await api("/api/v1/collab/rooms", {
          method: "POST",
          body: { name: name.trim() },
        });
        toast.success("已创建新协作房间：" + (res?.room?.name || name));
        if (res?.room?.id) await onRoomEntered(res.room.id);
      } else {
        const code = inviteCode.trim();
        if (!code) {
          toast.warning("请先输入邀请码");
          return;
        }
        const res = await api("/api/v1/collab/rooms/join", {
          method: "POST",
          body: { inviteCode: code },
        });
        toast.success(`成功加入「${res?.room?.name || "协作画布"}」，已授予角色：${res?.member?.role || "-"}`);
        if (res?.room?.id) await onRoomEntered(res.room.id);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      size="sm"
      icon={mode === "create" ? <Sparkles size={18} /> : <KeyRound size={18} />}
      title={mode === "create" ? "新建多人实时协作画布房间" : "凭邀请码加入多人协作房间"}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={busy} onClick={submit}>
            {mode === "create" ? "立即创建并进入房间" : "验证邀请码并加入画布"}
          </Button>
        </>
      }
    >
      {mode === "create" ? (
        <Field
          label="协作画布房间名称"
          required
          hint="创建后您将成为该房间的房主 (owner)，可签发编辑者 / 批注者 / 只读分角色邀请码。"
        >
          <Input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") submit();
            }}
          />
        </Field>
      ) : (
        <Field
          label="房主分享的邀请码"
          required
          hint="编辑者 (editor) 邀请码受房主会员等级协同席位上限约束；只读观察者 (viewer) 不占编辑席位。"
        >
          <Input
            autoFocus
            mono
            value={inviteCode}
            placeholder="例如 HH-ED-XXXXXX / HH-VW-XXXXXX"
            onChange={(e) => setInviteCode(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") submit();
            }}
          />
        </Field>
      )}
    </Dialog>
  );
}

/* ================================================================ 3. 房间权限分级与邀请码管理 */
function InviteModal({ roomId, onClose }: { roomId: string; onClose: () => void }) {
  const [detail, setDetail] = useState<RoomDetailResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const [role, setRole] = useState("editor");
  const [expiresInHours, setExpiresInHours] = useState(72);
  const [maxUses, setMaxUses] = useState(0);
  const [creating, setCreating] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await api<RoomDetailResponse>(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}`);
      setDetail(res);
    } catch (e: any) {
      setError(e instanceof Error ? e : new Error(String(e)));
    } finally {
      setLoading(false);
    }
  }, [roomId]);

  useEffect(() => {
    load();
  }, [load]);

  const createInvite = async () => {
    setCreating(true);
    try {
      const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}/invites`, {
        method: "POST",
        body: { role, expiresInHours, maxUses },
      });
      toast.success(`已生成 ${role} 邀请码：${res?.invite?.code || ""}`);
      await load();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const members: RoomMember[] = Object.values(detail?.room?.members || {});
  const invites: RoomInvite[] = Object.values(detail?.room?.invites || {});
  const isOwner = detail?.role === "owner";

  return (
    <Dialog
      open
      size="lg"
      icon={<Link2 size={18} />}
      title={`房间权限分级与邀请码管理${detail?.room?.name ? ` · ${detail.room.name}` : ""}`}
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      {loading ? (
        <LoadingBlock rows={5} />
      ) : error || !detail ? (
        <ErrorState error={error || "无法加载房间详情"} onRetry={load} />
      ) : (
        <div className="hh-col hh-gap-4">
          <Alert
            tone="accent"
            icon={<Crown />}
            title={`房主会员配额：${detail.planName}`}
            actions={
              <Button
                size="sm"
                variant="soft"
                onClick={() => {
                  onClose();
                  navigate("recharge-center");
                }}
              >
                升级会员扩充席位
              </Button>
            }
          >
            最大协同编辑席位：<strong>{detail.maxCollabEditors} 人</strong> · <code>viewer</code> 只读观察者与{" "}
            <code>commenter</code> 批注者不占编辑席位。
          </Alert>

          {isOwner ? (
            <Panel title="生成分角色协作邀请码" subtitle="仅房主可用" icon={<Plus size={15} />}>
              <div className="hh-col hh-gap-3">
                <FormGrid cols={3}>
                  <Field label="授予房间角色">
                    <Select
                      value={role}
                      options={[
                        { value: "editor", label: "editor（可编辑节点 / 连线 / 生成）" },
                        { value: "commenter", label: "commenter（仅浏览与打批注图钉）" },
                        { value: "viewer", label: "viewer（只读浏览 · 不占编辑席位）" },
                      ]}
                      onChange={(e) => setRole(e.target.value)}
                    />
                  </Field>
                  <Field label="有效期（小时）">
                    <Input
                      type="number"
                      min={1}
                      max={720}
                      value={expiresInHours}
                      onChange={(e) => setExpiresInHours(Math.max(1, parseInt(e.target.value || "72", 10) || 72))}
                    />
                  </Field>
                  <Field label="次数上限（0 不限）">
                    <Input
                      type="number"
                      min={0}
                      value={maxUses}
                      onChange={(e) => setMaxUses(Math.max(0, parseInt(e.target.value || "0", 10) || 0))}
                    />
                  </Field>
                </FormGrid>
                <div className="hh-row" style={{ justifyContent: "flex-end" }}>
                  <Button variant="primary" size="sm" icon={<Plus />} loading={creating} onClick={createInvite}>
                    生成邀请码
                  </Button>
                </div>

                <Table<RoomInvite>
                  compact
                  data={invites}
                  rowKey={(inv) => inv.code}
                  empty="暂无已签发邀请码"
                  columns={[
                    { key: "code", title: "邀请码", render: (inv) => <code>{inv.code}</code> },
                    {
                      key: "role",
                      title: "绑定角色",
                      render: (inv) => {
                        const rm = roleMeta(inv.role);
                        return <Badge tone={rm.tone}>{inv.role}</Badge>;
                      },
                    },
                    {
                      key: "used",
                      title: "已用次数",
                      render: (inv) => `${inv.usedCount}${inv.maxUses ? ` / ${inv.maxUses}` : "（不限次）"}`,
                    },
                    {
                      key: "expires",
                      title: "过期时间",
                      render: (inv) => (
                        <span className="hh-muted">{fmtDateTime(inv.ExpiresAt || inv.expiresAt)}</span>
                      ),
                    },
                    {
                      key: "act",
                      title: "操作",
                      width: 90,
                      render: (inv) => (
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Copy size={13} />}
                          onClick={async () => {
                            await copyText(inv.code);
                            toast.success(`已复制邀请码 ${inv.code}`);
                          }}
                        >
                          复制
                        </Button>
                      ),
                    },
                  ]}
                />
              </div>
            </Panel>
          ) : (
            <Alert tone="neutral">
              您当前角色为 <code>{detail.role}</code>，仅房主可签发新的分角色邀请码。
            </Alert>
          )}

          <Panel title={`房间持久化成员列表 (${members.length})`} flush>
            <Table<RoomMember>
              flush
              compact
              data={members}
              rowKey={(m) => m.userId}
              empty="暂无成员"
              columns={[
                {
                  key: "name",
                  title: "成员昵称",
                  render: (m) => (
                    <span>
                      <strong>{m.displayName}</strong> <span className="hh-muted">({m.userId})</span>
                    </span>
                  ),
                },
                {
                  key: "role",
                  title: "房间权限角色",
                  render: (m) => {
                    const rm = roleMeta(m.role);
                    return <Badge tone={rm.tone}>{rm.label} ({m.role})</Badge>;
                  },
                },
                {
                  key: "joinedAt",
                  title: "加入时间",
                  render: (m) => <span className="hh-muted">{fmtDateTime(m.joinedAt)}</span>,
                },
              ]}
            />
          </Panel>
        </div>
      )}
    </Dialog>
  );
}

/* ================================================================ 4. 历史快照与无损回滚 */
function SnapshotsModal({
  roomId,
  canEdit,
  onClose,
  onRestored,
}: {
  roomId: string;
  canEdit: boolean;
  onClose: () => void;
  onRestored: (restored: RoomState) => void;
}) {
  const [snaps, setSnaps] = useState<RoomSnapshotSummary[]>([]);
  const [currentLamport, setCurrentLamport] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const [title, setTitle] = useState("");
  const [creating, setCreating] = useState(false);
  const [restoringId, setRestoringId] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await api(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots`);
      const lamp = Number(data?.currentLamport || 0);
      setSnaps(data?.snapshots || []);
      setCurrentLamport(lamp);
      setTitle(`手动里程碑快照 #v${lamp}`);
    } catch (e: any) {
      setError(e instanceof Error ? e : new Error(String(e)));
    } finally {
      setLoading(false);
    }
  }, [roomId]);

  useEffect(() => {
    load();
  }, [load]);

  const createSnapshot = async () => {
    setCreating(true);
    try {
      await api(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots`, {
        method: "POST",
        body: { title: title.trim(), reason: "manual" },
      });
      toast.success("已创建当前画布历史版本快照");
      await load();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const restoreSnapshot = async (snap: RoomSnapshotSummary) => {
    const ok = await confirm({
      title: `回滚到「${snap.title}」？`,
      message: "回滚前系统会自动生成 before_restore 保护备份，并实时同步至房间内全部在线成员。",
      confirmText: "确认无损回滚",
    });
    if (!ok) return;
    setRestoringId(snap.id);
    try {
      const res = await api(
        `/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots/${encodeURIComponent(snap.id)}/restore`,
        { method: "POST", body: {} }
      );
      toast.success("历史快照无损回滚成功，全体在线成员已实时同步");
      if (res?.room) onRestored(res.room);
      else onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRestoringId("");
    }
  };

  return (
    <Dialog
      open
      size="lg"
      icon={<History size={18} />}
      title={`画布历史版本快照与无损回滚 · 当前时钟 #v${currentLamport}`}
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      {loading ? (
        <LoadingBlock rows={4} />
      ) : error ? (
        <ErrorState error={error} onRetry={load} />
      ) : (
        <div className="hh-col hh-gap-3">
          {canEdit && (
            <div className="hh-row">
              <Input
                className="hh-grow"
                value={title}
                placeholder="输入里程碑快照名称（例如：第一集分镜精修定稿）…"
                onChange={(e) => setTitle(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") createSnapshot();
                }}
              />
              <Button variant="primary" icon={<Plus />} loading={creating} onClick={createSnapshot}>
                保存当前版本快照
              </Button>
            </div>
          )}

          <Alert tone="info">
            回滚前系统会自动生成 <code>before_restore</code> 保护备份，并通过实时总线向房间内全体在线协作者同步回滚状态。
          </Alert>

          <Table<RoomSnapshotSummary>
            compact
            maxHeight={360}
            data={snaps}
            rowKey={(snap) => snap.id}
            empty="暂无历史快照，点击上方按钮即可创建里程碑快照"
            columns={[
              { key: "title", title: "版本标题", render: (snap) => <strong>{snap.title}</strong> },
              { key: "reason", title: "来源类型", render: (snap) => <code>{snap.reason}</code> },
              {
                key: "scale",
                title: "规模",
                render: (snap) => `${snap.nodeCount} 节点 / ${snap.edgeCount} 连线`,
              },
              { key: "lamport", title: "时钟", render: (snap) => <code>#v{snap.lamport}</code> },
              {
                key: "created",
                title: "创建者与时间",
                render: (snap) => (
                  <span className="hh-muted">
                    {snap.createdBy} · {fmtDateTime(snap.createdAt, true)}
                  </span>
                ),
              },
              {
                key: "act",
                title: "回滚操作",
                width: 136,
                render: (snap) =>
                  canEdit ? (
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<RotateCcw size={13} />}
                      loading={restoringId === snap.id}
                      onClick={() => restoreSnapshot(snap)}
                    >
                      一键无损回滚
                    </Button>
                  ) : (
                    <span className="hh-subtle">只读</span>
                  ),
              },
            ]}
          />
        </div>
      )}
    </Dialog>
  );
}

/* ================================================================ 5. 影策插件与加密渠道配置 */
function isLocalEndpointHint(providerId: string, baseUrl: string): boolean {
  const pv = providerId.toLowerCase();
  const bu = baseUrl.toLowerCase();
  return (
    /ollama|lmstudio|comfy|local/.test(pv) ||
    /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(bu)
  );
}

function YingceModal({
  initialTab,
  yingceMeta,
  onClose,
  onReloadMeta,
  onMergeDiscoveredModels,
  onApplyProbedModel,
  onShowDiagnosticError,
}: {
  initialTab: "channels" | "plugins";
  yingceMeta: YingceMeta;
  onClose: () => void;
  onReloadMeta: () => Promise<void>;
  onMergeDiscoveredModels: (models: string[]) => void;
  onApplyProbedModel: (modelName: string) => void;
  onShowDiagnosticError: (err: any, title: string) => void;
}) {
  const health = useSession((st) => st.health);
  const membership = useSession((st) => st.membership);
  const connUser = useConn((st) => st.user);
  const canManageSystem = Boolean(
    connUser && connUser.role === "admin" && (health?.mode === "server" || connUser.id !== "local-admin")
  );

  const [tab, setTab] = useState<"channels" | "plugins">(initialTab);
  const [capFilter, setCapFilter] = useState<string>("");
  const [pluginQuery, setPluginQuery] = useState("");

  // 新增官方渠道表单状态（仅平台管理员可用）
  const [scope] = useState<"system">("system");
  const [providerId, setProviderId] = useState<string>("");
  const [name, setName] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [secretKey, setSecretKey] = useState("");
  const [defaultModel, setDefaultModel] = useState("");
  const [allowLocalEndpoint, setAllowLocalEndpoint] = useState(false);

  const [probing, setProbing] = useState(false);
  const [probingChannelId, setProbingChannelId] = useState("");
  const [saving, setSaving] = useState(false);
  const [probeResult, setProbeResult] = useState<ProbeChannelResult | null>(null);

  useEffect(() => {
    onReloadMeta();
  }, [onReloadMeta]);

  useEffect(() => {
    if (!providerId && yingceMeta.providers.length > 0) {
      const firstId = yingceMeta.providers[0]?.provider?.id || "";
      setProviderId(firstId);
      if (isLocalEndpointHint(firstId, baseUrl)) setAllowLocalEndpoint(true);
    }
  }, [yingceMeta.providers, providerId, baseUrl]);

  const providerOptions = useMemo(
    () =>
      (yingceMeta.providers || []).map((d) => ({
        value: d.provider?.id || "",
        label: `${d.provider?.label || d.provider?.id} (${d.pluginId} · ${(d.provider?.capabilities || []).join("/")})`,
      })),
    [yingceMeta.providers]
  );

  const normalizeProbeResult = useCallback(
    (raw: any): ProbeChannelResult => {
      const res = (raw && (raw.result || raw.probe)) || raw || {};
      const discovered = Array.isArray(res.discoveredModels) ? res.discoveredModels.filter(Boolean) : [];
      if (discovered.length > 0) onMergeDiscoveredModels(discovered);
      return {
        connected: Boolean(res.connected),
        latencyMs: res.latencyMs ?? res.diagnostic?.latencyMs,
        httpStatus: res.httpStatus ?? res.diagnostic?.httpStatus,
        probeMethod: res.probeMethod,
        resolvedUrl: res.resolvedUrl ?? res.diagnostic?.resolvedUrl,
        discoveredModels: discovered,
        diagnostic: res.diagnostic || null,
      };
    },
    [onMergeDiscoveredModels]
  );

  const handleProbeForm = async () => {
    setProbing(true);
    setProbeResult(null);
    try {
      const credentials: Record<string, string> = {};
      if (apiKey.trim()) credentials.apiKey = apiKey.trim();
      if (secretKey.trim()) credentials.secretKey = secretKey.trim();
      const res = await api("/api/v1/yingce/channels/probe", {
        method: "POST",
        body: {
          providerId,
          baseUrl: baseUrl.trim(),
          apiKey: apiKey.trim(),
          secretKey: secretKey.trim(),
          credentials,
          model: defaultModel.trim(),
          allowLocalEndpoint,
        },
      });
      setProbeResult(normalizeProbeResult(res));
    } catch (e: any) {
      const diag = extractDiagnostic(e);
      setProbeResult({
        connected: false,
        latencyMs: Number(diag?.latencyMs || 0),
        httpStatus: Number(diag?.httpStatus || e?.status || 0),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      onShowDiagnosticError(e, "测试连接失败");
    } finally {
      setProbing(false);
    }
  };

  const handleProbeSaved = async (channelId: string) => {
    setProbingChannelId(channelId);
    setProbeResult(null);
    try {
      const res = await api("/api/v1/yingce/channels/probe", {
        method: "POST",
        body: { channelId },
      });
      setProbeResult(normalizeProbeResult(res));
    } catch (e: any) {
      const diag = extractDiagnostic(e);
      setProbeResult({
        connected: false,
        latencyMs: Number(diag?.latencyMs || 0),
        httpStatus: Number(diag?.httpStatus || e?.status || 0),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      onShowDiagnosticError(e, "渠道连通性探测失败");
    } finally {
      setProbingChannelId("");
    }
  };

  const handleSaveChannel = async () => {
    setSaving(true);
    try {
      const credentials: Record<string, string> = { apiKey: apiKey.trim() };
      if (secretKey.trim()) credentials.secretKey = secretKey.trim();
      await api("/api/v1/yingce/channels", {
        method: "POST",
        body: {
          scope,
          providerId,
          name: name.trim(),
          baseUrl: baseUrl.trim(),
          defaultModel: defaultModel.trim(),
          allowLocalEndpoint,
          executionMode: "upstream",
          enabled: true,
          credentials,
        },
      });
      toast.success("已通过 AES-256-GCM 加密保存官方模型算力渠道");
      setName("");
      setApiKey("");
      setSecretKey("");
      await onReloadMeta();
    } catch (e) {
      onShowDiagnosticError(e, "保存官方模型渠道失败");
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteChannel = async (ch: any) => {
    const ok = await confirm({
      title: `删除官方模型渠道「${ch.name}」？`,
      message: "删除后已加密保存的官方密钥凭据将永久清除，不可恢复。",
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    try {
      await api("/api/v1/yingce/channels/delete", {
        method: "POST",
        body: { channelId: ch.id },
      });
      toast.success("已删除官方模型渠道");
      await onReloadMeta();
    } catch (e) {
      onShowDiagnosticError(e, "删除官方模型渠道失败");
    }
  };

  const stats = yingceMeta.stats || {};
  const filteredPlugins = useMemo(() => {
    const q = pluginQuery.trim().toLowerCase();
    return (yingceMeta.plugins || [])
      .filter((p) => (!capFilter ? true : (p.capabilities || []).includes(capFilter)))
      .filter((p) => {
        if (!q) return true;
        return (
          String(p.id || "").toLowerCase().includes(q) ||
          String(p.name || "").toLowerCase().includes(q) ||
          (p.providerIds || []).some((id: string) => id.toLowerCase().includes(q))
        );
      })
      .slice(0, 130);
  }, [yingceMeta.plugins, capFilter, pluginQuery]);

  return (
    <Dialog
      open
      size="xl"
      icon={<Plug size={18} />}
      title={`影策协议插件库 (${stats.totalPlugins || yingceMeta.plugins.length} 个已加载) · 花花官方统一算力网关`}
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      <div className="hh-col hh-gap-4">
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            {
              value: "channels",
              label: "花花官方统一算力通道",
              icon: <ShieldCheck size={14} />,
              count: yingceMeta.channels.length,
            },
            {
              value: "plugins",
              label: "已加载 yingce.plugin/v2 协议清单",
              icon: <Package size={14} />,
              count: stats.totalPlugins || yingceMeta.plugins.length,
            },
          ]}
        />

        {tab === "channels" ? (
          <div className="hh-col hh-gap-4">
            {!canManageSystem ? (
              <Alert
                tone="accent"
                icon={<ShieldCheck />}
                title="已强制启用花花官方统一算力通道（禁止自行接入第三方或个人 API Key）"
                actions={
                  <Button
                    size="sm"
                    variant="soft"
                    onClick={() => {
                      onClose();
                      navigate("membership-center", { sub: { tab: "team" } });
                    }}
                  >
                    管理小组与算力配额
                  </Button>
                }
              >
                所有画布生成节点与影策 v1.3.23 智能体任务统一通过花花服务端加密网关调度，当前绑定小组：
                <strong>{membership?.activeTeam?.name || "个人独立账本"}</strong>。
              </Alert>
            ) : (
              <Panel title="新增花花官方加密模型渠道（仅管理员）" subtitle="密钥使用 AES-256-GCM 服务端加密托管，永不下发客户端" icon={<Plus size={15} />}>
                <div className="hh-col hh-gap-3">
                  <FormGrid cols={2}>
                    <Field label="渠道归属范围">
                      <Input readOnly value="系统级官方统一渠道 (Scope: system)" />
                    </Field>
                    <Field label="关联影策协议插件">
                      <Select
                        value={providerId}
                        options={providerOptions}
                        onChange={(e) => {
                          const next = e.target.value;
                          setProviderId(next);
                          if (isLocalEndpointHint(next, baseUrl)) setAllowLocalEndpoint(true);
                        }}
                      />
                    </Field>
                    <Field label="官方渠道显示名称">
                      <Input
                        value={name}
                        placeholder="例如：花花官方 Seedance 2.0 专线"
                        onChange={(e) => setName(e.target.value)}
                      />
                    </Field>
                    <Field label="官方上游 Base URL" hint="对普通用户自动脱敏隐藏">
                      <Input
                        value={baseUrl}
                        placeholder="例如 https://api.openai.com"
                        onChange={(e) => setBaseUrl(e.target.value)}
                        onBlur={() => {
                          if (isLocalEndpointHint(providerId, baseUrl)) setAllowLocalEndpoint(true);
                        }}
                      />
                    </Field>
                    <Field label="API Key 密钥">
                      <PasswordInput
                        value={apiKey}
                        placeholder="sk-..."
                        onChange={(e) => setApiKey(e.target.value)}
                      />
                    </Field>
                    <Field label="Secret Key（可选）" hint="火山 / 腾讯 / 阿里云等双密钥协议填写">
                      <PasswordInput
                        value={secretKey}
                        placeholder="留空表示单 API Key 鉴权"
                        onChange={(e) => setSecretKey(e.target.value)}
                      />
                    </Field>
                    <Field label="默认模型 ID（可选）" hint="可点击下方测连自动发现并一键选用">
                      <Input
                        value={defaultModel}
                        placeholder="例如 gpt-4o / deepseek-chat"
                        onChange={(e) => setDefaultModel(e.target.value)}
                      />
                    </Field>
                    <div style={{ display: "flex", alignItems: "center", paddingTop: 18 }}>
                      <Checkbox
                        checked={allowLocalEndpoint}
                        onChange={setAllowLocalEndpoint}
                        label="允许官方内网算力节点端点"
                      />
                    </div>
                  </FormGrid>

                  <div className="hh-row-wrap" style={{ justifyContent: "flex-end" }}>
                    <Button icon={<Radar />} loading={probing} onClick={handleProbeForm}>
                      测试连接并拉取模型
                    </Button>
                    <Button variant="primary" icon={<ShieldCheck />} loading={saving} onClick={handleSaveChannel}>
                      加密保存官方渠道
                    </Button>
                  </div>

                  {(probing || probingChannelId) && (
                    <Alert tone="info">正在向目标端点发起连通性探测与模型列表拉取…</Alert>
                  )}

                  {probeResult && (
                    <div className={clsx(s.probeBox, probeResult.connected ? s.probeOk : s.probeFail)}>
                      <div className="hh-between" style={{ flexWrap: "wrap", gap: 6 }}>
                        <div className="hh-row-wrap">
                          <Badge
                            tone={probeResult.connected ? "success" : "danger"}
                            icon={probeResult.connected ? <CheckCircle2 size={12} /> : <XCircle size={12} />}
                          >
                            {probeResult.connected ? "连接成功" : "连接失败"}
                          </Badge>
                          {probeResult.latencyMs != null && <Badge>延迟 {probeResult.latencyMs} ms</Badge>}
                          {probeResult.httpStatus ? <Badge>HTTP {probeResult.httpStatus}</Badge> : null}
                          {probeResult.probeMethod ? <Badge>{probeResult.probeMethod}</Badge> : null}
                        </div>
                        {probeResult.resolvedUrl && (
                          <code className="hh-xs hh-muted hh-ellipsis" style={{ maxWidth: 340 }}>
                            {probeResult.resolvedUrl}
                          </code>
                        )}
                      </div>
                      <div>
                        <strong>诊断提示：</strong>
                        {probeResult.diagnostic?.actionableHint ||
                          (probeResult.connected
                            ? "上游连通性验证通过"
                            : probeResult.diagnostic?.upstreamMessage || "连接测试失败")}
                      </div>
                      {probeResult.discoveredModels && probeResult.discoveredModels.length > 0 && (
                        <div style={{ marginTop: 4 }}>
                          <div className="hh-xs hh-muted" style={{ marginBottom: 5 }}>
                            已发现可用模型（{probeResult.discoveredModels.length} 个，点击一键选用）：
                          </div>
                          <div className={s.probedModelsWrap}>
                            {probeResult.discoveredModels.slice(0, 80).map((m) => (
                              <Tag
                                key={m}
                                active={defaultModel === m}
                                onClick={() => {
                                  setDefaultModel(m);
                                  onApplyProbedModel(m);
                                }}
                              >
                                {m}
                              </Tag>
                            ))}
                          </div>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </Panel>
            )}

            <Panel title={`已启用官方算力渠道 (${yingceMeta.channels.length})`} flush>
              <Table
                flush
                compact
                data={yingceMeta.channels}
                rowKey={(c) => c.id}
                empty="正在同步官方算力渠道"
                columns={[
                  {
                    key: "name",
                    title: "官方渠道名称",
                    render: (c) => (
                      <div>
                        <div className="hh-strong">{c.name}</div>
                        {c.defaultModel && (
                          <div className="hh-xs hh-muted">
                            默认模型：<code>{c.defaultModel}</code>
                          </div>
                        )}
                      </div>
                    ),
                  },
                  {
                    key: "scope",
                    title: "网关属性",
                    render: () => <Badge tone="accent">花花官方专线</Badge>,
                  },
                  { key: "providerId", title: "协议 Provider", render: (c) => <code>{c.providerId}</code> },
                  {
                    key: "baseUrl",
                    title: "网关地址",
                    render: (c) => (
                      <code className="hh-xs hh-ellipsis" style={{ display: "inline-block", maxWidth: 180 }} title={c.baseUrl}>
                        {c.baseUrl || "official://huahua-gateway"}
                      </code>
                    ),
                  },
                  {
                    key: "secret",
                    title: "鉴权托管",
                    render: (c) => <code>{c.maskedSecrets?.apiKey || "服务端加密"}</code>,
                  },
                  ...(canManageSystem
                    ? [
                        {
                          key: "act",
                          title: "操作",
                          width: 152,
                          render: (c: any) => (
                            <div className="hh-row hh-gap-1">
                              <Button
                                size="sm"
                                icon={<Radar size={13} />}
                                loading={probingChannelId === c.id}
                                onClick={() => handleProbeSaved(c.id)}
                              >
                                测连
                              </Button>
                              {c.id === "sys-yingce-studio" ? (
                                <span className="hh-xs hh-subtle">内置保底</span>
                              ) : (
                                <Button
                                  size="sm"
                                  variant="danger-ghost"
                                  icon={<Trash2 size={13} />}
                                  onClick={() => handleDeleteChannel(c)}
                                >
                                  删除
                                </Button>
                              )}
                            </div>
                          ),
                        },
                      ]
                    : []),
                ]}
              />
            </Panel>
          </div>
        ) : (
          <div className="hh-col hh-gap-3">
            <div className="hh-between" style={{ flexWrap: "wrap", gap: 8 }}>
              <Segmented
                value={capFilter}
                onChange={setCapFilter}
                items={[
                  { value: "", label: "全部协议" },
                  { value: "video", label: "视频协议" },
                  { value: "image", label: "图片协议" },
                  { value: "text", label: "文本协议" },
                  { value: "audio", label: "音频协议" },
                ]}
              />
              <SearchInput
                size="sm"
                style={{ width: 220 }}
                value={pluginQuery}
                onChange={setPluginQuery}
                placeholder="筛选插件 ID / 名称 / Provider…"
              />
            </div>

            <div className="hh-xs hh-muted">
              扫描源条目：<code>{stats.rawEntriesScanned || 0}</code> · 独立插件：
              <code>{stats.totalPlugins || yingceMeta.plugins.length}</code> · Provider 数：
              <code>{stats.totalProviders || yingceMeta.providers.length}</code>
            </div>

            <Table
              compact
              maxHeight={390}
              data={filteredPlugins}
              rowKey={(p) => p.id}
              empty={<EmptyState compact title="无匹配协议插件" description="尝试切换能力筛选或清空搜索词" />}
              columns={[
                { key: "id", title: "插件 ID", render: (p) => <code>{p.id}</code> },
                {
                  key: "name",
                  title: "名称与版本",
                  render: (p) => (
                    <span>
                      <strong>{p.name}</strong> <span className="hh-muted">v{p.version}</span>
                    </span>
                  ),
                },
                {
                  key: "caps",
                  title: "多模态能力",
                  render: (p) =>
                    p.capabilities?.length ? (
                      <div className="hh-row-wrap hh-gap-1">
                        {p.capabilities.map((cap: string) => (
                          <Badge key={cap} tone="accent">
                            {cap}
                          </Badge>
                        ))}
                      </div>
                    ) : (
                      <span className="hh-subtle">扩展 / 支付</span>
                    ),
                },
                {
                  key: "providers",
                  title: "贡献 Provider ID",
                  render: (p) => <code>{(p.providerIds || []).join(", ") || "-"}</code>,
                },
                {
                  key: "source",
                  title: "加载源",
                  render: (p) => (
                    <span className="hh-muted">
                      {p.sourceKind === "yingce_repo" ? "影策全量包" : "内置核心包"}
                    </span>
                  ),
                },
              ]}
            />
          </div>
        )}
      </div>
    </Dialog>
  );
}

/* ================================================================ 6. 算力排障诊断弹窗 */
function DiagnosticModal({
  data,
  onClose,
  onOpenYingce,
}: {
  data: DiagnosticAlertState;
  onClose: () => void;
  onOpenYingce: () => void;
}) {
  const { diagnostic: diag } = data;
  return (
    <Dialog
      open
      size="md"
      icon={<AlertTriangle size={18} className="hh-danger" />}
      title={data.title}
      onClose={onClose}
      footer={
        <>
          <Button icon={<Plug />} onClick={onOpenYingce}>
            检查模型渠道配置
          </Button>
          <Button variant="primary" onClick={onClose}>
            我知道了
          </Button>
        </>
      }
    >
      <div className={s.diagHintBox}>
        <div className={s.diagHintTitle}>
          <AlertTriangle size={15} />
          <span>中文排障建议</span>
        </div>
        <div style={{ fontSize: 13.5, lineHeight: 1.65 }}>{diag.actionableHint}</div>
      </div>

      <div className={s.diagDetails}>
        <div>错误详情：{data.message}</div>
        {diag.stage && (
          <div>
            诊断阶段：<code>{diag.stage}</code>
            {diag.httpStatus ? (
              <>
                {" "}
                · HTTP <code>{diag.httpStatus}</code>
              </>
            ) : null}
            {diag.latencyMs ? (
              <>
                {" "}
                · 耗时 <code>{diag.latencyMs} ms</code>
              </>
            ) : null}
          </div>
        )}
        {diag.resolvedUrl && (
          <div>
            请求地址：<code>{diag.resolvedUrl}</code>
          </div>
        )}
        {diag.upstreamCode && (
          <div>
            上游错误码：<code>{diag.upstreamCode}</code>
          </div>
        )}
        {diag.upstreamMessage && diag.upstreamMessage !== data.message && (
          <div>
            上游原文：<code>{diag.upstreamMessage}</code>
          </div>
        )}
      </div>
    </Dialog>
  );
}

/* ================================================================ 7. 产物高清预览弹窗 */
function MediaLightboxModal({ data, onClose }: { data: MediaPreviewState; onClose: () => void }) {
  return (
    <Dialog
      open
      size="lg"
      title={data.title || "产物预览"}
      onClose={onClose}
      footer={
        <>
          <Button
            icon={<ExternalLink />}
            onClick={() => window.open(data.url, "_blank", "noopener,noreferrer")}
          >
            新窗口打开原图/视频
          </Button>
          <Button variant="primary" onClick={onClose}>
            关闭
          </Button>
        </>
      }
    >
      {data.kind === "video" ? (
        <video className={s.lightboxMedia} src={data.url} controls autoPlay loop />
      ) : (
        <img className={s.lightboxMedia} src={data.url} alt={data.title} />
      )}
    </Dialog>
  );
}
