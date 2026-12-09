import { useCallback, useEffect, useMemo, useState } from "react";
import { Blocks, Bot, Coins, Lock, Mic, Plug, PlugZap, RefreshCw, Save, Trash2 } from "lucide-react";
import { ApiError, api, errMsg } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Panel,
  PasswordInput,
  SearchInput,
  Segmented,
  Select,
  Switch,
  Table,
  Tag,
  Textarea,
  confirm,
  toast,
  type Column,
} from "@/ui";
import { YingceDocDeployPanel } from "@/modules/canvas/YingceDocDeployPanel";
import type {
  YingceChannelItem,
  YingcePluginItem,
  YingceProbeResult,
  YingceProviderDescriptor,
} from "./types";
import s from "./admin.module.css";

interface PluginsMetaResponse {
  plugins?: YingcePluginItem[];
  providers?: YingceProviderDescriptor[];
  stats?: {
    rawEntriesScanned?: number;
    totalPlugins?: number;
    totalProviders?: number;
  };
}

export interface ScenePriceItem {
  scene: string;
  label: string;
  unit?: string;
  points: number;
  enabled: boolean;
}

const DEFAULT_SCENE_PRICES: ScenePriceItem[] = [
  { scene: "pet_llm_chat", label: "花花桌宠 AI 大模型对话与派活", unit: "每次对话", points: 0, enabled: true },
  { scene: "pet_voice_asr", label: "花花语音识别转写 (ASR)", unit: "每次识别", points: 0, enabled: true },
  { scene: "pet_voice_tts", label: "花花语音合成播报 (TTS)", unit: "每次播报", points: 0, enabled: true },
  { scene: "canvas_ai_gen", label: "影策协同画布 AI 多模态生成", unit: "每次生成", points: 10, enabled: true },
  { scene: "831_video_gen", label: "831 批量剧本 AI 视频生成", unit: "每条视频", points: 25, enabled: true },
  { scene: "ai_roughcut", label: "短剧自动对齐粗剪导草稿", unit: "每次粗剪", points: 15, enabled: true },
  { scene: "codex_mcp_edit", label: "智能剪辑指令调度", unit: "每次指令", points: 8, enabled: true },
  { scene: "tts_synth", label: "云端 AI 情感配音合成", unit: "每次合成", points: 5, enabled: true },
  { scene: "video_inpaint", label: "视频无痕去字幕画面重绘", unit: "每次处理", points: 20, enabled: true },
  { scene: "llm_prompt", label: "剧本拆解 / 打戏分镜提示词生成", unit: "每次调用", points: 2, enabled: true },
  { scene: "image_gen", label: "剧集竖屏海报封面生成", unit: "每张图片", points: 6, enabled: true },
  { scene: "manga_gen", label: "AI 漫剧锁脸分镜生成", unit: "每次生成", points: 12, enabled: true },
];

const CAP_OPTIONS = [
  { value: "", label: "全部协议" },
  { value: "video", label: "视频" },
  { value: "image", label: "图片" },
  { value: "text", label: "文本" },
  { value: "audio", label: "音频" },
];

const LLM_PROVIDER_OPTIONS = [
  { value: "deepseek", label: "DeepSeek 官方兼容接口" },
  { value: "openai", label: "OpenAI / 通用兼容中转网关" },
  { value: "qwen", label: "阿里云通义千问 DashScope" },
  { value: "doubao", label: "火山方舟豆包 Doubao" },
  { value: "siliconflow", label: "硅基流动 SiliconFlow" },
  { value: "claude", label: "Anthropic Claude" },
  { value: "openrouter", label: "OpenRouter 聚合网关" },
  { value: "ollama", label: "私有化 Ollama 节点" },
];

function shouldAutoAllowLocal(providerId: string, baseUrl: string): boolean {
  const pv = providerId.toLowerCase();
  const bu = baseUrl.toLowerCase();
  return (
    /ollama|lmstudio|comfy|local/.test(pv) ||
    /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(bu)
  );
}

type GatewaySubTab = "channels" | "ai_voice_gateway" | "scene_pricing" | "plugins";

