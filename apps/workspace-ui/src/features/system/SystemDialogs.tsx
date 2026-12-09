import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Cloud,
  Copy,
  Disc3,
  Download,
  ExternalLink,
  FolderOpen,
  HardDrive,
  Headphones,
  Megaphone,
  Music,
  Play,
  Radio,
  RefreshCw,
  RotateCcw,
  Save,
  Send,
  Settings2,
  ShieldCheck,
  Upload,
  XCircle,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, isAdmin, resolveClientMachineId, useConn } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { clsx, copyText, fmtDateTime, fmtDuration } from "@/core/format";
import { navigate } from "@/core/router";
import { isServerMode, useSession, type Health } from "@/core/session";
import { useUi } from "@/core/ui-store";
import {
  Alert,
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  Field,
  HuahuaCat,
  IconButton,
  Input,
  KeyValue,
  LoadingBlock,
  Panel,
  PathPicker,
  SearchInput,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { refreshSystemNotices, useNoticeStore, type SystemAnnouncement } from "./notices";
import { ContactSupportDialog } from "./ContactSupportDialog";
import { resolveSuggestedServerUrl, useUpdaterStore } from "./updaterStore";
import s from "./system.module.css";

const FALLBACK_ANNOUNCEMENT: SystemAnnouncement = {
  id: "ann_default",
  version: 1,
  title: "花花工具箱系统公告",
  content: "欢迎使用花花工具箱！全部工具与最新版即时聊天已就绪。",
  marqueeText: "",
  level: "info",
  popupOnBoot: true,
  popupEnabled: true,
  updatedBy: "system",
  updatedAt: new Date().toISOString(),
};

/* ============================================================================
   1. System Announcement Dialog (查看 / 确认已读 / 管理员发布)
   ============================================================================ */
function AnnouncementDialog({ onClose }: { onClose: () => void }) {
  const storedAnn = useNoticeStore((st) => st.announcement);
  const ackAnnouncement = useNoticeStore((st) => st.ackAnnouncement);
  const setAnnouncement = useNoticeStore((st) => st.setAnnouncement);
  const admin = isAdmin();

  const [ann, setAnn] = useState<SystemAnnouncement>(storedAnn || FALLBACK_ANNOUNCEMENT);
  const [loading, setLoading] = useState(!storedAnn);
  const [publishing, setPublishing] = useState(false);
  const [acking, setAcking] = useState(false);

  const [title, setTitle] = useState(ann.title || "");
  const [marqueeText, setMarqueeText] = useState(ann.marqueeText || "");
  const [content, setContent] = useState(ann.content || "");
  const [popupOnBoot, setPopupOnBoot] = useState((ann.popupOnBoot ?? ann.popupEnabled ?? true) !== false);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const res = await api<{ announcement?: SystemAnnouncement; unreadPopup?: boolean; unread?: boolean }>(
          "/api/v1/studio/announcements",
          { skipAuthPrompt: true, skipLicensePrompt: true }
        );
        if (!alive) return;
        const fresh = res?.announcement || useNoticeStore.getState().announcement || FALLBACK_ANNOUNCEMENT;
        setAnn(fresh);
        setTitle(fresh.title || "");
        setMarqueeText(fresh.marqueeText || "");
        setContent(fresh.content || "");
        setPopupOnBoot((fresh.popupOnBoot ?? fresh.popupEnabled ?? true) !== false);
        if (res?.announcement) {
          setAnnouncement(res.announcement, Boolean(res.unreadPopup || res.unread));
        }
      } catch {
        /* fallback to cached announcement */
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, [setAnnouncement]);

  const handleAckClose = async () => {
    setAcking(true);
    try {
      await ackAnnouncement(Number(ann.version || 1));
    } finally {
      setAcking(false);
      onClose();
    }
  };

  const handlePublish = async () => {
    const cleanTitle = title.trim();
    const cleanContent = content.trim();
    if (!cleanTitle && !cleanContent) {
      toast.warning("请至少填写公告标题或正文内容");
      return;
    }
    setPublishing(true);
    try {
      const res = await api<{ announcement: SystemAnnouncement }>("/api/v1/studio/announcements", {
        method: "POST",
        body: {
          title: cleanTitle,
          marqueeText: marqueeText.trim(),
          content: cleanContent,
          popupOnBoot,
          popupEnabled: popupOnBoot,
          level: "important",
        },
      });
      if (res?.announcement) {
        setAnn(res.announcement);
        setAnnouncement(res.announcement, false);
      }
      await refreshSystemNotices(false);
      toast.success("新系统公告与顶栏跑马灯已全员生效");
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setPublishing(false);
    }
  };

  return (
    <Dialog
      open
      onClose={onClose}
      title={`系统公告 · ${ann.title || "通知"}`}
      icon={<Megaphone />}
      size="lg"
      footer={
        <>
          <Button onClick={onClose}>暂不确认</Button>
          <Button variant="primary" loading={acking} icon={<CheckCircle2 />} onClick={handleAckClose}>
            已知晓并关闭
          </Button>
        </>
      }
    >
      {loading ? (
        <LoadingBlock rows={4} label="正在加载系统公告" />
      ) : (
        <div className="hh-col hh-gap-4">
          <Card variant="inset">
            <div className={s.annMeta}>
              <div className="hh-row">
                <Badge tone="success" dot>
                  发布人：{ann.updatedBy || "管理员"}
                </Badge>
                <Badge tone="accent">v{ann.version || 1}</Badge>
              </div>
              <span className="hh-small hh-subtle">
                更新时间：{fmtDateTime(ann.updatedAt || new Date().toISOString(), true)}
              </span>
            </div>
            {ann.marqueeText && (
              <div className={s.annMarquee}>
                <Radio />
                <span>顶栏跑马灯：{ann.marqueeText}</span>
              </div>
            )}
            <div className={s.annBody}>{ann.content || "暂无公告正文"}</div>
          </Card>

          {admin && (
            <Panel
              title="管理员发布新公告与顶栏跑马灯"
              subtitle="发布后版本号自动递增，未读成员可收到提醒"
              actions={
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Send />}
                  loading={publishing}
                  onClick={handlePublish}
                >
                  立即发布全员公告
                </Button>
              }
            >
              <div className="hh-col hh-gap-3">
                <Field label="公告标题">
                  <Input
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="例如：花花工具箱版本更新说明"
                  />
                </Field>
                <Field label="顶栏常驻滚动跑马灯文案" hint="可选，简短摘要会同步展示在通知列表中">
                  <Input
                    value={marqueeText}
                    onChange={(e) => setMarqueeText(e.target.value)}
                    placeholder="例如：本周五 18:00 进行例行维护，请提前保存草稿"
                  />
                </Field>
                <Field label="公告正文内容">
                  <Textarea
                    rows={4}
                    value={content}
                    onChange={(e) => setContent(e.target.value)}
                    placeholder="填写面向全员的详细公告说明…"
                  />
                </Field>
                <Switch
                  checked={popupOnBoot}
                  onChange={setPopupOnBoot}
                  label="成员下次打开时主动弹出公告提醒"
                />
              </div>
            </Panel>
          )}
        </div>
      )}
    </Dialog>
  );
}

