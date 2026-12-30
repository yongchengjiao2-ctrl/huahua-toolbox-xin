/** Names are executable commands shared by the desktop picker and the admin catalog.
 * The native parser owns execution and authorization. No model name or secret is bundled. */
export const filmSkills = [
  { id: "comic", name: "漫剧一键成片", detail: "保留剧情顺序，精简停顿、分镜调色、分离原声，配中英双语字幕和本地音乐音效", source: "本机剪辑与共享文本模型" },
  { id: "commerce", name: "电商一键成片", detail: "紧凑分镜、调色锐化，按商品名、卖点和结尾文案分段排版，可选本地配乐", source: "本机剪辑与商品文案" },
] as const;
export type FilmId = typeof filmSkills[number]["id"];
export const basicSkills = [
  { name: "自动切点", detail: "分析镜头和停顿，去重并预览切点", source: "本机画面与声音分析" },
  { name: "字幕制作", detail: "本机听写原声，保留已有字幕，可继续补译", source: "本机语音识别" },
  { name: "音频整理", detail: "实测原声响度，统一对白并让配乐避让人声", source: "本机响度与混音" },
  { name: "成片质检", detail: "检查主轨、素材、字幕和声音，抽查最近成片首尾", source: "本机只读检查" },
] as const;
export const dialogSkills = [...filmSkills, ...basicSkills];

export type FeeMode = "" | "minute" | "multiple" | "minuteMultiple";
export interface FilmFee {
  mode: FeeMode;
  basis: "" | "input" | "output";
  rate: number;
  minimum?: number;
  description: string;
}
export interface DialogFees { base: number; comic: FilmFee; commerce: FilmFee }
export function estimateFilmFee(fees: DialogFees | null | undefined, id: FilmId, seconds: number) {
  const rule = fees?.[id];
  if (!fees?.base || !rule?.mode || !rule.rate || seconds <= 0) return;
  const byTime = rule.mode !== "multiple";
  const unit = rule.mode === "minute" ? rule.rate : fees.base * rule.rate;
  const value = byTime ? unit * seconds / 60 : unit;
  const price = rule.mode === "minute" ? String(rule.rate) : `${fees.base} × ${rule.rate}`;
  const subtotal = Math.round(value * 1e6) / 1e6;
  const minimum = byTime ? rule.minimum || 0 : 0;
  return {
    estimate: Math.max(subtotal, minimum),
    subtotal,
    minimum,
    expression: byTime ? `${price} × ${seconds} 秒 ÷ 60` : price,
    basis: rule.basis,
  };
}
