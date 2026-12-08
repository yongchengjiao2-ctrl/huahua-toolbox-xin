import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Bot,
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  Globe2,
  HardDrive,
  Image as ImageIcon,
  Lock,
  Mic,
  Pause,
  Play,
  RefreshCw,
  Zap,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { navigate } from "@/core/router";
import { Badge, Button, EmptyState, LoadingBlock, SearchInput, Segmented, Sheet, toast } from "@/ui";
import {
  formatBytesShort,
  formatDurationShort,
  visibilityLabel,
  type AssetCanvasImportResult,
  type AssetLocalSaveResult,
  type AssetScopeFilter,
  type LocalVaultInfo,
  type MediaAsset,
} from "@/modules/skills/mediaTypes";
import type { CanvasImportResult, SkillItem } from "@/modules/skills/types";

type DrawerTab = "image" | "voice" | "skill";

interface CanvasAssetDrawerProps {
  open: boolean;
  canvasMode: "native" | "collab" | "deploy";
  activeRoomId: string;
  onClose: () => void;
  onImported: (info: { name: string; nodesCount: number; edgesCount: number; syncedPath?: string }) => void;
}

export function CanvasAssetDrawer({
  open,
  canvasMode,
  activeRoomId,
  onClose,
  onImported,
}: CanvasAssetDrawerProps) {
  const [tab, setTab] = useState<DrawerTab>("image");
  const [scope, setScope] = useState<AssetScopeFilter>("all");
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(false);
  const [allAssets, setAllAssets] = useState<MediaAsset[]>([]);
  const [allSkills, setAllSkills] = useState<SkillItem[]>([]);
  const [localVault, setLocalVault] = useState<LocalVaultInfo | null>(null);
  const [busyId, setBusyId] = useState("");
  const [savingId, setSavingId] = useState("");

  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [playingId, setPlayingId] = useState("");

  const stopAudio = useCallback(() => {
    if (audioRef.current) {
      audioRef.current.pause();
      audioRef.current = null;
    }
    setPlayingId("");
  }, []);

  useEffect(() => {
    if (!open) stopAudio();
    return () => stopAudio();
  }, [open, stopAudio]);

  const loadList = useCallback(async () => {
    if (!open) return;
    setLoading(true);
    try {
      const [assetRes, skillRes] = await Promise.all([
        api<{ items?: MediaAsset[]; localVault?: LocalVaultInfo }>("/api/v1/assets"),
        api<{ items?: SkillItem[] }>("/api/v1/skills").catch(() => ({ items: [] as SkillItem[] })),
      ]);
      setAllAssets(Array.isArray(assetRes.items) ? assetRes.items : []);
      if (assetRes.localVault) setLocalVault(assetRes.localVault);
      setAllSkills(Array.isArray(skillRes.items) ? skillRes.items : []);
    } catch (e) {
      toast.error("加载资产库失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    void loadList();
  }, [open, loadList]);

  const normQ = query.trim().toLowerCase();

  const assets = useMemo(() => {
    if (tab === "skill") return [];
    return allAssets.filter((a) => {
      if (a.kind !== tab) return false;
      if (scope === "shared" && a.visibility === "local") return false;
      if (scope === "local" && a.visibility !== "local" && !a.localSaved) return false;
      if (normQ) {
        const hay = [
          a.name,
          a.description,
          a.category,
          a.prompt,
          a.voiceMeta?.gender,
          a.voiceMeta?.style,
          a.voiceMeta?.emotion,
          a.voiceMeta?.sampleText,
          ...(a.tags || []),
        ]
          .filter(Boolean)
          .join(" ")
          .toLowerCase();
        if (!hay.includes(normQ)) return false;
      }
      return true;
    });
  }, [allAssets, tab, scope, normQ]);

  const skills = useMemo(() => {
    return allSkills.filter((sk) => {
      if (scope === "shared" && sk.visibility === "local") return false;
      if (scope === "local" && sk.visibility !== "local") return false;
      if (normQ) {
        const hay = [sk.name, sk.purpose, sk.usageGuide, sk.category, ...(sk.tags || [])]
          .filter(Boolean)
          .join(" ")
          .toLowerCase();
        if (!hay.includes(normQ)) return false;
      }
      return true;
    });
  }, [allSkills, scope, normQ]);

  const imageCount = useMemo(() => allAssets.filter((a) => a.kind === "image").length, [allAssets]);
  const voiceCount = useMemo(() => allAssets.filter((a) => a.kind === "voice").length, [allAssets]);
  const skillCount = allSkills.length;

  const togglePlay = (asset: MediaAsset) => {
    if (playingId === asset.id) {
      stopAudio();
      return;
    }
    stopAudio();
    const el = new Audio(authMediaUrl(asset.mediaUrl));
    audioRef.current = el;
    setPlayingId(asset.id);
    el.onended = () => setPlayingId("");
    el.onerror = () => {
      setPlayingId("");
      toast.error("无法播放此声音样本");
    };
    void el.play().catch(() => setPlayingId(""));
  };

  const handleDropAssetToCanvas = async (asset: MediaAsset) => {
    setBusyId(asset.id);
    try {
      const res = await api<{ import?: AssetCanvasImportResult }>("/api/v1/assets/import-canvas", {
        method: "POST",
        body: {
          assetId: asset.id,
          targetRoomId: activeRoomId || "room-main-studio",
          canvasNodeKind: asset.canvasNodeKind,
          anchorX: 180 + Math.round(Math.random() * 140),
          anchorY: 160 + Math.round(Math.random() * 120),
          syncYingce: true,
        },
      });
      const imp = res?.import;
      const nCnt = imp?.nodes?.length || 1;
      const eCnt = imp?.edges?.length || 0;

      // 在影策原生画布模式下，图片还尝试写入剪贴板，方便直接在画布 Ctrl+V 粘贴
      if (canvasMode === "native" && asset.kind === "image" && navigator.clipboard && typeof ClipboardItem !== "undefined") {
        try {
          const resp = await fetch(authMediaUrl(asset.mediaUrl));
          if (resp.ok) {
            const blob = await resp.blob();
            if (blob.type === "image/png") {
              await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
            }
          }
        } catch {
          /* non-blocking */
        }
      }

      toast.success(
        canvasMode === "native"
          ? `已同步「${asset.name}」至影策画布与协作节点（影策内可直接按 Ctrl+V 或打开同步目录调用）`
          : `已将「${asset.name}」放到当前画布（新增 ${nCnt} 节点）`
      );
      onImported({
        name: `${asset.kind === "voice" ? "🎙 声音" : "🖼 资产图"} · ${asset.name}`,
        nodesCount: nCnt,
        edgesCount: eCnt,
        syncedPath: imp?.yingceAssetPath || "",
      });
    } catch (e) {
      toast.error("放入画布失败：" + errMsg(e));
    } finally {
      setBusyId("");
    }
  };

  const handleImportSkill = async (skill: SkillItem) => {
    setBusyId(skill.id);
    try {
      const res = await api<{ import?: CanvasImportResult }>("/api/v1/skills/import-canvas", {
        method: "POST",
        body: {
          skillId: skill.id,
          targetRoomId: activeRoomId || "room-main-studio",
          anchorX: 180,
          anchorY: 160,
          syncYingce: true,
        },
      });
      const imp = res?.import;
      const nCnt = imp?.nodes?.length || 0;
      const eCnt = imp?.edges?.length || 0;
      toast.success(`已导入 Skill「${skill.name}」（${nCnt} 节点 / ${eCnt} 连线）`);
      onImported({
        name: skill.name,
        nodesCount: nCnt,
        edgesCount: eCnt,
        syncedPath: imp?.yingcePackagePath || "",
      });
    } catch (e) {
      toast.error("导入 Skill 失败：" + errMsg(e));
    } finally {
      setBusyId("");
    }
  };

  const handleSaveLocal = async (asset: MediaAsset) => {
    setSavingId(asset.id);
    try {
      const res = await api<{ saved?: AssetLocalSaveResult }>("/api/v1/assets/save-local", {
        method: "POST",
        body: { assetId: asset.id },
      });
      const folderPath = res?.saved?.folderPath || "";
      setAllAssets((prev) =>
        prev.map((item) =>
          item.id === asset.id
            ? { ...item, localSaved: true, localVaultPath: folderPath || item.localVaultPath }
            : item
        )
      );
      toast.success(`已留存本地：${folderPath || "本机资产库"}`);
    } catch (e) {
      toast.error("留存本地失败：" + errMsg(e));
    } finally {
      setSavingId("");
    }
  };

  const inShell = isInDesktopShell();

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title="连接花花资产库（资产图 · 声音 · Skill）"
      width={500}
      actions={
        <div className="hh-row hh-gap-1">
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => void loadList()} disabled={loading}>
            刷新
          </Button>
          <Button
            size="sm"
            variant="soft"
            icon={<ExternalLink size={13} />}
            onClick={() => {
              onClose();
              navigate("skill-hub");
            }}
          >
            管理与上传
          </Button>
        </div>
      }
    >
      <div className="hh-col hh-gap-3">
        <div className="hh-row-wrap hh-between hh-gap-2">
          <Segmented<DrawerTab>
            value={tab}
            onChange={setTab}
            items={[
              { value: "image", label: `资产图 (${imageCount})`, icon: <ImageIcon size={13} /> },
              { value: "voice", label: `声音库 (${voiceCount})`, icon: <Mic size={13} /> },
              { value: "skill", label: `Skill (${skillCount})`, icon: <Bot size={13} /> },
            ]}
          />
          <Segmented<AssetScopeFilter>
            value={scope}
            onChange={setScope}
            items={[
              { value: "all", label: "全部" },
              { value: "shared", label: "共享" },
              { value: "local", label: "本地" },
            ]}
          />
        </div>

        <SearchInput
          size="sm"
          value={query}
          onChange={setQuery}
          placeholder={
            tab === "image"
              ? "搜索角色图 / 场景原画 / 提示词…"
              : tab === "voice"
                ? "搜索声线 / 情绪 / 参考台词…"
                : "搜索 Skill / 流程 SOP…"
          }
        />

        {localVault?.yingceAssetsDir && (
          <div
            style={{
              padding: "8px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 8,
            }}
          >
            <span className="hh-xs hh-subtle hh-ellipsis" title={localVault.yingceAssetsDir}>
              同步目录：{localVault.yingceAssetsDir}
            </span>
            {inShell && (
              <Button
                size="sm"
                variant="ghost"
                icon={<FolderOpen size={12} />}
                onClick={() => openInExplorer(localVault.yingceAssetsDir, false)}
              >
                打开
              </Button>
            )}
          </div>
        )}

        {loading ? (
          <LoadingBlock rows={4} label="正在加载资产库…" />
        ) : tab === "skill" ? (
          skills.length === 0 ? (
            <EmptyState title="暂无匹配 Skill / SOP" description="可在「资产与 Skill 库」上传或新建" />
          ) : (
            <div className="hh-col hh-gap-2">
              {skills.map((sk) => (
                <div
                  key={sk.id}
                  style={{
                    padding: 12,
                    borderRadius: "var(--r-sm)",
                    background: "var(--surface-2)",
                    border: "1px solid var(--border)",
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  <div className="hh-row hh-between hh-gap-2">
                    <strong className="hh-small hh-ellipsis">{sk.name}</strong>
                    <Badge tone="accent">{sk.kind === "workflow_sop" ? "SOP" : "Skill"}</Badge>
                  </div>
                  <span className="hh-xs hh-muted">{sk.purpose}</span>
                  <div className="hh-row hh-between hh-gap-2">
                    <Badge tone="neutral">{sk.category || "通用工具"}</Badge>
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<Zap size={12} />}
                      loading={busyId === sk.id}
                      onClick={() => void handleImportSkill(sk)}
                    >
                      放到画布
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )
        ) : assets.length === 0 ? (
          <EmptyState
            title={`当前筛选下暂无${tab === "voice" ? "声音" : "资产图"}`}
            description="点击右上角「管理与上传」即可上传图片/声音，并自由选择共享或本地私存"
          />
        ) : (
          <div className="hh-col hh-gap-3">
            {assets.map((asset) => {
              const isVoice = asset.kind === "voice";
              const isPlaying = playingId === asset.id;
              return (
                <div
                  key={asset.id}
                  style={{
                    padding: 10,
                    borderRadius: "var(--r-md)",
                    background: "var(--surface-2)",
                    border: "1px solid var(--border)",
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  {isVoice ? (
                    <div className="hh-row hh-gap-2">
                      <Button
                        size="sm"
                        variant="primary"
                        icon={isPlaying ? <Pause size={13} /> : <Play size={13} />}
                        onClick={() => togglePlay(asset)}
                      >
                        {isPlaying ? "暂停" : "试听"}
                      </Button>
                      <div className="hh-col" style={{ flex: 1, minWidth: 0, gap: 2 }}>
                        <strong className="hh-small hh-ellipsis">{asset.name}</strong>
                        <span className="hh-xs hh-subtle">
                          {[asset.voiceMeta?.gender, asset.voiceMeta?.style, formatDurationShort(asset.durationSec)]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                      </div>
                      <Badge
                        tone={asset.visibility === "local" ? "success" : "info"}
                        icon={asset.visibility === "local" ? <Lock size={10} /> : <Globe2 size={10} />}
                      >
                        {visibilityLabel(asset.visibility)}
                      </Badge>
                    </div>
                  ) : (
                    <>
                      <img
                        src={authMediaUrl(asset.mediaUrl)}
                        alt={asset.name}
                        loading="lazy"
                        style={{
                          width: "100%",
                          height: 148,
                          objectFit: "cover",
                          borderRadius: "var(--r-sm)",
                          border: "1px solid var(--border)",
                          background: "var(--surface)",
                        }}
                      />
                      <div className="hh-row hh-between hh-gap-2">
                        <strong className="hh-small hh-ellipsis">{asset.name}</strong>
                        <Badge
                          tone={asset.visibility === "local" ? "success" : "info"}
                          icon={asset.visibility === "local" ? <Lock size={10} /> : <Globe2 size={10} />}
                        >
                          {visibilityLabel(asset.visibility)}
                        </Badge>
                      </div>
                      <span className="hh-xs hh-subtle">
                        {asset.category} · {asset.width && asset.height ? `${asset.width}×${asset.height}` : formatBytesShort(asset.sizeBytes)}
                        {asset.files.length > 1 ? ` · 共 ${asset.files.length} 张` : ""}
                      </span>
                    </>
                  )}

                  {isVoice && asset.voiceMeta?.sampleText && (
                    <span className="hh-xs hh-muted">“{asset.voiceMeta.sampleText}”</span>
                  )}

                  <div className="hh-row hh-gap-2">
                    <Button
                      size="sm"
                      variant="primary"
                      block
                      icon={<Zap size={12} />}
                      loading={busyId === asset.id}
                      onClick={() => void handleDropAssetToCanvas(asset)}
                    >
                      {canvasMode === "native" ? "同步并连入影策画布" : "放到当前画布"}
                    </Button>
                    <Button
                      size="sm"
                      variant={asset.localSaved ? "secondary" : "soft"}
                      icon={asset.localSaved ? <CheckCircle2 size={12} /> : <HardDrive size={12} />}
                      loading={savingId === asset.id}
                      onClick={() => void handleSaveLocal(asset)}
                    >
                      {asset.localSaved ? "已存本地" : "留存本地"}
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </Sheet>
  );
}
