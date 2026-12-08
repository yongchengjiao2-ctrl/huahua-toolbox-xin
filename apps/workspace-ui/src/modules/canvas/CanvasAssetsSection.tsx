import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import {
  CheckCircle2,
  FolderKanban,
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
  Waypoints,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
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
  Select,
  toast,
  useFilePicker,
} from "@/ui";
import {
  DEFAULT_IMAGE_CATEGORIES,
  DEFAULT_VOICE_CATEGORIES,
  formatBytesShort,
  formatDurationShort,
  visibilityLabel,
  type AssetScopeFilter,
  type AssetVisibility,
  type MediaAsset,
  type MediaAssetKind,
} from "@/modules/skills/mediaTypes";
import type { CanvasNode, CanvasStorageMode, NodeKind } from "./types";
import s from "./canvas.module.css";

interface CanvasAssetsSectionProps {
  storageMode: CanvasStorageMode;
  activeRoomId: string;
  onSendAssetToCanvas: (asset: MediaAsset, openCanvas?: boolean) => void;
}

export function CanvasAssetsSection({
  storageMode,
  activeRoomId,
  onSendAssetToCanvas,
}: CanvasAssetsSectionProps) {
  const [kindTab, setKindTab] = useState<MediaAssetKind>("image");
  const [scope, setScope] = useState<AssetScopeFilter>("all");
  const [categoryFilter, setCategoryFilter] = useState("全部");
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(false);
  const [allAssets, setAllAssets] = useState<MediaAsset[]>([]);
  const [busyId, setBusyId] = useState("");

  // 上传资产（显式选择：仅自己可见 / 团队共享 / 共享所有人）
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  const [pendingKind, setPendingKind] = useState<MediaAssetKind>("image");
  const [pendingName, setPendingName] = useState("");
  const [pendingCategory, setPendingCategory] = useState(DEFAULT_IMAGE_CATEGORIES[0]);
  const [pendingPrompt, setPendingPrompt] = useState("");
  const [uploading, setUploading] = useState(false);

  const audioRef = useRef<HTMLAudioElement | null>(null);
  const [playingId, setPlayingId] = useState("");

  const stopAudio = useCallback(() => {
    if (audioRef.current) {
      audioRef.current.pause();
      audioRef.current = null;
    }
    setPlayingId("");
  }, []);

  useEffect(() => () => stopAudio(), [stopAudio]);

  const loadAssets = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api<{ items?: MediaAsset[] }>("/api/v1/assets", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      setAllAssets(Array.isArray(res?.items) ? res.items : []);
    } catch (e) {
      toast.error("加载花花资产库失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAssets();
  }, [loadAssets]);

  const categories = useMemo(() => {
    const base = kindTab === "image" ? DEFAULT_IMAGE_CATEGORIES : DEFAULT_VOICE_CATEGORIES;
    return ["全部", ...base];
  }, [kindTab]);

  useEffect(() => {
    setCategoryFilter("全部");
  }, [kindTab]);

  const filteredAssets = useMemo(() => {
    const q = query.trim().toLowerCase();
    return allAssets.filter((a) => {
      if (a.kind !== kindTab) return false;
      if (scope === "shared" && a.visibility === "local") return false;
      if (scope === "local" && a.visibility !== "local" && !a.localSaved) return false;
      if (categoryFilter !== "全部" && a.category !== categoryFilter) return false;
      if (q) {
        const hay = [
          a.name,
          a.description,
          a.category,
          a.prompt,
          a.voiceMeta?.gender,
          a.voiceMeta?.style,
          a.voiceMeta?.sampleText,
          ...(a.tags || []),
        ]
          .filter(Boolean)
          .join(" ")
          .toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [allAssets, kindTab, scope, categoryFilter, query]);

  const imageCount = useMemo(() => allAssets.filter((a) => a.kind === "image").length, [allAssets]);
  const voiceCount = useMemo(() => allAssets.filter((a) => a.kind === "voice").length, [allAssets]);

  const togglePlayVoice = (asset: MediaAsset) => {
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
      toast.error("无法播放该音色样本");
    };
    void el.play().catch(() => setPlayingId(""));
  };

  const prepareFiles = useCallback((files: File[]) => {
    if (!files.length) return;
    const imgs = files.filter(
      (f) => /\.(png|jpe?g|webp|gif|bmp|svg|avif)$/i.test(f.name) || f.type.startsWith("image/")
    );
    const audios = files.filter(
      (f) => /\.(wav|mp3|m4a|flac|ogg|aac|webm|opus)$/i.test(f.name) || f.type.startsWith("audio/")
    );
    if (imgs.length > 0) {
      setPendingKind("image");
      setPendingFiles(imgs.slice(0, 8));
      setPendingName(imgs[0].name.replace(/\.[^.]+$/, ""));
      setPendingCategory(DEFAULT_IMAGE_CATEGORIES[0]);
      return;
    }
    if (audios.length > 0) {
      setPendingKind("voice");
      setPendingFiles(audios.slice(0, 1));
      setPendingName(audios[0].name.replace(/\.[^.]+$/, ""));
      setPendingCategory(DEFAULT_VOICE_CATEGORIES[0]);
      return;
    }
    toast.warning("请选择图片（PNG/JPG/WEBP）或音频（WAV/MP3/M4A/OGG）文件");
  }, []);

  const [pickUploadFiles, uploadInputNode] = useFilePicker(prepareFiles, {
    accept: ".png,.jpg,.jpeg,.webp,.gif,.svg,.wav,.mp3,.m4a,.flac,.ogg,.aac,image/*,audio/*",
    multiple: true,
  });

  const executeUpload = async (chosenVisibility: AssetVisibility) => {
    if (!pendingFiles.length) return;
    const cleanName = pendingName.trim() || pendingFiles[0].name.replace(/\.[^.]+$/, "");
    setUploading(true);
    try {
      const fd = new FormData();
      fd.append("kind", pendingKind);
      fd.append("name", cleanName);
      fd.append("category", pendingCategory);
      fd.append("prompt", pendingPrompt.trim());
      fd.append("canvasNodeKind", pendingKind === "voice" ? "audio" : "character");
      fd.append("visibility", chosenVisibility);
      fd.append("saveLocal", "true");
      for (let i = 0; i < pendingFiles.length; i++) {
        fd.append("files", pendingFiles[i]);
        fd.append("roleLabels", pendingKind === "image" ? (i === 0 ? "主视图" : `视角 ${i + 1}`) : "主样本");
      }

      const res = await api<{ asset?: MediaAsset }>("/api/v1/assets/upload", {
        method: "POST",
        body: fd,
      });

      const visMsg =
        chosenVisibility === "local"
          ? "仅自己可见"
          : chosenVisibility === "team"
            ? "团队内共享"
            : "已共享所有人";
      toast.success(`已上传「${res?.asset?.name || cleanName}」（${visMsg}）`);
      setKindTab(pendingKind);
      setPendingFiles([]);
      setPendingName("");
      setPendingPrompt("");
      await loadAssets();
    } catch (e) {
      toast.error("上传资产失败：" + errMsg(e));
    } finally {
      setUploading(false);
    }
  };

  const handleToggleVisibility = async (asset: MediaAsset) => {
    const nextVis: AssetVisibility = asset.visibility === "local" ? "public" : "local";
    setBusyId(asset.id);
    try {
      await api("/api/v1/assets/visibility", {
        method: "POST",
        body: { assetId: asset.id, visibility: nextVis },
      });
      setAllAssets((prev) => prev.map((x) => (x.id === asset.id ? { ...x, visibility: nextVis } : x)));
      toast.success(nextVis === "public" ? "已切换为共享所有人可见" : "已切换为仅自己可见");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyId("");
    }
  };

  const handleSaveLocal = async (asset: MediaAsset) => {
    setBusyId(asset.id);
    try {
      await api("/api/v1/assets/save-local", {
        method: "POST",
        body: { assetId: asset.id },
      });
      setAllAssets((prev) => prev.map((x) => (x.id === asset.id ? { ...x, localSaved: true } : x)));
      toast.success(`已将「${asset.name}」留存至本机资产目录`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyId("");
    }
  };

  const handleSend = async (asset: MediaAsset) => {
    setBusyId(asset.id);
    try {
      if (storageMode === "collab" && activeRoomId) {
        await api("/api/v1/assets/import-canvas", {
          method: "POST",
          body: {
            assetId: asset.id,
            targetRoomId: activeRoomId,
            canvasNodeKind: asset.canvasNodeKind || (asset.kind === "voice" ? "audio" : "character"),
            anchorX: 140,
            anchorY: 140,
          },
        }).catch(() => null);
      }
      onSendAssetToCanvas(asset, true);
    } finally {
      setBusyId("");
    }
  };

  const onDropZone = (e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer?.files?.length) return;
    e.preventDefault();
    e.stopPropagation();
    prepareFiles(Array.from(e.dataTransfer.files));
  };

  return (
    <div
      className={s.scrollPage}
      onDragOver={(e) => {
        if (e.dataTransfer?.types?.includes("Files")) e.preventDefault();
      }}
      onDrop={onDropZone}
    >
      {uploadInputNode}
      <div className={s.pageInner}>
        <div className={s.sectionHead}>
          <div>
            <h2 className={s.sectionTitle}>
              <FolderKanban size={19} style={{ color: "#D97706" }} />
              <span>花花资产库 · 图像资产与音色资产直连画布</span>
            </h2>
            <span className={s.sectionSub}>
              实时连通花花角色原画、场景参考图与角色音色资产（/api/v1/assets/media），支持上传时自主选择「仅自己可见」或「共享所有人」
            </span>
          </div>

          <div className="hh-row hh-gap-2">
            <Button variant="primary" icon={<UploadCloud size={14} />} onClick={pickUploadFiles}>
              上传图像 / 音色资产
            </Button>
            <Button variant="soft" icon={<RefreshCw size={14} />} onClick={() => void loadAssets()} disabled={loading}>
              刷新
            </Button>
          </div>
        </div>

        {/* 筛选控制条 */}
        <div className={s.studioCard} style={{ padding: "14px 16px" }}>
          <div className="hh-row-wrap hh-between hh-gap-3">
            <div className="hh-row-wrap hh-gap-2">
              <Segmented<MediaAssetKind>
                value={kindTab}
                onChange={setKindTab}
                items={[
                  { value: "image", label: `图像资产 (${imageCount})`, icon: <ImageIcon size={13} /> },
                  { value: "voice", label: `音色资产 (${voiceCount})`, icon: <Mic size={13} /> },
                ]}
              />
              <Segmented<AssetScopeFilter>
                value={scope}
                onChange={setScope}
                items={[
                  { value: "all", label: "全部范围" },
                  { value: "shared", label: "共享资产" },
                  { value: "local", label: "仅自己私存" },
                ]}
              />
            </div>

            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder={
                kindTab === "image"
                  ? "搜索角色设定、场景原画、标签或提示词…"
                  : "搜索角色声线、情绪样本或参考台词…"
              }
              style={{ width: 300, maxWidth: "100%" }}
            />
          </div>

          <div className={s.filterPills}>
            {categories.map((cat) => (
              <button
                key={cat}
                type="button"
                className={clsx(s.filterPill, categoryFilter === cat && s.filterPillActive)}
                onClick={() => setCategoryFilter(cat)}
              >
                {cat}
              </button>
            ))}
          </div>
        </div>

        {/* 资产网格 */}
        {loading ? (
          <LoadingBlock rows={5} label="正在同步花花图像与音色资产库…" />
        ) : filteredAssets.length === 0 ? (
          <EmptyState
            title={`当前分类下暂无${kindTab === "voice" ? "音色资产" : "图像资产"}`}
            description="点击右上角「上传图像 / 音色资产」（或直接将本地图片、音频拖入此页面），即可存入资产库并一键置入画布。"
            action={
              <Button variant="primary" icon={<UploadCloud size={14} />} onClick={pickUploadFiles}>
                立即上传{kindTab === "voice" ? "音色" : "图像"}资产
              </Button>
            }
          />
        ) : (
          <div className={s.cardsGrid}>
            {filteredAssets.map((asset) => {
              const isVoice = asset.kind === "voice";
              const isPlaying = playingId === asset.id;
              return (
                <article key={asset.id} className={s.assetCard}>
                  {isVoice ? (
                    <div
                      className={s.assetThumbBox}
                      style={{
                        height: 112,
                        background: "linear-gradient(135deg, #ECFDF5 0%, #FEF3C7 100%)",
                        padding: 16,
                      }}
                    >
                      <div className="hh-row hh-between" style={{ width: "100%" }}>
                        <Button
                          size="sm"
                          variant="primary"
                          icon={isPlaying ? <Pause size={13} /> : <Play size={13} />}
                          onClick={() => togglePlayVoice(asset)}
                        >
                          {isPlaying ? "暂停试听" : "试听音色"}
                        </Button>
                        <Badge
                          tone={asset.visibility === "local" ? "success" : "info"}
                          icon={asset.visibility === "local" ? <Lock size={10} /> : <Globe2 size={10} />}
                        >
                          {visibilityLabel(asset.visibility)}
                        </Badge>
                      </div>
                    </div>
                  ) : (
                    <div className={s.assetThumbBox}>
                      <img src={authMediaUrl(asset.mediaUrl)} alt={asset.name} loading="lazy" />
                    </div>
                  )}

                  <div className={s.assetCardBody}>
                    <div className="hh-row hh-between hh-gap-2">
                      <strong style={{ fontSize: 13.5 }} className="hh-ellipsis">
                        {asset.name}
                      </strong>
                      {!isVoice && (
                        <Badge
                          tone={asset.visibility === "local" ? "success" : "info"}
                          icon={asset.visibility === "local" ? <Lock size={10} /> : <Globe2 size={10} />}
                        >
                          {visibilityLabel(asset.visibility)}
                        </Badge>
                      )}
                    </div>

                    <span style={{ fontSize: 11.5, color: "var(--hc-text-3)" }}>
                      {asset.category} ·{" "}
                      {isVoice
                        ? [asset.voiceMeta?.gender, asset.voiceMeta?.style, formatDurationShort(asset.durationSec)]
                            .filter(Boolean)
                            .join(" · ")
                        : asset.width && asset.height
                          ? `${asset.width}×${asset.height}`
                          : formatBytesShort(asset.sizeBytes)}
                    </span>

                    {(asset.prompt || asset.voiceMeta?.sampleText) && (
                      <span
                        style={{
                          fontSize: 11.5,
                          color: "var(--hc-text-2)",
                          display: "-webkit-box",
                          WebkitLineClamp: 2,
                          WebkitBoxOrient: "vertical",
                          overflow: "hidden",
                        }}
                      >
                        {asset.voiceMeta?.sampleText ? `“${asset.voiceMeta.sampleText}”` : asset.prompt}
                      </span>
                    )}

                    <div className="hh-row hh-gap-1" style={{ marginTop: "auto", paddingTop: 6 }}>
                      <Button
                        size="sm"
                        variant="primary"
                        block
                        icon={<Waypoints size={12} />}
                        loading={busyId === asset.id}
                        onClick={() => void handleSend(asset)}
                      >
                        发送到当前画布
                      </Button>

                      {!asset.builtIn && (
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<Share2 size={12} />}
                          disabled={busyId === asset.id}
                          title={asset.visibility === "local" ? "切换为共享所有人" : "切换为仅自己可见"}
                          onClick={() => void handleToggleVisibility(asset)}
                        />
                      )}
                      <Button
                        size="sm"
                        variant={asset.localSaved ? "secondary" : "soft"}
                        icon={asset.localSaved ? <CheckCircle2 size={12} /> : <HardDrive size={12} />}
                        disabled={busyId === asset.id}
                        title="留存到本机目录"
                        onClick={() => void handleSaveLocal(asset)}
                      />
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>

      {/* 上传确认弹窗：显式选择「仅自己可见」或「共享所有人」 */}
      <Dialog
        open={pendingFiles.length > 0}
        size="md"
        title="上传资产并选择可见权限"
        description={`即将上传${pendingKind === "voice" ? "音色资产" : "图像资产"}至花花资产库，请选择保存方式：`}
        onClose={() => !uploading && setPendingFiles([])}
        footer={
          <>
            <Button onClick={() => setPendingFiles([])} disabled={uploading}>
              取消
            </Button>
            <Button
              variant="secondary"
              icon={<Lock size={14} />}
              loading={uploading}
              onClick={() => void executeUpload("local")}
            >
              仅自己可见
            </Button>
            <Button
              variant="soft"
              icon={<Users size={14} />}
              loading={uploading}
              onClick={() => void executeUpload("team")}
            >
              团队共享
            </Button>
            <Button
              variant="primary"
              icon={<Globe2 size={14} />}
              loading={uploading}
              onClick={() => void executeUpload("public")}
            >
              共享所有人
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <div className={s.paramGrid2}>
            <Field label={pendingKind === "voice" ? "音色名称" : "图像资产名称"} required>
              <Input
                value={pendingName}
                onChange={(e) => setPendingName(e.target.value)}
                placeholder="输入便于识别的资产名称"
              />
            </Field>
            <Field label="所属分类">
              <Select
                value={pendingCategory}
                options={(pendingKind === "voice" ? DEFAULT_VOICE_CATEGORIES : DEFAULT_IMAGE_CATEGORIES).map((c) => ({
                  value: c,
                  label: c,
                }))}
                onChange={(e) => setPendingCategory(e.target.value)}
              />
            </Field>
          </div>
          <Field label={pendingKind === "voice" ? "参考台词 / 声线说明（可选）" : "角色特征 / 画面锚点提示词（可选）"}>
            <Input
              value={pendingPrompt}
              onChange={(e) => setPendingPrompt(e.target.value)}
              placeholder="置入画布时将自动携带该提示词作为上游锚点上下文"
            />
          </Field>
          <div className={s.metaBox}>
            <span>已选文件（{pendingFiles.length}）：{pendingFiles.map((f) => f.name).join("、")}</span>
          </div>
        </div>
      </Dialog>
    </div>
  );
}

/* ================================================================ 通用资产库快选弹窗（供「创作 + 参考资产」及「节点检查器」调用） */
export function AssetVaultPickerModal({
  open,
  defaultKind = "image",
  onClose,
  onPick,
}: {
  open: boolean;
  defaultKind?: MediaAssetKind;
  onClose: () => void;
  onPick: (asset: MediaAsset) => void;
}) {
  const [kind, setKind] = useState<MediaAssetKind>(defaultKind);
  const [q, setQ] = useState("");
  const [items, setItems] = useState<MediaAsset[]>([]);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    setKind(defaultKind);
  }, [defaultKind, open]);

  useEffect(() => {
    if (!open) return;
    setLoading(true);
    api
      .get<{ items?: MediaAsset[] }>("/api/v1/assets", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => setItems(Array.isArray(res?.items) ? res.items : []))
      .catch(() => setItems([]))
      .finally(() => setLoading(false));
  }, [open]);

  const filtered = useMemo(() => {
    const norm = q.trim().toLowerCase();
    return items.filter((a) => {
      if (a.kind !== kind) return false;
      if (norm && !`${a.name} ${a.category} ${a.prompt || ""}`.toLowerCase().includes(norm)) return false;
      return true;
    });
  }, [items, kind, q]);

  return (
    <Dialog
      open={open}
      size="lg"
      title="选择花花参考资产"
      description="从花花图像资产库与音色资产库中选取参考锚点，自动连入画布保持风格一致"
      onClose={onClose}
      footer={<Button onClick={onClose}>关闭</Button>}
    >
      <div className="hh-col hh-gap-3">
        <div className="hh-row-wrap hh-between hh-gap-2">
          <Segmented<MediaAssetKind>
            value={kind}
            onChange={setKind}
            items={[
              { value: "image", label: "图像资产", icon: <ImageIcon size={13} /> },
              { value: "voice", label: "音色资产", icon: <Mic size={13} /> },
            ]}
          />
          <SearchInput
            size="sm"
            value={q}
            onChange={setQ}
            placeholder="搜索资产名称或分类…"
            style={{ width: 240 }}
          />
        </div>

        {loading ? (
          <LoadingBlock rows={4} label="正在读取花花资产库…" />
        ) : filtered.length === 0 ? (
          <EmptyState compact title="暂无匹配资产" description="可前往左侧「资产库」上传自定义角色图或音色样本。" />
        ) : (
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fill, minmax(185px, 1fr))",
              gap: 10,
              maxHeight: 420,
              overflowY: "auto",
              paddingRight: 4,
            }}
          >
            {filtered.map((asset) => (
              <div key={asset.id} className={s.assetCard}>
                {asset.kind === "image" ? (
                  <div className={s.assetThumbBox} style={{ height: 118 }}>
                    <img src={authMediaUrl(asset.mediaUrl)} alt={asset.name} loading="lazy" />
                  </div>
                ) : (
                  <div
                    className={s.assetThumbBox}
                    style={{ height: 72, background: "#ECFDF5", color: "#059669", fontWeight: 700, fontSize: 12 }}
                  >
                    🎙 {asset.voiceMeta?.gender || "音色"} · {formatDurationShort(asset.durationSec)}
                  </div>
                )}
                <div className={s.assetCardBody} style={{ padding: 10 }}>
                  <strong style={{ fontSize: 12.5 }} className="hh-ellipsis">
                    {asset.name}
                  </strong>
                  <span style={{ fontSize: 11, color: "var(--hc-text-3)" }}>{asset.category}</span>
                  <Button
                    size="sm"
                    variant="primary"
                    block
                    onClick={() => {
                      onPick(asset);
                      onClose();
                    }}
                  >
                    选用此资产
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </Dialog>
  );
}

export function mediaAssetToCanvasNode(asset: MediaAsset): { kind: NodeKind; overrides: Partial<CanvasNode> } {
  if (asset.kind === "voice") {
    return {
      kind: "audio",
      overrides: {
        title: `音色 · ${asset.name}`,
        prompt: asset.voiceMeta?.sampleText || asset.description || asset.name,
        mediaUrl: asset.mediaUrl,
        assetId: asset.id,
        status: "ready",
        producedModel: "花花音色资产库",
        audioSpec: { sourceType: "vault", emotion: asset.voiceMeta?.emotion || "自然叙事", speed: 1.0 },
      },
    };
  }
  const targetKind: NodeKind =
    asset.canvasNodeKind === "scene"
      ? "scene"
      : asset.canvasNodeKind === "image"
        ? "image"
        : "character";
  return {
    kind: targetKind,
    overrides: {
      title: `资产 · ${asset.name}`,
      prompt: asset.prompt || asset.description || `${asset.name} 视觉参考锚点`,
      mediaUrl: asset.mediaUrl,
      assetId: asset.id,
      status: "ready",
      producedModel: "花花图像资产库",
    },
  };
}
