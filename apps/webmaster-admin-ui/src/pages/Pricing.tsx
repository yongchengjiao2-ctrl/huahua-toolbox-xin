/* 价格中心：一页集中管所有价格。
 *  - 会员档位、积分套餐与会员商品：GET / PUT portal/admin/membership/catalog（保存即对新订单生效）
 *  - 工具收费规则：GET admin/entitlement/rules · PUT rules/batch（只提交改动项，与旧版相同）
 *  - 功能单价、剪辑方案报价：GET / PUT webmaster/feature-prices（保存为价格草稿，经配置发布后用于扣费）
 * 每次保存前都显示改价前后对比，并提示「已开始的任务按旧价格结算」。
 */
import { loadCatalog, priceText as skillPrice } from "./agents/data";
import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, ArrowRight, Coins, Crown, Eye, Layers, Package, Pencil, RefreshCw, Save, ShieldCheck } from "lucide-react";
import { Button, Card, Checkbox, Chip, Dialog, EmptyState, Field, IconButton, Input, Seg, Select, Switch, Table, useToast } from "@hh/ui";
import { api, finance } from "@/api/endpoints";
import type { CatalogPlan, CatalogProduct, EntitlementRule, FeatureItem, PriceConfig, PriceRule } from "@/api/types";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { PointsBillingCard } from "@/components/PointsBilling";
import { PageHeader } from "@/components/PageHeader";
import { parseFen, parseMicros } from "@/lib/billing";
import { points, yuan } from "@/lib/format";
import { request } from "@/api/client";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";

interface Change {
  label: string;
  before: string;
  after: string;
}
type Section = "billing" | "tiers" | "products" | "tools" | "scenes" | "features" | "schemes";

export function PricingPage() {
  const role = useAuth((s) => s.role);
  const [section, setSection] = useState<Section>("billing");
  const jump = (s: Section) => {
    setSection(s);
    document.getElementById("price-" + s)?.scrollIntoView({ behavior: "smooth", block: "start" });
  };
  return (
    <div className="adm-page">
      <PageHeader title="价格中心" subtitle="积分收费开关、会员档位、积分套餐、工具收费、功能单价、剪辑方案报价 · 改价前先看前后对比" />
      <div className="adm-scrollx">
        <Seg<Section>
          aria-label="跳到"
          value={section}
          onChange={jump}
          options={[
            { value: "billing", label: "积分收费" },
            { value: "tiers", label: "会员档位" },
            { value: "products", label: "积分套餐" },
            { value: "tools", label: "工具收费" },
            ...(role === "super" ? [{ value: "scenes" as const, label: "按次价格" }] : []),
            { value: "features", label: "功能单价" },
            { value: "schemes", label: "剪辑方案报价" },
          ]}
        />
      </div>
      <PointsBillingCard />
      <Catalog />
      {/* UI-06 追加 2：工具收费规则（admin/entitlement/rules）只对站长开放，岗位账号显示只读说明、不发请求 */}
      {role === "super" ? <Tools /> : <ToolsLocked />}
      {role === "super" && <ScenePrices />}
      <FeaturePrices />
    </div>
  );
}

