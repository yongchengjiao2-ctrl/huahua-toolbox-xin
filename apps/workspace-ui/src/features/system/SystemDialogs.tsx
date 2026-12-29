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
  HuahuaLogo,
  IconButton,
  Input,
  KeyValue,
  LoadingBlock,
  Panel,
  PathPicker,
  Progress,
  SearchInput,
  Switch,
  Textarea,
  confirm,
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

/** 从发布说明里取出「更新内容」列表（去掉校验信息等技术内容） */
function extractReleaseHighlights(notes: string): string[] {
  const lines = String(notes || "").split(/\r?\n/);
  const out: string[] = [];
  let inChecksum = false;
  for (const raw of lines) {
    const line = raw.trim();
    if (!line) continue;
    if (/^#+\s*/.test(line)) {
      inChecksum = /SHA|校验/i.test(line);
      continue;
    }
    if (inChecksum) continue;
    const item = line.replace(/^[-*•]\s*/, "").trim();
    if (item && !/^`?[A-Za-z0-9._-]+\.(exe|zip)`?:/.test(item)) out.push(item);
  }
  return out;
}

function CheckUpdateDialog({ onClose }: { onClose: () => void }) {
  const sessionHealth = useSession((st) => st.health);
  const status = useUpdaterStore((st) => st.status);
  const checking = useUpdaterStore((st) => st.checking);
  const fetchStatus = useUpdaterStore((st) => st.fetchStatus);
  const checkNow = useUpdaterStore((st) => st.checkNow);
  const downloadAndInstallNow = useUpdaterStore((st) => st.downloadAndInstallNow);
  const pauseDownload = useUpdaterStore((st) => st.pauseDownload);
  const cancelDownload = useUpdaterStore((st) => st.cancelDownload);
  const snoozeVersion = useUpdaterStore((st) => st.snoozeVersion);

  useEffect(() => {
    let alive = true;
    void (async () => {
      const st = await fetchStatus();
      if (!alive) return;
      if (!st || st.state === "idle" || st.state === "unconfigured" || st.state === "error") {
        void checkNow({ silent: true });
      }
    })();
    return () => {
      alive = false;
    };
  }, [fetchStatus, checkNow]);

  const currentVersion = status?.currentVersion || sessionHealth?.version || "";
  const state = status?.state || "idle";
  const release = status?.release || null;
  const hasUpdate = Boolean(status?.hasUpdate && release?.version);
  const isDownloading = state === "downloading" || state === "verifying";
  const isInstalling = state === "ready_to_install" || state === "installing";
  const isChecking = checking || state === "checking";
  const highlights = useMemo(() => extractReleaseHighlights(release?.releaseNotes || ""), [release?.releaseNotes]);

  const handleLater = async () => {
    const ok = await confirm({
      title: "确定暂不更新吗？",
      message: `新版本 v${release?.version} 修复了问题并带来新功能，建议现在更新。更新只需一两分钟，作品和数据都会保留。`,
      confirmText: "确定不更新",
      cancelText: "现在更新",
    });
    if (ok) {
      snoozeVersion(release?.version || "");
      onClose();
    } else {
      void downloadAndInstallNow();
    }
  };

  let headline = "正在检查更新…";
  if (!isChecking) {
    if (hasUpdate) headline = `${release?.mandatory ? "需要更新到" : "发现新版本"} v${release?.version}`;
    else if (state === "error") headline = "暂时无法检查更新";
    else headline = "已是最新版本";
  }
  if (state === "paused") headline = "下载已暂停";
  if (isDownloading) headline = `正在下载 v${release?.version}`;
  if (isInstalling) headline = "下载完成，正在打开新版本…";

  return (
    <Dialog
      open
      onClose={hasUpdate && release?.mandatory ? () => {} : hasUpdate && !isDownloading && !isInstalling ? () => void handleLater() : onClose}
      title="软件更新"
      icon={<RefreshCw />}
      size="sm"
      footer={
        hasUpdate && !isInstalling ? (
          isDownloading ? (
            <>
              {state === "downloading" && release?.sha256 && release.fileSizeBytes > 0 && <Button onClick={() => void pauseDownload()}>暂停</Button>}
              <Button onClick={() => void cancelDownload()}>取消下载</Button>
            </>
          ) : (
            <>
              {state === "paused" && <Button onClick={() => void cancelDownload()}>取消下载</Button>}
              {!release?.mandatory && <Button onClick={() => void handleLater()}>暂不更新</Button>}
              <Button variant="primary" icon={<Download />} onClick={() => void downloadAndInstallNow()}>
                {state === "paused" ? "继续下载" : "立即更新"}
              </Button>
            </>
          )
        ) : (
          <>
            <Button icon={<RefreshCw />} loading={isChecking} onClick={() => void checkNow({ silent: false })}>
              检查更新
            </Button>
            <Button variant="primary" onClick={onClose}>
              好的
            </Button>
          </>
        )
      }
    >
      <div className={s.updHero}>
        <HuahuaLogo size={56} />
        <div className={s.updHeroText}>
          <div className={s.updHeadline}>{headline}</div>
          <div className={s.updVersionRow}>
            当前版本 <b>v{currentVersion || "—"}</b>
            {hasUpdate && (
              <>
                <span className={s.updArrow}>→</span>
                <b className={s.updNew}>v{release?.version}</b>
              </>
            )}
          </div>
        </div>
      </div>

      {(isDownloading || state === "paused") && (
        <div className={s.updProgress}>
          {status?.transfer?.deltaTotal ? (
            <span>{status.transfer.deltaBytes === status.transfer.deltaTotal
              ? "正在合并差量包并校验安装文件…"
              : `差量更新 · 已下载 ${((status.transfer.deltaBytes || 0) / 1048576).toFixed(1)} / ${(status.transfer.deltaTotal / 1048576).toFixed(1)} MB`}</span>
          ) : status?.transfer?.source && (
            <span>{status.transfer.source === "mirror" ? "GitHub 镜像" : "更新服务器"}
              {status.transfer.reusedBytes > 0 && ` · 已复用 ${(status.transfer.reusedBytes / 1048576).toFixed(1)} MB`}
              {status.transfer.switches > 0 && ` · 切换 ${status.transfer.switches} 次`}
            </span>
          )}
          <Progress value={status?.percent || 0} />
          <div className={s.updProgressMeta}>
            <span>{Math.round(status?.percent || 0)}%</span>
            {status && status.speedBytesPerSec > 0 && (
              <span>
                {formatSpeed(status.speedBytesPerSec)} · {formatEta(status.etaSeconds)}
              </span>
            )}
          </div>
        </div>
      )}

      {hasUpdate && highlights.length > 0 && (
        <div className={s.updNotes}>
          <div className={s.updNotesTitle}>更新内容</div>
          <ul>
            {highlights.slice(0, 12).map((h, i) => (
              <li key={i}>{h}</li>
            ))}
          </ul>
        </div>
      )}

      {state === "error" && !hasUpdate && (
        <div className={s.updError}>{status?.errorMessage || "网络不通，请稍后再试"}</div>
      )}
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
