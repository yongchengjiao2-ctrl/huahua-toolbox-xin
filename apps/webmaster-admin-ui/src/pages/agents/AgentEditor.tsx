/* 编辑 Skill：名称、模型、价格、可用工具、正文。保存只改草稿，剪辑端要等发布 */
import { useEffect, useMemo, useState } from "react";
import { Copy, Rocket, Save, TriangleAlert } from "lucide-react";
import { Button, Checkbox, Chip, Drawer, Field, Input, Select, Switch, Textarea, useToast } from "@hh/ui";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { useConfirm } from "@/components/kit";
import "@/engines/feature-editor.js";
import { CheckList, useCheck } from "./Checks";
import { BASIS, FEATURE, HELPERS, bindModel, helperRule, loadCatalog, loadChannels, loadFlows, loadRoutes, priceExample, saveFlow, saveSkill, type AgentPage, type Flow, type Pricing, type SkillCatalog, type SkillRecord } from "./data";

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
interface Loaded {
  catalog: SkillCatalog;
  record: SkillRecord;
  flow: Flow | null;
  choices: Choice[];
  helpers: Record<string, Choice[]>;
}
type PriceUnit = "" | "call" | "free" | "minute";
const REQUIRED = "submit_plan";
const blank = (tools: string[]): SkillRecord => ({ id: "skill-" + crypto.randomUUID(), featureId: FEATURE, layer: "plan", name: "", summary: "", prompt: "", category: "剪辑", sort: 2000, enabled: true, selected: true, tools });
const pinned = (flow: Flow | null) => flow?.steps.find((s) => s.featureId === FEATURE)?.primary;
const bound = (flow: Flow | null, feature: string) => flow?.steps.find((s) => s.featureId === feature && s.enabled !== false)?.primary;

