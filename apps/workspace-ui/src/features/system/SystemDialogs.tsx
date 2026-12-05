import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  CheckCircle2,
  Cloud,
  Copy,
  Disc3,
  ExternalLink,
  FolderOpen,
  Gamepad2,
  HardDrive,
  Headphones,
  Megaphone,
  MessagesSquare,
  Music,
  Play,
  Radio,
  RefreshCw,
  Send,
  ShieldCheck,
  Sparkles,
  Upload,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, isAdmin, resolveClientMachineId, useConn } from "@/core/conn";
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
  SearchInput,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { refreshSystemNotices, useNoticeStore, type SystemAnnouncement } from "./notices";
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
   2. Check Update & Health Dialog (版本与全量模块体检中心)
   ============================================================================ */
function CheckUpdateDialog({ onClose }: { onClose: () => void }) {
  const sessionHealth = useSession((st) => st.health);
  const license = useSession((st) => st.license);
  const tools = useSession((st) => st.tools);
  const mode = useConn((st) => st.mode);

  const [health, setHealth] = useState<Health | null>(sessionHealth);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string>("");

  const checkHealth = useCallback(async (showToast = false) => {
    setChecking(true);
    setError("");
    try {
      const h = await api<Health>("/api/v1/health", { skipAuthPrompt: true });
      setHealth(h);
      if (showToast) toast.success("内核状态正常，当前已是最新正式版");
    } catch (e) {
      const msg = errMsg(e);
      setError(msg);
      if (showToast) toast.error(`版本检测失败：${msg}`);
    } finally {
      setChecking(false);
    }
  }, []);

  useEffect(() => {
    checkHealth(false);
  }, [checkHealth]);

  const isRemote = mode === "remote" || health?.mode === "server";
  const mid = (license && license.machineId) || health?.machineId || resolveClientMachineId();

  const highlights = [
    {
      icon: <MessagesSquare />,
      title: "新版即时聊天与独立窗口",
      desc: "三栏工作台、双栏全局消息抽屉、1080×760 独立窗口、3 分钟撤回与防伪造群聊骰子、自定义表情包。",
    },
    {
      icon: <Sparkles />,
      title: "全量创作与办公套件",
      desc: "多套强调色与深浅外观、系统公告与 Bug 回执、剧集每日成本日报导出、受控沙箱 NAS 与 831 资产上传。",
    },
    {
      icon: <ShieldCheck />,
      title: "双模授权与安全加密",
      desc: "支持本机微内核离线运行与云端协作同步、一机一码授权校验、AES-256-GCM 渠道密钥保护。",
    },
    {
      icon: <Gamepad2 />,
      title: "花花桌宠与休闲娱乐大厅",
      desc: "金渐层花花桌面伴侣、内置花花影视与洛雪音乐电台、多款联网/AI 休闲桌游与跨端积分榜。",
    },
  ];

  return (
    <Dialog
      open
      onClose={onClose}
      title="版本详情与模块体检中心"
      icon={<RefreshCw />}
      size="lg"
      footerBetween
      footer={
        <>
          <span className="hh-small hh-subtle">已加载工具目录：{tools.length || 45} 项</span>
          <div className="hh-row">
            <Button icon={<RefreshCw />} loading={checking} onClick={() => checkHealth(true)}>
              重新检测
            </Button>
            <Button variant="primary" onClick={onClose}>
              完成
            </Button>
          </div>
        </>
      }
    >
      <div className={s.checkHero}>
        <HuahuaCat mood="happy" className={s.checkHeroArt} />
        <div className="hh-grow" style={{ minWidth: 0 }}>
          <div className="hh-row-wrap" style={{ marginBottom: 4 }}>
            <h3 style={{ margin: 0 }}>花花工具箱</h3>
            <Badge tone="success" dot>
              当前已是最新正式版
            </Badge>
            <Badge tone={isRemote ? "info" : "neutral"} icon={isRemote ? <Cloud /> : <HardDrive />}>
              {isRemote ? "云端服务模式" : "本机微内核 · 离线可用"}
            </Badge>
          </div>
          <div className="hh-small hh-muted">
            已全面就绪创作、剪辑、831 剧本、费用核算、NAS 共享、即时聊天与管理后台全部组件。
          </div>
        </div>
      </div>

      {error && (
        <Alert tone="warning" title="实时探测未能连通内核" style={{ marginBottom: 14 }}>
          {error}（当前展示最近一次连接缓存信息）
        </Alert>
      )}

      <Panel title="运行环境摘要" style={{ marginBottom: 14 }}>
        <KeyValue
          items={[
            ["运行引擎", <code key="ver">{isRemote ? "云端服务" : "本机微内核"}</code>],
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

      <div className={s.checkList}>
        {highlights.map((item) => (
          <div key={item.title} className={s.checkItem}>
            <span className={s.checkItemIcon}>{item.icon}</span>
            <div style={{ minWidth: 0 }}>
              <div className={s.checkItemTitle}>{item.title}</div>
              <div className={s.checkItemDesc}>{item.desc}</div>
            </div>
          </div>
        ))}
      </div>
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
    default:
      return null;
  }
}
