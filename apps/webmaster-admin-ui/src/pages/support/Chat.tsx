/* 用户沟通：照搬旧版 app.js 第 6 节。会话 GET support/sessions?status=&q=；消息 GET support/messages?sessionId=；
 * 回复 POST support/reply {sessionId, content, imageUrl}；图片 POST support/upload（FormData file）；完结 POST support/status。
 * 实时：WebSocket（socket.ts）。岗位账号没有实时通道，与旧版一样手动刷新。 */
import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";
import { CheckCircle2, Gift, ImagePlus, MessageSquare, RefreshCw, RotateCcw, Send, Zap } from "lucide-react";
import { Avatar, Button, Card, Chip, Dot, EmptyState, SearchInput, Seg, Textarea, useToast } from "@hh/ui";
import { request, session } from "@/api/client";
import { KV, mediaUrl, useLightbox } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { activeChat, onSupportEvent, useSupportLive } from "./socket";

export interface ChatSession {
  id: string;
  userId?: string;
  username?: string;
  displayName: string;
  userOnline?: boolean;
  unreadForAdmin: number;
  status: string;
  lastMessagePreview?: string;
  lastMessageAt?: string;
  clientSurface?: string;
  membershipTier?: string;
  contactHint?: string;
  lastIp?: string;
  createdAt?: string;
}
interface ChatMessage {
  id: string;
  senderRole: string;
  senderName: string;
  content?: string;
  imageUrl?: string;
  createdAt: string;
}

/** 旧版 surfaceLabel：客服会话与 Bug 的来源端 */
export function surfaceLabel(sf?: string) {
  const k = String(sf || "").toLowerCase();
  if (k === "desktop_app" || k === "desktop" || k === "app") return "桌面客户端";
  if (k === "workspace_web" || k === "workspace") return "云端工作台";
  if (k === "download_center") return "下载中心";
  return "官网网页端";
}

const FILTERS = [
  { value: "all", label: "全部" },
  { value: "unread", label: "待回复" },
  { value: "active", label: "进行中" },
  { value: "resolved", label: "已完结" },
];
const order = (a: ChatSession, b: ChatSession) => {
  if (a.unreadForAdmin > 0 !== b.unreadForAdmin > 0) return a.unreadForAdmin > 0 ? -1 : 1;
  return new Date(b.lastMessageAt || 0).getTime() - new Date(a.lastMessageAt || 0).getTime();
};