export function AgentEditor({ id, data, close, saved, publish, goChannels }: { id: string; data: AgentPage; close: () => void; saved: () => Promise<void>; publish?: () => void; goChannels: () => void }) {
  const toast = useToast();
  const [confirmNode, ask] = useConfirm();
  const lock = useCutLock();
  const [src, setSrc] = useState<Loaded | null>(null);
  const [error, setError] = useState("");
  const [draft, setDraft] = useState<SkillRecord | null>(null);
  const [model, setModel] = useState("");
  const [picks, setPicks] = useState<Record<string, string>>({});
  const [unit, setUnit] = useState<PriceUnit>("");
  const [amount, setAmount] = useState("");
  const [basis, setBasis] = useState<Pricing["basis"]>("output");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState("");
  const [checkId, setCheckId] = useState("");
  const check = useCheck(checkId);

  const load = async () => {
    const [catalog, flows, channels, routes] = await Promise.all([loadCatalog(), loadFlows(), loadChannels(), loadRoutes()]);
    const defaults = data.tools.filter((t) => t.readOnly && !t.film).map((t) => t.name);
    const record = id === "new" ? blank(defaults) : catalog.skills.find((s) => s.id === id && s.featureId === FEATURE);
    if (!record) throw new Error("没有找到这个 Skill，可能已被删除");
    const flow = (flows.items || []).find((f) => f.planId === record.id) || null;
    const choices = window.hhModelChoices(FEATURE, channels, routes) as unknown as Choice[];
    const helpers = Object.fromEntries(HELPERS.map((h) => [h.feature, window.hhModelChoices(h.feature, channels, routes) as unknown as Choice[]]));
    const now = pinned(flow);
    setSrc({ catalog, record, flow, choices, helpers });
    // 旧 Skill 没有工具字段时，按服务器给出的等效清单勾好
    setDraft({ ...record, tools: record.tools?.length ? record.tools : data.items.find((v) => v.id === record.id)?.tools || defaults, enabled: record.enabled && record.selected !== false });
    setModel(choices.find((c) => c.id === now?.routeId)?.id || "");
    setPicks(Object.fromEntries(HELPERS.map((h) => [h.feature, helpers[h.feature].find((c) => c.id === bound(flow, h.feature)?.routeId)?.id || ""])));
    const p = record.pricing;
    setUnit(p && p.unit !== "second" ? p.unit : id === "new" ? "call" : "");
    setAmount(p?.points ? String(p.points) : "");
    // 只有本来就按分钟的，存下的时长算法才有意义
    setBasis(p?.unit === "minute" ? p.basis : suggested?.basis || "output");
  };
  useEffect(() => {
    load().catch((e) => setError((e as Error).message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const status = data.items.find((v) => v.id === id);
  const suggested = status?.suggested;
  const crafts = useMemo(() => [...new Set(data.tools.map((t) => t.craft))], [data.tools]);
  const pricing: Pricing | undefined = unit === "" ? undefined : { unit, points: unit === "free" ? 0 : Number(amount), basis: unit === "minute" ? basis : src?.record.pricing?.basis || "input", rounding: src?.record.pricing?.rounding || "ceil" };
  const asked = HELPERS.filter((h) => draft?.tools?.includes(h.tool));
  const wanted = (h: (typeof HELPERS)[number]) => (asked.includes(h) ? picks[h.feature] || "" : "");
  const savedPick = (h: (typeof HELPERS)[number]) => src?.helpers[h.feature].find((c) => c.id === bound(src.flow, h.feature)?.routeId)?.id || "";
  const helpersChanged = !!src && HELPERS.some((h) => wanted(h) !== savedPick(h));
  const dirty =
    !!src &&
    !!draft &&
    (id === "new" ||
      JSON.stringify([draft.name, draft.summary, draft.prompt, draft.enabled, draft.tools]) !== JSON.stringify([src.record.name, src.record.summary, src.record.prompt, src.record.enabled && src.record.selected !== false, src.record.tools?.length ? src.record.tools : status?.tools]) ||
      JSON.stringify(pricing) !== JSON.stringify(src.record.pricing && { unit: src.record.pricing.unit, points: src.record.pricing.points, basis: src.record.pricing.basis, rounding: src.record.pricing.rounding }) ||
      model !== (src.choices.find((c) => c.id === pinned(src.flow)?.routeId)?.id || "") ||
      helpersChanged);

  const set = (v: Partial<SkillRecord>) => {
    setDone("");
    setDraft((d) => d && { ...d, ...v });
  };
  const toggle = (name: string, on: boolean) => set({ tools: data.tools.map((t) => t.name).filter((n) => (n === name ? on : draft?.tools?.includes(n))) });
  const issue = !draft ? "" : !draft.name.trim() ? "请填写名称" : !draft.prompt.trim() ? "请填写正文" : [...draft.prompt].length > 8000 ? "正文最多 8000 字" : !draft.tools?.some((t) => t !== REQUIRED) ? "请至少勾选一个可用工具" : unit && unit !== "free" && !(Number.isInteger(Number(amount)) && Number(amount) > 0 && Number(amount) <= 1000000) ? "价格请填 1 至 1000000 的整数积分" : "";

  const save = async (copy = false) => {
    if (!src || !draft || issue) return;
    setBusy(true);
    setError("");
    const target = copy ? { ...draft, id: "skill-" + crypto.randomUUID(), name: draft.name + " 副本" } : draft;
    let step = "Skill";
    try {
      let next = await saveSkill(src.catalog.rev, { ...target, skillId: target.id, name: target.name.trim(), description: target.summary, selected: target.enabled, pricing } as SkillRecord);
      // 从没发布过的，剪辑端不是「旧版」，是看不到
      const say = (text: string) => (status?.publishedVersion ? text : text.replace("剪辑端仍是旧版", "剪辑端还看不到"));
      let notice = say(next.notice || "已保存草稿，还没发布，剪辑端仍是旧版");
      const choice = src.choices.find((c) => c.id === model);
      const changed = choice && (copy || choice.id !== pinned(src.flow)?.routeId);
      if (choice && (changed || helpersChanged)) {
        step = "模型";
        const targetOf = async (c: Choice) => (c.binding ? (await bindModel(c.binding)).target : { routeId: c.id, accountId: c.accountId, supplierId: c.baseUrl, model: c.model });
        const primary = changed ? await targetOf(choice) : pinned(src.flow)!;
        const main = { id: "main", featureId: FEATURE, skillId: target.id, onFailure: "stop", primary };
        const old = src.flow;
        // 保留旧编辑器里设置的备选、参数等，只换主模型
        const steps = old?.steps.length ? old.steps.map((s) => (s.featureId === FEATURE ? { ...s, primary, inheritFrom: undefined, skillId: s.skillId === draft.id || !s.skillId ? target.id : s.skillId } : s)) : [main];
        for (const h of [...HELPERS].reverse()) {
          const pick = src.helpers[h.feature].find((c) => c.id === wanted(h));
          if (wanted(h) === savedPick(h) && !(copy && pick)) continue;
          // 放在对话之前，只在 Agent 要用时才调用
          const rest = steps.filter((s) => s.featureId !== h.feature);
          if (pick) {
            const rule = await helperRule(next, h);
            next = rule.catalog;
            rest.unshift({ id: h.feature === "cut.asr" ? "speech" : "sound", featureId: h.feature, skillId: rule.id, onFailure: "stop", primary: await targetOf(pick) });
          }
          steps.splice(0, steps.length, ...rest);
        }
        const flow = await saveFlow({ ...(old || {}), featureId: FEATURE, planId: target.id, revision: copy ? 0 : old?.revision || 0, steps } as Flow);
        notice = say(flow.notice || notice);
      }
      toast.show({ tone: "warning", title: "草稿已保存", description: notice });
      await saved();
      if (id === "new" || copy) return close();
      setDone(notice);
      await load();
    } catch (e) {
      const msg = (e as Error).message;
      setError(step === "模型" ? "正文和价格已保存，模型没有绑定：" + msg : msg);
      if (step === "模型") await saved().then(load).catch(() => undefined);
    } finally {
      setBusy(false);
    }
  };
  const leave = async () => {
    if (!dirty || busy || (await ask({ title: "放弃没保存的修改？", confirm: "放弃", tone: "danger" }))) close();
  };

  return (
    <>
      <Drawer
        open
        onClose={leave}
        width={760}
        title={id === "new" ? "新建 Skill" : `${lock ? "查看" : "编辑"}「${src?.record.name || status?.name || ""}」`}
        description={status?.publishedVersion ? `${lock ? "关闭前发布到" : "剪辑端正在用"}第 ${status.publishedVersion} 版，草稿是第 ${status.version} 版` : "还没有发布过"}
        footer={
          <>
            <span className="u6-grow hh-muted" role="status">
              {lock || issue || (dirty ? "有没保存的修改" : done)}
            </span>
            {id !== "new" && (
              <Button variant="ghost" icon={<Copy />} disabled={!!lock || busy || !!issue || !src} title={lock || undefined} onClick={() => save(true)}>
                另存为副本
              </Button>
            )}
            <Button variant="primary" icon={<Save />} loading={busy} disabled={!!lock || !src || !!issue || !dirty} title={lock || undefined} onClick={() => save()}>
              保存草稿
            </Button>
          </>
        }
      >
        {error && (
          <p className="u6-callout is-danger" role="alert">
            <TriangleAlert /> {error}
          </p>
        )}
        {done && !dirty && (
          <div className="ag-banner" role="status">
            <span>{done}</span>
            {publish && (
              <Button size="sm" variant="secondary" icon={<Rocket />} onClick={publish}>
                发布更新
              </Button>
            )}
          </div>
        )}
        {!draft || !src ? (
          !error && <p className="hh-muted">正在读取…</p>
        ) : (
          <div className="ag-form">
            <CutLockBanner />
            <fieldset className="ag-fields" disabled={!!lock}>
            <section>
              <div className="ag-two">
                <Field label="名称" required>
                  <Input value={draft.name} maxLength={60} onChange={(e) => set({ name: e.target.value })} />
                </Field>
                <Field label="说明" hint="剪辑端选 Skill 时显示">
                  <Input value={draft.summary} maxLength={120} onChange={(e) => set({ summary: e.target.value })} />
                </Field>
              </div>
              <Switch checked={draft.enabled} onChange={(v) => set({ enabled: v })} label="在剪辑端提供" description="关闭后要发布一次，剪辑端才会移除" />
            </section>
            <section>
              <h3>模型和价格</h3>
              <Field label="模型" hint="必须能看图，也能调用工具。没有合适的，先去「渠道、模型与成本」添加">
                <Select
                  value={model}
                  onChange={(v) => {
                    setDone("");
                    setModel(v);
                    // 第一次选模型时先填上默认价，免得漏填；填过的不动
                    if (!src.record.pricing && !pinned(src.flow) && unit === "") {
                      setUnit(suggested?.unit === "minute" ? "minute" : "call");
                      setAmount(String(suggested?.points || 2));
                    }
                  }}
                  placeholder={src.choices.length ? "选择模型" : "还没有可用的模型"}
                  options={src.choices.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}`, description: c.reason || undefined, disabled: !!c.reason }))}
                />
              </Field>
              {asked.map((h) => (
                <Field key={h.feature} label={h.label} hint={src.helpers[h.feature].some((c) => !c.reason) ? h.hint : h.missing}>
                  <Select
                    value={picks[h.feature] || ""}
                    onChange={(v) => {
                      setDone("");
                      setPicks((all) => ({ ...all, [h.feature]: v }));
                    }}
                    options={[{ value: "", label: h.none }, ...src.helpers[h.feature].map((c) => ({ value: c.id, label: `${c.display} · ${c.source}`, description: c.reason || undefined, disabled: !!c.reason }))]}
                  />
                </Field>
              ))}
              {!src.choices.some((c) => !c.reason) && (
                <div className="u6-row">
                  <Button size="sm" variant="secondary" onClick={goChannels}>
                    去添加渠道和模型
                  </Button>
                </div>
              )}
              <div className="ag-two">
                <Field label="收费方式" hint="按次是每次付固定价；按分钟是越长付得越多">
                  <Select
                    value={unit}
                    onChange={(v) => {
                      setDone("");
                      setUnit(v as PriceUnit);
                    }}
                    options={[
                      { value: "minute", label: "按分钟" },
                      { value: "call", label: "按次" },
                      { value: "free", label: "免费" },
                      { value: "", label: "跟随模型单价" },
                    ]}
                  />
                </Field>
                {(unit === "call" || unit === "minute") && (
                  <Field label="价格" required>
                    <Input
                      type="number"
                      min={1}
                      value={amount}
                      suffix={unit === "call" ? "积分/次" : "积分/分钟"}
                      onChange={(e) => {
                        setDone("");
                        setAmount(e.target.value);
                      }}
                    />
                  </Field>
                )}
              </div>
              {unit === "minute" && (
                <Field label="按哪个时长算" hint={basis === "output" ? "时间线上最后一段结束的时间" : "导入的视频加起来，图片、音乐、音效不算；没有视频就按时间线"}>
                  <Select
                    value={basis}
                    onChange={(v) => {
                      setDone("");
                      setBasis(v as Pricing["basis"]);
                    }}
                    options={[
                      { value: "output", label: BASIS.output },
                      { value: "input", label: BASIS.input },
                    ]}
                  />
                </Field>
              )}
              {unit === "minute" && Number(amount) > 0 && <p className="hh-muted ag-example">例：{priceExample(Number(amount), src.record.pricing?.rounding || "ceil")}</p>}
            </section>
            <section>
              <h3>可用工具</h3>
              <p className="hh-muted">没勾选的工具，正文里写了也用不了。会改动时间线的工具都要等用户确认计划后才执行。</p>
              <div>
                {crafts.map((craft) => (
                  <div className="ag-craft" key={craft}>
                    <b>{craft}</b>
                    <div>
                      {data.tools
                        .filter((t) => t.craft === craft)
                        .map((t) => (
                          <Checkbox key={t.name} checked={t.name === REQUIRED || !!draft.tools?.includes(t.name)} disabled={t.name === REQUIRED} onChange={(on) => toggle(t.name, on)} label={t.label} description={t.name === REQUIRED ? "必带" : t.readOnly ? "只读" : undefined} />
                        ))}
                    </div>
                  </div>
                ))}
              </div>
            </section>
            </fieldset>
            <section>
              <h3>正文</h3>
              <Textarea rows={16} value={draft.prompt} maxLength={8000} showCount readOnly={!!lock} onChange={(e) => set({ prompt: e.target.value })} aria-label="正文" />
            </section>
            <section>
              <div className="u6-row">
                <h3 className="u6-grow">检查</h3>
                <Button size="sm" variant="secondary" disabled={id === "new" || dirty || busy} title={dirty ? "先保存草稿" : undefined} onClick={() => setCheckId(checkId ? "" : id)}>
                  {checkId ? "收起" : "检查草稿"}
                </Button>
              </div>
              {checkId && !dirty && (check.error ? <p className="adm-error">{check.error}</p> : check.items ? <CheckList items={check.items} /> : <p className="hh-muted">正在检查…</p>)}
            </section>
            {draft.source && (
              <details className="u6-fold">
                <summary>
                  来源与许可 <Chip size="sm">{draft.license || "未填写"}</Chip>
                </summary>
                <p className="u6-wrap">
                  改写自 {draft.source.name}
                  {draft.source.url && (
                    <>
                      {" · "}
                      <a href={draft.source.url} target="_blank" rel="noopener noreferrer">
                        查看原文
                      </a>
                    </>
                  )}
                </p>
                <small className="u6-sub">
                  版本 {draft.source.revision || "未记录"} · SHA-256 {draft.source.sha256 || "未记录"}
                </small>
                {Object.values(data.licenses).map((text, i) => (
                  <pre key={i} className="u6-pre">
                    {text}
                  </pre>
                ))}
              </details>
            )}
          </div>
        )}
      </Drawer>
      {confirmNode}
    </>
  );
}
