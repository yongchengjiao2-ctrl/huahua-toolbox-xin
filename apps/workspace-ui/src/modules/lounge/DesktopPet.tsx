import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Bot,
  Check,
  CloudDownload,
  Cpu,
  Eye,
  EyeOff,
  Focus,
  FolderOpen,
  Footprints,
  Hand,
  Mic,
  Monitor,
  PhoneCall,
  PhoneOff,
  Pin,
  Play,
  Plus,
  Puzzle,
  RefreshCw,
  RotateCcw,
  Save,
  Sparkles,
  Trash2,
  Volume2,
  Wind,
  Zap,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, openInExplorer, pickFile, pickFolder, postDesktopShellMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import { useRoute } from "@/core/router";
import {
  PET_ACTIONS,
  PET_DEFAULT_CHARACTER,
  PET_DEFAULT_NAME,
  PET_SIZE_DEFAULT,
  PET_SIZE_MAX,
  PET_SIZE_MIN,
  PetAgentHud,
  PetAvatar,
  petActionLabel,
  usePetAgentStore,
  usePetStore,
  type PetAction,
  type PetConfig,
  type PetPatch,
} from "@/features/pet";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Field,
  IconButton,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  PasswordInput,
  SearchInput,
  Select,
  Switch,
  Tabs,
  Textarea,
  toast,
} from "@/ui";
import s from "./DesktopPet.module.css";

interface PetCharacter {
  id: string;
  name: string;
  source: string;
  category?: string;
  author: string;
  license: string;
  frames: number;
  columns?: number;
  kind?: string;
  avatar?: string;
  bundled?: boolean;
  bundledFile?: string;
  localReady?: boolean;
  spriteUrl?: string;
  previewUrl?: string;
}

interface PetLibraryCategory {
  name: string;
  totalCount: number;
  readyCount: number;
}

interface PetsLibraryRes {
  detected?: boolean;
  petLibraryDir?: string;
  catalogCount?: number;
  bundledCount?: number;
  localReadyCount?: number;
  totalCount?: number;
  matchedCount?: number;
  categories?: PetLibraryCategory[];
  characters?: PetCharacter[];
  state?: PetConfig;
}

interface EnsurePetsRes {
  ok?: boolean;
  readyCount?: number;
  results?: Record<string, { ready?: boolean; source?: string; error?: string }>;
}

type PetCenterTab = "agent" | "voice" | "sprites" | "skills";

const ACTION_ICONS: Record<PetAction, React.ReactNode> = {
  idle: <Wind size={14} />,
  walk: <Footprints size={14} />,
  wave: <Hand size={14} />,
  jump: <Zap size={14} />,
  focus: <Focus size={14} />,
};

const SIZE_PRESETS = [
  { label: "小巧 150px", value: 150 },
  { label: "默认 205px", value: PET_SIZE_DEFAULT },
  { label: "大号 280px", value: 280 },
];

const ENSURE_BATCH_SIZE = 24;

const CATEGORY_LABELS: Record<string, string> = {
  editing: "剪辑与成片 (12项)",
  script_831: "831助手与剧本 (6项)",
  creation_audio: "AI创作与配音 (8项)",
  workspace_studio: "核心工作台 (15项)",
  ecosystem_system: "桌宠与系统管理",
};

