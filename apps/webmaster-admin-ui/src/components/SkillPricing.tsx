import { useState } from "react";
import { Button, Card, Input, useToast } from "@hh/ui";
import { Coins } from "lucide-react";
import { request } from "@/api/client";
import { filmSkills, estimateFilmFee, type DialogFees, type FilmFee, type FilmId } from "../../../../packages/dialog-skills";

const empty: FilmFee = { mode: "", basis: "", rate: 0, description: "" };
const validNumber = (n: number) => Number.isFinite(n) && n >= 0.000001 && n <= 100000 && Math.abs(Math.round(n * 1e6) / 1e6 - n) < 1e-10;
const validMinimum = (base: number, row: FilmFee) => row.minimum == null || (validNumber(row.minimum) && row.minimum > base);
const valid = (base: number, row: FilmFee) => !row.mode || (validNumber(row.rate) && validMinimum(base, row) &&
  (row.mode === "minute" ? row.rate > base : row.rate > 1 && Math.round(base * row.rate * 1e6) > Math.round(base * 1e6) && base * row.rate <= 100000));

export function SkillPricing({ rev, fees, reload }: { rev: number; fees?: DialogFees; reload: () => void }) {
  const initial = fees || { base: 0, comic: empty, commerce: empty };
  const [draft, update] = useState<DialogFees>(initial);
  const [seconds, setSeconds] = useState("90");
  const [saving, save] = useState(false);
  const [failure, setFailure] = useState("");
  const toast = useToast();
  const dirty = JSON.stringify(initial) !== JSON.stringify(draft);
  const canSave = dirty && validNumber(draft.base) && filmSkills.every(s => valid(draft.base, draft[s.id]));
  const change = (key: FilmId, values: Partial<FilmFee>) => {
    setFailure("");
    update(prior => ({ ...prior, [key]: { ...prior[key], ...values } }));
  };
  async function commit() {
    if (saving || !canSave) return;
    save(true);
    try {
      await request("/api/v1/cut/admin/dialog", { method: "PUT", json: { rev, fees: draft } });
      toast.show({ tone: "success", title: "已保存 Skill 价格，测试账号不扣积分" });
      reload();
    } catch (err) { setFailure((err as Error).message); }
    finally { save(false); }
  }
  return <Card padding="md" title="一键成片定价" icon={<Coins />}
    actions={<Button variant="primary" disabled={saving || !canSave} onClick={() => void commit()}>保存 Skill 价格</Button>}>
    <div className="dialog-fees">
      <p className="hh-muted">这里的普通对话基准价仅用于试算。测试期间实扣 0 积分，修改价格不会开放权限或启动扣费。</p>
      <div className="dialog-fee-inputs">
        <label>普通对话基准价（积分/次）<Input type="number" min={0} step="any" placeholder="未定价" value={draft.base || ""}
          onChange={e => update({ ...draft, base: Number(e.target.value) })} /></label>
        <label>试算时长（秒）<Input type="number" min={0} step="any" value={seconds} onChange={e => setSeconds(e.target.value)} /></label>
      </div>
      <div className="dialog-fee-grid">
        {filmSkills.map(skill => {
          const item = draft[skill.id];
          const preview = estimateFilmFee(draft, skill.id, Number(seconds));
          const timed = item.mode === "minute" || item.mode === "minuteMultiple";
          const rateLabel = item.mode === "minute" ? "每分钟积分" : "基准价倍率";
          return <section key={skill.id} aria-label={skill.name + "定价"}>
            <strong>{skill.name}</strong>
            <div className="dialog-fee-inputs">
              <label>计价方式<select value={item.mode} onChange={e => {
                const mode = e.target.value as FilmFee["mode"];
                change(skill.id, { mode, rate: 0, minimum: undefined, basis: mode ? "input" : "" });
              }}>
                <option value="">未定价</option>
                <option value="multiple">按次 · 对话价 × 倍率</option>
                <option value="minute">按分钟 · 固定单价</option>
                <option value="minuteMultiple">按分钟 · 对话价 × 倍率</option>
              </select></label>
              <label>{rateLabel}<Input type="number" min={0} step="any" disabled={!item.mode} value={item.rate || ""}
                placeholder={item.mode === "minute" ? "高于基准价" : "大于 1"}
                onChange={e => change(skill.id, {rate: Number(e.target.value)})} /></label>
            </div>
            {timed && <label>计价时长<select value={item.basis} onChange={e => change(skill.id,{basis:e.target.value === "output" ? "output" : "input"})}>
              <option value="input">选中视频总时长，未选用主轨</option>
              <option value="output">剪后有效时长，生成预览后核算</option>
            </select></label>}
            {timed && <label>最低积分（选填）<Input type="number" min={0} step="any" placeholder="留空按秒折算" value={item.minimum ?? ""}
                onChange={e => change(skill.id, {minimum: e.target.value === "" ? undefined : Number(e.target.value)})} /></label>}
            <label>用户可见说明<Input maxLength={120} value={item.description} placeholder={skill.detail}
                onChange={e => change(skill.id, {description: e.target.value})} /></label>
            {item.mode && !valid(draft.base, item) ? <p role="alert">{!validMinimum(draft.base, item) ? "最低积分须高于普通对话基准价" : item.mode === "minute" ? "每分钟积分需高于普通对话基准价" : "倍率须大于 1，折算单价须高于基准价且不超过 100000"}</p>
              : <p className="dialog-fee-sum">{preview ? `${preview.expression} = ${preview.subtotal} 积分${preview.estimate > preview.subtotal ? `，按最低价计 ${preview.estimate} 积分` : ""}` : item.mode ? "填写基准价与时长后试算" : "未设置价格"}</p>}
            {timed && <small>{item.minimum ? "按秒折算，低于最低积分时按最低价计。" : "按秒折算。如需短片也高于普通对话价，请设置最低积分。"}</small>}
          </section>;
        })}
      </div>
      {failure && <p role="alert">{failure}</p>}
    </div>
  </Card>;
}
