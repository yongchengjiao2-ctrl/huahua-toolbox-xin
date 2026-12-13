import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import {
  Copy,
  Headset,
  ImagePlus,
  Mail,
  MessageCircle,
  Send,
  Sparkles,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { CLOUD_SESSION_EVENT, DEFAULT_OFFICIAL_CLOUD_URL, cloudChatRoute, resolveClientMachineId, useConn } from "@/core/conn";
import { isInDesktopShell } from "@/core/desktop";
import { copyText, fmtDateTime } from "@/core/format";
import {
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
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";

interface PublicContactInfo {
  brandTitle: string;
  welcomeText: string;
  supportWeChat: string;
  supportWeChatNote: string;
  wechatQrUrl: string;
  officialQqGroup: string;
  supportEmail: string;
  businessEmail: string;
  hotline: string;
  workingHours: string;
  autoWelcomeMessage: string;
  quickQuestions: string[];
  adminOnline: boolean;
}

interface SupportSessionData {
  id: string;
  userId?: string;
  displayName: string;
  status: string;
  unreadForUser: number;
}

interface SupportMsgItem {
  id: string;
  sessionId: string;
  senderRole: "user" | "admin" | "system" | string;
  senderName: string;
  content: string;
  imageUrl?: string;
  createdAt: string;
}

interface ContactTicketItem {
  id: string;
  category: string;
  contactWay: string;
  subject: string;
  content: string;
  status: string;
  adminReply?: string;
  repliedBy?: string;
  createdAt: string;
}

const VISITOR_STORAGE_KEY = "hh-client-visitor-id";

function getClientVisitorId(localId: string): string {
  const key = localId ? VISITOR_STORAGE_KEY + ":" + localId : VISITOR_STORAGE_KEY;
  const fresh = () => "vis_" + Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, "0")).join("");
  try {
    let v = localStorage.getItem(key);
    if (!v || !/^[a-zA-Z0-9_-]{6,80}$/.test(v)) {
      v = fresh();
      localStorage.setItem(key, v);
    }
    return v;
  } catch {
    return fresh();
  }
}

// 客服使用站长服务地址。本机内核的凭证不能随请求发送到云端。
function subscribeCloudSession(refresh: () => void) {
  window.addEventListener(CLOUD_SESSION_EVENT, refresh);
  window.addEventListener("storage", refresh);
  return () => {
    window.removeEventListener(CLOUD_SESSION_EVENT, refresh);
    window.removeEventListener("storage", refresh);
  };
}

function supportClient(base: string, visitorId: string, token: string) {
  const headers = new Headers();
  if (token) {
    headers.set("Authorization", "Bearer " + token);
    headers.set("X-Huahua-Machine-Id", resolveClientMachineId());
  } else headers.set("X-Huahua-Session-Token", visitorId);
  async function request<T = unknown>(path: string, body?: object): Promise<T> {
    const h = new Headers(headers);
    if (body && !(body instanceof FormData)) h.set("Content-Type", "application/json");
    const res = await fetch(base + path, {
      method: body ? "POST" : "GET", headers: h, credentials: "omit", cache: "no-store",
      body: body instanceof FormData ? body : JSON.stringify(body),
      signal: AbortSignal.timeout(30000),
    });
    const data = await res.json();
    if (!res.ok || data?.ok === false) throw new Error(data?.error || "客服请求失败");
    return data;
  }
  function url(path: string) {
    const u = new URL(path, base + "/");
    if (u.origin !== new URL(base).origin) throw new Error("客服地址不匹配");
    if (token) u.searchParams.set("token", token);
    else u.searchParams.set("visitorId", visitorId);
    return u.href;
  }
  return { request, url };
}

const TICKET_CATEGORY_OPTIONS = [
  { value: "support", label: "产品使用咨询" },
  { value: "business", label: "团队采购 / 商务合作" },
  { value: "billing", label: "充值与账单问题" },
  { value: "custom", label: "定制开发合作" },
  { value: "other", label: "其他建议" },
];

