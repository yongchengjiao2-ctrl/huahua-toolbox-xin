import { useEffect, useState } from "react";
import { Button, Dialog, Input } from "@hh/ui";
import { Clapperboard, ShoppingBag } from "lucide-react";
import { filmSkills, estimateFilmFee, type DialogFees, type FilmId, type FilmQuote } from "../../../../packages/dialog-skills";
import { api } from "../lib/api";
import type { AutoDraft } from "./AutoEditDialog";

export function filmSkillFor(command: string): FilmId | undefined {
  const [head, ...lines] = command.trim().split(/\r?\n/);
  const value = head.replace(/[ 　！!。]+/g, "").replace(/^(?:你好|麻烦|请你?|帮我|为我|给我|我想要?|我需要|我要|我希望|你帮我|可以帮我|能帮我|执行|调用|使用|打开|直接|做一下|做|进行|预览一下|预览|先)+/, "");
  if (!lines.length && /^(?:漫剧一键成片(?:·中英双语)?|漫剧成片·?中英双语|中英双语漫剧成片|漫剧成片（中英双语）)$/.test(value)) return "comic";
  if (/^(?:电商一键成片|电商成片|商品一键成片)$/.test(value)) return "commerce";
}

// A resubmitted chat message includes the structured fields. Keep them
// editable when presenting the price again.
function productFields(text?: string) {
  const fields: Record<string, string[]> = {};
  let invalid = false;
  for (const line of (text ?? "").split(/\r?\n/).slice(1)) {
    if (!line.trim()) continue;
    const match = line.trim().match(/^(商品名|卖点|结尾|配乐)\s*[:：]\s*(.+)$/);
    if (!match || (match[1] === "配乐" && !["本地库", "保留原声"].includes(match[2]))) {
      invalid = true;
      continue;
    }
    const values = fields[match[1]] ??= [];
    if (values.length && match[1] !== "卖点") invalid = true;
    values.push(match[2]);
  }
  return { product: fields.商品名?.[0] ?? "", benefits: fields.卖点?.join("\n") ?? "", action: fields.结尾?.[0] ?? "",
    music: fields.配乐?.[0] !== "保留原声", invalid };
}

export function FilmSkillDialog({ draft, film, cancel, submit, busy }: {
  draft: AutoDraft; film: FilmId; cancel: () => void; submit: (value: string, quote: FilmQuote) => Promise<void>; busy: boolean;
}) {
  const skill = filmSkills.find(row => row.id === film)!;
  const comic = film === "comic";
  const [fees, setFees] = useState<DialogFees>();
  const [checking, setChecking] = useState(true);
  const [error, setError] = useState("");
  const [changed, setChanged] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [useImports, setUseImports] = useState(!draft.imported);
  const [initial] = useState(() => productFields(draft.original));
  const [product, setProduct] = useState(initial.product);
  const [benefits, setBenefits] = useState(initial.benefits);
  const [action, setAction] = useState(initial.action);
  const [music, setMusic] = useState(initial.music);
  const durationUs = useImports ? draft.durationUs : 0;
  const fee = estimateFilmFee(fees, film, durationUs);
  useEffect(() => {
    const controller = new AbortController();
    setChecking(true);
    setError("");
    void api.dialogStatus(controller.signal).then(status => {
      if (controller.signal.aborted) return;
      if (!status.ready) throw new Error(status.message || "对话改片暂不可用");
      setFees(status.fees);
    }).catch(e => {
      if (!controller.signal.aborted) setError(e.message || "未能读取报价");
    }).finally(() => { if (!controller.signal.aborted) setChecking(false); });
    return () => controller.abort();
  }, [refresh]);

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
  const canSubmit = !busy && !checking && !error && valid && !initial.invalid && durationUs > 0;
  const confirm = async () => {
    if (!canSubmit) return;
    setChecking(true);
    setChanged(false);
    try {
      const status = await api.dialogStatus();
      if (!status.ready) throw new Error(status.message || "对话改片暂不可用");
      const next = status.fees?.[film];
      if (next?.pointsPerMinute !== fees?.[film]?.pointsPerMinute || next?.description !== fees?.[film]?.description) {
        setFees(status.fees);
        setChanged(true);
        return;
      }
      await submit(command, { skill: film, durationUs, pointsPerMinute: next?.pointsPerMinute ?? 0 });
    } catch (e) {
      setError((e as Error).message || "未能核对报价");
    } finally { setChecking(false); }
  };
  const Icon = comic ? Clapperboard : ShoppingBag;
  return <Dialog open onClose={() => { if (!busy && !checking) cancel(); }} title={skill.name} description={draft.scope} width={520}
    footer={<><Button variant="ghost" disabled={busy || checking} onClick={cancel}>取消</Button>
      <Button variant="primary" icon={<Icon />} disabled={!canSubmit} onClick={() => void confirm()}>生成成片预览</Button></>}>
    <div className="film-skill">
      <p>{skill.detail}。</p>
      {!!draft.imported && <label className="film-music"><input type="checkbox" checked={useImports} onChange={e => setUseImports(e.target.checked)} />选中已导入的 {draft.imported} 个视频，按导入顺序排片</label>}
      {initial.invalid && <p role="alert">请取消并检查商品信息，每行填写商品名、卖点、结尾或配乐。</p>}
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
      <div className="film-estimate" aria-live="polite">
        {error ? <><p role="alert">{error}</p><Button variant="ghost" onClick={() => setRefresh(n => n + 1)}>重新读取报价</Button></> :
          !durationUs ? "主轨为空，请先选中要处理的视频。" :
          checking && !fees ? "正在核对报价…" : <>
            <div>{fee ? `${fee.expression} = ${fee.total} 积分` : `${durationUs / 1e6} 秒 · 站长暂未定价`}</div>
            <small>本次不扣积分 · 实扣 0 积分</small>
            {changed && <p role="alert">站长已更新价格或说明，请核对后再次确认。</p>}
          </>}
      </div>
      <small>先预览，确认后写入时间线。导出时再单独确认。</small>
    </div>
  </Dialog>;
}
