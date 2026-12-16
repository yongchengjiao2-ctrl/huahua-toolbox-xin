import { useEffect, useState, type FormEvent } from "react";
import { ApiError, api } from "@/core/api";
import { Button, Field, FormGrid, Input, Panel, Select, Table } from "@/ui";

const path = "/api/v1/cut/admin/connectors";
const options = { cache: "no-store", redirect: "error" } as const;
const capabilities: Record<string, string> = {
  vision: "视觉分析", copywrite: "文案创作", title: "标题生成", agent: "智能助手", translate: "翻译",
};
type Connector = {
  id: string; name: string; capability: string; model: string;
  basePrice: number; multiplier: number; enabled?: boolean; hasKey?: boolean; default?: boolean;
};
type Catalog = { items: Connector[]; locked?: boolean; preview?: boolean };
type Usage = { time: string; route: string; units: number; points: number; status: string };

function failure(error: unknown) {
  if (error instanceof ApiError) {
    if (error.status === 404) return "找不到模型连接接口（404），请检查正式网关版本和本机转发配置。";
    if (error.status === 403) return "当前账号没有模型连接管理权限。";
    if (error.status === 401) return "请重新登录管理员账号。";
    return `请求失败（HTTP ${error.status}），请检查连接配置后重试。`;
  }
  return "接口无响应或返回格式异常，请检查服务地址后刷新。";
}

export function CutConnectorsTab() {
  const [catalog, setCatalog] = useState<Catalog>();
  const [usage, setUsage] = useState<Usage[]>([]);
  const [usageError, setUsageError] = useState("");
  const [editing, setEditing] = useState<Connector | null>();
  const [models, setModels] = useState<string[]>([]);
  const [busy, setBusy] = useState(true);
  const [message, setMessage] = useState("");

  async function reload(signal?: AbortSignal, success = "") {
    setBusy(true);
    setMessage(success);
    setCatalog(undefined);
    setUsage([]);
    setUsageError("");
    setModels([]);
    try {
      const result = await api.get<Catalog>(path, { ...options, signal });
      if (!Array.isArray(result.items)) throw new Error();
      if (signal?.aborted) return;
      setCatalog(result);
      try {
        const data = await api.get<{ items: Usage[] | null }>(path + "/usage", { ...options, signal });
        if (data.items !== null && !Array.isArray(data.items)) throw new Error();
        if (!signal?.aborted) setUsage(data.items ?? []);
      } catch (error) {
        if (!signal?.aborted) setUsageError(failure(error));
      }
    } catch (error) {
      if (!signal?.aborted) setMessage(success + failure(error));
    } finally {
      if (!signal?.aborted) setBusy(false);
    }
  }

  useEffect(() => {
    const controller = new AbortController();
    void reload(controller.signal);
    return () => controller.abort();
  }, []);

  async function listModels() {
    setBusy(true);
    setMessage("正在读取公开模型…");
    try {
      const data = await api.post<{ models: string[] }>(path + "/check", {}, options);
      if (!Array.isArray(data.models)) throw new Error();
      setModels(data.models);
      setMessage(`公开模型共 ${data.models.length} 个，未验证密钥。`);
    } catch (error) {
      setMessage(failure(error));
    } finally {
      setBusy(false);
    }
  }

  async function update(action: () => Promise<unknown>, success: string) {
    setBusy(true);
    setMessage("");
    try {
      await action();
      setEditing(undefined);
      await reload(undefined, success);
    } catch (error) {
      setMessage(failure(error));
      setBusy(false);
    }
  }

  function remove(id: string) {
    if (!window.confirm(`删除连接「${id}」及其配置？此操作无法撤销。`)) return;
    void update(() => api.del(path + "/" + encodeURIComponent(id), undefined, options), "连接已删除。");
  }

  return <>
    <Panel title="剪辑模型连接" actions={<>
      <Button disabled={busy || editing !== undefined} onClick={() => void reload()}>刷新</Button>
      <Button disabled={busy || !catalog} onClick={() => void listModels()}>查看公开模型</Button>
      <Button variant="primary" disabled={busy || !catalog || editing !== undefined} onClick={() => setEditing(null)}>新增连接</Button>
    </>}>
      {catalog && <p>{catalog.preview ? "模拟网关" : "正式网关"} · {catalog.locked !== false
        ? "已锁定密钥和启用操作，仅可保存停用配置。"
        : "启用后，实际调用将按配置的单价计费。"}</p>}
      <p role="status">{message || (busy ? "正在处理…" : "")}</p>
      {models.length > 0 && editing === undefined &&
        <div style={{ maxHeight: 180, overflow: "auto", overflowWrap: "anywhere" }}>{models.join(" 、 ")}</div>}
      {catalog && <Table data={catalog.items} rowKey={r => r.id} empty="尚未添加模型连接" columns={[
        { key: "name", title: "连接 / ID", render: r => <>{r.name}<br />{r.id}</> },
        { key: "capability", title: "能力", render: r => capabilities[r.capability] || r.capability },
        { key: "model", title: "模型" },
        { key: "basePrice", title: "基础积分", numeric: true },
        { key: "multiplier", title: "倍率", numeric: true },
        { key: "state", title: "状态", render: r => (r.enabled ? "已启用" : "已停用") + (r.hasKey ? " · 已配密钥" : " · 无密钥") },
        { key: "actions", title: "操作", render: r => <>
          <Button size="sm" disabled={busy || editing !== undefined} onClick={() => setEditing(r)}>编辑</Button>
          <Button size="sm" variant="danger-ghost" disabled={busy || editing !== undefined} onClick={() => remove(r.id)}>删除</Button>
        </> },
      ]} />}
    </Panel>
    {catalog && editing !== undefined && <Editor catalog={catalog} row={editing} models={models} busy={busy}
      cancel={() => setEditing(undefined)} save={body => update(() => api.put(path, body, options), "连接已保存。")} />}
    {catalog && <Panel title="使用记录">
      <Table data={usage} maxHeight={360} empty={usageError || (busy ? "正在读取…" : "暂无使用记录")} columns={[
        { key: "time", title: "时间", render: r => new Date(r.time).toLocaleString("zh-CN") },
        { key: "route", title: "连接" }, { key: "units", title: "用量", numeric: true },
        { key: "points", title: "积分", numeric: true }, { key: "status", title: "状态" },
      ]} />
    </Panel>}
  </>;
}

