import { useCallback, useEffect, useState } from "react";
import {
  Copy,
  Crown,
  History,
  KeyRound,
  Link2,
  Pin,
  Plus,
  RotateCcw,
  Sparkles,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { copyText, fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Panel,
  Select,
  Table,
  Textarea,
  confirm,
  toast,
} from "@/ui";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import { AssetVaultPickerModal } from "./CanvasAssetsSection";
import {
  roleMeta,
  type CanvasModalState,
  type MediaPreviewState,
  type RoomDetailResponse,
  type RoomInvite,
  type RoomMember,
  type RoomSnapshotSummary,
  type RoomState,
} from "./types";
import s from "./canvas.module.css";

interface CanvasModalsProps {
  modal: CanvasModalState;
  onClose: () => void;
  room: RoomState | null;
  canEdit: boolean;
  onReloadMeta: (preferredRoomId?: string) => Promise<void>;
  onSwitchCollabRoom: (roomId: string) => void;
  onRoomRestored: (restored: RoomState) => void;
  onAddComment: (x: number, y: number, content: string) => boolean;
  onPickVaultAsset: (asset: MediaAsset, target: "composer" | "node" | "storyboard", nodeId?: string) => void;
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
            props.onSwitchCollabRoom(roomId);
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
    case "media":
      return <MediaLightboxModal data={modal.data} onClose={onClose} />;
    case "asset-picker":
      return (
        <AssetVaultPickerModal
          open
          defaultKind={
            modal.nodeId && props.room?.nodes?.[modal.nodeId]?.kind === "audio" ? "voice" : "image"
          }
          onClose={onClose}
          onPick={(asset) => props.onPickVaultAsset(asset, modal.target, modal.nodeId)}
        />
      );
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
      description={`目标坐标：(${x}, ${y})`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" icon={<Pin size={14} />} onClick={() => onSubmit(text)}>
            钉在画布上
          </Button>
        </>
      }
    >
      <Field label="审片批注内容" required>
        <Textarea
          autoFocus
          rows={3}
          value={text}
          placeholder="例如：第 2 镜逆光轮廓建议再亮一点，衔接下一镜拔剑特写…"
          onChange={(e) => setText(e.target.value)}
        />
      </Field>
    </Dialog>
  );
}

/* ================================================================ 2. 新建 / 邀请码加入团队协作房间 */
function RoomModal({
  mode,
  onClose,
  onRoomEntered,
}: {
  mode: "create" | "join";
  onClose: () => void;
  onRoomEntered: (roomId: string) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [inviteCode, setInviteCode] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (mode === "create" && !name.trim()) {
      toast.warning("请先输入协作房间名称");
      return;
    }
    setBusy(true);
    try {
      if (mode === "create") {
        const res = await api("/api/v1/collab/rooms", {
          method: "POST",
          body: { name: name.trim() },
        });
        toast.success("已创建协作房间：" + (res?.room?.name || name.trim()));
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
        toast.success(`成功加入「${res?.room?.name || "协作画布"}」`);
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
      title={mode === "create" ? "新建团队多人实时协作房间" : "凭邀请码加入团队协作画布"}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={busy} onClick={() => void submit()}>
            {mode === "create" ? "创建并进入房间" : "验证邀请码并加入"}
          </Button>
        </>
      }
    >
      {mode === "create" ? (
        <Field label="协作房间名称" required hint="创建后您将成为房主，可签发编辑者、批注者或只读邀请码。">
          <Input
            autoFocus
            value={name}
            placeholder="例如：短剧分镜协作空间"
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void submit();
            }}
          />
        </Field>
      ) : (
        <Field label="房间邀请码" required>
          <Input
            autoFocus
            mono
            value={inviteCode}
            placeholder="例如 HH-ED-XXXXXX"
            onChange={(e) => setInviteCode(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void submit();
            }}
          />
        </Field>
      )}
    </Dialog>
  );
}

