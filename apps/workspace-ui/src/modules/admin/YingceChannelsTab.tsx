import { useCallback, useEffect, useMemo, useState } from "react";
import { Blocks, Lock, Plug, PlugZap, RefreshCw, Trash2 } from "lucide-react";
import { ApiError, api, errMsg } from "@/core/api";
import { isAdmin } from "@/core/conn";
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
  confirm,
  toast,
  type Column,
} from "@/ui";
import type {
  YingceChannelItem,
  YingcePluginItem,
  YingceProbeResult,
  YingceProviderDescriptor,
} from "./types";
import { YingceDocDeployPanel } from "@/modules/canvas/YingceDocDeployPanel";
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

const CAP_OPTIONS = [
  { value: "", label: "全部协议" },
  { value: "video", label: "视频" },
  { value: "image", label: "图片" },
  { value: "text", label: "文本" },
  { value: "audio", label: "音频" },
];

function shouldAutoAllowLocal(providerId: string, baseUrl: string): boolean {
  const pv = providerId.toLowerCase();
  const bu = baseUrl.toLowerCase();
  return (
    /ollama|lmstudio|comfy|local/.test(pv) ||
    /^https?:\/\/(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0|192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(bu)
  );
}

export function YingceChannelsTab() {
  const admin = isAdmin();

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);
  const [plugins, setPlugins] = useState<YingcePluginItem[]>([]);
  const [providers, setProviders] = useState<YingceProviderDescriptor[]>([]);
  const [channels, setChannels] = useState<YingceChannelItem[]>([]);
  const [stats, setStats] = useState<{ rawEntriesScanned?: number; totalPlugins?: number; totalProviders?: number }>({});

  const [subTab, setSubTab] = useState<"channels" | "plugins" | "deploy">("channels");
  const [capFilter, setCapFilter] = useState("");
  const [pluginSearch, setPluginSearch] = useState("");

  // 新增渠道表单
  const [scope, setScope] = useState(admin ? "system" : "user");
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
    } catch (e) {
      setError(e instanceof Error ? e : new Error(errMsg(e)));
    } finally {
      setLoading(false);
    }
  }, []);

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

  const providerOptions = useMemo(
    () =>
      providers.map((d) => ({
        value: d.provider.id,
        label: `${d.provider.label} (${d.pluginId} · ${(d.provider.capabilities || []).join("/")})`,
      })),
    [providers]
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
      <Panel title="影策模型插件与算力渠道">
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
        <Segmented
          value={subTab}
          onChange={setSubTab}
          items={[
            { value: "channels", label: "算力渠道", icon: <Plug />, count: channels.length },
            { value: "deploy", label: "读文档部署", icon: <PlugZap /> },
            { value: "plugins", label: "协议插件", icon: <Blocks />, count: stats.totalPlugins || plugins.length },
          ]}
        />
        <Button size="sm" icon={<RefreshCw />} onClick={loadData}>
          刷新渠道与插件
        </Button>
      </div>

      {subTab === "deploy" ? (
        <YingceDocDeployPanel
          yingceMeta={{
            plugins: plugins as any[],
            providers: providers as any[],
            models: [],
            stats: (stats || null) as any,
            channels: channels as any[],
            discoveredModels: [],
          }}
          onReloadMeta={loadData}
        />
      ) : subTab === "channels" ? (
        <>
          <Panel
            title="新增加密模型算力渠道"
            subtitle="支持影策 yingce.plugin/v2 协议、系统共享渠道与个人 BYOK 密钥"
            icon={<Lock />}
          >
            <FormGrid cols={2}>
              <Field label="渠道归属范围">
                <Select
                  value={scope}
                  onChange={(e) => setScope(e.target.value)}
                  options={[
                    { value: "user", label: "个人自备渠道 (BYOK · 平台扣 0 积分)" },
                    ...(admin ? [{ value: "system", label: "系统级共享渠道 (按会员折扣扣积分)" }] : []),
                  ]}
                />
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
                {!probeResult.connected &&
                  probeResult.diagnostic?.upstreamMessage &&
                  probeResult.diagnostic.upstreamMessage !== probeResult.diagnostic.actionableHint && (
                    <div className="hh-xs hh-muted" style={{ marginTop: 4, wordBreak: "break-all" }}>
                      上游返回：<code>{probeResult.diagnostic.upstreamMessage}</code>
                    </div>
                  )}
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

          <Panel title={`已配置算力渠道（${channels.length}）`} flush>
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
      ) : (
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
      )}
    </div>
  );
}
