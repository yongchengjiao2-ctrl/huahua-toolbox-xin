import { Clapperboard, Cpu, Download, Film, FolderOpen, Music2, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { burst } from "@/fx/fx";
import { thumbUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { timelineEnd, useCut } from "@/lib/store";
import type { ExportOptions } from "@/lib/types";
import { shortDur, US } from "@/lib/util";

const RES: { id: ExportOptions["resolution"]; name: string }[] = [
  { id: "720", name: "720P" },
  { id: "1080", name: "1080P" },
  { id: "1440", name: "2K" },
  { id: "2160", name: "4K" },
  { id: "source", name: "原画" },
];
const FPS = [24, 25, 30, 50, 60];
const QUALITY: { id: ExportOptions["quality"]; name: string; bpp: number }[] = [
  { id: "low", name: "流畅", bpp: 0.05 },
  { id: "standard", name: "标准", bpp: 0.08 },
  { id: "high", name: "高清", bpp: 0.12 },
  { id: "max", name: "超清", bpp: 0.18 },
];
const KEY = "cut-export-opts";

function dims(w: number, h: number, res: ExportOptions["resolution"]): [number, number] {
  if (res === "source") return [w, h];
  const s = Number(res);
  const ev = (v: number) => Math.max(2, Math.round(v / 2) * 2);
  return w <= h ? [ev(s), ev((s * h) / w)] : [ev((s * w) / h), ev(s)];
}

export function fmtBytes(b: number) {
  if (b >= 1 << 30) return `${(b / (1 << 30)).toFixed(2)} GB`;
  if (b >= 1 << 20) return `${(b / (1 << 20)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(b / 1024))} KB`;
}

export function ExportModal({ onClose }: { onClose: () => void }) {
  const p = useCut((s) => s.project)!;
  const info = useCut((s) => s.exportInfo);
  const settings = useCut((s) => s.settings);
  const { startExport, loadExports, saveSettings } = useCut.getState();
  const saved = useMemo<Partial<ExportOptions>>(() => {
    try {
      return JSON.parse(localStorage.getItem(KEY) || "{}");
    } catch {
      return {};
    }
  }, []);
  const [o, setO] = useState<ExportOptions>({
    resolution: saved.resolution || "1080",
    fps: saved.fps || p.fps || 30,
    quality: saved.quality || "high",
    format: saved.format || "mp4",
    codec: saved.codec || "h264",
    hw: saved.hw ?? true,
    copyMedia: saved.copyMedia ?? false,
  });
  const [name, setName] = useState(p.name);
  const [probing, setProbing] = useState(true);
  const [sending, setSending] = useState(false);
  const set = (patch: Partial<ExportOptions>) => setO((x) => ({ ...x, ...patch }));

  useEffect(() => {
    loadExports(true).finally(() => setProbing(false));
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const draft = o.format === "jianying";
  const dir = draft ? settings.jianyingDir || info?.jianyingDir || "" : settings.exportDir || info?.defaultDir || "";
  const audioOnly = o.format === "mp3" || o.format === "wav";
  const hwList = info?.hwEncoders || [];
  const hwOk = hwList.some((e) => e.startsWith(o.codec === "hevc" ? "hevc" : "h264"));
  const dur = timelineEnd(p);
  const [w, h] = dims(p.width, p.height, o.resolution);
  const est = useMemo(() => {
    const sec = dur / US;
    if (o.format === "wav") return sec * 48000 * 4;
    if (o.format === "mp3") return sec * 24000;
    const bpp = QUALITY.find((q) => q.id === o.quality)!.bpp * (o.codec === "hevc" ? 0.6 : 1);
    return (w * h * o.fps * bpp * sec) / 8 + sec * 24000;
  }, [dur, w, h, o]);

  const go = async (e: React.MouseEvent) => {
    setSending(true);
    localStorage.setItem(KEY, JSON.stringify(o));
    const ok = await startExport({ ...o, name, dir, hw: o.hw && hwOk });
    setSending(false);
    if (ok) {
      burst(e.clientX, e.clientY, 24);
      onClose();
    }
  };

  return (
    <div className="modal-mask" onClick={onClose}>
      <div className="modal export-modal" onClick={(e) => e.stopPropagation()}>
        <div className="hd"><Download size={16} style={{ marginRight: 8 }} />导出<div className="grow" /><button className="btn ghost icon" onClick={onClose}><X /></button></div>
        <div className="bd ex-body">
          <div className="ex-cover">
            {p.cover ? <img src={thumbUrl(p.id, p.cover, 0, 360)} alt="" /> : <div className="ph"><Film size={30} /></div>}
            <div className="ex-meta">
              <b>{shortDur(dur)}</b>
              <span>{draft ? `${p.width}×${p.height} · ${p.fps}fps` : audioOnly ? o.format.toUpperCase() : `${w}×${h}`}</span>
              <span>{draft ? "剪映草稿" : `约 ${fmtBytes(est)}`}</span>
            </div>
          </div>
          <div className="ex-form">
            <div className="field"><label>标题</label><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></div>
            <div className="field">
              <label>导出至</label>
              <div className="ex-dir">
                <span title={dir}>{dir || "请选择目录"}</span>
                <button
                  className="btn"
                  onClick={async () => {
                    const d = await native.pickFolder(dir, draft ? "选择剪映草稿根目录" : "选择导出目录");
                    if (d) saveSettings(draft ? { jianyingDir: d } : { exportDir: d });
                  }}
                >
                  <FolderOpen /> 更改
                </button>
              </div>
            </div>
            <div className="field">
              <label>格式</label>
              <div className="seg">
                {(["mp4", "mov"] as const).map((f) => <button key={f} className={o.format === f ? "on" : ""} onClick={() => set({ format: f })}><Film size={12} /> {f.toUpperCase()}</button>)}
                {(["mp3", "wav"] as const).map((f) => (
                  <button key={f} className={o.format === f ? "on" : ""} disabled={f === "mp3" && info?.mp3 === false} onClick={() => set({ format: f })}><Music2 size={12} /> {f.toUpperCase()}</button>
                ))}
                <button className={draft ? "on" : ""} onClick={() => set({ format: "jianying" })} title="生成剪映专业版草稿，在剪映里继续精修"><Clapperboard size={12} /> 剪映草稿</button>
              </div>
            </div>
            {draft && (
              <>
                <div className="field ex-row">
                  <label>素材</label>
                  <div className="seg">
                    <button className={!o.copyMedia ? "on" : ""} onClick={() => set({ copyMedia: false })}>引用原文件</button>
                    <button className={o.copyMedia ? "on" : ""} onClick={() => set({ copyMedia: true })}>复制进草稿</button>
                  </div>
                </div>
                <div className="ex-note">
                  时间线、变速与曲线变速、倒放、关键帧、转场、文字与字幕、音量与淡入淡出都会写入草稿；滤镜换成剪映里风格相近的免费滤镜。
                  剪映没有对应的特效和文字动画会在导出记录里列出。{info?.jianyingApp === false && "本机没有检测到剪映专业版，可以把草稿文件夹拷到装了剪映的电脑。"}
                </div>
              </>
            )}
            {!audioOnly && !draft && (
              <>
                <div className="field"><label>分辨率</label><div className="seg">{RES.map((r) => <button key={r.id} className={o.resolution === r.id ? "on" : ""} onClick={() => set({ resolution: r.id })}>{r.name}</button>)}</div></div>
                <div className="field"><label>帧率</label><div className="seg">{FPS.map((f) => <button key={f} className={o.fps === f ? "on" : ""} onClick={() => set({ fps: f })}>{f}</button>)}</div></div>
                <div className="field"><label>画质</label><div className="seg">{QUALITY.map((q) => <button key={q.id} className={o.quality === q.id ? "on" : ""} onClick={() => set({ quality: q.id })}>{q.name}</button>)}</div></div>
                <div className="field ex-row">
                  <label>编码</label>
                  <div className="seg">
                    <button className={o.codec === "h264" ? "on" : ""} onClick={() => set({ codec: "h264" })}>H.264</button>
                    <button className={o.codec === "hevc" ? "on" : ""} disabled={info?.hevc === false} onClick={() => set({ codec: "hevc" })}>H.265</button>
                  </div>
                  <button className={`ex-hw ${o.hw && hwOk ? "on" : ""}`} disabled={!hwOk} onClick={() => set({ hw: !o.hw })} title={hwOk ? hwList.join(" · ") : "未检测到可用的显卡编码"}>
                    <Cpu size={13} /> {probing ? "检测中…" : "显卡加速"}
                    <i />
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
        <div className="ft">
          <span className="chip" style={{ marginRight: "auto" }}>Ctrl+E</span>
          <button className="btn" onClick={onClose}>取消</button>
          <button className="btn btn-glow" disabled={sending || dur <= 0} onClick={go}><Download /> 导出</button>
        </div>
      </div>
    </div>
  );
}
