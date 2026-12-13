import { Download, X } from "lucide-react";
import { useState } from "react";
import { timelineEnd, useCut } from "@/lib/store";
import { shortDur } from "@/lib/util";

const RES = ["720P", "1080P", "2K", "4K"];
const FPS = [24, 25, 30, 50, 60];
const FMT = ["MP4 · H.264", "MP4 · H.265", "MOV"];

export function ExportModal({ onClose }: { onClose: () => void }) {
  const p = useCut((s) => s.project)!;
  const [res, setRes] = useState("1080P");
  const [fps, setFps] = useState(p.fps);
  const [fmt, setFmt] = useState(FMT[0]);
  const [name, setName] = useState(p.name);
  return (
    <div className="modal-mask" onClick={onClose}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <div className="hd"><Download size={16} style={{ marginRight: 8 }} />导出<div className="grow" /><button className="btn ghost icon" onClick={onClose}><X /></button></div>
        <div className="bd">
          <div className="field"><label>名称</label><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></div>
          <div className="field"><label>分辨率</label><div className="seg">{RES.map((r) => <button key={r} className={res === r ? "on" : ""} onClick={() => setRes(r)}>{r}</button>)}</div></div>
          <div className="field"><label>帧率</label><div className="seg">{FPS.map((f) => <button key={f} className={fps === f ? "on" : ""} onClick={() => setFps(f)}>{f}</button>)}</div></div>
          <div className="field"><label>格式</label><div className="seg">{FMT.map((f) => <button key={f} className={fmt === f ? "on" : ""} onClick={() => setFmt(f)}>{f}</button>)}</div></div>
          <div className="field"><label>时长<em>{shortDur(timelineEnd(p))}</em></label></div>
        </div>
        <div className="ft">
          <span className="chip" style={{ marginRight: "auto" }}>M5</span>
          <button className="btn" onClick={onClose}>取消</button>
          <button className="btn btn-glow" disabled title="导出引擎在 M5 接入">导出</button>
        </div>
      </div>
    </div>
  );
}
