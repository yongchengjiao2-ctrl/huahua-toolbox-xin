import { useEffect, useState } from "react";
import { Button, Seg } from "@hh/ui";
import { ask } from "@/fx/confirm";
import { ImportPack, SpeechInstall, SpeechProgress, speechBusy } from "@/editor/SpeechSetup";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { loadSpeech, mb, speech, useSpeech } from "@/lib/speech";
import { Row } from "./SettingsCenter";

/** 剪辑设置里的「语音识别」 */
export function SpeechPrefs() {
  const { status: s, error } = useSpeech();
  const [licenses, setLicenses] = useState<{ name: string; text: string }[] | null>(null);
  useEffect(() => { void loadSpeech(); }, []);
  if (!s) return null;
  const busy = speechBusy(s), ready = s.state === "ready";
  const state = { none: "还没有下载", partial: "下载到一半", downloading: "正在下载", installing: "正在安装", ready: `已装好，占 ${mb(s.usedBytes)}`, broken: "文件缺失或损坏", unsupported: "不支持这个系统" }[s.state];
  return (
    <>
      <h3 className="sgroup">语音识别</h3>
      <Row name="本机语音识别" desc="听台词、做字幕用。在这台电脑上识别，声音不上传，不扣积分">
        <span className="mono" data-speech-state={s.state}>{state}</span>
      </Row>
      {!ready && <SpeechInstall />}
      {ready && <>
        <Row name="识别方式" desc={s.english === "ready" ? "英文增强：英文句子更准，速度慢一倍多。中文不受影响" : `标准支持中、英、日、韩、粤。英文增强要另外下载 ${mb(s.needEnglishBytes)}`}>
          <Seg size="sm" aria-label="识别方式" value={s.engine} onChange={(v) => void speech.use(v)}
            options={[{ value: "standard", label: "标准" }, { value: "english", label: "英文增强", disabled: s.english !== "ready" }]} />
          {s.english !== "ready" && !busy && <Button size="sm" onClick={() => void speech.install(true)}>{s.english === "partial" ? "继续下载" : s.english === "broken" ? "重新安装" : "下载英文增强"}</Button>}
        </Row>
        {busy && <SpeechProgress s={s} />}
        {(error || s.error) && <p role="alert" className="speech-err">{error || s.error}</p>}
      </>}
      {s.state !== "unsupported" && <Row name="存放位置" desc="换位置会把已经下载的一起搬过去">
        <div className="ex-dir">
          <span title={s.dir}>{s.dir}</span>
          <Button disabled={busy || s.running} onClick={async () => { const d = await native.pickFolder("", "语音识别存放位置"); if (d) await speech.move(d); }}>更改</Button>
        </div>
      </Row>}
      {s.usedBytes > 0 && !busy && <Row name="删除" desc="删掉后随时可以再下载。已经识别出来的台词和字幕不受影响">
        <ImportPack label="用离线包重装" />
        {s.english !== "none" && ready && <Button disabled={s.running} onClick={() => void speech.remove(true)}>删除英文增强</Button>}
        <Button disabled={s.running} onClick={async () => { if (await ask({ title: `删除本机语音识别？会腾出 ${mb(s.usedBytes)}`, body: "删掉后 Agent 读不到新素材的台词，需要时可以再下载。", ok: "删除" })) await speech.remove(); }}>全部删除</Button>
      </Row>}
      <Row name="来源和许可" desc="识别程序 sherpa-onnx，模型 SenseVoice（FunASR）、Parakeet（NVIDIA）、silero">
        <Button onClick={async () => setLicenses(licenses ? null : await api.speechLicenses())}>{licenses ? "收起" : "查看许可证"}</Button>
      </Row>
      {licenses?.map((l) => <details className="speech-license" key={l.name}><summary>{l.name.replace(/\.txt$/, "")}</summary><pre>{l.text}</pre></details>)}
    </>
  );
}
