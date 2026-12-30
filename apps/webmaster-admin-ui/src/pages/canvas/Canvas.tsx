/* HC-07 · 花花画布：画布的模型、渠道与同步，统一在站长后台管理（PLAN §0.5）。
 *
 * 模型：GET  /api/v1/portal/admin/yingce/canvas-models
 *       POST .../canvas-models/listing {modelKey, listed}   上架 / 下架
 *       POST .../canvas-models/default {capability, modelKey}  默认模型（modelKey 为空 = 恢复自动）
 *       POST .../canvas-models/image-input {modelKey, supported}  文本模型能否看图（supported 为 null = 恢复自动识别）
 *       POST .../canvas-models/price   {modelKey, basePoints}  积分单价
 * 渠道：GET .../channels；POST .../channels/toggle {channelId, enabled}、/channels/probe {channelId}、/channels/delete {channelId}
 * 同步：GET .../canvas-sync/status；POST .../canvas-sync（立即同步）
 * 只对站长开放：后端按平台管理员再校验一次。
 */
import "./canvas.css";
import { useCallback, useEffect, useMemo, useState } from "react";
import { Activity, Copy, Cpu, Pencil, Plus, PlugZap, RefreshCw, Star, Trash2, Waypoints } from "lucide-react";
import { Button, Card, Chip, Dialog, EmptyState, Input, Seg, Switch, Table, useToast, type Column } from "@hh/ui";
import { request, buildUrl } from "@/api/client";
import { useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";

const BASE = "/api/v1/portal/admin/yingce";

type Cap = "image" | "video" | "audio" | "text";
const CAP_LABEL: Record<Cap, string> = { image: "图片", video: "视频", audio: "音频", text: "文本" };
const CAPS: Cap[] = ["image", "video", "audio", "text"];
const SOURCE_LABEL: Record<string, string> = { channel: "渠道模型", registry: "插件推荐", pricing: "价格规则", builtin: "内置兜底" };

export interface CanvasModel {
  modelKey: string;
  displayName: string;
  capability: Cap;
  billingMode: string;
  priceUnit?: "per_call" | "per_minute";
  unitPriceMicrocredits: number;
  inputTokenPriceMicrocredits: number;
  outputTokenPriceMicrocredits: number;
  basePoints: number;
  unitLabel?: string;
  source: string;
  priceSource: string;
  listed: boolean;
  isDefault: boolean;
  defaultPinned: boolean;
  /** 文本模型是否支持图片输入；imageInputPinned = 站长设定过，否则按型号自动识别 */
  imageInput: boolean;
  imageInputPinned: boolean;
}
interface SyncStatus {
  engineRunning: boolean;
  lastResult: "" | "ok" | "partial" | "failed" | "engine_not_running";
  lastError?: string;
  lastTrigger?: string;
  lastModelCount: number;
  /** HC-17：引擎没写进去的模型数量与原因 */
  lastFailedCount?: number;
  lastFailures?: { modelKey: string; reason: string }[] | null;
  lastDefaults?: Record<string, string>;
  lastAttemptAt?: string;
  lastSuccessAt?: string;
}
interface Catalog {
  models: CanvasModel[];
  listedCount: number;
  defaultModels: Record<string, string>;
  currencyUnitName?: string;
  sync: SyncStatus;
}
interface Channel {
  id: string;
  version: number;
  canvasA6?: boolean;
  name: string;
  providerId: string;
  baseUrl?: string;
  executionMode: string;
  defaultModel?: string;
  models?: string[];
  capabilities?: string[];
  enabled: boolean;
  scope?: string;
  updatedAt?: string;
}
interface ProbeResult {
  connected: boolean;
  latencyMs: number;
  httpStatus?: number;
  probeMethod?: string;
  discoveredModels?: string[];
  diagnostic?: { stage?: string; actionableHint?: string; upstreamMessage?: string };
}

export function SharedModels() {
  const [catalog, setCatalog] = useState<Catalog | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(async () => {
    try {
      setCatalog(await request<Catalog>(BASE + "/canvas-models"));
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  return (
    <>
      <ChannelsSection onChanged={load} />
      <ModelsSection catalog={catalog} err={err} onChange={setCatalog} reload={load} />
      <SyncSection initial={catalog?.sync} />
    </>
  );
}

/* ---------------- 模型 ---------------- */
function ModelsSection({ catalog, err, onChange, reload }: { catalog: Catalog | null; err: string; onChange: (c: Catalog) => void; reload: () => void }) {
  const toast = useToast();
  const [cap, setCap] = useState<"all" | Cap>("all");
  const [busy, setBusy] = useState("");
  const [editing, setEditing] = useState<CanvasModel | null>(null);
  const unit = catalog?.currencyUnitName || "积分";

  const post = useCallback(
    async (path: string, json: unknown, key: string, ok: string) => {
      setBusy(key);
      try {
        onChange(await request<Catalog>(BASE + path, { json }));
        toast.show({ tone: "success", title: ok, description: "配置已更新，剪辑和画布共用文本模型设置" });
        return true;
      } catch (e) {
        toast.show({ tone: "danger", title: "没有保存", description: (e as Error).message });
        return false;
      } finally {
        setBusy("");
      }
    },
    [onChange, toast],
  );

  const rows = useMemo(() => (catalog?.models || []).filter((m) => cap === "all" || m.capability === cap), [catalog, cap]);
  const counts = useMemo(() => {
    const c: Record<string, number> = {};
    for (const m of catalog?.models || []) c[m.capability] = (c[m.capability] || 0) + 1;
    return c;
  }, [catalog]);

  if (err && !catalog)
    return (
      <Card padding="md" title="模型" icon={<Waypoints />}>
        <EmptyState
          size="sm"
          icon={<Waypoints />}
          tone="warning"
          title="画布模型没有读到"
          reason={err}
          actions={
            <Button variant="secondary" icon={<RefreshCw />} onClick={reload}>
              重新读取
            </Button>
          }
        />
      </Card>
    );

  const columns: Column<CanvasModel>[] = [
    {
      key: "name",
      title: "模型",
      render: (m) => (
        <div className="hc7-model">
          <span className="hc7-model__name">{m.displayName}</span>
          <span className="hc7-model__key">{m.modelKey}</span>
        </div>
      ),
    },
    { key: "cap", title: "能力", width: 72, render: (m) => <Chip size="sm">{CAP_LABEL[m.capability] || m.capability}</Chip> },
    {
      key: "price",
      title: "积分单价",
      width: 168,
      render: (m) => (
        <div className="hc7-price">
          <span className="hc7-price__num">
            {m.basePoints} {unit}
          </span>
          <span className="hh-muted"> / {m.priceUnit === "per_minute" ? "分钟（按秒折算）" : "次"}</span>
          <button type="button" className="hc7-iconbtn" aria-label={`修改 ${m.displayName} 的积分单价`} onClick={() => setEditing(m)}>
            <Pencil size={14} />
          </button>
        </div>
      ),
    },
    { key: "source", title: "来源", width: 104, muted: true, render: (m) => SOURCE_LABEL[m.source] || m.source },
    {
      key: "listed",
      title: "上架",
      width: 72,
      render: (m) => (
        <Switch
          size="sm"
          checked={m.listed}
          disabled={!!busy}
          aria-label={`${m.listed ? "下架" : "上架"} ${m.displayName}`}
          onChange={(v) => post("/canvas-models/listing", { modelKey: m.modelKey, listed: v }, "l:" + m.modelKey, v ? `已上架 ${m.displayName}` : `已下架 ${m.displayName}`)}
        />
      ),
    },
    {
      key: "imageInput",
      title: "看图",
      width: 116,
      render: (m) =>
        m.capability !== "text" ? (
          <span className="hh-muted">—</span>
        ) : (
          <span className="hc7-default" title={m.imageInputPinned ? "站长设定" : "按型号自动识别；与实际接入的渠道不符时在这里改"}>
            <Switch
              size="sm"
              checked={m.imageInput}
              disabled={!!busy}
              aria-label={`${m.imageInput ? "关闭" : "打开"} ${m.displayName} 的图片输入`}
              onChange={(v) => post("/canvas-models/image-input", { modelKey: m.modelKey, supported: v }, "i:" + m.modelKey, `${m.displayName} ${v ? "可以看图" : "不看图"}`)}
            />
            {m.imageInputPinned ? (
              <button type="button" className="hc7-link" disabled={!!busy} onClick={() => post("/canvas-models/image-input", { modelKey: m.modelKey, supported: null }, "i:" + m.modelKey, `${m.displayName} 的图片输入改为自动识别`)}>
                改自动
              </button>
            ) : (
              <span className="hh-muted">自动</span>
            )}
          </span>
        ),
    },
    {
      key: "default",
      title: "默认",
      width: 132,
      render: (m) =>
        m.isDefault ? (
          <span className="hc7-default">
            <Chip size="sm" tone="accent" icon={<Star />}>
              {m.defaultPinned ? "默认" : "自动默认"}
            </Chip>
            {m.defaultPinned && (
              <button type="button" className="hc7-link" disabled={!!busy} onClick={() => post("/canvas-models/default", { capability: m.capability, modelKey: "" }, "d:" + m.modelKey, `${CAP_LABEL[m.capability]}默认模型改为自动`)}>
                改自动
              </button>
            )}
          </span>
        ) : (
          <Button size="sm" variant="ghost" disabled={!m.listed || !!busy} onClick={() => post("/canvas-models/default", { capability: m.capability, modelKey: m.modelKey }, "d:" + m.modelKey, `${CAP_LABEL[m.capability]}默认模型：${m.displayName}`)}>
            设为默认
          </Button>
        ),
    },
  ];

  return (
    <Card
      padding="md"
      title="模型"
      icon={<Waypoints />}
      subtitle={catalog ? `共 ${catalog.models.length} 个，已上架 ${catalog.listedCount} 个。每种能力可指定一个默认模型。对话改片使用已上架的默认文本模型，图片、视频、音频由画布按能力调用。` : "正在读取…"}
      actions={
        <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={reload}>
          刷新
        </Button>
      }
    >
      <div className="hc7-defaults" aria-label="各能力的默认模型">
        {CAPS.map((c) => {
          const key = catalog?.defaultModels?.[c];
          const m = catalog?.models.find((x) => x.modelKey === key);
          return (
            <div key={c} className="hc7-defaults__item">
              <span className="hh-muted">{CAP_LABEL[c]}默认</span>
              <strong>{m ? m.displayName : key || "无上架模型"}</strong>
            </div>
          );
        })}
      </div>
      <div className="hc7-toolbar">
        <Seg
          size="sm"
          aria-label="按能力筛选"
          value={cap}
          onChange={(v) => setCap(v as "all" | Cap)}
          options={[{ value: "all", label: "全部", count: catalog?.models.length }, ...CAPS.map((c) => ({ value: c, label: CAP_LABEL[c], count: counts[c] || 0 }))]}
        />
      </div>
      <Table aria-label="画布模型" columns={columns} rows={rows} rowKey={(m) => m.modelKey} loading={!catalog} minWidth={880} dense />
      <PriceDialog model={editing} unit={unit} onClose={() => setEditing(null)} onSave={(m, pts, priceUnit) => post("/canvas-models/price", { modelKey: m.modelKey, basePoints: pts, priceUnit }, "p:" + m.modelKey, `${m.displayName} 单价改为 ${pts} ${unit}/${priceUnit === "per_minute" ? "分钟" : "次"}`)} />
    </Card>
  );
}

function PriceDialog({ model, unit, onClose, onSave }: { model: CanvasModel | null; unit: string; onClose: () => void; onSave: (m: CanvasModel, pts: number, mode: NonNullable<CanvasModel["priceUnit"]>) => Promise<boolean> }) {
  const [val, setVal] = useState("");
  const [mode, setMode] = useState<NonNullable<CanvasModel["priceUnit"]>>("per_call");
  const timed = model?.capability === "video" || model?.capability === "audio";
  useEffect(() => {
    setVal(model ? String(model.basePoints) : "");
    setMode(timed && model?.priceUnit === "per_minute" ? "per_minute" : "per_call");
  }, [model, timed]);
  const n = Number(val);
  const valid = val.trim() !== "" && Number.isFinite(n) && n >= 0.000001 && n <= 100000 && Math.abs(Math.round(n * 1e6) / 1e6 - n) < 1e-10;
  return (
    <Dialog
      open={!!model}
      onClose={onClose}
      title={model ? `修改积分单价 · ${model.displayName}` : ""}
      width={420}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" disabled={!valid} onClick={async () => model && (await onSave(model, n, timed ? mode : "per_call")) && onClose()}>
            保存
          </Button>
        </>
      }
    >
      {timed && <Seg aria-label="模型计价方式" value={mode} onChange={v => setMode(v === "per_minute" ? v : "per_call")}
        options={[{value: "per_call", label: "按次"}, {value: "per_minute", label: "按分钟"}]} />}
      <label className="u6-field">
        <span>每{timed && mode === "per_minute" ? "分钟" : "次"}的{unit}</span>
        <Input type="number" min={0} step="0.1" value={val} invalid={!valid} onChange={(e) => setVal(e.target.value)} autoFocus />
      </label>
      <p className="hh-muted hc7-dialog-hint">{valid ? timed && mode === "per_minute"
        ? `按实际秒数折算。90 秒按 ${n} × 90 ÷ 60 计算，共 ${Number((n * 1.5).toFixed(6))} ${unit}。`
        : `一次请求计 ${n} ${unit}。${timed ? "" : "文本与图片仅可按次。"}` : "单价需大于 0，最多六位小数，上限 100000。"}</p>
      {timed && mode === "per_minute" && <p className="hh-muted hc7-dialog-hint">仅适用于提交时有明确时长的任务。无法预知秒数的语音合成等任务请按次计价，否则无法提交。</p>}
      <p className="hh-muted hc7-dialog-hint">与价格中心共用规则。保存后同步给画布，免扣设置保持不变。</p>
    </Dialog>
  );
}

/* ---------------- 渠道 ---------------- */
function ChannelsSection({ onChanged }: { onChanged: () => void }) {
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const [list, setList] = useState<Channel[] | null>(null);
  const [canBind, setCanBind] = useState(false);
  const [editing, setEditing] = useState<{ channel?: Channel; copy?: boolean } | null>(null);
  const [query, setQuery] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const [probes, setProbes] = useState<Record<string, ProbeResult | string>>({});
  const load = useCallback(async () => {
    try {
      const d = await request<{ channels?: Channel[]; canBindA6?: boolean }>(BASE + "/channels");
      setList(d.channels || []);
      setCanBind(!!d.canBindA6);
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  const toggle = async (c: Channel, enabled: boolean) => {
    setBusy("t:" + c.id);
    try {
      await request(BASE + "/channels/toggle", { json: { channelId: c.id, enabled } });
      toast.show({ tone: "success", title: enabled ? `已启用 ${c.name}` : `已停用 ${c.name}` });
      await load();
      onChanged();
    } catch (e) {
      toast.show({ tone: "danger", title: "没有切换", description: (e as Error).message });
    } finally {
      setBusy("");
    }
  };
  const probe = async (c: Channel) => {
    setBusy("p:" + c.id);
    try {
      const d = await request<{ result: ProbeResult }>(BASE + "/channels/probe", { json: { channelId: c.id } });
      setProbes((p) => ({ ...p, [c.id]: d.result }));
    } catch (e) {
      setProbes((p) => ({ ...p, [c.id]: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };
  const remove = async (c: Channel) => {
    if (!(await ask({ title: `删除渠道「${c.name}」？`, body: "该渠道及其密钥将永久删除，剪辑和画布会停止使用它。同一地址的其他渠道不受影响。", confirm: "删除", tone: "danger" }))) return;
    setBusy("d:" + c.id);
    try {
      await request(BASE + "/channels/delete", { json: { channelId: c.id, version: c.version } });
      toast.show({ tone: "success", title: `已删除 ${c.name}` });
      await load();
      onChanged();
    } catch (e) {
      toast.show({ tone: "danger", title: "没有删除", description: (e as Error).message });
    } finally {
      setBusy("");
    }
  };

  const channels = (list || []).filter(c => c.executionMode === "upstream" && c.id !== "sys-yingce-studio");
  const matches = channels.filter(c =>
    [c.name, c.baseUrl, ...(c.models || [])].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
  const active = channels.filter(c => c.enabled);
  const unique = new Set(active.flatMap(c => c.models || [])).size;
  return (
    <Card padding="md" title="共享渠道" icon={<Cpu />}
      subtitle={canBind ? "同一接口可添加多个渠道。每条渠道可以独立选择模型和启停，密钥由服务器加密保存。" : "请连接官网服务器并使用站长账号管理渠道。"}
      actions={<div className="hc7-ops">
        <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={() => { void load(); onChanged(); }} disabled={!!busy}>刷新</Button>
        <Button size="sm" variant="primary" icon={<Plus />} onClick={() => setEditing({})} disabled={!canBind || !!busy}>添加渠道</Button>
      </div>}>
      {confirmNode}
      {editing && <ChannelDialog {...editing} onClose={() => setEditing(null)} onBound={() => {
        setEditing(null); setProbes({}); setQuery("");
        toast.show({ tone: "success", title: "渠道已保存", description: "剪辑和画布的模型目录已更新" });
        void load(); onChanged();
      }} />}
      {err && <p className="hc7-sync__err" role="alert">{err}</p>}
      {list && <div className="hc7-channel-tools">
        <Input value={query} onChange={e => setQuery(e.target.value)} aria-label="搜索渠道" placeholder="搜索名称、接口或模型" />
        <span>已启用 {active.length} / {channels.length} 个渠道 · {unique} 个模型</span>
      </div>}
      {!list && !err && <p role="status" className="hh-muted">正在读取渠道…</p>}
      {list && !matches.length && <EmptyState size="sm" icon={<Cpu />} title={query ? "没有匹配的渠道" : "还没有共享渠道"}
        reason={query ? "换个名称、地址或模型试试。" : "添加一个兼容 OpenAI 的接口，再选择要开放的模型。"} actions={null} />}
      <div aria-label="共享渠道列表" className="hc7-channels">
        {matches.map(c => {
          const status = probes[c.id];
          const models = c.models?.length ? c.models : c.defaultModel ? [c.defaultModel] : [];
          return <article key={c.id} aria-label={c.name} className={"hc7-channel" + (c.enabled ? "" : " is-disabled")}>
            <div className="hc7-channel-info">
              <div className="hc7-channel-title">
                <strong>{c.name}</strong>
                <Chip size="sm" dot tone={c.enabled ? "success" : "neutral"}>{c.enabled ? "已启用" : "已停用"}</Chip>
                {!c.canvasA6 && <Chip size="sm">画布专用</Chip>}
                <span>{models.length} 个模型</span>
              </div>
              <span className="hc7-model__key">{c.baseUrl || c.providerId}</span>
              <div className="hc7-channel-models">{models.slice(0,6).map(id => <code key={id}>{id}</code>)}
                {models.length > 6 && <span title={models.slice(6).join(" · ")}>另有 {models.length - 6} 个</span>}
              </div>
              {status && <div className={typeof status !== "string" && status.connected ? "hh-muted" : "hc7-sync__err"} role="status">
                {typeof status === "string" ? status : status.connected ? `接口已连接 · ${status.latencyMs} ms` : status.diagnostic?.actionableHint || "接口未连接"}
              </div>}
            </div>
            <div className="hc7-channel-actions">
              <Switch size="sm" checked={c.enabled} disabled={!!busy} aria-label={`${c.enabled ? "停用" : "启用"} ${c.name}`} onChange={v => toggle(c,v)} />
              <Button size="sm" variant="ghost" icon={<PlugZap />} disabled={!!busy} loading={busy === "p:"+c.id} onClick={() => probe(c)}>检测</Button>
              {c.canvasA6 && canBind && <>
                <Button size="sm" variant="secondary" icon={<Pencil />} disabled={!!busy} onClick={() => setEditing({ channel:c })}>管理模型</Button>
                <Button size="sm" variant="ghost" icon={<Copy />} title="使用同一接口，另选模型" disabled={!!busy} onClick={() => setEditing({channel:c,copy:true})}>复制渠道</Button>
              </>}
              <Button size="sm" variant="ghost" className="hc7-delete" icon={<Trash2 />} disabled={!!busy} aria-label={`删除渠道 ${c.name}`} onClick={() => remove(c)}>删除渠道</Button>
            </div>
          </article>;
        })}
      </div>
    </Card>
  );
}

type A6Model = { id: string; capability: Cap };
type A6Check = { models?: A6Model[]; latencyMs: number; bound?: boolean; tested?: boolean };

function ChannelDialog({ channel, copy = false, onClose, onBound }: {
  copy?: boolean;
  channel?: Channel;
  onClose: () => void;
  onBound: () => void;
}) {
  const [key, setKey] = useState("");
  const [name, setName] = useState(channel ? channel.name + (copy ? " · 副本" : "") : "");
  const [address, setAddress] = useState(channel?.baseUrl || "");
  const [models, setModels] = useState<A6Model[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [filter, setFilter] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const path = BASE + "/channels/shared";
  const target = new URL(buildUrl(path), location.href);
  const secure = target.protocol === "https:" || ["127.0.0.1", "localhost", "[::1]"].includes(target.hostname);
  const baseUrl = address.trim().replace(/\/+$/, "");
  const same = !!channel && baseUrl === channel.baseUrl;
  const useStored = same && !key.trim();
  const reset = () => { setModels([]); setSelected([]); setNote(""); setFilter(""); setError(""); };
  const shown = models.filter(m => (m.id + " " + CAP_LABEL[m.capability]).toLowerCase().includes(filter.trim().toLowerCase()));
  const run = async (action: "check" | "stream" | "bind", model?: string) => {
    if (busy || !secure) return;
    setBusy(model || action);
    setNote("");
    setError("");
    try {
      const result = await request<A6Check>(path, {
        redirect: "error",
        json: {
          action, useStored, name: name.trim(), baseUrl, apiKey: useStored ? undefined : key.trim(),
          channelId: copy ? undefined : channel?.id,
          sourceChannelId: copy && useStored ? channel?.id : undefined,
          version: !copy || useStored ? channel?.version : undefined,
          models: model ? [model] : selected,
        },
      });
      if (action === "bind") {
        if (!result.bound) throw new Error("绑定未完成，请重新校验。");
        setKey("");
        onBound();
        return;
      }
      if (action === "stream") {
        if (!result.tested) throw new Error("没有收到模型回复。");
        setNote(model + " 流式测试通过，耗时 " + result.latencyMs + " 毫秒。");
        return;
      }
      const next = result.models || [];
      if (!next.length) throw new Error("没有可选模型。");
      setModels(next);
      setSelected((copy ? [] : channel?.models || []).filter(id => next.some(m => m.id === id)));
      setNote("密钥校验通过，读取到 " + next.length + " 个候选模型。");
    } catch (e) {
      setError((e as Error).message || "请求失败，请重试。");
    } finally {
      setBusy("");
    }
  };

  return (
    <Dialog open title={copy ? "复制渠道" : channel ? "管理渠道与模型" : "添加渠道"} width={650} onClose={() => !busy && onClose()}
      footer={<>
        <Button variant="ghost" disabled={!!busy} onClick={onClose}>取消</Button>
        <Button variant="primary" disabled={!!busy || !name.trim() || !selected.length || selected.length > 128 || !secure} onClick={() => run("bind")}>
          {busy === "bind" ? "正在保存…" : (channel && !copy ? "保存修改" : "添加并启用") + (selected.length ? "（" + selected.length + "）" : "")}
        </Button>
      </>}>
      <div className="hc7-a6">
        <label className="hc7-field">渠道名称
          <Input value={name} onChange={e => setName(e.target.value)} maxLength={80} placeholder="例如 A6 · 对话" disabled={!!busy} autoFocus />
        </label>
        <label className="hc7-field">接口地址
          <Input value={address} onChange={e => { setAddress(e.target.value); reset(); }} type="url" spellCheck={false}
            placeholder="https://api-a6api.asia/v1" autoComplete="off" disabled={!!busy} maxLength={512} />
        </label>
        <p className="hh-muted">{copy && same ? "将复用同一接口的密钥，请为新渠道选择模型。" :
          channel && !same ? "接口地址已改变，请重新填写密钥。" : "支持 OpenAI 兼容接口。密钥由 " + target.host + " 加密保存，仅用于填写的接口。"}</p>
        {!secure && <p role="alert" className="hc7-sync__err">请先连接 HTTPS 站长后台。</p>}
        <label className="hc7-field">
          <span>API 密钥</span>
          <Input type="password" autoComplete="new-password" spellCheck={false} maxLength={4096} value={key}
            placeholder={same ? "留空复用已绑定密钥，也可以填写新密钥" : "输入 API 密钥"}
            disabled={!!busy || !secure}
            onChange={e => { setKey(e.target.value); reset(); }} />
        </label>
        <div className="hc7-a6__check">
          <Button variant="secondary" icon={<PlugZap />} disabled={!!busy || !baseUrl || (!useStored && !key.trim()) || !secure} onClick={() => run("check")}>
            {busy === "check" ? "正在校验…" : "校验并读取模型"}
          </Button>
          {note && <span role="status">{note}</span>}
        </div>
        {error && <p role="alert" className="hc7-sync__err">{error}</p>}
        {models.length > 0 && <>
          <Input aria-label="搜索模型" placeholder="搜索模型名或类型" value={filter} onChange={e => setFilter(e.target.value)} />
          <div className="hc7-a6__list" role="group" aria-label="可开放的模型">
            {shown.map(m => (
              <div className="hc7-a6__row" key={m.id}>
                <label>
                  <input type="checkbox" checked={selected.includes(m.id)} disabled={!!busy || (selected.length >= 128 && !selected.includes(m.id))}
                    onChange={e => setSelected(e.target.checked ? [...selected, m.id] : selected.filter(id => id !== m.id))} />
                  <span>{m.id}</span>
                </label>
                <span className="hh-muted">{CAP_LABEL[m.capability]}</span>
                {m.capability === "text" && <Button size="sm" variant="ghost" disabled={!!busy} onClick={() => run("stream", m.id)}>
                  {busy === m.id ? "测试中…" : "测试流式"}
                </Button>}
              </div>
            ))}
            {!shown.length && <div className="hc7-a6__row">没有匹配的模型</div>}
          </div>
          <p className="hh-muted">可选 1 至 128 个模型。「测试流式」会消耗上游额度。改片在输出开始前遇到流式故障时，最多再试一个同地址的已上架文本模型。</p>
        </>}
      </div>
    </Dialog>
  );
}

/* ---------------- 同步 ---------------- */
const RESULT: Record<string, { label: string; tone: "success" | "danger" | "warning" | "neutral" }> = {
  ok: { label: "成功", tone: "success" },
  partial: { label: "部分失败", tone: "warning" },
  failed: { label: "失败", tone: "danger" },
  engine_not_running: { label: "引擎未启动", tone: "warning" },
  "": { label: "还没有同步过", tone: "neutral" },
};
const TRIGGER: Record<string, string> = { startup: "引擎启动", periodic: "定时", manual: "手动", auto: "改模型/售价后自动" };

function SyncSection({ initial }: { initial?: SyncStatus }) {
  const toast = useToast();
  const [st, setSt] = useState<SyncStatus | undefined>(initial);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (initial) setSt(initial);
  }, [initial]);
  const refresh = useCallback(async () => {
    try {
      setSt((await request<{ status: SyncStatus }>(BASE + "/canvas-sync/status")).status);
    } catch (e) {
      toast.show({ tone: "danger", title: "同步状态没有读到", description: (e as Error).message });
    }
  }, [toast]);
  const syncNow = async () => {
    setBusy(true);
    try {
      const d = await request<{ synced: boolean; message: string; status: SyncStatus }>(BASE + "/canvas-sync", { method: "POST" });
      setSt(d.status);
      toast.show({ tone: d.synced && !d.status.lastFailedCount ? "success" : "warning", title: d.message });
    } catch (e) {
      toast.show({ tone: "danger", title: "同步失败", description: (e as Error).message });
      refresh();
    } finally {
      setBusy(false);
    }
  };
  const r = RESULT[st?.lastResult ?? ""] || RESULT[""];
  return (
    <Card
      padding="md"
      title="同步"
      icon={<Activity />}
      subtitle="改模型、售价或渠道后，引擎在运行时会自动同步；引擎未启动时，下次启动会自动同步。"
      actions={
        <>
          <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={refresh}>
            刷新
          </Button>
          <Button size="sm" variant="primary" loading={busy} icon={<RefreshCw />} onClick={syncNow}>
            立即同步
          </Button>
        </>
      }
    >
      <dl className="hc7-sync">
        <div>
          <dt>画布引擎</dt>
          <dd>{st?.engineRunning ? <Chip size="sm" tone="success" dot>运行中</Chip> : <Chip size="sm" dot>未运行</Chip>}</dd>
        </div>
        <div>
          <dt>上次结果</dt>
          <dd>
            <Chip size="sm" tone={r.tone}>
              {r.label}
            </Chip>
            {st?.lastTrigger && <span className="hh-muted"> · {TRIGGER[st.lastTrigger] || st.lastTrigger}</span>}
          </dd>
        </div>
        <div>
          <dt>上次尝试</dt>
          <dd>{st?.lastAttemptAt ? fmtTime(st.lastAttemptAt) : "—"}</dd>
        </div>
        <div>
          <dt>上次成功</dt>
          <dd>{st?.lastSuccessAt ? fmtTime(st.lastSuccessAt) : "—"}</dd>
        </div>
        <div>
          <dt>下发模型数</dt>
          <dd>{st?.lastResult ? st.lastModelCount : "—"}</dd>
        </div>
        <div>
          <dt>没同步成功</dt>
          <dd>{st?.lastFailedCount ? <Chip size="sm" tone="danger">{st.lastFailedCount} 个</Chip> : st?.lastResult === "ok" ? 0 : "—"}</dd>
        </div>
      </dl>
      {st?.lastResult === "failed" && st.lastError && <p className="hc7-sync__err">{st.lastError}</p>}
      {!!st?.lastFailures?.length && (
        <div className="hc7-sync__err">
          {st.lastFailedCount} 个模型没有同步成功，画布里看不到它们或仍是旧配置：
          <ul className="hc7-sync__fails">
            {st.lastFailures.map((f, i) => (
              <li key={i}>
                {f.modelKey && <code>{f.modelKey}</code>} {f.reason}
              </li>
            ))}
          </ul>
        </div>
      )}
      {st?.lastResult === "engine_not_running" && <p className="hh-muted hc7-sync__note">画布引擎现在没有运行（还没有人打开花花画布）。配置已保存，引擎下次启动时会自动同步。</p>}
    </Card>
  );
}