export function ContactSupportDialog({
  initialTab = "live",
  onClose,
}: {
  initialTab?: "live" | "contact";
  onClose: () => void;
}) {
  const conn = useConn();
  const inShell = isInDesktopShell();
  const surface = inShell ? "desktop_app" : "workspace_web";
  // 本机注册用户按账号隔离会话，不将默认的本机管理员当成注册人。
  const localUser = conn.mode === "local" && conn.token && conn.user?.id && conn.user.id !== "local-admin"
    ? conn.user : null;
  const localId = localUser?.id || "";
  const guestId = useMemo(() => getClientVisitorId(localId), [localId]);

  const [tab, setTab] = useState<"live" | "contact">(initialTab);
  const [contact, setContact] = useState<PublicContactInfo | null>(null);
  const contactBase = conn.mode === "remote" && conn.remoteUrl
    ? conn.remoteUrl.replace(/\/+$/, "")
    : inShell || ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname)
      ? DEFAULT_OFFICIAL_CLOUD_URL : location.origin;
  const useAccount = (conn.mode === "remote" && !!conn.remoteUrl) || contactBase === location.origin;
  // 本机登录成功后官网鉴权可能稍晚完成，身份变化时重新建立客服会话。
  const cloudToken = useSyncExternalStore(subscribeCloudSession, () => {
    const route = cloudChatRoute();
    return route?.base === contactBase ? route.token : "";
  });
  const supportToken = useAccount ? conn.token : cloudToken;
  // 云端账号由服务端读取昵称。本机独立账号只提供显示名，不传本机凭证。
  const senderName = supportToken ? "" : localUser?.displayName?.trim() || localUser?.username?.trim() || "";
  const visitorId = supportToken ? "" : guestId;
  const client = useMemo(() => supportClient(contactBase, visitorId, supportToken), [contactBase, visitorId, supportToken]);
  const [contactError, setContactError] = useState(false);
  useEffect(() => {
    let active = true;
    let pending = false;
    const controller = new AbortController();
    setContact(null);
    setContactError(false);
    async function refreshContact() {
      if (pending || document.hidden) return;
      pending = true;
      const request = new AbortController();
      const cancel = () => request.abort();
      controller.signal.addEventListener("abort", cancel);
      const timeout = window.setTimeout(cancel, 10000);
      try {
        const response = await fetch(contactBase + "/api/v1/site/contact", {
          credentials: "omit", cache: "no-store", signal: request.signal
        });
        if (!response.ok) throw new Error("contact unavailable");
        const data = await response.json();
        if (!data.contact || typeof data.contact !== "object") throw new Error("invalid contact");
        if (active) {
          setContact(data.contact);
          setContactError(false);
          setAdminOnline(Boolean(data.contact.adminOnline));
        }
      } catch {
        if (active) setContactError(true);
      } finally {
        pending = false;
        window.clearTimeout(timeout);
        controller.signal.removeEventListener("abort", cancel);
      }
    }
    void refreshContact();
    const timer = window.setInterval(refreshContact, 15000);
    window.addEventListener("focus", refreshContact);
    document.addEventListener("visibilitychange", refreshContact);
    return () => {
      active = false;
      controller.abort();
      window.clearInterval(timer);
      window.removeEventListener("focus", refreshContact);
      document.removeEventListener("visibilitychange", refreshContact);
    };
  }, [contactBase]);
  const emptyContact = contact ? "无" : contactError ? "暂时无法加载" : "同步中…";
  const [adminOnline, setAdminOnline] = useState(false);

  // Live Chat State
  const [session, setSession] = useState<SupportSessionData | null>(null);
  const [messages, setMessages] = useState<SupportMsgItem[]>([]);
  const [msgInput, setMsgInput] = useState("");
  const [sending, setSending] = useState(false);
  const [uploadingImg, setUploadingImg] = useState(false);
  const streamRef = useRef<HTMLDivElement | null>(null);
  const [connectFailed, setConnectFailed] = useState(false);
  const [retry, setRetry] = useState(0);

  // Contact Ticket State
  const [tCategory, setTCategory] = useState("support");
  const [tName, setTName] = useState(conn.user?.displayName || conn.user?.username || "");
  const [tContact, setTContact] = useState(conn.user?.phone || "");
  const [tSubject, setTSubject] = useState("");
  const [tContent, setTContent] = useState("");
  const [submittingTicket, setSubmittingTicket] = useState(false);
  const [myTickets, setMyTickets] = useState<ContactTicketItem[]>([]);

  const loadTickets = useCallback(async () => {
    return client.request<{ tickets?: ContactTicketItem[] }>("/api/v1/site/contact/tickets");
  }, [client]);
  useEffect(() => {
    let active = true;
    setMyTickets([]);
    void loadTickets().then(res => { if (active) setMyTickets(res.tickets || []); }).catch(() => {});
    return () => { active = false; };
  }, [loadTickets]);

  useEffect(() => {
    let active = true;
    let socket: WebSocket | undefined;
    let timer: number | undefined;
    setSession(null);
    setMessages([]);
    setConnectFailed(false);
    type History = { session: SupportSessionData; messages: SupportMsgItem[] };
    async function start() {
      const res = await client.request<History>("/api/v1/site/support/session", {
        visitorId, clientSurface: surface, machineId: resolveClientMachineId(),
        displayName: senderName,
      });
      if (!active) return;
      if (!res.session?.id) throw new Error("未能建立客服会话");
      if (supportToken && !res.session.userId) throw new Error("云端登录已失效，请重新登录");
      const sessionId = res.session.id;
      const query = "?sessionId=" + encodeURIComponent(sessionId);
      setSession(res.session);
      setMessages(res.messages || []);
      const markRead = () => void client.request("/api/v1/site/support/read", { sessionId, visitorId }).catch(() => {});
      markRead();
      function merge(items: SupportMsgItem[]) {
        if (!active || !items.length) return;
        setMessages(prev => {
          const known = new Set(prev.map(m => m.id));
          const fresh = items.filter(m => !known.has(m.id));
          return fresh.length ? [...prev, ...fresh].sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt)) : prev;
        });
        if (items.some(m => m.senderRole === "admin")) markRead();
      }
      // 建连间隙和断线期间通过历史记录补收站长回复。
      function sync() {
        void client.request<History>("/api/v1/site/support/messages" + query)
          .then(data => merge(data.messages || [])).catch(() => {});
      }
      function reconnect() {
        if (!active) return;
        timer = window.setTimeout(() => { sync(); connect(); }, 5000);
      }
      function connect() {
        try {
          socket = new WebSocket(client.url("/ws/support" + query + "&role=user").replace(/^http/, "ws"));
          socket.onopen = sync;
          socket.onclose = reconnect;
          socket.onmessage = ev => {
            if (!active) return;
            try {
              const data = JSON.parse(ev.data);
              if (data.type === "support.message" && data.message) merge([data.message]);
              if (data.type === "support.presence") setAdminOnline(Boolean(data.adminOnline));
            } catch { /* ignore malformed frame */ }
          };
        } catch { reconnect(); }
      }
      connect();
    }
    void start().catch(() => { if (active) setConnectFailed(true); });
    return () => {
      active = false;
      window.clearTimeout(timer);
      socket?.close();
    };
  }, [client, visitorId, surface, senderName, supportToken, retry]);

  useEffect(() => {
    if (streamRef.current) {
      streamRef.current.scrollTop = streamRef.current.scrollHeight;
    }
  }, [messages, tab]);

  const sendMessage = useCallback(
    async (textOverride?: string, imageUrl = "") => {
      const content = (textOverride !== undefined ? textOverride : msgInput).trim();
      if ((!content && !imageUrl) || !session?.id || sending) return;
      setSending(true);
      try {
        const { message } = await client.request<{ message?: SupportMsgItem }>("/api/v1/site/support/messages", {
          sessionId: session.id, visitorId, senderName, content, imageUrl,
        });
        if (!message?.id) throw new Error("客服未确认收到消息，请重试");
        if (textOverride === undefined) setMsgInput(current => current.trim() === content ? "" : current);
        setMessages(prev => prev.some(m => m.id === message.id) ? prev : [...prev, message]);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setSending(false);
      }
    },
    [client, msgInput, session?.id, visitorId, senderName, sending]
  );

  const uploadChatImage = useCallback(
    async (files: File[]) => {
      const f = files[0];
      if (!f || !session?.id) return;
      setUploadingImg(true);
      try {
        const fd = new FormData();
        fd.append("file", f, f.name || "support.png");
        const res = await client.request<{ media?: { url: string } }>("/api/v1/site/support/upload", fd);
        if (!res?.media?.url) throw new Error("截图上传失败，请重试");
        await sendMessage("", res.media.url);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploadingImg(false);
      }
    },
    [client, sendMessage, session?.id]
  );

  const [pickImage, imageInput] = useFilePicker(uploadChatImage, {
    accept: ".png,.jpg,.jpeg,.webp,.gif",
  });

  const handleSubmitTicket = async () => {
    if (!tContact.trim() || !tContent.trim()) {
      toast.warning("请填写您的联系方式（微信/手机/邮箱）与详细留言内容");
      return;
    }
    setSubmittingTicket(true);
    try {
      await client.request("/api/v1/site/contact/tickets", {
        category: tCategory, authorName: tName.trim(), contactWay: tContact.trim(),
        subject: tSubject.trim(), content: tContent.trim(), clientSurface: surface,
      });
      setTSubject("");
      setTContent("");
      toast.success("留言已提交至站长后台，我们会尽快回复您！");
      await loadTickets().then(res => setMyTickets(res.tickets || [])).catch(() => {});
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmittingTicket(false);
    }
  };

  const resolveSupportMedia = (raw?: string) => {
    if (!raw) return "";
    try {
      const image = new URL(raw, contactBase + "/");
      return image.origin === new URL(contactBase).origin && image.pathname.startsWith("/api/v1/site/support/media/") ? image.href : "";
    } catch { return ""; }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      title="联系我们 & 站长实时在线沟通"
      icon={<Headset />}
      size="lg"
      footerBetween
      footer={
        <>
          <span className="hh-xs hh-subtle">
            {contactError ? "联系方式同步失败，正在重试" : contact?.workingHours || ""}
          </span>
          <Button onClick={onClose}>关闭窗口</Button>
        </>
      }
    >
      {imageInput}
      <div className="hh-col hh-gap-3">
        <div className="hh-between hh-row-wrap">
          <Segmented
            value={tab}
            onChange={(v) => setTab(v as "live" | "contact")}
            items={[
              { value: "live", label: "实时与站长沟通", icon: <MessageCircle size={14} /> },
              { value: "contact", label: "联系我们与合作留言", icon: <Mail size={14} /> },
            ]}
          />
          <Badge tone={adminOnline ? "success" : "neutral"} dot>
            {adminOnline ? "站长实时在线" : "全天接收留言"}
          </Badge>
        </div>

        {tab === "live" ? (
          <div className="hh-col hh-gap-3">
            {connectFailed && <Button onClick={() => setRetry(v => v + 1)}>客服连接失败，点击重试</Button>}
            {(contact?.quickQuestions || []).length > 0 && (
              <div className="hh-row-wrap hh-gap-2">
                <span className="hh-xs hh-subtle">快捷提问：</span>
                {(contact?.quickQuestions || []).slice(0, 4).map((q, idx) => (
                  <Button disabled={!session || sending} key={idx} size="sm" variant="soft" icon={<Sparkles size={12} />} onClick={() => void sendMessage(q)}>
                    {q}
                  </Button>
                ))}
              </div>
            )}

            <div
              ref={streamRef}
              style={{
                height: 320,
                overflowY: "auto",
                padding: 14,
                borderRadius: "var(--r-md)",
                background: "var(--surface-2)",
                border: "1px solid var(--border)",
                display: "flex",
                flexDirection: "column",
                gap: 10,
              }}
            >
              {messages.length === 0 ? (
                <EmptyState compact cat title="正在连接站长实时客服…" description="可直接发送问题或粘贴报错截图" />
              ) : (
                messages.map((m) => {
                  const isMe = m.senderRole !== "admin";
                  return (
                    <div
                      key={m.id}
                      style={{
                        alignSelf: isMe ? "flex-end" : "flex-start",
                        maxWidth: "82%",
                        display: "flex",
                        flexDirection: "column",
                        gap: 3,
                      }}
                    >
                      <span className="hh-xs hh-subtle" style={{ textAlign: isMe ? "right" : "left" }}>
                        {m.senderName} · {fmtDateTime(m.createdAt, true)}
                      </span>
                      <div
                        style={{
                          padding: "9px 12px",
                          borderRadius: 12,
                          background: isMe ? "var(--accent)" : "var(--surface)",
                          color: isMe ? "#fff" : "var(--text)",
                          border: isMe ? "none" : "1px solid var(--border)",
                          whiteSpace: "pre-wrap",
                          wordBreak: "break-word",
                          fontSize: 13,
                        }}
                      >
                        {m.content}
                        {m.imageUrl && (
                          <img
                            src={resolveSupportMedia(m.imageUrl)}
                            alt="聊天图片"
                            style={{
                              display: "block",
                              maxWidth: 220,
                              maxHeight: 170,
                              borderRadius: 8,
                              marginTop: m.content ? 6 : 0,
                            }}
                          />
                        )}
                      </div>
                    </div>
                  );
                })
              )}
            </div>

            <div className="hh-row hh-gap-2">
              <Button icon={<ImagePlus />} disabled={!session || sending} loading={uploadingImg} onClick={pickImage}>
                发截图
              </Button>
              <Input
                className="hh-grow"
                value={msgInput}
                onChange={(e) => setMsgInput(e.target.value)}
                placeholder="输入问题或直接 Ctrl+V 粘贴截图，按 Enter 实时发送给站长…"
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.shiftKey) {
                    e.preventDefault();
                    void sendMessage();
                  }
                }}
                onPaste={(e) => {
                  const items = e.clipboardData?.items;
                  if (!items) return;
                  for (let i = 0; i < items.length; i++) {
                    if (items[i].kind === "file" && items[i].type.startsWith("image/")) {
                      const f = items[i].getAsFile();
                      if (f) void uploadChatImage([f]);
                    }
                  }
                }}
              />
              <Button variant="primary" icon={<Send />} disabled={!session} loading={sending} onClick={() => void sendMessage()}>
                发送
              </Button>
            </div>
          </div>
        ) : (
          <div className="hh-col hh-gap-3">
            <FormGrid cols={2}>
              <Card variant="inset">
                <div className="hh-xs hh-subtle">官方客服微信号</div>
                <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
                  <strong>{contact?.supportWeChat || emptyContact}</strong>
                  <Button
                    disabled={!contact?.supportWeChat || contact.supportWeChat === "无"}
                    size="sm"
                    variant="ghost"
                    icon={<Copy />}
                    onClick={async () => {
                      const v = contact?.supportWeChat || emptyContact;
                      await copyText(v);
                      toast.success(`已复制客服微信号：${v}`);
                    }}
                  >
                    复制
                  </Button>
                </div>
                <div className="hh-xs hh-subtle" style={{ marginTop: 4 }}>
                  {contact?.supportWeChatNote}
                </div>
              </Card>

              <Card variant="inset">
                <div className="hh-xs hh-subtle">官方交流 QQ 群</div>
                <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
                  <strong>{contact?.officialQqGroup || emptyContact}</strong>
                  <Button
                    disabled={!contact?.officialQqGroup || contact.officialQqGroup === "无"}
                    size="sm"
                    variant="ghost"
                    icon={<Copy />}
                    onClick={async () => {
                      const v = contact?.officialQqGroup || emptyContact;
                      await copyText(v);
                      toast.success(`已复制官方 QQ 群：${v}`);
                    }}
                  >
                    复制
                  </Button>
                </div>
                <div className="hh-xs hh-subtle" style={{ marginTop: 4 }}>
                  {contact?.officialQqGroup && contact.officialQqGroup !== "无" ? "短剧漫剧剪辑与协作交流群" : ""}
                </div>
              </Card>

              <Card variant="inset">
                <div className="hh-xs hh-subtle">技术与售后邮箱</div>
                <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
                  <strong>{contact?.supportEmail || emptyContact}</strong>
                  <Button
                    disabled={!contact?.supportEmail || contact.supportEmail === "无"}
                    size="sm"
                    variant="ghost"
                    icon={<Copy />}
                    onClick={async () => {
                      const v = contact?.supportEmail || emptyContact;
                      await copyText(v);
                      toast.success(`已复制邮箱：${v}`);
                    }}
                  >
                    复制
                  </Button>
                </div>
              </Card>

              <Card variant="inset">
                <div className="hh-xs hh-subtle">商务与团队采购邮箱</div>
                <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
                  <strong>{contact?.businessEmail || emptyContact}</strong>
                  <Button
                    disabled={!contact?.businessEmail || contact.businessEmail === "无"}
                    size="sm"
                    variant="ghost"
                    icon={<Copy />}
                    onClick={async () => {
                      const v = contact?.businessEmail || emptyContact;
                      await copyText(v);
                      toast.success(`已复制商务邮箱：${v}`);
                    }}
                  >
                    复制
                  </Button>
                </div>
              </Card>
            </FormGrid>

            {contact?.wechatQrUrl && (
              <Card variant="inset">
                <div className="hh-row hh-gap-3">
                  <img
                    src={/^https?:\/\//i.test(contact.wechatQrUrl) ? contact.wechatQrUrl : contactBase + contact.wechatQrUrl}
                    alt="客服微信二维码"
                    style={{ width: 84, height: 84, borderRadius: 8, objectFit: "cover" }}
                  />
                  <div>
                    <strong>微信扫码添加官方客服</strong>
                    <div className="hh-small hh-muted">扫码直连花花站长，获取一对一技术支持与团队部署指导</div>
                  </div>
                </div>
              </Card>
            )}

            <Panel title="在线留言与商务合作咨询" subtitle="提交后站长后台实时收到提醒，回复结果将展示在下方">
              <div className="hh-col hh-gap-3">
                <FormGrid cols={2}>
                  <Field label="咨询类型">
                    <Select options={TICKET_CATEGORY_OPTIONS} value={tCategory} onChange={(e) => setTCategory(e.target.value)} />
                  </Field>
                  <Field label="您的称呼">
                    <Input value={tName} onChange={(e) => setTName(e.target.value)} placeholder="如：王导演 / 剪辑师阿杰" />
                  </Field>
                </FormGrid>
                <FormGrid cols={2}>
                  <Field label="联系方式（微信 / 手机 / 邮箱）" required>
                    <Input value={tContact} onChange={(e) => setTContact(e.target.value)} placeholder="方便站长第一时间联系您" />
                  </Field>
                  <Field label="留言主题">
                    <Input value={tSubject} onChange={(e) => setTSubject(e.target.value)} placeholder="简要概括您的需求" />
                  </Field>
                </FormGrid>
                <Field label="详细内容" required>
                  <Textarea rows={3} value={tContent} onChange={(e) => setTContent(e.target.value)} placeholder="请描述您的具体问题或合作需求…" />
                </Field>
                <div className="hh-row" style={{ justifyContent: "flex-end" }}>
                  <Button variant="primary" icon={<Send />} loading={submittingTicket} onClick={handleSubmitTicket}>
                    提交留言给站长
                  </Button>
                </div>
              </div>
            </Panel>

            {myTickets.length > 0 && (
              <Panel title={`我的留言记录与站长回复（${myTickets.length}）`}>
                <div className="hh-col hh-gap-2">
                  {myTickets.map((tk) => (
                    <Card key={tk.id} variant="inset">
                      <div className="hh-between hh-row-wrap">
                        <strong>{tk.subject}</strong>
                        <Badge tone={tk.status === "resolved" ? "success" : "warning"}>
                          {tk.status === "resolved" ? "已办结" : "跟进中"}
                        </Badge>
                      </div>
                      <div className="hh-small hh-muted" style={{ marginTop: 4, whiteSpace: "pre-wrap" }}>
                        {tk.content}
                      </div>
                      {tk.adminReply && (
                        <div
                          style={{
                            marginTop: 8,
                            padding: "8px 10px",
                            borderRadius: 8,
                            background: "var(--accent-soft)",
                            fontSize: 12.5,
                          }}
                        >
                          <strong>站长回复（{tk.repliedBy || "站长"}）：</strong> {tk.adminReply}
                        </div>
                      )}
                    </Card>
                  ))}
                </div>
              </Panel>
            )}
          </div>
        )}
      </div>
    </Dialog>
  );
}
