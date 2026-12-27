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
import { Activity, Cpu, Info, Pencil, PlugZap, RefreshCw, Star, Trash2, Waypoints } from "lucide-react";
import { Button, Card, Chip, Dialog, EmptyState, Input, Seg, Switch, Table, useToast, type Column } from "@hh/ui";
import { request } from "@/api/client";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useAuth } from "@/store/auth";

const BASE = "/api/v1/portal/admin/yingce";

type Cap = "image" | "video" | "audio" | "text";
const CAP_LABEL: Record<Cap, string> = { image: "图片", video: "视频", audio: "音频", text: "文本" };
const CAPS: Cap[] = ["image", "video", "audio", "text"];
const SOURCE_LABEL: Record<string, string> = { channel: "渠道默认模型", registry: "插件推荐", pricing: "价格规则", builtin: "内置兜底" };

export interface CanvasModel {
  modelKey: string;
  displayName: string;
  capability: Cap;
  billingMode: string;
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

export function CanvasPage() {
  const role = useAuth((s) => s.role);
  return (
    <div className="adm-page hc7">
      <PageHeader title="花花画布" subtitle="画布能用哪些模型、默认用哪个、多少积分，以及同步给画布引擎的情况" />
      {role !== "super" ? <NoAccess page="canvas" label="花花画布" /> : <CanvasAdmin />}
    </div>
  );
}

function CanvasAdmin() {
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
      <ModelsSection catalog={catalog} err={err} onChange={setCatalog} reload={load} />
      <ChannelsSection onChanged={load} />
      <SyncSection initial={catalog?.sync} />
      <Card padding="md" className="hc7-note" icon={<Info />} title="画布运维入口">
        <p className="hh-muted">画布里的「画布运维」（公告、灵感、官方素材、技能审核等）目前只有站长在画布内可见，第 4 批会迁到这里。</p>
      </Card>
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
        toast.show({ tone: "success", title: ok, description: "引擎在运行时已自动同步给画布" });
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
          <span className="hh-muted"> / {m.billingMode === "token" ? "次（输出 ×2）" : m.unitLabel}</span>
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
      subtitle={catalog ? `共 ${catalog.models.length} 个，已上架 ${catalog.listedCount} 个。只有上架的模型会同步给画布；每种能力一个默认模型。「看图」决定画布 Agent 能否把图片交给这个文本模型。` : "正在读取…"}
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
      <PriceDialog model={editing} unit={unit} onClose={() => setEditing(null)} onSave={(m, pts) => post("/canvas-models/price", { modelKey: m.modelKey, basePoints: pts }, "p:" + m.modelKey, `${m.displayName} 单价改为 ${pts} ${unit}`)} />
    </Card>
  );
}

function PriceDialog({ model, unit, onClose, onSave }: { model: CanvasModel | null; unit: string; onClose: () => void; onSave: (m: CanvasModel, pts: number) => Promise<boolean> }) {
  const [val, setVal] = useState("");
  useEffect(() => setVal(model ? String(model.basePoints) : ""), [model]);
  const n = Number(val);
  const valid = val.trim() !== "" && Number.isFinite(n) && n > 0 && n <= 100000;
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
          <Button variant="primary" disabled={!valid} onClick={async () => model && (await onSave(model, n)) && onClose()}>
            保存
          </Button>
        </>
      }
    >
      <label className="u6-field">
        <span>
          每{model?.billingMode === "token" ? "次（文本按 token 计价，输出价为输入价的 2 倍）" : ` ${model?.unitLabel || "次"}`}的{unit}
        </span>
        <Input type="number" min={0} step="0.1" value={val} invalid={!valid} onChange={(e) => setVal(e.target.value)} autoFocus />
      </label>
      <p className="hh-muted hc7-dialog-hint">保存后写入价格规则，与「价格中心」用的是同一份规则；引擎在运行时会立即同步给画布。</p>
    </Dialog>
  );
}

