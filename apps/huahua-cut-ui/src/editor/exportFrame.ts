import type { ExportFrame, ExportOptions, Project, Track } from "@/lib/types";
import { blurred } from "./fx/draw";
import type { stillPainter } from "./Player";

// 导出换画面比例：尺寸和预览。和引擎 export_frame.go 同一套算法 —— 画面按工程画幅合成，放到新画幅正中间；
// 文字、贴纸由引擎按新画幅重新摆好位置，这里只管画。

/** 可选的比例和 1080P 下的大小 */
export const RATIO_DIMS: Record<string, [number, number]> = { "16:9": [1920, 1080], "9:16": [1080, 1920], "1:1": [1080, 1080], "4:3": [1440, 1080], "3:4": [1080, 1440], "21:9": [2560, 1080] };

const even = (v: number) => Math.max(2, Math.round(v / 2) * 2);
const byShort = (w: number, h: number, short: number): [number, number] => [even((w * short) / Math.min(w, h)), even((h * short) / Math.min(w, h))];

type Size = Pick<Project, "width" | "height" | "ratio">;

/** 成片的宽高：短边是所选的分辨率，原画按工程的短边 */
export function exportDims(p: Size, res: ExportOptions["resolution"], ratio?: string): [number, number] {
  const d = ratio ? RATIO_DIMS[ratio] : undefined;
  if (!d) return res === "source" ? [p.width, p.height] : byShort(p.width, p.height, Number(res));
  return byShort(d[0], d[1], res === "source" ? Math.min(p.width, p.height) : Number(res));
}

/** 换了这个比例，画面要不要处理 */
export function reshapes(p: Size, ratio?: string) {
  const d = ratio && ratio !== p.ratio ? RATIO_DIMS[ratio] : undefined;
  if (!d) return false;
  const short = Math.min(p.width, p.height), a = byShort(d[0], d[1], short), b = byShort(p.width, p.height, short);
  return a[0] !== b[0] || a[1] !== b[1];
}

/** 裁掉或留白占多少：horizontal 表示发生在左右两边。part 是每一边占的比例，裁切时相对工程画面，留白时相对成片 */
export function trimOf(p: Size, ratio: string, crop: boolean) {
  const [w, h] = RATIO_DIMS[ratio], a = p.width / p.height, b = w / h;
  const horizontal = crop ? a > b : a < b;
  return { horizontal, part: (1 - Math.min(a / b, b / a)) / 2 };
}

const surface = (w: number, h: number) => {
  const cv = document.createElement("canvas");
  cv.width = Math.max(2, Math.round(w));
  cv.height = Math.max(2, Math.round(h));
  return { cv, g: cv.getContext("2d")! };
};
const isText = (t: Track) => t.kind === "text" || t.kind === "sticker";

/** 把 t 这一刻的成片画到 out 上（out 的大小就是预览大小）。返回假表示视频还没解出来 */
export function paintExport(out: HTMLCanvasElement, painter: ReturnType<typeof stillPainter>, p: Project, f: ExportFrame, t: number, o: Pick<ExportOptions, "fit" | "fill">, reshape: boolean): boolean {
  const W = out.width * 2, H = out.height * 2; // 按两倍大小画再缩小，和成片缩小看一样；直接画小图，画面位置会差半个像素
  const film = surface(W, H); // 成片范围
  film.g.fillStyle = "#000";
  film.g.fillRect(0, 0, W, H);
  painter.begin();
  const draw = (g: CanvasRenderingContext2D, tracks: Track[], w: number, h: number) => painter.tracks(g, { ...p, tracks }, t, w, h);
  if (!reshape) {
    draw(film.g, f.tracks, W, H);
  } else {
    const crop = o.fit !== "contain";
    const k = (crop ? Math.max : Math.min)(W / p.width, H / p.height);
    const pic = surface(p.width * k, p.height * k); // 按工程画幅合成的画面
    const PW = pic.cv.width, PH = pic.cv.height, x = Math.round((W - PW) / 2), y = Math.round((H - PH) / 2);
    pic.g.fillStyle = "#000";
    pic.g.fillRect(0, 0, PW, PH);
    let onFilm = false, bars = false;
    const toFilm = () => {
      if (onFilm) return;
      if (!crop && !bars && o.fill === "blur") {
        const c = Math.max(W / PW, H / PH);
        blurred(film.g, W, H, H / 40, (g) => g.drawImage(pic.cv, (W - PW * c) / 2, (H - PH * c) / 2, PW * c, PH * c));
      }
      film.g.drawImage(pic.cv, x, y);
      onFilm = bars = true;
    };
    const toPicture = () => {
      if (!onFilm) return;
      pic.g.drawImage(film.cv, -x, -y);
      onFilm = false;
    };
    for (const tr of [...f.tracks].reverse()) {
      if (isText(tr)) {
        if (!tr.hidden && tr.clips.some((c) => t >= c.startUs && t < c.startUs + c.durationUs)) { toFilm(); draw(film.g, [tr], W, H); }
      } else if (tr.kind === "effect") {
        // 整幅画面的特效做在成片范围里，指定了区域的跟着画面走
        for (const c of tr.clips) if (!tr.hidden && t >= c.startUs && t < c.startUs + c.durationUs) {
          if (c.mask) { toPicture(); draw(pic.g, [{ ...tr, clips: [c] }], PW, PH); } else { toFilm(); draw(film.g, [{ ...tr, clips: [c] }], W, H); }
        }
      } else {
        toPicture();
        draw(pic.g, [tr], PW, PH);
      }
    }
    toFilm();
  }
  if (!painter.end()) return false;
  const g = out.getContext("2d")!;
  g.imageSmoothingQuality = "high";
  g.drawImage(film.cv, 0, 0, out.width, out.height);
  return true;
}
