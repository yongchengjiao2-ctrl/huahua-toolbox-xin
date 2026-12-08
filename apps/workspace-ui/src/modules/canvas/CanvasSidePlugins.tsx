import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Download,
  Eraser,
  ExternalLink,
  FileText,
  Image as ImageIcon,
  Mic,
  Music,
  Pause,
  Play,
  Plus,
  Puzzle,
  Save,
  Scissors,
  Search,
  Sparkles,
  StickyNote,
  Swords,
  Volume2,
  X,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  isInDesktopShell,
  openDetachedTool,
  openHuahuaWeftcut,
  openTiktokDownloader,
} from "@/core/desktop";
import { clsx } from "@/core/format";
import { Badge, Button, Input, Select, Textarea, toast } from "@/ui";
import {
  DEFAULT_STORYBOARD,
  type CanvasNode,
  type NodeKind,
} from "./types";
import s from "./canvas.module.css";

export type SidePluginTab =
  | "copy"
  | "cover"
  | "combat"
  | "tts"
  | "bgm"
  | "memo"
  | "launch";

interface CanvasSidePluginsProps {
  open: boolean;
  onClose: () => void;
  onInsertNode: (kind: NodeKind, overrides: Partial<CanvasNode>) => void;
}

interface TtsVoiceOption {
  id: string;
  name: string;
  styleTag?: string;
}

interface AudioLibTrack {
  id: string;
  name: string;
  category?: string;
  durationSeconds?: number;
  streamUrl?: string;
  streamV2Url?: string;
}

interface StudioMemoItem {
  id: string;
  title: string;
  content: string;
  updatedAt?: string;
}

const FALLBACK_TTS_VOICES: TtsVoiceOption[] = [
  { id: "zh_female_qingleng", name: "清冷御姐 · 女主", styleTag: "短剧女主" },
  { id: "zh_male_chenwen", name: "深沉低音 · 男主", styleTag: "豪门霸总" },
  { id: "zh_male_narrator", name: "电影悬疑 · 旁白", styleTag: "解说旁白" },
  { id: "zh_female_shaonv", name: "灵动清甜 · 少女", styleTag: "古风漫剧" },
];

const PLUGIN_TABS: Array<{
  id: SidePluginTab;
  shortLabel: string;
  title: string;
  Icon: typeof FileText;
}> = [
  { id: "copy", shortLabel: "文案切分", title: "文案快筛与短句切分", Icon: FileText },
  { id: "cover", shortLabel: "爆款封面", title: "短剧爆款封面构图器", Icon: ImageIcon },
  { id: "combat", shortLabel: "打戏速成", title: "打戏运镜速成", Icon: Swords },
  { id: "tts", shortLabel: "角色试音", title: "TTS 角色快速试音", Icon: Mic },
  { id: "bgm", shortLabel: "配乐速查", title: "全网音乐音效速查", Icon: Music },
  { id: "memo", shortLabel: "随手便签", title: "随手备忘便签", Icon: StickyNote },
  { id: "launch", shortLabel: "外部工具", title: "快捷唤起外部工具", Icon: ExternalLink },
];

/** 本地标点感知 ≤maxLen 字短剧呼吸短句切分器（后端离线时零延迟回退） */
function splitShortDramaLines(raw: string, maxLen = 18): string[] {
  const cleaned = raw
    .replace(/\r\n/g, "\n")
    .replace(/[ \t]+/g, " ")
    .trim();
  if (!cleaned) return [];

  const coarse = cleaned
    .split(/[\n。！？!?；;…]+/)
    .map((x) => x.trim())
    .filter(Boolean);

  const result: string[] = [];
  for (const seg of coarse) {
    if (seg.length <= maxLen) {
      result.push(seg);
      continue;
    }
    const subParts = seg
      .split(/[，,、：:]+/)
      .map((x) => x.trim())
      .filter(Boolean);
    for (const sub of subParts) {
      if (sub.length <= maxLen) {
        result.push(sub);
      } else {
        for (let i = 0; i < sub.length; i += maxLen) {
          const chunk = sub.slice(i, i + maxLen).trim();
          if (chunk) result.push(chunk);
        }
      }
    }
  }
  return result;
}

