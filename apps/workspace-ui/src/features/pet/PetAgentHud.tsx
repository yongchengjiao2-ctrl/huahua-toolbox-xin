import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Cpu,
  ExternalLink,
  FolderOpen,
  Loader2,
  Mic,
  MicOff,
  PhoneCall,
  PhoneOff,
  Plus,
  Puzzle,
  RefreshCw,
  Save,
  Send,
  Settings2,
  Square,
  Volume2,
  WandSparkles,
  X,
  Zap,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer, pickFolder, postDesktopShellMessage } from "@/core/desktop";
import { clsx } from "@/core/format";
import { useRoute } from "@/core/router";
import { useSession } from "@/core/session";
import { Badge, Button, IconButton, Tooltip, toast } from "@/ui";
import { PetAvatar } from "./PetAvatar";
import { PET_DEFAULT_CHARACTER, PET_DEFAULT_NAME, usePetStore } from "./store";
import { usePetAgentStore } from "./agentStore";
import type { PetBrowseDirsResult, PetLLMTestResult, PetToolExecutionOutput } from "./agentTypes";
import s from "./PetAgentHud.module.css";

type ChannelDeckKey = "combo" | "editing" | "script_831" | "creation_audio" | "workspace_studio" | "all_tools";

interface QuickTaskChip {
  label: string;
  prompt: string;
  needFolder: boolean;
}

const CHANNEL_DECKS: Record<Exclude<ChannelDeckKey, "all_tools">, { label: string; items: QuickTaskChip[] }> = {
  combo: {
    label: "跨频道连招",
    items: [
      {
        label: "粗剪导草稿 + 黑边质检 + 记备忘（跨3频道）",
        prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿，顺便检测一下黑边问题，再记一条备忘录：第一集粗剪与黑边质检已完成",
        needFolder: true,
      },
      {
        label: "选中目录一键 9:16 粗剪导草稿",
        prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿",
        needFolder: true,
      },
      {
        label: "合成霸总配音 + 生成打戏提示词（跨2频道）",
        prompt: "配音：三年之期已到，恭迎龙王归位！；顺便帮我生成一段风雪古庙双刀对决 15 秒打戏提示词",
        needFolder: false,
      },
      {
        label: "查今日秒薪 + 添加下午审片任务",
        prompt: "查一下我今天赚了多少秒薪，再添加今日下午工作任务：复核第1到5集精剪成片",
        needFolder: false,
      },
    ],
  },
  editing: {
    label: "剪辑成片(12)",
    items: [
      { label: "多轨去气口精剪导草稿", prompt: "帮我把选中的素材剪辑成 9:16 竖屏，去掉停顿气口并导出剪映草稿", needFolder: true },
      { label: "剧集粗剪（对齐剧本字幕）", prompt: "帮我把选中的素材目录粗剪成 9:16 竖屏并导出剪映草稿", needFolder: true },
      { label: "视频黑边质检扫描", prompt: "帮我检测这个目录里所有视频的黑边问题", needFolder: true },
      { label: "按 8 秒防切嘴智能分集", prompt: "把这个目录或母片按每集 8 秒智能防切嘴分集导出", needFolder: true },
      { label: "3 套去重高光混剪", prompt: "把这个目录做成 15 秒竖屏高光混剪，生成 2 个版本", needFolder: true },
      { label: "剧集视频顺序重命名", prompt: "把这个文件夹里的视频按集数顺序重命名", needFolder: true },
      { label: "首帧封面替换合成", prompt: "替换合成这个目录里视频的竖屏首帧封面", needFolder: true },
    ],
  },
  script_831: {
    label: "831与剧本(6)",
    items: [
      { label: "解析目录剧本场次与角色", prompt: "帮我解析查看这个目录下的剧本角色台词与场次统计", needFolder: true },
      { label: "录入新剧本自动拆章", prompt: "录入新剧本《风雪龙王》：第一章 破庙归来\n萧战推门踏雪而入，护住苏轻雪。", needFolder: false },
      { label: "批量剧本爽点钩子分析", prompt: "对剧本执行 831 批量爽点钩子与冲突密度分析：三年之期已到，全场震惊反转", needFolder: false },
      { label: "查看 831 连接与剧集任务", prompt: "查看 831 助手连接状态与当前分集下载队列", needFolder: false },
    ],
  },
  creation_audio: {
    label: "AI创作配音(8)",
    items: [
      { label: "合成霸总台词配音", prompt: "配音：三年之期已到，恭迎龙王归位！", needFolder: false },
      { label: "15s 武打分镜提示词", prompt: "帮我生成一段风雪古庙双刀对决 15 秒打戏提示词", needFolder: false },
      { label: "AI 漫剧锁脸分镜生成", prompt: "用 AI 漫剧助手生成国风修仙画风分镜提示词：白衣剑客立于风雪断崖", needFolder: false },
      { label: "生成第 1-3 集竖屏海报封面", prompt: "为《寒渊归来》生成第 1 到 3 集 9:16 竖屏黑金风格剧集封面", needFolder: false },
      { label: "提取字幕纯净台词文案", prompt: "帮我提取清洗这个目录下字幕文件的纯净台词文案", needFolder: true },
      { label: "推荐反转高燃 BGM", prompt: "为都市龙王身份揭晓全场震惊的反转剧情推荐卡点 BGM", needFolder: false },
    ],
  },
  workspace_studio: {
    label: "核心工作台(15)",
    items: [
      { label: "今日秒薪收益查询", prompt: "查一下我今天赚了多少秒薪", needFolder: false },
      { label: "新建个人备忘录", prompt: "记一条备忘录：下午五点复核霸总第1集粗剪草稿", needFolder: false },
      { label: "新增今日工作排期", prompt: "添加今日下午工作任务：完成第1到5集竖屏成片核对", needFolder: false },
      { label: "立项登记新短剧项目", prompt: "在立项台账新建登记短剧项目《风雪龙王》共80集", needFolder: false },
      { label: "项目硬盘体量与成本核算", prompt: "扫描核算这个目录的素材体量与项目存储成本", needFolder: true },
      { label: "创建影策多人协作画布", prompt: "创建一个名叫《风雪龙王第一季》的影策多人协作画布房间", needFolder: false },
      { label: "查看海外短剧热榜趋势", prompt: "查看今日海外短剧热榜排行数据", needFolder: false },
      { label: "切换柯基桌面巡逻", prompt: "把桌宠换成元气柯基并开启桌面巡逻走路", needFolder: false },
    ],
  },
};

