import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Bug,
  CheckCheck,
  Headset,
  ImagePlus,
  RefreshCw,
  Send,
  Wrench,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, isAdmin, useConn } from "@/core/conn";
import { clsx, fmtDateTime } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { useIsActiveWindow } from "@/core/window";
import { refreshSystemNotices } from "@/features/system/notices";
import type { ToolPageProps } from "@/registry/tools";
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
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import type { BugReportItem, BugScreenshotItem } from "./types";
import s from "./admin.module.css";

const MODULE_OPTIONS = [
  "即时聊天 2.0",
  "剪辑与分集工作流",
  "影策协作无限画布",
  "831 剧本与资产上传",
  "费用核算 / NAS",
  "桌面端与安装授权",
  "其他模块",
].map((m) => ({ value: m, label: m }));

const SEVERITY_OPTIONS = [
  { value: "normal", label: "一般问题" },
  { value: "high", label: "重要问题（影响主流程）" },
  { value: "critical", label: "紧急阻断（无法使用 / 崩溃）" },
  { value: "suggestion", label: "功能建议 / 体验优化" },
];

const STATUS_FILTER_OPTIONS = [
  { value: "", label: "全部状态" },
  { value: "open", label: "待处理" },
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
];

const ADMIN_REPLY_STATUS_OPTIONS = [
  { value: "in_progress", label: "处理中" },
  { value: "fixed", label: "已修复" },
];

const MAX_SCREENSHOTS = 5;