export default function DesktopPet({ tool }: ToolPageProps) {
  const subTab = useRoute((st) => st.sub?.tab);
  const [tab, setTab] = useState<PetCenterTab>("agent");

  useEffect(() => {
    if (subTab === "voice" || subTab === "sprites" || subTab === "skills" || subTab === "agent") {
      setTab(subTab);
    }
  }, [subTab]);

  const storeConfig = usePetStore((st) => st.config);
  const applyStore = usePetStore((st) => st.apply);
  const updateStore = usePetStore((st) => st.update);

  const {
    config: agentCfg,
    voiceCaps,
    tools: agentTools,
    sessions,
    activeSessionId,
    realtimeState,
    loadInitial: loadAgentInit,
    saveConfig: saveAgentCfg,
    selectSession,
    createNewSession,
    deleteSession,
    sendInstruction,
    startRealtimeCall,
    stopRealtimeCall,
    testVoiceSynthesis,
  } = usePetAgentStore();

  useEffect(() => {
    loadAgentInit();
  }, [loadAgentInit]);

  // Sprite gallery state
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);
  const [category, setCategory] = useState("");
  const [localOnly, setLocalOnly] = useState(false);
  const [pageLimit, setPageLimit] = useState(60);
  const [busyKey, setBusyKey] = useState<string>("");
  const [syncProgress, setSyncProgress] = useState<{ done: number; total: number } | null>(null);
  const [draftSize, setDraftSize] = useState<number | null>(null);
  const [globalSpriteVer, setGlobalSpriteVer] = useState<number>(0);
  const [petSpriteVers, setPetSpriteVers] = useState<Record<string, number>>({});

  // Skill catalog filter
  const [skillQuery, setSkillQuery] = useState("");
  const [skillCat, setSkillCat] = useState("");

  // Voice & LLM config form state
  const [personaName, setPersonaName] = useState("花花");
  const [personaStyle, setPersonaStyle] = useState("energetic");
  const [customPrompt, setCustomPrompt] = useState("");
  const [autoOpenTool, setAutoOpenTool] = useState(true);
  const [brainMode, setBrainMode] = useState("auto");
  const [llmProvider, setLlmProvider] = useState("openai");
  const [llmBaseUrl, setLlmBaseUrl] = useState("https://api.openai.com/v1");
  const [llmModel, setLlmModel] = useState("gpt-4o-mini");
  const [llmApiKey, setLlmApiKey] = useState("");

  const [asrEngine, setAsrEngine] = useState("auto");
  const [asrBaseUrl, setAsrBaseUrl] = useState("https://api.openai.com/v1");
  const [asrModel, setAsrModel] = useState("whisper-1");
  const [asrApiKey, setAsrApiKey] = useState("");

  const [ttsEngine, setTtsEngine] = useState("auto");
  const [ttsBaseUrl, setTtsBaseUrl] = useState("https://api.openai.com/v1");
  const [ttsModel, setTtsModel] = useState("gpt-4o-mini-tts");
  const [ttsVoice, setTtsVoice] = useState("nova");
  const [ttsRefAudio, setTtsRefAudio] = useState("");
  const [ttsEmotion, setTtsEmotion] = useState("");
  const [ttsApiKey, setTtsApiKey] = useState("");
  const [autoSpeak, setAutoSpeak] = useState(true);

  const [realtimeEngine, setRealtimeEngine] = useState("cascaded_realtime");
  const [realtimeUrl, setRealtimeUrl] = useState("wss://api.openai.com/v1/realtime");
  const [realtimeModel, setRealtimeModel] = useState("gpt-4o-realtime-preview");
  const [realtimeVoice, setRealtimeVoice] = useState("shimmer");
  const [realtimeApiKey, setRealtimeApiKey] = useState("");
  const [wakeWordEnabled, setWakeWordEnabled] = useState(false);
  const [wakeWordsText, setWakeWordsText] = useState("花花,小花,花花助手");
  const [bargeInEnabled, setBargeInEnabled] = useState(true);
  const [savingCfg, setSavingCfg] = useState(false);

  useEffect(() => {
    if (!agentCfg) return;
    setPersonaName(agentCfg.personaName || "花花");
    setPersonaStyle(agentCfg.personaStyle || "energetic");
    setCustomPrompt(agentCfg.customPrompt || "");
    setAutoOpenTool(agentCfg.autoOpenTool !== false);
    setBrainMode(agentCfg.brainMode || "auto");
    setLlmProvider(agentCfg.llmProvider || "openai");
    setLlmBaseUrl(agentCfg.llmBaseUrl || "https://api.openai.com/v1");
    setLlmModel(agentCfg.llmModel || "gpt-4o-mini");

    setAsrEngine(agentCfg.voice?.asrEngine || "auto");
    setAsrBaseUrl(agentCfg.voice?.asrBaseUrl || "https://api.openai.com/v1");
    setAsrModel(agentCfg.voice?.asrModel || "whisper-1");

    setTtsEngine(agentCfg.voice?.ttsEngine || "auto");
    setTtsBaseUrl(agentCfg.voice?.ttsBaseUrl || "https://api.openai.com/v1");
    setTtsModel(agentCfg.voice?.ttsModel || "gpt-4o-mini-tts");
    setTtsVoice(agentCfg.voice?.ttsVoice || "nova");
    setTtsRefAudio(agentCfg.voice?.ttsRefAudio || "");
    setTtsEmotion(agentCfg.voice?.ttsEmotion || "");
    setAutoSpeak(agentCfg.voice?.autoSpeak !== false);

    setRealtimeEngine(agentCfg.realtime?.engine || "cascaded_realtime");
    setRealtimeUrl(agentCfg.realtime?.realtimeUrl || "wss://api.openai.com/v1/realtime");
    setRealtimeModel(agentCfg.realtime?.realtimeModel || "gpt-4o-realtime-preview");
    setRealtimeVoice(agentCfg.realtime?.realtimeVoice || "shimmer");
    setWakeWordEnabled(Boolean(agentCfg.realtime?.wakeWordEnabled));
    setWakeWordsText((agentCfg.realtime?.wakeWords || ["花花", "小花"]).join(","));
    setBargeInEnabled(agentCfg.realtime?.bargeInEnabled !== false);
  }, [agentCfg]);

  const { data, error, loading, reload } = useAsync<PetsLibraryRes>(async () => {
    try {
      return await api<PetsLibraryRes>(
        `/api/v1/ecosystem/pets/library${qs({
          q: debouncedQuery.trim(),
          category,
          localOnly: localOnly ? "1" : "",
          limit: pageLimit,
        })}`
      );
    } catch {
      return await api<PetsLibraryRes>(
        `/api/v1/ecosystem/pets${qs({ q: debouncedQuery.trim(), limit: pageLimit })}`
      );
    }
  }, [debouncedQuery, category, localOnly, pageLimit]);

  useEffect(() => {
    if (data?.state) {
      applyStore(data.state);
    }
  }, [data?.state, applyStore]);

  const cfg: PetConfig = storeConfig ||
    data?.state || {
      enabled: false,
      characterId: PET_DEFAULT_CHARACTER,
      characterName: PET_DEFAULT_NAME,
      action: "idle",
      sizePx: PET_SIZE_DEFAULT,
      topMost: true,
    };

  const characters = data?.characters || [];
  const categories = data?.categories || [];
  const catalogCount = data?.totalCount || data?.catalogCount || characters.length || 478;
  const matchedCount = data?.matchedCount ?? characters.length;
  const currentCharMeta = characters.find((c) => c.id === cfg.characterId);
  const currentSize = draftSize ?? Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Number(cfg.sizePx || PET_SIZE_DEFAULT)));
  const previewPx = Math.round(124 + ((currentSize - PET_SIZE_MIN) / (PET_SIZE_MAX - PET_SIZE_MIN)) * 64);
  const inShell = isInDesktopShell();
  const inRealtime = realtimeState !== "idle";

  const filteredSkills = useMemo(() => {
    const q = skillQuery.trim().toLowerCase();
    return agentTools.filter((t) => {
      if (skillCat && t.category !== skillCat) return false;
      if (!q) return true;
      return (
        t.name.toLowerCase().includes(q) ||
        t.title.toLowerCase().includes(q) ||
        t.description.toLowerCase().includes(q) ||
        (t.catalogToolIds || []).some((id) => id.toLowerCase().includes(q))
      );
    });
  }, [agentTools, skillQuery, skillCat]);

  const applyPatch = useCallback(
    async (patch: PetPatch, key = "patch", successMsg?: string) => {
      setBusyKey(key);
      try {
        await updateStore(patch);
        if (successMsg) toast.success(successMsg);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusyKey("");
      }
    },
    [updateStore]
  );

  // 点击任意卡片「召唤 / 切换此桌宠」：先自动按需下载/就绪资源 (/ensure)，再启用召唤并刷新实时预览
  const handleSummonCharacter = useCallback(
    async (pet: PetCharacter) => {
      const key = `char-${pet.id}`;
      setBusyKey(key);
      try {
        await api<EnsurePetsRes>("/api/v1/ecosystem/pets/ensure", {
          method: "POST",
          body: { id: pet.id },
        }).catch(() => null);

        await updateStore({ enabled: true, characterId: pet.id });

        const nextVer = Date.now();
        setPetSpriteVers((prev) => ({ ...prev, [pet.id]: nextVer }));
        reload({ silent: true });

        toast.success(`已召唤「${pet.name}」到桌面陪伴`);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setBusyKey("");
      }
    },
    [updateStore, reload]
  );

  // 一键同步当前页所有可见角色（按后端单次 24 个上限分批调用 /api/v1/ecosystem/pets/ensure）
  const handleSyncVisiblePets = useCallback(async () => {
    const visibleIds = characters.map((c) => c.id).filter(Boolean);
    if (visibleIds.length === 0) {
      toast.info("当前页暂无可同步角色");
      return;
    }
    setBusyKey("sync-page");
    setSyncProgress({ done: 0, total: visibleIds.length });
    let readyTotal = 0;
    try {
      for (let i = 0; i < visibleIds.length; i += ENSURE_BATCH_SIZE) {
        const chunk = visibleIds.slice(i, i + ENSURE_BATCH_SIZE);
        const res = await api<EnsurePetsRes>("/api/v1/ecosystem/pets/ensure", {
          method: "POST",
          body: { ids: chunk },
        });
        readyTotal += Number(res?.readyCount || 0);
        setSyncProgress({ done: Math.min(visibleIds.length, i + chunk.length), total: visibleIds.length });
      }
      setGlobalSpriteVer(Date.now());
      reload({ silent: true });
      toast.success(`当前页角色同步完成：${readyTotal} / ${visibleIds.length} 只图集已就绪（离线角色已自动生成专属精灵）`);
    } catch (e) {
      toast.error("同步当前页角色失败：" + errMsg(e));
    } finally {
      setBusyKey("");
      setSyncProgress(null);
    }
  }, [characters, reload]);

  const commitSize = useCallback(
    async (nextPx: number) => {
      const clamped = Math.max(PET_SIZE_MIN, Math.min(PET_SIZE_MAX, Math.round(nextPx)));
      setDraftSize(null);
      if (clamped === Number(cfg.sizePx)) return;
      await applyPatch({ sizePx: clamped }, "size");
    },
    [applyPatch, cfg.sizePx]
  );

  const handleMountPetLibrary = async () => {
    if (!inShell) {
      toast.info("请在桌面客户端中点击选择本机 tools\\pet-library 目录。");
      return;
    }
    setBusyKey("mount");
    try {
      const picked = await pickFolder({ title: "选择包含 catalog.json 的 pet-library 精灵目录" });
      if (picked.cancelled || !picked.path) return;
      const res = await api<{ ok?: boolean; catalogCount?: number; petLibraryDir?: string }>(
        "/api/v1/ecosystem/pets/mount",
        { method: "POST", body: { path: picked.path } }
      );
      setGlobalSpriteVer(Date.now());
      toast.success(`已挂载真精灵图集库（共 ${res.catalogCount || 478} 只角色）`);
      reload();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handlePreviewInteract = () => {
    const nextAction: PetAction = cfg.action === "jump" ? "wave" : "jump";
    applyPatch({ action: nextAction }, `act-${nextAction}`, nextAction === "jump" ? "桌宠开心地跳了一下" : "桌宠向你元气招手");
  };

  const heroCacheKey = petSpriteVers[cfg.characterId] || globalSpriteVer || undefined;

  const handleSaveAgentConfig = async () => {
    setSavingCfg(true);
    try {
      const payload: Record<string, any> = {
        personaName,
        personaStyle,
        customPrompt,
        autoOpenTool,
        brainMode,
        llmProvider,
        llmBaseUrl,
        llmModel,
        asrEngine,
        asrBaseUrl,
        asrModel,
        ttsEngine,
        ttsBaseUrl,
        ttsModel,
        ttsVoice,
        ttsRefAudio,
        ttsEmotion,
        autoSpeak,
        realtimeEngine,
        realtimeUrl,
        realtimeModel,
        realtimeVoice,
        wakeWordEnabled,
        wakeWords: wakeWordsText
          .split(/[,，\s]+/)
          .map((x) => x.trim())
          .filter(Boolean),
        bargeInEnabled,
      };
      if (llmApiKey.trim()) payload.llmApiKey = llmApiKey.trim();
      if (asrApiKey.trim()) payload.asrApiKey = asrApiKey.trim();
      if (ttsApiKey.trim()) payload.ttsApiKey = ttsApiKey.trim();
      if (realtimeApiKey.trim()) payload.realtimeApiKey = realtimeApiKey.trim();

      await saveAgentCfg(payload);
      setLlmApiKey("");
      setAsrApiKey("");
      setTtsApiKey("");
      setRealtimeApiKey("");
      toast.success("已保存桌宠 AI 智能体与语音服务配置");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingCfg(false);
    }
  };

  const handlePickRefAudio = async () => {
    if (!inShell) return;
    const picked = await pickFile({
      title: "选择 3-10 秒参考克隆音频 (WAV/MP3)",
      filters: [{ name: "音频文件", extensions: ["wav", "mp3", "m4a", "flac"] }],
    });
    if (!picked.cancelled && picked.path) {
      setTtsRefAudio(picked.path);
    }
  };

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title="花花桌宠 & 全能 AI 智能体"
        description={`一句话/语音指令直接操控全量 45 项工具干活 · 支持全双工实时语音对话、全量 ${catalogCount} 只精灵按需拉取与悬浮缩小/一键关闭`}
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone={cfg.enabled ? "success" : "neutral"} dot>
              {cfg.enabled ? "桌面陪伴中" : "桌宠已隐藏"}
            </Badge>
            <Badge tone={inRealtime ? "success" : "accent"}>
              {inRealtime ? "实时语音通话中" : `支持全量 45 项工具`}
            </Badge>
          </div>
        }
        actions={
          <>
            <Button
              variant={inRealtime ? "danger" : "soft"}
              icon={inRealtime ? <PhoneOff /> : <PhoneCall />}
              onClick={() => (inRealtime ? stopRealtimeCall() : startRealtimeCall())}
            >
              {inRealtime ? "挂断实时语音" : "开启实时语音"}
            </Button>
            {inShell && (
              <Button
                icon={<Bot />}
                onClick={() => postDesktopShellMessage({ type: "open_pet_agent_popup" })}
              >
                弹出桌面悬浮助手窗
              </Button>
            )}
            <Button
              variant={cfg.enabled ? "secondary" : "primary"}
              icon={cfg.enabled ? <EyeOff /> : <Eye />}
              loading={busyKey === "toggle"}
              onClick={() =>
                applyPatch(
                  { enabled: !cfg.enabled },
                  "toggle",
                  cfg.enabled ? "已隐藏桌面宠物" : `已召唤「${cfg.characterName || PET_DEFAULT_NAME}」`
                )
              }
            >
              {cfg.enabled ? "隐藏桌面宠物" : "召唤桌面宠物"}
            </Button>
          </>
        }
      />

      <Tabs<PetCenterTab>
        value={tab}
        onChange={setTab}
        items={[
          { value: "agent", label: "AI 智能体工作台", icon: <Bot size={15} /> },
          { value: "voice", label: "语音与实时服务配置", icon: <Mic size={15} /> },
          { value: "sprites", label: `全量精灵形象库`, icon: <Sparkles size={15} />, count: catalogCount },
          { value: "skills", label: "全量45项能力目录", icon: <Puzzle size={15} />, count: agentTools.length || 45 },
        ]}
      />

      {tab === "agent" && (
        <div className={s.agentWorkspace}>
          <aside className={s.sessionRail}>
            <div
              className={s.stage}
              style={{ minHeight: 176 }}
              role="button"
              tabIndex={0}
              title="点击互动或切换精灵形象"
              onClick={handlePreviewInteract}
            >
              <PetAvatar
                characterId={cfg.characterId}
                action={cfg.action}
                size={116}
                animated
                spriteUrl={currentCharMeta?.spriteUrl}
                previewUrl={
                  currentCharMeta?.previewUrl ||
                  `/api/v1/ecosystem/pets/preview?id=${encodeURIComponent(cfg.characterId)}&mode=frame`
                }
                frames={currentCharMeta?.frames}
                columns={currentCharMeta?.columns}
                kind={currentCharMeta?.kind}
                localReady={currentCharMeta?.localReady}
                cacheKey={heroCacheKey}
              />
              <div className={s.stageMeta}>
                <div className={s.stageName}>{agentCfg?.personaName || cfg.characterName || PET_DEFAULT_NAME}</div>
                <div className="hh-row hh-gap-1">
                  <Badge tone="accent">{petActionLabel(cfg.action)}</Badge>
                  <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); setTab("sprites"); }}>
                    换装
                  </Button>
                </div>
              </div>
            </div>

            <div className="hh-row hh-between">
              <strong className="hh-sm">历史任务会话</strong>
              <Button size="sm" variant="soft" icon={<Plus size={13} />} onClick={() => createNewSession()}>
                新对话
              </Button>
            </div>

            <div className={s.sessionList}>
              {sessions.length === 0 ? (
                <div className="hh-xs hh-subtle" style={{ padding: "8px 4px" }}>
                  发送第一句指令即可自动创建持久化任务记录
                </div>
              ) : (
                sessions.map((sess) => (
                  <div
                    key={sess.id}
                    className={clsx(s.sessionItem, sess.id === activeSessionId && s.sessionItemActive)}
                    onClick={() => selectSession(sess.id)}
                  >
                    <span className="hh-ellipsis" style={{ flex: 1 }}>
                      {sess.title}
                    </span>
                    <IconButton
                      size="sm"
                      label="删除会话"
                      onClick={(e) => {
                        e.stopPropagation();
                        deleteSession(sess.id);
                      }}
                    >
                      <Trash2 size={12} />
                    </IconButton>
                  </div>
                ))
              )}
            </div>

            <div className="hh-xs hh-subtle" style={{ lineHeight: 1.5 }}>
              全局快捷键 <code>Ctrl+Shift+A</code> 可在工具箱任意界面或桌面随时唤起花花智能体胶囊。
            </div>
          </aside>

          <div>
            <PetAgentHud mode="embedded" onOpenSettingsTab={() => setTab("voice")} />
          </div>
        </div>
      )}

      {tab === "voice" && (
        <div className="hh-col hh-gap-4">
          <Panel
            title="本机与云端语音/模型运行环境实时探针"
            subtitle="自动探测本机 Index-TTS2、VoxCPM2、Whisper、Silero VAD 与云端密钥就绪情况"
            icon={<Cpu size={15} />}
            actions={
              <div className="hh-row hh-gap-2">
                <Button size="sm" icon={<Volume2 size={13} />} onClick={() => testVoiceSynthesis()}>
                  试听桌宠语音播报
                </Button>
                <Button size="sm" variant="primary" icon={<Save size={13} />} loading={savingCfg} onClick={handleSaveAgentConfig}>
                  保存全部配置
                </Button>
              </div>
            }
          >
            <div className={s.capBadges}>
              <Badge tone={voiceCaps?.ffmpegAvailable ? "success" : "neutral"}>
                FFmpeg 音视频流：{voiceCaps?.ffmpegAvailable ? "已就绪" : "按需关联"}
              </Badge>
              <Badge tone={voiceCaps?.sileroVadAvailable ? "success" : "neutral"}>
                Silero VAD 防切嘴/断句：{voiceCaps?.sileroVadAvailable ? "已就绪" : "内置能量VAD兜底"}
              </Badge>
              <Badge tone={voiceCaps?.indexTts2Running ? "success" : "neutral"}>
                本地 Index-TTS2 (:7860)：{voiceCaps?.indexTts2Running ? "运行中" : "未启动"}
              </Badge>
              <Badge tone={voiceCaps?.voxCpm2Running ? "success" : "neutral"}>
                本地 VoxCPM2 (:8808)：{voiceCaps?.voxCpm2Running ? "运行中" : "未启动"}
              </Badge>
              <Badge tone={voiceCaps?.localWhisperAvailable || voiceCaps?.localFunasrAvailable ? "success" : "info"}>
                本地离线 ASR：{voiceCaps?.localWhisperAvailable ? "Whisper 就绪" : voiceCaps?.localFunasrAvailable ? "FunASR 就绪" : "浏览器流式识别已启用"}
              </Badge>
              <Badge tone="accent">推荐 TTS：{voiceCaps?.recommendedTts || "auto"}</Badge>
            </div>
          </Panel>

          <div className={s.configGrid}>
            <Panel title="AI 智能体大脑与人设" subtitle={agentCfg?.activeBrainSummary || "支持影策渠道零配置复用与离线确定性执行"}>
              <div className="hh-col hh-gap-3">
                <Field label="桌宠唤醒昵称与性格风格">
                  <div className="hh-row hh-gap-2">
                    <Input value={personaName} onChange={(e) => setPersonaName(e.target.value)} placeholder="花花" />
                    <Select
                      value={personaStyle}
                      onChange={(e) => setPersonaStyle(e.target.value)}
                      options={[
                        { value: "energetic", label: "元气贴心小猫助理" },
                        { value: "director", label: "资深短剧后期总监" },
                        { value: "concise", label: "极简高效数字汇报" },
                      ]}
                    />
                  </div>
                </Field>

                <Field label="智能体决策引擎模式" hint="自动模式下优先复用已配置的影策 BYOK/系统渠道大模型，断网自动无感切换离线引擎">
                  <Select
                    value={brainMode}
                    onChange={(e) => setBrainMode(e.target.value)}
                    options={[
                      { value: "auto", label: "智能自适应（优先大模型工具规划 · 断网自动回退离线引擎）" },
                      { value: "yingce_channel", label: "复用影策 AI 网关已配置渠道" },
                      { value: "custom_llm", label: "独立自定义大模型 API（OpenAI / DeepSeek / 通义千问 / Claude / Ollama）" },
                      { value: "builtin_agent", label: "纯离线确定性引擎（零 Token 消耗 · 毫秒级响应）" },
                    ]}
                  />
                </Field>

                {(brainMode === "custom_llm" || brainMode === "auto") && (
                  <>
                    <Field label="大模型服务商与接口地址">
                      <div className="hh-row hh-gap-2">
                        <Select
                          value={llmProvider}
                          onChange={(e) => setLlmProvider(e.target.value)}
                          options={[
                            { value: "openai", label: "OpenAI 兼容接口" },
                            { value: "deepseek", label: "DeepSeek" },
                            { value: "qwen", label: "通义千问 DashScope" },
                            { value: "doubao", label: "火山方舟 Doubao" },
                            { value: "claude", label: "Anthropic Claude" },
                            { value: "ollama", label: "本地 Ollama" },
                          ]}
                        />
                        <Input mono value={llmBaseUrl} onChange={(e) => setLlmBaseUrl(e.target.value)} placeholder="https://api.openai.com/v1" />
                      </div>
                    </Field>
                    <Field label={`模型名称与 API Key ${agentCfg?.hasLlmKey ? `（已加密保存 ${agentCfg.maskedLlmKey}）` : ""}`}>
                      <div className="hh-row hh-gap-2">
                        <Input mono value={llmModel} onChange={(e) => setLlmModel(e.target.value)} placeholder="gpt-4o-mini / deepseek-chat" />
                        <PasswordInput
                          value={llmApiKey}
                          onChange={(e) => setLlmApiKey(e.target.value)}
                          placeholder={agentCfg?.hasLlmKey ? "留空保持原密钥不变" : "sk-..."}
                        />
                      </div>
                    </Field>
                  </>
                )}

                <Field label="补充系统提示词（可选）">
                  <Textarea
                    rows={2}
                    value={customPrompt}
                    onChange={(e) => setCustomPrompt(e.target.value)}
                    placeholder="例如：默认剪辑画幅一律使用 9:16 竖屏，导出目录统一放在 D:\成片…"
                  />
                </Field>

                <Switch
                  checked={autoOpenTool}
                  onChange={setAutoOpenTool}
                  label="执行完成后自动打开并同步对应工具界面（关闭则在后台静默完成干活）"
                />
              </div>
            </Panel>

            <Panel title="标准语音服务（ASR 语音识别 + TTS 语音播报）" subtitle="支持本地 Index-TTS2 / VoxCPM2 大模型克隆音色与云端语音无缝搭配">
              <div className="hh-col hh-gap-3">
                <Field label="语音识别（ASR）服务">
                  <Select
                    value={asrEngine}
                    onChange={(e) => setAsrEngine(e.target.value)}
                    options={[
                      { value: "auto", label: "自动优选（桌面/浏览器流式识别 + Whisper 兜底）" },
                      { value: "browser_stt", label: "内置低延迟流式语音识别（免配置）" },
                      { value: "local_whisper", label: "本机离线 Faster-Whisper / FunASR 模型" },
                      { value: "openai_whisper", label: "云端 Whisper / SenseVoice 兼容 API" },
                    ]}
                  />
                </Field>

                {asrEngine === "openai_whisper" && (
                  <Field label={`ASR 接口地址、模型与密钥 ${agentCfg?.hasAsrKey ? `（已保存 ${agentCfg.maskedAsrKey}）` : ""}`}>
                    <div className="hh-col hh-gap-2">
                      <div className="hh-row hh-gap-2">
                        <Input mono value={asrBaseUrl} onChange={(e) => setAsrBaseUrl(e.target.value)} placeholder="https://api.siliconflow.cn/v1" />
                        <Input mono value={asrModel} onChange={(e) => setAsrModel(e.target.value)} placeholder="FunAudioLLM/SenseVoiceSmall" />
                      </div>
                      <PasswordInput value={asrApiKey} onChange={(e) => setAsrApiKey(e.target.value)} placeholder="留空可复用上方大模型 API Key" />
                    </div>
                  </Field>
                )}

                <Field label="语音合成（TTS）播报服务">
                  <Select
                    value={ttsEngine}
                    onChange={(e) => setTtsEngine(e.target.value)}
                    options={[
                      { value: "auto", label: "自动优选（优先本地运行中的 VoxCPM2/Index-TTS2 -> 云端 -> 系统自然语音）" },
                      { value: "local_voxcpm2", label: "本机 VoxCPM2 大模型 (:8808)" },
                      { value: "local_indextts2", label: "本机 Index-TTS2 情感大模型 (:7860)" },
                      { value: "creation_voice", label: "配音工坊已保存克隆音色" },
                      { value: "openai_tts", label: "云端 OpenAI / CosyVoice2 / FishSpeech 兼容接口" },
                      { value: "fish_audio", label: "Fish Audio 官方接口" },
                      { value: "elevenlabs", label: "ElevenLabs 多语种接口" },
                      { value: "browser_tts", label: "系统内置低延迟语音（零配置）" },
                    ]}
                  />
                </Field>

                {(ttsEngine === "openai_tts" || ttsEngine === "fish_audio" || ttsEngine === "elevenlabs") && (
                  <Field label={`云端 TTS 地址、模型、音色与密钥 ${agentCfg?.hasTtsKey ? `（已保存 ${agentCfg.maskedTtsKey}）` : ""}`}>
                    <div className="hh-col hh-gap-2">
                      <div className="hh-row hh-gap-2">
                        <Input mono value={ttsBaseUrl} onChange={(e) => setTtsBaseUrl(e.target.value)} placeholder="https://api.openai.com/v1" />
                        <Input mono value={ttsModel} onChange={(e) => setTtsModel(e.target.value)} placeholder="gpt-4o-mini-tts" />
                      </div>
                      <div className="hh-row hh-gap-2">
                        <Input mono value={ttsVoice} onChange={(e) => setTtsVoice(e.target.value)} placeholder="nova / shimmer / 音色ID" />
                        <PasswordInput value={ttsApiKey} onChange={(e) => setTtsApiKey(e.target.value)} placeholder="TTS API Key" />
                      </div>
                    </div>
                  </Field>
                )}

                {(ttsEngine === "local_indextts2" || ttsEngine === "local_voxcpm2" || ttsEngine === "auto") && (
                  <Field label="本地大模型参考音色与情感控制词（可选）">
                    <div className="hh-row hh-gap-2">
                      <Input
                        mono
                        value={ttsRefAudio}
                        onChange={(e) => setTtsRefAudio(e.target.value)}
                        placeholder="参考克隆音频 WAV 路径（可选）"
                      />
                      {inShell && (
                        <Button size="sm" icon={<FolderOpen size={13} />} onClick={handlePickRefAudio}>
                          选音频
                        </Button>
                      )}
                      <Input value={ttsEmotion} onChange={(e) => setTtsEmotion(e.target.value)} placeholder="情感词：温柔元气" />
                    </div>
                  </Field>
                )}

                <Switch checked={autoSpeak} onChange={setAutoSpeak} label="智能体完成任务后自动语音播报结果汇报" />
              </div>
            </Panel>

            <Panel title="全双工实时语音服务（Realtime Voice）" subtitle="支持免按键持续聆听、开口即打断（Barge-In）、唤醒词守候与通话中直接执行剪辑">
              <div className="hh-col hh-gap-3">
                <Field label="实时语音架构模式">
                  <Select
                    value={realtimeEngine}
                    onChange={(e) => setRealtimeEngine(e.target.value)}
                    options={[
                      { value: "cascaded_realtime", label: "全双工流式级联实时引擎（兼容任意大模型/离线引擎 + 本机或云端语音）" },
                      { value: "openai_realtime", label: "原生端到端多模态 Realtime WebSocket（OpenAI Realtime / Qwen-Omni-Realtime）" },
                    ]}
                  />
                </Field>

                {realtimeEngine === "openai_realtime" && (
                  <Field label={`原生 Realtime WebSocket 地址、模型与密钥 ${agentCfg?.hasRealtimeKey ? `（已保存 ${agentCfg.maskedRealtimeKey}）` : ""}`}>
                    <div className="hh-col hh-gap-2">
                      <Input mono value={realtimeUrl} onChange={(e) => setRealtimeUrl(e.target.value)} placeholder="wss://api.openai.com/v1/realtime" />
                      <div className="hh-row hh-gap-2">
                        <Input mono value={realtimeModel} onChange={(e) => setRealtimeModel(e.target.value)} placeholder="gpt-4o-realtime-preview" />
                        <Input mono value={realtimeVoice} onChange={(e) => setRealtimeVoice(e.target.value)} placeholder="shimmer / coral / alloy" />
                      </div>
                      <PasswordInput value={realtimeApiKey} onChange={(e) => setRealtimeApiKey(e.target.value)} placeholder="Realtime API Key（留空可复用大模型密钥）" />
                    </div>
                  </Field>
                )}

                <Switch checked={bargeInEnabled} onChange={setBargeInEnabled} label="开启全双工随时打断（桌宠说话时用户开口立即停止播报并转入聆听）" />
                <Switch checked={wakeWordEnabled} onChange={setWakeWordEnabled} label="开启免唤醒过滤（仅当语句包含唤醒词时才触发智能体干活）" />

                {wakeWordEnabled && (
                  <Field label="自定义唤醒词（逗号分隔）">
                    <Input value={wakeWordsText} onChange={(e) => setWakeWordsText(e.target.value)} placeholder="花花,小花,花花助手" />
                  </Field>
                )}

                <div className="hh-row hh-gap-2">
                  <Button
                    variant={inRealtime ? "danger" : "soft"}
                    icon={inRealtime ? <PhoneOff size={14} /> : <PhoneCall size={14} />}
                    onClick={() => (inRealtime ? stopRealtimeCall() : startRealtimeCall(realtimeEngine))}
                  >
                    {inRealtime ? "挂断当前实时语音" : "立即开启实时语音测试"}
                  </Button>
                  <Button variant="primary" icon={<Save size={14} />} loading={savingCfg} onClick={handleSaveAgentConfig}>
                    保存配置
                  </Button>
                </div>
              </div>
            </Panel>
          </div>
        </div>
      )}

      {tab === "sprites" && (
        <div className="hh-col hh-gap-4">
          <Panel
            title="真实 RGBA 精灵伴侣控制台"
            subtitle={`当前角色：${cfg.characterName || PET_DEFAULT_NAME} · ${petActionLabel(cfg.action)}`}
            icon={<Sparkles size={15} />}
            actions={
              <div className="hh-row-wrap hh-gap-2">
                {inShell && (
                  <Button size="sm" icon={<FolderOpen size={13} />} loading={busyKey === "mount"} onClick={handleMountPetLibrary}>
                    挂载精灵目录
                  </Button>
                )}
                {data?.petLibraryDir && inShell && (
                  <Button size="sm" variant="ghost" icon={<FolderOpen size={13} />} onClick={() => openInExplorer(data.petLibraryDir!, false)}>
                    定位 pet-library
                  </Button>
                )}
                <Button size="sm" icon={<RefreshCw size={13} />} onClick={() => reload()} disabled={loading}>
                  刷新角色库
                </Button>
                <Badge tone={inShell ? "accent" : "info"} icon={<Monitor size={12} />}>
                  {inShell ? "UpdateLayeredWindow 透明置顶（不抢焦点）" : "网页透明精灵伴侣"}
                </Badge>
              </div>
            }
          >
            <div className={s.heroGrid}>
              <div
                className={s.stage}
                role="button"
                tabIndex={0}
                title="点击与当前精灵桌宠互动"
                onClick={handlePreviewInteract}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    handlePreviewInteract();
                  }
                }}
              >
                <PetAvatar
                  characterId={cfg.characterId}
                  action={cfg.action}
                  size={previewPx}
                  animated
                  spriteUrl={currentCharMeta?.spriteUrl}
                  previewUrl={currentCharMeta?.previewUrl}
                  frames={currentCharMeta?.frames}
                  columns={currentCharMeta?.columns}
                  kind={currentCharMeta?.kind}
                  localReady={currentCharMeta?.localReady}
                />
                <div className={s.stageMeta}>
                  <div className={s.stageName}>{cfg.characterName || PET_DEFAULT_NAME}</div>
                  <div className="hh-row hh-gap-1">
                    <Badge tone="accent">{petActionLabel(cfg.action)}</Badge>
                    <Badge>{currentSize} px</Badge>
                  </div>
                  <div className={s.stageHint}>点击形象即可触发精灵互动动画</div>
                </div>
              </div>

              <div className={s.controls}>
                <Field label="精灵互动动作" hint="修改后立即同步至桌面原生透明精灵层（支持走路巡逻、挥手、跳跃、专注）">
                  <div className={s.actionGrid}>
                    {PET_ACTIONS.map((a) => {
                      const active = cfg.action === a.value;
                      return (
                        <Button
                          key={a.value}
                          size="sm"
                          variant={active ? "soft" : "secondary"}
                          icon={ACTION_ICONS[a.value]}
                          loading={busyKey === `act-${a.value}`}
                          onClick={() => applyPatch({ action: a.value }, `act-${a.value}`)}
                        >
                          {a.label}
                        </Button>
                      );
                    })}
                  </div>
                </Field>

                <Field label="自由缩放尺寸" hint={`可调范围 ${PET_SIZE_MIN}px ~ ${PET_SIZE_MAX}px，默认 ${PET_SIZE_DEFAULT}px`}>
                  <div className="hh-col hh-gap-2">
                    <div className={s.sliderRow}>
                      <input
                        type="range"
                        className={s.slider}
                        min={PET_SIZE_MIN}
                        max={PET_SIZE_MAX}
                        step={1}
                        value={currentSize}
                        aria-label="桌宠缩放尺寸"
                        onChange={(e) => setDraftSize(Number(e.target.value))}
                        onPointerUp={(e) => commitSize(Number((e.target as HTMLInputElement).value))}
                        onKeyUp={(e) => commitSize(Number((e.target as HTMLInputElement).value))}
                        onBlur={(e) => {
                          if (draftSize !== null) commitSize(Number((e.target as HTMLInputElement).value));
                        }}
                      />
                      <span className={s.sizeValue}>{currentSize} px</span>
                      <Button size="sm" icon={<RotateCcw />} loading={busyKey === "size"} onClick={() => commitSize(PET_SIZE_DEFAULT)}>
                        重置 205px
                      </Button>
                    </div>
                    <div className={s.presets}>
                      {SIZE_PRESETS.map((p) => (
                        <Button
                          key={p.value}
                          size="sm"
                          variant={currentSize === p.value ? "soft" : "ghost"}
                          onClick={() => commitSize(p.value)}
                        >
                          {p.label}
                        </Button>
                      ))}
                    </div>
                  </div>
                </Field>

                <div className="hh-row-wrap hh-between hh-gap-3">
                  <Switch
                    checked={cfg.topMost !== false}
                    disabled={busyKey === "topMost"}
                    label={
                      <span className="hh-row hh-gap-1">
                        <Pin size={14} />
                        <span>窗口始终置顶（TopMost · ShowWithoutActivation）</span>
                      </span>
                    }
                    onChange={(v) => applyPatch({ topMost: v }, "topMost", v ? "已开启桌面置顶" : "已取消桌面置顶")}
                  />
                  {data?.petLibraryDir && (
                    <span className="hh-xs hh-subtle hh-mono hh-ellipsis" title={data.petLibraryDir}>
                      精灵库路径：{data.petLibraryDir}
                    </span>
                  )}
                </div>
              </div>
            </div>

            {!cfg.enabled && (
              <Alert
                tone="accent"
                style={{ marginTop: 14 }}
                title="当前桌宠处于隐藏状态"
                actions={
                  <Button size="sm" variant="soft" onClick={() => applyPatch({ enabled: true }, "toggle", "已召唤真实精灵桌宠")}>
                    立即召唤
                  </Button>
                }
              >
                点击「立即召唤」或在下方全量 {catalogCount} 只精灵图集中选择任意角色，即可自动拉取精灵并召唤透明无抢焦桌宠。
              </Alert>
            )}
          </Panel>

          <Panel
            title="全量桌宠精灵图集库"
            subtitle={`共收录 ${catalogCount} 只角色（本地图集已就绪 ${data?.localReadyCount || 0} 只）· 任意角色点击即自动拉取图集并召唤`}
            actions={
              <div className="hh-row-wrap hh-gap-2">
                <Button
                  size="sm"
                  variant="primary"
                  icon={<CloudDownload size={14} />}
                  loading={busyKey === "sync-page"}
                  disabled={characters.length === 0 || Boolean(busyKey && busyKey !== "sync-page")}
                  onClick={handleSyncVisiblePets}
                >
                  {syncProgress
                    ? `同步中 ${syncProgress.done}/${syncProgress.total}…`
                    : `一键同步当前页角色 (${characters.length})`}
                </Button>
                <Button size="sm" variant={localOnly ? "soft" : "ghost"} onClick={() => setLocalOnly((v) => !v)}>
                  {localOnly ? "仅看本地已就绪 ✓" : "仅看本地已就绪"}
                </Button>
                <SearchInput
                  value={query}
                  onChange={(val) => {
                    setQuery(val);
                    setPageLimit(60);
                  }}
                  placeholder="搜索花花 / Corgi / Otter / DSH / 作者…"
                  size="sm"
                  style={{ width: 240 }}
                />
              </div>
            }
          >
            {categories.length > 0 && (
              <div className="hh-row-wrap hh-gap-1" style={{ marginBottom: 12 }}>
                <Button
                  size="sm"
                  variant={category === "" ? "soft" : "ghost"}
                  onClick={() => {
                    setCategory("");
                    setPageLimit(60);
                  }}
                >
                  全部 ({data?.totalCount ?? catalogCount})
                </Button>
                {categories.map((c) => (
                  <Button
                    key={c.name}
                    size="sm"
                    variant={category === c.name ? "soft" : "ghost"}
                    onClick={() => {
                      setCategory(c.name);
                      setPageLimit(60);
                    }}
                  >
                    {c.name} ({c.totalCount})
                  </Button>
                ))}
              </div>
            )}

            {loading && !data ? (
              <LoadingBlock rows={5} label="扫描全量桌宠精灵图集索引…" />
            ) : error ? (
              <ErrorState error={error} onRetry={() => reload()} />
            ) : characters.length === 0 ? (
              <EmptyState
                cat
                title="没有找到匹配的桌宠精灵"
                description="试试清空筛选条件，或搜索「花花」「Corgi」「Otter」「DSH」"
                action={
                  query || category || localOnly ? (
                    <Button
                      size="sm"
                      onClick={() => {
                        setQuery("");
                        setCategory("");
                        setLocalOnly(false);
                      }}
                    >
                      查看全部角色
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <>
                <div className={s.catalogGrid}>
                  {characters.map((p) => {
                    const isCurrent = p.id === cfg.characterId;
                    const switching = busyKey === `char-${p.id}`;
                    const cardCacheKey = petSpriteVers[p.id] || globalSpriteVer || undefined;
                    const framePreviewUrl =
                      p.previewUrl || `/api/v1/ecosystem/pets/preview?id=${encodeURIComponent(p.id)}&mode=frame`;
                    return (
                      <div key={p.id} className={clsx(s.charCard, isCurrent && s.charCardActive)}>
                        <div className={s.charTop}>
                          <div className={s.charThumb}>
                            <PetAvatar
                              characterId={p.id}
                              action={isCurrent ? cfg.action : "idle"}
                              size={52}
                              animated={isCurrent && Boolean(p.localReady)}
                              previewUrl={framePreviewUrl}
                              spriteUrl={p.spriteUrl}
                              frames={p.frames}
                              columns={p.columns}
                              kind={p.kind}
                              localReady={p.localReady}
                              cacheKey={cardCacheKey}
                            />
                          </div>
                          <div className={s.charInfo}>
                            <div className={s.charName} title={p.name}>
                              {p.name}
                            </div>
                            <div className={s.charBadges}>
                              <Badge tone="neutral">{p.license || "MIT"}</Badge>
                              {p.localReady ? (
                                <Badge tone="success">已缓存</Badge>
                              ) : p.bundled ? (
                                <Badge tone="accent">内置</Badge>
                              ) : (
                                <Badge tone="info">按需直下</Badge>
                              )}
                              <Badge tone="neutral">{p.frames || 48} 帧</Badge>
                            </div>
                          </div>
                        </div>

                        <div className={s.charMeta}>
                          来源：{p.source || "Huahua Studio"} · 作者：{p.author || "开源社区"}
                        </div>

                        <div className={s.charFoot}>
                          <Button
                            size="sm"
                            block
                            variant={isCurrent && cfg.enabled ? "soft" : "primary"}
                            icon={isCurrent && cfg.enabled ? <Check /> : <Sparkles />}
                            loading={switching}
                            onClick={() => void handleSummonCharacter(p)}
                          >
                            {isCurrent && cfg.enabled ? "当前陪伴中" : "召唤 / 切换此桌宠"}
                          </Button>
                        </div>
                      </div>
                    );
                  })}
                </div>

                {characters.length < matchedCount && (
                  <div style={{ display: "flex", justifyContent: "center", marginTop: 14 }}>
                    <Button size="sm" onClick={() => setPageLimit((n) => Math.min(500, n + 100))} disabled={loading}>
                      加载更多精灵（已显示 {characters.length} / {matchedCount}）
                    </Button>
                  </div>
                )}
              </>
            )}
          </Panel>
        </div>
      )}

      {tab === "skills" && (
        <Panel
          title="全量 45 项工具箱智能体能力矩阵"
          subtitle="桌宠 AI 智能体已直连全部剪辑、831剧本、AI创作配音、工作台运营与娱乐系统接口，点击任意示例即可立即测试运行"
          actions={
            <SearchInput
              value={skillQuery}
              onChange={setSkillQuery}
              placeholder="搜索剪辑 / 分集 / 配音 / 831 / 备忘…"
              size="sm"
              style={{ width: 250 }}
            />
          }
        >
          <div className="hh-row-wrap hh-gap-1" style={{ marginBottom: 14 }}>
            <Button size="sm" variant={skillCat === "" ? "soft" : "ghost"} onClick={() => setSkillCat("")}>
              全部能力 ({agentTools.length})
            </Button>
            {Object.entries(CATEGORY_LABELS).map(([k, label]) => (
              <Button key={k} size="sm" variant={skillCat === k ? "soft" : "ghost"} onClick={() => setSkillCat(k)}>
                {label}
              </Button>
            ))}
          </div>

          <div className={s.skillGrid}>
            {filteredSkills.map((spec) => (
              <div key={spec.name} className={s.skillCard}>
                <div className="hh-row hh-between hh-gap-2">
                  <span className={s.skillTitle}>{spec.title}</span>
                  <Badge tone="accent">{spec.catalogToolIds?.[0] || "全局"}</Badge>
                </div>
                <div className="hh-xs hh-mono hh-subtle">{spec.name}</div>
                <div className={s.skillDesc}>{spec.description}</div>
                {spec.examplePrompts && spec.examplePrompts[0] && (
                  <div style={{ marginTop: "auto", paddingTop: 4 }}>
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={<Play size={12} />}
                      onClick={() => {
                        setTab("agent");
                        sendInstruction(spec.examplePrompts[0]);
                      }}
                    >
                      试运行：{spec.examplePrompts[0].slice(0, 22)}…
                    </Button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </Panel>
      )}
    </Page>
  );
}