/* ---------------- 渠道 ---------------- */
function ChannelsSection({ onChanged }: { onChanged: () => void }) {
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const [list, setList] = useState<Channel[] | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const [probes, setProbes] = useState<Record<string, ProbeResult | string>>({});
  const load = useCallback(async () => {
    try {
      const d = await request<{ channels?: Channel[] }>(BASE + "/channels");
      setList(d.channels || []);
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
    if (!(await ask({ title: `删除渠道「${c.name}」？`, body: "删除后这个渠道的密钥一并删除，画布不再经它调用模型。此操作不能撤销。", confirm: "删除", tone: "danger" }))) return;
    setBusy("d:" + c.id);
    try {
      await request(BASE + "/channels/delete", { json: { channelId: c.id } });
      toast.show({ tone: "success", title: `已删除 ${c.name}` });
      await load();
      onChanged();
    } catch (e) {
      toast.show({ tone: "danger", title: "没有删除", description: (e as Error).message });
    } finally {
      setBusy("");
    }
  };

  const columns: Column<Channel>[] = [
    {
      key: "name",
      title: "渠道",
      render: (c) => (
        <div className="hc7-model">
          <span className="hc7-model__name">{c.name}</span>
          <span className="hc7-model__key">{c.providerId}</span>
        </div>
      ),
    },
    { key: "mode", title: "调用方式", width: 104, render: (c) => (c.executionMode === "upstream" ? <Chip size="sm" tone="success">真实接口</Chip> : <Chip size="sm">本地预演</Chip>) },
    { key: "model", title: "默认模型", width: 180, mono: true, render: (c) => c.defaultModel || "—" },
    { key: "count", title: "模型数", width: 72, align: "right", render: (c) => c.models?.length || 0 },
    {
      key: "probe",
      title: "连通性",
      width: 200,
      render: (c) => {
        const r = probes[c.id];
        if (busy === "p:" + c.id) return <span className="hh-muted">正在探测…</span>;
        if (!r) return <span className="hh-muted">未探测</span>;
        if (typeof r === "string") return <Chip size="sm" tone="danger">{r}</Chip>;
        return r.connected ? (
          <Chip size="sm" tone="success" dot>
            连通 · {r.latencyMs} ms
          </Chip>
        ) : (
          <span className="hc7-probe-bad" title={r.diagnostic?.actionableHint || r.diagnostic?.upstreamMessage}>
            <Chip size="sm" tone="danger" dot>
              不通{r.diagnostic?.stage ? ` · ${r.diagnostic.stage}` : ""}
            </Chip>
          </span>
        );
      },
    },
    { key: "enabled", title: "启用", width: 64, render: (c) => <Switch size="sm" checked={c.enabled} disabled={!!busy} aria-label={`${c.enabled ? "停用" : "启用"} ${c.name}`} onChange={(v) => toggle(c, v)} /> },
    {
      key: "ops",
      title: "操作",
      width: 132,
      render: (c) => (
        <span className="hc7-ops">
          <Button size="sm" variant="ghost" icon={<PlugZap />} disabled={!!busy} onClick={() => probe(c)}>
            探测
          </Button>
          <Button size="sm" variant="ghost" icon={<Trash2 />} disabled={!!busy} aria-label={`删除 ${c.name}`} onClick={() => remove(c)} />
        </span>
      ),
    },
  ];

  return (
    <Card
      padding="md"
      title="渠道"
      icon={<Cpu />}
      subtitle="画布的模型请求经花花官方算力网关转到这些渠道。新增渠道和密钥在「渠道、模型与成本」里配置。"
      actions={
        <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={load}>
          刷新
        </Button>
      }
    >
      {confirmNode}
      {err && !list ? (
        <EmptyState size="sm" icon={<Cpu />} tone="warning" title="渠道没有读到" reason={err} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重新读取</Button>} />
      ) : (
        <Table
          aria-label="画布渠道"
          columns={columns}
          rows={list || []}
          rowKey={(c) => c.id}
          loading={!list}
          minWidth={820}
          dense
          empty={<EmptyState size="sm" icon={<Cpu />} title="还没有画布渠道" reason="没有渠道时画布用本地预演出图，不调用真实模型。" actions={null} />}
        />
      )}
    </Card>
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
