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

export interface FilmFee {
  /** Zero is unpriced. Prices are independent of the normal dialog model. */
  pointsPerMinute: number;
  description: string;
}
export type DialogFees = Record<FilmId, FilmFee>;
export type FilmQuote = { skill: FilmId; durationUs: number; pointsPerMinute: number };

/** 站长给一键成片定的默认开关，随 GET /api/v1/cut/dialog 的 film 下发。缺的字段按开处理。 */
export const filmSwitches = ["enabled", "dedupe", "bilingual", "music", "sfx", "grade"] as const;
export type FilmOptions = Record<typeof filmSwitches[number], boolean>;
export type FilmSettings = { comic?: Partial<FilmOptions> };
export const filmOptions = (film?: FilmSettings): FilmOptions =>
  Object.fromEntries(filmSwitches.map(key => [key, film?.comic?.[key] !== false])) as FilmOptions;
/** 下架后，剪辑端不显示也不执行。目前只有漫剧可以下架。 */
export const filmListed = (id: FilmId, film?: FilmSettings) => id !== "comic" || filmOptions(film).enabled;

export function estimateFilmFee(fees: DialogFees | null | undefined, id: FilmId, durationUs: number) {
  const rate = fees?.[id]?.pointsPerMinute;
  if (!rate || !Number.isFinite(rate) || rate <= 0 || rate > 100000 ||
      !Number.isSafeInteger(durationUs) || durationUs <= 0) return;
  // Match cutjob.DialogFees.Estimate, including half-micropoints. Sum clips
  // before rounding, and never bill the gaps or the length of the result.
  const micros = (BigInt(Math.round(rate * 1e6)) * BigInt(durationUs) + 30_000_000n) / 60_000_000n;
  const fraction = String(micros % 1_000_000n).padStart(6, "0").replace(/0+$/, "");
  const total = String(micros / 1_000_000n) + (fraction ? "." + fraction : "");
  return { total, expression: `${durationUs / 1e6} 秒 × ${rate} 积分/分钟 ÷ 60` };
}
