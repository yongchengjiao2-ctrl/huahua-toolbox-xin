/** 音量在草稿里存的是倍数（1 = 原声），界面用分贝。范围与附录 2 的 set_audio 一致：−60 到 12，0 倍显示 −∞ */
export const DB_MIN = -60, DB_MAX = 12;

export const toDb = (gain: number) => (gain > 0 ? 20 * Math.log10(gain) : -Infinity);
export const toGain = (db: number) => (db === -Infinity ? 0 : +Math.pow(10, Math.min(DB_MAX, Math.max(DB_MIN, db)) / 20).toFixed(6));

export function fmtDb(gain: number): string {
  const db = toDb(gain);
  return db === -Infinity ? "−∞" : db.toFixed(1).replace(/^-0\.0$/, "0.0");
}

/** 认数字（中文减号也行）和 −∞ / 静音；认不出返回 undefined，不改原值 */
export function parseDb(text: string): number | undefined {
  const t = text.trim().replace(/[−–—－]/g, "-").replace(/db$/i, "").trim();
  if (/^(-?∞|-inf(inity)?|静音)$/i.test(t)) return 0;
  return /^[+-]?(\d+\.?\d*|\.\d+)$/.test(t) ? toGain(Number(t)) : undefined;
}
