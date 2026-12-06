import { useCallback, useEffect, useMemo, useState } from "react";
import { Bug, ExternalLink, Eye, Megaphone, Plus, RefreshCw, Send, Sparkles, Trash2 } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { refreshSystemNotices, useNoticeStore, type SystemAnnouncement } from "@/features/system/notices";
import {
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Panel,
  Segmented,
  Select,
  Switch,
  Textarea,
  toast,
} from "@/ui";
import type { BugReportItem } from "./types";
import s from "./admin.module.css";

interface WebmasterAnnouncementItem {
  id: string;
  version: number;
  title: string;
  marqueeText: string;
  content: string;
  category: string;
  level: string;
  popupOnBoot: boolean;
  showOnWebsite: boolean;
  pinned: boolean;
  published: boolean;
  actionLabel?: string;
  actionUrl?: string;
  author?: string;
  updatedAt?: string;
}

const BUG_STATUS_OPTIONS = [
  { value: "", label: "全部" },
  { value: "open", label: "待处理" },
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
];

const REPLY_STATUS_OPTIONS = [
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
  { value: "closed", label: "已归档" },
];

const ANN_CATEGORY_OPTIONS = [
  { value: "version", label: "版本发布" },
  { value: "notice", label: "日常通知" },
  { value: "promo", label: "福利活动" },
  { value: "maintenance", label: "维护预警" },
];

const ANN_LEVEL_OPTIONS = [
  { value: "important", label: "重要高亮" },
  { value: "urgent", label: "紧急强提醒" },
  { value: "info", label: "普通通知" },
];

const ANN_TEMPLATES: Record<
  string,
  {
    label: string;
    title: string;
    category: string;
    level: string;
    marquee: string;
    content: string;
    actionLabel: string;
    actionUrl: string;
    showWebsite: boolean;
    popup: boolean;
  }
> = {
  version: {
    label: "版本更新模板",
    title: "花花工具箱新版发布 · 剪辑与协同体验升级",
    category: "version",
    level: "important",
    marquee: "新版已上线！支持软件内 SHA-256 校验一键升级，网页与客户端权益实时同步。",
    content:
      "亲爱的创作者们：\n花花工具箱已完成新一轮能力升级：\n1. 新增站长实时在线沟通客服与联系我们工单回执；\n2. 优化 831 批量剧本下载与剪映草稿分集稳定性；\n3. 点击右上角菜单「检查更新」即可无损升级（保留全部本地草稿与账本）。",
    actionLabel: "查看更新日志",
    actionUrl: "#changelog",
    showWebsite: true,
    popup: true,
  },
  maintenance: {
    label: "维护通知模板",
    title: "云端节点例行升级维护预告",
    category: "maintenance",
    level: "urgent",
    marquee: "今晚 02:00 - 02:30 进行云端平滑升级，桌面本机离线微内核创作不受影响。",
    content:
      "各位创作者请注意：\n我们将于今日凌晨 02:00 - 02:30 进行云服务器性能优化与安全加固。\n• 维护期间云端收银台可能出现短暂闪断；\n• Windows 客户端「本机离线微内核」与离线会员租约 100% 正常可用。",
    actionLabel: "",
    actionUrl: "",
    showWebsite: true,
    popup: true,
  },
  promo: {
    label: "充值福利模板",
    title: "限时充值加赠福利 · 充积分立享额外赠金",
    category: "promo",
    level: "important",
    marquee: "限时活动开启：开通会员或购买积分加油包，自动加赠额外永久积分与账户赠金！",
    content:
      "花花创作季福利开启：\n1. 活动期间充值指定套餐，立享额外赠送积分与赠金余额；\n2. 网页官网与 Windows 客户端共用同一份实时账单；\n3. 团队批量采购可通过「联系我们」直连站长获取专属方案。",
    actionLabel: "前往会员与加赠",
    actionUrl: "#pricing",
    showWebsite: true,
    popup: false,
  },
};