export function CanvasSidePlugins({
  open,
  onClose,
  onInsertNode,
}: CanvasSidePluginsProps) {
  const [activeTab, setActiveTab] = useState<SidePluginTab>("copy");
  const inDesktop = isInDesktopShell();

  // ==================== 1. 文案快筛与短句切分 ====================
  const [copyInput, setCopyInput] = useState("");
  const [copyMode, setCopyMode] = useState<"short_18" | "extract_72_dialogue" | "clean_subtitles">("short_18");
  const [copyBusy, setCopyBusy] = useState(false);
  const [splitLines, setSplitLines] = useState<string[]>([]);

  const handleRunCopySplit = async () => {
    const raw = copyInput.trim();
    if (!raw) {
      toast.warning("请先输入或粘贴需要切分的台词文案");
      return;
    }
    setCopyBusy(true);
    try {
      const backendMode = copyMode === "short_18" ? "clean_subtitles" : copyMode;
      const res = await api.post<{ lines?: string[]; processedText?: string }>(
        "/api/v1/creation/copywriting/process",
        {
          mode: backendMode,
          title: "画布小插件文案快筛",
          inputText: raw,
          maxLineLen: 18,
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      const sourceText = res?.processedText?.trim() || (res?.lines || []).join("\n") || raw;
      const finalLines =
        copyMode === "short_18"
          ? splitShortDramaLines(sourceText, 18)
          : (res?.lines && res.lines.length > 0 ? res.lines : splitShortDramaLines(sourceText, 18));
      setSplitLines(finalLines);
      toast.success(`已切分为 ${finalLines.length} 条短剧字幕短句`);
    } catch {
      const fallback = splitShortDramaLines(raw, 18);
      setSplitLines(fallback);
      toast.success(`已按 ≤18 字切分为 ${fallback.length} 条短句`);
    } finally {
      setCopyBusy(false);
    }
  };

  const handleInsertCopyNode = () => {
    const lines = splitLines.length > 0 ? splitLines : splitShortDramaLines(copyInput, 18);
    if (lines.length === 0) {
      toast.warning("请先输入文案后再生成画布节点");
      return;
    }
    const formatted = lines.join("\n");
    onInsertNode("script", {
      title: `短句剧本 (${lines.length}句)`,
      prompt: lines.slice(0, 3).join(" / "),
      textContent: formatted,
      status: "ready",
    });
  };

  // ==================== 2. 短剧爆款封面构图器 ====================
  const [coverTitle, setCoverTitle] = useState("");
  const [coverHook, setCoverHook] = useState("");
  const [coverRatio, setCoverRatio] = useState("9:16");
  const [coverLayout, setCoverLayout] = useState("底部鎏金大字压暗角");
  const [coverStyle, setCoverStyle] = useState("高反差电影级真人剧照");

  const synthesizedCoverPrompt = useMemo(() => {
    const main = coverTitle.trim() || "核心主角视觉焦点";
    const sub = coverHook.trim();
    return [
      `${coverRatio} 短剧爆款封面海报构图，风格：${coverStyle}。`,
      `画面主体围绕「${main}」打造极具戏剧张力的双人或单人情绪特写，眼神锐利有故事感，轮廓逆光立体，前景微粒子景深。`,
      `排版预留区：${coverLayout}，主标题「${coverTitle.trim() || "留白标题区"}」${sub ? `，副标题钩子「${sub}」` : ""}，整体色彩干净高级，缩略图一眼吸睛。`,
    ].join("");
  }, [coverHook, coverLayout, coverRatio, coverStyle, coverTitle]);

  const handleInsertCoverNode = () => {
    if (!coverTitle.trim() && !coverHook.trim()) {
      toast.warning("请先输入封面剧名主标题或情绪钩子词");
      return;
    }
    onInsertNode("image", {
      title: `爆款封面 · ${coverTitle.trim() || coverHook.trim().slice(0, 10)}`,
      prompt: synthesizedCoverPrompt,
      selectedModel: "jimeng-image-3.0",
      storyboard: {
        ...DEFAULT_STORYBOARD,
        aspectRatio: coverRatio,
        shotSize: "近景",
        resolution: "2K",
      },
    });
  };

  // ==================== 3. 打戏运镜速成 ====================
  const [combatAction, setCombatAction] = useState("");
  const [combatWeapon, setCombatWeapon] = useState("");
  const [combatCamera, setCombatCamera] = useState("低角度贴身手持跟拍 + 急推兵刃特写");

  const synthesizedCombatPrompt = useMemo(() => {
    const act = combatAction.trim() || "疾速突进接敌连环变招";
    const wp = combatWeapon.trim() || "冷兵器寒芒与受击火星";
    return `[Seedance 高动态连续打戏 · 5s] 运镜调度：${combatCamera}。核心动作：${act}。物理受击细节：${wp}碰撞迸发火花与气浪，快门运动模糊真实，人物重心转换凌厉扎实，严禁肢体穿模，服装五官前后帧一致。`;
  }, [combatAction, combatCamera, combatWeapon]);

  const handleInsertCombatVideoNode = () => {
    if (!combatAction.trim() && !combatWeapon.trim()) {
      toast.warning("请先输入招式动作或兵器特效关键词");
      return;
    }
    onInsertNode("video", {
      title: `打戏镜头 · ${(combatAction.trim() || combatWeapon.trim()).slice(0, 10)}`,
      prompt: synthesizedCombatPrompt,
      selectedModel: "doubao-seedance-2.0",
      storyboard: {
        ...DEFAULT_STORYBOARD,
        aspectRatio: "9:16",
        cameraMotion: "环绕跟拍",
        durationSec: 5,
      },
    });
  };

  // ==================== 4. TTS 角色快速试音 ====================
  const [ttsVoices, setTtsVoices] = useState<TtsVoiceOption[]>(FALLBACK_TTS_VOICES);
  const [ttsVoiceId, setTtsVoiceId] = useState(FALLBACK_TTS_VOICES[0].id);
  const [ttsEmotion, setTtsEmotion] = useState("自然叙事");
  const [ttsLine, setTtsLine] = useState("");
  const [ttsBusy, setTtsBusy] = useState(false);
  const [ttsAudioUrl, setTtsAudioUrl] = useState("");

  useEffect(() => {
    if (!open || activeTab !== "tts") return;
    api
      .get<{ voices?: Array<{ id?: string; voiceId?: string; name?: string; styleTag?: string }> }>(
        "/api/v1/creation/tts/voices",
        { skipAuthPrompt: true, skipLicensePrompt: true }
      )
      .then((res) => {
        if (Array.isArray(res?.voices) && res.voices.length > 0) {
          const mapped = res.voices
            .map((v) => ({
              id: String(v.id || v.voiceId || ""),
              name: String(v.name || v.id || "角色音色"),
              styleTag: v.styleTag,
            }))
            .filter((v) => v.id);
          if (mapped.length > 0) {
            setTtsVoices(mapped);
            setTtsVoiceId((cur) => (mapped.some((m) => m.id === cur) ? cur : mapped[0].id));
          }
        }
      })
      .catch(() => {});
  }, [activeTab, open]);

  const handleSynthesizeTts = async () => {
    const text = ttsLine.trim();
    if (!text) {
      toast.warning("请先输入需要试音的角色台词");
      return;
    }
    const voiceObj = ttsVoices.find((v) => v.id === ttsVoiceId) || ttsVoices[0];
    setTtsBusy(true);
    try {
      const res = await api.post<{
        records?: Array<{ audioUrl?: string; url?: string }>;
        audioUrl?: string;
      }>(
        "/api/v1/creation/tts/synthesize",
        {
          lines: [
            {
              character: voiceObj?.name || "角色",
              voiceId: ttsVoiceId,
              emotion: ttsEmotion,
              speed: 1.0,
              text,
            },
          ],
        },
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      const url = res?.records?.[0]?.audioUrl || res?.records?.[0]?.url || res?.audioUrl || "";
      if (url) {
        setTtsAudioUrl(url);
        toast.success("角色试音合成完成，可在线试听或一键入画布");
      } else {
        toast.info("已记录配音参数，可直接生成配音节点入画布执行");
      }
    } catch (e) {
      toast.warning(`本地试音服务暂未就绪（${errMsg(e)}），仍可直接生成配音节点入画布`);
    } finally {
      setTtsBusy(false);
    }
  };

  const handleInsertTtsNode = () => {
    const text = ttsLine.trim();
    if (!text) {
      toast.warning("请先输入角色台词内容");
      return;
    }
    const voiceObj = ttsVoices.find((v) => v.id === ttsVoiceId) || ttsVoices[0];
    onInsertNode("audio", {
      title: `配音 · ${voiceObj?.name || "角色台词"}`,
      prompt: text,
      selectedModel: "huahua-tts-v2",
      mediaUrl: ttsAudioUrl || "",
      status: ttsAudioUrl ? "ready" : "idle",
      audioSpec: {
        sourceType: "tts",
        voiceId: ttsVoiceId,
        voiceName: voiceObj?.name,
        emotion: ttsEmotion,
        speed: 1.0,
      },
    });
  };

  // ==================== 5. 全网音乐音效速查 ====================
  const [bgmQuery, setBgmQuery] = useState("");
  const [bgmBusy, setBgmBusy] = useState(false);
  const [bgmTracks, setBgmTracks] = useState<AudioLibTrack[]>([]);
  const [playingTrackId, setPlayingTrackId] = useState("");
  const audioPreviewRef = useRef<HTMLAudioElement | null>(null);

  const searchAudioLibrary = useCallback(async (q: string) => {
    setBgmBusy(true);
    try {
      const res = await api.get<{ items?: AudioLibTrack[] }>(
        `/api/v1/creation/audio-library/v2?q=${encodeURIComponent(q.trim())}&page=1&pageSize=12`,
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      setBgmTracks(Array.isArray(res?.items) ? res.items : []);
    } catch {
      setBgmTracks([]);
    } finally {
      setBgmBusy(false);
    }
  }, []);

  useEffect(() => {
    if (!open || activeTab !== "bgm") return;
    void searchAudioLibrary(bgmQuery);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeTab, open]);

  useEffect(() => {
    return () => {
      audioPreviewRef.current?.pause();
    };
  }, []);

  const togglePreviewTrack = (track: AudioLibTrack) => {
    const rawStream = track.streamV2Url || track.streamUrl || "";
    if (!rawStream) {
      toast.warning("该音效条目暂无在线试听流，可直接置入画布生成");
      return;
    }
    if (playingTrackId === track.id) {
      audioPreviewRef.current?.pause();
      setPlayingTrackId("");
      return;
    }
    if (!audioPreviewRef.current) {
      audioPreviewRef.current = new Audio();
      audioPreviewRef.current.onended = () => setPlayingTrackId("");
    }
    audioPreviewRef.current.src = authMediaUrl(rawStream);
    audioPreviewRef.current
      .play()
      .then(() => setPlayingTrackId(track.id))
      .catch(() => toast.warning("当前环境暂无法播放该音频流"));
  };

  const handleInsertBgmNode = (track: AudioLibTrack) => {
    const rawStream = track.streamV2Url || track.streamUrl || "";
    onInsertNode("audio", {
      title: `配乐 · ${track.name}`,
      prompt: `${track.category ? `[${track.category}] ` : ""}${track.name}`,
      selectedModel: "huahua-bgm-library",
      mediaUrl: rawStream,
      status: rawStream ? "ready" : "idle",
      audioSpec: {
        sourceType: "library",
        emotion: track.category || "配乐音效",
        speed: 1.0,
      },
    });
  };

  // ==================== 6. 随手备忘便签 ====================
  const [memos, setMemos] = useState<StudioMemoItem[]>([]);
  const [activeMemoId, setActiveMemoId] = useState("");
  const [memoTitle, setMemoTitle] = useState("");
  const [memoContent, setMemoContent] = useState("");
  const [memoSaving, setMemoSaving] = useState(false);

  const loadMemos = useCallback(async () => {
    try {
      const res = await api.get<{ memos?: StudioMemoItem[]; items?: StudioMemoItem[] }>(
        "/api/v1/studio/memos",
        { skipAuthPrompt: true, skipLicensePrompt: true }
      );
      const list = Array.isArray(res?.memos)
        ? res.memos
        : Array.isArray(res?.items)
          ? res.items
          : [];
      setMemos(list);
    } catch {
      try {
        const cached = JSON.parse(localStorage.getItem("huahua_canvas_quick_memos_v1") || "[]");
        if (Array.isArray(cached)) setMemos(cached);
      } catch {
        /* ignore */
      }
    }
  }, []);

  useEffect(() => {
    if (!open || activeTab !== "memo") return;
    void loadMemos();
  }, [activeTab, loadMemos, open]);

  const handleSaveMemo = async () => {
    if (!memoTitle.trim() && !memoContent.trim()) {
      toast.warning("请先填写便签标题或灵感正文");
      return;
    }
    setMemoSaving(true);
    const payload = {
      id: activeMemoId || undefined,
      title: memoTitle.trim() || "画布灵感便签",
      content: memoContent.trim(),
    };
    try {
      const res = await api.post<{ memo?: StudioMemoItem }>("/api/v1/studio/memos", payload, {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      if (res?.memo?.id) setActiveMemoId(res.memo.id);
      await loadMemos();
      toast.success("已保存随手备忘便签");
    } catch {
      const fallbackItem: StudioMemoItem = {
        id: activeMemoId || `memo_${Date.now()}`,
        title: payload.title,
        content: payload.content,
        updatedAt: new Date().toISOString(),
      };
      setMemos((prev) => {
        const next = [fallbackItem, ...prev.filter((m) => m.id !== fallbackItem.id)];
        try {
          localStorage.setItem("huahua_canvas_quick_memos_v1", JSON.stringify(next));
        } catch {
          /* ignore */
        }
        return next;
      });
      setActiveMemoId(fallbackItem.id);
      toast.success("已保存便签至本机工作区");
    } finally {
      setMemoSaving(false);
    }
  };

  const handleMemoToScriptNode = () => {
    if (!memoContent.trim() && !memoTitle.trim()) {
      toast.warning("请先输入或选择一条便签内容");
      return;
    }
    onInsertNode("script", {
      title: memoTitle.trim() || "灵感便签剧本",
      prompt: memoContent.trim() || memoTitle.trim(),
      textContent: memoContent.trim(),
      status: memoContent.trim() ? "ready" : "idle",
    });
  };

  if (!open) return null;

  const curTabMeta = PLUGIN_TABS.find((t) => t.id === activeTab) || PLUGIN_TABS[0];

  return (
    <aside className={s.sidePluginsPanel} aria-label="画布小插件侧边栏">
      {/* 顶部标题栏 */}
      <div className={s.sidePluginsHeader}>
        <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
          <span className={s.sidePluginsBrandIcon}>
            <Puzzle size={14} />
          </span>
          <div style={{ minWidth: 0 }}>
            <div style={{ fontSize: 13.5, fontWeight: 750, lineHeight: 1.2 }}>🧩 画布小插件</div>
            <div style={{ fontSize: 11, color: "var(--hc-text-3)" }} className="hh-ellipsis">
              {curTabMeta.title} · 一键入画布
            </div>
          </div>
        </div>
        <button
          type="button"
          className={s.railToggleBtn}
          onClick={onClose}
          title="收起画布小插件侧边栏"
          aria-label="收起画布小插件侧边栏"
        >
          <X size={15} />
        </button>
      </div>

      {/* 7 大核心小插件网格切换条 */}
      <div className={s.sidePluginsTabs} role="tablist">
        {PLUGIN_TABS.map((tab) => {
          const Icon = tab.Icon;
          const active = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              className={clsx(s.sidePluginTabBtn, active && s.sidePluginTabBtnActive)}
              onClick={() => setActiveTab(tab.id)}
              title={tab.title}
            >
              <Icon size={13} />
              <span>{tab.shortLabel}</span>
            </button>
          );
        })}
      </div>

      {/* 插件工作区主体 */}
      <div className={s.sidePluginsBody}>
        {/* 1. 文案快筛与短句切分 */}
        {activeTab === "copy" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>文案快筛与短句切分</strong>
              <Badge tone="accent">≤18字短剧节奏</Badge>
            </div>
            <Select
              size="sm"
              value={copyMode}
              onChange={(e) => setCopyMode(e.target.value as any)}
              options={[
                { value: "short_18", label: "短剧呼吸短句切分（每行 ≤18 字）" },
                { value: "extract_72_dialogue", label: "72% 高密度核心对白提纯" },
                { value: "clean_subtitles", label: "字幕台词去噪清洗" },
              ]}
            />
            <Textarea
              rows={5}
              value={copyInput}
              onChange={(e) => setCopyInput(e.target.value)}
              placeholder="粘贴一段长台词、小说段落或粗剪字幕，一键清洗废话并按短剧字幕节奏切分…"
            />
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="soft"
                icon={<Sparkles size={13} />}
                loading={copyBusy}
                onClick={() => void handleRunCopySplit()}
              >
                快筛并切分短句
              </Button>
              {copyInput && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setCopyInput("");
                    setSplitLines([]);
                  }}
                >
                  清空
                </Button>
              )}
            </div>

            {splitLines.length > 0 && (
              <div className={s.sidePluginResultBox}>
                <div className="hh-row hh-between" style={{ marginBottom: 6 }}>
                  <span style={{ fontSize: 11.5, fontWeight: 650, color: "var(--hc-text-2)" }}>
                    切分预览（共 {splitLines.length} 句）
                  </span>
                </div>
                <div className={s.sidePluginLinesList}>
                  {splitLines.map((ln, i) => (
                    <div key={i} className={s.sidePluginLineRow}>
                      <span className={s.sidePluginLineIdx}>{String(i + 1).padStart(2, "0")}</span>
                      <span>{ln}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <Button
              variant="primary"
              size="sm"
              icon={<Plus size={14} />}
              onClick={handleInsertCopyNode}
            >
              生成文本节点入画布
            </Button>
          </div>
        )}

        {/* 2. 短剧爆款封面构图器 */}
        {activeTab === "cover" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>短剧爆款封面构图器</strong>
              <Badge tone="warning">2K 海报提示词</Badge>
            </div>
            <div>
              <span className={s.fieldMiniLabel}>剧名主标题</span>
              <Input
                size="sm"
                value={coverTitle}
                onChange={(e) => setCoverTitle(e.target.value)}
                placeholder="输入短剧剧名，如：烬雪归来"
              />
            </div>
            <div>
              <span className={s.fieldMiniLabel}>副标题 / 冲突钩子词</span>
              <Input
                size="sm"
                value={coverHook}
                onChange={(e) => setCoverHook(e.target.value)}
                placeholder="输入吸睛副标题，如：隐忍三年一朝破局"
              />
            </div>
            <div className={s.paramGrid2}>
              <div>
                <span className={s.fieldMiniLabel}>封面画幅</span>
                <Select
                  size="sm"
                  value={coverRatio}
                  onChange={(e) => setCoverRatio(e.target.value)}
                  options={[
                    { value: "9:16", label: "9:16 竖屏封面" },
                    { value: "3:4", label: "3:4 追剧推荐卡" },
                    { value: "16:9", label: "16:9 横版海报" },
                  ]}
                />
              </div>
              <div>
                <span className={s.fieldMiniLabel}>字效排版构图</span>
                <Select
                  size="sm"
                  value={coverLayout}
                  onChange={(e) => setCoverLayout(e.target.value)}
                  options={[
                    "底部鎏金大字压暗角",
                    "顶部居中双行电影字",
                    "侧边竖排书法留白",
                  ].map((v) => ({ value: v, label: v }))}
                />
              </div>
            </div>
            <div>
              <span className={s.fieldMiniLabel}>视觉质感风格</span>
              <Select
                size="sm"
                value={coverStyle}
                onChange={(e) => setCoverStyle(e.target.value)}
                options={[
                  "高反差电影级真人剧照",
                  "国风暗金水墨厚涂 CG",
                  "都市霓虹冷暖逆光特写",
                ].map((v) => ({ value: v, label: v }))}
              />
            </div>

            {/* 封面排版缩略预览 */}
            <div className={s.coverMiniMock}>
              <span className={s.coverMiniTag}>{coverRatio} · {coverLayout}</span>
              <div className={s.coverMiniMain}>{coverTitle.trim() || "剧名主标题预览区"}</div>
              <div className={s.coverMiniSub}>{coverHook.trim() || "副标题情绪钩子排版区"}</div>
            </div>

            <Button
              variant="primary"
              size="sm"
              icon={<ImageIcon size={14} />}
              onClick={handleInsertCoverNode}
            >
              生成封面生图节点入画布
            </Button>
          </div>
        )}

        {/* 3. 打戏运镜速成 */}
        {activeTab === "combat" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>打戏运镜速成</strong>
              <Badge tone="success">Seedance 动态强化</Badge>
            </div>
            <div>
              <span className={s.fieldMiniLabel}>核心动作与攻防招式</span>
              <Input
                size="sm"
                value={combatAction}
                onChange={(e) => setCombatAction(e.target.value)}
                placeholder="如：侧身卸力踏墙借力反手横斩"
              />
            </div>
            <div>
              <span className={s.fieldMiniLabel}>兵器 / 受击元素特效</span>
              <Input
                size="sm"
                value={combatWeapon}
                onChange={(e) => setCombatWeapon(e.target.value)}
                placeholder="如：寒铁长刀 · 刀锋冷暖火星飞溅"
              />
            </div>
            <div>
              <span className={s.fieldMiniLabel}>高速运镜调度</span>
              <Select
                size="sm"
                value={combatCamera}
                onChange={(e) => setCombatCamera(e.target.value)}
                options={[
                  "低角度贴身手持跟拍 + 急推兵刃特写",
                  "360°高速环绕交锋 + 0.4s 蓄力顿帧",
                  "过肩轴线三连拆招 + 贴地仰拍压迫",
                  "超广角高速追拍 + 冲击气浪定格",
                ].map((v) => ({ value: v, label: v }))}
              />
            </div>

            <div className={s.sidePluginResultBox}>
              <span style={{ fontSize: 11, color: "var(--hc-text-3)" }}>自动合成运镜提示词：</span>
              <div style={{ fontSize: 11.5, lineHeight: 1.55, color: "var(--hc-text-2)", marginTop: 4 }}>
                {synthesizedCombatPrompt}
              </div>
            </div>

            <Button
              variant="primary"
              size="sm"
              icon={<Swords size={14} />}
              onClick={handleInsertCombatVideoNode}
            >
              生成打戏视频节点入画布
            </Button>
          </div>
        )}

        {/* 4. TTS 角色快速试音 */}
        {activeTab === "tts" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>TTS 角色快速试音</strong>
              <Badge tone="info">即试即入画布</Badge>
            </div>
            <div className={s.paramGrid2}>
              <div>
                <span className={s.fieldMiniLabel}>角色音色</span>
                <Select
                  size="sm"
                  value={ttsVoiceId}
                  onChange={(e) => setTtsVoiceId(e.target.value)}
                  options={ttsVoices.map((v) => ({
                    value: v.id,
                    label: v.styleTag ? `${v.name} (${v.styleTag})` : v.name,
                  }))}
                />
              </div>
              <div>
                <span className={s.fieldMiniLabel}>情绪语气</span>
                <Select
                  size="sm"
                  value={ttsEmotion}
                  onChange={(e) => setTtsEmotion(e.target.value)}
                  options={["自然叙事", "冷冽凌厉", "深情克制", "高燃爆发", "悬疑低语"].map((v) => ({
                    value: v,
                    label: v,
                  }))}
                />
              </div>
            </div>

            <div>
              <span className={s.fieldMiniLabel}>试音台词文本</span>
              <Textarea
                rows={4}
                value={ttsLine}
                onChange={(e) => setTtsLine(e.target.value)}
                placeholder="输入一句角色对白或旁白，点击试音合成…"
              />
            </div>

            <Button
              size="sm"
              variant="soft"
              icon={<Volume2 size={13} />}
              loading={ttsBusy}
              onClick={() => void handleSynthesizeTts()}
            >
              立即合成试音
            </Button>

            {ttsAudioUrl && (
              <audio
                controls
                src={authMediaUrl(ttsAudioUrl)}
                style={{ width: "100%", height: 34 }}
              />
            )}

            <Button
              variant="primary"
              size="sm"
              icon={<Mic size={14} />}
              onClick={handleInsertTtsNode}
            >
              生成配音节点入画布
            </Button>
          </div>
        )}

        {/* 5. 全网音乐音效速查 */}
        {activeTab === "bgm" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>全网音乐音效速查</strong>
              <Badge tone="accent">在线试听</Badge>
            </div>

            <div className="hh-row hh-gap-1">
              <Input
                size="sm"
                value={bgmQuery}
                onChange={(e) => setBgmQuery(e.target.value)}
                placeholder="搜配乐或音效：悬疑、拔剑、雨声…"
                onKeyDown={(e) => {
                  if (e.key === "Enter") void searchAudioLibrary(bgmQuery);
                }}
              />
              <Button
                size="sm"
                variant="soft"
                icon={<Search size={13} />}
                loading={bgmBusy}
                onClick={() => void searchAudioLibrary(bgmQuery)}
              >
                搜索
              </Button>
            </div>

            <div className="hh-row-wrap hh-gap-1">
              {["全部", "悬疑", "打戏", "转场", "古风", "情绪"].map((kw) => (
                <button
                  key={kw}
                  type="button"
                  className={s.filterPill}
                  style={{ height: 24, padding: "0 9px", fontSize: 11 }}
                  onClick={() => {
                    const nextQ = kw === "全部" ? "" : kw;
                    setBgmQuery(nextQ);
                    void searchAudioLibrary(nextQ);
                  }}
                >
                  {kw}
                </button>
              ))}
            </div>

            <div className={s.sidePluginTrackList}>
              {bgmTracks.length === 0 ? (
                <div style={{ fontSize: 12, color: "var(--hc-text-3)", padding: "12px 4px", textAlign: "center" }}>
                  {bgmBusy ? "正在检索音频曲库…" : "未检索到匹配曲目，可输入关键词后回车搜索或直接创建自定义配乐节点"}
                </div>
              ) : (
                bgmTracks.map((tr) => {
                  const isPlaying = playingTrackId === tr.id;
                  return (
                    <div key={tr.id} className={s.sidePluginTrackRow}>
                      <button
                        type="button"
                        className={s.sidePluginPlayBtn}
                        onClick={() => togglePreviewTrack(tr)}
                        title={isPlaying ? "暂停试听" : "在线试听"}
                      >
                        {isPlaying ? <Pause size={12} /> : <Play size={12} />}
                      </button>
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ fontSize: 12, fontWeight: 650 }} className="hh-ellipsis">
                          {tr.name}
                        </div>
                        <div style={{ fontSize: 10.5, color: "var(--hc-text-3)" }}>
                          {tr.category || "配乐音效"}
                          {tr.durationSeconds ? ` · ${Math.round(tr.durationSeconds)}s` : ""}
                        </div>
                      </div>
                      <button
                        type="button"
                        className={s.sidePluginMiniInsert}
                        onClick={() => handleInsertBgmNode(tr)}
                        title="作为配乐节点入画布"
                      >
                        +入画布
                      </button>
                    </div>
                  );
                })
              )}
            </div>

            {bgmQuery.trim() && bgmTracks.length === 0 && !bgmBusy && (
              <Button
                variant="primary"
                size="sm"
                icon={<Music size={14} />}
                onClick={() =>
                  onInsertNode("audio", {
                    title: `配乐 · ${bgmQuery.trim()}`,
                    prompt: `短剧背景配乐/音效：${bgmQuery.trim()}`,
                    audioSpec: { sourceType: "library", emotion: bgmQuery.trim(), speed: 1.0 },
                  })
                }
              >
                作为配乐节点入画布
              </Button>
            )}
          </div>
        )}

        {/* 6. 随手备忘便签 */}
        {activeTab === "memo" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>随手备忘便签</strong>
              <button
                type="button"
                className={s.sidePluginMiniInsert}
                onClick={() => {
                  setActiveMemoId("");
                  setMemoTitle("");
                  setMemoContent("");
                }}
              >
                + 新建便签
              </button>
            </div>

            {memos.length > 0 && (
              <div className="hh-row-wrap hh-gap-1">
                {memos.slice(0, 6).map((m) => (
                  <button
                    key={m.id}
                    type="button"
                    className={clsx(s.filterPill, activeMemoId === m.id && s.filterPillActive)}
                    style={{ height: 24, padding: "0 9px", fontSize: 11, maxWidth: 140 }}
                    onClick={() => {
                      setActiveMemoId(m.id);
                      setMemoTitle(m.title || "");
                      setMemoContent(m.content || "");
                    }}
                  >
                    <span className="hh-ellipsis">{m.title || "未命名便签"}</span>
                  </button>
                ))}
              </div>
            )}

            <Input
              size="sm"
              value={memoTitle}
              onChange={(e) => setMemoTitle(e.target.value)}
              placeholder="便签标题（如：第3集反转钩子灵感）"
            />
            <Textarea
              rows={5}
              value={memoContent}
              onChange={(e) => setMemoContent(e.target.value)}
              placeholder="随手记录剧情卡点、台词金句或分镜批注，随时一键转为画布剧本节点…"
            />

            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                variant="soft"
                icon={<Save size={13} />}
                loading={memoSaving}
                onClick={() => void handleSaveMemo()}
              >
                保存便签
              </Button>
              <Button
                size="sm"
                variant="primary"
                icon={<FileText size={13} />}
                onClick={handleMemoToScriptNode}
              >
                便签内容转剧本节点
              </Button>
            </div>
          </div>
        )}

        {/* 7. 快捷唤起外部工具 */}
        {activeTab === "launch" && (
          <div className={s.sidePluginCard}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>快捷唤起外部工具</strong>
              <Badge tone="info">独立窗口并行</Badge>
            </div>
            <span style={{ fontSize: 11.5, color: "var(--hc-text-3)", lineHeight: 1.5 }}>
              无需离开当前花花画布，一键在独立窗口唤起前期选片下载、视频去字幕与后期剪辑工作台。
            </span>

            <div className="hh-col hh-gap-2" style={{ marginTop: 4 }}>
              <div className={s.sideLauncherRow}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: 13, fontWeight: 700 }}>全能短剧视频下载 3.1.0</div>
                  <div style={{ fontSize: 11, color: "var(--hc-text-3)" }}>
                    全平台 / TikTok 短剧无水印批量下载与剧集自动编号
                  </div>
                </div>
                <div className="hh-row hh-gap-1">
                  {inDesktop && (
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        openTiktokDownloader(false);
                        toast.info("正在唤起全能短剧视频下载器 3.1.0 客户端");
                      }}
                    >
                      3.1.0端
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<Download size={13} />}
                    onClick={() => {
                      openDetachedTool("tiktok-drama-downloader", "全能短剧视频下载 3.1.0");
                      toast.success("已在独立窗口打开「全能短剧视频下载 3.1.0」");
                    }}
                  >
                    独立窗打开
                  </Button>
                </div>
              </div>

              <div className={s.sideLauncherRow}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: 13, fontWeight: 700 }}>去字幕</div>
                  <div style={{ fontSize: 11, color: "var(--hc-text-3)" }}>
                    GPU 本地无痕擦除硬字幕与画面台词修复
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<Eraser size={13} />}
                  onClick={() => {
                    openDetachedTool("subtitle-removal", "去字幕");
                    toast.success("已在独立窗口打开「去字幕」");
                  }}
                >
                  独立窗打开
                </Button>
              </div>

              <div className={s.sideLauncherRow}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontSize: 13, fontWeight: 700 }}>花花剪辑</div>
                  <div style={{ fontSize: 11, color: "var(--hc-text-3)" }}>
                    多轨成片精剪、字幕对齐与剪映草稿直出
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<Scissors size={13} />}
                  onClick={() => {
                    if (inDesktop) {
                      openHuahuaWeftcut({ mode: "window" });
                    } else {
                      openDetachedTool("huahua-edit", "花花剪辑");
                    }
                    toast.success("已在独立窗口打开「花花剪辑」");
                  }}
                >
                  独立窗打开
                </Button>
              </div>
            </div>
          </div>
        )}
      </div>
    </aside>
  );
}
