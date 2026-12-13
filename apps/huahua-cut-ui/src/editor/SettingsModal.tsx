import { Settings2, X } from "lucide-react";
import { useState } from "react";
import { useCut } from "@/lib/store";

export function SettingsModal({ onClose }: { onClose: () => void }) {
  const { settings, saveSettings, info } = useCut();
  const [fx, setFx] = useState(localStorage.getItem("cut-fx") || "full");
  const setFxLevel = (v: string) => {
    setFx(v);
    localStorage.setItem("cut-fx", v);
    document.body.classList.toggle("fx-low", v === "low");
  };
  return (
    <div className="modal-mask" onClick={onClose}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <div className="hd"><Settings2 size={16} style={{ marginRight: 8 }} />设置<div className="grow" /><button className="btn ghost icon" onClick={onClose}><X /></button></div>
        <div className="bd">
          <div className="field"><label>动效</label>
            <div className="seg">{[["full", "全开"], ["low", "精简"]].map(([k, n]) => <button key={k} className={fx === k ? "on" : ""} onClick={() => setFxLevel(k)}>{n}</button>)}</div>
          </div>
          <div className="field"><label>剪辑计划</label>
            <div className="seg">
              <button className={settings.requirePlanApproval ? "on" : ""} onClick={() => saveSettings({ requirePlanApproval: true })}>确认后执行</button>
              <button className={!settings.requirePlanApproval ? "on" : ""} onClick={() => saveSettings({ requirePlanApproval: false })}>自动执行</button>
            </div>
          </div>
          <div className="field"><label>默认光标<em>{settings.cursors}</em></label>
            <input type="range" min={1} max={16} step={1} value={settings.cursors} onChange={(e) => saveSettings({ cursors: Number(e.target.value) })} />
          </div>
          <div className="field"><label>执行节奏</label>
            <div className="seg">{[1, 1.5, 2, 5].map((p) => <button key={p} className={settings.pace === p ? "on" : ""} onClick={() => saveSettings({ pace: p })}>{p}x</button>)}</div>
          </div>
          <div className="field"><label>版本<em>{info?.version}</em></label></div>
          <div className="field"><label>FFmpeg<em>{info?.ffmpeg ? "就绪" : "未找到"}</em></label></div>
        </div>
      </div>
    </div>
  );
}
