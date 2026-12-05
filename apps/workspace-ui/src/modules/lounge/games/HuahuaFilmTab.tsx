import { useCallback, useEffect, useRef, useState } from "react";
import { Clapperboard, Clock, Film, PictureInPicture2, Play, RefreshCw, Sparkles } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtDuration } from "@/core/format";
import { useAsync } from "@/core/hooks";
import {
  Badge,
  Button,
  Divider,
  EmptyState,
  ErrorState,
  Input,
  ListItem,
  LoadingBlock,
  Panel,
  Select,
  toast,
} from "@/ui";
import type { FilmWatchProgress, SandboxFile } from "./types";
import s from "../EntertainmentSuite.module.css";

const RATE_OPTIONS = [
  { value: "0.75", label: "0.75x 慢速审看" },
  { value: "1", label: "1.0x 原速" },
  { value: "1.25", label: "1.25x 倍速" },
  { value: "1.5", label: "1.5x 倍速" },
  { value: "2", label: "2.0x 极速" },
];

export function HuahuaFilmTab() {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const lastSavedRef = useRef<number>(0);
  const pendingSeekRef = useRef<{ posSec: number; rate: number } | null>(null);

  const [activeKey, setActiveKey] = useState("");
  const [activeTitle, setActiveTitle] = useState("");
  const [activeUrl, setActiveUrl] = useState("");
  const [playbackRate, setPlaybackRate] = useState("1");
  const [customStream, setCustomStream] = useState("");
  const [seeding, setSeeding] = useState(false);

  const { data, error, loading, reload } = useAsync(async () => {
    const [filmRes, sbRes] = await Promise.all([
      api<{ history?: FilmWatchProgress[] }>("/api/v1/ecosystem/film/progress"),
      api<{ files?: SandboxFile[] }>("/api/v1/sandbox/files").catch(() => ({ files: [] as SandboxFile[] })),
    ]);
    return {
      history: filmRes.history || [],
      videos: (sbRes.files || []).filter((f) => f.kind === "video"),
    };
  }, []);

  const videos = data?.videos || [];
  const history = data?.history || [];

  // 首次自动载入第一条沙箱样片
  useEffect(() => {
    if (!activeUrl && videos.length > 0) {
      setActiveUrl(authMediaUrl(videos[0].streamUrl));
      setActiveKey(videos[0].displayPath);
      setActiveTitle(videos[0].name);
    }
  }, [activeUrl, videos]);

  // 离开时停止播放
  useEffect(() => {
    return () => {
      const v = videoRef.current;
      if (v) {
        try {
          v.pause();
        } catch {
          /* ignore */
        }
      }
    };
  }, []);

  const saveProgressNow = useCallback(
    (force = false) => {
      const v = videoRef.current;
      if (!v || !activeKey) return;
      const now = Date.now();
      if (!force && now - lastSavedRef.current < 3500) return;
      lastSavedRef.current = now;
      api("/api/v1/ecosystem/film/progress", {
        method: "POST",
        body: {
          videoKey: activeKey,
          title: activeTitle || activeKey,
          positionSec: v.currentTime || 0,
          durationSec: Number.isFinite(v.duration) ? v.duration : 0,
          playbackRate: v.playbackRate || 1,
        },
      })
        .then(() => {
          if (force) reload({ silent: true });
        })
        .catch(() => {
          /* 静默保存 */
        });
    },
    [activeKey, activeTitle, reload]
  );

  const handleRateChange = (val: string) => {
    setPlaybackRate(val);
    if (videoRef.current) {
      videoRef.current.playbackRate = Number(val || 1);
    }
  };

  const handlePiP = async () => {
    const v = videoRef.current as (HTMLVideoElement & { requestPictureInPicture?: () => Promise<any> }) | null;
    if (!v) return;
    try {
      if (document.pictureInPictureElement) {
        await document.exitPictureInPicture();
      } else if (v.requestPictureInPicture) {
        await v.requestPictureInPicture();
      } else {
        toast.info("当前浏览器环境暂不支持画中画模式");
      }
    } catch (e) {
      toast.warning("画中画提示：" + errMsg(e));
    }
  };

  const handleSeedSandbox = async () => {
    setSeeding(true);
    try {
      await api("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
      toast.success("已在专属沙箱生成标准演示样片");
      const fresh = await reload();
      const firstVid = fresh?.videos?.[0];
      if (firstVid) {
        setActiveKey(firstVid.displayPath);
        setActiveTitle(firstVid.name);
        setActiveUrl(authMediaUrl(firstVid.streamUrl));
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSeeding(false);
    }
  };

  const playSandbox = (v: SandboxFile) => {
    pendingSeekRef.current = null;
    setActiveKey(v.displayPath);
    setActiveTitle(v.name);
    setActiveUrl(authMediaUrl(v.streamUrl));
  };

  const loadCustomStream = () => {
    const url = customStream.trim();
    if (!url) {
      toast.warning("请输入 MP4 / WebM 视频地址");
      return;
    }
    pendingSeekRef.current = null;
    setActiveKey(url);
    setActiveTitle("外部流媒体片源");
    setActiveUrl(url);
  };

  const resumeFromHistory = (h: FilmWatchProgress) => {
    const url = /^https?:\/\//i.test(h.videoKey)
      ? h.videoKey
      : authMediaUrl(`/api/v1/sandbox/media?path=${encodeURIComponent(h.videoKey)}`);
    const targetPos = Number(h.positionSec || 0);
    const targetRate = Number(h.playbackRate || 1);
    setPlaybackRate(String(targetRate));
    if (url === activeUrl && videoRef.current) {
      videoRef.current.currentTime = targetPos;
      videoRef.current.playbackRate = targetRate;
      videoRef.current.play().catch(() => {});
      return;
    }
    pendingSeekRef.current = { posSec: targetPos, rate: targetRate };
    setActiveKey(h.videoKey);
    setActiveTitle(h.title || h.videoKey);
    setActiveUrl(url);
  };

  const handleLoadedMetadata = () => {
    const v = videoRef.current;
    if (!v) return;
    if (pendingSeekRef.current) {
      const { posSec, rate } = pendingSeekRef.current;
      pendingSeekRef.current = null;
      v.currentTime = posSec;
      v.playbackRate = rate;
      v.play().catch(() => {});
    } else {
      v.playbackRate = Number(playbackRate || 1);
    }
  };

  return (
    <div className={s.splitTwo}>
      <Panel
        title={activeTitle || "成片样片放映室"}
        subtitle="支持倍速审看、画中画（PiP）与服务端自动断点续播记忆"
        icon={<Film size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Select
              size="sm"
              value={playbackRate}
              options={RATE_OPTIONS}
              onChange={(e) => handleRateChange(e.target.value)}
              aria-label="播放倍速"
            />
            <Button size="sm" icon={<PictureInPicture2 />} onClick={handlePiP} disabled={!activeUrl}>
              画中画
            </Button>
            <Button size="sm" icon={<Sparkles />} loading={seeding} onClick={handleSeedSandbox}>
              载入沙箱样片
            </Button>
          </div>
        }
      >
        <div className="hh-col hh-gap-3">
          {activeUrl ? (
            <video
              ref={videoRef}
              src={activeUrl}
              controls
              className={s.videoPlayer}
              onLoadedMetadata={handleLoadedMetadata}
              onTimeUpdate={() => saveProgressNow(false)}
              onPause={() => saveProgressNow(true)}
              onEnded={() => saveProgressNow(true)}
            />
          ) : (
            <div className={s.videoEmpty}>
              <Clapperboard size={28} />
              <div className="hh-strong">尚未加载视频片源</div>
              <div className="hh-small hh-subtle">点击右上角「载入沙箱样片」，或在下方输入 MP4 / WebM 流媒体地址</div>
            </div>
          )}

          <div className="hh-row hh-gap-2">
            <Input
              className="hh-grow"
              value={customStream}
              placeholder="输入 MP4 / WebM 流媒体地址或从右侧选择沙箱视频…"
              onChange={(e) => setCustomStream(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") loadCustomStream();
              }}
            />
            <Button variant="primary" size="sm" icon={<Play />} onClick={loadCustomStream}>
              加载播放
            </Button>
          </div>
        </div>
      </Panel>

      <Panel
        title="片源与断点续播"
        icon={<Clock size={15} />}
        actions={
          <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
            刷新
          </Button>
        }
      >
        {loading && !data ? (
          <LoadingBlock rows={4} label="加载片源与观影记录" />
        ) : error ? (
          <ErrorState error={error} onRetry={() => reload()} />
        ) : (
          <div className="hh-col hh-gap-3">
            <div>
              <div className="hh-small hh-muted" style={{ marginBottom: 8 }}>
                沙箱片源（{videos.length}）
              </div>
              {videos.length > 0 ? (
                <div className={s.chipList}>
                  {videos.map((v) => (
                    <Button
                      key={v.displayPath}
                      size="sm"
                      variant={activeKey === v.displayPath ? "soft" : "secondary"}
                      icon={<Film />}
                      onClick={() => playSandbox(v)}
                    >
                      {v.name}
                    </Button>
                  ))}
                </div>
              ) : (
                <div className="hh-small hh-subtle">暂无沙箱视频，可点击左侧「载入沙箱样片」生成演示视频</div>
              )}
            </div>

            <Divider label="上次观看进度（点击断点续播）" />

            {history.length === 0 ? (
              <EmptyState compact icon={<Clock />} title="暂无观影记忆" description="播放视频时会自动保存进度与倍速" />
            ) : (
              <div className="hh-col hh-gap-1">
                {history.map((h) => (
                  <ListItem
                    key={h.videoKey}
                    active={activeKey === h.videoKey}
                    title={h.title || h.videoKey}
                    subtitle={`记忆位置 ${fmtDuration(h.positionSec)} / ${fmtDuration(h.durationSec || 0)} · 倍速 ${h.playbackRate || 1}x`}
                    trailing={<Badge tone="accent">续播</Badge>}
                    onClick={() => resumeFromHistory(h)}
                  />
                ))}
              </div>
            )}
          </div>
        )}
      </Panel>
    </div>
  );
}