export function Chat({ focusId }: { focusId?: string }) {
  const role = useAuth((s) => s.role);
  const { loadBadges, go } = useApp();
  const live = useSupportLive((s) => s.status);
  const toast = useToast();
  const [filter, setFilter] = useState("all");
  const [q, setQ] = useState("");
  const [sessions, setSessions] = useState<ChatSession[] | null>(null);
  const [canned, setCanned] = useState<string[]>([]);
  const [activeId, setActiveId] = useState("");
  const [active, setActive] = useState<ChatSession | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const stream = useRef<HTMLDivElement>(null);
  const file = useRef<HTMLInputElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const [lightbox, openImage] = useLightbox();
  const activeRef = useRef("");
  activeRef.current = activeId;

  const upsert = useCallback((s: ChatSession) => {
    setSessions((list) => {
      const next = [...(list || [])];
      const i = next.findIndex((x) => x.id === s.id);
      if (i >= 0) next[i] = s;
      else next.unshift(s);
      return next.sort(order);
    });
    if (activeRef.current === s.id) setActive(s);
  }, []);

  const select = useCallback(
    async (id: string) => {
      setActiveId(id);
      activeChat.id = id;
      try {
        const res = await request<{ session: ChatSession; messages?: ChatMessage[] }>("/api/v1/webmaster/support/messages", { query: { sessionId: id } });
        if (activeRef.current !== id) return;
        setActive(res.session);
        setMessages(res.messages || []);
        upsert(res.session);
        loadBadges();
      } catch (e) {
        toast.show({ tone: "danger", title: "读取会话失败", description: (e as Error).message });
      }
    },
    [loadBadges, toast, upsert],
  );

  const load = useCallback(
    async (status = filter, kw = q) => {
      try {
        const res = await request<{ sessions?: ChatSession[]; cannedReplies?: string[] }>("/api/v1/webmaster/support/sessions", { query: { status, q: kw.trim() } });
        const list = res.sessions || [];
        setSessions(list);
        if (res.cannedReplies) setCanned(res.cannedReplies);
        setError("");
        return list;
      } catch (e) {
        setError((e as Error).message);
        return null;
      }
    },
    [filter, q],
  );

  // 首次进入：读列表；地址里带会话 ID（用户抽屉跳转）时定位到该会话，否则选第一条
  useEffect(() => {
    let alive = true;
    (async () => {
      const list = await load("all", "");
      if (!alive || !list) return;
      if (focusId) {
        if (!list.some((s) => s.id === focusId)) toast.show({ tone: "warning", title: "会话已不可用，请刷新" });
        else {
          await select(focusId);
          input.current?.focus();
          return;
        }
      }
      if (list.length && !activeRef.current) select(list[0].id);
    })();
    return () => {
      alive = false;
      activeChat.id = "";
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusId]);

  // 实时事件（旧版 sock.onmessage 的会话部分）
  useEffect(
    () =>
      onSupportEvent((data) => {
        if (data.type === "support.message") {
          if (data.session) upsert(data.session as unknown as ChatSession);
          if (data.session && data.session.id === activeRef.current && data.message) {
            const m = data.message as unknown as ChatMessage;
            setMessages((list) => (list.some((x) => x.id === m.id) ? list : [...list, m]));
            if (m.senderRole === "user") request("/api/v1/webmaster/support/messages", { query: { sessionId: activeRef.current } }).catch(() => undefined);
          }
        } else if (data.type === "support.session_updated" && data.session) {
          upsert(data.session as unknown as ChatSession);
        } else if (data.type === "support.presence" && data.sessionId) {
          setSessions((list) => (list ? list.map((s) => (s.id === data.sessionId ? { ...s, userOnline: !!data.userOnline } : s)) : list));
          if (activeRef.current === data.sessionId) setActive((s) => (s ? { ...s, userOnline: !!data.userOnline } : s));
        }
      }),
    [upsert],
  );

  useEffect(() => {
    stream.current?.scrollTo({ top: stream.current.scrollHeight });
  }, [messages]);

  const send = async (imageUrl = "") => {
    if (!activeId) return toast.show({ tone: "warning", title: "请先选择会话" });
    const content = text.trim();
    if (!content && !imageUrl) return;
    setSending(true);
    try {
      const res = await request<{ message?: ChatMessage; session?: ChatSession }>("/api/v1/webmaster/support/reply", { json: { sessionId: activeId, content, imageUrl } });
      setText("");
      if (res.message) setMessages((list) => (list.some((m) => m.id === res.message!.id) ? list : [...list, res.message!]));
      if (res.session) upsert(res.session);
    } catch (e) {
      toast.show({ tone: "danger", title: "发送失败", description: (e as Error).message });
    } finally {
      setSending(false);
    }
  };
  const upload = async (f: File) => {
    if (!f || !activeId) return;
    const fd = new FormData();
    fd.append("file", f, f.name || "reply.png");
    try {
      const up = await request<{ media?: { url?: string } }>("/api/v1/webmaster/support/upload", { method: "POST", body: fd });
      if (up.media?.url) await send(up.media.url);
    } catch (e) {
      toast.show({ tone: "danger", title: "图片发送失败", description: (e as Error).message });
    }
  };
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send("");
    }
  };
  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    for (const it of Array.from(e.clipboardData?.items || [])) {
      if (it.kind === "file" && it.type.startsWith("image/")) {
        const f = it.getAsFile();
        if (f) upload(f);
      }
    }
  };
  const toggle = async () => {
    if (!active) return;
    const next = active.status === "resolved" ? "open" : "resolved";
    try {
      const res = await request<{ session?: ChatSession }>("/api/v1/webmaster/support/status", { json: { sessionId: active.id, status: next } });
      if (res.session) upsert(res.session);
      loadBadges();
    } catch (e) {
      toast.show({ tone: "danger", title: "操作失败", description: (e as Error).message });
    }
  };

  const liveText = role !== "super" ? "岗位账号不连实时通道，请手动刷新" : { online: "实时通道在线", connecting: "连接中…", retrying: "重连中…", off: "实时通道未连接" }[live];
  const token = session.token;

  return (
    <div className="u6-chat">
      <Card padding="none" className="u6-chat__list">
        <div className="u6-chat__listhead">
          <SearchInput
            value={q}
            onChange={(v) => {
              setQ(v);
              load(filter, v);
            }}
            placeholder="搜索昵称、账号或内容"
            aria-label="搜索会话"
          />
          <div className="adm-scrollx">
            <Seg
              size="sm"
              block
              aria-label="会话筛选"
              value={filter}
              onChange={(v) => {
                setFilter(v);
                load(v, q);
              }}
              options={FILTERS}
            />
          </div>
          <p className="u6-live">
            <Dot tone={role === "super" && live === "online" ? "success" : "warning"} /> {liveText}
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => load()}>
              刷新
            </Button>
          </p>
        </div>
        <div className="u6-chat__sessions">
          {error ? (
            <p className="adm-error u6-pad">读取失败：{error}</p>
          ) : sessions === null ? (
            <p className="hh-muted u6-pad">正在读取会话…</p>
          ) : sessions.length === 0 ? (
            <EmptyState
              size="sm"
              icon={<MessageSquare />}
              title={filter === "all" && !q ? "还没有用户发起会话" : "没有符合条件的会话"}
              reason={filter === "all" && !q ? "用户在官网或客户端点「在线客服」后会出现在这里，新消息会实时提醒。" : "换一个筛选条件，或清空搜索再看。"}
              actions={
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setFilter("all");
                    setQ("");
                    load("all", "");
                  }}
                >
                  查看全部会话
                </Button>
              }
            />
          ) : (
            sessions.map((s) => (
              <button key={s.id} type="button" className={"u6-sess" + (s.id === activeId ? " is-active" : "")} onClick={() => select(s.id)}>
                <span className="u6-sess__top">
                  <span className="u6-sess__name">
                    <Dot tone={s.userOnline ? "success" : "neutral"} />
                    {s.displayName}
                  </span>
                  {s.unreadForAdmin > 0 ? (
                    <Chip size="sm" tone="warning">
                      {s.unreadForAdmin} 条待回复
                    </Chip>
                  ) : (
                    <Chip size="sm" tone={s.status === "resolved" ? "success" : "info"}>
                      {s.status === "resolved" ? "已完结" : "沟通中"}
                    </Chip>
                  )}
                </span>
                <span className="u6-sess__preview">{s.lastMessagePreview || "（无文字内容）"}</span>
                <small>
                  {surfaceLabel(s.clientSurface)} · {fmtTime(s.lastMessageAt)}
                </small>
              </button>
            ))
          )}
        </div>
      </Card>

      <Card padding="none" className="u6-chat__main">
        <div className="u6-chat__head">
          <div>
            <b>
              {active ? active.displayName : "选择左侧会话"}
              {active?.userOnline && (
                <Chip size="sm" tone="success" dot>
                  在线
                </Chip>
              )}
            </b>
            {active && (
              <small>
                {surfaceLabel(active.clientSurface)} · 会员：{active.membershipTier || "免费版"} · 会话 ID：{active.id}
              </small>
            )}
          </div>
          {active && (
            <Button size="sm" variant="secondary" icon={active.status === "resolved" ? <RotateCcw /> : <CheckCircle2 />} onClick={toggle}>
              {active.status === "resolved" ? "重新开启会话" : "标记已完结"}
            </Button>
          )}
        </div>
        <div className="u6-chat__stream" ref={stream}>
          {!active ? (
            <p className="hh-muted u6-pad">选择左侧会话开始回复。</p>
          ) : messages.length === 0 ? (
            <p className="hh-muted u6-pad">这个会话还没有消息。</p>
          ) : (
            messages.map((m) => (
              <div key={m.id} className={"u6-msg" + (m.senderRole === "admin" ? " is-admin" : "")}>
                <small>
                  {m.senderName} · {fmtTime(m.createdAt)}
                </small>
                <div className="u6-msg__bubble">
                  {m.content}
                  {m.imageUrl && (
                    <button type="button" className="u6-msg__img" onClick={() => openImage(mediaUrl(m.imageUrl!, token, session.apiBase))}>
                      <img src={mediaUrl(m.imageUrl, token, session.apiBase)} alt="聊天图片" />
                    </button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
        {canned.length > 0 && (
          <div className="u6-canned" aria-label="快捷回复">
            {canned.map((t, i) => (
              <button
                key={i}
                type="button"
                className="u6-canned__chip"
                title={t}
                onClick={() => {
                  setText(t);
                  input.current?.focus();
                }}
              >
                <Zap /> {t.length > 20 ? t.slice(0, 20) + "…" : t}
              </button>
            ))}
          </div>
        )}
        <div className="u6-composer">
          <input
            ref={file}
            type="file"
            hidden
            accept="image/png,image/jpeg,image/webp,image/gif"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) upload(f);
              e.target.value = "";
            }}
          />
          <Button variant="secondary" icon={<ImagePlus />} onClick={() => file.current?.click()} disabled={!active} title="发图片（也可 Ctrl+V 粘贴）">
            发图片
          </Button>
          <Textarea
            ref={input}
            rows={2}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={onKey}
            onPaste={onPaste}
            placeholder="回复（Enter 发送，Shift+Enter 换行，可粘贴图片）"
            aria-label="回复内容"
          />
          <Button variant="primary" icon={<Send />} onClick={() => send("")} disabled={sending || !active}>
            发送
          </Button>
        </div>
      </Card>

      <Card padding="md" className="u6-chat__profile" title="用户信息">
        {!active ? (
          <p className="hh-muted">选择会话后显示用户资料。</p>
        ) : (
          <>
            <div className="u6-profile__head">
              <Avatar name={active.displayName} size={36} tone="accent" />
              <b>{active.displayName}</b>
            </div>
            <KV
              rows={[
                ["状态", active.userOnline ? "在线" : "离线"],
                ["账号", active.username || active.userId || "访客"],
                ["档位", active.membershipTier || "未记录"],
                ["来源", surfaceLabel(active.clientSurface)],
                ["联系方式", active.contactHint || "未留"],
                ["IP", active.lastIp || "未记录"],
                ["开始于", fmtTime(active.createdAt)],
              ]}
            />
            {active.userId && role === "super" && (
              <Button block variant="secondary" icon={<Gift />} onClick={() => go("users", active.userId)} className="u6-mt">
                手动发放（打开用户抽屉）
              </Button>
            )}
          </>
        )}
      </Card>
      {lightbox}
    </div>
  );
}
