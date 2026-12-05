import { useCallback, useEffect, useMemo, useState } from "react";
import { Bug, ExternalLink, Eye, Megaphone, RefreshCw, Send } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import { useUi } from "@/core/ui-store";
import { refreshSystemNotices, useNoticeStore, type SystemAnnouncement } from "@/features/system/notices";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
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

const BUG_STATUS_OPTIONS = [
  { value: "", label: "全部" },
  { value: "open", label: "待处理" },
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
];

const REPLY_STATUS_OPTIONS = [
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
];

export function NoticesAndBugsTab() {
  const openSheet = useUi((st) => st.openSheet);
  const setAnnouncementStore = useNoticeStore((st) => st.setAnnouncement);

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  // 系统公告表单
  const [ann, setAnn] = useState<SystemAnnouncement | null>(null);
  const [annTitle, setAnnTitle] = useState("");
  const [annMarquee, setAnnMarquee] = useState("");
  const [annContent, setAnnContent] = useState("");
  const [annPopup, setAnnPopup] = useState(true);
  const [publishing, setPublishing] = useState(false);

  // Bug 回执列表
  const [reports, setReports] = useState<BugReportItem[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [draftReplies, setDraftReplies] = useState<Record<string, { status: string; reply: string }>>({});
  const [replyingId, setReplyingId] = useState("");
  const [previewImg, setPreviewImg] = useState<string | null>(null);

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [annRes, bugRes] = await Promise.all([
        api.get<{ announcement?: SystemAnnouncement }>("/api/v1/studio/announcements"),
        api.get<{ reports?: BugReportItem[] }>("/api/v1/studio/bug-reports"),
      ]);
      const a = annRes?.announcement || null;
      setAnn(a);
      if (a) {
        setAnnTitle(a.title || "");
        setAnnMarquee(a.marqueeText || "");
        setAnnContent(a.content || "");
        setAnnPopup((a.popupOnBoot ?? a.popupEnabled ?? true) !== false);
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
  }, []);

  useEffect(() => {
    loadData();
  }, [loadData]);

  const handlePublishAnnouncement = async () => {
    if (!annTitle.trim() && !annContent.trim()) {
      toast.warning("请填写公告标题或正文内容");
      return;
    }
    setPublishing(true);
    try {
      const res = await api.post<{ announcement: SystemAnnouncement }>("/api/v1/studio/announcements", {
        title: annTitle.trim(),
        marqueeText: annMarquee.trim(),
        content: annContent.trim(),
        popupOnBoot: annPopup,
        popupEnabled: annPopup,
        level: "important",
      });
      if (res?.announcement) {
        setAnn(res.announcement);
        setAnnouncementStore(res.announcement, false);
      }
      await refreshSystemNotices(false);
      toast.success("新系统公告与顶栏跑马灯已全员生效");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPublishing(false);
    }
  };

  const handleSendBugReply = async (reportId: string) => {
    const draft = draftReplies[reportId] || { status: "in_progress", reply: "" };
    setReplyingId(reportId);
    try {
      await api.post("/api/v1/studio/bug-reports/reply", {
        reportId,
        status: draft.status,
        reply: draft.reply.trim(),
      });
      toast.success("已发送管理员修复回执，提交人将收到通知");
      await Promise.all([refreshSystemNotices(false), loadData()]);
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
      <Panel title="系统公告与 Bug 回执管理">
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
        title="系统公告与顶栏跑马灯发布"
        subtitle={
          ann
            ? `当前版本 v${ann.version || 1} · 最近更新：${ann.updatedBy || "管理员"} · ${fmtDateTime(ann.updatedAt)}`
            : "发布后全员通知中心实时更新"
        }
        icon={<Megaphone />}
        actions={
          <Button size="sm" icon={<Eye />} onClick={() => openSheet("announcement")}>
            预览公告弹窗
          </Button>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="公告标题" required>
            <Input
              value={annTitle}
              onChange={(e) => setAnnTitle(e.target.value)}
              placeholder="例如：花花工具箱版本更新公告"
            />
          </Field>
          <Field label="顶栏跑马灯摘要文案 (marqueeText)">
            <Input
              value={annMarquee}
              onChange={(e) => setAnnMarquee(e.target.value)}
              placeholder="简短摘要，将同步展示于通知中心"
            />
          </Field>
          <Field label="公告正文内容">
            <Textarea
              rows={4}
              value={annContent}
              onChange={(e) => setAnnContent(e.target.value)}
              placeholder="填写面向全员的公告详情…"
            />
          </Field>
          <div className="hh-between hh-row-wrap">
            <Switch
              checked={annPopup}
              onChange={setAnnPopup}
              label="成员下次打开时主动弹出公告提醒"
            />
            <Button variant="primary" icon={<Send />} loading={publishing} onClick={handlePublishAnnouncement}>
              立即发布全员公告
            </Button>
          </div>
        </div>
      </Panel>

      <Panel
        title={`Bug 反馈回执处理（${filteredReports.length}）`}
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
              const statusText = r.statusLabel || (r.status === "fixed" ? "已修复" : r.status === "in_progress" ? "处理中" : "待处理");

              return (
                <div key={r.id} className={s.bugCard}>
                  <div className="hh-between hh-row-wrap">
                    <div className="hh-row-wrap">
                      <Badge tone={statusTone} dot>
                        {statusText}
                      </Badge>
                      <strong>{r.title}</strong>
                      {r.module && <Badge tone="neutral">{r.module}</Badge>}
                    </div>
                    <span className="hh-xs hh-subtle">
                      提交人：{r.authorName || r.authorUsername || "成员"} · {fmtDateTime(r.createdAt)}
                    </span>
                  </div>

                  {r.steps && <div className={s.bugSteps}>{r.steps}</div>}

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
