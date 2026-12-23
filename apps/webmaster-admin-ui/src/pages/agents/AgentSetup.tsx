/* 第一次使用：给还没选模型的 Skill 一次选好模型和价格。之后各自在「编辑」里改 */
import { useEffect, useState } from "react";
import { TriangleAlert } from "lucide-react";
import { Button, Dialog, Field, Input, Select, useToast } from "@hh/ui";
import "@/engines/feature-editor.js";
import { FEATURE, bindModel, loadCatalog, loadChannels, loadFlows, loadRoutes, saveFlow, saveSkill, type AgentSkill, type Flow, type SkillRecord } from "./data";

const SPEECH = "cut.asr";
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
const targetOf = async (c: Choice) => (c.binding ? (await bindModel(c.binding)).target : { routeId: c.id, accountId: c.accountId, supplierId: c.baseUrl, model: c.model });

export function AgentSetup({ items, close, saved, goChannels }: { items: AgentSkill[]; close: () => void; saved: () => Promise<void>; goChannels: () => void }) {
  const toast = useToast();
  const [choices, setChoices] = useState<{ main: Choice[]; ear: Choice[] } | null>(null);
  const [model, setModel] = useState("");
  const [listener, setListener] = useState("");
  const [points, setPoints] = useState("2");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    Promise.all([loadChannels(), loadRoutes()])
      .then(([channels, routes]) => setChoices({ main: window.hhModelChoices(FEATURE, channels, routes) as unknown as Choice[], ear: window.hhModelChoices(SPEECH, channels, routes) as unknown as Choice[] }))
      .catch((e) => setError((e as Error).message));
  }, []);
  const usable = (choices?.main || []).filter((c) => !c.reason);
  const ears = (choices?.ear || []).filter((c) => !c.reason);
  const price = Number(points);
  const ready = !!model && Number.isInteger(price) && price > 0 && price <= 1000000;

  const save = async () => {
    const choice = usable.find((c) => c.id === model);
    if (!choice || !ready) return;
    const ear = ears.find((c) => c.id === listener);
    setError("");
    let done = 0;
    try {
      setBusy("正在绑定模型…");
      const primary = await targetOf(choice);
      const heard = ear && (await targetOf(ear));
      let catalog = await loadCatalog();
      const flows = (await loadFlows()).items || [];
      let speechSkill = catalog.skills.find((s) => s.featureId === SPEECH && s.enabled)?.id;
      if (heard && !speechSkill) {
        const name = "逐句识别";
        const summary = "给 Agent 读台词用";
        catalog = await saveSkill(catalog.rev, { id: "speech-lines", skillId: "speech-lines", featureId: SPEECH, layer: "plan", name, summary, description: summary, prompt: "准确转写，保留原话和标点。", category: "剪辑", sort: 2100, enabled: true, selected: false } as SkillRecord);
        speechSkill = "speech-lines";
      }
      for (const item of items) {
        const record = catalog.skills.find((s) => s.id === item.id && s.featureId === FEATURE);
        if (!record) continue;
        setBusy(`正在保存「${item.name}」…`);
        catalog = await saveSkill(catalog.rev, { ...record, skillId: record.id, description: record.summary, enabled: true, selected: true, pricing: { unit: "call", points: price, basis: "input", rounding: "ceil" } } as SkillRecord);
        const steps = [{ id: "main", featureId: FEATURE, skillId: item.id, onFailure: "stop", primary }];
        if (heard && speechSkill && item.tools.includes("get_transcript")) steps.unshift({ id: "speech", featureId: SPEECH, skillId: speechSkill, onFailure: "stop", primary: heard });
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
      width={520}
      title={`一次设好 ${items.length} 个 Skill`}
      description={items.map((v) => v.name).join("、")}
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
            <Field label="模型" required hint="必须能看图，也能调用工具">
              <Select value={model} onChange={setModel} placeholder={choices ? "选择模型" : "正在读取…"} options={usable.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}` }))} />
            </Field>
            <Field label="识别台词（可选）" hint={ears.length ? "素材没有逐字稿时用它识别，费用由你承担" : "还没有语音识别模型。不选也能用，只是 Agent 读不到台词"}>
              <Select value={listener} onChange={setListener} options={[{ value: "", label: "不识别" }, ...ears.map((c) => ({ value: c.id, label: `${c.display} · ${c.source}` }))]} />
            </Field>
            <Field label="价格" required hint="用户每次付的积分。计划执行完并保存才扣，取消和失败都退">
              <Input type="number" min={1} value={points} suffix="积分/次" onChange={(e) => setPoints(e.target.value)} />
            </Field>
          </>
        )}
      </div>
    </Dialog>
  );
}
