import { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ExternalLink,
  Globe,
  Headset,
  ImagePlus,
  Mail,
  MessageSquare,
  RefreshCw,
  Save,
  Send,
  Sparkles,
  Wrench,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { apiBase, authMediaUrl, buildWsUrl, useConn } from "@/core/conn";
import { fmtDateTime } from "@/core/format";
import {
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  Input,
  KeyValue,
  LoadingBlock,
  Panel,
  SearchInput,
  Segmented,
  Select,
  StatCard,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import s from "./admin.module.css";

export interface MaintenanceItem {
  id: string;
  category: string;
  severity: "urgent" | "warning" | "healthy" | string;
  title: string;
  detail: string;
  metricBadge?: string;
  targetTab: string;
  actionLabel: string;
}

export interface ActivityFeedItem {
  id: string;
  kind: string;
  tone: string;
  title: string;
  subtitle?: string;
  surface?: string;
  createdAt: string;
}

export interface WebmasterDashboardData {
  generatedAt: string;
  runtime: {
    mode: string;
    version: string;
    uptimeSeconds: number;
    goroutines: number;
    memoryAllocMb: number;
    dataDir: string;
  };
  kpis: {
    totalUsers: number;
    activeUsers: number;
    wechatBoundUsers: number;
    googleBoundUsers: number;
    todayLogins: number;
    totalOrders: number;
    paidOrders: number;
    totalRevenueYuan: number;
    todayRevenueYuan: number;
    totalGrantedBonusYuan: number;
    totalMachines: number;
    frozenMachines: number;
    totalLicenses: number;
    activatedLicenses: number;
    totalTools: number;
    freeForeverTools: number;
    trialTools: number;
    paidOnlyTools: number;
    latestReleaseVersion: string;
    totalDownloads: number;
    yingceTotalPlugins: number;
    openBugs: number;
    inProgressBugs: number;
    waitingSupportSessions: number;
    onlineSupportUsers: number;
    openContactTickets: number;
    urgentMaintenanceCount: number;
    warningMaintenanceCount: number;
  };
  website: {
    siteName: string;
    subtitle: string;
    announcement: string;
    regionTag: string;
    publicUrl: string;
    downloadWinUrl: string;
    downloadMacUrl: string;
    supportContact: string;
    supportWeChat: string;
    officialQqGroup: string;
    workingHours: string;
    allowFreeRegister: boolean;
    requireWeChatPhoneBind: boolean;
    requireLoginToDownload: boolean;
    paymentSandboxEnabled: boolean;
    configuredPayProviders: string[];
    totalPayProviders: number;
    wechatOAuthReady: boolean;
    googleOAuthReady: boolean;
    dbDriver: string;
    dbFallbackActive: boolean;
  };
  maintenanceItems: MaintenanceItem[];
  recentActivities: ActivityFeedItem[];
}

export function openStandaloneWebmasterConsole() {
  const conn = useConn.getState();
  const base = apiBase() || window.location.origin;
  const params = new URLSearchParams();
  if (conn.token) params.set("token", conn.token);
  if (conn.mode === "remote" && conn.remoteUrl) params.set("apiBase", conn.remoteUrl);
  const qs = params.toString();
  const url = `${base}/admin/${qs ? "?" + qs : ""}`;
  window.open(url, "_blank", "noopener,noreferrer");
}

function mapTargetTabToWorkspaceTab(target: string): string {
  switch (target) {
    case "announcements":
    case "bugs":
      return "notices";
    case "support":
      return "support";
    case "contact":
    case "website":
      return "contact";
    case "payments":
    case "entitlements":
      return "payment";
    case "users":
      return "users";
    default:
      return "overview";
  }
}

function fmtUptime(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}天 ${h}小时`;
  if (h > 0) return `${h}小时 ${m}分`;
  return `${m}分 ${s % 60}秒`;
}

/* ============================================================================
   1. Webmaster Real-Time Overview & Maintenance Radar Tab
   ============================================================================ */
export function WebmasterOverviewTab({
  dashboard,
  onNavigateTab,
  onRefresh,
}: {
  dashboard: WebmasterDashboardData | null;
  onNavigateTab: (tab: any) => void;
  onRefresh: () => void;
}) {
  const [maintFilter, setMaintFilter] = useState("all");
  const [editSiteOpen, setEditSiteOpen] = useState(false);
  const [siteName, setSiteName] = useState("");
  const [subtitle, setSubtitle] = useState("");
  const [regionTag, setRegionTag] = useState("");
  const [downloadWinUrl, setDownloadWinUrl] = useState("");
  const [allowFreeRegister, setAllowFreeRegister] = useState(true);
  const [requireWxBind, setRequireWxBind] = useState(true);
  const [savingSite, setSavingSite] = useState(false);

  useEffect(() => {
    if (!dashboard?.website) return;
    const w = dashboard.website;
    setSiteName(w.siteName || "");
    setSubtitle(w.subtitle || "");
    setRegionTag(w.regionTag || "");
    setDownloadWinUrl(w.downloadWinUrl || "");
    setAllowFreeRegister(Boolean(w.allowFreeRegister));
    setRequireWxBind(Boolean(w.requireWeChatPhoneBind));
  }, [dashboard]);

  if (!dashboard) {
    return (
      <Panel title="正在同步全站实时数据与运维巡检">
        <LoadingBlock rows={5} />
      </Panel>
    );
  }

  const k = dashboard.kpis;
  const w = dashboard.website;
  const r = dashboard.runtime;
  const maintList = (dashboard.maintenanceItems || []).filter((m) =>
    maintFilter === "all" ? true : m.severity === maintFilter
  );

  const handleSaveSiteInfo = async () => {
    setSavingSite(true);
    try {
      await api("/api/v1/portal/admin/site-config", {
        method: "PUT",
        body: {
          siteName: siteName.trim(),
          subtitle: subtitle.trim(),
          regionTag: regionTag.trim(),
          downloadWinUrl: downloadWinUrl.trim(),
          allowFreeRegister,
          requireWeChatPhoneBind: requireWxBind,
        },
      });
      toast.success("网站与门户信息已实时更新生效");
      setEditSiteOpen(false);
      onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingSite(false);
    }
  };

  return (
    <div className={s.stack}>
      <div className={s.statsRow}>
        <StatCard
          label="累计实付营收"
          value={`¥${Number(k.totalRevenueYuan || 0).toFixed(2)}`}
          hint={`今日 ¥${Number(k.todayRevenueYuan || 0).toFixed(2)} · 已付 ${k.paidOrders}/${k.totalOrders} 单`}
          icon={<Activity />}
          onClick={() => onNavigateTab("payment")}
        />
        <StatCard
          label="用户互动待办队列"
          value={(k.waitingSupportSessions || 0) + (k.openBugs || 0) + (k.openContactTickets || 0)}
          unit="项"
          hint={`待回客服 ${k.waitingSupportSessions} · 待修Bug ${k.openBugs} · 留言 ${k.openContactTickets}`}
          icon={<Headset />}
          onClick={() => onNavigateTab(k.waitingSupportSessions > 0 ? "support" : "notices")}
        />
        <StatCard
          label="安装包分发与工具"
          value={k.totalDownloads}
          unit="次下载"
          hint={`v${k.latestReleaseVersion} · 免费${k.freeForeverTools}/试用${k.trialTools}/专享${k.paidOnlyTools}`}
          icon={<Globe />}
          onClick={openStandaloneWebmasterConsole}
        />
        <StatCard
          label="进程健康与算力插件"
          value={`${r.memoryAllocMb} MB`}
          hint={`运行 ${fmtUptime(r.uptimeSeconds)} · 协程 ${r.goroutines} · 插件 ${k.yingceTotalPlugins}`}
          icon={<Wrench />}
          onClick={() => onNavigateTab("yingce")}
        />
      </div>

      <Panel
        title="智能运维巡检 · 哪些内容需要维护"
        subtitle="实时检测未回复客服、待修 Bug、收款沙盒开关、OAuth 配置、安装包 SHA-256 与风控告警"
        icon={<AlertTriangle />}
        actions={
          <Segmented
            value={maintFilter}
            onChange={setMaintFilter}
            items={[
              { value: "all", label: "全部" },
              { value: "urgent", label: `紧急 (${k.urgentMaintenanceCount || 0})` },
              { value: "warning", label: `建议 (${k.warningMaintenanceCount || 0})` },
              { value: "healthy", label: "健康" },
            ]}
          />
        }
      >
        {maintList.length === 0 ? (
          <EmptyState compact title="当前筛选下没有待维护项" description="各项服务运行状态良好" />
        ) : (
          <div className="hh-col hh-gap-2">
            {maintList.map((m) => {
              const tone = m.severity === "urgent" ? "danger" : m.severity === "warning" ? "warning" : "success";
              const label = m.severity === "urgent" ? "紧急待处理" : m.severity === "warning" ? "建议维护" : "运行健康";
              return (
                <Card key={m.id} variant="inset">
                  <div className="hh-between hh-row-wrap hh-gap-3">
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <div className="hh-row-wrap hh-gap-2" style={{ marginBottom: 4 }}>
                        <Badge tone={tone} dot>
                          {label}
                        </Badge>
                        <strong>{m.title}</strong>
                        {m.metricBadge && <Badge tone="neutral">{m.metricBadge}</Badge>}
                      </div>
                      <div className="hh-small hh-muted">{m.detail}</div>
                    </div>
                    <Button
                      size="sm"
                      variant={m.severity === "urgent" ? "primary" : "secondary"}
                      onClick={() => onNavigateTab(mapTargetTabToWorkspaceTab(m.targetTab))}
                    >
                      {m.actionLabel || "前往处理"}
                    </Button>
                  </div>
                </Card>
              );
            })}
          </div>
        )}
      </Panel>

      <FormGrid cols={2}>
        <Panel
          title="我的网站与品牌实时信息"
          icon={<Globe />}
          actions={
            <div className="hh-row hh-gap-2">
              <Button size="sm" onClick={() => setEditSiteOpen(true)}>
                修改网站信息
              </Button>
              <Button size="sm" variant="soft" icon={<ExternalLink />} onClick={openStandaloneWebmasterConsole}>
                打开全功能站长台
              </Button>
            </div>
          }
        >
          <KeyValue
            items={[
              ["站点名称", w.siteName || "-"],
              ["节点区域标签", w.regionTag || "-"],
              ["当前生效公告", w.announcement || "暂无"],
              ["开放自由注册", w.allowFreeRegister ? "已开启" : "已关闭"],
              [
                "已启用收款渠道",
                (w.configuredPayProviders || []).length > 0
                  ? w.configuredPayProviders.join("、")
                  : `未启用 (0/${w.totalPayProviders || 5})`,
              ],
              ["快捷登录就绪", `微信:${w.wechatOAuthReady ? "就绪" : "待配"} · Google:${w.googleOAuthReady ? "就绪" : "待配"}`],
              ["对外客服微信 / QQ群", `${w.supportWeChat || "-"} / ${w.officialQqGroup || "-"}`],
              ["存储引擎", `${w.dbDriver || "local_store"}${w.dbFallbackActive ? " (降级保护)" : ""}`],
            ]}
          />
        </Panel>

        <Panel title="全站实时动态流" subtitle="最近登录、订单、下载、在线咨询与反馈">
          {(dashboard.recentActivities || []).length === 0 ? (
            <EmptyState compact title="暂无近期全站动态" />
          ) : (
            <div className="hh-col hh-gap-2" style={{ maxHeight: 310, overflowY: "auto" }}>
              {dashboard.recentActivities.slice(0, 12).map((act) => (
                <Card key={act.id} variant="inset">
                  <div className="hh-between hh-row-wrap">
                    <span className="hh-strong hh-small">{act.title}</span>
                    <span className="hh-xs hh-subtle">{fmtDateTime(act.createdAt, true)}</span>
                  </div>
                  {act.subtitle && <div className="hh-xs hh-muted">{act.subtitle}</div>}
                </Card>
              ))}
            </div>
          )}
        </Panel>
      </FormGrid>

      <Dialog
        open={editSiteOpen}
        onClose={() => setEditSiteOpen(false)}
        title="修改网站与门户基础信息"
        icon={<Globe />}
        footer={
          <>
            <Button onClick={() => setEditSiteOpen(false)}>取消</Button>
            <Button variant="primary" icon={<Save />} loading={savingSite} onClick={handleSaveSiteInfo}>
              保存网站设置
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <FormGrid cols={2}>
            <Field label="网站名称" required>
              <Input value={siteName} onChange={(e) => setSiteName(e.target.value)} />
            </Field>
            <Field label="服务器节点标签">
              <Input value={regionTag} onChange={(e) => setRegionTag(e.target.value)} />
            </Field>
          </FormGrid>
          <Field label="网站副标题">
            <Input value={subtitle} onChange={(e) => setSubtitle(e.target.value)} />
          </Field>
          <Field label="Windows 安装包默认下载路径">
            <Input value={downloadWinUrl} onChange={(e) => setDownloadWinUrl(e.target.value)} />
          </Field>
          <Switch checked={allowFreeRegister} onChange={setAllowFreeRegister} label="允许新用户开放自由注册" />
          <Switch checked={requireWxBind} onChange={setRequireWxBind} label="微信首次扫码强制绑定手机号" />
        </div>
      </Dialog>
    </div>
  );
}

/* ============================================================================
   2. Webmaster Real-Time Live Support Console Tab (Desktop & Web Workspace)
   ============================================================================ */
interface SupportSessionItem {
  id: string;
  userId?: string;
  username?: string;
  displayName: string;
  membershipTier?: string;
  clientSurface: string;
  machineId?: string;
  lastIp?: string;
  status: string;
  unreadForAdmin: number;
  userOnline: boolean;
  lastMessagePreview: string;
  lastMessageAt: string;
}

interface SupportMessageItem {
  id: string;
  sessionId: string;
  senderRole: string;
  senderName: string;
  content: string;
  imageUrl?: string;
  createdAt: string;
}

export function WebmasterSupportTab({ onCountsChange }: { onCountsChange?: () => void }) {
  const [sessions, setSessions] = useState<SupportSessionItem[]>([]);
  const [canned, setCanned] = useState<string[]>([]);
  const [filter, setFilter] = useState("all");
  const [search, setSearch] = useState("");
  const [activeId, setActiveId] = useState("");
  const [activeSess, setActiveSess] = useState<SupportSessionItem | null>(null);
  const [messages, setMessages] = useState<SupportMessageItem[]>([]);
  const [replyText, setReplyText] = useState("");
  const [sending, setSending] = useState(false);
  const [uploading, setUploading] = useState(false);
  const streamRef = useRef<HTMLDivElement | null>(null);

  const loadSessions = useCallback(async () => {
    try {
      const res = await api<{ sessions?: SupportSessionItem[]; cannedReplies?: string[] }>(
        `/api/v1/webmaster/support/sessions?status=${encodeURIComponent(filter)}&q=${encodeURIComponent(search)}`
      );
      const list = res?.sessions || [];
      setSessions(list);
      if (res?.cannedReplies) setCanned(res.cannedReplies);
      if (!activeId && list.length > 0) {
        setActiveId(list[0].id);
      }
    } catch (e) {
      toast.error(errMsg(e));
    }
  }, [activeId, filter, search]);

  const loadMessages = useCallback(
    async (sid: string) => {
      if (!sid) return;
      try {
        const res = await api<{ session?: SupportSessionItem; messages?: SupportMessageItem[] }>(
          `/api/v1/webmaster/support/messages?sessionId=${encodeURIComponent(sid)}`
        );
        if (res?.session) {
          setActiveSess(res.session);
          setSessions((prev) => prev.map((x) => (x.id === res.session!.id ? res.session! : x)));
        }
        setMessages(res?.messages || []);
        onCountsChange?.();
      } catch (e) {
        toast.error(errMsg(e));
      }
    },
    [onCountsChange]
  );

  useEffect(() => {
    void loadSessions();
  }, [loadSessions]);

  useEffect(() => {
    if (activeId) void loadMessages(activeId);
  }, [activeId, loadMessages]);

  // Admin WebSocket for instant real-time incoming user messages
  useEffect(() => {
    const wsUrl = buildWsUrl("/ws/support?role=admin");
    let sock: WebSocket | null = null;
    try {
      sock = new WebSocket(wsUrl);
      sock.onmessage = (ev) => {
        try {
          const data = JSON.parse(ev.data);
          if (data?.type === "support.message" && data.session) {
            const sItem: SupportSessionItem = data.session;
            setSessions((prev) => {
              const exists = prev.some((x) => x.id === sItem.id);
              return exists ? prev.map((x) => (x.id === sItem.id ? sItem : x)) : [sItem, ...prev];
            });
            if (sItem.id === activeId && data.message) {
              const msg: SupportMessageItem = data.message;
              setMessages((prev) => (prev.some((m) => m.id === msg.id) ? prev : [...prev, msg]));
            }
            onCountsChange?.();
          }
        } catch {
          /* ignore */
        }
      };
    } catch {
      /* ignore */
    }
    return () => {
      try {
        sock?.close();
      } catch {
        /* ignore */
      }
    };
  }, [activeId, onCountsChange]);

  useEffect(() => {
    if (streamRef.current) {
      streamRef.current.scrollTop = streamRef.current.scrollHeight;
    }
  }, [messages]);

  const handleSendReply = async (imgUrl = "") => {
    if (!activeId) return;
    const text = replyText.trim();
    if (!text && !imgUrl) return;
    setSending(true);
    try {
      const res = await api<{ session?: SupportSessionItem; message?: SupportMessageItem }>(
        "/api/v1/webmaster/support/reply",
        {
          method: "POST",
          body: { sessionId: activeId, content: text, imageUrl: imgUrl },
        }
      );
      setReplyText("");
      if (res?.message) {
        const m = res.message;
        setMessages((prev) => (prev.some((x) => x.id === m.id) ? prev : [...prev, m]));
      }
      if (res?.session) {
        setActiveSess(res.session);
        setSessions((prev) => prev.map((x) => (x.id === res.session!.id ? res.session! : x)));
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSending(false);
    }
  };

  const [pickImg, imgInput] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f || !activeId) return;
      setUploading(true);
      try {
        const fd = new FormData();
        fd.append("file", f, f.name || "reply.png");
        const up = await api<{ media?: { url: string } }>("/api/v1/webmaster/support/upload", {
          method: "POST",
          body: fd,
        });
        if (up?.media?.url) await handleSendReply(up.media.url);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    { accept: ".png,.jpg,.jpeg,.webp,.gif" }
  );

  const toggleResolved = async () => {
    if (!activeSess) return;
    const next = activeSess.status === "resolved" ? "open" : "resolved";
    try {
      const res = await api<{ session?: SupportSessionItem }>("/api/v1/webmaster/support/status", {
        method: "POST",
        body: { sessionId: activeSess.id, status: next },
      });
      if (res?.session) {
        setActiveSess(res.session);
        setSessions((prev) => prev.map((x) => (x.id === res.session!.id ? res.session! : x)));
        onCountsChange?.();
      }
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  return (
    <Panel
      title="实时与用户沟通工作台（WebSocket 双向秒级同步）"
      subtitle="同时接收并回复来自网页官网访客与桌面客户端用户的在线消息与截图"
      icon={<MessageSquare />}
      actions={
        <Button size="sm" icon={<RefreshCw />} onClick={() => void loadSessions()}>
          刷新会话
        </Button>
      }
    >
      {imgInput}
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "270px minmax(0, 1fr)",
          gap: 14,
          minHeight: 460,
        }}
      >
        {/* 左侧会话列表 */}
        <div
          style={{
            border: "1px solid var(--border)",
            borderRadius: "var(--r-md)",
            padding: 10,
            display: "flex",
            flexDirection: "column",
            gap: 8,
            background: "var(--surface-2)",
          }}
        >
          <SearchInput size="sm" value={search} onChange={setSearch} placeholder="搜索用户 / 内容 / 机器码…" />
          <Segmented
            value={filter}
            onChange={setFilter}
            items={[
              { value: "all", label: "全部" },
              { value: "unread", label: "待回" },
              { value: "resolved", label: "已结" },
            ]}
          />
          <div style={{ flex: 1, overflowY: "auto", display: "flex", flexDirection: "column", gap: 6 }}>
            {sessions.length === 0 ? (
              <EmptyState compact title="暂无用户咨询会话" />
            ) : (
              sessions.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setActiveId(item.id)}
                  style={{
                    textAlign: "left",
                    padding: "9px 10px",
                    borderRadius: 10,
                    cursor: "pointer",
                    background: item.id === activeId ? "var(--accent-soft)" : "var(--surface)",
                    border:
                      item.id === activeId
                        ? "1px solid var(--accent)"
                        : "1px solid var(--border)",
                    color: "var(--text)",
                  }}
                >
                  <div className="hh-between">
                    <span className="hh-strong hh-small">
                      {item.userOnline ? "🟢 " : ""}
                      {item.displayName}
                    </span>
                    {item.unreadForAdmin > 0 ? (
                      <Badge tone="danger">{item.unreadForAdmin}</Badge>
                    ) : (
                      <Badge tone="neutral">{item.status === "resolved" ? "已结" : "沟通"}</Badge>
                    )}
                  </div>
                  <div className="hh-xs hh-muted hh-ellipsis" style={{ marginTop: 3 }}>
                    {item.lastMessagePreview}
                  </div>
                </button>
              ))
            )}
          </div>
        </div>

        {/* 右侧实时消息流 */}
        <div
          style={{
            border: "1px solid var(--border)",
            borderRadius: "var(--r-md)",
            display: "flex",
            flexDirection: "column",
            overflow: "hidden",
            background: "var(--surface-2)",
          }}
        >
          {!activeSess ? (
            <div style={{ margin: "auto" }}>
              <EmptyState compact cat title="选择左侧一位用户开始实时回复" />
            </div>
          ) : (
            <>
              <div
                className="hh-between hh-row-wrap"
                style={{ padding: "10px 14px", borderBottom: "1px solid var(--border)", background: "var(--surface)" }}
              >
                <div>
                  <strong>{activeSess.displayName}</strong>
                  <span className="hh-xs hh-subtle" style={{ marginLeft: 8 }}>
                    来源：{activeSess.clientSurface === "desktop_app" ? "桌面端" : "网页端"} · 等级：
                    {activeSess.membershipTier || "免费版"}
                    {activeSess.machineId ? ` · 机器码：${activeSess.machineId}` : ""}
                  </span>
                </div>
                <Button size="sm" variant="ghost" icon={<CheckCircle2 />} onClick={toggleResolved}>
                  {activeSess.status === "resolved" ? "重新开启" : "标记已完结"}
                </Button>
              </div>

              <div
                ref={streamRef}
                style={{
                  flex: 1,
                  maxHeight: 310,
                  overflowY: "auto",
                  padding: 14,
                  display: "flex",
                  flexDirection: "column",
                  gap: 10,
                }}
              >
                {messages.map((m) => {
                  const isAdminMsg = m.senderRole === "admin";
                  return (
                    <div
                      key={m.id}
                      style={{
                        alignSelf: isAdminMsg ? "flex-end" : "flex-start",
                        maxWidth: "80%",
                      }}
                    >
                      <div className="hh-xs hh-subtle" style={{ textAlign: isAdminMsg ? "right" : "left" }}>
                        {m.senderName} · {fmtDateTime(m.createdAt, true)}
                      </div>
                      <div
                        style={{
                          marginTop: 2,
                          padding: "8px 12px",
                          borderRadius: 11,
                          background: isAdminMsg ? "var(--accent)" : "var(--surface)",
                          color: isAdminMsg ? "#fff" : "var(--text)",
                          border: isAdminMsg ? "none" : "1px solid var(--border)",
                          whiteSpace: "pre-wrap",
                          fontSize: 13,
                        }}
                      >
                        {m.content}
                        {m.imageUrl && (
                          <img
                            src={authMediaUrl(m.imageUrl)}
                            alt="附件图片"
                            style={{ display: "block", maxWidth: 210, borderRadius: 8, marginTop: 6 }}
                          />
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>

              {canned.length > 0 && (
                <div
                  className="hh-row-wrap hh-gap-1"
                  style={{ padding: "6px 12px", borderTop: "1px solid var(--border)", background: "var(--surface)" }}
                >
                  {canned.slice(0, 4).map((txt, i) => (
                    <Button key={i} size="sm" variant="ghost" icon={<Sparkles size={11} />} onClick={() => setReplyText(txt)}>
                      {txt.length > 16 ? txt.slice(0, 16) + "…" : txt}
                    </Button>
                  ))}
                </div>
              )}

              <div
                className="hh-row hh-gap-2"
                style={{ padding: "10px 12px", borderTop: "1px solid var(--border)", background: "var(--surface)" }}
              >
                <Button size="sm" icon={<ImagePlus />} loading={uploading} onClick={pickImg}>
                  发图
                </Button>
                <Input
                  className="hh-grow"
                  size="sm"
                  value={replyText}
                  onChange={(e) => setReplyText(e.target.value)}
                  placeholder="输入回复内容，回车实时发送给用户…"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      void handleSendReply();
                    }
                  }}
                />
                <Button size="sm" variant="primary" icon={<Send />} loading={sending} onClick={() => void handleSendReply()}>
                  发送回复
                </Button>
              </div>
            </>
          )}
        </div>
      </div>
    </Panel>
  );
}

/* ============================================================================
   3. Webmaster Contact Us Profile & Inquiry Tickets Tab
   ============================================================================ */
interface ContactProfileAdmin {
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
  cannedReplies: string[];
}

interface AdminContactTicket {
  id: string;
  authorName: string;
  category: string;
  contactWay: string;
  subject: string;
  content: string;
  status: string;
  adminReply?: string;
  createdAt: string;
}

export function WebmasterContactTab({ onSaved }: { onSaved?: () => void }) {
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [cfg, setCfg] = useState<ContactProfileAdmin>({
    brandTitle: "",
    welcomeText: "",
    supportWeChat: "",
    supportWeChatNote: "",
    wechatQrUrl: "",
    officialQqGroup: "",
    supportEmail: "",
    businessEmail: "",
    hotline: "",
    workingHours: "",
    autoWelcomeMessage: "",
    quickQuestions: [],
    cannedReplies: [],
  });
  const [quickQuestionsTxt, setQuickQuestionsTxt] = useState("");
  const [cannedTxt, setCannedTxt] = useState("");
  const [tickets, setTickets] = useState<AdminContactTicket[]>([]);
  const [drafts, setDrafts] = useState<Record<string, { status: string; reply: string }>>({});

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [cfgRes, tktRes] = await Promise.all([
        api<{ config?: ContactProfileAdmin }>("/api/v1/webmaster/contact/config"),
        api<{ tickets?: AdminContactTicket[] }>("/api/v1/webmaster/contact/tickets"),
      ]);
      if (cfgRes?.config) {
        setCfg(cfgRes.config);
        setQuickQuestionsTxt((cfgRes.config.quickQuestions || []).join("\n"));
        setCannedTxt((cfgRes.config.cannedReplies || []).join("\n"));
      }
      const list = tktRes?.tickets || [];
      setTickets(list);
      const nextDrafts: Record<string, { status: string; reply: string }> = {};
      for (const t of list) {
        nextDrafts[t.id] = { status: t.status === "in_progress" ? "in_progress" : "resolved", reply: t.adminReply || "" };
      }
      setDrafts(nextDrafts);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleSaveCfg = async () => {
    setSaving(true);
    try {
      await api("/api/v1/webmaster/contact/config", {
        method: "PUT",
        body: {
          ...cfg,
          quickQuestions: quickQuestionsTxt
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
          cannedReplies: cannedTxt
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
        },
      });
      toast.success("联系我们名片与在线客服话术已全端同步生效");
      onSaved?.();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleReplyTicket = async (id: string) => {
    const d = drafts[id];
    if (!d?.reply.trim()) {
      toast.warning("请填写跟进回复内容");
      return;
    }
    try {
      await api("/api/v1/webmaster/contact/tickets", {
        method: "POST",
        body: { ticketId: id, status: d.status, reply: d.reply.trim() },
      });
      toast.success("留言工单回复已保存");
      await loadAll();
      onSaved?.();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  if (loading) {
    return (
      <Panel title="加载联系我们配置与留言工单">
        <LoadingBlock rows={5} />
      </Panel>
    );
  }

  return (
    <div className={s.stack}>
      <Panel
        title="「联系我们」对外名片与实时客服话术配置"
        subtitle="修改后自动同步到官网联系我们专区、悬浮在线客服及桌面客户端联系弹窗"
        icon={<Mail />}
        actions={
          <Button variant="primary" icon={<Save />} loading={saving} onClick={handleSaveCfg}>
            保存并全端同步
          </Button>
        }
      >
        <div className="hh-col hh-gap-3">
          <FormGrid cols={2}>
            <Field label="联系中心标题">
              <Input value={cfg.brandTitle} onChange={(e) => setCfg({ ...cfg, brandTitle: e.target.value })} />
            </Field>
            <Field label="在线服务时间">
              <Input value={cfg.workingHours} onChange={(e) => setCfg({ ...cfg, workingHours: e.target.value })} />
            </Field>
          </FormGrid>
          <FormGrid cols={2}>
            <Field label="官方客服微信号">
              <Input value={cfg.supportWeChat} onChange={(e) => setCfg({ ...cfg, supportWeChat: e.target.value })} />
            </Field>
            <Field label="官方交流 QQ 群">
              <Input value={cfg.officialQqGroup} onChange={(e) => setCfg({ ...cfg, officialQqGroup: e.target.value })} />
            </Field>
          </FormGrid>
          <FormGrid cols={2}>
            <Field label="技术支持邮箱">
              <Input value={cfg.supportEmail} onChange={(e) => setCfg({ ...cfg, supportEmail: e.target.value })} />
            </Field>
            <Field label="商务合作邮箱">
              <Input value={cfg.businessEmail} onChange={(e) => setCfg({ ...cfg, businessEmail: e.target.value })} />
            </Field>
          </FormGrid>
          <FormGrid cols={2}>
            <Field label="添加微信备注提示">
              <Input value={cfg.supportWeChatNote} onChange={(e) => setCfg({ ...cfg, supportWeChatNote: e.target.value })} />
            </Field>
            <Field label="客服微信二维码图片地址（可选）">
              <Input value={cfg.wechatQrUrl} onChange={(e) => setCfg({ ...cfg, wechatQrUrl: e.target.value })} placeholder="https://... 或 /website/assets/..." />
            </Field>
          </FormGrid>
          <Field label="实时在线沟通 · 自动欢迎语">
            <Textarea rows={2} value={cfg.autoWelcomeMessage} onChange={(e) => setCfg({ ...cfg, autoWelcomeMessage: e.target.value })} />
          </Field>
          <FormGrid cols={2}>
            <Field label="用户快捷提问词条（每行一条）">
              <Textarea rows={3} value={quickQuestionsTxt} onChange={(e) => setQuickQuestionsTxt(e.target.value)} />
            </Field>
            <Field label="站长快捷回复话术（每行一条）">
              <Textarea rows={3} value={cannedTxt} onChange={(e) => setCannedTxt(e.target.value)} />
            </Field>
          </FormGrid>
        </div>
      </Panel>

      <Panel title={`用户留言与商务合作工单（${tickets.length}）`}>
        {tickets.length === 0 ? (
          <EmptyState compact title="暂无用户留言工单" />
        ) : (
          <div className="hh-col hh-gap-3">
            {tickets.map((t) => {
              const d = drafts[t.id] || { status: "resolved", reply: t.adminReply || "" };
              return (
                <div key={t.id} className={s.bugCard}>
                  <div className="hh-between hh-row-wrap">
                    <div className="hh-row-wrap">
                      <Badge tone={t.status === "resolved" ? "success" : "warning"}>
                        {t.status === "resolved" ? "已办结" : "待跟进"}
                      </Badge>
                      <strong>{t.subject}</strong>
                    </div>
                    <span className="hh-xs hh-subtle">
                      {t.authorName} · 联系方式：{t.contactWay} · {fmtDateTime(t.createdAt)}
                    </span>
                  </div>
                  <div className={s.bugSteps}>{t.content}</div>
                  <div className={s.adminReplyBar}>
                    <Select
                      size="sm"
                      options={[
                        { value: "in_progress", label: "跟进中" },
                        { value: "resolved", label: "已办结" },
                      ]}
                      value={d.status}
                      onChange={(e) => setDrafts({ ...drafts, [t.id]: { ...d, status: e.target.value } })}
                    />
                    <Input
                      size="sm"
                      value={d.reply}
                      placeholder="填写处理结果或商务对接回复…"
                      onChange={(e) => setDrafts({ ...drafts, [t.id]: { ...d, reply: e.target.value } })}
                    />
                    <Button size="sm" variant="primary" icon={<Send />} onClick={() => void handleReplyTicket(t.id)}>
                      保存回复
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Panel>
    </div>
  );
}
