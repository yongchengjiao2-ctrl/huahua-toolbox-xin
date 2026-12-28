import { useEffect, useState } from "react";
import {
  CheckCircle2,
  Copy,
  Download,
  Edit3,
  FolderOpen,
  Globe2,
  HardDrive,
  Lock,
  Mic,
  Trash2,
  Users,
  Zap,
} from "lucide-react";
import { authMediaUrl, effectiveUserId, isAdmin } from "@/core/conn";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
import { copyText, fmtDateTime } from "@/core/format";
import { navigate } from "@/core/router";
import { Badge, Button, Divider, KeyValue, SectionTitle, Select, Sheet, Tag, toast } from "@/ui";
import {
  ASSET_VISIBILITY_OPTIONS,
  IMAGE_NODE_KIND_OPTIONS,
  formatBytesShort,
  formatDurationShort,
  visibilityLabel,
  type AssetVisibility,
  type MediaAsset,
} from "./mediaTypes";
import s from "./SkillHub.module.css";

interface Props {
  asset: MediaAsset | null;
  importing: boolean;
  savingLocal: boolean;
  changingVis: boolean;
  onClose: () => void;
  onImportCanvas: (asset: MediaAsset, nodeKind?: string) => void;
  onSaveLocal: (asset: MediaAsset) => void;
  onChangeVisibility: (asset: MediaAsset, nextVis: AssetVisibility) => void;
  onDownload: (asset: MediaAsset, fileId?: string) => void;
  onEdit: (asset: MediaAsset) => void;
  onDelete: (asset: MediaAsset) => void;
}

