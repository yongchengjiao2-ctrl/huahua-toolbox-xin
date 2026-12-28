import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { ExportFrame, ExportOptions } from "@/lib/types";
import { exportDims, paintExport, reshapes } from "./exportFrame";
import { stillPainter } from "./Player";
import { shownAt } from "./stage/geometry";

const BOX_W = 232, BOX_H = 296;

/** 导出页左侧的画面：播放头这一帧按所选比例导出后的样子 */
export function ExportPreview({ ratio, fit, fill, onFrame }: Pick<ExportOptions, "ratio" | "fit" | "fill"> & { onFrame: (f?: ExportFrame) => void }) {
  const p = useCut((s) => s.project)!;
  const t = useCut((s) => s.playheadUs);
  const ref = useRef<HTMLCanvasElement>(null);
  const painter = useRef<ReturnType<typeof stillPainter>>(null);
  const [got, setGot] = useState<{ key: string; f: ExportFrame }>();
  const painted = useRef(false);
  const reshape = reshapes(p, ratio);
  // 只有换了比例才要请引擎重新摆文字
  const key = reshape ? `${p.id}@${p.rev}@${ratio}@${fit}` : "";
  useEffect(() => {
    if (!key) return onFrame(undefined);
    let on = true;
    api.exportFrame(p.id, { ratio, fit, fill }).then((f) => { if (on) { setGot({ key, f }); onFrame(f); } }).catch(() => undefined);
    return () => { on = false; };
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    painter.current = stillPainter();
    return () => painter.current?.drop();
  }, []);

  const [fw, fh] = exportDims(p, "source", reshape ? ratio : undefined);
  const k = Math.min(BOX_W / fw, BOX_H / fh), w = Math.round(fw * k), h = Math.round(fh * k);
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  const f = reshape ? (got?.key === key ? got.f : undefined) : { width: fw, height: fh, tracks: p.tracks };
  const latest = useRef<() => boolean>(() => true);
  latest.current = () => !f || !ref.current || !painter.current || paintExport(ref.current, painter.current, p, f, shownAt(p, t), { fit, fill }, reshape);
  useEffect(() => { // 视频要先跳到这一帧才画得出来，没好就下一帧再试
    const shown = document.querySelector<HTMLCanvasElement>(".stagebox canvas"), cv = ref.current;
    if (!painted.current && !reshape && shown?.width && cv) cv.getContext("2d")!.drawImage(shown, 0, 0, cv.width, cv.height); // 播放器里正是这一帧，先放上，免得黑一下
    let raf = 0;
    const until = performance.now() + 30000;
    const go = () => { if (latest.current()) painted.current = true; else if (performance.now() < until) raf = requestAnimationFrame(go); };
    raf = requestAnimationFrame(go);
    return () => cancelAnimationFrame(raf);
  }, [f, t, w, h, fit, fill, p]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="ex-stage">
      <canvas ref={ref} width={Math.round(w * dpr)} height={Math.round(h * dpr)} style={{ width: w, height: h }} aria-label="导出画面预览" />
    </div>
  );
}
