import { useFlow } from "@/editor/ScriptFlow";
import { ArrowLeft, ArrowRight, Check, FileText, Film, FolderInput, ImagePlus, Loader2, Sparkles, Upload, Wand2, X } from "lucide-react";
import { AutoText } from "@/ui/AutoText";
import { useEffect, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { fmtPts, useCut } from "@/lib/store";

export const RATIOS: { r: string; name: string; hint: string; w: number; h: number }[] = [
  { r: "original", name: "原始", hint: "跟随素材实际大小", w: 0, h: 0 },
  { r: "9:16", name: "竖屏", hint: "抖音 · 快手 · 视频号", w: 9, h: 16 },
  { r: "16:9", name: "横屏", hint: "B 站 · 西瓜 · YouTube", w: 16, h: 9 },
  { r: "1:1", name: "方形", hint: "朋友圈 · 微博", w: 1, h: 1 },
  { r: "3:4", name: "竖版 3:4", hint: "小红书", w: 3, h: 4 },
  { r: "4:3", name: "横版 4:3", hint: "课程 · 老电视", w: 4, h: 3 },
  { r: "21:9", name: "宽银幕", hint: "电影感", w: 21, h: 9 },
];
const FPS = [24, 25, 30, 50, 60];
export const TEMPLATES: { id: string; name: string; desc: string; emoji: string }[] = [
  { id: "talk", name: "口播", desc: "真人讲解，去口误和停顿，配大字幕", emoji: "🎙️" },
  { id: "sell", name: "带货", desc: "卖点开场、产品特写、价格与行动号召", emoji: "🛍️" },
  { id: "vlog", name: "Vlog", desc: "按时间线串起生活片段，轻松配乐", emoji: "📷" },
  { id: "mix", name: "混剪", desc: "卡音乐节拍快切，节奏感强", emoji: "🎵" },
  { id: "drama", name: "短剧 / 影视解说", desc: "按剧本对白和情节挑镜头", emoji: "🎬" },
  { id: "free", name: "自由剪辑", desc: "不套路，只按剧本顺序排", emoji: "✂️" },
];
// 开始创作：建空白草稿自己剪，只要基本信息和素材；AI 一键成片：再加剧本和成片类型，建好后直接进 粗剪
const STEPS_CREATE = ["基本信息", "素材"];
const STEPS_AI = ["基本信息", "素材", "剧本", "成片类型"];
export const ratioLabel = (r: string) => (r === "original" ? "原始" : r);
const SCRIPT_EXT = ".txt,.md,.srt,.vtt,.docx";

const baseName = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() || p;

/** 新建向导：基本信息（名称 / 帧率 / 画幅）→ 素材 →（AI 一键成片）剧本 → 成片类型 → 创建。分辨率导出时再选 */
export function NewWizard() {
  const mode = useCut((s) => s.wizard)!;
  const setWizard = useCut((s) => s.setWizard);
  const createProject = useCut((s) => s.createProject);
  const toast = useCut((s) => s.toast);
  const cloud = useCut((s) => s.cloud);
  const setLoginOpen = useCut((s) => s.setLoginOpen);

  const [step, setStep] = useState(() => {
    const s = Number(sessionStorage.getItem("cut-wizard-step") || 0);
    sessionStorage.removeItem("cut-wizard-step");
    return Math.min(s, (mode === "ai" ? STEPS_AI : STEPS_CREATE).length - 1);
  });
  const STEPS = mode === "ai" ? STEPS_AI : STEPS_CREATE;
  const [ratio, setRatio] = useState("original");
  const [fps, setFps] = useState(25);
  const [name, setName] = useState("");
  const [paths, setPaths] = useState<string[]>(() => {
    const raw = sessionStorage.getItem("cut-wizard-paths");
    sessionStorage.removeItem("cut-wizard-paths");
    return raw ? JSON.parse(raw) : [];
  });
  const [over, setOver] = useState(false);
  const [script, setScript] = useState("");
  const [idea, setIdea] = useState("");
  const [writing, setWriting] = useState(false);
  const [template, setTemplate] = useState(mode === "ai" ? "talk" : "free");
  const [creating, setCreating] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  const addPaths = (list: string[]) => setPaths((old) => [...old, ...list.filter((p) => !old.includes(p))]);

  useEffect(() => {
    const onFiles = (e: Event) => {
      addPaths((e as CustomEvent).detail as string[]);
      setStep((s) => (s === 0 ? 1 : s));
    };
    window.addEventListener("cut-files", onFiles);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setWizard(null);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("cut-files", onFiles);
      window.removeEventListener("keydown", esc);
    };
  }, [setWizard]);

  const importScriptFile = async (f: File) => {
    try {
      const buf = new Uint8Array(await f.arrayBuffer());
      let bin = "";
      for (let i = 0; i < buf.length; i += 0x8000) bin += String.fromCharCode(...buf.subarray(i, i + 0x8000));
      const r = await api.scriptExtract(f.name, btoa(bin));
      setScript(r.text);
      toast(`已导入剧本 · ${r.text.length} 字`, "ok");
    } catch (e: any) {
      toast(e.message || String(e), "err");
    }
  };

  const aiWrite = async () => {
    if (!cloud.loggedIn) {
      setLoginOpen(true);
      return;
    }
    setWriting(true);
    try {
      const r = await api.aiWrite(idea || script, template);
      setScript(r.text);
      toast(`AI 已写好剧本${r.cost > 0 ? ` · ${fmtPts(r.cost)} 积分` : ""}`, "ok");
    } catch (e: any) {
      toast(e.message || String(e), "err");
    } finally {
      setWriting(false);
    }
  };

  const create = async (e: React.MouseEvent) => {
    if (mode === "ai" && !script.trim()) {
      toast("AI 一键成片需要剧本：粘贴、导入或让 AI 帮写", "info");
      setStep(2);
      return;
    }
    burst(e.clientX, e.clientY, 30);
    setCreating(true);
    try {
      await createProject({ name: name.trim(), ratio, fps, script: mode === "ai" ? script.trim() : "", template }, paths);
      setWizard(null);
      // 带入剧本和分类，继续选声音和剪辑方法
      if (mode === "ai" && script.trim()) {
        useCut.getState().setAgentTab("rough");
        useFlow.setState({wizard:true});
      }
    } catch (err: any) {
      toast(err.message || String(err), "err");
    } finally {
      setCreating(false);
    }
  };

  const last = step === STEPS.length - 1;
  const cur = RATIOS.find((x) => x.r === ratio)!;

  return (
    <div className="modal-mask" onClick={() => !creating && setWizard(null)}>
      <div className="wizard" onClick={(e) => e.stopPropagation()}>
        <aside className="wz-side">
          <div className="wz-title">{mode === "ai" ? <><Wand2 /> AI 一键成片</> : <><Sparkles /> 开始创作</>}</div>
          <ol>
            {STEPS.map((s, i) => (
              <li key={s} className={i === step ? "on" : i < step ? "done" : ""} onClick={() => setStep(i)}>
                <i>{i < step ? <Check size={12} /> : i + 1}</i>
                <span>{s}</span>
                <em>{[`${name.trim() || "未命名"} · ${fps}fps`, paths.length ? `${paths.length} 项` : "可跳过", script ? `${script.length} 字` : mode === "ai" ? "必填" : "可跳过", TEMPLATES.find((t) => t.id === template)?.name][i]}</em>
              </li>
            ))}
          </ol>
          <img className="wz-cat" src="./brand/huahua-face-cut-256.png" alt="" />
        </aside>

        <div className="wz-main">
          <button className="btn ghost icon wz-x" onClick={() => setWizard(null)}><X /></button>

          {step === 0 && (
            <div className="wz-page">
              <h3>基本信息</h3>
              <div className="wz-row">
                <div className="field" style={{ flex: 1 }}><label>名称</label>
                  <input className="input" autoFocus placeholder="不填按时间命名" value={name} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === "Enter" && setStep(1)} />
                </div>
                <div className="field"><label>帧率</label>
                  <div className="seg">{FPS.map((f) => <button key={f} className={fps === f ? "on" : ""} onClick={() => setFps(f)}>{f}</button>)}</div>
                </div>
              </div>
              <div className="field"><label>画幅</label></div>
              <p className="wz-sub" style={{ marginTop: -4 }}>默认「原始」：画布就是素材的实际大小。分辨率不用现在选，导出时再定；画幅之后也能在编辑器里改。</p>
              <div className="ratio-cards">
                {RATIOS.map((x) => {
                  const k = x.w ? 54 / Math.max(x.w, x.h) : 0;
                  return (
                    <button key={x.r} className={`rcard ${x.r === ratio ? "on" : ""}`} onClick={() => setRatio(x.r)} onDoubleClick={() => setStep(1)}>
                      <div className="shape">{x.w ? <i style={{ width: x.w * k, height: x.h * k }} /> : <i className="orig" />}</div>
                      <b>{x.r === "original" ? "原始" : x.r}</b>
                      <span>{x.name === "原始" ? "推荐" : x.name}</span>
                      <em>{x.hint}</em>
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          {step === 1 && (
            <div className="wz-page">
              <h3>导入素材</h3>
              <p className="wz-sub">支持视频（mp4 / mov / mkv / avi / webm）、图片（jpg / png / webp）、音频（mp3 / wav / m4a / flac）。选文件夹会把里面（含子文件夹）的素材全部导入。也可以先跳过。</p>
              <div
                className={`wz-drop ${over ? "over" : ""}`}
                onDragOver={(e) => { e.preventDefault(); setOver(true); }}
                onDragLeave={() => setOver(false)}
                onDrop={(e) => {
                  e.preventDefault();
                  setOver(false);
                  const wv = (window as any).chrome?.webview;
                  if (wv?.postMessageWithAdditionalObjects && e.dataTransfer.files.length) wv.postMessageWithAdditionalObjects("files-dropped", e.dataTransfer.files);
                }}
              >
                <Upload size={30} />
                <b>把文件或文件夹拖到这里</b>
                <div className="wz-drop-btns">
                  <button className="btn" onClick={async () => addPaths(await native.pickFiles("media"))}><ImagePlus /> 选择文件</button>
                  <button className="btn" onClick={async () => addPaths(await native.pickFolders())}><FolderInput /> 选择文件夹</button>
                </div>
              </div>
              {paths.length > 0 && (
                <div className="wz-files">
                  {paths.map((p) => (
                    <div key={p} className="wz-file" title={p}>
                      {/\.[a-z0-9]{2,4}$/i.test(p) ? <Film size={14} /> : <FolderInput size={14} />}
                      <span>{baseName(p)}</span>
                      <em>{p}</em>
                      <button className="btn ghost icon" onClick={() => setPaths(paths.filter((x) => x !== p))}><X size={13} /></button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {step === 2 && (
            <div className="wz-page">
              <h3>剧本{mode === "ai" && <span className="chip hot" style={{ marginLeft: 8 }}>AI 成片必填</span>}</h3>
              <p className="wz-sub">AI 会按剧本挑镜头、出字幕和配音。可以粘贴、导入 txt / md / srt / docx，或者说一句想法让 AI 帮你写。</p>
              <div className="wz-script">
                <AutoText
                  className="input"
                  minRows={9}
                  maxRows={20}
                  placeholder={"每段一个镜头，例如：\n今天带你逛遍老城区【街景全景】\n先来这家开了三十年的面馆【店门口特写】"}
                  value={script}
                  onChange={(e) => setScript(e.target.value)}
                />
                <div className="wz-script-bar">
                  <button className="btn" onClick={() => fileRef.current?.click()}><FileText /> 导入剧本文件</button>
                  <input ref={fileRef} type="file" accept={SCRIPT_EXT} hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) importScriptFile(f); e.target.value = ""; }} />
                  <span className="grow" />
                  <span className="count">{script.length} 字</span>
                </div>
              </div>
              <div className="wz-ai">
                <Wand2 size={16} color="#ffc27a" />
                <input className="input" placeholder="说一句视频要讲什么，例如：给小区门口新开的咖啡店拍 45 秒探店" value={idea} onChange={(e) => setIdea(e.target.value)} onKeyDown={(e) => e.key === "Enter" && !writing && aiWrite()} />
                <button className="btn btn-glow" disabled={writing || !(idea.trim() || script.trim())} onClick={aiWrite}>
                  {writing ? <><Loader2 className="spin" /> 写作中</> : cloud.loggedIn ? "AI 帮写" : "AI 帮写（需工具箱账号）"}
                </button>
              </div>
            </div>
          )}

          {step === 3 && (
            <div className="wz-page">
              <h3>成片类型</h3>
              <p className="wz-sub">预选剧本剪辑的 Skill 分类；自己剪时只作记录，随时可改。</p>
              <div className="tpl-cards">
                {TEMPLATES.map((t) => (
                  <button key={t.id} className={`tcard ${template === t.id ? "on" : ""}`} onClick={() => setTemplate(t.id)}>
                    <span className="em">{t.emoji}</span>
                    <b>{t.name}</b>
                    <span>{t.desc}</span>
                  </button>
                ))}
              </div>
              <div className="wz-summary">
                <span>{cur.r === "original" ? "原始画幅（跟随素材）" : `${cur.r} ${cur.name}`}</span><span>{fps}fps</span>
                <span>{paths.length ? `${paths.length} 项素材` : "暂无素材"}</span><span>{script ? `剧本 ${script.length} 字` : "无剧本"}</span>
              </div>
            </div>
          )}

          <div className="wz-foot">
            {step > 0 && <button className="btn" onClick={() => setStep(step - 1)}><ArrowLeft /> 上一步</button>}
            <span className="grow" />
            {!last && <button className="btn ghost" onClick={create} disabled={creating}>直接创建</button>}
            {last ? (
              <button className="btn btn-glow wz-go" onClick={create} disabled={creating}>
                {creating ? <><Loader2 className="spin" /> 创建中</> : mode === "ai" ? <><Wand2 /> 创建并选择剪辑方案</> : <><Check /> 创建草稿</>}
              </button>
            ) : (
              <button className="btn btn-glow wz-go" onClick={() => setStep(step + 1)}>下一步 <ArrowRight /></button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