export function MediaAssetDetailSheet({
  asset,
  importing,
  savingLocal,
  changingVis,
  onClose,
  onImportCanvas,
  onSaveLocal,
  onChangeVisibility,
  onDownload,
  onEdit,
  onDelete,
}: Props) {
  const [activeFileIdx, setActiveFileIdx] = useState(0);
  const [importNodeKind, setImportNodeKind] = useState<string>("character");

  useEffect(() => {
    setActiveFileIdx(0);
    if (asset) {
      setImportNodeKind(asset.canvasNodeKind || (asset.kind === "voice" ? "audio" : "character"));
    }
  }, [asset?.id, asset?.canvasNodeKind, asset?.kind]);

  if (!asset) return null;

  const isVoice = asset.kind === "voice";
  const isVideo = asset.kind === "video";
  const files = asset.files || [];
  const currentFile = files[activeFileIdx] || files[0];
  const currentMediaUrl = authMediaUrl(currentFile?.mediaUrl || asset.mediaUrl);
  const canManage = !asset.builtIn && (isAdmin() || (asset.authorId && asset.authorId === effectiveUserId()));
  const inShell = isInDesktopShell();

  const handleCopyText = async (txt: string, label: string) => {
    if (!txt) return;
    const ok = await copyText(txt);
    if (ok) toast.success(`已复制${label}`);
    else toast.error("复制失败");
  };

  return (
    <Sheet
      open={Boolean(asset)}
      onClose={onClose}
      title={asset.name}
      width={580}
      actions={
        canManage ? (
          <div className="hh-row hh-gap-1">
            <Button size="sm" variant="ghost" icon={<Edit3 />} onClick={() => onEdit(asset)}>
              编辑
            </Button>
            <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={() => onDelete(asset)}>
              删除
            </Button>
          </div>
        ) : undefined
      }
      footer={
        <div className="hh-row-wrap hh-between hh-gap-2" style={{ width: "100%" }}>
          <div className="hh-row-wrap hh-gap-1">
            <Button
              size="sm"
              icon={<Download />}
              onClick={() => onDownload(asset, files.length === 1 ? currentFile?.id : undefined)}
            >
              {files.length > 1 ? `打包下载 (${files.length})` : "下载原文件"}
            </Button>
            <Button
              size="sm"
              variant={asset.localSaved ? "soft" : "secondary"}
              icon={asset.localSaved ? <CheckCircle2 /> : <HardDrive />}
              loading={savingLocal}
              onClick={() => onSaveLocal(asset)}
            >
              {asset.localSaved ? "已存本地 · 重新同步" : "留存到本地"}
            </Button>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            {isVoice && (
              <Button
                size="sm"
                variant="secondary"
                icon={<Mic />}
                onClick={() => {
                  onClose();
                  navigate("tts-studio");
                }}
              >
                去配音工坊
              </Button>
            )}
            <Button variant="soft" size="sm" icon={<Zap />} disabled title="暂不支持从这里直接放进画布。图片和视频可以在画布的素材选择里，从「花花素材库」选用">
              入画布（暂不支持）
            </Button>
          </div>
        </div>
      }
    >
      <div className="hh-col hh-gap-4">
        {/* 状态与共享徽标 */}
        <div className="hh-row-wrap hh-gap-2">
          <Badge tone={isVoice ? "warning" : isVideo ? "accent" : "info"}>{isVoice ? "声音资产" : isVideo ? "视频素材" : "视觉资产图"}</Badge>
          <Badge tone="neutral">{asset.category}</Badge>
          <Badge
            tone={asset.visibility === "local" ? "success" : asset.visibility === "team" ? "info" : "accent"}
            icon={
              asset.visibility === "local" ? (
                <Lock size={10} />
              ) : asset.visibility === "team" ? (
                <Users size={10} />
              ) : (
                <Globe2 size={10} />
              )
            }
          >
            {visibilityLabel(asset.visibility)}
          </Badge>
          {asset.localSaved && (
            <Badge tone="success" icon={<CheckCircle2 size={10} />}>
              已留存本地
            </Badge>
          )}
          {asset.builtIn && <Badge tone="success">官方示范</Badge>}
        </div>

        {/* 媒体预览区：多图画廊 / 完整音频播放器 */}
        {isVoice ? (
          <div className={s.detailVoiceBox}>
            <div className="hh-row-wrap hh-between hh-gap-2">
              <div className="hh-row-wrap hh-gap-1">
                {asset.voiceMeta?.gender && <Badge tone="accent">{asset.voiceMeta.gender}</Badge>}
                {asset.voiceMeta?.style && <Badge tone="info">{asset.voiceMeta.style}</Badge>}
                {asset.voiceMeta?.emotion && <Badge tone="neutral">{asset.voiceMeta.emotion}</Badge>}
                {asset.voiceMeta?.language && <Badge tone="neutral">{asset.voiceMeta.language}</Badge>}
              </div>
              <span className="hh-xs hh-subtle hh-mono">
                {formatDurationShort(currentFile?.durationSec || asset.durationSec)}
                {currentFile?.sampleRate ? ` · ${(currentFile.sampleRate / 1000).toFixed(1)}kHz` : ""}
              </span>
            </div>
            <audio key={currentMediaUrl} controls preload="metadata" src={currentMediaUrl} style={{ width: "100%" }} />
          </div>
        ) : (
          <div className="hh-col hh-gap-2">
            <div className={s.detailImageStage}>
              {asset.kind === "video" ? (
                <video
                  key={currentMediaUrl}
                  src={currentMediaUrl}
                  controls
                  playsInline
                  preload="metadata"
                  className={s.detailImageMain}
                />
              ) : (
                <img src={currentMediaUrl} alt={asset.name} className={s.detailImageMain} />
              )}
            </div>
            {files.length > 1 && (
              <div className={s.detailThumbStrip}>
                {files.map((f, idx) => (
                  <button
                    key={f.id}
                    type="button"
                    className={`${s.detailThumbBtn} ${idx === activeFileIdx ? s.detailThumbBtnActive : ""}`}
                    onClick={() => setActiveFileIdx(idx)}
                  >
                    <img src={authMediaUrl(f.mediaUrl)} alt={f.roleLabel || f.filename} />
                    <span>{f.roleLabel || `图 ${idx + 1}`}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {/* 画布连接模式选择 + 共享/本地私存一键切换 */}
        <div className={s.detailControlBox}>
          {!isVoice && !isVideo && (
            <div className="hh-row-wrap hh-between hh-gap-2">
              <span className="hh-xs hh-muted">连入画布节点类型</span>
              <Select
                size="sm"
                value={importNodeKind}
                options={IMAGE_NODE_KIND_OPTIONS}
                onChange={(e) => setImportNodeKind(e.target.value)}
                style={{ minWidth: 210 }}
              />
            </div>
          )}

          {canManage && (
            <div className="hh-row-wrap hh-between hh-gap-2">
              <span className="hh-xs hh-muted">共享 / 私存状态（随时切换）</span>
              <div className="hh-row hh-gap-1">
                {ASSET_VISIBILITY_OPTIONS.map((opt) => (
                  <Button
                    key={opt.value}
                    size="sm"
                    variant={asset.visibility === opt.value ? "primary" : "ghost"}
                    disabled={changingVis || asset.visibility === opt.value}
                    onClick={() => onChangeVisibility(asset, opt.value)}
                  >
                    {opt.short}
                  </Button>
                ))}
              </div>
            </div>
          )}

          {asset.localVaultPath && (
            <div className="hh-row-wrap hh-between hh-gap-2">
              <span className="hh-xs hh-subtle hh-mono hh-ellipsis" title={asset.localVaultPath} style={{ flex: 1 }}>
                本地留存路径：{asset.localVaultPath}
              </span>
              {inShell ? (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<FolderOpen size={12} />}
                  onClick={() => openInExplorer(asset.localVaultPath!, false)}
                >
                  打开目录
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Copy size={12} />}
                  onClick={() => handleCopyText(asset.localVaultPath!, "本地目录路径")}
                >
                  复制路径
                </Button>
              )}
            </div>
          )}
        </div>

        <KeyValue
          items={[
            ["作者", asset.authorName || "团队"],
            [
              isVoice ? "音频规格" : isVideo ? "视频规格" : "图片规格",
              isVoice || isVideo
                ? `${formatDurationShort(asset.durationSec)} · ${formatBytesShort(asset.sizeBytes)} · ${(currentFile?.format || (isVideo ? "mp4" : "wav")).toUpperCase()}`
                : `${asset.width || "--"}×${asset.height || "--"}${asset.aspectRatio ? ` (${asset.aspectRatio})` : ""} · ${formatBytesShort(asset.sizeBytes)}`,
            ],
            ["推荐模型", asset.recommendedModel || (isVoice ? "Index-TTS2" : isVideo ? "—" : "gpt-image-1")],
            ["互动统计", `入画布 ${asset.importsCount || 0} · 下载 ${asset.downloads || 0} · 点赞 ${asset.likes || 0}`],
            ["更新时间", fmtDateTime(asset.updatedAt || asset.createdAt)],
          ]}
        />

        {(asset.tags || []).length > 0 && (
          <div className={s.tagRow}>
            {asset.tags!.map((t) => (
              <Tag key={t}>#{t}</Tag>
            ))}
          </div>
        )}

        {isVoice && asset.voiceMeta?.sampleText && (
          <>
            <Divider />
            <div className="hh-col hh-gap-2">
              <div className="hh-row hh-between">
                <SectionTitle>参考台词文本</SectionTitle>
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Copy size={12} />}
                  onClick={() => handleCopyText(asset.voiceMeta!.sampleText!, "参考台词")}
                >
                  复制台词
                </Button>
              </div>
              <div className={s.guideBox}>{asset.voiceMeta.sampleText}</div>
            </div>
          </>
        )}

        {asset.prompt && (
          <>
            <Divider />
            <div className="hh-col hh-gap-2">
              <div className="hh-row hh-between">
                <SectionTitle>{isVoice ? "配音语气指令" : "复现 / 一致性提示词 Prompt"}</SectionTitle>
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Copy size={12} />}
                  onClick={() => handleCopyText(asset.prompt!, isVoice ? "语气指令" : "提示词")}
                >
                  复制
                </Button>
              </div>
              <div className={s.promptBox}>{asset.prompt}</div>
            </div>
          </>
        )}

        {asset.description && (
          <>
            <Divider />
            <div className="hh-col hh-gap-2">
              <SectionTitle>使用说明</SectionTitle>
              <div className={s.guideBox}>{asset.description}</div>
            </div>
          </>
        )}
      </div>
    </Sheet>
  );
}
