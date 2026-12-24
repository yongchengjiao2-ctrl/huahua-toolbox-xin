import { useEffect, useState } from "react";
import { AudioLines, Download, X } from "lucide-react";
import { ImportIcon } from "@/fx/icons";
import { Button, Progress } from "@hh/ui";
import { loadSpeech, mb, speech, type SpeechStatus, useSpeech } from "@/lib/speech";
import { useCut } from "@/lib/store";

/** 选离线包：一个文件就行 */
export function ImportPack({ label = "导入离线包" }: { label?: string }) {
  const importing = useSpeech((s) => s.importing);
  return (
    <label className={`btn ${importing ? "is-busy" : ""}`} aria-disabled={importing}>
      <ImportIcon /> {importing ? "正在导入" : label}
      <input type="file" hidden disabled={importing} accept=".zip,.bz2,.onnx" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void speech.import(f); }} />
    </label>
  );
}

export function SpeechProgress({ s }: { s: SpeechStatus }) {
  const busy = s.state === "downloading" || s.english === "downloading" ? "download" : "install";
  const v = s.totalBytes ? Math.min(100, ((s.doneBytes || 0) / s.totalBytes) * 100) : undefined;
  return (
    <div className="speech-prog">
      <Progress size="sm" value={v} label={busy === "download" ? `正在下载 ${mb(s.doneBytes)} / ${mb(s.totalBytes)}${s.bytesPerSecond ? ` · 每秒 ${mb(s.bytesPerSecond)}` : ""}` : "正在安装和检查"} />
      {busy === "download" && <Button size="sm" onClick={() => void speech.cancel()}>取消</Button>}
    </div>
  );
}

export const speechBusy = (s: SpeechStatus | null) => !!s && [s.state, s.english].some((v) => v === "downloading" || v === "installing");

/** 安装按钮和进度。装好以后什么都不显示 */
export function SpeechInstall() {
  const { status: s, error } = useSpeech();
  useEffect(() => { if (!s) void loadSpeech(); }, [s]);
  if (!s || s.state === "ready") return null;
  if (s.state === "unsupported") return <p className="speech-note">这个系统暂时不能在本机识别。</p>;
  const why = error || s.error;
  return (
    <div className="speech-install">
      {speechBusy(s) ? <SpeechProgress s={s} /> : (
        <div className="speech-acts">
          <Button size="sm" variant="secondary" icon={<Download />} onClick={() => void speech.install()}>
            {s.needBytes === 0 ? "继续安装" : s.state === "partial" ? `继续下载（还差 ${mb(s.needBytes)}）` : s.state === "broken" ? `重新安装（${mb(s.needBytes)}）` : `下载（${mb(s.needBytes)}）`}
          </Button>
          <ImportPack />
        </div>
      )}
      {why && <p role="alert" className="speech-err">{why}</p>}
    </div>
  );
}

/** 对话输入框上方的提示：有没听过的人声、又还不能识别时出现一次 */
export function SpeechHint({ cloudSpeech }: { cloudSpeech: boolean }) {
  const s = useSpeech((v) => v.status);
  const project = useCut((v) => v.project);
  const analysis = useCut((v) => v.analysis);
  const [hidden, hide] = useState(() => sessionStorage.getItem("cut-speech-hint") === "off");
  useEffect(() => { void loadSpeech(); }, []);
  const heard = new Set((analysis?.media || []).filter((m) => m.speech?.length || m.done?.includes("speech")).map((m) => m.mediaId));
  const need = project?.media.some((m) => m.kind === "video" && m.hasAudio && !heard.has(m.id));
  if (!s || s.state === "ready" || s.state === "unsupported" || !need || cloudSpeech || hidden && !speechBusy(s)) return null;
  return (
    <section className="speech-hint" aria-label="本机语音识别">
      <header><AudioLines /><b>要让 Agent 听懂台词，先下载本机语音识别</b>
        {!speechBusy(s) && <button type="button" className="btn ghost icon" aria-label="先不用" title="先不用" onClick={() => { sessionStorage.setItem("cut-speech-hint", "off"); hide(true); }}><X /></button>}
      </header>
      <p>只下载一次。声音在这台电脑上识别，不上传，不扣积分。不下载也能剪，只是读不到台词。</p>
      <SpeechInstall />
    </section>
  );
}
