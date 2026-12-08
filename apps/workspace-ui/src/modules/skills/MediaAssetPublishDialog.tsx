import { useEffect, useId, useMemo, useState } from "react";
import { Globe2, HardDrive, Image as ImageIcon, Lock, Mic, Plus, Save, Trash2, UploadCloud, Users } from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  Badge,
  Button,
  Dialog,
  Field,
  FormGrid,
  Input,
  Select,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import {
  DEFAULT_IMAGE_CATEGORIES,
  DEFAULT_VOICE_CATEGORIES,
  IMAGE_NODE_KIND_OPTIONS,
  VOICE_GENDER_OPTIONS,
  formatBytesShort,
  formatDurationShort,
  type AssetVisibility,
  type MediaAsset,
  type MediaAssetKind,
} from "./mediaTypes";
import s from "./SkillHub.module.css";

const ASSET_VISIBILITY_CARDS: Array<{
  value: AssetVisibility;
  title: string;
  desc: string;
  badge: string;
  icon: React.ReactNode;
}> = [
  {
    value: "public",
    title: "🌐 共享给所有人 (public)",
    desc: "发布至全员共享资产库，所有人均可浏览、试听、下载与一键连入画布",
    badge: "public",
    icon: <Globe2 size={15} />,
  },
  {
    value: "local",
    title: "🔒 仅自己私密保存 (local)",
    desc: "仅存入本机私密资产库，不对外公开，仅自己可见与连入画布",
    badge: "local",
    icon: <Lock size={15} />,
  },
  {
    value: "team",
    title: "👥 团队内共享 (team)",
    desc: "仅当前登录团队成员可见与协作调用",
    badge: "team",
    icon: <Users size={15} />,
  },
];

interface Props {
  open: boolean;
  initialKind: MediaAssetKind;
  editing: MediaAsset | null;
  initialFiles?: File[];
  onClose: () => void;
  onSaved: (asset: MediaAsset | null) => void;
}

interface PendingFileEntry {
  file: File;
  previewUrl: string;
  roleLabel: string;
}