/* ---------------- 改价确认 ---------------- */
function DiffDialog({ open, title, changes, note, busy, error, onClose, onConfirm }: { open: boolean; title: string; changes: Change[]; note?: string; busy: boolean; error: string; onClose: () => void; onConfirm: () => void }) {
  return (
    <Dialog
      open={open}
      onClose={() => !busy && onClose()}
      width={520}
      title={title}
      description={`${changes.length} 处改动`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            返回修改
          </Button>
          <Button variant="primary" loading={busy} onClick={onConfirm}>
            确认保存
          </Button>
        </>
      }
    >
      <table className="adm-diff">
        <thead>
          <tr>
            <th>项目</th>
            <th>改价前</th>
            <th>改价后</th>
          </tr>
        </thead>
        <tbody>
          {changes.map((c, i) => (
            <tr key={i}>
              <td>{c.label}</td>
              <td className="is-old">{c.before}</td>
              <td className="is-new">{c.after}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="adm-confirm__note">
        <AlertTriangle /> 已开始的任务按旧价格结算；已付款的订单不受影响。{note}
      </p>
      {error && (
        <p className="adm-error" role="alert">
          <AlertTriangle /> {error}
        </p>
      )}
    </Dialog>
  );
}

/* ---------------- 会员档位与套餐 ---------------- */
const TIER_ORDER = ["free", "pro_monthly", "pro_yearly", "studio_flagship"];
type PlanDraft = { price: string; days: string; points: string; discount: string };
type ProdDraft = { name: string; price: string; points: string; bonus: string; bonusYuan: string; days: string; badge: string; enabled: boolean };

function Catalog() {
  const toast = useToast();
  const bumpFinance = useApp((s) => s.bumpFinance);
  const [plans, setPlans] = useState<CatalogPlan[] | null>(null);
  const [products, setProducts] = useState<CatalogProduct[]>([]);
  const [pd, setPd] = useState<Record<string, PlanDraft>>({});
  const [rd, setRd] = useState<Record<string, ProdDraft>>({});
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState<"" | "plans" | "products">("");
  const [busy, setBusy] = useState(false);
  const [saveErr, setSaveErr] = useState("");

  const load = useCallback(async () => {
    setError("");
    try {
      const c = await api.catalog();
      const ps = [...c.plans].sort((a, b) => TIER_ORDER.indexOf(a.id) - TIER_ORDER.indexOf(b.id));
      setPlans(ps);
      setProducts(c.products);
      setPd(Object.fromEntries(ps.map((p) => [p.id, { price: (p.priceFen / 100).toString(), days: String(p.durationDays), points: String(p.grantPoints), discount: String(p.discountBps / 100) }])));
      setRd(
        Object.fromEntries(
          c.products.map((p) => [
            p.id,
            { name: p.name, price: (p.amountFen / 100).toString(), points: String(p.points || 0), bonus: String(p.bonusPoints || 0), bonusYuan: ((p.bonusFen || 0) / 100).toString(), days: String(p.durationDays || 0), badge: p.badge || "", enabled: p.enabled },
          ]),
        ),
      );
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  const planChanges = useMemo(() => {
    const out: Change[] = [];
    const next: CatalogPlan[] = [];
    let bad = "";
    for (const p of plans || []) {
      const d = pd[p.id];
      if (!d) continue;
      const fen = d.price.trim() === "0" ? 0 : parseFen(d.price);
      const days = Number(d.days);
      const pts = Number(d.points);
      const bps = Math.round(Number(d.discount) * 100);
      if (fen == null || !Number.isInteger(days) || days <= 0 || !Number.isInteger(pts) || pts < 0 || !(bps > 0 && bps <= 10000)) bad = `「${p.name}」的价格、天数、积分或折扣格式不对`;
      const n = { ...p, priceFen: fen ?? p.priceFen, durationDays: days, grantPoints: pts, discountBps: bps };
      if (n.priceFen !== p.priceFen) out.push({ label: `${p.name} · 价格`, before: yuan(p.priceFen, true), after: yuan(n.priceFen, true) });
      if (n.durationDays !== p.durationDays) out.push({ label: `${p.name} · 周期`, before: p.durationDays + " 天", after: n.durationDays + " 天" });
      if (n.grantPoints !== p.grantPoints) out.push({ label: `${p.name} · 发放积分`, before: String(p.grantPoints), after: String(n.grantPoints) });
      if (n.discountBps !== p.discountBps) out.push({ label: `${p.name} · AI 折扣`, before: p.discountBps / 100 + "%", after: n.discountBps / 100 + "%" });
      next.push(n);
    }
    return { out, next, bad };
  }, [plans, pd]);

  const prodChanges = useMemo(() => {
    const out: Change[] = [];
    let bad = "";
    const next = products.map((p) => {
      const d = rd[p.id];
      const fen = parseFen(d.price);
      const bonusFen = d.bonusYuan.trim() === "0" ? 0 : parseFen(d.bonusYuan);
      const n: CatalogProduct = { ...p, name: d.name.trim(), amountFen: fen ?? p.amountFen, points: Number(d.points), bonusPoints: Number(d.bonus), bonusFen: bonusFen ?? 0, durationDays: Number(d.days), badge: d.badge.trim(), enabled: d.enabled };
      if (!n.name || fen == null || !fen || bonusFen == null || ![n.points, n.bonusPoints, n.durationDays].every((v) => Number.isInteger(v) && v! >= 0)) bad = `「${p.name}」有字段格式不对：价格需大于 0，积分和天数为非负整数`;
      const add = (k: string, a: string, b: string) => a !== b && out.push({ label: `${p.name} · ${k}`, before: a, after: b });
      add("名称", p.name, n.name);
      add("价格", yuan(p.amountFen, true), yuan(n.amountFen, true));
      add("积分", String(p.points || 0), String(n.points));
      add("赠送积分", String(p.bonusPoints || 0), String(n.bonusPoints));
      add("赠金", yuan(p.bonusFen || 0, true), yuan(n.bonusFen || 0, true));
      add("有效天数", String(p.durationDays || 0), String(n.durationDays));
      add("标签", p.badge || "无", n.badge || "无");
      add("在售", p.enabled ? "在售" : "下架", n.enabled ? "在售" : "下架");
      return n;
    });
    return { out, next, bad };
  }, [products, rd]);

  const save = async () => {
    setBusy(true);
    setSaveErr("");
    try {
      await finance.saveCatalog(confirm === "plans" ? { plans: planChanges.next } : { products: prodChanges.next });
      toast.show({ tone: "success", title: confirm === "plans" ? "会员档位已保存" : "套餐已保存", description: "对之后的新订单生效" });
      setConfirm("");
      bumpFinance();
      await load();
    } catch (e) {
      setSaveErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const ask = (k: "plans" | "products") => {
    const c = k === "plans" ? planChanges : prodChanges;
    if (c.bad) return toast.show({ tone: "warning", title: c.bad });
    if (!c.out.length) return toast.show({ tone: "info", title: "没有改动" });
    setSaveErr("");
    setConfirm(k);
  };

  if (error)
    return (
      <Card>
        <EmptyState icon={<AlertTriangle />} tone="danger" title="档位与套餐读取失败" reason={error} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重试</Button>} />
      </Card>
    );
  const pi = (id: string, k: keyof PlanDraft, w = 90) => (
    <Input size="sm" mono inputMode="decimal" style={{ width: w }} value={pd[id]?.[k] ?? ""} onChange={(e) => setPd({ ...pd, [id]: { ...pd[id], [k]: e.target.value } })} aria-label={k} />
  );
  const ri = (id: string, k: Exclude<keyof ProdDraft, "enabled">, w = 80, mono = true) => (
    <Input size="sm" mono={mono} style={{ width: w }} value={rd[id]?.[k] ?? ""} onChange={(e) => setRd({ ...rd, [id]: { ...rd[id], [k]: e.target.value } })} aria-label={k} />
  );
  return (
    <>
      <Card
        id="price-tiers"
        padding="none"
        icon={<Crown />}
        title="会员档位"
        subtitle="首月免费 / 月度 / 年度 / 团队旗舰"
        actions={
          <Button size="sm" variant="secondary" icon={<Save />} disabled={!planChanges.out.length} onClick={() => ask("plans")}>
            保存改动{planChanges.out.length ? `（${planChanges.out.length}）` : ""}
          </Button>
        }
      >
        <Table<CatalogPlan>
          aria-label="会员档位"
          rows={plans || []}
          loading={!plans}
          rowKey={(p) => p.id}
          minWidth={720}
          columns={[
            { key: "name", title: "档位", render: (p) => <span title={p.id}>{p.name}</span> },
            { key: "price", title: "价格（元）", render: (p) => (p.id === "free" ? <Chip size="sm" tone="success">免费</Chip> : pi(p.id, "price")) },
            { key: "days", title: "周期（天）", render: (p) => pi(p.id, "days", 80) },
            { key: "points", title: "发放积分", render: (p) => pi(p.id, "points") },
            { key: "discount", title: "AI 折扣（%）", render: (p) => pi(p.id, "discount", 70) },
            { key: "now", title: "当前", muted: true, render: (p) => `${p.priceFen ? yuan(p.priceFen, true) + " / " + (p.durationDays >= 365 ? "年" : p.durationDays + " 天") : "免费"} · ${p.grantPoints} 积分` },
          ]}
        />
        <p className="adm-card-foot">档位价格是会员商品的参考价；用户实际下单买的是下面的会员商品。折扣按 AI 功能单价打折（100% 为不打折）。</p>
      </Card>
      <Card
        id="price-products"
        padding="none"
        icon={<Package />}
        title="积分套餐与会员商品"
        subtitle="含赠送积分与赠金 · 下架后用户看不到"
        actions={
          <Button size="sm" variant="secondary" icon={<Save />} disabled={!prodChanges.out.length} onClick={() => ask("products")}>
            保存改动{prodChanges.out.length ? `（${prodChanges.out.length}）` : ""}
          </Button>
        }
      >
        <Table<CatalogProduct>
          aria-label="积分套餐"
          rows={products}
          loading={!plans}
          rowKey={(p) => p.id}
          minWidth={1040}
          columns={[
            { key: "name", title: "名称", render: (p) => ri(p.id, "name", 200, false) },
            { key: "kind", title: "类型", render: (p) => <Chip size="sm" tone={p.kind === "membership" ? "info" : "accent"}>{p.kind === "membership" ? "会员" : "积分包"}</Chip> },
            { key: "price", title: "价格（元）", render: (p) => ri(p.id, "price") },
            { key: "points", title: "积分", render: (p) => ri(p.id, "points") },
            { key: "bonus", title: "赠送积分", render: (p) => ri(p.id, "bonus", 70) },
            { key: "bonusYuan", title: "赠金（元）", render: (p) => ri(p.id, "bonusYuan", 70) },
            { key: "days", title: "有效天数", render: (p) => ri(p.id, "days", 70) },
            { key: "badge", title: "标签", render: (p) => ri(p.id, "badge", 110, false) },
            { key: "on", title: "在售", render: (p) => <Switch size="sm" aria-label="在售" checked={rd[p.id]?.enabled} onChange={(v) => setRd({ ...rd, [p.id]: { ...rd[p.id], enabled: v } })} /> },
          ]}
        />
        <p className="adm-card-foot">赠送积分进入赠送部分，不计入收入；有效天数为 0 表示积分永久有效（会员商品为 0 时沿用档位周期）。</p>
      </Card>
      <DiffDialog
        open={!!confirm}
        title={confirm === "plans" ? "确认修改会员档位" : "确认修改套餐"}
        changes={confirm === "plans" ? planChanges.out : prodChanges.out}
        note="保存后立即对新订单生效。"
        busy={busy}
        error={saveErr}
        onClose={() => setConfirm("")}
        onConfirm={save}
      />
    </>
  );
}

/* ---------------- 工具收费规则 ---------------- */
const UNLOCK = [
  { value: "free_forever", label: "免费" },
  { value: "trial_then_paid", label: "试用后付费" },
  { value: "paid_only", label: "仅会员" },
];
const UNLOCK_LABEL: Record<string, string> = { free_forever: "免费", trial_then_paid: "试用后付费", paid_only: "仅会员", development: "开发中" };
/** 岗位账号（如财务）看到的工具收费区块：后端只对站长开放这组接口，所以不请求，写明原因与去处 */
function ToolsLocked() {
  return (
    <Card id="price-tools" padding="md" icon={<ShieldCheck />} title="工具收费规则" subtitle="需站长权限">
      <EmptyState
        icon={<ShieldCheck />}
        tone="warning"
        title="需站长权限"
        reason="工具收费规则（免费、试用后付费、仅会员）只对站长开放，财务岗位不能查看或修改。需要调整时请联系站长；会员档位、积分套餐与功能单价可在本页照常设置。"
        actions={<span className="hh-muted">接口：admin/entitlement/rules（仅站长）</span>}
      />
    </Card>
  );
}
function Tools() {
  const toast = useToast();
  const [rules, setRules] = useState<EntitlementRule[] | null>(null);
  const [draft, setDraft] = useState<Record<string, Partial<EntitlementRule>>>({});
  const [filter, setFilter] = useState("all");
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saveErr, setSaveErr] = useState("");
  const load = useCallback(() => {
    setError("");
    finance
      .entitlements()
      .then((r) => {
        setRules(r);
        setDraft({});
      })
      .catch((e) => setError((e as Error).message));
  }, []);
  useEffect(load, [load]);
  const cur = (r: EntitlementRule) => ({ ...r, ...draft[r.featureId] });
  const changes: Change[] = [];
  for (const r of rules || []) {
    const d = draft[r.featureId];
    if (!d) continue;
    if (d.unlockTier && d.unlockTier !== r.unlockTier) changes.push({ label: `${r.name} · 收费方式`, before: UNLOCK_LABEL[r.unlockTier] || r.unlockTier, after: UNLOCK_LABEL[d.unlockTier] || d.unlockTier });
    if (d.standaloneDownloadable !== undefined && d.standaloneDownloadable !== r.standaloneDownloadable) changes.push({ label: `${r.name} · 可单独下载`, before: r.standaloneDownloadable ? "是" : "否", after: d.standaloneDownloadable ? "是" : "否" });
  }
  const rows = (rules || []).filter((r) => filter === "all" || cur(r).unlockTier === filter);
  const save = async () => {
    setBusy(true);
    setSaveErr("");
    try {
      await finance.saveEntitlements(
        Object.keys(draft).map((id) => {
          const r = cur((rules || []).find((x) => x.featureId === id)!);
          return { featureId: id, unlockTier: r.unlockTier, standaloneDownloadable: !!r.standaloneDownloadable, cloudCoreProtected: !!r.cloudCoreProtected };
        }),
      );
      toast.show({ tone: "success", title: `已保存 ${Object.keys(draft).length} 项工具收费设置` });
      setConfirm(false);
      load();
    } catch (e) {
      setSaveErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card
      id="price-tools"
      padding="none"
      icon={<ShieldCheck />}
      title="工具收费规则"
      subtitle={rules ? `${rules.length} 个工具 · 决定免费、试用后付费还是仅会员可用` : "正在读取"}
      actions={
        <>
          <Seg
            size="sm"
            aria-label="按收费方式筛选"
            value={filter}
            onChange={setFilter}
            options={[{ value: "all", label: "全部" }, ...UNLOCK.map((u) => ({ ...u, count: (rules || []).filter((r) => cur(r).unlockTier === u.value).length }))]}
          />
          <Button size="sm" variant="secondary" icon={<Save />} disabled={!changes.length} onClick={() => (setSaveErr(""), setConfirm(true))}>
            保存改动{changes.length ? `（${changes.length}）` : ""}
          </Button>
        </>
      }
    >
      {error ? (
        <EmptyState icon={<AlertTriangle />} tone="danger" title="工具收费规则读取失败" reason={error} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重试</Button>} />
      ) : (
        <Table<EntitlementRule>
          aria-label="工具收费规则"
          rows={rows}
          loading={!rules}
          rowKey={(r) => r.featureId}
          maxHeight={420}
          minWidth={720}
          columns={[
            { key: "name", title: "工具", render: (r) => <span>{r.name}<small className="adm-cell-sub">{r.description}</small></span> },
            { key: "group", title: "分组", muted: true, render: (r) => r.group || "其他" },
            {
              key: "tier",
              title: "收费方式",
              render: (r) => (
                <Select
                  size="sm"
                  aria-label={`${r.name} 收费方式`}
                  value={cur(r).unlockTier}
                  onChange={(v) => setDraft({ ...draft, [r.featureId]: { ...draft[r.featureId], unlockTier: v } })}
                  options={UNLOCK_LABEL[r.unlockTier] && !UNLOCK.some((u) => u.value === r.unlockTier) ? [...UNLOCK, { value: r.unlockTier, label: UNLOCK_LABEL[r.unlockTier], disabled: true }] : UNLOCK}
                />
              ),
            },
            {
              key: "dl",
              title: "可单独下载",
              render: (r) => <Checkbox aria-label="可单独下载" checked={!!cur(r).standaloneDownloadable} onChange={(v) => setDraft({ ...draft, [r.featureId]: { ...draft[r.featureId], standaloneDownloadable: v } })} />,
            },
          ]}
          empty={<EmptyState size="sm" icon={<ShieldCheck />} title="这个收费方式下没有工具" reason="换一个筛选看看。" actions={<Button size="sm" variant="ghost" onClick={() => setFilter("all")}>看全部</Button>} />}
        />
      )}
      <DiffDialog open={confirm} title="确认修改工具收费" changes={changes} note="收费方式变化对用户下次打开工具时生效。" busy={busy} error={saveErr} onClose={() => setConfirm(false)} onConfirm={save} />
    </Card>
  );
}

/* ---------------- 工具箱按次价格 ---------------- */
interface ScenePrice {
  scene: string;
  label: string;
  category: string;
  points: number;
  defaultPoints: number;
  description?: string;
}
const SCENES = "/api/v1/admin/membership/scene-pricing";
/** 只列真的按这张表扣费的项目。画布生成另有定价，不在这里改 */
const SCENE_KEYS = ["ai_video_prereview", "ai_roughcut", "codex_mcp_edit", "tts_synth", "pet_llm_chat", "pet_voice_asr", "pet_voice_tts"];
function ScenePrices() {
  const toast = useToast();
  const [items, setItems] = useState<ScenePrice[] | null>(null);
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saveErr, setSaveErr] = useState("");
  const show = (list: ScenePrice[]) => setItems(SCENE_KEYS.flatMap((k) => list.find((x) => x.scene === k) ?? []));
  const load = useCallback(() => {
    setError("");
    request<{ items: ScenePrice[] }>(SCENES).then(
      (r) => (show(r.items), setDraft({})),
      (e) => setError((e as Error).message),
    );
  }, []);
  useEffect(load, [load]);
  const bad = (v: string) => !/^\d{1,7}$/.test(v) || Number(v) > 1_000_000;
  const edited = (items || []).filter((x) => draft[x.scene] !== undefined && draft[x.scene] !== String(x.points));
  const invalid = edited.some((x) => bad(draft[x.scene]));
  const text = (n: number) => (n ? `${n} 积分/次` : "免费");
  const save = async () => {
    setBusy(true);
    setSaveErr("");
    try {
      const r = await request<{ items: ScenePrice[] }>(SCENES, { method: "PUT", json: { pricing: Object.fromEntries(edited.map((x) => [x.scene, Number(draft[x.scene])])) } });
      show(r.items);
      setDraft({});
      setConfirm(false);
      toast.show({ tone: "success", title: "已保存，下一次使用就按新价格扣" });
    } catch (e) {
      setSaveErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card
      id="price-scenes"
      padding="none"
      icon={<Coins />}
      title="工具箱按次价格"
      subtitle="每次使用扣多少积分，会员再按档位打折。填 0 为免费"
      actions={
        <Button size="sm" variant="secondary" icon={<Save />} disabled={!edited.length || invalid} onClick={() => (setSaveErr(""), setConfirm(true))}>
          保存改动{edited.length ? `（${edited.length}）` : ""}
        </Button>
      }
    >
      {error ? (
        <EmptyState icon={<AlertTriangle />} tone="danger" title="按次价格读取失败" reason={error} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重试</Button>} />
      ) : (
        <Table<ScenePrice>
          aria-label="工具箱按次价格"
          rows={items || []}
          loading={!items}
          rowKey={(x) => x.scene}
          minWidth={560}
          columns={[
            { key: "name", title: "项目", render: (x) => <span>{x.label}<small className="adm-cell-sub">{x.description}</small></span> },
            { key: "def", title: "默认价", muted: true, render: (x) => text(x.defaultPoints) },
            {
              key: "price",
              title: "当前价",
              render: (x) => {
                const v = draft[x.scene] ?? String(x.points);
                return <Input mono inputMode="numeric" size="sm" aria-label={`${x.label} 每次积分`} aria-invalid={bad(v)} value={v} disabled={busy} onChange={(e) => setDraft({ ...draft, [x.scene]: e.target.value.trim() })} suffix="积分/次" />;
              },
            },
          ]}
        />
      )}
      {invalid && <p className="adm-card-foot adm-error" role="alert">请填 0 到 1000000 的整数。</p>}
      <DiffDialog open={confirm} title="确认修改按次价格" changes={edited.map((x) => ({ label: x.label, before: text(x.points), after: text(Number(draft[x.scene])) }))} note="保存后立即生效。" busy={busy} error={saveErr} onClose={() => setConfirm(false)} onConfirm={save} />
    </Card>
  );
}

/* ---------------- 功能单价与剪辑方案报价 ---------------- */
interface Priced {
  f: FeatureItem;
  c: PriceConfig | null;
  err?: string;
}
const DEFAULT_UNITS = ["次", "秒", "分钟", "千字", "张"];
function priceText(c: PriceConfig | null) {
  if (!c) return "读取失败";
  if (c.free) return "免费";
  const r = c.rule;
  if (r.baseMicros != null) return `${points(r.baseMicros)} 积分 / ${r.unit}`;
  const m = (c.models || []).find((x) => x.micros > 0);
  return m ? `沿用模型价 ${points(m.micros)} / ${m.unit}` : "未定价";
}
function FeaturePrices() {
  const lock = useCutLock();
  const { go } = useApp();
  const role = useAuth((s) => s.role);
  const [items, setItems] = useState<Priced[] | null>(null);
  const [error, setError] = useState("");
  const [edit, setEdit] = useState<Priced | null>(null);
  const load = useCallback(async () => {
    setError("");
    try {
      // UI-06 追加 2：应用登记（webmaster/applications）只对站长和发布岗位开放；其他岗位按旧版只看花花剪辑（旧版财务岗位也只读 features?appId=cut）
      const apps = role === "super" || role === "release" ? (await finance.applications()).filter((a) => a.status === "published") : [{ appId: "cut" }];
      const feats = (await Promise.all(apps.map((a) => finance.features(a.appId)))).flat().filter((f) => f.billing === "gateway" && !f.hidden);
      const cs = await Promise.all(feats.map((f) => finance.price(f.appId, f.featureId).then((c) => ({ f, c }), (e) => ({ f, c: null, err: (e as Error).message }))));
      setItems(cs);
    } catch (e) {
      setError((e as Error).message);
    }
  }, [role]);
  useEffect(() => {
    load();
  }, [load]);
  const priced = (items || []).filter((x) => x.c && priceText(x.c) !== "未定价").length;
  // Skill 自己定了价的，按它收费；读不到（岗位没有权限）时只显示上级价格
  const [own, setOwn] = useState<Record<string, string>>({});
  useEffect(() => {
    loadCatalog()
      .then((r) => setOwn(Object.fromEntries(r.skills.filter((s) => s.pricing).map((s) => [s.id, skillPrice({ pricing: s.pricing })]))))
      .catch(() => undefined);
  }, []);
  const schemes = (items || []).flatMap((x) => (x.c?.schemes || []).map((s) => ({ ...x, s })));
  return (
    <>
      <CutLockBanner>其他云端 AI 已关闭，下面的功能单价和剪辑方案报价只能查看；会员档位、积分套餐和工具收费照常。</CutLockBanner>
      <Card
        id="price-features"
        padding="none"
        icon={<Coins />}
        title="功能单价"
        subtitle={items ? `AI 功能 ${priced}/${items.length} 项已定价 · 保存为价格草稿，配置发布后用于扣费${role === "super" || role === "release" ? "" : " · 只列花花剪辑（其他应用的登记需站长权限）"}` : "正在读取"}
        actions={<IconButton size="sm" label="刷新" icon={<RefreshCw />} variant="secondary" onClick={load} />}
      >
        {error ? (
          <EmptyState icon={<AlertTriangle />} tone="danger" title="功能单价读取失败" reason={error} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重试</Button>} />
        ) : (
          <Table<Priced>
            aria-label="功能单价"
            rows={items || []}
            loading={!items}
            rowKey={(x) => x.f.appId + x.f.featureId}
            minWidth={760}
            onRowClick={(x) => x.c && setEdit(x)}
            columns={[
              { key: "name", title: "功能", render: (x) => <span title={x.f.featureId}>{x.f.name}</span> },
              { key: "price", title: "单价", render: (x) => <span className={priceText(x.c) === "未定价" ? "hh-text--warning" : undefined}>{priceText(x.c)}</span> },
              { key: "over", title: "覆盖价", muted: true, render: (x) => (x.c ? `方案 ${Object.keys(x.c.rule.schemeMicros || {}).length} · 模型 ${Object.keys(x.c.rule.serviceMicros || {}).length} · 会员 ${Object.keys(x.c.rule.memberMicros || {}).length}` : x.err) },
              { key: "promo", title: "活动价", muted: true, render: (x) => (x.c?.rule.promotion ? `${points(x.c.rule.promotion.micros)} 积分` : "无") },
              { key: "tier", title: "工具权限", render: (x) => (x.c ? UNLOCK_LABEL[x.c.toolTier] || x.c.toolTier : "") },
              { key: "rev", title: "草稿版本", mono: true, align: "right", render: (x) => (x.c ? "v" + x.c.rule.revision : "") },
              { key: "edit", title: "", align: "right", render: (x) => x.c && <IconButton size="sm" label={`${lock ? "查看" : "编辑"} ${x.f.name} 单价`} icon={lock ? <Eye /> : <Pencil />} onClick={(e) => (e.stopPropagation(), setEdit(x))} /> },
            ]}
            empty={<EmptyState size="sm" icon={<Coins />} title="没有需要定价的 AI 功能" reason="已发布应用里没有走网关计费的功能。功能目录在「功能与剪辑方案」管理。" actions={<Button size="sm" variant="ghost" onClick={() => go("features")}>打开功能与剪辑方案</Button>} />}
          />
        )}
        <p className="adm-card-foot">
          留空沿用上级价格：方案价 → 模型价 → 功能基础价。价格保存后是草稿，需要在配置发布中心发布。
          <Button size="sm" variant="ghost" iconRight={<ArrowRight />} onClick={() => go("system")}>
            {lock ? "查看发布记录" : "去配置发布"}
          </Button>
        </p>
      </Card>
      <Card id="price-schemes" padding="none" icon={<Layers />} title="剪辑方案报价" subtitle={items ? `${schemes.length} 个方案 · 方案价优先于模型价和功能基础价` : "正在读取"}>
        <Table
          aria-label="剪辑方案报价"
          rows={schemes}
          loading={!items}
          rowKey={(x) => x.f.featureId + x.s.id}
          minWidth={640}
          onRowClick={(x) => setEdit(x)}
          columns={[
            { key: "f", title: "功能", render: (x) => x.f.name },
            { key: "s", title: "方案", render: (x) => <span title={x.s.id}>{x.s.name}{!x.s.enabled && <small className="adm-cell-sub">已停用</small>}</span> },
            {
              key: "p",
              title: "方案价",
              render: (x) => {
                const v = x.c?.rule.schemeMicros?.[x.s.id];
                return v != null ? `${points(v)} 积分 / ${x.c!.rule.unit}` : own[x.s.id] ? <span>{own[x.s.id]}<small className="adm-cell-sub">在 Skill 里设的价格</small></span> : <span className="hh-muted">{priceText(x.c).startsWith("沿用") ? priceText(x.c) : `沿用 ${priceText(x.c)}`}</span>;
              },
            },
            { key: "e", title: "", align: "right", render: (x) => <IconButton size="sm" label={`${lock ? "查看" : "编辑"} ${x.s.name} 报价`} icon={lock ? <Eye /> : <Pencil />} onClick={(e) => (e.stopPropagation(), setEdit(x))} /> },
          ]}
          empty={
            <EmptyState
              size="sm"
              icon={<Layers />}
              title="还没有可报价的剪辑方案"
              reason="方案（Skill）绑定到剪辑 AI 功能后，才能在这里单独报价；没有方案时按模型价或功能基础价计费。"
              actions={<Button size="sm" variant="ghost" onClick={() => go("features")}>去功能与剪辑方案</Button>}
            />
          }
        />
      </Card>
      {edit?.c && <PriceEditor item={edit as Priced & { c: PriceConfig }} onClose={() => setEdit(null)} onSaved={load} />}
    </>
  );
}

function PriceEditor({ item, onClose, onSaved }: { item: Priced & { c: PriceConfig }; onClose: () => void; onSaved: () => void }) {
  const lock = useCutLock();
  const toast = useToast();
  const { c, f } = item;
  const r = c.rule;
  const pts = (v: number | null | undefined) => (v == null ? "" : String(v / 1e6));
  const units = [...new Set([r.unit, ...(c.models || []).map((m) => m.unit), ...DEFAULT_UNITS])].filter(Boolean);
  const [unit, setUnit] = useState(r.unit);
  const [base, setBase] = useState(pts(r.baseMicros));
  const [sch, setSch] = useState<Record<string, string>>(Object.fromEntries((c.schemes || []).map((s) => [s.id, pts(r.schemeMicros?.[s.id])])));
  const [mem, setMem] = useState<Record<string, string>>(Object.fromEntries(c.plans.filter((p) => p.id !== "free").map((p) => [p.id, pts(r.memberMicros?.[p.id])])));
  const [step, setStep] = useState<"form" | "confirm">("form");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const build = (): { rule: PriceRule; changes: Change[] } | string => {
    const m = (t: string) => (t.trim() === "" ? null : parseMicros(t));
    const b = m(base);
    if (base.trim() && b == null && base.trim() !== "0") return "基础价是非负积分，最多六位小数";
    const map = (src: Record<string, string>) => {
      const o: Record<string, number> = {};
      for (const [k, v] of Object.entries(src)) {
        if (!v.trim()) continue;
        const x = v.trim() === "0" ? 0 : m(v);
        if (x == null) throw new Error("覆盖价是非负积分，最多六位小数");
        o[k] = x;
      }
      return o;
    };
    let schemeMicros: Record<string, number>, memberMicros: Record<string, number>;
    try {
      schemeMicros = map(sch);
      memberMicros = map(mem);
    } catch (e) {
      return (e as Error).message;
    }
    const baseMicros = base.trim() === "0" ? 0 : b;
    const rule: PriceRule = { ...r, unit, baseMicros, schemeMicros, memberMicros };
    const changes: Change[] = [];
    const show = (v: number | null | undefined) => (v == null ? "沿用上级" : `${points(v)} 积分 / ${unit}`);
    if (unit !== r.unit) changes.push({ label: "计价单位", before: r.unit, after: unit });
    if (baseMicros !== r.baseMicros) changes.push({ label: "功能基础价", before: show(r.baseMicros), after: show(baseMicros) });
    for (const s of c.schemes || []) if ((schemeMicros[s.id] ?? null) !== (r.schemeMicros?.[s.id] ?? null)) changes.push({ label: `方案 · ${s.name}`, before: show(r.schemeMicros?.[s.id]), after: show(schemeMicros[s.id]) });
    for (const p of c.plans) if (p.id !== "free" && (memberMicros[p.id] ?? null) !== (r.memberMicros?.[p.id] ?? null)) changes.push({ label: `会员价 · ${p.name}`, before: show(r.memberMicros?.[p.id]), after: show(memberMicros[p.id]) });
    return { rule, changes };
  };
  const built = step === "confirm" ? build() : null;
  const next = () => {
    const x = build();
    if (typeof x === "string") return setErr(x);
    if (!x.changes.length) return setErr("没有改动");
    setErr("");
    setStep("confirm");
  };
  const save = async () => {
    const x = build();
    if (typeof x === "string") return setErr(x);
    setBusy(true);
    try {
      const res = await finance.savePrice(x.rule);
      toast.show({ tone: "success", title: `${f.name} 价格草稿已保存`, description: `草稿版本 v${res.revision} · 配置发布后用于扣费` });
      onSaved();
      onClose();
    } catch (e) {
      setErr((e as Error).message);
      setStep("form");
    } finally {
      setBusy(false);
    }
  };
  if (step === "confirm" && built && typeof built !== "string")
    return (
      <DiffDialog open title={`确认修改 · ${f.name}`} changes={built.changes} note="保存为价格草稿，配置发布后才用于新任务的报价。" busy={busy} error={err} onClose={() => setStep("form")} onConfirm={save} />
    );
  return (
    <Dialog
      open
      onClose={() => !busy && onClose()}
      width={520}
      title={`${lock ? "查看单价" : "编辑单价"} · ${f.name}`}
      description={`${f.featureId} · 草稿 v${r.revision} · 当前 ${priceText(c)}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {lock ? "关闭" : "取消"}
          </Button>
          <Button variant="primary" onClick={next} disabled={!!lock || c.free} title={lock || undefined}>
            下一步：看对比
          </Button>
        </>
      }
    >
      {c.free ? (
        <p className="adm-confirm__note">这个功能是免费项目：固定 0 积分，不冻结也不扣费。要收费，先在上面的工具收费规则里改。</p>
      ) : (
        <fieldset className="adm-form u6-plain" disabled={!!lock}>
          <Field label="计价单位" hint="切换单位并保存会移除不匹配的模型覆盖价">
            <Select aria-label="计价单位" value={unit} onChange={setUnit} options={units.map((u) => ({ value: u, label: u }))} />
          </Field>
          <Field label="功能基础价" hint="留空沿用模型价；填 0 表示整项免费">
            <Input mono inputMode="decimal" value={base} onChange={(e) => setBase(e.target.value)} suffix={`积分 / ${unit}`} placeholder="沿用上级" />
          </Field>
          {(c.schemes || []).length > 0 && <h4 className="adm-subtitle">剪辑方案报价</h4>}
          {(c.schemes || []).map((s) => (
            <Field key={s.id} label={s.name}>
              <Input mono inputMode="decimal" value={sch[s.id] || ""} onChange={(e) => setSch({ ...sch, [s.id]: e.target.value })} suffix={`积分 / ${unit}`} placeholder="沿用功能价" />
            </Field>
          ))}
          <h4 className="adm-subtitle">会员固定价（替代档位折扣，可留空）</h4>
          {c.plans
            .filter((p) => p.id !== "free")
            .map((p) => (
              <Field key={p.id} label={`${p.name} · 档位折扣 ${p.discountBps / 100}%`}>
                <Input mono inputMode="decimal" value={mem[p.id] || ""} onChange={(e) => setMem({ ...mem, [p.id]: e.target.value })} suffix={`积分 / ${unit}`} placeholder="按档位折扣" />
              </Field>
            ))}
          {r.promotion && (
            <p className="adm-confirm__note">
              活动价 {points(r.promotion.micros)} 积分（与会员价取低）保持不变；要改活动价请到「功能与剪辑方案」。
            </p>
          )}
          {err && (
            <p className="adm-error" role="alert">
              <AlertTriangle /> {err}
            </p>
          )}
        </fieldset>
      )}
    </Dialog>
  );
}
