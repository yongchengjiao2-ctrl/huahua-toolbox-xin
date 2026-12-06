import { useState } from "react";
import { ExternalLink, FolderOpen, Music, RefreshCw, Settings2, ShieldCheck } from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  isInDesktopShell,
  openInExplorer,
  openLxMusic,
  openLxMusicSources,
  pickRuntimeFolder,
  type NativeCapabilities,
} from "@/core/desktop";
import { fmtBytes } from "@/core/format";
import { useAsync } from "@/core/hooks";
import { Alert, Badge, Button, Card, KeyValue, Panel, toast } from "@/ui";
import type { LxMusicStatus } from "./types";

interface Props {
  nativeCaps: NativeCapabilities | null;
  onRefreshNative: () => Promise<any>;
}

export function LxMusicTab({ nativeCaps, onRefreshNative }: Props) {
  const inShell = isInDesktopShell();
  const [launching, setLaunching] = useState(false);
  const [mounting, setMounting] = useState(false);

  const { data, loading, reload } = useAsync<{ status?: LxMusicStatus }>(
    () =>
      api<{ status?: LxMusicStatus }>("/api/v1/ecosystem/lx-music/status").catch(() => ({
        status: undefined,
      })),
    []
  );

  const st = data?.status;
  const detected = Boolean(st?.detected || nativeCaps?.lxMusicDetected);
  const exePath = st?.exePath || nativeCaps?.lxMusicPath || "";
  const dataDir = st?.dataDir || "%LOCALAPPDATA%\\HuahuaToolbox\\lx-music-data";

  const handleLaunch = async () => {
    setLaunching(true);
    try {
      if (inShell && nativeCaps?.lxMusicDetected) {
        const sent = openLxMusic();
        if (sent) {
          toast.success("正在独立窗口启动洛雪音乐（已注入 HUAHUA_MUSIC_DATA 数据目录）");
          window.setTimeout(() => setLaunching(false), 1200);
          return;
        }
      }
      const res = await api<{ ok?: boolean; status?: LxMusicStatus }>("/api/v1/ecosystem/lx-music/launch", {
        method: "POST",
        body: {},
      });
      toast.success(
        `已启动洛雪音乐独立软件${res?.status?.pid ? `（PID ${res.status.pid}）` : ""}，已自动注入 HUAHUA_MUSIC_DATA`
      );
      reload({ silent: true });
    } catch (e) {
      toast.error("启动洛雪音乐失败：" + errMsg(e));
    } finally {
      setLaunching(false);
    }
  };

  const handleMount = async () => {
    if (!inShell) {
      toast.info("请在花花桌面端选择本地 tools\\lx-music 目录完成挂载。");
      return;
    }
    setMounting(true);
    try {
      const picked = await pickRuntimeFolder("lx-music");
      if (picked.cancelled) return;
      if (!picked.ok || !picked.path) {
        toast.error(picked.error || "所选目录未包含 lx-music-desktop.exe");
        return;
      }
      await api("/api/v1/ecosystem/lx-music/mount", {
        method: "POST",
        body: { path: picked.path },
      }).catch(() => null);
      toast.success(`已挂载洛雪音乐目录：${picked.path}`);
      await Promise.all([reload({ silent: true }), onRefreshNative()]);
    } finally {
      setMounting(false);
    }
  };

  const handleLocate = () => {
    if (!exePath) {
      toast.warning("尚未检测到本机洛雪音乐路径，请先点击「挂载目录」。");
      return;
    }
    if (!inShell) {
      toast.info(`本机路径：${exePath}`);
      return;
    }
    openInExplorer(exePath, true);
  };

  return (
    <div className="hh-col hh-gap-4">
      <Card variant="accent" padding="default">
        <div className="hh-col hh-gap-3">
          <div className="hh-between hh-row-wrap hh-gap-3">
            <div className="hh-col hh-gap-1" style={{ minWidth: 0, flex: "1 1 340px" }}>
              <div className="hh-row-wrap hh-gap-2">
                <strong style={{ fontSize: "var(--fs-15)", display: "inline-flex", alignItems: "center", gap: 6 }}>
                  <Music size={17} style={{ color: "var(--accent-text)" }} />
                  洛雪音乐（LX Music · 花花 10 音源独立版）
                </strong>
                <Badge tone={detected ? "success" : "warning"} dot>
                  {detected ? "已检测到真实独立程序" : "未检测到 lx-music-desktop.exe"}
                </Badge>
                {st?.bootstrapDetected && (
                  <Badge tone="accent" icon={<ShieldCheck size={12} />}>
                    HUAHUA_MUSIC_DATA 自动注入就绪
                  </Badge>
                )}
                {st?.running && <Badge tone="info">运行中 PID {st.pid}</Badge>}
              </div>
              <div className="hh-small hh-muted">
                直连本机真实 <code>tools\lx-music\lx-music-desktop.exe</code>（内含花花 10 音源自动换源与无损下载）。启动时自动创建并注入可写{" "}
                <code>HUAHUA_MUSIC_DATA</code> 数据目录，彻底根治原版启动缺少环境变量导致的 ExitCode=2 闪退问题。
              </div>
            </div>

            <div className="hh-row-wrap hh-gap-2">
              <Button
                variant="primary"
                icon={<ExternalLink size={14} />}
                loading={launching}
                onClick={handleLaunch}
              >
                一键启动洛雪音乐
              </Button>
              {inShell && (
                <Button
                  size="sm"
                  icon={<Settings2 size={14} />}
                  onClick={() => {
                    if (!openLxMusicSources()) {
                      toast.warning("请在桌面客户端中打开洛雪音乐 10 音源管理对话框");
                    }
                  }}
                >
                  音源管理
                </Button>
              )}
              <Button size="sm" icon={<FolderOpen size={14} />} loading={mounting} onClick={handleMount}>
                挂载本地目录
              </Button>
              {exePath && (
                <Button size="sm" variant="ghost" icon={<FolderOpen size={14} />} onClick={handleLocate}>
                  定位程序
                </Button>
              )}
              <Button
                size="sm"
                variant="ghost"
                icon={<RefreshCw size={14} />}
                loading={loading}
                onClick={() => {
                  reload();
                  void onRefreshNative();
                }}
              >
                重新检测
              </Button>
            </div>
          </div>
        </div>
      </Card>

      <Panel
        title="洛雪音乐运行环境诊断"
        subtitle="已自动探测本机路径与可写配置目录（支持离线单机与团队共享音源）"
        icon={<Music size={15} />}
      >
        <KeyValue
          items={[
            ["可执行程序路径", exePath || "未检测到（点击上方「挂载本地目录」选择 lx-music 文件夹）"],
            ["数据目录 (HUAHUA_MUSIC_DATA)", dataDir],
            [
              "花花集成引导 (huahua-bootstrap.cjs)",
              st?.bootstrapDetected ? "已检测 · 自动挂载 10 源聚合与本地下载" : "标准版 / 未检测",
            ],
            ["程序体积", st?.exeSizeBytes ? fmtBytes(st.exeSizeBytes) : detected ? "已就绪" : "—"],
          ]}
        />

        {!detected && (
          <Alert tone="warning" style={{ marginTop: 12 }} title="未在默认目录检测到 lx-music-desktop.exe">
            系统已依次扫描应用目录 <code>tools\lx-music</code>、本机历史音乐插件目录{" "}
            及 <code>runtime-links.json</code>。如已安装在其他磁盘，点击右上角「挂载本地目录」一次选择永久生效。
          </Alert>
        )}
      </Panel>
    </div>
  );
}