export function MediaAssetPublishDialog({
  open,
  initialKind,
  editing,
  initialFiles,
  onClose,
  onSaved,
}: Props) {
  const catListId = useId();
  const [kind, setKind] = useState<MediaAssetKind>(initialKind);
  const [name, setName] = useState("");
  const [category, setCategory] = useState(
    initialKind === "voice" ? DEFAULT_VOICE_CATEGORIES[0] : DEFAULT_IMAGE_CATEGORIES[0]
  );
  const [visibility, setVisibility] = useState<AssetVisibility | "">("");
  const [saveLocal, setSaveLocal] = useState(true);
  const [tagsRaw, setTagsRaw] = useState("");
  const [description, setDescription] = useState("");
  const [prompt, setPrompt] = useState("");
  const [recommendedModel, setRecommendedModel] = useState("");
  const [canvasNodeKind, setCanvasNodeKind] = useState("character");

  // Voice-specific fields
  const [voiceGender, setVoiceGender] = useState("女声");
  const [voiceStyle, setVoiceStyle] = useState("");
  const [voiceEmotion, setVoiceEmotion] = useState("自然");
  const [voiceLanguage, setVoiceLanguage] = useState("中文");
  const [voiceSampleText, setVoiceSampleText] = useState("");
  const [detectedDuration, setDetectedDuration] = useState<number>(0);

  const [entries, setEntries] = useState<PendingFileEntry[]>([]);
  const [saving, setSaving] = useState(false);

  // Clean up object URLs on change/unmount
  useEffect(() => {
    return () => {
      entries.forEach((e) => URL.revokeObjectURL(e.previewUrl));
    };
  }, [entries]);

  const attachFiles = (incoming: File[], targetKind: MediaAssetKind) => {
    const allowedRe =
      targetKind === "image"
        ? /\.(png|jpe?g|webp|gif|bmp|svg|avif)$/i
        : /\.(wav|mp3|m4a|flac|ogg|aac|webm|opus)$/i;
    const valid = incoming.filter((f) => allowedRe.test(f.name) || f.type.startsWith(targetKind === "image" ? "image/" : "audio/"));
    if (valid.length === 0) {
      toast.warning(
        targetKind === "image"
          ? "请选择 PNG / JPG / WEBP / GIF / SVG 格式图片"
          : "请选择 WAV / MP3 / M4A / FLAC / OGG 格式声音音频"
      );
      return;
    }

    const mapped: PendingFileEntry[] = valid.slice(0, 8).map((file, idx) => ({
      file,
      previewUrl: URL.createObjectURL(file),
      roleLabel: targetKind === "image" ? (idx === 0 ? "主视图" : idx === 1 ? "侧面/细节" : `视角 ${idx + 1}`) : "主样本",
    }));

    setEntries((prev) => {
      const merged = targetKind === "voice" ? mapped.slice(0, 1) : [...prev, ...mapped].slice(0, 8);
      return merged;
    });

    if (!name.trim() && valid[0]) {
      setName(valid[0].name.replace(/\.[^.]+$/, ""));
    }

    if (targetKind === "voice" && mapped[0]) {
      const audio = new Audio(mapped[0].previewUrl);
      audio.onloadedmetadata = () => {
        if (Number.isFinite(audio.duration) && audio.duration > 0) {
          setDetectedDuration(Math.round(audio.duration * 100) / 100);
        }
      };
    }
  };

  useEffect(() => {
    if (!open) return;
    if (editing) {
      setKind(editing.kind);
      setName(editing.name || "");
      setCategory(
        editing.category ||
          (editing.kind === "voice" ? DEFAULT_VOICE_CATEGORIES[0] : DEFAULT_IMAGE_CATEGORIES[0])
      );
      setVisibility((editing.visibility as AssetVisibility) || "public");
      setSaveLocal(Boolean(editing.localSaved));
      setTagsRaw((editing.tags || []).join(", "));
      setDescription(editing.description || "");
      setPrompt(editing.prompt || "");
      setRecommendedModel(editing.recommendedModel || "");
      setCanvasNodeKind(editing.canvasNodeKind || (editing.kind === "voice" ? "audio" : "character"));
      setVoiceGender(editing.voiceMeta?.gender || "女声");
      setVoiceStyle(editing.voiceMeta?.style || "");
      setVoiceEmotion(editing.voiceMeta?.emotion || "自然");
      setVoiceLanguage(editing.voiceMeta?.language || "中文");
      setVoiceSampleText(editing.voiceMeta?.sampleText || "");
      setDetectedDuration(editing.durationSec || editing.voiceMeta?.durationSec || 0);
      setEntries([]);
    } else {
      const k = initialKind;
      setKind(k);
      setName("");
      setCategory(k === "voice" ? DEFAULT_VOICE_CATEGORIES[0] : DEFAULT_IMAGE_CATEGORIES[0]);
      setVisibility("");
      setSaveLocal(true);
      setTagsRaw("");
      setDescription("");
      setPrompt("");
      setRecommendedModel(k === "voice" ? "Index-TTS2" : "gpt-image-1");
      setCanvasNodeKind(k === "voice" ? "audio" : "character");
      setVoiceGender("女声");
      setVoiceStyle("");
      setVoiceEmotion("自然");
      setVoiceLanguage("中文");
      setVoiceSampleText("");
      setDetectedDuration(0);
      setEntries([]);
      if (initialFiles && initialFiles.length > 0) {
        attachFiles(initialFiles, k);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, editing, initialKind]);

  const [pickFiles, fileInput] = useFilePicker(
    (files) => attachFiles(files, kind),
    {
      accept:
        kind === "image"
          ? "image/png,image/jpeg,image/webp,image/gif,image/svg+xml,.png,.jpg,.jpeg,.webp,.gif,.svg"
          : "audio/wav,audio/mpeg,audio/mp4,audio/flac,audio/ogg,.wav,.mp3,.m4a,.flac,.ogg,.aac,.webm",
      multiple: kind === "image",
    }
  );

  const categories = useMemo(
    () => (kind === "voice" ? DEFAULT_VOICE_CATEGORIES : DEFAULT_IMAGE_CATEGORIES),
    [kind]
  );

  const handleKindSwitch = (next: MediaAssetKind) => {
    if (editing || next === kind) return;
    entries.forEach((e) => URL.revokeObjectURL(e.previewUrl));
    setEntries([]);
    setKind(next);
    setCategory(next === "voice" ? DEFAULT_VOICE_CATEGORIES[0] : DEFAULT_IMAGE_CATEGORIES[0]);
    setRecommendedModel(next === "voice" ? "Index-TTS2" : "gpt-image-1");
    setCanvasNodeKind(next === "voice" ? "audio" : "character");
  };

  const handleRemoveEntry = (idx: number) => {
    setEntries((prev) => {
      const target = prev[idx];
      if (target) URL.revokeObjectURL(target.previewUrl);
      return prev.filter((_, i) => i !== idx);
    });
  };

  const handleSubmit = async () => {
    const cleanName = name.trim();
    if (!cleanName) {
      toast.warning(kind === "image" ? "请填写资产图名称" : "请填写声音名称");
      return;
    }
    if (!visibility) {
      toast.warning("请先选择「是否共享给所有人」（共享给所有人 / 仅自己私密保存 / 团队内共享）");
      return;
    }

    const tags = tagsRaw
      .split(/[,，]/)
      .map((t) => t.trim())
      .filter(Boolean);

    setSaving(true);
    try {
      if (editing) {
        const res = await api<{ asset?: MediaAsset }>(`/api/v1/assets/${encodeURIComponent(editing.id)}`, {
          method: "PUT",
          body: {
            name: cleanName,
            category: category.trim() || categories[0],
            description: description.trim(),
            prompt: prompt.trim(),
            recommendedModel: recommendedModel.trim(),
            canvasNodeKind: kind === "voice" ? "audio" : canvasNodeKind,
            visibility,
            tags,
            ...(kind === "voice"
              ? {
                  voiceMeta: {
                    gender: voiceGender,
                    style: voiceStyle.trim(),
                    emotion: voiceEmotion.trim(),
                    language: voiceLanguage.trim() || "中文",
                    sampleText: voiceSampleText.trim(),
                    durationSec: detectedDuration || editing.durationSec || 0,
                  },
                }
              : {}),
          },
        });
        toast.success(`已更新「${cleanName}」`);
        onSaved(res?.asset || null);
        onClose();
        return;
      }

      if (entries.length === 0) {
        toast.warning(kind === "image" ? "请至少选择一张资产图文件" : "请先选择声音音频文件");
        return;
      }

      const fd = new FormData();
      fd.append("kind", kind);
      fd.append("name", cleanName);
      fd.append("category", category.trim() || categories[0]);
      fd.append("description", description.trim());
      fd.append("prompt", prompt.trim());
      fd.append("recommendedModel", recommendedModel.trim());
      fd.append("canvasNodeKind", kind === "voice" ? "audio" : canvasNodeKind);
      fd.append("visibility", visibility);
      fd.append("saveLocal", saveLocal || visibility === "local" ? "true" : "false");
      fd.append("tags", tags.join(","));

      if (kind === "voice") {
        fd.append("voiceGender", voiceGender);
        fd.append("voiceStyle", voiceStyle.trim());
        fd.append("voiceEmotion", voiceEmotion.trim());
        fd.append("voiceLanguage", voiceLanguage.trim() || "中文");
        fd.append("voiceSampleText", voiceSampleText.trim());
        if (detectedDuration > 0) fd.append("durationSec", String(detectedDuration));
      }

      for (const entry of entries) {
        fd.append("files", entry.file);
        fd.append("roleLabels", entry.roleLabel || "");
      }

      const res = await api<{ asset?: MediaAsset }>("/api/v1/assets/upload", {
        method: "POST",
        body: fd,
      });
      const modeTip =
        visibility === "local"
          ? "（已留存本地私库，仅自己可见）"
          : visibility === "team"
            ? "（已共享至团队资产库）"
            : "（已公开共享，随时可连接画布）";
      toast.success(`已入库「${res?.asset?.name || cleanName}」${modeTip}`);
      onSaved(res?.asset || null);
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={
        editing
          ? `编辑${editing.kind === "voice" ? "声音" : "资产图"}：${editing.name}`
          : kind === "voice"
            ? "上传并发布声音资产"
            : "上传并发布资产图（支持多图三视图）"
      }
      description="入库前请明确选择「共享给所有人」或「仅自己私密保存」，并可随时一键连入影策无限画布与协作画布"
      footer={
        <>
          <Button onClick={onClose} disabled={saving}>
            取消
          </Button>
          <Button
            variant="primary"
            icon={editing ? <Save /> : <Plus />}
            loading={saving}
            onClick={handleSubmit}
          >
            {editing
              ? "保存修改"
              : visibility === "local"
                ? "仅自己私密保存"
                : visibility === "team"
                  ? "发布至团队共享"
                  : visibility === "public"
                    ? "发布并共享给所有人"
                    : "请选择是否共享后入库"}
          </Button>
        </>
      }
    >
      {fileInput}
      <div className="hh-col hh-gap-3">
        {!editing && (
          <div className="hh-row hh-gap-2">
            <Button
              size="sm"
              variant={kind === "image" ? "primary" : "secondary"}
              icon={<ImageIcon size={14} />}
              onClick={() => handleKindSwitch("image")}
            >
              资产图（角色 / 场景 / 道具 / 参考图）
            </Button>
            <Button
              size="sm"
              variant={kind === "voice" ? "primary" : "secondary"}
              icon={<Mic size={14} />}
              onClick={() => handleKindSwitch("voice")}
            >
              声音库（角色音色 / 克隆干声 / 旁白 / 音效）
            </Button>
          </div>
        )}

        {/* 文件选择与实时预览区（仅新建上传时展示） */}
        {!editing && (
          <div className={s.uploadPanel}>
            <div className="hh-row-wrap hh-between hh-gap-2">
              <div className="hh-col" style={{ gap: 2 }}>
                <strong className="hh-small">
                  {kind === "image" ? "选择资产图片（支持单张或最多 8 张多视角图集）" : "选择声音音频文件"}
                </strong>
                <span className="hh-xs hh-subtle">
                  {kind === "image"
                    ? "支持 PNG / JPG / WEBP / GIF / SVG，自动提取分辨率与画幅比例"
                    : "支持 WAV / MP3 / M4A / FLAC / OGG，上传前可直接在线试听"}
                </span>
              </div>
              <Button size="sm" variant="soft" icon={<UploadCloud size={14} />} onClick={pickFiles}>
                {entries.length > 0 ? (kind === "image" ? "继续添加图片" : "更换音频文件") : "选择本地文件"}
              </Button>
            </div>

            {entries.length > 0 && kind === "image" && (
              <div className={s.uploadThumbGrid}>
                {entries.map((entry, idx) => (
                  <div key={`${entry.file.name}-${idx}`} className={s.uploadThumbCard}>
                    <img src={entry.previewUrl} alt={entry.file.name} className={s.uploadThumbImg} />
                    <Input
                      value={entry.roleLabel}
                      placeholder="视角标签"
                      onChange={(e) => {
                        const val = e.target.value;
                        setEntries((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, roleLabel: val } : item))
                        );
                      }}
                    />
                    <div className="hh-row hh-between hh-gap-1">
                      <span className="hh-xs hh-subtle hh-ellipsis">{formatBytesShort(entry.file.size)}</span>
                      <button
                        type="button"
                        className={s.uploadRemoveBtn}
                        onClick={() => handleRemoveEntry(idx)}
                        title="移除"
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}

            {entries.length > 0 && kind === "voice" && (
              <div className={s.uploadAudioPreview}>
                <div className="hh-row hh-between hh-gap-2">
                  <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
                    <Badge tone="accent">{entries[0].file.name.split(".").pop()?.toUpperCase() || "AUDIO"}</Badge>
                    <span className="hh-small hh-ellipsis">{entries[0].file.name}</span>
                  </div>
                  <span className="hh-xs hh-subtle">
                    {detectedDuration > 0 ? formatDurationShort(detectedDuration) : "--:--"} ·{" "}
                    {formatBytesShort(entries[0].file.size)}
                  </span>
                </div>
                <audio controls src={entries[0].previewUrl} style={{ width: "100%", height: 36 }} />
              </div>
            )}
          </div>
        )}

        {/* 显式必选：上传之后是否共享给所有人 */}
        <Field label="是否共享给所有人？（必选）" required>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fit, minmax(185px, 1fr))",
              gap: 10,
            }}
          >
            {ASSET_VISIBILITY_CARDS.map((card) => {
              const active = visibility === card.value;
              return (
                <button
                  key={card.value}
                  type="button"
                  onClick={() => setVisibility(card.value)}
                  style={{
                    textAlign: "left",
                    padding: "10px 12px",
                    borderRadius: "var(--r-md)",
                    border: active ? "2px solid var(--accent)" : "1px solid var(--border)",
                    background: active ? "var(--accent-soft)" : "var(--surface-2)",
                    color: "var(--text)",
                    cursor: "pointer",
                    display: "flex",
                    flexDirection: "column",
                    gap: 4,
                    transition: "all 0.15s ease",
                  }}
                >
                  <div className="hh-row hh-between hh-gap-1" style={{ width: "100%" }}>
                    <strong className="hh-small">{card.title}</strong>
                    <Badge tone={active ? "accent" : "neutral"}>{card.badge}</Badge>
                  </div>
                  <span className="hh-xs hh-muted" style={{ lineHeight: 1.45 }}>
                    {card.desc}
                  </span>
                </button>
              );
            })}
          </div>
          <div
            className="hh-row hh-gap-1 hh-xs hh-subtle"
            style={{
              marginTop: 6,
              padding: "6px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px dashed var(--border)",
            }}
          >
            <HardDrive size={12} style={{ flexShrink: 0 }} />
            <span>
              图像/音频资产存储：本机 local-assets/{"{images,voices}"} 与 assethub/media · 共享资产存于服务器 /data/assethub/media
            </span>
          </div>
        </Field>

        <FormGrid cols={2}>
          <Field label={kind === "image" ? "资产图名称" : "声音名称"} required>
            <Input
              value={name}
              placeholder={
                kind === "image"
                  ? "例如：男主战损三视图 / 雨夜霓虹古巷"
                  : "例如：清冷御姐女主干声 / 热血少年配音"
              }
              onChange={(e) => setName(e.target.value)}
            />
          </Field>

          <Field label="资产分类">
            <Input
              value={category}
              list={catListId}
              onChange={(e) => setCategory(e.target.value)}
            />
            <datalist id={catListId}>
              {categories.map((c) => (
                <option key={c} value={c} />
              ))}
            </datalist>
          </Field>

          <Field label="标签（逗号分隔）" className="hh-span-all">
            <Input
              value={tagsRaw}
              placeholder={kind === "image" ? "角色三视图, 古风, 蓝青色" : "女声, 御姐, 克隆干声"}
              onChange={(e) => setTagsRaw(e.target.value)}
            />
          </Field>

          {kind === "image" ? (
            <>
              <Field label="连入画布默认节点类型">
                <Select
                  value={canvasNodeKind}
                  options={IMAGE_NODE_KIND_OPTIONS}
                  onChange={(e) => setCanvasNodeKind(e.target.value)}
                />
              </Field>
              <Field label="推荐生图 / 一致性模型">
                <Input
                  value={recommendedModel}
                  placeholder="gpt-image-1 / seedream-3.0"
                  onChange={(e) => setRecommendedModel(e.target.value)}
                />
              </Field>
            </>
          ) : (
            <>
              <Field label="声线分类">
                <Select
                  value={voiceGender}
                  options={VOICE_GENDER_OPTIONS}
                  onChange={(e) => setVoiceGender(e.target.value)}
                />
              </Field>
              <Field label="风格与情绪（如：温柔御姐 / 悲伤）">
                <div className="hh-row hh-gap-2">
                  <Input value={voiceStyle} placeholder="声线风格" onChange={(e) => setVoiceStyle(e.target.value)} />
                  <Input value={voiceEmotion} placeholder="情绪" onChange={(e) => setVoiceEmotion(e.target.value)} />
                </div>
              </Field>
              <Field label="推荐配音 / 克隆模型">
                <Input
                  value={recommendedModel}
                  placeholder="Index-TTS2 / VoxCPM2 / gpt-4o-mini-tts"
                  onChange={(e) => setRecommendedModel(e.target.value)}
                />
              </Field>
              <Field label="语种">
                <Input value={voiceLanguage} placeholder="中文 / 英文 / 日语" onChange={(e) => setVoiceLanguage(e.target.value)} />
              </Field>
            </>
          )}
        </FormGrid>

        {kind === "voice" && (
          <Field label="参考台词文本" hint="克隆音色或连入画布音频节点时自动附带此文本">
            <Textarea
              rows={2}
              value={voiceSampleText}
              placeholder="输入这段参考音频对应的台词，便于 Index-TTS2 / VoxCPM2 克隆复用…"
              onChange={(e) => setVoiceSampleText(e.target.value)}
            />
          </Field>
        )}

        <Field
          label={kind === "image" ? "复现 / 一致性提示词 Prompt（可选）" : "配音语气指令（可选）"}
          hint="一键连入画布时将自动注入节点 Prompt，方便直接二次生图或生视频"
        >
          <Textarea
            rows={3}
            mono={kind === "image"}
            value={prompt}
            placeholder={
              kind === "image"
                ? "例如：古风女主三视图，五官一致，黛青汉服，柔和棚拍光 --ar 16:9"
                : "例如：语速偏慢、克制温柔、收尾略带叹息感"
            }
            onChange={(e) => setPrompt(e.target.value)}
          />
        </Field>

        <Field label="用途与备注说明（可选）">
          <Input
            value={description}
            placeholder="简述适用剧目、镜头场景或使用注意事项"
            onChange={(e) => setDescription(e.target.value)}
          />
        </Field>

        {!editing && (
          <Switch
            checked={saveLocal || visibility === "local"}
            disabled={visibility === "local"}
            label="同时留存原文件到我的本机资产库目录（离线可随时调用与在资源管理器中打开）"
            onChange={setSaveLocal}
          />
        )}
      </div>
    </Dialog>
  );
}
