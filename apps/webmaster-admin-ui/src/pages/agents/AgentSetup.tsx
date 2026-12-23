/* 第一次使用：给还没选模型的 Skill 一次选好模型和价格。之后各自在「编辑」里改 */
import { useEffect, useState } from "react";
import { TriangleAlert } from "lucide-react";
import { Button, Dialog, Field, Input, Select, useToast } from "@hh/ui";
import "@/engines/feature-editor.js";
import { BASIS, FEATURE, HELPERS, bindModel, helperRule, loadCatalog, loadChannels, loadFlows, loadRoutes, priceExample, saveFlow, saveSkill, type AgentSkill, type Flow, type FlowStep, type Pricing, type SkillRecord } from "./data";

interface Choice {
  id: string;
  model: string;
  display: string;
  source: string;
  reason: string;
  accountId: string;
  baseUrl: string;
  binding?: unknown;
}
type Row = { unit: "minute" | "call" | "free"; points: string };
/** 定过价的先显示现在的价，没定过的用默认价 */
const shown = (v: AgentSkill): Row => {
  const p = v.pricing || v.suggested;
  return p && p.unit !== "second" ? { unit: p.unit, points: String(p.points || "") } : { unit: "minute", points: "2" };
};
const basisOf = (v: AgentSkill): Pricing["basis"] => (v.pricing?.unit === "minute" ? v.pricing : v.suggested)?.basis || "output";
const valid = (r: Row) => r.unit === "free" || (Number.isInteger(Number(r.points)) && Number(r.points) > 0 && Number(r.points) <= 1000000);
/** 没有动过的价格原样带回，不改时长算法和取整方式 */
const priceOf = (v: AgentSkill, r: Row): Pricing => {
  const old = shown(v);
  if (v.pricing && old.unit === r.unit && old.points === r.points) return v.pricing;
  return { unit: r.unit, points: r.unit === "free" ? 0 : Number(r.points), basis: basisOf(v), rounding: v.pricing?.rounding || "ceil" };
};
const targetOf = async (c: Choice) => (c.binding ? (await bindModel(c.binding)).target : { routeId: c.id, accountId: c.accountId, supplierId: c.baseUrl, model: c.model });