function Editor({ catalog, row, models, busy, cancel, save }: {
  catalog: Catalog; row: Connector | null; models: string[]; busy: boolean;
  cancel: () => void; save: (body: Connector & { unit: string; apiKey?: string }) => Promise<void>;
}) {
  const locked = catalog.locked !== false;
  const [capability, setCapability] = useState(row?.capability ?? "vision");
  const [base, setBase] = useState(String(row?.basePrice ?? 1));
  const [factor, setFactor] = useState(String(row?.multiplier ?? 1));
  const [error, setError] = useState("");
  const unit = capability === "vision" ? "张" : "次";
  const price = Number(base) * Number(factor);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const fields = new FormData(event.currentTarget);
    const value = (key: string) => String(fields.get(key) ?? "").trim();
    const id = value("id"), name = value("name"), model = value("model");
    if (!row && catalog.items.some(r => r.id === id)) return setError("连接 ID 已存在，请编辑已有连接。");
    if (!/^[a-zA-Z0-9_.-]{1,80}$/.test(id) || id === "." || id === "..") return setError("ID 仅支持字母、数字、点、下划线和短横线。");
    if (!name || new TextEncoder().encode(name).length > 160) return setError("名称不能为空且不能超过 160 字节。");
    if (!/^[a-zA-Z0-9_./:+@-]{1,160}$/.test(model)) return setError("请检查模型 ID 或选择公开模型。");
    if (!(Number(base) > 0 && Number(factor) > 0 && price >= 0.000001 && price <= 100000)) return setError("基础积分和倍率必须为正，单价范围为 0.000001 至 100000 积分。");
    const enabled = !locked && fields.has("enabled");
    const apiKey = locked ? "" : value("apiKey");
    if (enabled && !catalog.preview && !row?.hasKey && !apiKey) return setError("启用前请配置密钥。");
    if (enabled && !window.confirm(`确认启用 ${id} 并设为默认连接？单价 ${price} 积分 / ${unit}。`)) return;
    setError("");
    void save({ id, name, model, capability, unit, enabled, default: enabled,
      basePrice: Number(base), multiplier: Number(factor), ...(apiKey ? { apiKey } : {}) });
  }

  return <Panel title={row ? "编辑连接" : "新增连接"}>
    <form onSubmit={submit} autoComplete="off">
      <fieldset disabled={busy} style={{ border: 0, margin: 0, padding: 0 }}>
        <FormGrid cols={2}>
          <Field label="连接 ID"><Input name="id" required maxLength={80} readOnly={!!row} defaultValue={row?.id} placeholder="a6.vision" /></Field>
          <Field label="显示名称"><Input name="name" required defaultValue={row?.name} /></Field>
          <Field label="能力"><Select value={capability} onChange={e => setCapability(e.target.value)}
            options={Object.entries(capabilities).map(([value, label]) => ({ value, label }))} /></Field>
          <Field label="模型 ID" hint={models.length ? "输入关键词筛选公开模型" : "可手动输入或先点击查看公开模型"}>
            <Input name="model" required list="cut-public-models" defaultValue={row?.model} />
            <datalist id="cut-public-models">{models.map(m => <option key={m} value={m} />)}</datalist>
          </Field>
          <Field label="基础积分"><Input type="number" min="0" step="any" required value={base} onChange={e => setBase(e.target.value)} /></Field>
          <Field label="倍率"><Input type="number" min="0" step="any" required value={factor} onChange={e => setFactor(e.target.value)} /></Field>
          <Field label="API 密钥"><Input type="password" name="apiKey" autoComplete="new-password" disabled={locked} placeholder={locked ? "已锁定" : "留空保留已有密钥"} /></Field>
          <Field label={`单价 · ${Number(price.toPrecision(12))} 积分 / ${unit}`}>
            <label><input type="checkbox" name="enabled" disabled={locked} defaultChecked={!locked && row?.enabled} /> 启用并设为默认</label>
          </Field>
        </FormGrid>
        {error && <p role="alert">{error}</p>}
        <Button type="submit" variant="primary">{locked ? "保存为停用" : "保存连接"}</Button>
        <Button onClick={cancel}>取消</Button>
      </fieldset>
    </form>
  </Panel>;
}
