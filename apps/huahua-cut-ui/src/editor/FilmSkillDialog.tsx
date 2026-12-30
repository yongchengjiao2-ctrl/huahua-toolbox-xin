import { useState } from "react";
import { Button, Dialog, Input } from "@hh/ui";
import { Clapperboard, ShoppingBag } from "lucide-react";
import { filmSkills, estimateFilmFee, type DialogFees, type FilmId } from "../../../../packages/dialog-skills";
import type { AutoDraft } from "./AutoEditDialog";

export function filmSkillFor(command: string): FilmId | undefined {
  const value = command.replace(/[ 　！!。]+/g, "").replace(/^(?:请|帮我|为我|执行|调用|使用|打开|直接|做一下|做|进行)+/, "");
  if (/^(?:漫剧一键成片(?:·中英双语)?|漫剧成片·?中英双语|中英双语漫剧成片|漫剧成片（中英双语）)$/.test(value)) return "comic";
  if (/^(?:电商一键成片|电商成片|商品一键成片)$/.test(value)) return "commerce";
}

export function FilmSkillDialog({ draft, film, cancel, submit, busy, fees }: {
  fees?: DialogFees;
  draft: AutoDraft; film: FilmId; cancel: () => void; submit: (value: string) => void; busy: boolean;
}) {
  const skill = filmSkills.find(row => row.id === film)!;
  const comic = film === "comic";
  const seconds = draft.durationUs / 1e6;
  const fee = estimateFilmFee(fees, film, seconds);
  const [product, setProduct] = useState("");
  const [benefits, setBenefits] = useState("");
  const [action, setAction] = useState("");
  const [music, setMusic] = useState(true);
  const points = benefits.split(/\r?\n/).map(row => row.trim()).filter(Boolean);
  const fields = [product, ...points, action].filter(v => v.trim());
  const valid = points.length <= 3 && fields.every(v => [...v].length <= 28);
  const command = comic ? skill.name : [
    skill.name,
    product.trim() && "商品名：" + product.trim(),
    ...points.map(line => "卖点：" + line),
    action.trim() && "结尾：" + action.trim(),
    music ? "配乐：本地库" : "配乐：保留原声",
  ].filter(Boolean).join("\n");
  const Icon = comic ? Clapperboard : ShoppingBag;
  return <Dialog open onClose={cancel} title={skill.name} description={draft.scope} width={520}
    footer={<><Button variant="ghost" disabled={busy} onClick={cancel}>取消</Button>
      <Button variant="primary" icon={<Icon />} disabled={busy || !valid} onClick={() => submit(command)}>生成成片预览</Button></>}>
    <div className="film-skill">
      <p>{skill.detail}。</p>
      {fees?.[film]?.description && <p>{fees[film].description}</p>}
      {comic ? <ol>
        <li>按镜头和对白检查重复内容、黑场及停顿，保留剧情顺序。</li>
        <li>{draft.hasCaptions ? "沿用已有字幕与时间码，只补齐缺少的语言。" : "用本机语音识别生成字幕，再翻译为中英双语。"}</li>
        <li>调色并分离原声，优先保留已有配乐。音效库不可用时会在预览中提示。</li>
      </ol> : <>
        <label>商品名<Input maxLength={28} value={product} onChange={e => setProduct(e.target.value)} placeholder="选填，用作开场标题" /></label>
        <label>商品卖点<textarea rows={3} value={benefits} onChange={e => setBenefits(e.target.value)} placeholder="每行一个，最多三行，只写可核实的信息" /></label>
        <label>结尾文案<Input maxLength={28} value={action} onChange={e => setAction(e.target.value)} placeholder="选填，例如「点击查看尺寸说明」" /></label>
        {!valid && <p role="alert">最多填写三个卖点，每行不超过 28 个字。</p>}
        <label className="film-music"><input type="checkbox" checked={music} onChange={e => setMusic(e.target.checked)} />从本地库添加配乐和音效</label>
        <small>只使用你填写的商品文案，留空就跳过。不会自动编造价格或功效。</small>
      </>}
      <div className="film-estimate">处理时长 {seconds.toFixed(2)} 秒 · 本次不扣积分
        {fee && <div>{fee.basis === "output" ? "剪前预估" : "积分试算"} {fee.expression} = {fee.subtotal} 积分
        {fee.minimum > 0 && <small>{fee.estimate > fee.subtotal ? `，按最低价计 ${fee.estimate} 积分` : `（最低 ${fee.minimum} 积分）`}</small>}
          {fee.basis === "output" && <small>（预览后按剪后时长核算）</small>}</div>}</div>
      <small>先预览，确认后写入时间线。导出时再单独确认。</small>
    </div>
  </Dialog>;
}
