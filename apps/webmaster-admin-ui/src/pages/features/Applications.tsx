/* 应用登记：照搬旧版 loadApplications / renderCanvasPlan。GET webmaster/applications；
 * 保存 PUT {appId, revision, versions, owner, status}；画布预留表的「画布价格草稿」用迁入的 pricing.js 试算 */
import { useCallback, useEffect, useState } from "react";
import { AppWindow, Calculator, RefreshCw, Save } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, SearchInput, Select, Table, useToast, type Column } from "@hh/ui";
import { request } from "@/api/client";
import { engineApi, esc } from "@/engines/host";
import { useAuth } from "@/store/auth";

interface Contract {
  name: string;
  featureId: string;
  inputs: string[];
  outputs: string[];
  requiredClientFlags: string[];
  priceSource?: string;
}
interface App {
  appId: string;
  name: string;
  entry: string;
  frontend: string;
  versions: string;
  owner: string;
  status: string;
  revision: number;
  usage: { settlements: number; micros: number };
  canvasContracts?: Contract[];
}

export function Applications() {
  const role = useAuth((s) => s.role);
  const [items, setItems] = useState<App[] | null>(null);
  const [scale, setScale] = useState(1e6);
  const [error, setError] = useState("");
  const [q, setQ] = useState("");
  const load = useCallback(async () => {
    setItems(null);
    try {
      const { items, pointScale } = await request<{ items: App[]; pointScale: number }>("/api/v1/webmaster/applications");
      setItems(items);
      setScale(pointScale || 1e6);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  const kw = q.trim().toLowerCase();
  const rows = (items || []).filter((a) => [a.name, a.appId, a.entry, a.frontend, a.owner].join(" ").toLowerCase().includes(kw));
  const contracts = items?.find((a) => a.appId === "canvas")?.canvasContracts || [];

  const columns: Column<App>[] = [
    {
      key: "app",
      title: "应用 / ID",
      render: (a) => (
        <div className="adm-user">
          <span>
            <b>{a.name}</b>
            <small className="hh-mono">{a.appId}</small>
          </span>
        </div>
      ),
    },
    {
      key: "entry",
      title: "前端位置 / 入口",
      render: (a) => (
        <>
          <span className="u6-wrap">{a.frontend}</span>
          <small className="u6-sub hh-mono">{a.entry}</small>
        </>
      ),
    },
    { key: "edit", title: "支持版本 · 负责人 · 目录状态", render: (a) => <AppEditor key={a.appId + a.revision} a={a} /> },
    {
      key: "usage",
      title: "结算次数 / 积分",
      mono: true,
      render: (a) => (
        <>
          {a.usage.settlements} 次<small className="u6-sub">{a.usage.micros / scale} 积分</small>
        </>
      ),
    },
  ];

  return (
    <>
      <Card
        padding="none"
        title="应用登记"
        icon={<AppWindow />}
        subtitle="同一账号共用钱包。仅统计接入后已结算的个人和团队订单，按来源应用归集。目录状态控制公开登记，不修改钱包或工具权限。"
        actions={
          <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={load}>
            刷新
          </Button>
        }
      >
        <div className="adm-toolbar">
          <SearchInput className="adm-toolbar__search" value={q} onChange={setQ} placeholder="名称、ID、前端位置或负责人" aria-label="查找应用" />
        </div>
        <Table
          columns={columns}
          rows={rows}
          rowKey={(a) => a.appId}
          minWidth={980}
          aria-label="应用登记"
          loading={!items && !error}
          empty={
            <EmptyState
              size="sm"
              icon={<AppWindow />}
              title={error ? "应用读取失败" : items ? "没有匹配的应用" : "正在读取应用…"}
              reason={error || "换一个关键词再找。"}
              actions={
                <Button size="sm" variant="secondary" onClick={() => (error ? load() : setQ(""))}>
                  {error ? "重新读取" : "清空搜索"}
                </Button>
              }
            />
          }
        />
      </Card>
      {contracts.length > 0 && <CanvasPlan contracts={contracts} canPrice={role === "super"} />}
    </>
  );
}

function AppEditor({ a }: { a: App }) {
  const toast = useToast();
  const locked = a.status === "development";
  const [versions, setVersions] = useState(a.versions);
  const [owner, setOwner] = useState(a.owner);
  const [status, setStatus] = useState(a.status);
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      const json = { appId: a.appId, revision: a.revision, versions: versions.trim(), owner: owner.trim(), status };
      const saved = await request<{ revision: number }>("/api/v1/webmaster/applications", { method: "PUT", json });
      a.revision = saved.revision;
      a.owner = json.owner;
      toast.show({ tone: "success", title: "已保存 " + a.name });
    } catch (e) {
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="u6-appedit">
      <Input size="sm" aria-label="支持版本" maxLength={80} value={versions} disabled={locked} onChange={(e) => setVersions(e.target.value)} />
      <Input size="sm" aria-label="负责人" maxLength={80} value={owner} onChange={(e) => setOwner(e.target.value)} />
      <Select
        size="sm"
        aria-label="目录状态"
        disabled={locked}
        value={status}
        onChange={setStatus}
        options={
          locked
            ? [{ value: "development", label: "开发中" }]
            : [
                { value: "published", label: "已发布" },
                { value: "inactive", label: "未发布" },
              ]
        }
      />
      <Button size="sm" variant="secondary" icon={<Save />} loading={busy} onClick={save}>
        保存
      </Button>
    </div>
  );
}

function CanvasPlan({ contracts, canPrice }: { contracts: Contract[]; canPrice: boolean }) {
  const openPrice = (c: Contract) => {
    const dialog = document.getElementById("canvasPriceDialog") as HTMLDialogElement | null;
    const host = document.getElementById("canvasPricing");
    if (!dialog || !host) return;
    document.getElementById("canvasPriceTitle")!.textContent = c.name + " · 画布开发中，仅试算";
    const box = document.createElement("div");
    host.replaceChildren(box);
    (document.getElementById("closeCanvasPrice") as HTMLButtonElement).onclick = () => dialog.close();
    dialog.onclose = () => host.replaceChildren();
    dialog.showModal();
    window.featurePricing(box, { appId: "canvas", featureId: c.featureId }, engineApi, esc);
  };
  const columns: Column<Contract>[] = [
    {
      key: "name",
      title: "能力 / ID",
      render: (c) => (
        <>
          <b>{c.name}</b>
          <small className="u6-sub hh-mono">{c.featureId}</small>
        </>
      ),
    },
    { key: "in", title: "输入", render: (c) => c.inputs.join("、") },
    { key: "out", title: "输出", render: (c) => c.outputs.join("、") },
    { key: "flags", title: "客户端要求", render: (c) => c.requiredClientFlags.join("、") },
    {
      key: "price",
      title: "模型来源 / 独立定价",
      render: (c) => (
        <>
          {c.priceSource ? <Chip size="sm">{c.priceSource}</Chip> : <span className="hh-muted">未接入</span>}
          {c.priceSource && canPrice && (
            <Button size="sm" variant="ghost" icon={<Calculator />} onClick={() => openPrice(c)} className="u6-mt">
              画布价格草稿
            </Button>
          )}
        </>
      ),
    },
  ];
  return (
    <Card padding="none" title="花花画布 · 预留" subtitle="暂无支持的客户端版本。开放前需发布应用，并由客户端声明该行全部能力。? 表示可选，| 表示任选其一。价格草稿仅供试算。">
      <Table columns={columns} rows={contracts} rowKey={(c) => c.featureId} minWidth={860} aria-label="画布能力" />
    </Card>
  );
}