export function NoticesAndBugsTab({ onRefreshDashboard }: { onRefreshDashboard?: () => void }) {
  const openSheet = useUi((st) => st.openSheet);
  const setAnnouncementStore = useNoticeStore((st) => st.setAnnouncement);

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  // 全端公告撰写状态
  const [history, setHistory] = useState<WebmasterAnnouncementItem[]>([]);
  const [editId, setEditId] = useState("");
  const [annTitle, setAnnTitle] = useState("");
  const [annCategory, setAnnCategory] = useState("version");
  const [annLevel, setAnnLevel] = useState("important");
  const [annMarquee, setAnnMarquee] = useState("");
  const [annContent, setAnnContent] = useState("");
  const [annActionLabel, setAnnActionLabel] = useState("");
  const [annActionUrl, setAnnActionUrl] = useState("");
  const [annShowWebsite, setAnnShowWebsite] = useState(true);
  const [annPopup, setAnnPopup] = useState(true);
  const [annPinned, setAnnPinned] = useState(false);
  const [publishing, setPublishing] = useState(false);

  // Bug 回执列表
  const [reports, setReports] = useState<BugReportItem[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [draftReplies, setDraftReplies] = useState<Record<string, { status: string; reply: string }>>({});
  const [replyingId, setReplyingId] = useState("");
  const [previewImg, setPreviewImg] = useState<string | null>(null);

  const loadItemIntoEditor = (a: WebmasterAnnouncementItem) => {
    setEditId(a.id || "");
    setAnnTitle(a.title || "");
    setAnnCategory(a.category || "version");
    setAnnLevel(a.level || "important");
    setAnnMarquee(a.marqueeText || "");
    setAnnContent(a.content || "");
    setAnnActionLabel(a.actionLabel || "");
    setAnnActionUrl(a.actionUrl || "");
    setAnnShowWebsite(a.showOnWebsite !== false);
    setAnnPopup(Boolean(a.popupOnBoot));
    setAnnPinned(Boolean(a.pinned));
  };

  const resetBlankEditor = () => {
    setEditId("");
    setAnnTitle("");
    setAnnCategory("version");
    setAnnLevel("important");
    setAnnMarquee("");
    setAnnContent("");
    setAnnActionLabel("");
    setAnnActionUrl("");
    setAnnShowWebsite(true);
    setAnnPopup(true);
    setAnnPinned(false);
  };

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [annRes, bugRes] = await Promise.all([
        api.get<{ announcements?: WebmasterAnnouncementItem[] }>("/api/v1/webmaster/announcements"),
        api.get<{ reports?: BugReportItem[] }>("/api/v1/webmaster/bugs"),
      ]);
      const annList = annRes?.announcements || [];
      setHistory(annList);
      if (annList.length > 0 && !annTitle) {
        loadItemIntoEditor(annList[0]);
      }
      const list = bugRes?.reports || [];
      setReports(list);
      setDraftReplies((prev) => {
        const next = { ...prev };
        for (const r of list) {
          if (!next[r.id]) {
            next[r.id] = {
              status: r.status === "fixed" ? "fixed" : "in_progress",
              reply: r.adminReply || "",
            };
          }
        }
        return next;
      });
    } catch (e) {
      setError(e instanceof Error ? e : new Error(errMsg(e)));
    } finally {
      setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const handlePublishAnnouncement = async () => {
    if (!annTitle.trim() && !annContent.trim()) {
      toast.warning("请填写公告标题或正文内容");
      return;
    }
    setPublishing(true);
    try {
      const res = await api.post<{
        announcement?: WebmasterAnnouncementItem;
        announcements?: WebmasterAnnouncementItem[];
      }>("/api/v1/webmaster/announcements", {
        id: editId,
        title: annTitle.trim(),
        marqueeText: annMarquee.trim(),
        content: annContent.trim(),
        category: annCategory,
        level: annLevel,
        showOnWebsite: annShowWebsite,
        popupOnBoot: annPopup,
        pinned: annPinned,
        published: true,
        actionLabel: annActionLabel.trim(),
        actionUrl: annActionUrl.trim(),
      });
      if (res?.announcements) setHistory(res.announcements);
      if (res?.announcement) {
        loadItemIntoEditor(res.announcement);
        const sysAnn: SystemAnnouncement = {
          version: res.announcement.version,
          title: res.announcement.title,
          content: res.announcement.content,
          marqueeText: res.announcement.marqueeText,
          popupOnBoot: res.announcement.popupOnBoot,
          popupEnabled: res.announcement.popupOnBoot,
          updatedBy: res.announcement.author,
          updatedAt: res.announcement.updatedAt,
        };
        setAnnouncementStore(sysAnn, false);
      }
      await refreshSystemNotices(false);
      onRefreshDashboard?.();
      toast.success("全端公告已发布！官网顶部横幅与桌面客户端通知已同步生效");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPublishing(false);
    }
  };

  const handleDeleteAnn = async (id: string) => {
    try {
      const res = await api<{ announcements?: WebmasterAnnouncementItem[] }>(
        `/api/v1/webmaster/announcements?id=${encodeURIComponent(id)}`,
        { method: "DELETE" }
      );
      setHistory(res?.announcements || []);
      if (editId === id) resetBlankEditor();
      onRefreshDashboard?.();
      toast.success("该条历史公告已移除");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSendBugReply = async (reportId: string) => {
    const draft = draftReplies[reportId] || { status: "in_progress", reply: "" };
    if (!draft.reply.trim()) {
      toast.warning("请填写修复回执内容");
      return;
    }
    setReplyingId(reportId);
    try {
      await api.post("/api/v1/webmaster/bugs", {
        reportId,
        status: draft.status,
        reply: draft.reply.trim(),
      });
      toast.success("已发送管理员修复回执，提交人双端将立即收到通知");
      await Promise.all([refreshSystemNotices(false), loadData()]);
      onRefreshDashboard?.();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setReplyingId("");
    }
  };

  const filteredReports = useMemo(() => {
    if (!statusFilter) return reports;
    return reports.filter((r) => r.status === statusFilter || r.statusLabel === statusFilter);
  }, [reports, statusFilter]);

  if (loading) {
    return (
      <Panel title="全端公告撰写与 Bug 回执管理">
        <LoadingBlock rows={5} />
      </Panel>
    );
  }
  if (error) {
    return <ErrorState error={error} onRetry={loadData} />;
  }

  return (
    <div className={s.stack}>
      <Panel
        title="全端公告撰写与发布工作台"
        subtitle="在此书写公告后，一键同步至「官网顶部公告横幅」、「客户端启动弹窗」与「工作台通知中心」"
        icon={<Megaphone />}
        actions={
          <div className="hh-row hh-gap-2">
            <Button size="sm" icon={<Plus />} onClick={resetBlankEditor}>
              新建空白公告
            </Button>
            <Button size="sm" icon={<Eye />} onClick={() => openSheet("announcement")}>
              预览客户端弹窗
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          <div className="hh-row-wrap hh-gap-2">
            <span className="hh-xs hh-subtle">一键套用模板：</span>
            {Object.entries(ANN_TEMPLATES).map(([k, tpl]) => (
              <Button
                key={k}
                size="sm"
                variant="soft"
                icon={<Sparkles size={12} />}
                onClick={() => {
                  setEditId("");
                  setAnnTitle(tpl.title);
                  setAnnCategory(tpl.category);
                  setAnnLevel(tpl.level);
                  setAnnMarquee(tpl.marquee);
                  setAnnContent(tpl.content);
                  setAnnActionLabel(tpl.actionLabel);
                  setAnnActionUrl(tpl.actionUrl);
                  setAnnShowWebsite(tpl.showWebsite);
                  setAnnPopup(tpl.popup);
                }}
              >
                {tpl.label}
              </Button>
            ))}
          </div>

          <FormGrid cols={2}>
            <Field label="公告标题" required>
              <Input
                value={annTitle}
                onChange={(e) => setAnnTitle(e.target.value)}
                placeholder="例如：花花工具箱版本更新公告"
              />
            </Field>
            <FormGrid cols={2}>
              <Field label="公告分类">
                <Select options={ANN_CATEGORY_OPTIONS} value={annCategory} onChange={(e) => setAnnCategory(e.target.value)} />
              </Field>
              <Field label="展示级别">
                <Select options={ANN_LEVEL_OPTIONS} value={annLevel} onChange={(e) => setAnnLevel(e.target.value)} />
              </Field>
            </FormGrid>
          </FormGrid>

          <Field label="官网横幅 & 顶栏跑马灯摘要文案">
            <Input
              value={annMarquee}
              onChange={(e) => setAnnMarquee(e.target.value)}
              placeholder="简短一句话重点（留空自动提取正文前 90 字）"
            />
          </Field>

          <Field label="公告正文内容" required>
            <Textarea
              rows={5}
              value={annContent}
              onChange={(e) => setAnnContent(e.target.value)}
              placeholder="填写面向全员的详细公告说明，支持多行分段…"
            />
          </Field>

          <FormGrid cols={2}>
            <Field label="引导按钮文案（可选）">
              <Input value={annActionLabel} onChange={(e) => setAnnActionLabel(e.target.value)} placeholder="如：查看更新详情" />
            </Field>
            <Field label="引导按钮跳转链接（可选）">
              <Input value={annActionUrl} onChange={(e) => setAnnActionUrl(e.target.value)} placeholder="如：#changelog 或 /website/#pricing" />
            </Field>
          </FormGrid>

          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-row-wrap hh-gap-4">
              <Switch checked={annShowWebsite} onChange={setAnnShowWebsite} label="同步展示到官网顶部横幅" />
              <Switch checked={annPopup} onChange={setAnnPopup} label="客户端下次打开主动弹窗" />
              <Switch checked={annPinned} onChange={setAnnPinned} label="置顶此公告" />
            </div>
            <Button variant="primary" icon={<Send />} loading={publishing} onClick={handlePublishAnnouncement}>
              {editId ? "更新并重发全端公告" : "立即发布全端公告"}
            </Button>
          </div>

          {history.length > 0 && (
            <div style={{ borderTop: "1px solid var(--border)", paddingTop: 12 }}>
              <div className="hh-xs hh-subtle" style={{ marginBottom: 8 }}>
                历史已发公告版本（点击「载入编辑」可修改重发）：
              </div>
              <div className="hh-col hh-gap-2">
                {history.slice(0, 6).map((h) => (
                  <Card key={h.id} variant="inset">
                    <div className="hh-between hh-row-wrap">
                      <div className="hh-row-wrap hh-gap-2">
                        <Badge tone="accent">v{h.version}</Badge>
                        {h.showOnWebsite && <Badge tone="success">官网横幅</Badge>}
                        {h.popupOnBoot && <Badge tone="info">启动弹窗</Badge>}
                        <strong>{h.title}</strong>
                      </div>
                      <div className="hh-row hh-gap-2">
                        <span className="hh-xs hh-subtle">{fmtDateTime(h.updatedAt)}</span>
                        <Button size="sm" variant="ghost" onClick={() => loadItemIntoEditor(h)}>
                          载入编辑
                        </Button>
                        <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={() => void handleDeleteAnn(h.id)}>
                          删除
                        </Button>
                      </div>
                    </div>
                  </Card>
                ))}
              </div>
            </div>
          )}
        </div>
      </Panel>

      <Panel
        title={`全端 Bug 反馈与回执处理（${filteredReports.length}）`}
        subtitle="汇聚网页官网与桌面客户端提交的问题单与现场截图"
        icon={<Bug />}
        actions={
          <div className="hh-row-wrap">
            <Segmented value={statusFilter} onChange={setStatusFilter} items={BUG_STATUS_OPTIONS} />
            <Button size="sm" icon={<RefreshCw />} onClick={loadData}>
              刷新
            </Button>
            <Button size="sm" icon={<ExternalLink />} onClick={() => navigate("bug-feedback")}>
              打开完整反馈页
            </Button>
          </div>
        }
      >
        {filteredReports.length === 0 ? (
          <EmptyState compact title="当前筛选下暂无 Bug 反馈" />
        ) : (
          <div className="hh-col hh-gap-3">
            {filteredReports.map((r) => {
              const draft = draftReplies[r.id] || {
                status: r.status === "fixed" ? "fixed" : "in_progress",
                reply: r.adminReply || "",
              };
              const statusTone = r.status === "fixed" ? "success" : r.status === "in_progress" ? "warning" : "danger";
              const statusText =
                r.statusLabel || (r.status === "fixed" ? "已修复" : r.status === "in_progress" ? "处理中" : "待处理");

              return (
                <div key={r.id} className={s.bugCard}>
                  <div className="hh-between hh-row-wrap">
                    <div className="hh-row-wrap">
                      <Badge tone={statusTone} dot>
                        {statusText}
                      </Badge>
                      <strong>{r.title}</strong>
                      {r.module && <Badge tone="neutral">{r.module}</Badge>}
                      {r.severity === "critical" && <Badge tone="danger">紧急阻断</Badge>}
                      {r.severity === "high" && <Badge tone="warning">重要问题</Badge>}
                    </div>
                    <span className="hh-xs hh-subtle">
                      提交人：{r.authorName || r.authorUsername || "用户"}
                      {r.contactWay ? ` (${r.contactWay})` : ""} · {fmtDateTime(r.createdAt)}
                    </span>
                  </div>

                  {r.steps && <div className={s.bugSteps}>{r.steps}</div>}
                  {r.diagSummary && <div className={s.bugDiag}>{r.diagSummary}</div>}

                  {(r.screenshots || []).length > 0 && (
                    <div className={s.thumbStrip}>
                      {(r.screenshots || []).map((shot, idx) => {
                        const rawUrl = typeof shot === "string" ? shot : shot.url;
                        const mediaUrl = authMediaUrl(rawUrl);
                        return (
                          <div key={`${r.id}_s_${idx}`} className={s.thumbItem}>
                            <img
                              src={mediaUrl}
                              alt={`截图 ${idx + 1}`}
                              className={s.thumbImg}
                              onClick={() => setPreviewImg(mediaUrl)}
                            />
                          </div>
                        );
                      })}
                    </div>
                  )}

                  <div className={s.adminReplyBar}>
                    <Select
                      size="sm"
                      options={REPLY_STATUS_OPTIONS}
                      value={draft.status}
                      onChange={(e) =>
                        setDraftReplies((prev) => ({
                          ...prev,
                          [r.id]: { ...draft, status: e.target.value },
                        }))
                      }
                    />
                    <Input
                      size="sm"
                      value={draft.reply}
                      placeholder="填写修复说明，保存后提交人将收到自动回执提醒…"
                      onChange={(e) =>
                        setDraftReplies((prev) => ({
                          ...prev,
                          [r.id]: { ...draft, reply: e.target.value },
                        }))
                      }
                    />
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Send />}
                      loading={replyingId === r.id}
                      onClick={() => handleSendBugReply(r.id)}
                    >
                      发送回执
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Panel>

      <Dialog open={Boolean(previewImg)} onClose={() => setPreviewImg(null)} title="Bug 反馈截图预览" size="lg">
        {previewImg && <img src={previewImg} alt="截图预览" className={s.lightboxImg} />}
      </Dialog>
    </div>
  );
}
