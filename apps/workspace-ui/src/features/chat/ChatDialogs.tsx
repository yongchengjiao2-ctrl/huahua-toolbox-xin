import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Camera,
  Copy,
  Dices,
  ExternalLink,
  LogOut,
  MessageCircle,
  Search,
  Settings,
  Trash2,
  User,
  UserPlus,
  Users,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { chatMediaUrl, chatUser, chatUserId, cloudChatRoute, isAdmin, saveCloudChatUser, useConn, type AuthUser } from "@/core/conn";
import { copyText, fmtDateTime } from "@/core/format";
import { useSession } from "@/core/session";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Card,
  Checkbox,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  SearchInput,
  Select,
  Tag,
  Textarea,
  confirm,
  toast,
  useFilePicker,
} from "@/ui";
import { StickerPickerDialog } from "./StickerPickerDialog";
import { useChatStore } from "./store";
import type { ChatMessage, ChatProfile, DiceOverrideItem } from "./types";
import {
  PROFILE_STATUSES,
  contactName,
  disambiguatedName,
} from "./utils";

/* ============================================================================
   1. Create Personal Group Dialog (任意个人用户自由拉好友建群)
   ============================================================================ */
function CreateGroupDialog({ onClose }: { onClose: () => void }) {
  const friends = useChatStore((s) => s.friends);
  const refreshFriends = useChatStore((s) => s.refreshFriends);
  const createPersonalGroup = useChatStore((s) => s.createPersonalGroup);

  const [name, setName] = useState("");
  const [filter, setFilter] = useState("");
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    void refreshFriends();
  }, [refreshFriends]);

  const visible = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return friends;
    return friends.filter((f) =>
      `${f.displayName} ${f.username} ${f.friendCode || ""} ${f.remark || ""}`.toLowerCase().includes(q)
    );
  }, [friends, filter]);

  const toggle = (uid: string, checked: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(uid);
      else next.delete(uid);
      return next;
    });
  };

  const handleSubmit = async () => {
    const trimmed = name.trim();
    if (!trimmed) {
      toast.warning("请填写群聊名称");
      return;
    }
    setSubmitting(true);
    try {
      const ch = await createPersonalGroup(trimmed, Array.from(selected));
      onClose();
      toast.success(`群聊「${ch?.name || trimmed}」已创建`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      icon={<Users size={18} />}
      title="发起群聊"
      description="任意个人用户均可自由勾选自己的好友建群，创建后也可随时邀请更多好友加入"
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={submitting} onClick={() => void handleSubmit()}>
            创建群聊
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-4">
        <Field label="群聊名称" required>
          <Input
            autoFocus
            maxLength={32}
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="例如：周末短剧剪辑交流群"
            onKeyDown={(e) => {
              if (e.key === "Enter") void handleSubmit();
            }}
          />
        </Field>

        <Field
          label={`选择好友（已选 ${selected.size} / ${friends.length} 人）`}
          hint="创建后您和群内成员均可随时邀请更多好友入群"
        >
          {friends.length > 5 && (
            <div style={{ marginBottom: 8 }}>
              <SearchInput size="sm" value={filter} onChange={setFilter} placeholder="筛选好友昵称或好友号…" />
            </div>
          )}
          <div className="hh-chat-check-list">
            {visible.length > 0 ? (
              visible.map((f) => {
                const label = f.remark || f.displayName || f.username;
                return (
                  <div key={f.userId} className="hh-chat-check-row">
                    <Checkbox
                      checked={selected.has(f.userId)}
                      onChange={(v) => toggle(f.userId, v)}
                      label={
                        <span className="hh-row hh-gap-2">
                          <Avatar
                            name={label}
                            src={f.avatarUrl ? chatMediaUrl(f.avatarUrl) : undefined}
                            size={22}
                          />
                          <span>{label}</span>
                          <span className="hh-xs hh-subtle">
                            {f.friendCode || `@${f.username}`}
                            {f.online ? " · 在线" : ""}
                          </span>
                        </span>
                      }
                    />
                  </div>
                );
              })
            ) : (
              <div className="hh-small hh-subtle" style={{ padding: 8 }}>
                {friends.length === 0
                  ? "您暂未添加好友，可先去「好友」页签加好友，也可直接创建空群稍后邀请"
                  : "无匹配好友"}
              </div>
            )}
          </div>
        </Field>
      </div>
    </Dialog>
  );
}

/* ============================================================================
   2. Manage Group Dialog (支持邀请好友入群、群主改名与成员退群)
   ============================================================================ */
function ManageGroupDialog({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const channels = useChatStore((s) => s.channels);
  const contacts = useChatStore((s) => s.contacts);
  const friends = useChatStore((s) => s.friends);
  const selfProfile = useChatStore((s) => s.selfProfile);
  const bootstrap = useChatStore((s) => s.bootstrap);
  const refreshFriends = useChatStore((s) => s.refreshFriends);
  const inviteFriendsToGroup = useChatStore((s) => s.inviteFriendsToGroup);
  const leavePersonalGroup = useChatStore((s) => s.leavePersonalGroup);

  const ch = channels.find((c) => c.id === channelId);
  const myId = chatUserId();
  const canEdit = Boolean(ch && (isAdmin() || ch.ownerId === myId));

  useEffect(() => {
    void refreshFriends();
  }, [refreshFriends]);

  const allUsers = useMemo(() => {
    const list: ChatProfile[] = [...contacts];
    if (selfProfile && !list.some((u) => u.userId === selfProfile.userId)) {
      list.unshift(selfProfile);
    }
    for (const f of friends) {
      if (!list.some((u) => u.userId === f.userId)) {
        list.push({
          userId: f.userId,
          username: f.username,
          displayName: f.displayName,
          avatarUrl: f.avatarUrl,
          friendCode: f.friendCode,
          online: f.online,
        });
      }
    }
    if (list.length === 0) {
      list.push({ userId: myId, displayName: "当前账号", online: true });
    }
    return list;
  }, [contacts, friends, selfProfile, myId]);

  const [name, setName] = useState(ch?.name || "");
  const [selected, setSelected] = useState<Set<string>>(() => new Set(ch?.memberIds || []));
  const [inviteSelected, setInviteSelected] = useState<Set<string>>(() => new Set());
  const [saving, setSaving] = useState(false);
  const [inviting, setInviting] = useState(false);
  const [leaving, setLeaving] = useState(false);

  if (!ch || ch.kind !== "custom") return null;

  const existingIds = new Set(ch.memberIds || []);
  const invitableFriends = friends.filter((f) => !existingIds.has(f.userId));
  const visibleUsers = canEdit ? allUsers : allUsers.filter((u) => selected.has(u.userId));

  const toggle = (uid: string, checked: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(uid);
      else next.delete(uid);
      return next;
    });
  };

  const toggleInvite = (uid: string, checked: boolean) => {
    setInviteSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(uid);
      else next.delete(uid);
      return next;
    });
  };

  const handleSave = async () => {
    const grpKey = ch.groupId || ch.id;
    setSaving(true);
    try {
      await api.post(`/api/v1/chat/groups/${encodeURIComponent(grpKey)}/members`, {
        name: name.trim(),
        memberIds: Array.from(selected),
      });
      toast.success("群聊名称与成员列表已同步更新");
      await bootstrap();
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleInvite = async () => {
    if (inviteSelected.size === 0) return;
    setInviting(true);
    try {
      await inviteFriendsToGroup(ch.id, Array.from(inviteSelected));
      toast.success(`已邀请 ${inviteSelected.size} 位好友加入群聊`);
      setInviteSelected(new Set());
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setInviting(false);
    }
  };

  const handleLeave = async () => {
    const ok = await confirm({
      title: `退出群聊「${ch.name}」？`,
      message: "退出后将不再接收该群聊的新消息。",
      confirmText: "确认退出",
      danger: true,
    });
    if (!ok) return;
    setLeaving(true);
    try {
      const done = await leavePersonalGroup(ch.id);
      if (done) onClose();
    } finally {
      setLeaving(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      icon={<Settings size={18} />}
      title={`群聊管理 · ${ch.name}`}
      footerBetween
      footer={
        <>
          <Button variant="danger-ghost" icon={<LogOut size={14} />} loading={leaving} onClick={() => void handleLeave()}>
            退出群聊
          </Button>
          <div className="hh-row hh-gap-2">
            <Button onClick={onClose}>关闭</Button>
            {canEdit && (
              <Button variant="primary" loading={saving} onClick={() => void handleSave()}>
                保存群设置
              </Button>
            )}
          </div>
        </>
      }
    >
      <div className="hh-col hh-gap-4">
        <Field label="群聊名称">
          <Input
            maxLength={32}
            value={name}
            disabled={!canEdit}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>

        {invitableFriends.length > 0 && (
          <Field label={`邀请我的好友入群（已选 ${inviteSelected.size} 人）`}>
            <div className="hh-chat-check-list">
              {invitableFriends.map((f) => (
                <div key={f.userId} className="hh-chat-check-row">
                  <Checkbox
                    checked={inviteSelected.has(f.userId)}
                    onChange={(v) => toggleInvite(f.userId, v)}
                    label={
                      <span className="hh-row hh-gap-2">
                        <Avatar
                          name={f.displayName || f.username}
                          src={f.avatarUrl ? chatMediaUrl(f.avatarUrl) : undefined}
                          size={20}
                        />
                        <span>{f.remark || f.displayName || f.username}</span>
                        {f.friendCode && <span className="hh-xs hh-subtle">{f.friendCode}</span>}
                      </span>
                    }
                  />
                </div>
              ))}
            </div>
            <div style={{ marginTop: 8, display: "flex", justifyContent: "flex-end" }}>
              <Button
                size="sm"
                variant="soft"
                icon={<UserPlus size={13} />}
                disabled={inviteSelected.size === 0}
                loading={inviting}
                onClick={() => void handleInvite()}
              >
                邀请所选好友入群
              </Button>
            </div>
          </Field>
        )}

        <Field
          label={`群成员（共 ${selected.size} 人）`}
          hint={canEdit ? "您是群主或管理员，可调整群名与成员" : "所有群成员均可随时邀请自己的好友加入"}
        >
          <div className="hh-chat-check-list">
            {visibleUsers.map((u) => {
              const isOwner = u.userId === ch.ownerId;
              return (
                <div key={u.userId} className="hh-chat-check-row">
                  <Checkbox
                    checked={selected.has(u.userId)}
                    disabled={!canEdit || isOwner}
                    onChange={(v) => toggle(u.userId, v)}
                    label={
                      <span className="hh-row hh-gap-2">
                        <span
                          className={u.online ? "hh-chat-inline-dot hh-chat-inline-dot--on" : "hh-chat-inline-dot"}
                        />
                        <span>{disambiguatedName(u, allUsers)}</span>
                        {isOwner && <Badge tone="warning">群主</Badge>}
                      </span>
                    }
                  />
                </div>
              );
            })}
          </div>
        </Field>
      </div>
    </Dialog>
  );
}

/* ============================================================================
   3. Edit Own Profile Dialog (纯个人资料，无强制小组/角色)
   ============================================================================ */
function EditProfileDialog({ onClose }: { onClose: () => void }) {
  const selfProfile = useChatStore((s) => s.selfProfile);
  const setSelfProfile = useChatStore((s) => s.setSelfProfile);
  const connUserLocal = useConn((s) => s.user);
  const connUser = chatUser() || connUserLocal;

  const [displayName, setDisplayName] = useState(selfProfile?.displayName || connUser?.displayName || "");
  const [statusText, setStatusText] = useState(selfProfile?.statusText || "在线");
  const [signature, setSignature] = useState(selfProfile?.signature || connUser?.signature || "");
  const [avatarUrl, setAvatarUrl] = useState(selfProfile?.avatarUrl || connUser?.avatarUrl || "");
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);

  const friendCode = connUser?.friendCode || selfProfile?.friendCode || "";

  const [pickAvatar, avatarInputNode] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      setUploading(true);
      try {
        const fd = new FormData();
        fd.append("avatar", f, f.name || "avatar.png");
        const data = await api.post<{ avatarUrl?: string; user?: AuthUser }>("/api/v1/auth/avatar", fd);
        let nextUrl = data?.avatarUrl || data?.user?.avatarUrl || "";
        if (data?.user) useConn.getState().setConn({ user: data.user });
        // 聊天走官网服务器时，头像也传一份到官网，好友才能看到
        const route = cloudChatRoute();
        if (route) {
          const cfd = new FormData();
          cfd.append("avatar", f, f.name || "avatar.png");
          const cr = await fetch(`${route.base}/api/v1/auth/avatar`, {
            method: "POST",
            headers: { Authorization: `Bearer ${route.token}` },
            body: cfd,
          });
          const cdata = await cr.json().catch(() => ({}));
          if (!cr.ok) throw new Error(cdata?.error || "头像同步到聊天服务器失败");
          nextUrl = cdata?.avatarUrl || cdata?.user?.avatarUrl || nextUrl;
          if (cdata?.user) saveCloudChatUser(cdata.user);
        }
        if (nextUrl) setAvatarUrl(nextUrl);
        toast.success("头像已上传并同步");
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp" }
  );

  const handleSave = async () => {
    setSaving(true);
    try {
      const authRes = await api
        .post<{ user?: AuthUser }>("/api/v1/auth/profile", {
          displayName: displayName.trim(),
          signature: signature.trim(),
          statusText: statusText.trim(),
        })
        .catch(() => null);
      if (authRes?.user) {
        useConn.getState().setConn({ user: authRes.user });
      } else {
        await useSession.getState().refreshMe().catch(() => null);
      }

      const res = await api.post<{ profile?: ChatProfile }>("/api/v1/chat/profile", {
        displayName: displayName.trim(),
        statusText: statusText.trim(),
        signature: signature.trim(),
        avatarUrl,
      });
      if (res?.profile) setSelfProfile(res.profile);
      toast.success("个人名片已更新并实时同步");
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      icon={<User size={18} />}
      title="编辑个人名片"
      description="修改头像、昵称、在线状态与个性签名，实时同步给你的好友"
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={saving} onClick={() => void handleSave()}>
            保存资料
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-4">
        <div className="hh-row hh-gap-4">
          <Avatar
            name={displayName || "我"}
            src={avatarUrl ? chatMediaUrl(avatarUrl) : undefined}
            size={58}
          />
          <div className="hh-col hh-gap-1">
            <Button
              size="sm"
              icon={<Camera size={14} />}
              loading={uploading}
              onClick={pickAvatar}
            >
              上传新头像
            </Button>
            <span className="hh-xs hh-subtle">支持 PNG / JPG / WebP / GIF，自动同步至全部消息气泡</span>
          </div>
        </div>

        {friendCode && (
          <div className="hh-between" style={{ padding: "8px 10px", borderRadius: 8, background: "var(--surface-2)", border: "1px solid var(--border)" }}>
            <span className="hh-small">
              我的个人好友号：<code className="hh-strong">{friendCode}</code>
            </span>
            <Button
              size="sm"
              variant="ghost"
              icon={<Copy size={12} />}
              onClick={async () => {
                await copyText(friendCode);
                toast.success(`已复制好友号 ${friendCode}`);
              }}
            >
              复制
            </Button>
          </div>
        )}

        <Field label="显示昵称">
          <Input
            maxLength={24}
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            placeholder="输入你的显示昵称"
          />
        </Field>

        <Field label="在线状态">
          <Input
            maxLength={24}
            value={statusText}
            onChange={(e) => setStatusText(e.target.value)}
            placeholder="自定义状态文本"
          />
          <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 6 }}>
            {PROFILE_STATUSES.map((st) => (
              <Tag key={st} active={statusText === st} onClick={() => setStatusText(st)}>
                {st}
              </Tag>
            ))}
          </div>
        </Field>

        <Field label="个性签名（最多 120 字）">
          <Textarea
            rows={2}
            maxLength={120}
            value={signature}
            onChange={(e) => setSignature(e.target.value)}
            placeholder="写一句个人简介或今日创作状态…"
          />
        </Field>
      </div>
      {avatarInputNode}
    </Dialog>
  );
}

/* ============================================================================
   4. Member Profile Dialog (个人名片 + 加好友 / 私聊 / 删除好友)
   ============================================================================ */
function MemberProfileDialog({
  userId,
  fallbackName,
  onClose,
}: {
  userId: string;
  fallbackName?: string;
  onClose: () => void;
}) {
  const contacts = useChatStore((s) => s.contacts);
  const friends = useChatStore((s) => s.friends);
  const openDirectChat = useChatStore((s) => s.openDirectChat);
  const sendFriendRequest = useChatStore((s) => s.sendFriendRequest);
  const removeFriend = useChatStore((s) => s.removeFriend);
  const [busy, setBusy] = useState(false);

  const myId = chatUserId();
  const isSelf = userId === myId;
  const friendMatch = friends.find((f) => f.userId === userId);
  const contactMatch = contacts.find((c) => c.userId === userId);

  const member: ChatProfile = {
    userId,
    username: friendMatch?.username || contactMatch?.username,
    displayName: friendMatch?.displayName || contactMatch?.displayName || fallbackName || userId,
    avatarUrl: friendMatch?.avatarUrl || contactMatch?.avatarUrl,
    signature: friendMatch?.signature || contactMatch?.signature,
    statusText: contactMatch?.statusText,
    friendCode: friendMatch?.friendCode || contactMatch?.friendCode,
    online: friendMatch?.online ?? contactMatch?.online ?? false,
  };

  const handleAdd = async () => {
    setBusy(true);
    try {
      await sendFriendRequest({ targetUserId: member.userId, source: "search" });
    } finally {
      setBusy(false);
    }
  };

  const handleRemove = async () => {
    const ok = await confirm({
      title: `删除好友「${contactName(member)}」？`,
      message: "删除后将解除双方好友关系。",
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    try {
      await removeFriend(member.userId);
      onClose();
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      size="sm"
      icon={<User size={18} />}
      title="个人名片"
      footer={
        <>
          <Button onClick={onClose}>关闭</Button>
          {!isSelf && friendMatch && (
            <Button variant="danger-ghost" icon={<Trash2 size={14} />} loading={busy} onClick={() => void handleRemove()}>
              删除好友
            </Button>
          )}
          {!isSelf && !friendMatch && (
            <Button variant="secondary" icon={<UserPlus size={14} />} loading={busy} onClick={() => void handleAdd()}>
              加为好友
            </Button>
          )}
          {!isSelf && (
            <Button
              variant="primary"
              icon={<MessageCircle size={14} />}
              onClick={() => {
                onClose();
                void openDirectChat(member.userId);
              }}
            >
              发起 1v1 私聊
            </Button>
          )}
        </>
      }
    >
      <div className="hh-col hh-gap-3">
        <Card variant="inset">
          <div className="hh-row hh-gap-3">
            <Avatar
              name={contactName(member)}
              src={member.avatarUrl ? chatMediaUrl(member.avatarUrl) : undefined}
              size={56}
            />
            <div className="hh-col hh-gap-1" style={{ minWidth: 0 }}>
              <div className="hh-row hh-gap-2">
                <span style={{ fontSize: 16, fontWeight: 700 }} className="hh-ellipsis">
                  {contactName(member)}
                </span>
                <Badge tone={member.online ? "success" : "neutral"} dot>
                  {member.online ? "在线" : "离线"}
                </Badge>
              </div>
              {member.username && <div className="hh-small hh-muted">@{member.username}</div>}
              {member.friendCode ? (
                <div className="hh-xs hh-subtle">
                  好友号：<code className="hh-selectable">{member.friendCode}</code>
                </div>
              ) : (
                <div className="hh-xs hh-subtle">
                  账号 ID：<code>{member.userId}</code>
                </div>
              )}
            </div>
          </div>
        </Card>

        <Card variant="flat">
          <div className="hh-xs hh-subtle" style={{ marginBottom: 4 }}>
            状态与签名
          </div>
          <div className="hh-selectable">
            {member.signature || member.statusText || "这位创作者正在专注创作中"}
          </div>
        </Card>
      </div>
    </Dialog>
  );
}

/* ============================================================================
   5. Global Search Dialog
   ============================================================================ */
function GlobalSearchDialog({
  initialQuery,
  onClose,
}: {
  initialQuery?: string;
  onClose: () => void;
}) {
  const channels = useChatStore((s) => s.channels);
  const switchChannel = useChatStore((s) => s.switchChannel);
  const [query, setQuery] = useState(initialQuery || "");
  const [results, setResults] = useState<ChatMessage[]>([]);
  const [searched, setSearched] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const runSearch = useCallback(async (qStr: string) => {
    const trimmed = qStr.trim();
    if (!trimmed) return;
    setLoading(true);
    setError("");
    setSearched(true);
    try {
      const res = await api<{ messages?: ChatMessage[] }>(
        `/api/v1/chat/search${qs({ q: trimmed, limit: 60 })}`
      );
      setResults(res.messages || []);
    } catch (e) {
      setError(errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (initialQuery && initialQuery.trim()) {
      void runSearch(initialQuery);
    }
  }, [initialQuery, runSearch]);

  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      icon={<Search size={18} />}
      title="跨会话全文检索"
      description="仅检索您有权限访问的群聊与好友私聊记录"
    >
      <div className="hh-col hh-gap-3">
        <form
          className="hh-row hh-gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void runSearch(query);
          }}
        >
          <Input
            autoFocus
            className="hh-grow"
            icon={<Search size={14} />}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="输入关键词搜索消息、文件名或语音转写文本…"
          />
          <Button type="submit" variant="primary" loading={loading}>
            搜索
          </Button>
        </form>

        <div className="hh-chat-search-results">
          {loading ? (
            <LoadingBlock rows={4} />
          ) : error ? (
            <ErrorState error={error} onRetry={() => void runSearch(query)} />
          ) : !searched ? (
            <EmptyState
              compact
              icon={<Search size={22} />}
              title="输入关键词开始检索"
              description="支持按消息正文、附件名称及语音转写文本搜索"
            />
          ) : results.length === 0 ? (
            <EmptyState compact title={`未找到包含「${query}」的记录`} />
          ) : (
            <div className="hh-col hh-gap-2">
              {results.map((m) => {
                const ch = channels.find((c) => c.id === m.channelId);
                const chName = ch ? ch.name : m.channelId;
                return (
                  <Card
                    key={m.id}
                    variant="inset"
                    interactive
                    onClick={() => {
                      onClose();
                      void switchChannel(m.channelId, { focusSurface: true });
                    }}
                  >
                    <div className="hh-between" style={{ marginBottom: 4 }}>
                      <div className="hh-row hh-gap-2">
                        <span className="hh-strong">{m.displayName}</span>
                        <Badge tone="accent">{chName}</Badge>
                      </div>
                      <span className="hh-xs hh-subtle hh-num">{fmtDateTime(m.createdAt, true)}</span>
                    </div>
                    <div className="hh-small hh-selectable">
                      {m.text || m.transcript || m.mediaName || "[富媒体消息]"}
                    </div>
                  </Card>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </Dialog>
  );
}

/* ============================================================================
   6. Admin One-Shot Dice Override Dialog
   ============================================================================ */
function AdminDiceDialog({ onClose }: { onClose: () => void }) {
  const contacts = useChatStore((s) => s.contacts);
  const myId = chatUserId();

  const users = useMemo(() => {
    if (contacts.length > 0) return contacts;
    return [{ userId: myId, displayName: "本机管理员" } as ChatProfile];
  }, [contacts, myId]);

  const [overrides, setOverrides] = useState<DiceOverrideItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [targetUserId, setTargetUserId] = useState(users[0]?.userId || myId);
  const [val, setVal] = useState(6);
  const [saving, setSaving] = useState(false);

  const loadOverrides = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const res = await api<{ overrides?: DiceOverrideItem[] }>("/api/v1/admin/chat/dice-override");
      setOverrides(res.overrides || []);
    } catch (e) {
      setError(errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadOverrides();
  }, [loadOverrides]);

  const handleSave = async () => {
    setSaving(true);
    try {
      await api.post("/api/v1/admin/chat/dice-override", {
        targetUserId,
        value: val,
        clear: val === 0,
      });
      toast.success(
        val === 0
          ? "已清除骰子预设，恢复真随机"
          : `已预设下一次掷骰必定为 ${val} 点（命中一次后自动清除）`
      );
      await loadOverrides();
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleQuickClear = async (uid: string) => {
    try {
      await api.post("/api/v1/admin/chat/dice-override", {
        targetUserId: uid,
        value: 0,
        clear: true,
      });
      toast.success("已清除该成员的骰子预设");
      await loadOverrides();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      icon={<Dices size={18} />}
      title="管理员一次性骰子预设"
      description="仅管理员可预设指定成员下一次掷骰点数，命中一次后自动清除并恢复真随机"
      footer={
        <>
          <Button onClick={onClose}>关闭</Button>
          <Button variant="primary" loading={saving} onClick={() => void handleSave()}>
            保存一次性预设
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-4">
        {error && <Alert tone="danger">{error}</Alert>}

        <Field label="目标成员">
          <Select
            value={targetUserId}
            onChange={(e) => setTargetUserId(e.target.value)}
            options={users.map((u) => ({
              value: u.userId,
              label: `${contactName(u)} (${u.userId})`,
            }))}
          />
        </Field>

        <Field label="预设下一次点数">
          <Select
            value={val}
            onChange={(e) => setVal(Number(e.target.value))}
            options={[
              { value: 6, label: "6 点" },
              { value: 5, label: "5 点" },
              { value: 4, label: "4 点" },
              { value: 3, label: "3 点" },
              { value: 2, label: "2 点" },
              { value: 1, label: "1 点" },
              { value: 0, label: "取消预设（恢复真随机）" },
            ]}
          />
        </Field>

        <Card variant="inset">
          <div className="hh-small hh-strong" style={{ marginBottom: 6 }}>
            当前待生效的一次性预设
          </div>
          {loading ? (
            <LoadingBlock rows={2} />
          ) : overrides.length === 0 ? (
            <div className="hh-small hh-subtle">暂无待生效预设，全员处于服务端真随机状态</div>
          ) : (
            <div className="hh-col hh-gap-2">
              {overrides.map((o) => {
                const key = o.targetUserId || o.targetUsername || "";
                return (
                  <div key={key} className="hh-between hh-small">
                    <span>
                      目标 <code>{key}</code> → 下一次必出 <strong>{o.value} 点</strong>
                    </span>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => void handleQuickClear(o.targetUserId || key)}
                    >
                      清除
                    </Button>
                  </div>
                );
              })}
            </div>
          )}
        </Card>
      </div>
    </Dialog>
  );
}

/* ============================================================================
   7. Media Lightbox Dialog
   ============================================================================ */
function LightboxDialog({
  media,
  url,
  title,
  onClose,
}: {
  media: "image" | "video";
  url: string;
  title: string;
  onClose: () => void;
}) {
  return (
    <Dialog
      open
      onClose={onClose}
      size="xl"
      title={title || "多媒体预览"}
      footer={
        <>
          <a
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className="hh-btn hh-btn--secondary"
          >
            <ExternalLink size={14} />
            <span>新标签打开</span>
          </a>
          <Button variant="primary" onClick={onClose}>
            关闭
          </Button>
        </>
      }
    >
      <div className="hh-chat-lightbox-body">
        {media === "video" ? (
          <video src={url} controls autoPlay className="hh-chat-lightbox-media" />
        ) : (
          <img src={url} alt={title} className="hh-chat-lightbox-media" />
        )}
      </div>
    </Dialog>
  );
}

/* ============================================================================
   Global Single Host
   ============================================================================ */
export function ChatDialogHost() {
  const dialog = useChatStore((s) => s.dialog);
  const close = useChatStore((s) => s.closeDialog);

  if (!dialog) return null;
  switch (dialog.kind) {
    case "createGroup":
      return <CreateGroupDialog onClose={close} />;
    case "manageGroup":
      return <ManageGroupDialog channelId={dialog.channelId} onClose={close} />;
    case "editProfile":
      return <EditProfileDialog onClose={close} />;
    case "memberProfile":
      return (
        <MemberProfileDialog
          userId={dialog.userId}
          fallbackName={dialog.fallbackName}
          onClose={close}
        />
      );
    case "globalSearch":
      return <GlobalSearchDialog initialQuery={dialog.query} onClose={close} />;
    case "adminDice":
      return <AdminDiceDialog onClose={close} />;
    case "stickers":
      return <StickerPickerDialog initialTab={dialog.tab} onClose={close} />;
    case "lightbox":
      return (
        <LightboxDialog
          media={dialog.media}
          url={dialog.url}
          title={dialog.title}
          onClose={close}
        />
      );
    default:
      return null;
  }
}
