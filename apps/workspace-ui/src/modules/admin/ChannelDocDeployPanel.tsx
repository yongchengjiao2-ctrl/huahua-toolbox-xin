import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  Code2,
  Copy,
  FileCode2,
  Globe,
  Lock,
  Plug,
  PlugZap,
  Plus,
  Radar,
  RefreshCw,
  Rocket,
  Sparkles,
  Trash2,
  XCircle,
} from "lucide-react";
import { ApiError, api, errMsg } from "@/core/api";
import { isAdmin, useConn } from "@/core/conn";
import { clsx, copyText } from "@/core/format";
import { useSession } from "@/core/session";
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  Field,
  FormGrid,
  Input,
  Panel,
  PasswordInput,
  Select,
  Switch,
  Table,
  Tag,
  Textarea,
  confirm,
  toast,
  type Column,
} from "@/ui";
import s from "./channelDocDeploy.module.css";

interface YingceMeta {
  plugins: any[];
  providers: any[];
  models: any[];
  stats: any;
  channels: any[];
  discoveredModels: string[];
}

interface YingceDiagnostic {
  actionableHint?: string;
  stage?: string;
  httpStatus?: number | string;
  latencyMs?: number | string;
  resolvedUrl?: string;
  upstreamCode?: string;
  upstreamMessage?: string;
  [k: string]: any;
}

interface ProbeChannelResult {
  connected: boolean;
  latencyMs?: number;
  httpStatus?: number;
  probeMethod?: string;
  resolvedUrl?: string;
  discoveredModels?: string[];
  diagnostic?: YingceDiagnostic | null;
  [k: string]: any;
}

function extractDiagnostic(err: any): YingceDiagnostic | null {
  if (!err) return null;
  if (err.diagnostic && typeof err.diagnostic === "object") return err.diagnostic;
  if (err.payload?.diagnostic && typeof err.payload.diagnostic === "object") return err.payload.diagnostic;
  if (err.payload?.task?.diagnostic && typeof err.payload.task.diagnostic === "object") return err.payload.task.diagnostic;
  return null;
}

interface ExtractedAPIParameter {
  name: string;
  type: string;
  required: boolean;
  defaultValue?: any;
  description?: string;
  mappedFrom?: string;
  enumValues?: string[];
  in?: string;
}

interface ExtractedAPISpec {
  name?: string;
  description?: string;
  capability?: string;
  baseUrl?: string;
  createMethod?: string;
  createPath?: string;
  contentType?: string;
  pollMethod?: string;
  pollPath?: string;
  resultMethod?: string;
  resultPath?: string;
  authType?: string;
  authHeader?: string;
  authPrefix?: string;
  authQuery?: string;
  parameters?: ExtractedAPIParameter[];
  models?: string[];
  docFormat?: string;
}

interface DeployFromDocResponse {
  ok: boolean;
  parserMode: "user_ai" | "deterministic" | "deterministic_fallback" | string;
  pluginId: string;
  providerId: string;
  extractedSpec: ExtractedAPISpec;
  manifestJson?: string;
  deployed: boolean;
  manifestPath?: string;
  savedChannelId?: string;
  probeResult?: ProbeChannelResult | null;
  warnings?: string[];
}

interface ChannelView {
  id: string;
  scope: "user" | "system" | string;
  name: string;
  providerId: string;
  baseUrl: string;
  executionMode?: string;
  defaultModel?: string;
  allowLocalEndpoint?: boolean;
  enabled: boolean;
  maskedSecrets?: Record<string, string>;
}

const SAMPLE_CURL_VIDEO = `curl -X POST https://api.example-video.ai/v1/videos/generations \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "seedance-pro-2",
    "prompt": "电影感推镜头，古风侠客雪夜拔剑",
    "aspect_ratio": "16:9",
    "duration": 5,
    "resolution": "1080p"
  }'

# 异步状态轮询接口
GET https://api.example-video.ai/v1/videos/tasks/{{taskId}}
Response: { "data": { "task_id": "tsk_123", "status": "succeeded", "video_url": "https://cdn.example.ai/out.mp4" } }`;

const SAMPLE_OPENAPI_IMAGE = `{
  "openapi": "3.0.1",
  "info": { "title": "Studio Image Gen API", "version": "1.0.0" },
  "servers": [{ "url": "https://api.studio-image.example.com" }],
  "paths": {
    "/v1/images/generations": {
      "post": {
        "summary": "Generate high-res storyboard image",
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["model", "prompt"],
                "properties": {
                  "model": { "type": "string", "enum": ["flux-pro-1.1", "studio-sdxl"] },
                  "prompt": { "type": "string", "description": "正向画面描述词" },
                  "size": { "type": "string", "default": "1024x1024" },
                  "n": { "type": "integer", "default": 1 }
                }
              }
            }
          }
        }
      }
    }
  }
}`;

function isLocalHint(providerId: string, baseUrl: string): boolean {
  const pv = providerId.toLowerCase();
  const bu = baseUrl.toLowerCase();
  return (
    /ollama|lmstudio|comfy|local/.test(pv) ||
    /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(bu)
  );
}