/* ================================================================ 3. 房间邀请码与角色权限 */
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
    void load();
  }, [load]);

  const createInvite = async () => {
    setCreating(true);
    try {
      const res = await api(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}/invites`, {
        method: "POST",
        body: { role, expiresInHours, maxUses },
      });
      toast.success(`已生成邀请码：${res?.invite?.code || ""}`);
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
      title={`团队协作邀请码与成员权限${detail?.room?.name ? ` · ${detail.room.name}` : ""}`}
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      {loading ? (
        <LoadingBlock rows={4} />
      ) : error || !detail ? (
        <ErrorState error={error || "无法加载房间详情"} onRetry={load} />
      ) : (
        <div className="hh-col hh-gap-4">
          <Alert
            tone="accent"
            icon={<Crown />}
            title={`当前方案：${detail.planName}`}
            actions={
              <Button
                size="sm"
                variant="soft"
                onClick={() => {
                  onClose();
                  navigate("recharge-center");
                }}
              >
                扩充协同席位
              </Button>
            }
          >
            协同编辑席位上限：<strong>{detail.maxCollabEditors} 人</strong> · 批注者与只读观察者不占编辑席位。
          </Alert>

          {isOwner && (
            <Panel title="生成协作邀请码" icon={<Plus size={15} />}>
              <div className="hh-col hh-gap-3">
                <FormGrid cols={3}>
                  <Field label="授予角色">
                    <Select
                      value={role}
                      options={[
                        { value: "editor", label: "编辑者（可编辑节点与生成）" },
                        { value: "commenter", label: "批注者（浏览与打批注）" },
                        { value: "viewer", label: "只读观察者（不占席位）" },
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
                  <Field label="使用次数上限（0 不限）">
                    <Input
                      type="number"
                      min={0}
                      value={maxUses}
                      onChange={(e) => setMaxUses(Math.max(0, parseInt(e.target.value || "0", 10) || 0))}
                    />
                  </Field>
                </FormGrid>
                <div>
                  <Button variant="primary" size="sm" loading={creating} onClick={() => void createInvite()}>
                    生成邀请码
                  </Button>
                </div>
              </div>
            </Panel>
          )}

          {invites.length > 0 && (
            <Panel title={`可用邀请码 (${invites.length})`}>
              <Table<RoomInvite>
                rowKey={(r) => r.code}
                data={invites}
                columns={[
                  {
                    key: "code",
                    title: "邀请码",
                    render: (r) => <code>{r.code}</code>,
                  },
                  {
                    key: "role",
                    title: "角色",
                    render: (r) => <Badge tone={roleMeta(r.role).tone}>{roleMeta(r.role).label}</Badge>,
                  },
                  {
                    key: "used",
                    title: "使用次数",
                    render: (r) => `${r.usedCount} / ${r.maxUses || "不限"}`,
                  },
                  {
                    key: "act",
                    title: "操作",
                    render: (r) => (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Copy size={12} />}
                        onClick={async () => {
                          await copyText(r.code);
                          toast.success("已复制邀请码");
                        }}
                      >
                        复制
                      </Button>
                    ),
                  },
                ]}
              />
            </Panel>
          )}

          <Panel title={`房间成员 (${members.length})`}>
            <Table<RoomMember>
              rowKey={(m) => m.userId}
              data={members}
              columns={[
                { key: "name", title: "成员昵称", render: (m) => m.displayName || m.userId },
                {
                  key: "role",
                  title: "权限",
                  render: (m) => <Badge tone={roleMeta(m.role).tone}>{roleMeta(m.role).label}</Badge>,
                },
                {
                  key: "joinedAt",
                  title: "加入时间",
                  render: (m) => (m.joinedAt ? fmtDateTime(m.joinedAt) : "-"),
                },
              ]}
            />
          </Panel>
        </div>
      )}
    </Dialog>
  );
}

/* ================================================================ 4. 协作房间历史快照 */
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
  const [list, setList] = useState<RoomSnapshotSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [title, setTitle] = useState("");
  const [creating, setCreating] = useState(false);
  const [restoringId, setRestoringId] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api<{ snapshots?: RoomSnapshotSummary[] }>(
        `/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots`
      );
      setList(Array.isArray(res?.snapshots) ? res.snapshots : []);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [roomId]);

  useEffect(() => {
    void load();
  }, [load]);

  const createSnap = async () => {
    setCreating(true);
    try {
      await api(`/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots`, {
        method: "POST",
        body: { title: title.trim() || "手动保存版本快照" },
      });
      setTitle("");
      toast.success("已创建画布版本快照");
      await load();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const restoreSnap = async (snap: RoomSnapshotSummary) => {
    const ok = await confirm({
      title: `确认恢复到快照「${snap.title}」？`,
      message: "恢复后房间内所有在线成员的画布状态将同步更新至该快照。",
      confirmText: "确认恢复",
    });
    if (!ok) return;
    setRestoringId(snap.id);
    try {
      const res = await api<{ room?: RoomState }>(
        `/api/v1/collab/rooms/${encodeURIComponent(roomId)}/snapshots/${encodeURIComponent(snap.id)}/restore`,
        { method: "POST" }
      );
      if (res?.room) {
        toast.success("已恢复画布快照");
        onRestored(res.room);
      }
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
      title="画布版本历史快照"
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      <div className="hh-col hh-gap-3">
        {canEdit && (
          <div className="hh-row hh-gap-2">
            <Input
              value={title}
              placeholder="输入版本备注，如：第一集定稿分镜 v1…"
              onChange={(e) => setTitle(e.target.value)}
            />
            <Button variant="primary" loading={creating} onClick={() => void createSnap()}>
              保存快照
            </Button>
          </div>
        )}

        {loading ? (
          <LoadingBlock rows={4} />
        ) : list.length === 0 ? (
          <EmptyState compact title="暂无历史快照" description="保存快照后，可随时一键回滚画布节点与连线版本。" />
        ) : (
          <Table<RoomSnapshotSummary>
            rowKey={(sItem) => sItem.id}
            data={list}
            columns={[
              { key: "title", title: "快照名称", render: (sItem) => <strong>{sItem.title}</strong> },
              { key: "counts", title: "规模", render: (sItem) => `${sItem.nodeCount} 节点 / ${sItem.edgeCount} 连线` },
              { key: "author", title: "创建人", render: (sItem) => sItem.createdBy || "-" },
              {
                key: "time",
                title: "时间",
                render: (sItem) => (sItem.createdAt ? fmtDateTime(sItem.createdAt) : "-"),
              },
              {
                key: "act",
                title: "操作",
                render: (sItem) =>
                  canEdit ? (
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<RotateCcw size={12} />}
                      loading={restoringId === sItem.id}
                      onClick={() => void restoreSnap(sItem)}
                    >
                      恢复此版本
                    </Button>
                  ) : null,
              },
            ]}
          />
        )}
      </div>
    </Dialog>
  );
}

/* ================================================================ 5. 高清媒体预览灯箱 */
function MediaLightboxModal({
  data,
  onClose,
}: {
  data: MediaPreviewState;
  onClose: () => void;
}) {
  return (
    <Dialog
      open
      size="lg"
      title={data.title || "高清作品预览"}
      onClose={onClose}
      footer={
        <>
          {data.prompt && (
            <Button
              variant="soft"
              icon={<Copy size={13} />}
              onClick={async () => {
                await copyText(data.prompt!);
                toast.success("已复制提示词");
              }}
            >
              复制提示词
            </Button>
          )}
          <Button variant="primary" onClick={onClose}>
            关闭预览
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-3">
        <div className={s.lightboxMedia}>
          {data.kind === "video" ? (
            <video controls autoPlay loop src={data.url} />
          ) : (
            <img src={data.url} alt={data.title} />
          )}
        </div>
        {data.prompt && (
          <div className={s.metaBox}>
            <span style={{ fontSize: 11.5, fontWeight: 700, color: "#9A4D0C" }}>生成提示词：</span>
            <span style={{ fontSize: 12, lineHeight: 1.5 }}>{data.prompt}</span>
          </div>
        )}
      </div>
    </Dialog>
  );
}
