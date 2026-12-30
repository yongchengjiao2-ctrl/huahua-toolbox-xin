// Preview the same soft skin gate used by the export graph. Limit readback
// to a preview-sized buffer and preserve high-frequency edges and transparency.
let capture: HTMLCanvasElement | undefined;
let blurred: HTMLCanvasElement | undefined;
const gate = (v: number) => Math.max(0, Math.min(1, v));
export function previewSkin(g: CanvasRenderingContext2D, amount: number) {
  if (!(amount > 0)) return;
  const { width, height } = g.canvas;
  const k = Math.min(1, 900 / Math.max(width, height));
  const w = Math.max(1, Math.round(width * k)), h = Math.max(1, Math.round(height * k));
  const a = capture ??= document.createElement("canvas");
  const b = blurred ??= document.createElement("canvas");
  if (a.width !== w || a.height !== h) { a.width = b.width = w; a.height = b.height = h; }
  const orig = a.getContext("2d", {willReadFrequently: true})!;
  const blur = b.getContext("2d", {willReadFrequently: true})!;
  orig.clearRect(0, 0, w, h);
  orig.drawImage(g.canvas, 0, 0, w, h);
  blur.clearRect(0, 0, w, h);
  blur.filter = `blur(${Math.max(.8, Math.min(w, h) / 460) * (.85 + .55 * amount)}px)`;
  blur.drawImage(a, 0, 0);
  blur.filter = "none";
  let frame: ImageData, soft: ImageData;
  try { frame = orig.getImageData(0, 0, w, h); soft = blur.getImageData(0, 0, w, h); }
  catch { capture = blurred = undefined; return; }
  const d = frame.data, s = soft.data;
  const maximum = .91 * gate(amount);
  for (let i = 0; i < d.length; i += 4) {
    const r = d[i], green = d[i+1], blue = d[i+2];
    const y = 16 + .257 * r + .504 * green + .098 * blue;
    const u = 128 - .148 * r - .291 * green + .439 * blue;
    const v = 128 + .439 * r - .368 * green - .071 * blue;
    if (y <= 28 || y >= 232 || u <= 75 || u >= 148 || v <= 124 || v >= 182 || d[i+3] < 235) continue;
    const edge = Math.max(Math.abs(r - s[i]), Math.abs(green - s[i+1]), Math.abs(blue - s[i+2]));
    const mix = maximum * gate((y-28)/34) * gate((232-y)/28) * gate((v-124)/12) * gate((182-v)/18) *
      gate((u-75)/18) * gate((148-u)/18) * gate((26-edge)/18);
    d[i] += (s[i] - r) * mix; d[i+1] += (s[i+1] - green) * mix; d[i+2] += (s[i+2] - blue) * mix;
  }
  orig.putImageData(frame, 0, 0);
  g.save();
  g.resetTransform();
  g.globalCompositeOperation = "copy";
  g.drawImage(a, 0, 0, width, height);
  g.restore();
}