const PROVIDER_PRESETS: Array<{ value: string; label: string; baseUrl: string; model: string }> = [
  { value: "deepseek", label: "DeepSeek 官方 API", baseUrl: "https://api.deepseek.com/v1", model: "deepseek-chat" },
  { value: "openai", label: "OpenAI / 兼容中转接口", baseUrl: "https://api.openai.com/v1", model: "gpt-4o-mini" },
  { value: "qwen", label: "通义千问 DashScope", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus" },
  { value: "siliconflow", label: "硅基流动 SiliconFlow", baseUrl: "https://api.siliconflow.cn/v1", model: "deepseek-ai/DeepSeek-V3" },
  { value: "doubao", label: "火山方舟豆包 Doubao", baseUrl: "https://ark.cn-beijing.volces.com/api/v3", model: "doubao-1-5-pro-32k-250115" },
  { value: "openrouter", label: "OpenRouter 聚合网关", baseUrl: "https://openrouter.ai/api/v1", model: "openai/gpt-4o-mini" },
  { value: "claude", label: "Anthropic Claude", baseUrl: "https://api.anthropic.com/v1", model: "claude-3-5-sonnet-latest" },
  { value: "ollama", label: "本机 Ollama (免Key)", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen2.5:7b" },
];

export interface PetAgentHudProps {
  mode?: "floating" | "standalone" | "embedded";
  onOpenSettingsTab?: () => void;
}

export function PetAgentHud({ mode = "floating", onOpenSettingsTab }: PetAgentHudProps) {
  const petCfg = usePetStore((st) => st.config);
  const currentToolId = useRoute((st) => st.toolId);
  const catalogTools = useSession((st) => st.tools);

  const {
    hudOpen,
    setHudOpen,
    config,
    tools: agentTools,
    messages,
    attachedPath,
    setAttachedPath,
    autoJumpOnFinish,
    setAutoJumpOnFinish,
    sending,
    streamingText,
    statusHint,
    liveTools,
    pttRecording,
    pttInterim,
    realtimeState,
    micLevel,
    realtimeInterim,
    loadInitial,
    saveConfig,
    testLLMConnection,
    browseDirectories,
    createNewSession,
    sendInstruction,
    cancelSending,
    startPushToTalk,
    finishPushToTalkAndSend,
    startRealtimeCall,
    stopRealtimeCall,
    interruptRealtimeSpeech,
    executeClientCommand,
  } = usePetAgentStore();

  const [draft, setDraft] = useState("");
  const [showApiDrawer, setShowApiDrawer] = useState(false);
  const [showChannelDeck, setShowChannelDeck] = useState(false);
  const [deckKey, setDeckKey] = useState<ChannelDeckKey>("combo");
  const [toolFilter, setToolFilter] = useState("");

  // Inline API Quick-Connect form state
  const [apiBrainMode, setApiBrainMode] = useState("custom_llm");
  const [apiProvider, setApiProvider] = useState("deepseek");
  const [apiBaseUrl, setApiBaseUrl] = useState("https://api.deepseek.com/v1");
  const [apiModel, setApiModel] = useState("deepseek-chat");
  const [apiKeyInput, setApiKeyInput] = useState("");
  const [testingApi, setTestingApi] = useState(false);
  const [probeResult, setProbeResult] = useState<PetLLMTestResult | null>(null);

  // Inline folder browser state
  const [showDirPicker, setShowDirPicker] = useState(false);
  const [dirLoading, setDirLoading] = useState(false);
  const [dirData, setDirData] = useState<PetBrowseDirsResult | null>(null);
  const [manualPathInput, setManualPathInput] = useState("");

  const scrollRef = useRef<HTMLDivElement>(null);

  // Always load config + 45-channel tools whenever HUD is visible (including floating bottom-right mode!)
  useEffect(() => {
    if ((mode !== "floating" || hudOpen) && !config) {
      loadInitial();
    }
  }, [mode, hudOpen, config, loadInitial]);

  useEffect(() => {
    if (!config) return;
    if (config.brainMode) {
      setApiBrainMode(config.brainMode === "builtin_agent" ? "custom_llm" : config.brainMode);
    }
    if (config.llmProvider) setApiProvider(config.llmProvider);
    if (config.llmBaseUrl) setApiBaseUrl(config.llmBaseUrl);
    if (config.llmModel) setApiModel(config.llmModel);
  }, [config]);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [messages.length, streamingText, liveTools.length, realtimeInterim, pttInterim]);

  const catalogNameById = useMemo(() => {
    const m = new Map<string, string>();
    m.set("home", "首页桌面");
    for (const ct of catalogTools) {
      m.set(ct.id, ct.name);
    }
    return m;
  }, [catalogTools]);

  const filteredAgentTools = useMemo(() => {
    const q = toolFilter.trim().toLowerCase();
    if (!q) return agentTools;
    return agentTools.filter(
      (t) =>
        t.title.toLowerCase().includes(q) ||
        t.name.toLowerCase().includes(q) ||
        t.description.toLowerCase().includes(q) ||
        t.catalogToolIds.some((cid) => (catalogNameById.get(cid) || cid).toLowerCase().includes(q))
    );
  }, [agentTools, toolFilter, catalogNameById]);

  if (mode === "floating" && !hudOpen) {
    return null;
  }

  const inRealtime = realtimeState !== "idle";
  const personaName = config?.personaName || petCfg?.characterName || PET_DEFAULT_NAME;
  const charId = petCfg?.characterId || PET_DEFAULT_CHARACTER;
  const currentScreenTitle = catalogNameById.get(currentToolId || "home") || currentToolId || "首页桌面";

  const isApiConnected = Boolean(
    config &&
      (config.hasLlmKey ||
        (config.activeBrainSummary && !config.activeBrainSummary.includes("免配置离线")))
  );

  const loadDirBrowser = async (targetPath = "") => {
    setDirLoading(true);
    try {
      const res = await browseDirectories(targetPath);
      setDirData(res);
      setManualPathInput(res.currentPath || targetPath);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDirLoading(false);
    }
  };

  const handlePickFolder = async () => {
    if (isInDesktopShell()) {
      const res = await pickFolder({ title: "选择需要花花处理的视频/剧本/资产文件夹" });
      if (!res.cancelled && res.path) {
        setAttachedPath(res.path);
      }
      return;
    }
    const nextOpen = !showDirPicker;
    setShowDirPicker(nextOpen);
    if (nextOpen) {
      await loadDirBrowser(attachedPath || "");
    }
  };

  const handleProviderPresetChange = (prov: string) => {
    setApiProvider(prov);
    const found = PROVIDER_PRESETS.find((x) => x.value === prov);
    if (found) {
      setApiBaseUrl(found.baseUrl);
      setApiModel(found.model);
    }
  };

  const handleSaveAndTestApi = async () => {
    setTestingApi(true);
    setProbeResult(null);
    try {
      const patch: Record<string, any> = {
        brainMode: apiBrainMode,
        llmProvider: apiProvider,
        llmBaseUrl: apiBaseUrl.trim(),
        llmModel: apiModel.trim(),
      };
      if (apiKeyInput.trim()) {
        patch.llmApiKey = apiKeyInput.trim();
      }
      await saveConfig(patch);
      const res = await testLLMConnection({
        brainMode: apiBrainMode,
        provider: apiProvider,
        baseUrl: apiBaseUrl.trim(),
        model: apiModel.trim(),
        apiKey: apiKeyInput.trim() || undefined,
      });
      setProbeResult(res);
      if (res.ok) {
        setApiKeyInput("");
        toast.success(`API 链路已打通：${res.model} (${res.latencyMs}ms)`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setTestingApi(false);
    }
  };

  const handleQuickChip = async (item: QuickTaskChip) => {
    if (item.needFolder && !attachedPath) {
      if (isInDesktopShell()) {
        const res = await pickFolder({ title: "请选择要处理的文件夹位置" });
        if (res.cancelled || !res.path) return;
        setAttachedPath(res.path);
        await sendInstruction(item.prompt);
        return;
      }
      // Auto-browse and pre-bind default demo folder if available so one click immediately works!
      try {
        const browsed = await browseDirectories("");
        if (browsed?.currentPath) {
          setAttachedPath(browsed.currentPath);
          usePetAgentStore.setState({ attachedPath: browsed.currentPath });
          await sendInstruction(item.prompt);
          return;
        }
      } catch {
        /* open dir picker if auto-resolve fails */
      }
      setShowDirPicker(true);
      setDraft(item.prompt);
      return;
    }
    await sendInstruction(item.prompt);
  };

  const handleSubmit = async () => {
    const text = draft.trim();
    if (!text && !attachedPath) return;
    setDraft("");
    await sendInstruction(text);
  };

  const handleCloseWindow = () => {
    if (mode === "standalone" && isInDesktopShell()) {
      postDesktopShellMessage({ type: "hide_pet_agent_popup" });
      return;
    }
    setHudOpen(false);
  };

  const handleJumpFullVoiceSettings = () => {
    if (onOpenSettingsTab) {
      onOpenSettingsTab();
      return;
    }
    executeClientCommand({ type: "open_tool", toolId: "desktop-pet", params: { tab: "voice" } });
    if (mode === "floating") setHudOpen(false);
  };

  const renderToolResultCard = (res: PetToolExecutionOutput, key: string) => {
    const targetModName = res.catalogToolId ? catalogNameById.get(res.catalogToolId) || res.catalogToolId : "";
    return (
      <div key={key} className={s.toolCard}>
        <div className={s.toolCardHead}>
          <span className={s.toolName}>
            {res.ok ? <CheckCircle2 size={13} color="var(--success)" /> : <AlertCircle size={13} color="var(--danger)" />}
            <span>{res.toolName}</span>
            {targetModName && <span style={{ fontWeight: 400, opacity: 0.78 }}>· {targetModName}</span>}
          </span>
          <Badge tone={res.ok ? "success" : "danger"}>{res.durationMs}ms</Badge>
        </div>
        <div className={s.toolSummary}>{res.summary}</div>
        {(res.catalogToolId || (res.outputPaths && res.outputPaths.length > 0)) && (
          <div className={s.toolActions}>
            {res.catalogToolId && (
              <button
                type="button"
                className={s.toolLinkBtn}
                onClick={() => executeClientCommand({ type: "open_tool", toolId: res.catalogToolId })}
              >
                <ExternalLink size={11} />
                <span>打开「{targetModName || "对应频道"}」查看</span>
              </button>
            )}
            {res.outputPaths?.slice(0, 2).map((p) => (
              <button
                key={p}
                type="button"
                className={s.toolLinkBtn}
                title={p}
                onClick={() => {
                  if (isInDesktopShell()) {
                    openInExplorer(p, false);
                  } else {
                    navigator.clipboard?.writeText(p).catch(() => {});
                    toast.success(`产物路径已生成：${p}`);
                  }
                }}
              >
                <FolderOpen size={11} />
                <span>产物: {p.split(/[\\/]/).slice(-2).join("/")}</span>
              </button>
            ))}
          </div>
        )}
      </div>
    );
  };

  const panelNode = (
    <section
      className={clsx(
        s.hud,
        mode === "standalone" && s.hudStandalone,
        mode === "embedded" && s.hudEmbedded
      )}
      aria-label="花花桌宠全频道 AI 调度面板"
    >
      {/* 1. Top Header with Direct API Connect & Realtime Voice */}
      <header className={s.header}>
        <div className={s.headerIdentity}>
          <div className={clsx(s.avatarWrap, (inRealtime || sending) && s.avatarWrapLive)}>
            <PetAvatar
              characterId={charId}
              action={sending || realtimeState === "thinking" ? "focus" : inRealtime ? "wave" : "idle"}
              size={34}
              animated
            />
          </div>
          <div className={s.titleGroup}>
            <div className={s.titleRow}>
              <span>{personaName} · 全频道派活</span>
              <Badge tone={inRealtime ? "success" : isApiConnected ? "success" : "accent"}>
                {inRealtime ? "实时语音中" : isApiConnected ? "API已打通" : "全箱45项直连"}
              </Badge>
            </div>
            <div className={s.subtitle} title={config?.activeBrainSummary}>
              {config?.activeBrainSummary || "任意界面直接派发全箱 45 频道任务"}
            </div>
          </div>
        </div>

        <div className={s.headerActions}>
          <Tooltip content="直接在此接入/测试大模型 API（无需离开当前界面）" side="bottom">
            <Button
              size="sm"
              variant={showApiDrawer ? "primary" : "soft"}
              icon={<Cpu size={13} />}
              onClick={() => setShowApiDrawer(!showApiDrawer)}
            >
              API接入
            </Button>
          </Tooltip>
          <Tooltip content={inRealtime ? "挂断全双工实时语音" : "开启全双工实时语音（免按键随时说话派活与打断）"} side="bottom">
            <Button
              size="sm"
              variant={inRealtime ? "danger" : "soft"}
              icon={inRealtime ? <PhoneOff size={13} /> : <PhoneCall size={13} />}
              onClick={() => (inRealtime ? stopRealtimeCall() : startRealtimeCall())}
            >
              {inRealtime ? "挂断" : "实时语音"}
            </Button>
          </Tooltip>
          <Tooltip content="展开/收起全频道 45 项快捷派活库" side="bottom">
            <IconButton label="全频道任务库" active={showChannelDeck} onClick={() => setShowChannelDeck(!showChannelDeck)}>
              <Puzzle size={15} />
            </IconButton>
          </Tooltip>
          <Tooltip content="新建对话上下文" side="bottom">
            <IconButton label="新建会话" onClick={() => createNewSession()}>
              <Plus size={15} />
            </IconButton>
          </Tooltip>
          {mode !== "embedded" && (
            <Tooltip content="收起面板 (Ctrl+Shift+A)" side="bottom">
              <IconButton label="收起面板" onClick={handleCloseWindow}>
                <X size={15} />
              </IconButton>
            </Tooltip>
          )}
        </div>
      </header>

      {/* 2. Current Screen Awareness & Background Dispatch Mode Bar */}
      <div className={s.contextBar}>
        <div className={s.contextLeft} title={`当前所在界面：${currentScreenTitle}（可直接跨界面安排全箱 45 项频道任务）`}>
          <Zap size={12} color="var(--accent)" />
          <span className="hh-ellipsis">
            当前界面：<strong style={{ color: "var(--text)" }}>{currentScreenTitle}</strong> · 跨任意频道直接干活
          </span>
        </div>
        <button
          type="button"
          className={clsx(s.modeToggleBtn, autoJumpOnFinish && s.modeToggleBtnActive)}
          title={
            autoJumpOnFinish
              ? "当前：任务完成后自动跳转打开对应频道界面（点击切换为后台派活不切页）"
              : "当前：在后台静默跨频道干活，不打断您当前界面（点击切换为完成后自动跳转）"
          }
          onClick={() => setAutoJumpOnFinish(!autoJumpOnFinish)}
        >
          <span>{autoJumpOnFinish ? "干完自动跳页" : "后台派活不切页"}</span>
        </button>
      </div>

      {/* 3. Inline API Quick-Connect & Connectivity Probe Drawer */}
      {showApiDrawer && (
        <div className={s.inlineDrawer}>
          <div className={s.drawerTitleRow}>
            <span>大模型 API 直连配置（全量 45 频道 Function Calling）</span>
            <button type="button" className={s.toolLinkBtn} onClick={handleJumpFullVoiceSettings}>
              <Settings2 size={11} />
              <span>语音/唤醒词高级设置</span>
            </button>
          </div>

          <div className={s.formGrid2}>
            <select
              className={s.miniSelect}
              value={apiBrainMode}
              onChange={(e) => setApiBrainMode(e.target.value)}
              aria-label="API调度模式"
            >
              <option value="custom_llm">自定义大模型 API 直连</option>
              <option value="auto">智能自适应 (API优先+离线兜底)</option>
              <option value="yingce_channel">复用影策网关已配渠道</option>
              <option value="builtin_agent">仅用内置离线引擎 (免Key)</option>
            </select>

            <select
              className={s.miniSelect}
              value={apiProvider}
              onChange={(e) => handleProviderPresetChange(e.target.value)}
              aria-label="大模型服务商"
            >
              {PROVIDER_PRESETS.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </select>
          </div>

          {apiBrainMode !== "yingce_channel" && apiBrainMode !== "builtin_agent" && (
            <>
              <input
                type="text"
                className={s.miniInput}
                value={apiBaseUrl}
                onChange={(e) => setApiBaseUrl(e.target.value)}
                placeholder="API Base URL，如 https://api.deepseek.com/v1"
              />
              <div className={s.formGrid2}>
                <input
                  type="text"
                  className={s.miniInput}
                  value={apiModel}
                  onChange={(e) => setApiModel(e.target.value)}
                  placeholder="模型名称，如 deepseek-chat"
                />
                <input
                  type="password"
                  className={s.miniInput}
                  value={apiKeyInput}
                  onChange={(e) => setApiKeyInput(e.target.value)}
                  placeholder={config?.hasLlmKey ? `已加密保存 (${config.maskedLlmKey})` : "粘贴 API Key (sk-...)"}
                />
              </div>
            </>
          )}

          <div className="hh-row hh-between">
            <span style={{ fontSize: 11, color: "var(--text-2)" }}>
              密钥采用 AES-256-GCM 加密存储，接入后自动驱动全部 45 项工具
            </span>
            <Button
              size="sm"
              variant="primary"
              icon={testingApi ? <RefreshCw size={12} className={s.spin} /> : <Save size={12} />}
              loading={testingApi}
              onClick={handleSaveAndTestApi}
            >
              保存并实测连通
            </Button>
          </div>

          {probeResult && (
            <div className={clsx(s.probeResult, probeResult.ok ? s.probeOk : s.probeErr)}>
              {probeResult.ok
                ? `已打通 ${probeResult.provider} · ${probeResult.model}（耗时 ${probeResult.latencyMs}ms · 全45频道工具协议就绪）`
                : probeResult.error || probeResult.replyPreview}
            </div>
          )}
        </div>
      )}

      {/* 4. Full-Duplex Realtime Voice Active Banner */}
      {inRealtime && (
        <div className={s.rtBanner}>
          <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
            <div className={s.rtWave} aria-hidden>
              {[0.45, 0.85, 1.0, 0.7, 0.5].map((mult, idx) => {
                const h = Math.max(4, Math.round((realtimeState === "speaking" ? 0.65 : Math.max(0.18, micLevel)) * 16 * mult));
                return <span key={idx} className={s.rtBar} style={{ height: `${h}px` }} />;
              })}
            </div>
            <span className="hh-ellipsis">
              {realtimeInterim
                ? `正在听：「${realtimeInterim}」`
                : realtimeState === "connecting"
                  ? "正在建立实时语音通道…"
                  : realtimeState === "thinking"
                    ? "正在跨频道执行任务…"
                    : realtimeState === "speaking"
                      ? "语音汇报中（开口说话即可随时打断）"
                      : "全双工聆听中 · 直接说出任意频道任务"}
            </span>
          </div>
          {realtimeState === "speaking" && (
            <Button size="sm" variant="ghost" icon={<Volume2 size={13} />} onClick={interruptRealtimeSpeech}>
              打断播报
            </Button>
          )}
        </div>
      )}

      {/* 5. Main Conversation & Multi-Channel Task Stream */}
      <div ref={scrollRef} className={s.body}>
        {(messages.length === 0 || showChannelDeck) && (
          <div className={s.welcomeBox}>
            <div className="hh-row hh-between">
              <div className="hh-row hh-gap-1">
                <WandSparkles size={14} color="var(--accent)" />
                <span className={s.welcomeTitle}>全频道任务调度台（点选或直接输入一句话+路径）</span>
              </div>
              {messages.length > 0 && (
                <button type="button" className={s.toolLinkBtn} onClick={() => setShowChannelDeck(false)}>
                  收起
                </button>
              )}
            </div>

            <div className={s.channelStrip}>
              {(["combo", "editing", "script_831", "creation_audio", "workspace_studio", "all_tools"] as ChannelDeckKey[]).map(
                (ck) => {
                  const title = ck === "all_tools" ? `全45项工具(${agentTools.length || 46})` : CHANNEL_DECKS[ck].label;
                  return (
                    <button
                      key={ck}
                      type="button"
                      className={clsx(s.channelPill, deckKey === ck && s.channelPillActive)}
                      onClick={() => setDeckKey(ck)}
                    >
                      {title}
                    </button>
                  );
                }
              )}
            </div>

            {deckKey === "all_tools" ? (
              <div className="hh-col hh-gap-2">
                <input
                  type="text"
                  className={s.miniInput}
                  value={toolFilter}
                  onChange={(e) => setToolFilter(e.target.value)}
                  placeholder="搜索全部 45 项频道工具（如 粗剪、831、漫剧、秒薪、黑边、配音）…"
                />
                <div className={s.dirList}>
                  {filteredAgentTools.map((t) => (
                    <button
                      key={t.name}
                      type="button"
                      className={s.chip}
                      title={`${t.description}\n示例：${t.examplePrompts?.[0] || t.title}`}
                      onClick={() => {
                        const sample = t.examplePrompts?.[0] || `执行${t.title}`;
                        setDraft(sample);
                      }}
                    >
                      <span>{t.title}</span>
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <div className={s.quickChips}>
                {CHANNEL_DECKS[deckKey].items.map((item) => (
                  <button key={item.label} type="button" className={s.chip} onClick={() => handleQuickChip(item)}>
                    <span>{item.label}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {messages.map((m) => (
          <div
            key={m.id}
            className={clsx(s.msgRow, m.role === "user" ? s.msgRowUser : s.msgRowAssistant)}
          >
            {m.toolResults && m.toolResults.length > 0 && (
              <div className={s.toolList}>
                {m.toolResults.map((tr, idx) => renderToolResultCard(tr, `${m.id}_tr_${idx}`))}
              </div>
            )}
            <div className={clsx(s.bubble, m.role === "user" ? s.bubbleUser : s.bubbleAssistant)}>
              {m.content}
            </div>
          </div>
        ))}

        {(sending || liveTools.length > 0 || streamingText) && (
          <div className={clsx(s.msgRow, s.msgRowAssistant)}>
            {liveTools.length > 0 && (
              <div className={s.toolList}>
                {liveTools.map((lt) =>
                  lt.result ? (
                    renderToolResultCard(lt.result, lt.call.id)
                  ) : (
                    <div key={lt.call.id} className={s.toolCard}>
                      <div className={s.toolCardHead}>
                        <span className={s.toolName}>
                          <Loader2 size={13} className={s.spin} color="var(--accent)" />
                          <span>{lt.call.name}</span>
                        </span>
                        <Badge tone="accent">执行中</Badge>
                      </div>
                    </div>
                  )
                )}
              </div>
            )}
            <div className={clsx(s.bubble, s.bubbleAssistant)}>
              {streamingText || statusHint || "正在调用工具箱接口处理…"}
            </div>
          </div>
        )}
      </div>

      {/* 6. Inline Local Directory & Media Browser (Zero window.prompt!) */}
      {showDirPicker && (
        <div className={s.inlineDrawer}>
          <div className={s.drawerTitleRow}>
            <span>选择或输入要处理的文件夹/视频位置</span>
            <button type="button" className={s.toolLinkBtn} onClick={() => setShowDirPicker(false)}>
              关闭
            </button>
          </div>

          {dirData?.quickRoots && dirData.quickRoots.length > 0 && (
            <div className={s.channelStrip}>
              {dirData.quickRoots.map((rt) => (
                <button
                  key={rt.path}
                  type="button"
                  className={clsx(s.channelPill, dirData.currentPath === rt.path && s.channelPillActive)}
                  onClick={() => loadDirBrowser(rt.path)}
                >
                  {rt.name}
                </button>
              ))}
            </div>
          )}

          <div className="hh-row hh-gap-1">
            <input
              type="text"
              className={s.miniInput}
              style={{ flex: 1, fontFamily: "var(--font-mono)" }}
              value={manualPathInput}
              onChange={(e) => setManualPathInput(e.target.value)}
              placeholder="输入任意盘符或素材目录路径，如 D:\短剧\第1集"
            />
            <Button
              size="sm"
              variant="soft"
              onClick={() => loadDirBrowser(manualPathInput)}
              disabled={dirLoading || !manualPathInput.trim()}
            >
              打开
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Check size={12} />}
              disabled={!manualPathInput.trim()}
              onClick={() => {
                setAttachedPath(manualPathInput.trim());
                setShowDirPicker(false);
              }}
            >
              选中此路径
            </Button>
          </div>

          {dirData && (
            <>
              <div className="hh-row hh-between" style={{ fontSize: 11, color: "var(--text-2)" }}>
                <span>
                  当前目录识别：{dirData.videoCount} 视频 · {dirData.audioCount} 音频 · {dirData.subtitleCount} 字幕 ·{" "}
                  {dirData.scriptCount} 剧本
                </span>
                {dirData.parentPath && (
                  <button type="button" className={s.toolLinkBtn} onClick={() => loadDirBrowser(dirData.parentPath!)}>
                    返回上级目录
                  </button>
                )}
              </div>
              {dirData.directories.length > 0 && (
                <div className={s.dirList}>
                  {dirData.directories.map((sub) => (
                    <button key={sub.path} type="button" className={s.dirBtn} onClick={() => loadDirBrowser(sub.path)}>
                      <FolderOpen size={11} color="var(--accent)" />
                      <span className="hh-ellipsis">{sub.name}</span>
                    </button>
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      )}

      {/* 7. Bottom Composer Bar */}
      <footer className={s.footer}>
        {attachedPath && (
          <div className={s.attachBar}>
            <FolderOpen size={13} color="var(--accent)" />
            <span className={s.attachPath} title={attachedPath}>
              目标位置：{attachedPath}
            </span>
            <button type="button" className={s.toolLinkBtn} onClick={handlePickFolder}>
              更换
            </button>
            <button
              type="button"
              className={s.toolLinkBtn}
              onClick={() => setAttachedPath("")}
              aria-label="移除附带路径"
            >
              清除
            </button>
          </div>
        )}

        {pttRecording && (
          <div className={s.attachBar}>
            <Mic size={13} color="var(--danger)" />
            <span className={s.attachPath}>{pttInterim || "正在录音识别，再次点击麦克风立即发送执行…"}</span>
          </div>
        )}

        <div className={s.composerRow}>
          <Tooltip content="选择或输入要处理的文件夹/视频路径" side="top">
            <IconButton label="选择目标文件夹" active={showDirPicker || Boolean(attachedPath)} onClick={handlePickFolder}>
              <FolderOpen size={16} />
            </IconButton>
          </Tooltip>

          <Tooltip content={pttRecording ? "点击完成说话并立即派活" : "点击语音说指令"} side="top">
            <IconButton
              label={pttRecording ? "结束语音输入" : "语音输入指令"}
              className={clsx(pttRecording && s.micBtnActive)}
              onClick={() => (pttRecording ? finishPushToTalkAndSend() : startPushToTalk())}
            >
              {pttRecording ? <MicOff size={16} /> : <Mic size={16} />}
            </IconButton>
          </Tooltip>

          <textarea
            className={s.textarea}
            rows={1}
            value={draft}
            placeholder="直接输入任意频道指令或路径，如：把选中目录粗剪成9:16，顺便测黑边…"
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                if (!sending) handleSubmit();
              }
            }}
          />

          {sending ? (
            <Button variant="danger" size="sm" icon={<Square size={13} />} onClick={cancelSending}>
              停止
            </Button>
          ) : (
            <Button
              variant="primary"
              size="sm"
              icon={<Send size={14} />}
              disabled={!draft.trim() && !attachedPath}
              onClick={handleSubmit}
            >
              派活
            </Button>
          )}
        </div>
      </footer>
    </section>
  );

  if (mode === "floating") {
    return createPortal(panelNode, document.body);
  }
  return panelNode;
}
