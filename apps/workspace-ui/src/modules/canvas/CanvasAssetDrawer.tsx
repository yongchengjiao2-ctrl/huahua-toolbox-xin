import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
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
  Share2,
  UploadCloud,
  Users,
  Zap,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { navigate } from "@/core/router";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Input,
  LoadingBlock,
  SearchInput,
  Segmented,
  Sheet,
  toast,
  useFilePicker,
} from "@/ui";
import {
  DEFAULT_IMAGE_CATEGORIES,
  DEFAULT_VOICE_CATEGORIES,
  formatBytesShort,
  formatDurationShort,
  visibilityLabel,
  type AssetCanvasImportResult,
  type AssetLocalSaveResult,
  type AssetScopeFilter,
  type AssetVisibility,
  type LocalVaultInfo,
  type MediaAsset,
  type MediaAssetKind,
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
  const [sharingId, setSharingId] = useState("");

  // Direct upload + explicit visibility prompt state
  const [pendingUploadFiles, setPendingUploadFiles] = useState<File[]>([]);
  const [pendingUploadKind, setPendingUploadKind] = useState<MediaAssetKind>("image");
  const [pendingUploadName, setPendingUploadName] = useState("");
  const [uploadingAsset, setUploadingAsset] = useState(false);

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

  const handleToggleSharePublic = async (asset: MediaAsset) => {
    const nextVis: AssetVisibility = asset.visibility === "local" ? "public" : "local";
    setSharingId(asset.id);
    try {
      await api("/api/v1/assets/visibility", {
        method: "POST",
        body: { assetId: asset.id, visibility: nextVis },
      });
      setAllAssets((prev) =>
        prev.map((item) => (item.id === asset.id ? { ...item, visibility: nextVis } : item))
      );
      toast.success(
        nextVis === "public"
          ? `已将「${asset.name}」共享给所有人`
          : `已将「${asset.name}」切换为仅自己私密保存`
      );
    } catch (e) {
      toast.error("切换共享状态失败：" + errMsg(e));
    } finally {
      setSharingId("");
    }
  };

  const prepareDirectUploadFiles = useCallback(
    (files: File[]) => {
      if (!files.length) return;
      const imgs = files.filter(
        (f) => /\.(png|jpe?g|webp|gif|bmp|svg|avif)$/i.test(f.name) || f.type.startsWith("image/")
      );
      const audios = files.filter(
        (f) => /\.(wav|mp3|m4a|flac|ogg|aac|webm|opus)$/i.test(f.name) || f.type.startsWith("audio/")
      );
      if (imgs.length > 0) {
        setPendingUploadKind("image");
        setPendingUploadFiles(imgs.slice(0, 8));
        setPendingUploadName(imgs[0].name.replace(/\.[^.]+$/, ""));
        return;
      }
      if (audios.length > 0) {
        setPendingUploadKind("voice");
        setPendingUploadFiles(audios.slice(0, 1));
        setPendingUploadName(audios[0].name.replace(/\.[^.]+$/, ""));
        return;
      }
      toast.warning("请选择 PNG / JPG / WEBP 图片或 WAV / MP3 / M4A / FLAC / OGG 声音文件");
    },
    []
  );

  const [pickDirectFiles, directFileInput] = useFilePicker(prepareDirectUploadFiles, {
    accept: ".png,.jpg,.jpeg,.webp,.gif,.svg,.wav,.mp3,.m4a,.flac,.ogg,.aac,image/*,audio/*",
    multiple: true,
  });

  const executeDirectUpload = async (chosenVisibility: AssetVisibility) => {
    if (!pendingUploadFiles.length) return;
    const cleanName = pendingUploadName.trim() || pendingUploadFiles[0].name.replace(/\.[^.]+$/, "");
    setUploadingAsset(true);
    try {
      const fd = new FormData();
      fd.append("kind", pendingUploadKind);
      fd.append("name", cleanName);
      fd.append(
        "category",
        pendingUploadKind === "voice" ? DEFAULT_VOICE_CATEGORIES[0] : DEFAULT_IMAGE_CATEGORIES[0]
      );
      fd.append("canvasNodeKind", pendingUploadKind === "voice" ? "audio" : "character");
      fd.append("visibility", chosenVisibility);
      fd.append("saveLocal", "true");
      for (let i = 0; i < pendingUploadFiles.length; i++) {
        fd.append("files", pendingUploadFiles[i]);
        fd.append("roleLabels", pendingUploadKind === "image" ? (i === 0 ? "主视图" : `视角 ${i + 1}`) : "主样本");
      }

      let res: { asset?: MediaAsset };
      try {
        res = await api<{ asset?: MediaAsset }>("/api/v1/assets/upload", {
          method: "POST",
          body: fd,
        });
      } catch {
        res = await api<{ asset?: MediaAsset }>("/api/v1/assets", {
          method: "POST",
          body: fd,
        });
      }

      const modeLabel =
        chosenVisibility === "local"
          ? "仅自己私密保存"
          : chosenVisibility === "team"
            ? "团队内共享"
            : "已共享给所有人";
      toast.success(`已上传「${res?.asset?.name || cleanName}」（${modeLabel}）`);
      setTab(pendingUploadKind);
      setPendingUploadFiles([]);
      setPendingUploadName("");
      await loadList();
    } catch (e) {
      toast.error("上传失败：" + errMsg(e));
    } finally {
      setUploadingAsset(false);
    }
  };

  const handleDrawerDrop = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer?.files?.length) return;
    e.preventDefault();
    e.stopPropagation();
    prepareDirectUploadFiles(Array.from(e.dataTransfer.files));
  };

  const inShell = isInDesktopShell();

  return (
    <>
      {directFileInput}
      <Sheet
        open={open}
        onClose={onClose}
        title="连接花花资产库（资产图 · 声音 · Skill）"
        width={520}
        actions={
          <div className="hh-row hh-gap-1">
            <Button size="sm" variant="primary" icon={<UploadCloud size={13} />} onClick={pickDirectFiles}>
              直接上传
            </Button>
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
              完整库
            </Button>
          </div>
        }
      >
        <div
          className="hh-col hh-gap-3"
          onDragOver={(e) => {
            if (e.dataTransfer?.types?.includes("Files")) {
              e.preventDefault();
            }
          }}
          onDrop={handleDrawerDrop}
        >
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

          <div
            style={{
              padding: "7px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px dashed var(--border)",
              display: "flex",
              flexDirection: "column",
              gap: 4,
            }}
          >
            <span className="hh-xs hh-subtle">
              图像/音频资产存储：本机 local-assets/{"{images,voices}"} 与 assethub/media · 共享资产存于服务器 /data/assethub/media
            </span>
            {localVault?.yingceAssetsDir && (
              <div className="hh-row hh-between hh-gap-2">
                <span className="hh-xs hh-subtle hh-ellipsis" title={localVault.yingceAssetsDir}>
                  画布同步目录：{localVault.yingceAssetsDir}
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
          </div>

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
              description="点击右上角「直接上传」（或拖入图片/音频文件），即可选择共享给所有人或仅自己私密保存"
              action={
                <Button size="sm" variant="primary" icon={<UploadCloud size={13} />} onClick={pickDirectFiles}>
                  选择本地{tab === "voice" ? "声音" : "图片"}上传
                </Button>
              }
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
                      {!asset.builtIn && asset.visibility === "local" && (
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Share2 size={12} />}
                          loading={sharingId === asset.id}
                          onClick={() => void handleToggleSharePublic(asset)}
                          title="将该本地私密资产同步共享给所有人"
                        >
                          共享出来
                        </Button>
                      )}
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

      {/* 画布侧边栏直接上传资产时显式询问：是否共享给所有人？ */}
      <Dialog
        open={pendingUploadFiles.length > 0}
        onClose={() => !uploadingAsset && setPendingUploadFiles([])}
        title="上传后是否共享给所有人？"
        description={`即将上传${pendingUploadKind === "voice" ? "声音资产" : "图像资产"}，请明确选择「共享给所有人」或「仅自己私密保存」。`}
        size="md"
        footer={
          <>
            <Button onClick={() => setPendingUploadFiles([])} disabled={uploadingAsset}>
              取消
            </Button>
            <Button
              variant="secondary"
              icon={<Lock size={14} />}
              loading={uploadingAsset}
              onClick={() => void executeDirectUpload("local")}
            >
              仅自己私密保存
            </Button>
            <Button
              variant="soft"
              icon={<Users size={14} />}
              loading={uploadingAsset}
              onClick={() => void executeDirectUpload("team")}
            >
              团队内共享
            </Button>
            <Button
              variant="primary"
              icon={<Globe2 size={14} />}
              loading={uploadingAsset}
              onClick={() => void executeDirectUpload("public")}
            >
              共享给所有人
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label={pendingUploadKind === "voice" ? "声音名称" : "资产图名称"} required>
            <Input
              value={pendingUploadName}
              onChange={(e) => setPendingUploadName(e.target.value)}
              placeholder="请输入资产名称"
            />
          </Field>
          <div
            style={{
              padding: "8px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px solid var(--border)",
            }}
          >
            <div className="hh-xs hh-subtle">
              已选文件（{pendingUploadFiles.length} 个）：{pendingUploadFiles.map((f) => f.name).join("、")}
            </div>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 10 }}>
            <button
              type="button"
              disabled={uploadingAsset}
              onClick={() => void executeDirectUpload("public")}
              style={{
                textAlign: "left",
                padding: "12px",
                borderRadius: "var(--r-md)",
                border: "2px solid var(--accent)",
                background: "var(--accent-soft)",
                color: "var(--text)",
                cursor: "pointer",
                display: "flex",
                flexDirection: "column",
                gap: 4,
              }}
            >
              <strong className="hh-small">🌐 共享给所有人 (public)</strong>
              <span className="hh-xs hh-muted">同步至服务器 /data/assethub/media，所有人可见并可连入画布</span>
            </button>
            <button
              type="button"
              disabled={uploadingAsset}
              onClick={() => void executeDirectUpload("local")}
              style={{
                textAlign: "left",
                padding: "12px",
                borderRadius: "var(--r-md)",
                border: "1px solid var(--border)",
                background: "var(--surface-2)",
                color: "var(--text)",
                cursor: "pointer",
                display: "flex",
                flexDirection: "column",
                gap: 4,
              }}
            >
              <strong className="hh-small">🔒 仅自己私密保存 (local)</strong>
              <span className="hh-xs hh-muted">仅保存在本机 local-assets 私密库，仅自己可见</span>
            </button>
          </div>
          <span className="hh-xs hh-subtle">
            图像/音频资产存储：本机 local-assets/{"{images,voices}"} 与 assethub/media · 共享资产存于服务器 /data/assethub/media
          </span>
        </div>
      </Dialog>
    </>
  );
}