/* ============================================================================
   2. Check Update & In-App Self-Update Dialog (检查更新 / 流式下载校验 / 一键原地更新)
   ============================================================================ */
function formatMegabytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 MB";
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function formatSpeed(bytesPerSec: number): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return "计算中…";
  if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(1)} KB/s`;
  return `${(bytesPerSec / (1024 * 1024)).toFixed(2)} MB/s`;
}

function formatEta(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "即将完成";
  if (seconds < 60) return `剩余约 ${Math.ceil(seconds)} 秒`;
  const mins = Math.floor(seconds / 60);
  const secs = Math.ceil(seconds % 60);
  return `剩余约 ${mins} 分 ${secs} 秒`;
}

function CheckUpdateDialog({ onClose }: { onClose: () => void }) {
  const sessionHealth = useSession((st) => st.health);
  const license = useSession((st) => st.license);
  const tools = useSession((st) => st.tools);
  const mode = useConn((st) => st.mode);
  const inShell = isInDesktopShell();

  const status = useUpdaterStore((st) => st.status);
  const checking = useUpdaterStore((st) => st.checking);
  const savingConfig = useUpdaterStore((st) => st.savingConfig);
  const selectingLocal = useUpdaterStore((st) => st.selectingLocal);
  const applyingUpdate = useUpdaterStore((st) => st.applyingUpdate);
  const autoInstallAfterDownload = useUpdaterStore((st) => st.autoInstallAfterDownload);
  const fetchStatus = useUpdaterStore((st) => st.fetchStatus);
  const saveConfig = useUpdaterStore((st) => st.saveConfig);
  const checkNow = useUpdaterStore((st) => st.checkNow);
  const startDownload = useUpdaterStore((st) => st.startDownload);
  const downloadAndInstallNow = useUpdaterStore((st) => st.downloadAndInstallNow);
  const cancelDownload = useUpdaterStore((st) => st.cancelDownload);
  const selectLocalPackage = useUpdaterStore((st) => st.selectLocalPackage);
  const ignoreVersion = useUpdaterStore((st) => st.ignoreVersion);
  const applyUpdate = useUpdaterStore((st) => st.applyUpdate);

  const [health, setHealth] = useState<Health | null>(sessionHealth);
  const [healthError, setHealthError] = useState("");
  const [configOpen, setConfigOpen] = useState(false);
  const [serverUrlInput, setServerUrlInput] = useState("");
  const [channelInput, setChannelInput] = useState<"stable" | "beta">("stable");
  const [autoCheckInput, setAutoCheckInput] = useState(true);
  const [localPkgPath, setLocalPkgPath] = useState("");
  const configInitializedRef = useRef(false);

  const suggestedRemoteUrl = resolveSuggestedServerUrl();

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const h = await api<Health>("/api/v1/health", { skipAuthPrompt: true, skipLicensePrompt: true });
        if (alive) setHealth(h);
      } catch (e) {
        if (alive) setHealthError(errMsg(e));
      }
      const st = await fetchStatus();
      if (!alive || !st) return;
      if (!configInitializedRef.current) {
        configInitializedRef.current = true;
        setServerUrlInput(st.serverUrl || st.effectiveServerUrl || suggestedRemoteUrl);
        setChannelInput(st.channel === "beta" ? "beta" : "stable");
        setAutoCheckInput(st.autoCheckOnStartup !== false);
      }
      if (st.state === "idle") {
        void checkNow({ silent: true });
      } else if (st.state === "unconfigured") {
        setConfigOpen(true);
      }
    })();
    return () => {
      alive = false;
    };
  }, [fetchStatus, checkNow, suggestedRemoteUrl]);

  useEffect(() => {
    if (!status) return;
    if (!configInitializedRef.current) {
      configInitializedRef.current = true;
      setServerUrlInput(status.serverUrl || status.effectiveServerUrl || suggestedRemoteUrl);
      setChannelInput(status.channel === "beta" ? "beta" : "stable");
      setAutoCheckInput(status.autoCheckOnStartup !== false);
    }
    if (status.state === "unconfigured") {
      setConfigOpen(true);
    }
  }, [status, suggestedRemoteUrl]);

  const isRemote = mode === "remote" || health?.mode === "server";
  const mid = (license && license.machineId) || health?.machineId || resolveClientMachineId();
  const currentVersion = status?.currentVersion || health?.version || "";
  const state = status?.state || "idle";
  const release = status?.release || null;
  const isDownloading = state === "downloading";
  const isVerifying = state === "verifying";
  const isReady = state === "ready_to_install" || state === "installing";
  const isAvailable = state === "available";
  const isUpToDate = state === "up_to_date";
  const isUnconfigured = state === "unconfigured";
  const isError = state === "error";

  const statusBadge = useMemo(() => {
    switch (state) {
      case "available":
        return { tone: "accent" as const, text: release?.version ? `发现新版本 v${release.version}` : "发现新版本" };
      case "downloading":
        return { tone: "info" as const, text: `下载中 ${Math.round(status?.percent || 0)}%` };
      case "verifying":
        return { tone: "info" as const, text: "正在校验 SHA-256" };
      case "ready_to_install":
        return { tone: "success" as const, text: "校验通过 · 可立即更新" };
      case "installing":
        return { tone: "success" as const, text: "正在关闭窗口并启动新版本…" };
      case "up_to_date":
        return { tone: "success" as const, text: "当前已是最新版本" };
      case "unconfigured":
        return { tone: "warning" as const, text: "尚未配置更新源" };
      case "checking":
        return { tone: "info" as const, text: "正在检查更新…" };
      case "error":
        return { tone: "danger" as const, text: "更新检查 / 下载异常" };
      default:
        return { tone: "neutral" as const, text: "等待检查更新" };
    }
  }, [state, release?.version, status?.percent]);

  const handleSaveAndCheck = async () => {
    const saved = await saveConfig({
      serverUrl: serverUrlInput.trim(),
      channel: channelInput,
      autoCheckOnStartup: autoCheckInput,
    });
    if (saved) {
      toast.success("更新源偏好已保存");
      await checkNow({ serverUrl: serverUrlInput.trim(), channel: channelInput, silent: false });
    }
  };

  const handleCheckClick = async () => {
    await checkNow({
      serverUrl: serverUrlInput.trim() || undefined,
      channel: channelInput,
      silent: false,
    });
  };

  const handleSelectLocalPkg = async () => {
    if (!localPkgPath.trim()) {
      toast.warning("请先选择或粘贴新版 .exe 安装包路径");
      return;
    }
    await selectLocalPackage(localPkgPath.trim());
  };

  const displaySha = status?.verifiedSha256 || release?.sha256 || "";

  return (
    <Dialog
      open
      onClose={onClose}
      title={isAvailable && release?.version ? `发现新版本 v${release.version} · 软件内一键更新` : "软件更新与版本中心"}
      icon={<RefreshCw />}
      size="lg"
      footerBetween
      footer={
        <>
          <span className="hh-small hh-subtle">
            已加载工具：{tools.length || 47} 项
            {status?.lastCheckedAt ? ` · 最近检查：${fmtDateTime(status.lastCheckedAt, true)}` : ""}
          </span>
          <div className="hh-row">
            <Button
              icon={<RefreshCw />}
              loading={checking}
              disabled={isDownloading || isVerifying || applyingUpdate}
              onClick={handleCheckClick}
            >
              立即检查更新
            </Button>
            {(isAvailable || isReady) && inShell && (
              <Button
                variant="primary"
                icon={<Download />}
                loading={applyingUpdate || state === "installing"}
                onClick={() => void downloadAndInstallNow()}
              >
                {isReady ? "立即关闭并打开新版本" : "立即更新（下载完自动重启新版）"}
              </Button>
            )}
            <Button variant={isAvailable || isReady ? "secondary" : "primary"} onClick={onClose}>
              {isAvailable || isDownloading ? "稍后处理" : "关闭"}
            </Button>
          </div>
        </>
      }
    >
      {/* 顶部英雄区：动态版本 + 实时状态徽标 */}
      <div className={s.checkHero}>
        <HuahuaCat mood={isReady || isUpToDate ? "happy" : isError ? "curious" : "happy"} className={s.checkHeroArt} />
        <div className="hh-grow" style={{ minWidth: 0 }}>
          <div className="hh-row-wrap" style={{ marginBottom: 4 }}>
            <h3 style={{ margin: 0 }}>花花工具箱</h3>
            {currentVersion && <Badge tone="neutral">当前版本 v{currentVersion}</Badge>}
            <Badge tone={statusBadge.tone} dot>
              {statusBadge.text}
            </Badge>
            <Badge tone={isRemote ? "info" : "neutral"} icon={isRemote ? <Cloud /> : <HardDrive />}>
              {isRemote ? "云端服务模式" : "本机微内核 · 离线可用"}
            </Badge>
          </div>
          <div className="hh-small hh-muted">
            发现更新后点击「立即更新」，将自动完成高速下载、关闭当前窗口、无锁升级并直接打开新版本（个人数据、导出目录记忆与草稿全程保留）。
          </div>
        </div>
      </div>

      {healthError && (
        <Alert tone="warning" title="实时探测未能连通内核" style={{ marginBottom: 14 }}>
          {healthError}（当前展示最近一次连接缓存信息）
        </Alert>
      )}

      {isError && status?.errorMessage && (
        <Alert
          tone="danger"
          title="更新过程中出现问题"
          style={{ marginBottom: 14 }}
          actions={
            <div className="hh-row hh-gap-2">
              {release?.downloadUrl && (
                <Button size="sm" variant="primary" icon={<Download />} onClick={() => void downloadAndInstallNow()}>
                  重试一键更新
                </Button>
              )}
              <Button size="sm" icon={<RefreshCw />} loading={checking} onClick={handleCheckClick}>
                重新检查
              </Button>
            </div>
          }
        >
          {status.errorMessage}
        </Alert>
      )}

      {isUnconfigured && (
        <Alert tone="warning" title="尚未配置更新服务器地址" style={{ marginBottom: 14 }}>
          {status?.errorMessage ||
            "请在下方的「更新源与离线安装包」面板中填入官方/内网更新服务器地址，或直接选择本机/NAS 共享盘上的新版安装包完成原地更新。"}
        </Alert>
      )}

      {/* 新版本详情 / 实时下载进度 / 一键重启更新主面板 */}
      {release && (isAvailable || isDownloading || isVerifying || isReady) && (
        <div
          className={clsx(
            s.updCard,
            isReady ? s.updCardReady : s.updCardHighlight
          )}
        >
          <div className="hh-between hh-row-wrap">
            <div className="hh-row-wrap hh-gap-2">
              <strong style={{ fontSize: 15 }}>
                {release.source === "local_file"
                  ? `本地安装包：${release.fileName}`
                  : `发现新版本 v${release.version}`}
              </strong>
              <Badge tone={release.channel === "beta" ? "warning" : "accent"}>
                {release.channel === "beta" ? "尝鲜通道" : "正式通道"}
              </Badge>
              {release.mandatory && <Badge tone="danger">推荐立即升级</Badge>}
              {isReady && (
                <Badge tone="success" icon={<ShieldCheck />}>
                  PE &amp; SHA-256 校验通过
                </Badge>
              )}
            </div>
            {release.publishedAt && (
              <span className="hh-xs hh-subtle">发布时间：{fmtDateTime(release.publishedAt, true)}</span>
            )}
          </div>

          <div className={s.updMetaRow}>
            <span>文件名：{release.fileName}</span>
            {release.fileSizeBytes > 0 && <span>体积：{formatMegabytes(release.fileSizeBytes)}</span>}
            {displaySha && (
              <span className="hh-row hh-gap-1">
                <span>SHA-256：</span>
                <code className={s.updShaCode} title={displaySha}>
                  {displaySha}
                </code>
                <IconButton
                  size="sm"
                  label="复制 SHA-256 指纹"
                  onClick={async () => {
                    await copyText(displaySha);
                    toast.success("已复制安装包 SHA-256 指纹");
                  }}
                >
                  <Copy />
                </IconButton>
              </span>
            )}
          </div>

          {release.releaseNotes && <div className={s.updNotes}>{release.releaseNotes}</div>}

          {/* 实时下载与校验进度条 */}
          {(isDownloading || isVerifying || isReady) && (
            <div className="hh-col hh-gap-2">
              <div className={s.updProgressTrack}>
                <div
                  className={clsx(s.updProgressFill, isReady && s.updProgressFillReady)}
                  style={{ width: `${Math.max(isVerifying || isReady ? 100 : 2, Math.min(100, status?.percent || 0))}%` }}
                />
              </div>
              <div className={s.updProgressStats}>
                <span>
                  {isVerifying
                    ? "正在校验 PE 文件头与完整 SHA-256 防篡改指纹（完成后自动关闭窗口并启动新版）…"
                    : isReady
                      ? `已就绪 · ${formatMegabytes(status?.totalBytes || release.fileSizeBytes)}`
                      : `已下载 ${formatMegabytes(status?.downloadedBytes || 0)} / ${
                          status?.totalBytes ? formatMegabytes(status.totalBytes) : "未知大小"
                        } (${(status?.percent || 0).toFixed(1)}%)${
                          autoInstallAfterDownload ? " · 下载完将自动关闭窗口并重启新版" : ""
                        }`}
                </span>
                {isDownloading && (
                  <span>
                    {formatSpeed(status?.speedBytesPerSec || 0)} · {formatEta(status?.etaSeconds || 0)}
                  </span>
                )}
              </div>
            </div>
          )}

          {/* 操作按钮栏 */}
          <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 2 }}>
            {isAvailable && (
              <>
                {inShell ? (
                  <Button variant="primary" icon={<Download />} onClick={() => void downloadAndInstallNow()}>
                    立即一键更新（下载完自动关闭并打开新版）
                  </Button>
                ) : (
                  <Button variant="primary" icon={<Download />} onClick={() => void startDownload()}>
                    下载新版安装包
                  </Button>
                )}
                {release.version && !release.mandatory && (
                  <Button variant="ghost" onClick={() => void ignoreVersion(release.version)}>
                    暂忽略此版本
                  </Button>
                )}
              </>
            )}

            {(isDownloading || isVerifying) && (
              <Button variant="danger-ghost" icon={<XCircle />} onClick={() => void cancelDownload()}>
                取消下载
              </Button>
            )}

            {isReady && (
              <>
                {inShell ? (
                  <Button
                    variant="primary"
                    icon={<RotateCcw />}
                    loading={applyingUpdate || state === "installing"}
                    onClick={() => void applyUpdate()}
                  >
                    立即关闭当前窗口并打开新版本
                  </Button>
                ) : (
                  release.downloadUrl && (
                    <Button
                      variant="primary"
                      icon={<ExternalLink />}
                      onClick={() => window.open(release.downloadUrl, "_blank", "noopener,noreferrer")}
                    >
                      在浏览器中直接下载安装包
                    </Button>
                  )
                )}

                {status?.localFilePath && inShell && (
                  <Button
                    icon={<FolderOpen />}
                    onClick={async () => {
                      const res = await openInExplorer(status.localFilePath || "", true);
                      if (!res.ok && res.error) toast.warning(res.error);
                    }}
                  >
                    打开安装包所在文件夹
                  </Button>
                )}
              </>
            )}
          </div>

          {isReady && !inShell && status?.localFilePath && (
            <div className="hh-xs hh-subtle">
              安装包已校验就绪，保存位置：<code className="hh-selectable">{status.localFilePath}</code>（双击该安装包即可覆盖升级）
            </div>
          )}
        </div>
      )}

      {/* 可折叠：更新源与离线/内网安装包直更面板 */}
      <button
        type="button"
        className={s.updConfigToggle}
        onClick={() => setConfigOpen((v) => !v)}
      >
        <span className="hh-row hh-gap-2">
          <Settings2 size={15} className="hh-accent" />
          <span>更新源设置与本地 / 内网安装包直更</span>
          {status?.effectiveServerUrl && (
            <Badge tone="neutral">{status.effectiveServerUrl.replace(/^https?:\/\//i, "")}</Badge>
          )}
        </span>
        {configOpen ? <ChevronDown size={16} className="hh-subtle" /> : <ChevronRight size={16} className="hh-subtle" />}
      </button>

      {configOpen && (
        <div className={s.updConfigBody}>
          <Field
            label="更新服务器地址"
            hint="支持官方云端发布服或团队自建内网服务（必须以 http:// 或 https:// 开头）"
          >
            <div className="hh-row hh-gap-2">
              <Input
                className="hh-grow"
                value={serverUrlInput}
                onChange={(e) => setServerUrlInput(e.target.value)}
                placeholder="例如：https://updates.example.com 或 http://192.168.1.10:8080"
              />
              {suggestedRemoteUrl && serverUrlInput.trim() !== suggestedRemoteUrl && (
                <Button
                  size="sm"
                  onClick={() => setServerUrlInput(suggestedRemoteUrl)}
                >
                  填入当前云端地址
                </Button>
              )}
            </div>
          </Field>

          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-row hh-gap-2">
              <span className="hh-small hh-muted">更新通道：</span>
              <div className={s.updChannelGroup}>
                <Button
                  size="sm"
                  variant={channelInput === "stable" ? "primary" : "secondary"}
                  onClick={() => setChannelInput("stable")}
                >
                  正式版 (stable)
                </Button>
                <Button
                  size="sm"
                  variant={channelInput === "beta" ? "primary" : "secondary"}
                  onClick={() => setChannelInput("beta")}
                >
                  尝鲜版 (beta)
                </Button>
              </div>
            </div>

            <Switch
              checked={autoCheckInput}
              onChange={setAutoCheckInput}
              label="启动时自动检查新版本"
            />
          </div>

          <div className="hh-row" style={{ justifyContent: "flex-end" }}>
            <Button
              size="sm"
              variant="primary"
              icon={<Save />}
              loading={savingConfig || checking}
              disabled={isDownloading || isVerifying}
              onClick={handleSaveAndCheck}
            >
              保存并立即检查
            </Button>
          </div>

          <div style={{ borderTop: "1px solid var(--border)", paddingTop: 12 }}>
            <Field
              label="离线 / 内网 NAS 本地安装包直更"
              hint="无公网或使用共享盘分发时，直接选中新版 HuahuaToolbox-Setup-*.exe 安装包即可校验并一键原地升级"
            >
              <div className="hh-col hh-gap-2">
                <PathPicker
                  mode="file"
                  value={localPkgPath}
                  onChange={setLocalPkgPath}
                  title="选择新版花花工具箱安装程序 (.exe)"
                  placeholder="选择或粘贴本机 / NAS 上的 HuahuaToolbox-Setup-*.exe 路径…"
                  filters={[{ name: "安装程序 (*.exe)", extensions: ["exe"] }]}
                  buttonLabel="选择安装包"
                />
                <div className="hh-row" style={{ justifyContent: "flex-end" }}>
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<ShieldCheck />}
                    loading={selectingLocal}
                    disabled={!localPkgPath.trim() || isDownloading || isVerifying}
                    onClick={handleSelectLocalPkg}
                  >
                    校验并准备更新
                  </Button>
                </div>
              </div>
            </Field>
          </div>
        </div>
      )}

      {/* 保留原有简洁运行环境摘要 */}
      <Panel title="运行环境摘要">
        <KeyValue
          items={[
            ["运行引擎", <code key="eng">{isRemote ? "云端服务" : "本机微内核"}</code>],
            ...(currentVersion ? [["当前版本", <code key="ver">v{currentVersion}</code>] as [string, any]] : []),
            ["运行形态", isRemote ? "云端网络服务器 (server)" : "本机离线微内核 (local)"],
            [
              "本机硬件机器码",
              <span key="mid" className="hh-row hh-gap-1">
                <code className="hh-selectable">{mid}</code>
                <IconButton
                  size="sm"
                  label="复制机器码"
                  onClick={async () => {
                    await copyText(mid);
                    toast.success("已复制本机机器码");
                  }}
                >
                  <Copy />
                </IconButton>
              </span>,
            ],
            ...(health?.dataDir && !isRemote
              ? [["本地数据目录", <code key="dir" className="hh-selectable">{health.dataDir}</code>] as [string, any]]
              : []),
          ]}
        />
      </Panel>
    </Dialog>
  );
}

/* ============================================================================
   3. LX Music Quick Modal (洛雪音乐 · 剪辑伴奏与专注白噪音电台)
   ============================================================================ */
interface StudioAudioTrack {
  id?: string;
  title?: string;
  name?: string;
  category?: string;
  mood?: string;
  kind?: string;
  durationSeconds?: number;
  streamUrl?: string;
  audioUrl?: string;
  url?: string;
}

function LxMusicDialog({ onClose }: { onClose: () => void }) {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const localBlobUrlRef = useRef<string | null>(null);

  const [tracks, setTracks] = useState<StudioAudioTrack[]>([]);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState("");
  const [nowPlaying, setNowPlaying] = useState<string>("");
  const [activeTrackKey, setActiveTrackKey] = useState<string>("");
  const [launchingNative, setLaunchingNative] = useState(false);

  const revokeLocalBlob = useCallback(() => {
    if (localBlobUrlRef.current) {
      URL.revokeObjectURL(localBlobUrlRef.current);
      localBlobUrlRef.current = null;
    }
  }, []);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const res = await api<{ items?: StudioAudioTrack[]; tracks?: StudioAudioTrack[] }>(
          "/api/v1/creation/audio-library"
        );
        if (!alive) return;
        setTracks(res?.items || res?.tracks || []);
      } catch {
        if (alive) setTracks([]);
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
      revokeLocalBlob();
    };
  }, [revokeLocalBlob]);

  const playLocalFiles = useCallback(
    (files: File[]) => {
      const f = files[0];
      if (!f) return;
      revokeLocalBlob();
      const objUrl = URL.createObjectURL(f);
      localBlobUrlRef.current = objUrl;
      setActiveTrackKey(`local:${f.name}`);
      setNowPlaying(`本地曲目：${f.name}`);
      const player = audioRef.current;
      if (player) {
        player.src = objUrl;
        player.play().catch(() => undefined);
      }
    },
    [revokeLocalBlob]
  );

  const [pickLocalFile, localFileInput] = useFilePicker(playLocalFiles, {
    accept: ".mp3,.wav,.flac,.ogg,.m4a",
  });

  const playStudioTrack = useCallback(
    (track: StudioAudioTrack, key: string) => {
      const rawUrl = track.streamUrl || track.audioUrl || track.url || "";
      const title = track.title || track.name || "未命名曲目";
      if (!rawUrl) {
        onClose();
        navigate("audio-library");
        return;
      }
      revokeLocalBlob();
      setActiveTrackKey(key);
      setNowPlaying(`工作室配乐：${title}`);
      const player = audioRef.current;
      if (player) {
        player.src = authMediaUrl(rawUrl);
        player.play().catch(() => undefined);
      }
    },
    [onClose, revokeLocalBlob]
  );

  const handleLaunchNativeLx = async () => {
    setLaunchingNative(true);
    try {
      const res = await api.post<{ launched?: boolean; message?: string }>(
        "/api/v1/creation/audio-library/launch-lxmusic"
      );
      if (res?.launched) {
        toast.success(res.message || "已唤起本机洛雪音乐客户端");
      } else {
        toast.info(res?.message || "当前电脑未安装独立洛雪音乐客户端，可直接使用内置播放器试听");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLaunchingNative(false);
    }
  };

  const filteredTracks = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return tracks;
    return tracks.filter((t) => {
      const hay = `${t.title || ""} ${t.name || ""} ${t.category || ""} ${t.mood || ""} ${t.kind || ""}`.toLowerCase();
      return hay.includes(q);
    });
  }, [tracks, query]);

  const serverMode = isServerMode();

  return (
    <Dialog
      open
      onClose={onClose}
      title="洛雪音乐 · 剪辑伴奏与专注电台"
      description="导入本机音频后台循环播放，或直接试听工作室精选配乐与音效库"
      icon={<Music />}
      size="lg"
      footerBetween
      footer={
        <>
          <Button
            variant="ghost"
            icon={<ExternalLink />}
            onClick={() => {
              onClose();
              navigate("audio-library");
            }}
          >
            打开完整音乐音效库
          </Button>
          <Button variant="primary" onClick={onClose}>
            关闭
          </Button>
        </>
      }
    >
      {localFileInput}

      <div className={s.lxPlayerCard}>
        <div className="hh-between hh-row-wrap">
          <div className="hh-row">
            <Headphones size={16} className="hh-accent" />
            <span className="hh-strong">内置高保真试听播放器</span>
          </div>
          <div className="hh-row-wrap">
            {!serverMode && (
              <Button
                size="sm"
                icon={<FolderOpen />}
                loading={launchingNative}
                onClick={handleLaunchNativeLx}
              >
                唤起本机客户端
              </Button>
            )}
            <Button size="sm" variant="primary" icon={<Upload />} onClick={pickLocalFile}>
              导入本地音乐
            </Button>
          </div>
        </div>

        <audio ref={audioRef} controls className={s.lxAudio} />

        <div className={s.lxNowPlaying}>
          <Disc3 />
          <span className="hh-ellipsis">
            {nowPlaying ? `正在播放 · ${nowPlaying}` : "当前待命：点击下方工作室曲目或导入本地 MP3/WAV/FLAC 文件即可播放"}
          </span>
        </div>
      </div>

      <Panel
        title={`工作室精选配乐与音效库（${filteredTracks.length}）`}
        actions={
          <SearchInput
            size="sm"
            value={query}
            onChange={setQuery}
            placeholder="搜索曲目或分类…"
            style={{ width: 200 }}
          />
        }
      >
        {loading ? (
          <LoadingBlock rows={4} label="正在加载工作室曲库" />
        ) : filteredTracks.length === 0 ? (
          <EmptyState
            compact
            title={query ? "没有匹配的曲目" : "曲库暂时为空"}
            description="可在「音乐音效库」工具中生成或上传更多配乐素材"
            action={
              <Button
                size="sm"
                onClick={() => {
                  onClose();
                  navigate("audio-library");
                }}
              >
                前往音乐音效库
              </Button>
            }
          />
        ) : (
          <div className={s.lxTrackList}>
            {filteredTracks.map((t, idx) => {
              const title = t.title || t.name || `曲目 #${idx + 1}`;
              const key = t.id || `${title}_${idx}`;
              const active = activeTrackKey === key;
              return (
                <div key={key} className={clsx(s.lxTrackRow, active && s.lxTrackRowActive)}>
                  <div className="hh-row hh-grow" style={{ minWidth: 0 }}>
                    <span className="hh-strong hh-ellipsis">{title}</span>
                    <Badge tone={active ? "accent" : "neutral"}>
                      {t.category || t.mood || t.kind || "BGM"}
                    </Badge>
                    {t.durationSeconds ? (
                      <span className="hh-xs hh-subtle hh-num">{fmtDuration(t.durationSeconds)}</span>
                    ) : null}
                  </div>
                  <Button
                    size="sm"
                    variant={active ? "primary" : "secondary"}
                    icon={<Play />}
                    onClick={() => playStudioTrack(t, key)}
                  >
                    播放
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </Panel>
    </Dialog>
  );
}

/* ============================================================================
   4. Film Quick Entry (跳转娱乐套件影视页)
   ============================================================================ */
function FilmRedirect({ onClose }: { onClose: () => void }) {
  useEffect(() => {
    navigate("entertainment-suite", { sub: { tab: "film" } });
    onClose();
  }, [onClose]);
  return null;
}

/* ============================================================================
   Root SystemDialogs Switcher
   ============================================================================ */
export function SystemDialogs() {
  const sheet = useUi((st) => st.sheet);
  const close = useUi((st) => st.closeSheet);

  if (!sheet) return null;
  switch (sheet.key) {
    case "announcement":
      return <AnnouncementDialog onClose={close} />;
    case "check-update":
      return <CheckUpdateDialog onClose={close} />;
    case "lx-music":
      return <LxMusicDialog onClose={close} />;
    case "film":
      return <FilmRedirect onClose={close} />;
    case "contact-us":
      return <ContactSupportDialog initialTab="contact" onClose={close} />;
    case "live-support":
      return <ContactSupportDialog initialTab="live" onClose={close} />;
    default:
      return null;
  }
}
