import { useState } from "react";
import { Button, Card, Input, useToast } from "@hh/ui";
import { Coins } from "lucide-react";
import { request } from "@/api/client";
import { filmSkills, estimateFilmFee, type DialogFees, type FilmFee, type FilmId } from "../../../../packages/dialog-skills";

type Entry = { rate: string; description: string };
const fromFee = (fee?: FilmFee): Entry => ({
  rate: fee?.pointsPerMinute ? String(fee.pointsPerMinute) : "",
  description: fee?.description ?? "",
});
const toFee = (entry: Entry): FilmFee => ({ pointsPerMinute: Number(entry.rate), description: entry.description });
const validRate = (value: string) => !value || /^(?:\d+(?:\.\d{0,6})?|\.\d{1,6})$/.test(value) && Number(value) > 0 && Number(value) <= 100000;

export function SkillPricing({ rev, fees, saved }: { rev: number; fees?: DialogFees; saved: (next: unknown) => void }) {
  const initial = { comic: fromFee(fees?.comic), commerce: fromFee(fees?.commerce) };
  const [form, update] = useState(initial);
  const [seconds, setSeconds] = useState("90");
  const [saving, save] = useState(false);
  const [failure, setFailure] = useState("");
  const toast = useToast();
  const draft: DialogFees = { comic: toFee(form.comic), commerce: toFee(form.commerce) };
  const dirty = filmSkills.some(({ id }) => Number(form[id].rate) !== Number(initial[id].rate) || form[id].description !== initial[id].description);
  const canSave = dirty && filmSkills.every(({ id }) => validRate(form[id].rate));
  const change = (key: FilmId, values: Partial<Entry>) => {
    setFailure("");
    update(prior => ({ ...prior, [key]: { ...prior[key], ...values } }));
  };
  async function commit() {
    if (saving || !canSave) return;
    save(true);
    try {
      const next = await request("/api/v1/cut/admin/dialog", { method: "PUT", json: { rev, fees: draft } });
      toast.show({ tone: "success", title: "已保存 Skill 价格，目前只用于报价，不扣积分" });
      saved(next);
    } catch (err) { setFailure((err as Error).message); }
    finally { save(false); }
  }
  return <Card padding="md" title="一键成片定价" icon={<Coins />}
    actions={<Button variant="primary" disabled={saving || !canSave} onClick={() => void commit()}>保存 Skill 价格</Button>}>
    <div className="dialog-fees">
      <div className="dialog-fee-intro">
        <p className="hh-muted">每个 Skill 单独定价。选中片段时按片段总时长计算，未选时按主轨片段总时长计算。<br />
          提交前按秒折算，空隙和其他轨道不计入。目前只显示报价，实扣 0 积分，保存价格不会开启扣费。</p>
        <label>试算时长（秒）<Input type="number" min={0} step="any" value={seconds} onChange={e => setSeconds(e.target.value)} /></label>
      </div>
      <div className="dialog-fee-grid">
        {filmSkills.map(skill => {
          const item = form[skill.id];
          const preview = estimateFilmFee(draft, skill.id, Math.round(Number(seconds) * 1e6));
          return <section key={skill.id} aria-label={skill.name + "定价"}>
            <strong>{skill.name}</strong>
            <label>每分钟积分<Input inputMode="decimal" value={item.rate} disabled={saving} aria-invalid={!validRate(item.rate)}
              maxLength={16} placeholder="留空表示未定价" onChange={e => change(skill.id, { rate: e.target.value.trim() })} /></label>
            <label>用户可见说明<Input maxLength={120} value={item.description} disabled={saving} placeholder={skill.detail}
              onChange={e => change(skill.id, {description: e.target.value})} /></label>
            {!validRate(item.rate) ? <p role="alert">请输入大于 0 且不超过 100000 的积分，最多六位小数。</p>
              : <p className="dialog-fee-sum">{preview ? `${preview.expression} = ${preview.total} 积分` : item.rate ? "填写试算时长后查看报价" : "未设置价格"}</p>}
          </section>;
        })}
      </div>
      {failure && <p role="alert">{failure}</p>}
    </div>
  </Card>;
}
