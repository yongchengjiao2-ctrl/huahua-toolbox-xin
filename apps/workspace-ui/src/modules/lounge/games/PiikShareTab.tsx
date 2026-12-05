import { useCallback, useEffect, useRef, useState } from "react";
import { Cast, MonitorPlay, Plus, Radio, RefreshCw, Square, Users } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { buildWsUrl } from "@/core/conn";
import { useAsync } from "@/core/hooks";
import { Badge, Button, ErrorState, Input, Panel, Select, toast } from "@/ui";
import type { PiikPeer, PiikRoomInfo } from "./types";
import s from "../EntertainmentSuite.module.css";

type ShareMode = "" | "display" | "demo";

export function PiikShareTab() {
  const wsRef = useRef<WebSocket | null>(null);
  const captureStreamRef = useRef<MediaStream | null>(null);
  const broadcastTimerRef = useRef<number | null>(null);
  const localVideoRef = useRef<HTMLVideoElement | null>(null);

  const [activeRoomId, setActiveRoomId] = useState("piik-studio-main");
  const [newRoomTitle, setNewRoomTitle] = useState("");
  const [creating, setCreating] = useState(false);

  const [wsState, setWsState] = useState<"connecting" | "open" | "closed">("connecting");
  const [peers, setPeers] = useState<PiikPeer[]>([]);
  const [sharingMode, setSharingMode] = useState<ShareMode>("");
  const [remoteFrame, setRemoteFrame] = useState<string>("");
  const [statusHint, setStatusHint] = useState(
    "正在接入 Piik 实时信令房间，发起桌面共享或演播信号后，同房间成员可低延迟同步查看画面"
  );

  const { data, error, loading, reload } = useAsync<{ rooms?: PiikRoomInfo[] }>(
    () => api<{ rooms?: PiikRoomInfo[] }>("/api/v1/ecosystem/piik/rooms"),
    []
  );
  const rooms = data?.rooms || [];

  const stopBroadcast = useCallback((notifyRoom = true) => {
    if (broadcastTimerRef.current !== null) {
      window.clearInterval(broadcastTimerRef.current);
      broadcastTimerRef.current = null;
    }
    if (captureStreamRef.current) {
      try {
        captureStreamRef.current.getTracks().forEach((t) => t.stop());
      } catch {
        /* ignore */
      }
      captureStreamRef.current = null;
    }
    if (localVideoRef.current) {
      localVideoRef.current.srcObject = null;
    }
    setSharingMode("");
    if (notifyRoom && wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
      try {
        wsRef.current.send(JSON.stringify({ type: "stop_share" }));
      } catch {
        /* ignore */
      }
    }
  }, []);

  // 连接当前 Piik 房间 WebSocket；切换房间或离开页面时彻底停止采集与连接
  useEffect(() => {
    stopBroadcast(false);
    setWsState("connecting");
    setRemoteFrame("");
    setStatusHint("正在接入 Piik 实时信令房间…");

    const sock = new WebSocket(buildWsUrl(`/ws/piik?roomId=${encodeURIComponent(activeRoomId)}`));
    wsRef.current = sock;

    sock.onopen = () => {
      if (wsRef.current !== sock) return;
      setWsState("open");
      setStatusHint("已接入 Piik 实时信令房间（发起桌面共享或演播信号后，同房间所有客户端低延迟同步画面）");
    };

    sock.onmessage = (ev) => {
      if (wsRef.current !== sock) return;
      try {
        const msg = JSON.parse(String(ev.data || "{}"));
        if (msg.type === "piik_welcome" || msg.type === "piik_peers") {
          setPeers(Array.isArray(msg.peers) ? msg.peers : []);
        } else if (msg.type === "screen_frame" && msg.dataUrl) {
          setRemoteFrame(String(msg.dataUrl));
          setStatusHint(`正在接收 ${msg.senderName || "成员"} 的实时共享画面`);
        } else if (msg.type === "stop_share") {
          setRemoteFrame("");
          setStatusHint(`${msg.senderName || "成员"} 已停止屏幕共享`);
        }
      } catch {
        /* ignore */
      }
    };

    sock.onerror = () => {
      if (wsRef.current !== sock) return;
      setWsState("closed");
    };

    sock.onclose = () => {
      if (wsRef.current !== sock) return;
      setWsState("closed");
    };

    return () => {
      stopBroadcast(true);
      wsRef.current = null;
      sock.onopen = null;
      sock.onmessage = null;
      sock.onerror = null;
      sock.onclose = null;
      try {
        sock.close();
      } catch {
        /* ignore */
      }
    };
  }, [activeRoomId, stopBroadcast]);

  const handleCreateRoom = async () => {
    setCreating(true);
    try {
      const title = newRoomTitle.trim() || "审片同步共享室";
      const res = await api<{ room?: PiikRoomInfo }>("/api/v1/ecosystem/piik/rooms", {
        method: "POST",
        body: { title },
      });
      setNewRoomTitle("");
      await reload({ silent: true });
      if (res.room?.roomId) {
        setActiveRoomId(res.room.roomId);
      }
      toast.success(`已创建并进入共享室「${title}」`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const startDemoStream = useCallback(() => {
    stopBroadcast(false);
    const offCv = document.createElement("canvas");
    offCv.width = 640;
    offCv.height = 360;
    const ctx = offCv.getContext("2d");
    if (!ctx) return;

    let tick = 0;
    setSharingMode("demo");
    setStatusHint("正在向房间广播演播测试信号");

    broadcastTimerRef.current = window.setInterval(() => {
      tick++;
      ctx.fillStyle = "#121117";
      ctx.fillRect(0, 0, 640, 360);
      ctx.fillStyle = "#f4b04a";
      ctx.fillRect(40 + ((tick * 14) % 480), 148, 112, 72);
      ctx.fillStyle = "#f6f1e7";
      ctx.font = "bold 20px Microsoft YaHei UI, sans-serif";
      ctx.fillText(`Piik 实时审片共享信号 · 帧 #${tick} · ${new Date().toLocaleTimeString()}`, 36, 76);

      const dataUrl = offCv.toDataURL("image/jpeg", 0.7);
      setRemoteFrame(dataUrl);
      if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(JSON.stringify({ type: "screen_frame", dataUrl }));
      }
    }, 300);

    toast.success("已启动 Piik 实时帧同步演播流");
  }, [stopBroadcast]);

  const startDisplayCapture = useCallback(async () => {
    try {
      if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia) {
        toast.info("当前窗口环境不支持屏幕捕获，已自动开启演播测试信号");
        startDemoStream();
        return;
      }
      stopBroadcast(false);
      const stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: 10 },
        audio: false,
      });
      captureStreamRef.current = stream;
      setSharingMode("display");
      setRemoteFrame("");
      setStatusHint("正在向同房间成员实时广播你的桌面画面");

      const vid = localVideoRef.current;
      if (vid) {
        vid.srcObject = stream;
      }

      // 监听系统级停止共享按钮
      stream.getVideoTracks().forEach((track) => {
        track.onended = () => {
          stopBroadcast(true);
          setStatusHint("桌面共享已结束");
        };
      });

      const offCv = document.createElement("canvas");
      offCv.width = 640;
      offCv.height = 360;
      const offCtx = offCv.getContext("2d");

      broadcastTimerRef.current = window.setInterval(() => {
        const v = localVideoRef.current;
        if (!v || !offCtx || v.readyState < 2 || !wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
        offCtx.drawImage(v, 0, 0, offCv.width, offCv.height);
        const dataUrl = offCv.toDataURL("image/jpeg", 0.58);
        wsRef.current.send(JSON.stringify({ type: "screen_frame", dataUrl }));
      }, 280);

      toast.success("正在向同房间成员实时广播桌面画面");
    } catch (e) {
      toast.warning("屏幕捕获取消或受限：" + errMsg(e));
    }
  }, [startDemoStream, stopBroadcast]);

  const roomOptions =
    rooms.length > 0
      ? rooms.map((r) => ({
          value: r.roomId,
          label: `${r.title} (${r.onlinePeers} 人)`,
        }))
      : [{ value: "piik-studio-main", label: "主审片共享室 (piik-studio-main)" }];

  return (
    <div className="hh-col hh-gap-4">
      {error && <ErrorState error={error} onRetry={() => reload()} />}

      <Panel
        title="Piik 局域网 / 团队低延迟屏幕共享"
        subtitle="基于实时信令房间低延迟同步画面，适用于局域网审片与协作演示"
        icon={<Cast size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone={wsState === "open" ? "success" : wsState === "connecting" ? "warning" : "danger"} dot>
              {wsState === "open" ? `在线成员 ${peers.length} 人` : wsState === "connecting" ? "连接中…" : "连接已断开"}
            </Badge>
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => reload()} disabled={loading}>
              刷新房间
            </Button>
          </div>
        }
      >
        <div className="hh-row-wrap hh-between hh-gap-3">
          <div className="hh-row-wrap hh-gap-2">
            <Select
              size="sm"
              value={activeRoomId}
              options={roomOptions}
              onChange={(e) => setActiveRoomId(e.target.value)}
              style={{ minWidth: 220 }}
              aria-label="选择 Piik 共享房间"
            />
            <Input
              size="sm"
              value={newRoomTitle}
              placeholder="新建共享房间名…"
              style={{ width: 170 }}
              onChange={(e) => setNewRoomTitle(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") handleCreateRoom();
              }}
            />
            <Button size="sm" icon={<Plus />} loading={creating} onClick={handleCreateRoom}>
              创建房间
            </Button>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            {sharingMode ? (
              <Button
                size="sm"
                variant="danger"
                icon={<Square />}
                onClick={() => {
                  stopBroadcast(true);
                  setRemoteFrame("");
                  setStatusHint("已停止共享");
                  toast.info("已停止屏幕共享");
                }}
              >
                停止共享
              </Button>
            ) : (
              <>
                <Button size="sm" icon={<Radio />} onClick={startDemoStream}>
                  发送演播测试信号
                </Button>
                <Button size="sm" variant="primary" icon={<MonitorPlay />} onClick={startDisplayCapture}>
                  共享我的屏幕
                </Button>
              </>
            )}
          </div>
        </div>

        {peers.length > 0 && (
          <div className="hh-row-wrap hh-gap-1" style={{ marginTop: 10 }}>
            <span className="hh-xs hh-subtle hh-row hh-gap-1">
              <Users size={12} />
              房间成员：
            </span>
            {peers.map((p) => (
              <Badge key={p.peerId} tone="neutral">
                {p.displayName || p.userId}
              </Badge>
            ))}
          </div>
        )}
      </Panel>

      <div className={s.piikStage}>
        <div className="hh-small hh-muted">{statusHint}</div>
        <video
          ref={localVideoRef}
          autoPlay
          muted
          playsInline
          className={s.piikMedia}
          style={{ display: sharingMode === "display" ? "block" : "none" }}
        />
        {remoteFrame && sharingMode !== "display" && (
          <img src={remoteFrame} alt="Piik 实时共享画面" className={s.piikMedia} />
        )}
      </div>
    </div>
  );
}
