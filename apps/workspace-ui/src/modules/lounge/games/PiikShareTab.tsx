import { useCallback, useEffect, useRef, useState } from "react";
import {
  Cast,
  Copy,
  ExternalLink,
  FolderOpen,
  MonitorPlay,
  Network,
  Play,
  Plus,
  QrCode,
  Radio,
  RefreshCw,
  Square,
  Users,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { buildWsUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { copyText } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Alert, Badge, Button, Card, ErrorState, Input, Panel, Select, toast } from "@/ui";
import type { PiikLANStatus, PiikPeer, PiikRoomInfo } from "./types";
import s from "../EntertainmentSuite.module.css";

type ShareMode = "" | "display" | "demo";

export function PiikShareTab() {
  const inShell = isInDesktopShell();
  const wsRef = useRef<WebSocket | null>(null);
  const captureStreamRef = useRef<MediaStream | null>(null);
  const broadcastTimerRef = useRef<number | null>(null);
  const localVideoRef = useRef<HTMLVideoElement | null>(null);

  // =========================================================================
  // 1. 105MB Real Piik LAN Screen & File Sharing Service (tools\piik\piik-app.exe)
  // =========================================================================
  const [selectedLanIp, setSelectedLanIp] = useState("");
  const [lanPort, setLanPort] = useState("18787");
  const [lanBusy, setLanBusy] = useState(false);
  const [inviteUrl, setInviteUrl] = useState("");

  const {
    data: lanData,
    loading: lanLoading,
    reload: reloadLan,
  } = useAsync<{ piik?: PiikLANStatus }>(
    () =>
      api<{ piik?: PiikLANStatus }>("/api/v1/ecosystem/piik/lan/status").catch(() => ({
        piik: undefined,
      })),
    []
  );

  const piikLan = lanData?.piik;
  const lanInterfaces = piikLan?.interfaces || [];

  useEffect(() => {
    if (!selectedLanIp && piikLan?.preferredAddress) {
      setSelectedLanIp(piikLan.preferredAddress);
    } else if (piikLan?.running && piikLan.lanAddress) {
      setSelectedLanIp(piikLan.lanAddress);
      setLanPort(String(piikLan.port || 18787));
    }
  }, [piikLan?.preferredAddress, piikLan?.running, piikLan?.lanAddress, piikLan?.port, selectedLanIp]);

  const effectiveLanIp = selectedLanIp || piikLan?.preferredAddress || "";
  const effectivePort = Math.max(1024, Math.min(65535, Number(lanPort) || 18787));
  const effectiveLanUrl = effectiveLanIp ? `http://${effectiveLanIp}:${effectivePort}` : "";
  const effectiveHostUrl = `http://127.0.0.1:${effectivePort}/?lang=zh-CN#piik-client=1`;
  const qrSrc = effectiveLanUrl
    ? `/api/v1/ecosystem/piik/lan/qr?url=${encodeURIComponent(effectiveLanUrl)}`
    : "";

  const handleStartPiikLan = async () => {
    if (!effectiveLanIp) {
      toast.error("未检测到可用的私网 IPv4 网卡（192.168.x.x / 10.x.x.x / 172.16-31.x.x），请检查局域网连接");
      return;
    }
    setLanBusy(true);
    try {
      const res = await api<{ ok?: boolean; piik?: PiikLANStatus }>("/api/v1/ecosystem/piik/lan/start", {
        method: "POST",
        body: { lanAddress: effectiveLanIp, port: effectivePort },
      });
      toast.success(`Piik 真局域网服务已启动：${res?.piik?.lanUrl || effectiveLanUrl}`);
      reloadLan({ silent: true });
    } catch (e) {
      toast.error("启动 Piik 局域网服务失败：" + errMsg(e));
    } finally {
      setLanBusy(false);
    }
  };

  const handleStopPiikLan = async () => {
    setLanBusy(true);
    try {
      await api("/api/v1/ecosystem/piik/lan/stop", { method: "POST", body: {} });
      toast.info("已停止 Piik 局域网屏幕共享进程");
      reloadLan({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLanBusy(false);
    }
  };

  const handleOpenInvite = () => {
    const raw = inviteUrl.trim();
    if (!/^https?:\/\//i.test(raw)) {
      toast.warning("请输入完整的 http:// 或 https:// 局域网邀请链接");
      return;
    }
    try {
      const u = new URL(raw);
      if (u.hostname === "127.0.0.1" || u.hostname === "localhost" || u.hostname === "::1") {
        toast.warning("该链接指向 127.0.0.1/localhost，仅本机可用！请向分享者索取 192.168.x.x / 10.x.x.x 局域网直连地址。");
        return;
      }
      window.open(u.toString(), "_blank", "noopener,noreferrer");
    } catch {
      toast.error("邀请链接格式无效");
    }
  };

  // =========================================================================
  // 2. Fallback WebSocket Signaling Room (Preserved for Browser / Cross-Room Preview)
  // =========================================================================
  const [activeRoomId, setActiveRoomId] = useState("piik-studio-main");
  const [newRoomTitle, setNewRoomTitle] = useState("");
  const [creating, setCreating] = useState(false);
  const [wsState, setWsState] = useState<"connecting" | "open" | "closed">("connecting");
  const [peers, setPeers] = useState<PiikPeer[]>([]);
  const [sharingMode, setSharingMode] = useState<ShareMode>("");
  const [remoteFrame, setRemoteFrame] = useState<string>("");
  const [statusHint, setStatusHint] = useState(
    "正在接入 WebSocket 协作预览房间（如需超低延迟 60fps 屏幕与文件共享，请使用上方 105MB 原生 Piik 服务）"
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

  useEffect(() => {
    stopBroadcast(false);
    setWsState("connecting");
    setRemoteFrame("");
    const sock = new WebSocket(buildWsUrl(`/ws/piik?roomId=${encodeURIComponent(activeRoomId)}`));
    wsRef.current = sock;

    sock.onopen = () => {
      if (wsRef.current !== sock) return;
      setWsState("open");
      setStatusHint("已接入 WebSocket 协作审片预览室");
    };

    sock.onmessage = (ev) => {
      if (wsRef.current !== sock) return;
      try {
        const msg = JSON.parse(String(ev.data || "{}"));
        if (msg.type === "piik_welcome" || msg.type === "piik_peers") {
          setPeers(Array.isArray(msg.peers) ? msg.peers : []);
        } else if (msg.type === "screen_frame" && msg.dataUrl) {
          setRemoteFrame(String(msg.dataUrl));
          setStatusHint(`正在接收 ${msg.senderName || "成员"} 的共享画面`);
        } else if (msg.type === "stop_share") {
          setRemoteFrame("");
          setStatusHint(`${msg.senderName || "成员"} 已停止共享`);
        }
      } catch {
        /* ignore */
      }
    };

    sock.onerror = () => {
      if (wsRef.current === sock) setWsState("closed");
    };
    sock.onclose = () => {
      if (wsRef.current === sock) setWsState("closed");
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
      if (res.room?.roomId) setActiveRoomId(res.room.roomId);
      toast.success(`已创建并进入共享室「${title}」`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const startDisplayCapture = useCallback(async () => {
    try {
      if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia) {
        toast.info("当前窗口环境不支持浏览器屏幕捕获，请直接使用上方原生 Piik 局域网服务。");
        return;
      }
      stopBroadcast(false);
      const stream = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: 10 }, audio: false });
      captureStreamRef.current = stream;
      setSharingMode("display");
      setRemoteFrame("");
      setStatusHint("正在向同房间成员实时广播你的桌面画面");

      if (localVideoRef.current) localVideoRef.current.srcObject = stream;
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
        wsRef.current.send(JSON.stringify({ type: "screen_frame", dataUrl: offCv.toDataURL("image/jpeg", 0.58) }));
      }, 280);

      toast.success("正在向同房间成员实时广播桌面画面");
    } catch (e) {
      toast.warning("屏幕捕获取消或受限：" + errMsg(e));
    }
  }, [stopBroadcast]);

  const nicOptions =
    lanInterfaces.length > 0
      ? lanInterfaces.map((nic) => ({
          value: nic.ip,
          label: `${nic.ip} · ${nic.name} (${nic.subnet})${nic.preferred ? " [推荐]" : ""}`,
        }))
      : [{ value: "", label: "未检测到私网 IPv4 网卡（请连接局域网）" }];

  const roomOptions =
    rooms.length > 0
      ? rooms.map((r) => ({ value: r.roomId, label: `${r.title} (${r.onlinePeers} 人)` }))
      : [{ value: "piik-studio-main", label: "主审片共享室 (piik-studio-main)" }];

  return (
    <div className="hh-col hh-gap-4">
      {/* 1. 105MB 原生 Piik 局域网屏幕/文件共享主控台 */}
      <Card variant="accent" padding="default">
        <div className="hh-col hh-gap-3">
          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 360px" }}>
              <div className="hh-row-wrap hh-gap-2">
                <strong style={{ fontSize: "var(--fs-15)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <Network size={17} style={{ color: "var(--accent-text)" }} />
                  Piik 原生局域网屏幕 &amp; 文件共享（105MB piik-app.exe）
                </strong>
                <Badge tone={piikLan?.detected ? "success" : "warning"} dot>
                  {piikLan?.detected ? "已检测到 piik-app.exe" : "未检测到 tools\\piik"}
                </Badge>
                <Badge tone={piikLan?.running ? "success" : "neutral"} dot>
                  {piikLan?.running ? `服务运行中 (PID ${piikLan.pid})` : "服务未启动"}
                </Badge>
                {piikLan?.captureExeDetected && <Badge tone="info">原生硬件采集器就绪</Badge>}
              </div>
              <div className="hh-small hh-muted">
                已根治仅绑定 <code>127.0.0.1</code> 导致局域网同事无法连接的缺陷！自动枚举本机真实私网 IPv4 网卡（
                <code>192.168.x.x</code> / <code>10.x.x.x</code> / <code>172.16-31.x.x</code>，排除回环与无效网卡）并以{" "}
                <code>--local --lan-address &lt;网卡IP&gt; --port {effectivePort}</code> 启动。
              </div>
              {piikLan?.exePath && (
                <div className="hh-xs hh-subtle hh-mono hh-ellipsis" title={piikLan.exePath}>
                  程序路径：{piikLan.exePath}
                </div>
              )}
            </div>

            <div className="hh-row-wrap hh-gap-2">
              {piikLan?.running ? (
                <Button variant="danger" icon={<Square size={14} />} loading={lanBusy} onClick={handleStopPiikLan}>
                  停止 Piik 共享服务
                </Button>
              ) : (
                <Button
                  variant="primary"
                  icon={<Play size={14} />}
                  loading={lanBusy}
                  disabled={!piikLan?.detected || !effectiveLanIp}
                  onClick={handleStartPiikLan}
                >
                  启动局域网 Piik 服务
                </Button>
              )}
              {piikLan?.piikDir && inShell && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<FolderOpen size={14} />}
                  onClick={() => openInExplorer(piikLan.piikDir, false)}
                >
                  定位目录
                </Button>
              )}
              <Button size="sm" variant="ghost" icon={<RefreshCw size={14} />} loading={lanLoading} onClick={() => reloadLan()}>
                重新枚举网卡
              </Button>
            </div>
          </div>

          {/* 网卡选择 + 端口 + 局域网直连地址 + 真实可扫二维码 */}
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "minmax(0, 1fr) auto",
              gap: 16,
              alignItems: "center",
              padding: 12,
              borderRadius: "var(--r-md)",
              background: "var(--surface)",
              border: "1px solid var(--border)",
            }}
          >
            <div className="hh-col hh-gap-3">
              <div className="hh-row-wrap hh-gap-2">
                <span className="hh-small hh-strong">绑定局域网网卡：</span>
                <Select
                  size="sm"
                  value={effectiveLanIp}
                  options={nicOptions}
                  onChange={(e) => setSelectedLanIp(e.target.value)}
                  style={{ minWidth: 280 }}
                  aria-label="选择本机私网 IPv4 网卡"
                />
                <span className="hh-small hh-muted">端口：</span>
                <Input
                  size="sm"
                  value={lanPort}
                  onChange={(e) => setLanPort(e.target.value.replace(/[^\d]/g, ""))}
                  style={{ width: 82 }}
                  aria-label="Piik 局域网端口"
                />
              </div>

              {effectiveLanUrl ? (
                <div className="hh-col hh-gap-2">
                  <div className="hh-row-wrap hh-gap-2">
                    <Badge tone="accent">局域网直连地址</Badge>
                    <code style={{ fontSize: "var(--fs-13)", fontWeight: 700 }}>{effectiveLanUrl}</code>
                    <Button
                      size="sm"
                      icon={<Copy size={13} />}
                      onClick={async () => {
                        if (await copyText(effectiveLanUrl)) toast.success("已复制局域网直连地址");
                      }}
                    >
                      复制给同事
                    </Button>
                    <Button
                      size="sm"
                      variant="soft"
                      icon={<ExternalLink size={13} />}
                      onClick={() => window.open(effectiveHostUrl, "_blank", "noopener,noreferrer")}
                    >
                      打开分享者控制台
                    </Button>
                  </div>
                  <div className="hh-xs hh-subtle">
                    分享者在本机控制台点击开始分享，同局域网同事在浏览器打开上方 <code>{effectiveLanUrl}</code> 或直接扫描右侧二维码即可免装客户端实时观看与收发文件。
                  </div>
                </div>
              ) : (
                <Alert tone="warning" title="未检测到私网 IPv4 网卡">
                  已排除 <code>127.0.0.1</code> 回环地址，请确认本机已接入 Wi-Fi 或公司有线局域网后点击「重新枚举网卡」。
                </Alert>
              )}

              <div className="hh-row-wrap hh-gap-2">
                <Input
                  size="sm"
                  value={inviteUrl}
                  onChange={(e) => setInviteUrl(e.target.value)}
                  placeholder="粘贴同事发来的局域网 Piik 邀请链接 (http://192.168.x.x:18787/#...)…"
                  style={{ flex: 1, minWidth: 260 }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") handleOpenInvite();
                  }}
                />
                <Button size="sm" icon={<ExternalLink size={13} />} onClick={handleOpenInvite}>
                  加入同事房间
                </Button>
              </div>
            </div>

            {qrSrc && (
              <div
                style={{
                  display: "flex",
                  flexDirection: "column",
                  alignItems: "center",
                  gap: 6,
                  padding: 8,
                  borderRadius: "var(--r-sm)",
                  background: "#ffffff",
                  border: "1px solid var(--border)",
                }}
              >
                <img src={qrSrc} alt={`Piik 局域网二维码 ${effectiveLanUrl}`} width={144} height={144} />
                <span
                  style={{
                    fontSize: 11,
                    color: "#2a2730",
                    fontWeight: 600,
                    display: "inline-flex",
                    alignItems: "center",
                    gap: 4,
                  }}
                >
                  <QrCode size={12} />
                  手机/同网扫码直连
                </span>
              </div>
            )}
          </div>
        </div>
      </Card>

      {/* 2. 轻量浏览器 WebSocket 共享室（备用兼容） */}
      {error && <ErrorState error={error} onRetry={() => reload()} />}

      <Panel
        title="轻量协作预览室（WebSocket 备用通道）"
        subtitle="无需启动独立进程时的轻量帧预览通道"
        icon={<Cast size={15} />}
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone={wsState === "open" ? "success" : wsState === "connecting" ? "warning" : "danger"} dot>
              {wsState === "open" ? `在线 ${peers.length} 人` : wsState === "connecting" ? "连接中…" : "未连接"}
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
              style={{ minWidth: 210 }}
              aria-label="选择 Piik 备用共享房间"
            />
            <Input
              size="sm"
              value={newRoomTitle}
              placeholder="新建备用共享室…"
              style={{ width: 160 }}
              onChange={(e) => setNewRoomTitle(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") handleCreateRoom();
              }}
            />
            <Button size="sm" icon={<Plus />} loading={creating} onClick={handleCreateRoom}>
              创建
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
                }}
              >
                停止共享
              </Button>
            ) : (
              <Button size="sm" variant="secondary" icon={<MonitorPlay />} onClick={startDisplayCapture}>
                浏览器捕屏预览
              </Button>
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

        <div className={s.piikStage} style={{ marginTop: 12, minHeight: 200 }}>
          <div className="hh-small hh-muted hh-row hh-gap-1">
            <Radio size={13} />
            <span>{statusHint}</span>
          </div>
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
      </Panel>
    </div>
  );
}
