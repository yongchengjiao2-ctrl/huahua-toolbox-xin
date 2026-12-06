import { useState } from "react";
import { Clock, ExternalLink, Eye, Film, FolderOpen, Monitor, RefreshCw, ShieldCheck } from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  isInDesktopShell,
  openHuahuaFilm,
  openInExplorer,
  pickRuntimeFolder,
  postDesktopShellMessage,
  type NativeCapabilities,
} from "@/core/desktop";
import { fmtDuration } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Alert, Badge, Button, Card, EmptyState, KeyValue, ListItem, Panel, toast } from "@/ui";
import type { FilmWatchProgress, HuahuaFilmStatus } from "./types";

interface Props {
  nativeCaps?: NativeCapabilities | null;
  onRefreshNative?: () => Promise<any>;
}

/**
 * 原生独立版「花花影视 (HuahuaFilm.exe)」启动与老板键恢复控制台。
 * 已彻底清理与原生独立版冲突的假 Web 播放器壳子，全部观影均直连独立版 HuahuaFilm.exe。
 */
export function HuahuaFilmTab({ nativeCaps, onRefreshNative }: Props) {
  const inShell = isInDesktopShell();
  const [launching, setLaunching] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [pickingVlc, setPickingVlc] = useState(false);

  const { data, loading, reload } = useAsync(async () => {
    const [statusRes, histRes] = await Promise.all([
      api<{ status?: HuahuaFilmStatus }>("/api/v1/ecosystem/film/status").catch(() => ({
        status: undefined,
      })),
      api<{ history?: FilmWatchProgress[] }>("/api/v1/ecosystem/film/progress").catch(() => ({
        history: [] as FilmWatchProgress[],
      })),
    ]);
    return {
      status: statusRes.status,
      history: histRes.history || [],
    };
  }, []);

  const st = data?.status;
  const history = data?.history || [];
  const exeDetected = Boolean(nativeCaps?.filmExeDetected || st?.exeDetected);
  const toolsDetected = Boolean(st?.toolsDetected);
  const libvlcDetected = Boolean(nativeCaps?.libvlcDetected);
  const exePath = nativeCaps?.filmExePath || st?.exePath || "";
  const toolsDir = st?.toolsDir || "";

  const handleLaunch = async () => {
    setLaunching(true);
    try {
      if (inShell) {
        const sent = openHuahuaFilm();
        if (sent) {
          toast.success("已发送启动指令至原生独立版花花影视（如已运行将自动置顶）");
          window.setTimeout(() => setLaunching(false), 1200);
          return;
        }
      }
      await api("/api/v1/ecosystem/film/launch", { method: "POST", body: {} });
      toast.success("已拉起独立版花花影视窗口 (HuahuaFilm.exe)");
      reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLaunching(false);
    }
  };

  const handleBossKeyRestore = async () => {
    setRestoring(true);
    try {
      if (inShell) {
        postDesktopShellMessage({
          type: "restore_huahua_film",
          action: "restore_huahua_film",
        });
        openHuahuaFilm();
      }
      await api("/api/v1/ecosystem/film/restore", { method: "POST", body: {} }).catch(() => null);
      toast.success("已触发「一键恢复花花影视窗口」（老板键隐藏的独立观影窗口已唤回）");
      reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setRestoring(false);
    }
  };

  const handlePickLibVlc = async () => {
    if (!inShell) {
      toast.info("请在花花桌面端选择本地 LibVLC / VLC 目录。");
      return;
    }
    setPickingVlc(true);
    try {
      const res = await pickRuntimeFolder("libvlc");
      if (res.cancelled) return;
      if (!res.ok) {
        toast.error(res.error || "目录中未找到 libvlc.dll");
        return;
      }
      if (res.path) {
        api
          .post(
            "/api/v1/runtimes/link",
            { component: "libvlc", path: res.path },
            { skipAuthPrompt: true, skipLicensePrompt: true }
          )
          .catch(() => null);
      }
      toast.success(`已挂载 LibVLC 运行库：${res.path || ""}`);
      if (onRefreshNative) await onRefreshNative();
    } finally {
      setPickingVlc(false);
    }
  };

  return (
    <div className="hh-col hh-gap-4">
      <Card variant="accent" padding="default">
        <div className="hh-col hh-gap-3">
          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 340px" }}>
              <div className="hh-row-wrap hh-gap-2">
                <strong style={{ fontSize: "var(--fs-15)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <Film size={17} style={{ color: "var(--accent-text)" }} />
                  原生独立版花花影视（HuahuaFilm.exe）控制台
                </strong>
                <Badge tone={exeDetected ? "success" : toolsDetected ? "info" : "warning"} dot>
                  {exeDetected
                    ? "已检测到 HuahuaFilm.exe"
                    : toolsDetected
                      ? "已检测到 tools\\huahua-film 片源资产"
                      : "未检测到 HuahuaFilm.exe"}
                </Badge>
                <Badge tone={libvlcDetected ? "success" : "neutral"} dot>
                  {libvlcDetected ? "LibVLC 硬解已就绪" : "LibVLC 未挂载"}
                </Badge>
                {!inShell && (
                  <Badge tone="info" icon={<Monitor size={12} />}>
                    浏览器预览模式
                  </Badge>
                )}
              </div>
              <div className="hh-small hh-muted">
                直连原生独立进程 <code>HuahuaFilm.exe</code>（已彻底移除冲突的网页假影视壳）。支持团队片源库、LibVLC 全格式硬解、独立任务栏窗口与老板键瞬隐后一键唤回。
              </div>
            </div>

            <div className="hh-row-wrap hh-gap-2">
              <Button variant="primary" icon={<ExternalLink size={14} />} loading={launching} onClick={handleLaunch}>
                启动独立版花花影视
              </Button>
              <Button variant="soft" icon={<Eye size={14} />} loading={restoring} onClick={handleBossKeyRestore}>
                一键恢复花花影视窗口
              </Button>
              {inShell && (
                <Button size="sm" icon={<FolderOpen size={14} />} loading={pickingVlc} onClick={handlePickLibVlc}>
                  挂载 LibVLC 目录
                </Button>
              )}
              {(exePath || toolsDir) && inShell && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<FolderOpen size={14} />}
                  onClick={() => openInExplorer(exePath || toolsDir, Boolean(exePath))}
                >
                  定位目录
                </Button>
              )}
              <Button
                size="sm"
                variant="ghost"
                icon={<RefreshCw size={14} />}
                loading={loading}
                onClick={() => {
                  reload();
                  if (onRefreshNative) void onRefreshNative();
                }}
              >
                重新检测
              </Button>
            </div>
          </div>

          <Alert tone="info" icon={<ShieldCheck size={15} />} title="老板键瞬隐与窗口恢复说明">
            当您在独立版花花影视中使用老板键瞬间隐藏窗口后，可随时回到此处点击「一键恢复花花影视窗口」，桌面宿主将立即唤回先前隐藏的观影进程与画面进度。
          </Alert>
        </div>
      </Card>

      <Panel title="独立版花花影视路径与片源状态" icon={<Film size={15} />}>
        <KeyValue
          items={[
            ["独立程序 (HuahuaFilm.exe)", exePath || "未检测到（请确认完整安装桌面端套件）"],
            ["片源目录 (tools\\huahua-film)", toolsDir || "未检测到"],
            ["已内置片源配置 (sources.json)", st?.sourceCount ? `${st.sourceCount} 个站点接口` : "随独立程序自动同步"],
            ["LibVLC 硬解库", nativeCaps?.libvlcPath || (libvlcDetected ? "已就绪" : "未挂载")],
            ["最近窗口恢复", st?.lastRestoreAt || "—"],
          ]}
        />
      </Panel>

      <Panel title="观影进度同步记录" subtitle="独立版与账号云端同步的最近观看记忆（只读概览）" icon={<Clock size={15} />}>
        {history.length === 0 ? (
          <EmptyState compact icon={<Clock />} title="暂无云端观影记录" description="在独立版花花影视观看后将自动同步进度记录" />
        ) : (
          <div className="hh-col hh-gap-1">
            {history.map((h) => (
              <ListItem
                key={h.videoKey}
                title={h.title || h.videoKey}
                subtitle={`上次观看 ${fmtDuration(h.positionSec)} / ${fmtDuration(h.durationSec || 0)} · 倍速 ${h.playbackRate || 1}x`}
                trailing={
                  <Button size="sm" variant="ghost" onClick={handleLaunch}>
                    独立版续播
                  </Button>
                }
              />
            ))}
          </div>
        )}
      </Panel>
    </div>
  );
}