export function AgentSetup({ items, close, saved, goChannels }: { items: AgentSkill[]; close: () => void; saved: () => Promise<void>; goChannels: () => void }) {
  const toast = useToast();
  const [choices, setChoices] = useState<Record<string, Choice[]> | null>(null);
  const [blind, setBlind] = useState<Choice[]>([]);
  const [model, setModel] = useState("");
  const [helpers, setHelpers] = useState<Record<string, string>>({});
  const [prices, setPrices] = useState<Record<string, Row>>(() => Object.fromEntries(items.map((v) => [v.id, shown(v)])));
  const setPrice = (id: string, v: Partial<Row>) => setPrices((all) => ({ ...all, [id]: { ...all[id], ...v } }));
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    Promise.all([loadChannels(), loadRoutes()])
      .then(([channels, routes]) => {
        setBlind((window.hhModelChoices(FEATURE, channels, routes) as unknown as Choice[]).filter((c) => c.reason.startsWith("测过不能看图")));
        setChoices(Object.fromEntries([FEATURE, ...HELPERS.map((h) => h.feature)].map((f) => [f, (window.hhModelChoices(f, channels, routes) as unknown as Choice[]).filter((c) => !c.reason)])));
      })
      .catch((e) => setError((e as Error).message));
  }, []);
  const usable = choices?.[FEATURE] || [];
  // 只问这几个 Skill 用得上的
  const asked = HELPERS.filter((h) => items.some((v) => v.tools.includes(h.tool)));
  const ready = !!model && items.every((v) => valid(prices[v.id]));

  const save = async () => {
    const choice = usable.find((c) => c.id === model);
    if (!choice || !ready) return;
    setError("");
    let done = 0;
    try {
      setBusy("正在绑定模型…");
      const primary = await targetOf(choice);
      let catalog = await loadCatalog();
      const flows = (await loadFlows()).items || [];
      const extra: { tool: string; step: FlowStep }[] = [];
      for (const h of asked) {
        const pick = choices?.[h.feature]?.find((c) => c.id === helpers[h.feature]);
        if (!pick) continue;
        const target = await targetOf(pick);
        const rule = await helperRule(catalog, h);
        catalog = rule.catalog;
        extra.push({ tool: h.tool, step: { id: h.feature === "cut.asr" ? "speech" : "sound", featureId: h.feature, skillId: rule.id, onFailure: "stop", primary: target } });
      }
      for (const item of items) {
        const record = catalog.skills.find((s) => s.id === item.id && s.featureId === FEATURE);
        if (!record) continue;
        setBusy(`正在保存「${item.name}」…`);
        catalog = await saveSkill(catalog.rev, { ...record, skillId: record.id, description: record.summary, enabled: true, selected: true, pricing: priceOf(item, prices[item.id]) } as SkillRecord);
        const steps: FlowStep[] = [...extra.filter((x) => item.tools.includes(x.tool)).map((x) => x.step), { id: "main", featureId: FEATURE, skillId: item.id, onFailure: "stop", primary }];
        await saveFlow({ featureId: FEATURE, planId: item.id, revision: flows.find((f) => f.planId === item.id)?.revision || 0, steps } as Flow);
        done++;
      }
      toast.show({ tone: "success", title: `${done} 个 Skill 已设好`, description: "还没发布，剪辑端看不到。接着点「发布更新」" });
      await saved();
      close();
    } catch (e) {
      setError((done ? `已设好 ${done} 个，剩下的没有保存：` : "没有保存：") + (e as Error).message);
      await saved().catch(() => undefined);
    } finally {
      setBusy("");
    }
  };

  return (
    <Dialog
      open
      onClose={() => !busy && close()}
      width={640}
      title={items.length > 1 ? `一次设好 ${items.length} 个 Skill` : `设好「${items[0]?.name}」`}
      description={items.length > 1 ? "选一次模型，每个 Skill 各自定价" : "选模型、定价格，之后还能改"}
      footer={
        <>
          <span className="u6-grow hh-muted" role="status">
            {busy}
          </span>
          <Button variant="ghost" onClick={close} disabled={!!busy}>
            取消
          </Button>
          <Button variant="primary" loading={!!busy} disabled={!ready} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      <div className="ag-form">
        {error && (
          <p className="u6-callout is-danger" role="alert">
            <TriangleAlert /> {error}
          </p>
        )}
        {choices && !usable.length ? (
          <div className="ag-setup-none">
            <p>还没有能用的对话模型。先添加一个渠道，填上密钥和模型名称，再回到这里。</p>
            <Button variant="secondary" onClick={goChannels}>
              去添加渠道和模型
            </Button>
          </div>
        ) : (
          <>
            <Field label="模型" required hint="必须能看图，最好也能调用工具。在渠道页点模型旁边的「测试」就知道">
              <Select value={model} onChange={setModel} placeholder={choices ? "选择模型" : "正在读取…"} options={[...usable.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}` })), ...blind.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}`, description: c.reason, disabled: true }))]} />
            </Field>
            {asked.map((h) => {
              const list = choices?.[h.feature] || [];
              return (
                <Field key={h.feature} label={h.label} hint={!choices || list.length ? h.hint : h.missing}>
                  <Select value={helpers[h.feature] || ""} onChange={(v) => setHelpers((all) => ({ ...all, [h.feature]: v }))} options={[{ value: "", label: h.none }, ...list.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}` }))]} />
                </Field>
              );
            })}
            <div className="ag-prices" role="group" aria-label="每个 Skill 的价格">
              <h3>价格</h3>
              <p className="hh-muted">计划执行完并保存才扣，取消和失败都退。不足一分钟按一分钟算，例：每分钟 2 积分，{priceExample(2, "ceil")}。</p>
              {items.map((v) => {
                const row = prices[v.id];
                return (
                  <div className="ag-price" key={v.id}>
                    <div>
                      <b>{v.name}</b>
                      <small>{row.unit === "minute" ? BASIS[basisOf(v)] : row.unit === "call" ? "每次固定价，和时长无关" : "不收积分"}</small>
                    </div>
                    {row.unit !== "free" && <Input type="number" min={1} value={row.points} suffix="积分" aria-label={`${v.name}的价格`} aria-invalid={!valid(row)} onChange={(e) => setPrice(v.id, { points: e.target.value })} />}
                    <Select
                      value={row.unit}
                      onChange={(unit) => setPrice(v.id, { unit: unit as Row["unit"] })}
                      aria-label={`${v.name}的收费方式`}
                      options={[{ value: "minute", label: "按分钟" }, { value: "call", label: "按次" }, ...(v.pricing?.unit === "free" ? [{ value: "free", label: "免费" }] : [])]}
                    />
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>
    </Dialog>
  );
}