function parserModeLabel(mode: string): { label: string; tone: "success" | "info" | "warning" } {
  if (mode === "user_ai") return { label: "自有 AI 深度解析", tone: "success" };
  if (mode === "deterministic_fallback") return { label: "确定性引擎（AI 降级）", tone: "warning" };
  return { label: "内置确定性解析引擎", tone: "info" };
}

interface ChannelDocDeployPanelProps {
  yingceMeta: YingceMeta;
  onReloadMeta: () => Promise<void>;
  onMergeDiscoveredModels?: (models: string[]) => void;
}

export function ChannelDocDeployPanel({
  yingceMeta,
  onReloadMeta,
  onMergeDiscoveredModels,
}: ChannelDocDeployPanelProps) {
  const health = useSession((st) => st.health);
  const membership = useSession((st) => st.membership);
  const connUser = useConn((st) => st.user);
  const canManageSystem = Boolean(
    connUser && connUser.role === "admin" && (health?.mode === "server" || connUser.id !== "local-admin")
  );

  // ---- 文档解析 & 热部署表单 ----
  const [docUrl, setDocUrl] = useState("");
  const [docText, setDocText] = useState("");
  const [pluginName, setPluginName] = useState("");
  const [pluginId, setPluginId] = useState("");
  const [capability, setCapability] = useState<"auto" | "text" | "image" | "video" | "audio">("auto");
  const [aiEngineChoice, setAiEngineChoice] = useState<string>(""); // "" | "__custom__" | <channelId>
  const [aiBaseUrl, setAiBaseUrl] = useState("");
  const [aiApiKey, setAiApiKey] = useState("");
  const [aiModel, setAiModel] = useState("");

  // 可选同步创建官方渠道并探活（仅平台管理员可用）
  const [deployApiKey, setDeployApiKey] = useState("");
  const [deploySecretKey, setDeploySecretKey] = useState("");
  const [deployTestModel, setDeployTestModel] = useState("");
  const [deployChannelName, setDeployChannelName] = useState("");
  const [deployChannelScope] = useState<"system">("system");
  const [deployAllowLocal, setDeployAllowLocal] = useState(false);

  const [deployBusy, setDeployBusy] = useState<"" | "dry" | "deploy">("");
  const [deployResult, setDeployResult] = useState<DeployFromDocResponse | null>(null);
  const [showManifestJson, setShowManifestJson] = useState(false);

  // ---- 渠道列表 & 手动新增 / 测活 ----
  const [channels, setChannels] = useState<ChannelView[]>(() => (yingceMeta.channels || []) as ChannelView[]);
  const [loadingChannels, setLoadingChannels] = useState(false);
  const [showAddChannel, setShowAddChannel] = useState(false);

  const [chScope] = useState<"system">("system");
  const [chProviderId, setChProviderId] = useState("");
  const [chName, setChName] = useState("");
  const [chBaseUrl, setChBaseUrl] = useState("");
  const [chApiKey, setChApiKey] = useState("");
  const [chSecretKey, setChSecretKey] = useState("");
  const [chDefaultModel, setChDefaultModel] = useState("");
  const [chAllowLocal, setChAllowLocal] = useState(false);

  const [probingDraft, setProbingDraft] = useState(false);
  const [savingChannel, setSavingChannel] = useState(false);
  const [busyChannelId, setBusyChannelId] = useState("");
  const [probeResult, setProbeResult] = useState<ProbeChannelResult | null>(null);

  const refreshChannels = useCallback(async (silent = false) => {
    if (!silent) setLoadingChannels(true);
    try {
      const res = await api.get<{ channels?: ChannelView[] }>("/api/v1/yingce/channels");
      setChannels(res?.channels || []);
    } catch (e) {
      if (!silent) toast.error(`获取渠道列表失败：${errMsg(e)}`);
    } finally {
      if (!silent) setLoadingChannels(false);
    }
  }, []);

  useEffect(() => {
    setChannels((yingceMeta.channels || []) as ChannelView[]);
  }, [yingceMeta.channels]);

  useEffect(() => {
    void refreshChannels(true);
  }, [refreshChannels]);

  useEffect(() => {
    if (!chProviderId && yingceMeta.providers.length > 0) {
      const firstId = yingceMeta.providers[0]?.provider?.id || "";
      setChProviderId(firstId);
      if (isLocalHint(firstId, chBaseUrl)) setChAllowLocal(true);
    }
  }, [yingceMeta.providers, chProviderId, chBaseUrl]);

  const upstreamAiChannels = useMemo(
    () => channels.filter((c) => c.enabled && c.executionMode !== "local_synth" && !String(c.baseUrl || "").startsWith("local://")),
    [channels]
  );

  const aiEngineOptions = useMemo(() => {
    const base = [
      { value: "", label: "内置确定性解析引擎（免密钥 · 秒级解析 OpenAPI / cURL / Markdown）" },
      ...(canManageSystem
        ? [
            ...upstreamAiChannels.map((c) => ({
              value: c.id,
              label: `使用官方 AI 渠道：${c.name} (${c.providerId}${c.defaultModel ? ` · ${c.defaultModel}` : ""})`,
            })),
            { value: "__custom__", label: "管理员临时指定 AI 接口（OpenAI / Claude / Gemini 兼容）" },
          ]
        : []),
    ];
    return base;
  }, [upstreamAiChannels, canManageSystem]);

  const providerOptions = useMemo(
    () =>
      (yingceMeta.providers || []).map((d) => ({
        value: d.provider?.id || "",
        label: `${d.provider?.label || d.provider?.id} (${d.pluginId} · ${(d.provider?.capabilities || []).join("/")})`,
      })),
    [yingceMeta.providers]
  );

  const normalizeProbe = useCallback(
    (raw: any): ProbeChannelResult => {
      const res = (raw && (raw.result || raw.probe)) || raw || {};
      const discovered = Array.isArray(res.discoveredModels) ? res.discoveredModels.filter(Boolean) : [];
      if (discovered.length > 0) onMergeDiscoveredModels?.(discovered);
      return {
        connected: Boolean(res.connected),
        latencyMs: res.latencyMs ?? res.diagnostic?.latencyMs,
        httpStatus: res.httpStatus ?? res.diagnostic?.httpStatus,
        probeMethod: res.probeMethod,
        resolvedUrl: res.resolvedUrl ?? res.diagnostic?.resolvedUrl,
        discoveredModels: discovered,
        diagnostic: res.diagnostic || null,
      };
    },
    [onMergeDiscoveredModels]
  );

  const runDeployFromDoc = async (dryRun: boolean) => {
    if (!docText.trim() && !docUrl.trim()) {
      toast.warning("请先粘贴接口文档内容，或输入远程接口文档 URL");
      return;
    }
    if (aiEngineChoice === "__custom__" && !aiBaseUrl.trim()) {
      toast.warning("已选择临时 AI 解析接口，请填写 AI BaseURL");
      return;
    }

    setDeployBusy(dryRun ? "dry" : "deploy");
    try {
      const payload: Record<string, any> = {
        docText: docText.trim(),
        docUrl: docUrl.trim(),
        pluginName: pluginName.trim(),
        pluginId: pluginId.trim(),
        capability,
        dryRun,
        allowLocalEndpoint: deployAllowLocal,
      };
      if (aiEngineChoice && aiEngineChoice !== "__custom__") {
        payload.useAiChannelId = aiEngineChoice;
        if (aiModel.trim()) payload.aiModel = aiModel.trim();
      } else if (aiEngineChoice === "__custom__") {
        payload.aiBaseUrl = aiBaseUrl.trim();
        payload.aiApiKey = aiApiKey.trim();
        payload.aiModel = aiModel.trim();
      }
      if (canManageSystem) {
        if (deployApiKey.trim()) payload.apiKey = deployApiKey.trim();
        if (deploySecretKey.trim()) payload.secretKey = deploySecretKey.trim();
        if (deployTestModel.trim()) payload.testModel = deployTestModel.trim();
        if (deployChannelName.trim()) payload.channelName = deployChannelName.trim();
        payload.channelScope = deployChannelScope;
      }

      const res = await api.post<DeployFromDocResponse>("/api/v1/yingce/plugins/deploy-from-doc", payload);
      setDeployResult(res);

      if (res.probeResult) {
        setProbeResult(normalizeProbe(res.probeResult));
      }

      if (dryRun) {
        toast.success(`文档解析完成：识别到插件 ${res.pluginId}（${res.extractedSpec?.parameters?.length || 0} 个参数）`);
      } else {
        toast.success(
          res.savedChannelId
            ? `官方插件 ${res.pluginId} 已热部署生效，并自动创建加密官方渠道！`
            : `官方插件 ${res.pluginId} 已热部署生效，无需重启即可在画布选用！`
        );
        await Promise.all([refreshChannels(true), onReloadMeta()]);
      }
    } catch (e) {
      toast.error(`接口文档${dryRun ? "解析预览" : "热部署"}失败：${errMsg(e)}`);
    } finally {
      setDeployBusy("");
    }
  };

  const handleProbeSaved = async (channelId: string) => {
    setBusyChannelId(channelId);
    try {
      const res = await api.post("/api/v1/yingce/channels/probe", { channelId });
      const parsed = normalizeProbe(res);
      setProbeResult(parsed);
      if (parsed.connected) {
        toast.success(`渠道探活通过（${parsed.latencyMs ?? 0}ms）`);
      } else {
        toast.warning(parsed.diagnostic?.actionableHint || "渠道连通性探测未通过");
      }
    } catch (e) {
      const diag = extractDiagnostic(e) || (e instanceof ApiError ? e.diagnostic : null);
      setProbeResult({
        connected: false,
        latencyMs: Number(diag?.latencyMs || 0),
        httpStatus: Number(diag?.httpStatus || (e instanceof ApiError ? e.status : 0)),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      toast.error(`渠道测活失败：${errMsg(e)}`);
    } finally {
      setBusyChannelId("");
    }
  };

  const handleProbeDraft = async () => {
    setProbingDraft(true);
    try {
      const credentials: Record<string, string> = {};
      if (chApiKey.trim()) credentials.apiKey = chApiKey.trim();
      if (chSecretKey.trim()) credentials.secretKey = chSecretKey.trim();
      const res = await api.post("/api/v1/yingce/channels/probe", {
        providerId: chProviderId,
        baseUrl: chBaseUrl.trim(),
        apiKey: chApiKey.trim(),
        secretKey: chSecretKey.trim(),
        credentials,
        model: chDefaultModel.trim(),
        allowLocalEndpoint: chAllowLocal,
      });
      const parsed = normalizeProbe(res);
      setProbeResult(parsed);
      if (parsed.connected) toast.success(`测试连接通过（${parsed.latencyMs ?? 0}ms）`);
      else toast.warning(parsed.diagnostic?.actionableHint || "测试连接未通过");
    } catch (e) {
      const diag = extractDiagnostic(e) || (e instanceof ApiError ? e.diagnostic : null);
      setProbeResult({
        connected: false,
        latencyMs: Number(diag?.latencyMs || 0),
        httpStatus: Number(diag?.httpStatus || (e instanceof ApiError ? e.status : 0)),
        diagnostic: diag || { actionableHint: errMsg(e) },
      });
      toast.error(`测试连接失败：${errMsg(e)}`);
    } finally {
      setProbingDraft(false);
    }
  };

  const handleSaveChannel = async () => {
    if (!chProviderId) {
      toast.warning("请选择协议插件 Provider");
      return;
    }
    setSavingChannel(true);
    try {
      const credentials: Record<string, string> = {};
      if (chApiKey.trim()) credentials.apiKey = chApiKey.trim();
      if (chSecretKey.trim()) credentials.secretKey = chSecretKey.trim();
      await api.post("/api/v1/yingce/channels", {
        scope: chScope,
        providerId: chProviderId,
        name: chName.trim(),
        baseUrl: chBaseUrl.trim(),
        defaultModel: chDefaultModel.trim(),
        allowLocalEndpoint: chAllowLocal,
        executionMode: "upstream",
        enabled: true,
        credentials,
      });
      toast.success("已通过 AES-256-GCM 加密保存官方模型渠道");
      setChName("");
      setChApiKey("");
      setChSecretKey("");
      setShowAddChannel(false);
      await Promise.all([refreshChannels(true), onReloadMeta()]);
    } catch (e) {
      toast.error(`保存渠道失败：${errMsg(e)}`);
    } finally {
      setSavingChannel(false);
    }
  };

  const handleDeleteChannel = async (ch: ChannelView) => {
    const ok = await confirm({
      title: `删除官方模型算力渠道「${ch.name}」？`,
      message: "删除后将清除加密存储的密钥，并立即从官方渠道列表中移除。",
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    setBusyChannelId(ch.id);
    try {
      await api.post("/api/v1/yingce/channels/delete", { channelId: ch.id });
      toast.success("已删除官方算力渠道");
      await Promise.all([refreshChannels(true), onReloadMeta()]);
    } catch (e) {
      toast.error(`删除失败：${errMsg(e)}`);
    } finally {
      setBusyChannelId("");
    }
  };

  const channelCols: Column<ChannelView>[] = [
    {
      key: "name",
      title: "官方渠道名称",
      render: (c) => (
        <div className="hh-col hh-gap-1">
          <strong>{c.name}</strong>
          <span className="hh-xs hh-subtle">
            <code>{c.providerId}</code>
            {c.defaultModel ? ` · ${c.defaultModel}` : ""}
          </span>
        </div>
      ),
    },
    {
      key: "scope",
      title: "网关属性",
      width: 118,
      render: () => <Badge tone="accent">花花官方专线</Badge>,
    },
    {
      key: "baseUrl",
      title: "网关路由 / 鉴权",
      render: (c) => (
        <div className="hh-col hh-gap-1">
          <code className="hh-xs hh-muted hh-ellipsis" style={{ maxWidth: 210 }}>
            {c.baseUrl || "official://huahua-gateway"}
          </code>
          <span className="hh-xs hh-subtle">
            密钥：<code>{(c.maskedSecrets && c.maskedSecrets.apiKey) || "官方服务端托管"}</code>
          </span>
        </div>
      ),
    },
    ...(canManageSystem
      ? [
          {
            key: "actions",
            title: "测活 / 管理",
            width: 148,
            render: (c: ChannelView) => (
              <div className="hh-row hh-gap-1">
                <Button
                  size="sm"
                  variant="soft"
                  icon={<Radar size={13} />}
                  loading={busyChannelId === c.id}
                  onClick={() => handleProbeSaved(c.id)}
                >
                  测活
                </Button>
                {c.id === "sys-yingce-studio" ? (
                  <Badge tone="neutral">内置</Badge>
                ) : (
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    icon={<Trash2 size={13} />}
                    disabled={busyChannelId === c.id}
                    onClick={() => handleDeleteChannel(c)}
                  >
                    删
                  </Button>
                )}
              </div>
            ),
          },
        ]
      : []),
  ];

  const paramCols: Column<ExtractedAPIParameter>[] = [
    { key: "name", title: "参数名", render: (p) => <code>{p.name}</code> },
    { key: "type", title: "类型", width: 88, render: (p) => <Badge tone="neutral">{p.type || "string"}</Badge> },
    {
      key: "required",
      title: "必填",
      width: 64,
      render: (p) => <Badge tone={p.required ? "warning" : "neutral"}>{p.required ? "必填" : "选填"}</Badge>,
    },
    { key: "mappedFrom", title: "映射字段", render: (p) => <code className="hh-xs">{p.mappedFrom || "—"}</code> },
    { key: "description", title: "说明", render: (p) => <span className="hh-xs hh-muted">{p.description || "—"}</span> },
  ];

  const discoveredModels = Array.isArray(probeResult?.discoveredModels)
    ? probeResult.discoveredModels.filter(Boolean)
    : [];

  return (
    <div className={s.deployScroll}>
      {!canManageSystem && (
        <div style={{ marginBottom: 14 }}>
          <Alert tone="accent" icon={<Lock size={16} />} title="花花官方统一算力网关已接管（严禁私接个人或第三方 API Key）">
            工具箱与花花画布的全部模型调用均强制通过花花官方加密算力通道执行，按当前活跃小组资金池（
            {membership?.activeTeam ? `【${membership.activeTeam.name}】` : "未绑定小组"}
            ）或个人账本自动实时结算。普通成员与小组负责人仅可使用下方协议结构预览功能，官方渠道由平台管理员统一维护。
          </Alert>
        </div>
      )}

      <div className={s.deployGrid}>
        {/* 左栏：AI 读接口文档一键部署 / 协议结构预览 */}
        <div className="hh-col hh-gap-4" style={{ minWidth: 0 }}>
          <Panel
            title={canManageSystem ? "AI 读接口文档一键热部署（官方渠道管理）" : "yingce.plugin/v2 协议文档离线解析预览"}
            subtitle={
              canManageSystem
                ? "粘贴 OpenAPI / Swagger / cURL / Markdown 文档或填链接，自动编译 yingce.plugin/v2 官方插件免重启上线"
                : "预览接口参数映射结构（Dry Run）；正式接入与密钥配置仅限花花官方后台管理员操作"
            }
            icon={<Rocket size={16} />}
            actions={
              <div className="hh-row-wrap hh-gap-1">
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setDocText(SAMPLE_CURL_VIDEO);
                    setPluginName("Seedance 异步视频接口");
                    setCapability("video");
                    toast.info("已填入 cURL 异步视频接口文档示例");
                  }}
                >
                  cURL 视频示例
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setDocText(SAMPLE_OPENAPI_IMAGE);
                    setPluginName("Studio 图像生成 API");
                    setCapability("image");
                    toast.info("已填入 OpenAPI 3.0 图像接口示例");
                  }}
                >
                  OpenAPI 图像示例
                </Button>
              </div>
            }
          >
            <div className="hh-col hh-gap-3">
              <Field
                label="远程接口文档 URL（可选）"
                hint="支持公网 OpenAPI JSON/YAML 或 Markdown 文档地址（内置防 SSRF 安全保护）"
              >
                <Input
                  icon={<Globe size={14} />}
                  value={docUrl}
                  onChange={(e) => setDocUrl(e.target.value)}
                  placeholder="https://docs.example.com/openapi.json"
                />
              </Field>

              <Field label="接口文档正文（OpenAPI / Swagger / cURL / Markdown / HTTP 示例）" required={!docUrl.trim()}>
                <Textarea
                  mono
                  rows={8}
                  value={docText}
                  onChange={(e) => setDocText(e.target.value)}
                  placeholder="在此粘贴 API 接口文档、cURL 命令、请求与响应 JSON 示例…"
                />
              </Field>

              <FormGrid cols={3}>
                <Field label="插件名称（选填）" hint="留空由解析引擎自动提取">
                  <Input
                    value={pluginName}
                    onChange={(e) => setPluginName(e.target.value)}
                    placeholder="例如：可灵视频专线"
                  />
                </Field>
                <Field label="自定义插件 ID（选填）" hint="仅字母数字横线，留空自动生成">
                  <Input
                    mono
                    value={pluginId}
                    onChange={(e) => setPluginId(e.target.value)}
                    placeholder="自动生成"
                  />
                </Field>
                <Field label="目标能力类型">
                  <Select
                    value={capability}
                    onChange={(e) => setCapability(e.target.value as any)}
                    options={[
                      { value: "auto", label: "自动识别 (auto)" },
                      { value: "video", label: "视频生成 (video)" },
                      { value: "image", label: "图片生成 (image)" },
                      { value: "text", label: "文本对话 (text)" },
                      { value: "audio", label: "语音音频 (audio)" },
                    ]}
                  />
                </Field>
              </FormGrid>

              {canManageSystem && (
                <>
                  <Card variant="inset" padding="default">
                    <div className="hh-col hh-gap-3">
                      <div className="hh-row hh-gap-2">
                        <Bot size={15} style={{ color: "var(--accent-text)" }} />
                        <strong className="hh-small">解析引擎选择（管理员）</strong>
                        <Badge tone="info">支持官方 AI 失败自动降级确定性解析</Badge>
                      </div>
                      <Field label="使用哪个官方 AI 渠道阅读接口文档">
                        <Select
                          value={aiEngineChoice}
                          onChange={(e) => setAiEngineChoice(e.target.value)}
                          options={aiEngineOptions}
                        />
                      </Field>
                      {aiEngineChoice === "__custom__" && (
                        <FormGrid cols={3}>
                          <Field label="AI BaseURL" required>
                            <Input
                              value={aiBaseUrl}
                              onChange={(e) => setAiBaseUrl(e.target.value)}
                              placeholder="https://api.openai.com"
                            />
                          </Field>
                          <Field label="AI API Key">
                            <PasswordInput
                              mono
                              value={aiApiKey}
                              onChange={(e) => setAiApiKey(e.target.value)}
                              placeholder="sk-..."
                            />
                          </Field>
                          <Field label="AI 模型 ID">
                            <Input
                              value={aiModel}
                              onChange={(e) => setAiModel(e.target.value)}
                              placeholder="gpt-4o-mini / deepseek-chat"
                            />
                          </Field>
                        </FormGrid>
                      )}
                      {aiEngineChoice && aiEngineChoice !== "__custom__" && (
                        <Field label="覆盖 AI 模型 ID（可选）" hint="留空使用该渠道的默认模型">
                          <Input
                            value={aiModel}
                            onChange={(e) => setAiModel(e.target.value)}
                            placeholder="留空默认"
                          />
                        </Field>
                      )}
                    </div>
                  </Card>

                  <Card variant="flat" padding="default">
                    <div className="hh-col hh-gap-3">
                      <div className="hh-between hh-row-wrap">
                        <span className="hh-row hh-gap-2">
                          <Lock size={14} style={{ color: "var(--accent-text)" }} />
                          <strong className="hh-small">部署后自动建官方系统级渠道并探活（管理员可选）</strong>
                        </span>
                        <Badge tone="accent">统一保存为系统级官方渠道</Badge>
                      </div>
                      <FormGrid cols={2}>
                        <Field label="官方上游 API Key">
                          <PasswordInput
                            mono
                            value={deployApiKey}
                            onChange={(e) => setDeployApiKey(e.target.value)}
                            placeholder="可选：sk-..."
                          />
                        </Field>
                        <Field label="Secret Key（双密钥接口选填）">
                          <PasswordInput
                            mono
                            value={deploySecretKey}
                            onChange={(e) => setDeploySecretKey(e.target.value)}
                            placeholder="可选"
                          />
                        </Field>
                        <Field label="官方渠道显示名（选填）">
                          <Input
                            value={deployChannelName}
                            onChange={(e) => setDeployChannelName(e.target.value)}
                            placeholder="留空自动命名为 插件名 (官方专线)"
                          />
                        </Field>
                        <Field label="测试模型 ID（选填）">
                          <Input
                            value={deployTestModel}
                            onChange={(e) => setDeployTestModel(e.target.value)}
                            placeholder="留空使用文档中提取的首个模型"
                          />
                        </Field>
                      </FormGrid>
                      <Switch
                        checked={deployAllowLocal}
                        onChange={setDeployAllowLocal}
                        label="允许官方私有内网算力节点端点"
                      />
                    </div>
                  </Card>
                </>
              )}

              <div className="hh-row-wrap" style={{ justifyContent: "flex-end" }}>
                <Button
                  icon={<FileCode2 size={14} />}
                  loading={deployBusy === "dry"}
                  disabled={Boolean(deployBusy)}
                  onClick={() => runDeployFromDoc(true)}
                >
                  仅解析结构预览 (Dry Run)
                </Button>
                {canManageSystem && (
                  <Button
                    variant="primary"
                    icon={<Rocket size={14} />}
                    loading={deployBusy === "deploy"}
                    disabled={Boolean(deployBusy)}
                    onClick={() => runDeployFromDoc(false)}
                  >
                    管理员一键热部署官方插件
                  </Button>
                )}
              </div>
            </div>
          </Panel>

          {/* 解析 / 热部署结果卡 */}
          {deployResult && (
            <Panel
              title={`解析与热部署结果 · ${deployResult.pluginId}`}
              icon={<Sparkles size={15} />}
              actions={
                <div className="hh-row hh-gap-1">
                  {deployResult.manifestJson && (
                    <>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Code2 size={13} />}
                        onClick={() => setShowManifestJson((v) => !v)}
                      >
                        {showManifestJson ? "收起清单" : "查看 Manifest"}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Copy size={13} />}
                        onClick={async () => {
                          await copyText(deployResult.manifestJson || "");
                          toast.success("已复制 yingce.plugin/v2 插件清单 JSON");
                        }}
                      >
                        复制清单
                      </Button>
                    </>
                  )}
                </div>
              }
            >
              <div className="hh-col hh-gap-3">
                <div className="hh-row-wrap hh-gap-2">
                  <Badge tone={deployResult.deployed ? "success" : "info"} dot>
                    {deployResult.deployed ? "已热部署并立即生效" : "Dry-Run 预览结果（未落盘）"}
                  </Badge>
                  <Badge tone={parserModeLabel(deployResult.parserMode).tone}>
                    {parserModeLabel(deployResult.parserMode).label}
                  </Badge>
                  {deployResult.extractedSpec?.capability && (
                    <Badge tone="accent">能力：{deployResult.extractedSpec.capability}</Badge>
                  )}
                  {deployResult.savedChannelId && (
                    <Badge tone="success">已建渠道：{deployResult.savedChannelId}</Badge>
                  )}
                </div>

                {deployResult.warnings && deployResult.warnings.length > 0 && (
                  <Alert tone="warning" title="解析与部署提示" icon={<AlertTriangle size={16} />}>
                    <ul style={{ margin: "4px 0 0 16px", padding: 0 }}>
                      {deployResult.warnings.map((w, idx) => (
                        <li key={idx}>{w}</li>
                      ))}
                    </ul>
                  </Alert>
                )}

                <div className={s.specSummaryGrid}>
                  <div>
                    <span className="hh-xs hh-subtle">BaseURL</span>
                    <div>
                      <code className="hh-xs">{deployResult.extractedSpec?.baseUrl || "未提取"}</code>
                    </div>
                  </div>
                  <div>
                    <span className="hh-xs hh-subtle">创建端点</span>
                    <div>
                      <code className="hh-xs">
                        {deployResult.extractedSpec?.createMethod || "POST"}{" "}
                        {deployResult.extractedSpec?.createPath || "/"}
                      </code>
                    </div>
                  </div>
                  <div>
                    <span className="hh-xs hh-subtle">异步轮询端点</span>
                    <div>
                      <code className="hh-xs">
                        {deployResult.extractedSpec?.pollPath
                          ? `${deployResult.extractedSpec.pollMethod || "GET"} ${deployResult.extractedSpec.pollPath}`
                          : "同步直返"}
                      </code>
                    </div>
                  </div>
                  <div>
                    <span className="hh-xs hh-subtle">鉴权方式</span>
                    <div>
                      <code className="hh-xs">{deployResult.extractedSpec?.authType || "bearer"}</code>
                    </div>
                  </div>
                </div>

                {(deployResult.extractedSpec?.models || []).length > 0 && (
                  <div>
                    <div className="hh-xs hh-subtle" style={{ marginBottom: 6 }}>
                      文档中提取的模型 ID：
                    </div>
                    <div className="hh-row-wrap hh-gap-1">
                      {(deployResult.extractedSpec.models || []).map((m) => (
                        <Tag
                          key={m}
                          onClick={() => {
                            setDeployTestModel(m);
                            toast.info(`已填入测试模型：${m}`);
                          }}
                        >
                          {m}
                        </Tag>
                      ))}
                    </div>
                  </div>
                )}

                <Table<ExtractedAPIParameter>
                  compact
                  data={deployResult.extractedSpec?.parameters || []}
                  rowKey={(p, idx) => `${p.name}_${idx}`}
                  empty="未提取到显式入参"
                  columns={paramCols}
                  maxHeight={220}
                />

                {showManifestJson && deployResult.manifestJson && (
                  <pre className={s.manifestPre}>{deployResult.manifestJson}</pre>
                )}
              </div>
            </Panel>
          )}
        </div>

        {/* 右栏：官方渠道列表与管理员测活 */}
        <div className="hh-col hh-gap-4" style={{ minWidth: 0 }}>
          <Panel
            title={`花花官方统一算力渠道 (${channels.length})`}
            subtitle={`当前已注册 ${yingceMeta.stats?.totalPlugins || yingceMeta.plugins.length || 0} 套协议插件`}
            icon={<Plug size={16} />}
            actions={
              <div className="hh-row hh-gap-1">
                {canManageSystem && (
                  <Button
                    size="sm"
                    variant={showAddChannel ? "soft" : "primary"}
                    icon={<Plus size={14} />}
                    onClick={() => setShowAddChannel((v) => !v)}
                  >
                    {showAddChannel ? "收起新增" : "管理员新增官方渠道"}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<RefreshCw size={14} />}
                  loading={loadingChannels}
                  onClick={() => {
                    void refreshChannels(false);
                    void onReloadMeta();
                  }}
                >
                  刷新
                </Button>
              </div>
            }
            flush={!(canManageSystem && showAddChannel)}
          >
            {canManageSystem && showAddChannel && (
              <div className="hh-col hh-gap-3" style={{ marginBottom: 16 }}>
                <FormGrid cols={2}>
                  <Field label="渠道归属">
                    <Input readOnly value="系统级官方统一渠道 (Scope: system)" />
                  </Field>
                  <Field label="关联协议插件 Provider" required>
                    <Select
                      value={chProviderId}
                      onChange={(e) => {
                        setChProviderId(e.target.value);
                        if (isLocalHint(e.target.value, chBaseUrl)) setChAllowLocal(true);
                      }}
                      options={providerOptions}
                      placeholder="选择协议插件"
                    />
                  </Field>
                  <Field label="官方渠道名称">
                    <Input value={chName} onChange={(e) => setChName(e.target.value)} placeholder="例如：花花官方 DeepSeek 专线" />
                  </Field>
                  <Field label="官方上游 Base URL">
                    <Input
                      value={chBaseUrl}
                      onChange={(e) => setChBaseUrl(e.target.value)}
                      onBlur={() => {
                        if (isLocalHint(chProviderId, chBaseUrl)) setChAllowLocal(true);
                      }}
                      placeholder="https://api.openai.com"
                    />
                  </Field>
                  <Field label="官方主控 API Key">
                    <PasswordInput mono value={chApiKey} onChange={(e) => setChApiKey(e.target.value)} placeholder="sk-..." />
                  </Field>
                  <Field label="Secret Key（选填）">
                    <PasswordInput mono value={chSecretKey} onChange={(e) => setChSecretKey(e.target.value)} placeholder="可选" />
                  </Field>
                  <Field label="默认模型 ID（选填）">
                    <Input value={chDefaultModel} onChange={(e) => setChDefaultModel(e.target.value)} placeholder="gpt-4o-mini / deepseek-chat" />
                  </Field>
                  <div className="hh-row" style={{ alignItems: "flex-end", paddingBottom: 6 }}>
                    <Switch checked={chAllowLocal} onChange={setChAllowLocal} label="允许官方私有内网算力节点" />
                  </div>
                </FormGrid>
                <div className="hh-row-wrap" style={{ justifyContent: "flex-end" }}>
                  <Button size="sm" icon={<PlugZap size={14} />} loading={probingDraft} onClick={handleProbeDraft}>
                    测活并拉取模型
                  </Button>
                  <Button size="sm" variant="primary" icon={<Lock size={14} />} loading={savingChannel} onClick={handleSaveChannel}>
                    加密保存官方渠道
                  </Button>
                </div>
              </div>
            )}

            {channels.length === 0 ? (
              <div style={{ padding: 18 }}>
                <EmptyState
                  compact
                  title="正在连接官方算力网关"
                  description="所有 AI 模型统一通过花花官方网关加密路由与结算"
                />
              </div>
            ) : (
              <Table<ChannelView>
                flush={!(canManageSystem && showAddChannel)}
                compact
                data={channels}
                rowKey={(c) => c.id}
                columns={channelCols}
                maxHeight={380}
              />
            )}
          </Panel>

          {/* 实时测活诊断卡 */}
          {probeResult && (
            <Panel
              title="最新渠道测活诊断报告"
              icon={probeResult.connected ? <CheckCircle2 size={15} /> : <XCircle size={15} />}
            >
              <div
                className={clsx(
                  s.probeCard,
                  probeResult.connected ? s.probeCardOk : s.probeCardErr
                )}
              >
                <div className="hh-row-wrap hh-gap-2">
                  <Badge tone={probeResult.connected ? "success" : "danger"} dot>
                    {probeResult.connected ? "连通成功" : "连通失败"}
                  </Badge>
                  {probeResult.latencyMs != null && <Badge tone="neutral">延迟 {probeResult.latencyMs} ms</Badge>}
                  {probeResult.httpStatus ? <Badge tone="neutral">HTTP {probeResult.httpStatus}</Badge> : null}
                  {probeResult.probeMethod && <Badge tone="info">{probeResult.probeMethod}</Badge>}
                </div>

                {probeResult.resolvedUrl && (
                  <div className="hh-xs hh-subtle" style={{ wordBreak: "break-all" }}>
                    探测地址：<code>{probeResult.resolvedUrl}</code>
                  </div>
                )}

                <div className="hh-small">
                  <strong>诊断建议：</strong>
                  {probeResult.diagnostic?.actionableHint ||
                    (probeResult.connected
                      ? "上游 API 认证与模型服务正常可用"
                      : probeResult.diagnostic?.upstreamMessage || "连通探测未通过，请核对 BaseURL 与密钥")}
                </div>

                {!probeResult.connected &&
                  probeResult.diagnostic?.upstreamMessage &&
                  probeResult.diagnostic.upstreamMessage !== probeResult.diagnostic.actionableHint && (
                    <div className="hh-xs hh-muted" style={{ wordBreak: "break-all" }}>
                      上游返回：<code>{probeResult.diagnostic.upstreamMessage}</code>
                    </div>
                  )}

                {discoveredModels.length > 0 && (
                  <div>
                    <div className="hh-xs hh-subtle" style={{ marginBottom: 6 }}>
                      已实时发现 {discoveredModels.length} 个可用模型（点击填入模型框）：
                    </div>
                    <div className="hh-row-wrap hh-gap-1" style={{ maxHeight: 130, overflowY: "auto" }}>
                      {discoveredModels.slice(0, 60).map((m) => (
                        <Tag
                          key={m}
                          active={chDefaultModel === m || deployTestModel === m}
                          onClick={() => {
                            setChDefaultModel(m);
                            setDeployTestModel(m);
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
            </Panel>
          )}
        </div>
      </div>
    </div>
  );
}