export default function BugFeedback({ tool }: ToolPageProps) {
  const conn = useConn();
  const health = useSession((st) => st.health);
  const legacyThemeId = usePrefs((st) => st.legacyThemeId);
  const openSheet = useUi((st) => st.openSheet);
  const activeWindow = useIsActiveWindow();
  const admin = isAdmin();

  const [reports, setReports] = useState<BugReportItem[]>([]);
  const [unreadReplies, setUnreadReplies] = useState<BugReportItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  // 表单状态
  const [title, setTitle] = useState("");
  const [moduleName, setModuleName] = useState("即时聊天 2.0");
  const [severity, setSeverity] = useState("normal");
  const [contactWay, setContactWay] = useState("");
  const [steps, setSteps] = useState("");
  const [screenshots, setScreenshots] = useState<BugScreenshotItem[]>([]);
  const [uploading, setUploading] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  // 列表筛选 & 管理员回复状态
  const [statusFilter, setStatusFilter] = useState("");
  const [search, setSearch] = useState("");
  const [ackingAll, setAckingAll] = useState(false);
  const [ackingId, setAckingId] = useState("");
  const [draftReplies, setDraftReplies] = useState<Record<string, { status: string; reply: string }>>({});
  const [replyingId, setReplyingId] = useState("");
  const [previewImg, setPreviewImg] = useState<string | null>(null);

  const diagSummary = useMemo(
    () =>
      `OS=${navigator.platform} | Theme=${legacyThemeId()} | Mode=${conn.mode} | Engine=${health?.mode === "server" ? "server" : "local"}`,
    [conn.mode, health?.mode, legacyThemeId]
  );

  const reload = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const res = await api.get<{ reports?: BugReportItem[]; unreadReplies?: BugReportItem[] }>(
        "/api/v1/studio/bug-reports"
      );
      const list = res?.reports || [];
      setReports(list);
      setUnreadReplies(res?.unreadReplies || []);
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
    reload(false);
  }, [reload]);

  const uploadFiles = useCallback(
    async (files: File[]) => {
      if (!files.length) return;
      const remain = MAX_SCREENSHOTS - screenshots.length;
      if (remain <= 0) {
        toast.warning(`最多上传 ${MAX_SCREENSHOTS} 张现场截图`);
        return;
      }
      const batch = files.slice(0, remain);
      setUploading(true);
      let okCount = 0;
      try {
        for (const f of batch) {
          const fd = new FormData();
          fd.append("file", f, f.name || "bug.png");
          const res = await api.post<{ screenshot?: BugScreenshotItem }>("/api/v1/studio/bug-reports/upload", fd);
          if (res?.screenshot) {
            setScreenshots((prev) => [...prev, res.screenshot!]);
            okCount++;
          }
        }
        if (okCount > 0) {
          toast.success(`已附加 ${okCount} 张截图`);
        }
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    [screenshots.length]
  );

  const [pickScreenshots, screenshotInput] = useFilePicker(uploadFiles, {
    accept: ".png,.jpg,.jpeg,.webp,.gif,.bmp",
    multiple: true,
  });

  // 仅当前窗口激活时支持直接 Ctrl+V 粘贴截图
  useEffect(() => {
    if (!activeWindow) return;
    const onPaste = (ev: ClipboardEvent) => {
      const items = ev.clipboardData?.items;
      if (!items) return;
      const imgFiles: File[] = [];
      for (let i = 0; i < items.length; i++) {
        const it = items[i];
        if (it.kind === "file" && it.type.startsWith("image/")) {
          const f = it.getAsFile();
          if (f) imgFiles.push(f);
        }
      }
      if (imgFiles.length > 0) {
        uploadFiles(imgFiles);
      }
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [activeWindow, uploadFiles]);

  const handleRemoveScreenshot = (idx: number) => {
    setScreenshots((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSubmit = async () => {
    const cleanTitle = title.trim();
    const cleanSteps = steps.trim();
    if (!cleanTitle) {
      toast.warning("请填写问题标题");
      return;
    }
    if (!cleanSteps) {
      toast.warning("请填写复现步骤与详情描述");
      return;
    }
    setSubmitting(true);
    try {
      await api.post("/api/v1/studio/bug-reports", {
        title: cleanTitle,
        module: moduleName,
        severity,
        contactWay: contactWay.trim(),
        clientSurface: "desktop_app",
        groupName: "",
        steps: cleanSteps,
        diagSummary,
        screenshotIds: screenshots.map((x) => x.fileId).filter(Boolean),
      });
      setTitle("");
      setSteps("");
      setContactWay("");
      setScreenshots([]);
      toast.success("反馈单已提交，站长处理后您将自动收到修复回执");
      await reload(true);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  const handleAckAll = async () => {
    if (!unreadReplies.length) return;
    setAckingAll(true);
    try {
      for (const r of unreadReplies) {
        try {
          await api.post("/api/v1/studio/bug-reports/ack", { reportId: r.id });
        } catch {
          /* continue remaining */
        }
      }
      toast.success("已确认全部管理员修复回执");
      await Promise.all([refreshSystemNotices(false), reload(true)]);
    } finally {
      setAckingAll(false);
    }
  };

  const handleAckSingle = async (reportId: string) => {
    setAckingId(reportId);
    try {
      await api.post("/api/v1/studio/bug-reports/ack", { reportId });
      toast.success("已确认收到该条回执");
      await Promise.all([refreshSystemNotices(false), reload(true)]);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAckingId("");
    }
  };

  const handleAdminReply = async (reportId: string) => {
    const draft = draftReplies[reportId] || { status: "in_progress", reply: "" };
    setReplyingId(reportId);
    try {
      await api.post("/api/v1/studio/bug-reports/reply", {
        reportId,
        status: draft.status,
        reply: draft.reply.trim(),
      });
      toast.success("已发送管理员回执，提交人将立即收到修复通知");
      await Promise.all([refreshSystemNotices(false), reload(true)]);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setReplyingId("");
    }
  };

  const filteredReports = useMemo(() => {
    const q = search.trim().toLowerCase();
    return reports.filter((r) => {
      if (statusFilter && r.status !== statusFilter && r.statusLabel !== statusFilter) return false;
      if (!q) return true;
      return `${r.title} ${r.module} ${r.steps} ${r.adminReply || ""} ${r.authorName || ""} ${r.authorUsername || ""}`
        .toLowerCase()
        .includes(q);
    });
  }, [reports, statusFilter, search]);

  return (
    <Page width="medium">
      {screenshotInput}

      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="提交问题与功能建议，自动附带环境诊断与现场截图，实时接收站长修复回执"
        badge={
          unreadReplies.length > 0 ? (
            <Badge tone="accent" dot>
              {unreadReplies.length} 条新回执
            </Badge>
          ) : undefined
        }
        actions={
          <>
            <Button variant="soft" icon={<Headset />} onClick={() => openSheet("live-support")}>
              实时联系站长
            </Button>
            {unreadReplies.length > 0 && (
              <Button icon={<CheckCheck />} loading={ackingAll} onClick={handleAckAll}>
                全部已读
              </Button>
            )}
            <Button icon={<RefreshCw />} loading={loading} onClick={() => reload(false)}>
              刷新
            </Button>
          </>
        }
      />

      <div className={s.stack}>
        {unreadReplies.length > 0 && (
          <Alert
            tone="success"
            title={`您有 ${unreadReplies.length} 条管理员修复回执通知`}
            actions={
              <Button size="sm" variant="primary" icon={<CheckCheck />} loading={ackingAll} onClick={handleAckAll}>
                确认收到全部回执
              </Button>
            }
          >
            最新回执：「{unreadReplies[0].title}」— 状态：
            <strong>{unreadReplies[0].statusLabel || unreadReplies[0].status}</strong>
            {unreadReplies[0].adminReply ? ` · 回复：${unreadReplies[0].adminReply}` : ""}
          </Alert>
        )}

        <Panel
          title="提交问题与建议反馈"
          subtitle={`支持上传或直接 Ctrl+V 粘贴 1–${MAX_SCREENSHOTS} 张现场截图`}
          icon={<Bug />}
        >
          <div className="hh-col hh-gap-3">
            <FormGrid cols={2}>
              <Field label="问题标题" required>
                <Input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="简要描述遇到的问题或功能建议…"
                />
              </Field>
              <Field label="所属功能模块">
                <Select
                  options={MODULE_OPTIONS}
                  value={moduleName}
                  onChange={(e) => setModuleName(e.target.value)}
                />
              </Field>
            </FormGrid>

            <FormGrid cols={2}>
              <Field label="严重程度 / 反馈类型">
                <Select
                  options={SEVERITY_OPTIONS}
                  value={severity}
                  onChange={(e) => setSeverity(e.target.value)}
                />
              </Field>
              <Field label="联系方式（选填）" hint="微信号 / 手机号 / 邮箱，便于站长紧急回访">
                <Input
                  value={contactWay}
                  onChange={(e) => setContactWay(e.target.value)}
                  placeholder="例如：微信 huahua_user"
                />
              </Field>
            </FormGrid>

            <Field label="复现步骤与详情描述" required>
              <Textarea
                rows={3}
                value={steps}
                onChange={(e) => setSteps(e.target.value)}
                placeholder="请填写操作步骤、预期表现与实际现象…"
              />
            </Field>

            <Field label="自动采集环境诊断摘要">
              <Input mono readOnly value={diagSummary} />
            </Field>

            {screenshots.length > 0 && (
              <div className={s.thumbStrip}>
                {screenshots.map((shot, idx) => {
                  const url = authMediaUrl(shot.url);
                  return (
                    <div key={shot.fileId || idx} className={s.thumbItem}>
                      <img
                        src={url}
                        alt={shot.originalName || `截图 ${idx + 1}`}
                        className={s.thumbImg}
                        onClick={() => setPreviewImg(url)}
                      />
                      <button
                        type="button"
                        className={s.thumbRemove}
                        aria-label="移除截图"
                        onClick={() => handleRemoveScreenshot(idx)}
                      >
                        <X />
                      </button>
                    </div>
                  );
                })}
              </div>
            )}

            <div className="hh-between hh-row-wrap">
              <Button
                icon={<ImagePlus />}
                loading={uploading}
                disabled={screenshots.length >= MAX_SCREENSHOTS}
                onClick={pickScreenshots}
              >
                添加截图 ({screenshots.length}/{MAX_SCREENSHOTS})
              </Button>
              <Button variant="primary" icon={<Send />} loading={submitting} onClick={handleSubmit}>
                提交反馈单
              </Button>
            </div>
          </div>
        </Panel>

        <Panel
          title={`反馈记录与管理员回执进度（${filteredReports.length}）`}
          actions={
            <div className="hh-row-wrap">
              <Segmented value={statusFilter} onChange={setStatusFilter} items={STATUS_FILTER_OPTIONS} />
              <SearchInput
                size="sm"
                value={search}
                onChange={setSearch}
                placeholder="搜索标题 / 模块 / 回复…"
                style={{ width: 200 }}
              />
            </div>
          }
        >
          {loading && reports.length === 0 ? (
            <LoadingBlock rows={5} label="正在加载反馈记录" />
          ) : error && reports.length === 0 ? (
            <ErrorState error={error} onRetry={() => reload(false)} />
          ) : filteredReports.length === 0 ? (
            <EmptyState
              cat
              title={search || statusFilter ? "没有匹配的反馈记录" : "还没有任何反馈记录"}
              description="遇到问题或有好点子？在上方提交一条反馈单，花花会第一时间跟进"
            />
          ) : (
            <div className="hh-col hh-gap-3">
              {filteredReports.map((r) => {
                const statusTone = r.status === "fixed" ? "success" : r.status === "in_progress" ? "warning" : "danger";
                const statusText =
                  r.statusLabel || (r.status === "fixed" ? "已修复" : r.status === "in_progress" ? "处理中" : "待处理");
                const draft = draftReplies[r.id] || {
                  status: r.status === "fixed" ? "fixed" : "in_progress",
                  reply: r.adminReply || "",
                };

                return (
                  <div key={r.id} className={clsx(s.bugCard, r.authorUnreadReply && s.bugCardUnread)}>
                    <div className="hh-between hh-row-wrap">
                      <div className="hh-row-wrap">
                        <Badge tone={statusTone} dot>
                          {statusText}
                        </Badge>
                        <strong>{r.title}</strong>
                        {r.module && <Badge tone="neutral">{r.module}</Badge>}
                        {r.authorUnreadReply && <Badge tone="accent">新回执</Badge>}
                      </div>
                      <span className="hh-xs hh-subtle">
                        提交人：{r.authorName || r.authorUsername || "成员"} · {fmtDateTime(r.createdAt, true)}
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
                            <div key={`${r.id}_img_${idx}`} className={s.thumbItem}>
                              <img
                                src={mediaUrl}
                                alt={`Bug 截图 ${idx + 1}`}
                                className={s.thumbImg}
                                onClick={() => setPreviewImg(mediaUrl)}
                              />
                            </div>
                          );
                        })}
                      </div>
                    )}

                    {r.adminReply && (
                      <div className={s.bugReplyBox}>
                        <div className="hh-between hh-row-wrap">
                          <span className="hh-row hh-gap-1 hh-strong">
                            <Wrench size={13} />
                            管理员（{r.repliedBy || "管理员"}）回执
                            {r.repliedAt && (
                              <span className="hh-xs hh-subtle" style={{ fontWeight: 400 }}>
                                · {fmtDateTime(r.repliedAt)}
                              </span>
                            )}
                          </span>
                          {r.authorUnreadReply && (
                            <Button
                              size="sm"
                              variant="soft"
                              icon={<CheckCheck />}
                              loading={ackingId === r.id}
                              onClick={() => handleAckSingle(r.id)}
                            >
                              确认已读
                            </Button>
                          )}
                        </div>
                        <div style={{ whiteSpace: "pre-wrap" }}>{r.adminReply}</div>
                      </div>
                    )}

                    {admin && (
                      <div className={s.adminReplyBar}>
                        <Select
                          size="sm"
                          options={ADMIN_REPLY_STATUS_OPTIONS}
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
                          placeholder="管理员填写修复说明，保存后提交人将收到自动回执提醒…"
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
                          onClick={() => handleAdminReply(r.id)}
                        >
                          发送修复回执
                        </Button>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </Panel>
      </div>

      <Dialog open={Boolean(previewImg)} onClose={() => setPreviewImg(null)} title="Bug 反馈截图预览" size="lg">
        {previewImg && <img src={previewImg} alt="截图预览" className={s.lightboxImg} />}
      </Dialog>
    </Page>
  );
}