export function YingceChannelsTab() {
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const [plugins, setPlugins] = useState<YingcePluginItem[]>([]);
  const [providers, setProviders] = useState<YingceProviderDescriptor[]>([]);
  const [channels, setChannels] = useState<YingceChannelItem[]>([]);
  const [stats, setStats] = useState<{ rawEntriesScanned?: number; totalPlugins?: number; totalProviders?: number }>({});

  const [subTab, setSubTab] = useState<GatewaySubTab>("channels");
  const [capFilter, setCapFilter] = useState("");
  const [pluginSearch, setPluginSearch] = useState("");

  // 1. 影策官方渠道表单
  const [scope] = useState("system");
  const [providerId, setProviderId] = useState("");
  const [name, setName] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [secretKey, setSecretKey] = useState("");
  const [defaultModel, setDefaultModel] = useState("");
  const [allowLocalEndpoint, setAllowLocalEndpoint] = useState(false);

  const [probing, setProbing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [busyChannelId, setBusyChannelId] = useState("");
  const [probeResult, setProbeResult] = useState<YingceProbeResult | null>(null);

  // 2. 全站统一花花 AI 桌宠 & 语音服务后台网关配置（与影策接口放一起统一配置）
  const [gwBrainMode, setGwBrainMode] = useState("custom_llm");
  const [gwYingceChannelId, setGwYingceChannelId] = useState("");
  const [gwLlmProvider, setGwLlmProvider] = useState("deepseek");
  const [gwLlmBaseUrl, setGwLlmBaseUrl] = useState("https://api.deepseek.com/v1");
  const [gwLlmModel, setGwLlmModel] = useState("deepseek-chat");
  const [gwLlmApiKey, setGwLlmApiKey] = useState("");
  const [gwMaskedLlmKey, setGwMaskedLlmKey] = useState("");
  const [gwPersonaName, setGwPersonaName] = useState("花花");
  const [gwSystemPrompt, setGwSystemPrompt] = useState("");

  const [gwAsrEngine, setGwAsrEngine] = useState("auto");
  const [gwAsrBaseUrl, setGwAsrBaseUrl] = useState("https://api.openai.com/v1");
  const [gwAsrModel, setGwAsrModel] = useState("whisper-1");
  const [gwAsrApiKey, setGwAsrApiKey] = useState("");
  const [gwMaskedAsrKey, setGwMaskedAsrKey] = useState("");

  const [gwTtsEngine, setGwTtsEngine] = useState("auto");
  const [gwTtsBaseUrl, setGwTtsBaseUrl] = useState("https://api.openai.com/v1");
  const [gwTtsModel, setGwTtsModel] = useState("gpt-4o-mini-tts");
  const [gwTtsVoice, setGwTtsVoice] = useState("nova");
  const [gwTtsApiKey, setGwTtsApiKey] = useState("");
  const [gwMaskedTtsKey, setGwMaskedTtsKey] = useState("");
  const [gwAutoSpeak, setGwAutoSpeak] = useState(false);

  const [gwRealtimeEngine, setGwRealtimeEngine] = useState("cascaded_realtime");
  const [gwRealtimeUrl, setGwRealtimeUrl] = useState("wss://api.openai.com/v1/realtime");
  const [gwRealtimeModel, setGwRealtimeModel] = useState("gpt-4o-realtime-preview");
  const [gwRealtimeVoice, setGwRealtimeVoice] = useState("shimmer");
  const [gwRealtimeApiKey, setGwRealtimeApiKey] = useState("");
  const [gwMaskedRealtimeKey, setGwMaskedRealtimeKey] = useState("");

  const [gwSaving, setGwSaving] = useState(false);
  const [gwProbing, setGwProbing] = useState(false);
  const [gwProbeMsg, setGwProbeMsg] = useState<{ ok: boolean; text: string } | null>(null);

  // 3. 各操作消耗积分额度配置表 + 全网音乐音效库分发源
  const [scenePrices, setScenePrices] = useState<ScenePriceItem[]>(DEFAULT_SCENE_PRICES);
  const [savingPrices, setSavingPrices] = useState(false);
  const [audioCdnBaseUrl, setAudioCdnBaseUrl] = useState("");
  const [audioServerDir, setAudioServerDir] = useState("/data/audio-library");
  const [savingAudioMirror, setSavingAudioMirror] = useState(false);

  const applyAiGatewayConfig = useCallback((cfg: any) => {
    if (!cfg) return;
    if (cfg.brainMode) setGwBrainMode(cfg.brainMode);
    if (cfg.yingceChannelId != null) setGwYingceChannelId(cfg.yingceChannelId);
    if (cfg.llmProvider) setGwLlmProvider(cfg.llmProvider);
    if (cfg.llmBaseUrl) setGwLlmBaseUrl(cfg.llmBaseUrl);
    if (cfg.llmModel) setGwLlmModel(cfg.llmModel);
    if (cfg.maskedLlmKey) setGwMaskedLlmKey(cfg.maskedLlmKey);
    if (cfg.personaName) setGwPersonaName(cfg.personaName);
    if (cfg.customPrompt != null) setGwSystemPrompt(cfg.customPrompt);

    const v = cfg.voice || cfg;
    if (v.asrEngine) setGwAsrEngine(v.asrEngine);
    if (v.asrBaseUrl) setGwAsrBaseUrl(v.asrBaseUrl);
    if (v.asrModel) setGwAsrModel(v.asrModel);
    if (cfg.maskedAsrKey) setGwMaskedAsrKey(cfg.maskedAsrKey);

    if (v.ttsEngine) setGwTtsEngine(v.ttsEngine);
    if (v.ttsBaseUrl) setGwTtsBaseUrl(v.ttsBaseUrl);
    if (v.ttsModel) setGwTtsModel(v.ttsModel);
    if (v.ttsVoice) setGwTtsVoice(v.ttsVoice);
    if (typeof v.autoSpeak === "boolean") setGwAutoSpeak(v.autoSpeak);
    if (cfg.maskedTtsKey) setGwMaskedTtsKey(cfg.maskedTtsKey);

    const rt = cfg.realtime || cfg;
    if (rt.engine || rt.realtimeEngine) setGwRealtimeEngine(rt.engine || rt.realtimeEngine);
    if (rt.realtimeUrl) setGwRealtimeUrl(rt.realtimeUrl);
    if (rt.realtimeModel) setGwRealtimeModel(rt.realtimeModel);
    if (rt.realtimeVoice) setGwRealtimeVoice(rt.realtimeVoice);
    if (cfg.maskedRealtimeKey) setGwMaskedRealtimeKey(cfg.maskedRealtimeKey);
  }, []);

  const loadAiGatewayAndPricing = useCallback(async () => {
    try {
      const gwRes = await api
        .get<any>("/api/v1/admin/ai-gateway/config")
        .catch(() => api.get<any>("/api/v1/pet-agent/config"));
      applyAiGatewayConfig(gwRes?.config || gwRes);
    } catch {
      /* ignore optional */
    }

    try {
      const spRes = await api.get<any>("/api/v1/admin/membership/scene-pricing");
      const rawList: any[] = spRes?.rules || spRes?.items || spRes?.scenes || [];
      if (Array.isArray(rawList) && rawList.length > 0) {
        setScenePrices(
          rawList.map((r) => ({
            scene: String(r.scene || r.id || ""),
            label: String(r.label || r.name || r.scene || ""),
            unit: String(r.unit || "每次操作"),
            points: Math.max(0, Number(r.points ?? r.costPoints ?? 0)),
            enabled: r.enabled !== false,
          }))
        );
      }
    } catch {
      /* use default list until backend route responds */
    }

    try {
      const amRes = await api.get<any>("/api/v1/creation/audio-library/mirror-config");
      const mc = amRes?.config || amRes;
      if (mc?.cdnBaseUrl != null) setAudioCdnBaseUrl(String(mc.cdnBaseUrl));
      if (mc?.serverFilesDir) setAudioServerDir(String(mc.serverFilesDir));
    } catch {
      /* optional */
    }
  }, [applyAiGatewayConfig]);

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [plugRes, chRes] = await Promise.all([
        api.get<PluginsMetaResponse>("/api/v1/yingce/plugins"),
        api.get<{ channels?: YingceChannelItem[] }>("/api/v1/yingce/channels"),
      ]);
      const nextPlugins = plugRes?.plugins || [];
      const nextProviders = plugRes?.providers || [];
      setPlugins(nextPlugins);
      setProviders(nextProviders);
      setStats(plugRes?.stats || {});
      setChannels(chRes?.channels || []);
      setProviderId((cur) => cur || nextProviders[0]?.provider?.id || "");
      void loadAiGatewayAndPricing();
    } catch (e) {
      setError(e instanceof Error ? e : new Error(errMsg(e)));
    } finally {
      setLoading(false);
    }
  }, [loadAiGatewayAndPricing]);

  useEffect(() => {
    loadData();
  }, [loadData]);

  const handleProviderChange = (nextProv: string) => {
    setProviderId(nextProv);
    if (shouldAutoAllowLocal(nextProv, baseUrl)) setAllowLocalEndpoint(true);
  };

  const handleBaseUrlBlur = () => {
    if (shouldAutoAllowLocal(providerId, baseUrl)) setAllowLocalEndpoint(true);
  };

  const extractProbeResult = (raw: any): YingceProbeResult => {
    return (raw && (raw.result || raw.probe)) || raw || { connected: false };
  };

  const handleProbeDraft = async () => {
    setProbing(true);
    setProbeResult(null);
    try {
      const credentials: Record<string, string> = {};
      if (apiKey.trim()) credentials.apiKey = apiKey.trim();
      if (secretKey.trim()) credentials.secretKey = secretKey.trim();
      const res = await api.post("/api/v1/yingce/channels/probe", {
        providerId,
        baseUrl: baseUrl.trim(),
        apiKey: apiKey.trim(),
        secretKey: secretKey.trim(),
        credentials,
        model: defaultModel.trim(),
        allowLocalEndpoint,
      });
      const parsed = extractProbeResult(res);
      setProbeResult(parsed);
      if (parsed.connected) toast.success("上游连通性验证通过");
      else toast.warning(parsed.diagnostic?.actionableHint || "连接测试未通过");
    } catch (e) {
      const diag = e instanceof ApiError ? e.diagnostic : null;
      setProbeResult({
        connected: false,
        latencyMs: diag?.latencyMs,
        httpStatus: diag?.httpStatus || (e instanceof ApiError ? e.status : undefined),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      toast.error(`测试连接失败：${errMsg(e)}`);
    } finally {
      setProbing(false);
    }
  };

  const handleProbeSaved = async (channelId: string) => {
    setBusyChannelId(channelId);
    try {
      const res = await api.post("/api/v1/yingce/channels/probe", { channelId });
      const parsed = extractProbeResult(res);
      setProbeResult(parsed);
      if (parsed.connected) toast.success("已保存渠道连通性测试通过");
      else toast.warning(parsed.diagnostic?.actionableHint || "渠道探测失败");
    } catch (e) {
      const diag = e instanceof ApiError ? e.diagnostic : null;
      setProbeResult({
        connected: false,
        latencyMs: diag?.latencyMs,
        httpStatus: diag?.httpStatus || (e instanceof ApiError ? e.status : undefined),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      toast.error(`渠道探测失败：${errMsg(e)}`);
    } finally {
      setBusyChannelId("");
    }
  };

  const handleSaveChannel = async () => {
    if (!providerId) {
      toast.warning("请选择关联协议插件 Provider");
      return;
    }
    setSaving(true);
    try {
      const credentials: Record<string, string> = { apiKey: apiKey.trim() };
      if (secretKey.trim()) credentials.secretKey = secretKey.trim();
      await api.post("/api/v1/yingce/channels", {
        scope,
        providerId,
        name: name.trim(),
        baseUrl: baseUrl.trim(),
        defaultModel: defaultModel.trim(),
        allowLocalEndpoint,
        executionMode: "upstream",
        enabled: true,
        credentials,
      });
      toast.success("已通过 AES-256-GCM 加密保存模型算力渠道");
      setName("");
      setApiKey("");
      setSecretKey("");
      await loadData();
    } catch (e) {
      toast.error(`保存模型渠道失败：${errMsg(e)}`);
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteChannel = async (ch: YingceChannelItem) => {
    const ok = await confirm({
      title: `删除模型算力渠道「${ch.name}」？`,
      message: "删除后将无法继续通过该渠道发起生成任务，已加密的密钥也会同步清除。",
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    setBusyChannelId(ch.id);
    try {
      await api.post("/api/v1/yingce/channels/delete", { channelId: ch.id });
      toast.success("已删除模型渠道");
      await loadData();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyChannelId("");
    }
  };

  const buildAiGatewayPayload = () => {
    const payload: Record<string, any> = {
      personaName: gwPersonaName.trim() || "花花",
      customPrompt: gwSystemPrompt,
      brainMode: gwBrainMode,
      yingceChannelId: gwYingceChannelId,
      llmProvider: gwLlmProvider,
      llmBaseUrl: gwLlmBaseUrl.trim(),
      llmModel: gwLlmModel.trim(),
      asrEngine: gwAsrEngine,
      asrBaseUrl: gwAsrBaseUrl.trim(),
      asrModel: gwAsrModel.trim(),
      ttsEngine: gwTtsEngine,
      ttsBaseUrl: gwTtsBaseUrl.trim(),
      ttsModel: gwTtsModel.trim(),
      ttsVoice: gwTtsVoice.trim(),
      autoSpeak: gwAutoSpeak,
      realtimeEngine: gwRealtimeEngine,
      realtimeUrl: gwRealtimeUrl.trim(),
      realtimeModel: gwRealtimeModel.trim(),
      realtimeVoice: gwRealtimeVoice.trim(),
    };
    if (gwLlmApiKey.trim()) payload.llmApiKey = gwLlmApiKey.trim();
    if (gwAsrApiKey.trim()) payload.asrApiKey = gwAsrApiKey.trim();
    if (gwTtsApiKey.trim()) payload.ttsApiKey = gwTtsApiKey.trim();
    if (gwRealtimeApiKey.trim()) payload.realtimeApiKey = gwRealtimeApiKey.trim();
    return payload;
  };

  const handleSaveAiGateway = async () => {
    setGwSaving(true);
    try {
      const payload = buildAiGatewayPayload();
      const res = await api
        .put<any>("/api/v1/admin/ai-gateway/config", payload)
        .catch(() => api.post<any>("/api/v1/pet-agent/config", payload));
      applyAiGatewayConfig(res?.config || res);
      setGwLlmApiKey("");
      setGwAsrApiKey("");
      setGwTtsApiKey("");
      setGwRealtimeApiKey("");
      toast.success("已加密保存全站花花 AI 桌宠与语音服务后台网关配置");
    } catch (e) {
      toast.error(`保存网关配置失败：${errMsg(e)}`);
    } finally {
      setGwSaving(false);
    }
  };

  const handleProbeAiGateway = async () => {
    setGwProbing(true);
    setGwProbeMsg(null);
    try {
      const body = {
        brainMode: gwBrainMode,
        yingceChannelId: gwYingceChannelId,
        provider: gwLlmProvider,
        baseUrl: gwLlmBaseUrl.trim(),
        model: gwLlmModel.trim(),
        apiKey: gwLlmApiKey.trim() || undefined,
      };
      const res = await api
        .post<any>("/api/v1/admin/ai-gateway/probe", body)
        .catch(() => api.post<any>("/api/v1/pet-agent/config/test-llm", body));
      const ok = Boolean(res?.ok || res?.connected);
      setGwProbeMsg({
        ok,
        text: ok
          ? `连通成功：${res.provider || gwLlmProvider} · ${res.model || gwLlmModel} (${res.latencyMs || 0}ms)`
          : res?.error || res?.replyPreview || "连接未通过，请检查 Base URL 与密钥",
      });
      if (ok) toast.success("花花 AI 大模型网关测连通过");
      else toast.warning("测连未通过，请查看诊断信息");
    } catch (e) {
      setGwProbeMsg({ ok: false, text: errMsg(e) });
      toast.error(errMsg(e));
    } finally {
      setGwProbing(false);
    }
  };

  const handleSaveScenePrices = async () => {
    setSavingPrices(true);
    try {
      const pricing: Record<string, number> = {};
      const items = scenePrices.map((it) => {
        const pts = it.enabled ? Math.max(0, Math.round(it.points)) : 0;
        pricing[it.scene] = pts;
        return { ...it, points: pts };
      });
      await api.put("/api/v1/admin/membership/scene-pricing", { items, pricing });
      toast.success("已保存各操作消耗积分额度配置（全端实时生效）");
      await loadAiGatewayAndPricing();
    } catch (e) {
      toast.error(`保存积分消耗额度失败：${errMsg(e)}`);
    } finally {
      setSavingPrices(false);
    }
  };

  const providerOptions = useMemo(
    () =>
      providers.map((d) => ({
        value: d.provider.id,
        label: `${d.provider.label} (${d.pluginId} · ${(d.provider.capabilities || []).join("/")})`,
      })),
    [providers]
  );

  const yingceChannelOptions = useMemo(
    () => [
      { value: "", label: "自动优选已启用的影策官方渠道" },
      ...channels.map((c) => ({
        value: c.id,
        label: `${c.name} (${c.providerId}${c.defaultModel ? ` · ${c.defaultModel}` : ""})`,
      })),
    ],
    [channels]
  );

  const filteredPlugins = useMemo(() => {
    const q = pluginSearch.trim().toLowerCase();
    return plugins.filter((p) => {
      if (capFilter && !(p.capabilities || []).includes(capFilter)) return false;
      if (!q) return true;
      return `${p.id} ${p.name} ${(p.providerIds || []).join(" ")}`.toLowerCase().includes(q);
    });
  }, [plugins, capFilter, pluginSearch]);

  const channelCols: Column<YingceChannelItem>[] = [
    {
      key: "name",
      title: "渠道名称",
      render: (c) => (
        <div className="hh-col hh-gap-1">
          <strong>{c.name}</strong>
          {c.defaultModel && (
            <span className="hh-xs hh-subtle">
              默认模型：<code>{c.defaultModel}</code>
            </span>
          )}
        </div>
      ),
    },
    {
      key: "scope",
      title: "计费归属",
      width: 145,
      render: (c) => (
        <Badge tone={c.scope === "user" ? "success" : "warning"}>
          {c.scope === "user" ? "个人 BYOK (0积分)" : "系统级共享"}
        </Badge>
      ),
    },
    {
      key: "providerId",
      title: "协议 Provider",
      render: (c) => <code>{c.providerId}</code>,
    },
    {
      key: "baseUrl",
      title: "Base URL",
      render: (c) => (
        <code className="hh-xs hh-muted hh-ellipsis" style={{ display: "inline-block", maxWidth: 200 }}>
          {c.baseUrl || "插件默认"}
        </code>
      ),
    },
    {
      key: "secret",
      title: "脱敏密钥",
      width: 120,
      render: (c) => <code>{(c.maskedSecrets && c.maskedSecrets.apiKey) || "已加密"}</code>,
    },
    {
      key: "actions",
      title: "操作",
      width: 155,
      render: (c) => (
        <div className={s.inlineActions}>
          <Button
            size="sm"
            icon={<PlugZap />}
            loading={busyChannelId === c.id}
            onClick={() => handleProbeSaved(c.id)}
          >
            测连
          </Button>
          {c.id === "sys-yingce-studio" ? (
            <span className="hh-xs hh-subtle">内置保底</span>
          ) : (
            <Button
              size="sm"
              variant="danger-ghost"
              icon={<Trash2 />}
              disabled={busyChannelId === c.id}
              onClick={() => handleDeleteChannel(c)}
            >
              删除
            </Button>
          )}
        </div>
      ),
    },
  ];

  const pluginCols: Column<YingcePluginItem>[] = [
    { key: "id", title: "插件 ID", render: (p) => <code>{p.id}</code> },
    {
      key: "name",
      title: "名称与版本",
      render: (p) => (
        <span>
          <strong>{p.name}</strong> {p.version && <span className="hh-xs hh-subtle">v{p.version}</span>}
        </span>
      ),
    },
    {
      key: "capabilities",
      title: "多模态能力",
      render: (p) =>
        (p.capabilities || []).length ? (
          <span className="hh-row-wrap hh-gap-1">
            {(p.capabilities || []).map((c) => (
              <Badge key={c} tone="accent">
                {c}
              </Badge>
            ))}
          </span>
        ) : (
          <span className="hh-xs hh-subtle">扩展 / 支付</span>
        ),
    },
    {
      key: "providerIds",
      title: "贡献 Provider ID",
      render: (p) => <code className="hh-xs">{(p.providerIds || []).join(", ") || "—"}</code>,
    },
    {
      key: "sourceKind",
      title: "加载源",
      width: 110,
      render: (p) => (
        <span className="hh-small hh-muted">{p.sourceKind === "yingce_repo" ? "影策全量包" : "内置核心包"}</span>
      ),
    },
  ];

  if (loading) {
    return (
      <Panel title="影策算力渠道与花花 AI / 语音后台网关">
        <LoadingBlock rows={5} />
      </Panel>
    );
  }
  if (error) {
    return <ErrorState error={error} onRetry={loadData} />;
  }

  const discovered = Array.isArray(probeResult?.discoveredModels)
    ? probeResult.discoveredModels.filter(Boolean)
    : [];

  return (
    <div className={s.stack}>
      <div className="hh-between hh-row-wrap">
        <Segmented<GatewaySubTab>
          value={subTab}
          onChange={setSubTab}
          items={[
            { value: "channels", label: "影策算力渠道配置", icon: <Plug />, count: channels.length },
            { value: "ai_voice_gateway", label: "花花AI与语音服务网关", icon: <Bot /> },
            { value: "scene_pricing", label: "各操作消耗积分配置", icon: <Coins />, count: scenePrices.length },
            { value: "plugins", label: "协议插件清单", icon: <Blocks />, count: stats.totalPlugins || plugins.length },
          ]}
        />
        <Button size="sm" icon={<RefreshCw />} onClick={loadData}>
          刷新全部配置
        </Button>
      </div>

      {subTab === "channels" && (
        <>
          <Panel
            title="新增影策官方统一加密算力渠道"
            subtitle="支持影策 yingce.plugin/v2 协议；已全面收归后台统一配置并按用户操作积分额度结算（下方可切换至「花花AI与语音服务网关」一起配置 API 链接）"
            icon={<Lock />}
          >
            <FormGrid cols={2}>
              <Field label="渠道归属范围">
                <Input readOnly value="系统级官方统一渠道 (Scope: system)" />
              </Field>
              <Field label="关联协议插件 (yingce.plugin/v2)" required>
                <Select
                  value={providerId}
                  onChange={(e) => handleProviderChange(e.target.value)}
                  options={providerOptions}
                  placeholder="选择协议插件"
                />
              </Field>
              <Field label="渠道显示名称">
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：Seedance 2.0 专线"
                />
              </Field>
              <Field label="自定义 Base URL" hint="留空使用插件默认地址">
                <Input
                  value={baseUrl}
                  onChange={(e) => setBaseUrl(e.target.value)}
                  onBlur={handleBaseUrlBlur}
                  placeholder="例如 https://api.openai.com 或 http://127.0.0.1:11434"
                />
              </Field>
              <Field label="API Key 密钥" hint="AES-256-GCM 加密落盘，绝不明文回传">
                <PasswordInput
                  mono
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  placeholder="sk-..."
                />
              </Field>
              <Field label="Secret Key（可选）" hint="火山 / 腾讯 / 阿里云等双密钥协议填写">
                <PasswordInput
                  mono
                  value={secretKey}
                  onChange={(e) => setSecretKey(e.target.value)}
                  placeholder="留空表示单 API Key 鉴权"
                />
              </Field>
              <Field label="默认模型 ID（可选）" hint="可点击下方测连自动发现并一键选用">
                <Input
                  value={defaultModel}
                  onChange={(e) => setDefaultModel(e.target.value)}
                  placeholder="例如 gpt-4o / deepseek-chat / qwen2.5:14b"
                />
              </Field>
              <div className="hh-row" style={{ alignItems: "flex-end", paddingBottom: 6 }}>
                <Switch
                  checked={allowLocalEndpoint}
                  onChange={setAllowLocalEndpoint}
                  label="允许本地端点 (Ollama / LM Studio / ComfyUI)"
                />
              </div>
            </FormGrid>

            <div className="hh-row-wrap" style={{ justifyContent: "flex-end", marginTop: 14 }}>
              <Button icon={<PlugZap />} loading={probing} onClick={handleProbeDraft}>
                测试连接并拉取模型
              </Button>
              <Button variant="primary" icon={<Lock />} loading={saving} onClick={handleSaveChannel}>
                加密保存渠道
              </Button>
            </div>

            {probeResult && (
              <div className={clsx(s.probeBox, probeResult.connected ? s.probeBoxOk : s.probeBoxErr)}>
                <div className="hh-between hh-row-wrap">
                  <div className="hh-row-wrap">
                    <Badge tone={probeResult.connected ? "success" : "danger"} dot>
                      {probeResult.connected ? "连接成功" : "连接失败"}
                    </Badge>
                    {probeResult.latencyMs != null && <Badge tone="neutral">延迟 {probeResult.latencyMs} ms</Badge>}
                    {probeResult.httpStatus ? <Badge tone="neutral">HTTP {probeResult.httpStatus}</Badge> : null}
                    {probeResult.probeMethod && <Badge tone="neutral">{probeResult.probeMethod}</Badge>}
                  </div>
                  {probeResult.resolvedUrl && (
                    <code className="hh-xs hh-subtle hh-ellipsis" style={{ maxWidth: 340 }}>
                      {probeResult.resolvedUrl}
                    </code>
                  )}
                </div>
                <div className="hh-small" style={{ marginTop: 8 }}>
                  <strong>诊断提示：</strong>
                  {probeResult.diagnostic?.actionableHint ||
                    (probeResult.connected ? "上游连通性验证通过" : probeResult.diagnostic?.upstreamMessage || "连接测试失败")}
                </div>
                {discovered.length > 0 && (
                  <div style={{ marginTop: 10 }}>
                    <div className="hh-xs hh-subtle">
                      已发现可用模型（{discovered.length} 个，点击一键填入默认模型）：
                    </div>
                    <div className={s.modelTags}>
                      {discovered.slice(0, 80).map((m) => (
                        <Tag
                          key={m}
                          active={defaultModel === m}
                          onClick={() => {
                            setDefaultModel(m);
                            toast.success(`已选用模型：${m}`);
                          }}
                        >
                          {m}
                        </Tag>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}
          </Panel>

          <Panel title={`已配置影策算力渠道（${channels.length}）`} flush>
            <Table
              flush
              compact
              columns={channelCols}
              data={channels}
              rowKey={(c) => c.id}
              empty="暂无已配置算力渠道"
            />
          </Panel>
        </>
      )}

      {subTab === "ai_voice_gateway" && (
        <div className="hh-col hh-gap-4">
          <Panel
            title="花花桌宠 AI 大模型统一 API 接入（站长后台为全体用户统一配置）"
            subtitle="前台用户界面已隐藏 API 密钥设置；由站长在此与影策接口统一配置 API 链接，作为平台付费增值服务供全体用户开箱即用"
            icon={<Bot />}
            actions={
              <div className="hh-row hh-gap-2">
                <Button size="sm" icon={<PlugZap size={14} />} loading={gwProbing} onClick={handleProbeAiGateway}>
                  测试 API 连通性
                </Button>
                <Button size="sm" variant="primary" icon={<Save size={14} />} loading={gwSaving} onClick={handleSaveAiGateway}>
                  加密保存 AI 与语音配置
                </Button>
              </div>
            }
          >
            <FormGrid cols={2}>
              <Field label="花花 AI 算力路由模式">
                <Select
                  value={gwBrainMode}
                  onChange={(e) => setGwBrainMode(e.target.value)}
                  options={[
                    { value: "custom_llm", label: "独立配置专属大模型 API 链接" },
                    { value: "yingce_channel", label: "直接复用左侧已配置的影策官方算力渠道" },
                    { value: "auto", label: "智能高可用（独立 API 优先 · 故障自动切影策/内置兜底）" },
                  ]}
                />
              </Field>
              <Field label="绑定影策算力渠道（复用模式下生效）">
                <Select
                  value={gwYingceChannelId}
                  onChange={(e) => setGwYingceChannelId(e.target.value)}
                  options={yingceChannelOptions}
                />
              </Field>

              {gwBrainMode !== "yingce_channel" && (
                <>
                  <Field label="大模型协议 / 服务商">
                    <Select
                      value={gwLlmProvider}
                      onChange={(e) => setGwLlmProvider(e.target.value)}
                      options={LLM_PROVIDER_OPTIONS}
                    />
                  </Field>
                  <Field label="API 接口链接 (Base URL)">
                    <Input
                      mono
                      value={gwLlmBaseUrl}
                      onChange={(e) => setGwLlmBaseUrl(e.target.value)}
                      placeholder="例如 https://api.deepseek.com/v1"
                    />
                  </Field>
                  <Field label="默认模型 ID">
                    <Input
                      mono
                      value={gwLlmModel}
                      onChange={(e) => setGwLlmModel(e.target.value)}
                      placeholder="例如 deepseek-chat / gpt-4o-mini"
                    />
                  </Field>
                  <Field label={`API Key 密钥 ${gwMaskedLlmKey ? `（已保存 ${gwMaskedLlmKey}）` : ""}`}>
                    <PasswordInput
                      mono
                      value={gwLlmApiKey}
                      onChange={(e) => setGwLlmApiKey(e.target.value)}
                      placeholder={gwMaskedLlmKey ? "留空保持原加密密钥不变" : "粘贴 sk-..."}
                    />
                  </Field>
                </>
              )}

              <Field label="全站默认助手名称">
                <Input value={gwPersonaName} onChange={(e) => setGwPersonaName(e.target.value)} placeholder="花花" />
              </Field>
              <Field label="平台级系统提示词补充（可选）">
                <Textarea
                  rows={2}
                  value={gwSystemPrompt}
                  onChange={(e) => setGwSystemPrompt(e.target.value)}
                  placeholder="例如：简洁回答用户短剧剪辑指令，优先直接调用工具执行…"
                />
              </Field>
            </FormGrid>

            {gwProbeMsg && (
              <div className={clsx(s.probeBox, gwProbeMsg.ok ? s.probeBoxOk : s.probeBoxErr)} style={{ marginTop: 12 }}>
                <Badge tone={gwProbeMsg.ok ? "success" : "danger"} dot>
                  {gwProbeMsg.ok ? "API 已打通" : "测连未通过"}
                </Badge>
                <span className="hh-small" style={{ marginLeft: 10 }}>
                  {gwProbeMsg.text}
                </span>
              </div>
            )}
          </Panel>

          <Panel
            title="语音服务统一后台挂载（ASR 语音识别 · TTS 语音合成 · Realtime 语音通道）"
            subtitle="已从前台用户界面移入站长后台统一管控；支持优先调用本机双模型（Index-TTS2 / VoxCPM2）并挂载云端语音接口兜底"
            icon={<Mic />}
          >
            <FormGrid cols={2}>
              <Field label="语音识别（ASR）默认引擎">
                <Select
                  value={gwAsrEngine}
                  onChange={(e) => setGwAsrEngine(e.target.value)}
                  options={[
                    { value: "auto", label: "自动优选（本地/客户端流式识别 + 云端 Whisper 兜底）" },
                    { value: "openai_whisper", label: "后台挂载云端 Whisper / SenseVoice API" },
                    { value: "local_whisper", label: "客户端本地 Faster-Whisper / FunASR" },
                    { value: "browser_stt", label: "客户端内置免配流式识别" },
                  ]}
                />
              </Field>
              <Field label={`云端 ASR 接口地址与模型 ${gwMaskedAsrKey ? `（密钥 ${gwMaskedAsrKey}）` : ""}`}>
                <div className="hh-row hh-gap-2">
                  <Input mono value={gwAsrBaseUrl} onChange={(e) => setGwAsrBaseUrl(e.target.value)} placeholder="https://api.siliconflow.cn/v1" />
                  <Input mono value={gwAsrModel} onChange={(e) => setGwAsrModel(e.target.value)} placeholder="whisper-1" />
                </div>
              </Field>
              <Field label="云端 ASR API Key（可选，留空复用上方大模型密钥）">
                <PasswordInput
                  mono
                  value={gwAsrApiKey}
                  onChange={(e) => setGwAsrApiKey(e.target.value)}
                  placeholder={gwMaskedAsrKey ? "留空保持不变" : "sk-..."}
                />
              </Field>

              <Field label="语音合成（TTS）默认引擎">
                <Select
                  value={gwTtsEngine}
                  onChange={(e) => setGwTtsEngine(e.target.value)}
                  options={[
                    { value: "auto", label: "自动优选（优先客户端 VoxCPM2/Index-TTS2 → 后台云端 TTS）" },
                    { value: "local_voxcpm2", label: "客户端本地 VoxCPM2 (:8808)" },
                    { value: "local_indextts2", label: "客户端本地 Index-TTS2 (:7860)" },
                    { value: "openai_tts", label: "后台挂载云端 OpenAI / CosyVoice / FishSpeech 接口" },
                    { value: "fish_audio", label: "后台挂载 Fish Audio 接口" },
                    { value: "elevenlabs", label: "后台挂载 ElevenLabs 多语种接口" },
                  ]}
                />
              </Field>
              <Field label="云端 TTS 接口地址与模型">
                <div className="hh-row hh-gap-2">
                  <Input mono value={gwTtsBaseUrl} onChange={(e) => setGwTtsBaseUrl(e.target.value)} placeholder="https://api.openai.com/v1" />
                  <Input mono value={gwTtsModel} onChange={(e) => setGwTtsModel(e.target.value)} placeholder="gpt-4o-mini-tts" />
                </div>
              </Field>
              <Field label={`云端 TTS 默认音色与密钥 ${gwMaskedTtsKey ? `（已保存 ${gwMaskedTtsKey}）` : ""}`}>
                <div className="hh-row hh-gap-2">
                  <Input mono value={gwTtsVoice} onChange={(e) => setGwTtsVoice(e.target.value)} placeholder="nova / 音色ID" />
                  <PasswordInput
                    mono
                    value={gwTtsApiKey}
                    onChange={(e) => setGwTtsApiKey(e.target.value)}
                    placeholder={gwMaskedTtsKey ? "留空保持不变" : "TTS API Key"}
                  />
                </div>
              </Field>

              <Field label="后台实时语音网关（可选预留）">
                <div className="hh-row hh-gap-2">
                  <Input mono value={gwRealtimeUrl} onChange={(e) => setGwRealtimeUrl(e.target.value)} placeholder="wss://api.openai.com/v1/realtime" />
                  <Input mono value={gwRealtimeModel} onChange={(e) => setGwRealtimeModel(e.target.value)} placeholder="gpt-4o-realtime-preview" />
                </div>
              </Field>
              <Field label={`Realtime 音色与密钥 ${gwMaskedRealtimeKey ? `（已保存 ${gwMaskedRealtimeKey}）` : ""}`}>
                <div className="hh-row hh-gap-2">
                  <Input mono value={gwRealtimeVoice} onChange={(e) => setGwRealtimeVoice(e.target.value)} placeholder="shimmer" />
                  <PasswordInput
                    mono
                    value={gwRealtimeApiKey}
                    onChange={(e) => setGwRealtimeApiKey(e.target.value)}
                    placeholder={gwMaskedRealtimeKey ? "留空保持不变" : "Realtime API Key"}
                  />
                </div>
              </Field>
            </FormGrid>

            <div className="hh-between hh-row-wrap" style={{ marginTop: 14 }}>
              <Switch checked={gwAutoSpeak} onChange={setGwAutoSpeak} label="允许任务完成后自动语音播报简要结果" />
              <Button variant="primary" icon={<Save size={14} />} loading={gwSaving} onClick={handleSaveAiGateway}>
                保存语音与 AI 后台挂载配置
              </Button>
            </div>
          </Panel>

          <Panel
            title="全网音乐音效库云端分发源配置（让所有花花用户外网共用整套 2.6 万+ 音乐音效库）"
            subtitle="解决外网用户无法访问内网共享盘的问题：将曲库上传至对象存储（OSS/COS/R2）或云服务器 /data/audio-library 目录后，全国所有客户端均可在线秒播并一键导入剪映"
            icon={<Plug />}
            actions={
              <Button
                size="sm"
                variant="primary"
                icon={<Save size={14} />}
                loading={savingAudioMirror}
                onClick={async () => {
                  setSavingAudioMirror(true);
                  try {
                    await api.put("/api/v1/creation/audio-library/mirror-config", {
                      cdnBaseUrl: audioCdnBaseUrl.trim(),
                      serverFilesDir: audioServerDir.trim(),
                      autoSyncIndex: true,
                    });
                    toast.success("已保存全网音乐音效库云端分发源配置");
                  } catch (e) {
                    toast.error(errMsg(e));
                  } finally {
                    setSavingAudioMirror(false);
                  }
                }}
              >
                保存音效库全网分发配置
              </Button>
            }
          >
            <FormGrid cols={2}>
              <Field
                label="方案一（推荐）：对象存储 / CDN 音频加速根地址"
                hint="将音效库按原相对目录传至阿里云 OSS / 腾讯云 COS / Cloudflare R2 后填入域名，免占云服务器带宽"
              >
                <Input
                  mono
                  value={audioCdnBaseUrl}
                  onChange={(e) => setAudioCdnBaseUrl(e.target.value)}
                  placeholder="例如 https://audio-cdn.yourdomain.com（留空则走右侧服务器目录直传）"
                />
              </Field>
              <Field
                label="方案二：云服务器本地曲库挂载目录"
                hint="也可直接将音效文件夹与 audio-index.json 上传到云服务器的此目录下对外流式分发"
              >
                <Input
                  mono
                  value={audioServerDir}
                  onChange={(e) => setAudioServerDir(e.target.value)}
                  placeholder="/data/audio-library"
                />
              </Field>
            </FormGrid>
          </Panel>
        </div>
      )}

      {subTab === "scene_pricing" && (
        <Panel
          title="付费项目 · 各操作消耗积分额度配置表"
          subtitle="您后续核算好每项操作的具体消耗额度后，可随时在此直接填写并保存，全站个人与小组算力池实时按此标准扣费"
          icon={<Coins />}
          actions={
            <Button variant="primary" size="sm" icon={<Save size={14} />} loading={savingPrices} onClick={handleSaveScenePrices}>
              保存全部操作扣费标准
            </Button>
          }
        >
          <div className="hh-col hh-gap-2">
            {scenePrices.map((item, idx) => (
              <div
                key={item.scene}
                className="hh-row hh-between hh-row-wrap hh-gap-3"
                style={{
                  padding: "10px 14px",
                  borderRadius: "var(--r-md)",
                  background: "var(--surface-2)",
                  border: "1px solid var(--border)",
                }}
              >
                <div className="hh-col hh-gap-1" style={{ minWidth: 240, flex: 1 }}>
                  <div className="hh-row hh-gap-2">
                    <strong>{item.label}</strong>
                    <code className="hh-xs hh-subtle">{item.scene}</code>
                  </div>
                  <span className="hh-xs hh-muted">计费单位：{item.unit || "每次操作"}</span>
                </div>

                <div className="hh-row hh-gap-3">
                  <div className="hh-row hh-gap-1" style={{ width: 165 }}>
                    <Input
                      type="number"
                      min={0}
                      value={String(item.points)}
                      onChange={(e) => {
                        const val = Math.max(0, Number(e.target.value || 0));
                        setScenePrices((prev) =>
                          prev.map((row, rIdx) => (rIdx === idx ? { ...row, points: val } : row))
                        );
                      }}
                    />
                    <span className="hh-xs hh-subtle" style={{ whiteSpace: "nowrap" }}>
                      积分
                    </span>
                  </div>
                  <Switch
                    checked={item.enabled}
                    onChange={(checked) =>
                      setScenePrices((prev) =>
                        prev.map((row, rIdx) => (rIdx === idx ? { ...row, enabled: checked } : row))
                      )
                    }
                    label={item.enabled ? "启用扣费" : "暂免扣费"}
                  />
                </div>
              </div>
            ))}
          </div>
        </Panel>
      )}

      {subTab === "plugins" && (
        <div className="hh-col hh-gap-4">
          <YingceDocDeployPanel
            yingceMeta={{
              plugins,
              providers,
              models: [],
              stats,
              channels,
              discoveredModels: [],
            }}
            onReloadMeta={loadData}
          />
          <Panel
            title={`已加载 yingce.plugin/v2 协议插件（${filteredPlugins.length}）`}
            subtitle={`扫描源条目 ${stats.rawEntriesScanned || 0} · 独立插件 ${stats.totalPlugins || plugins.length} · Provider 数 ${stats.totalProviders || providers.length}`}
            flush
            actions={
              <div className="hh-row-wrap">
                <Segmented value={capFilter} onChange={setCapFilter} items={CAP_OPTIONS} />
                <SearchInput
                  size="sm"
                  value={pluginSearch}
                  onChange={setPluginSearch}
                  placeholder="搜索插件 / Provider…"
                  style={{ width: 190 }}
                />
              </div>
            }
          >
            <Table
              flush
              compact
              columns={pluginCols}
              data={filteredPlugins.slice(0, 150)}
              rowKey={(p) => p.id}
              maxHeight={460}
              empty="没有匹配的协议插件"
            />
          </Panel>
        </div>
      )}
    </div>
  );
}
