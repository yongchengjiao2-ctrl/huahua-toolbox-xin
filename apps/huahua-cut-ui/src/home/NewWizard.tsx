import { useFlow } from "@/editor/ScriptFlow";
import { ArrowLeft, ArrowRight, Check, FileText, Film, FolderInput, ImagePlus, Upload, Wand2, X } from "lucide-react";
import { Button, CatFace, Chip, Dialog, Field, IconButton, Input, Seg } from "@hh/ui";
import { AutoText } from "@/ui/AutoText";
import { useEffect, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { discardStaged, native, takeDrop } from "@/lib/native";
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

  // 关掉向导时，读入的素材一起清掉；还在读的，读完再清
  const open = useRef(true);
  const live = useRef(paths);
  live.current = paths;
  const close = () => {
    open.current = false;
    discardStaged(live.current);
    setWizard(null);
  };
  const busyRef = useRef(false);
  busyRef.current = creating;
  const addPaths = (list: string[]) => !open.current ? discardStaged(list) : setPaths((old) => [...old, ...list.filter((p) => !old.includes(p))]);

  useEffect(() => {
    const onFiles = (e: Event) => {
      e.preventDefault();
      addPaths((e as CustomEvent).detail as string[]);
      setStep((s) => (s === 0 ? 1 : s));
    };
    window.addEventListener("cut-files", onFiles);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !busyRef.current && close();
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
      open.current = false; // 交给草稿了，不再由向导清理
      await createProject({ name: name.trim(), ratio, fps, script: mode === "ai" ? script.trim() : "", template }, paths);
      setWizard(null);
      // 带入剧本和分类，继续选声音和剪辑方法
      if (mode === "ai" && script.trim()) {
        useCut.getState().setAgentTab("rough");
        useFlow.setState({wizard:true});
      }
    } catch (err: any) {
      open.current = true;
      toast(err.message || String(err), "err");
    } finally {
      setCreating(false);
    }
  };

  const last = step === STEPS.length - 1;
  const cur = RATIOS.find((x) => x.r === ratio)!;

  return (
    <Dialog
      open
      width={900}
      className="wizard-dialog"
      closeOnMask={!creating}
      onClose={() => !creating && close()}
      title={mode === "ai" ? "AI 一键成片" : "新建项目"}
      description={mode === "ai" ? "素材 + 剧本，AI 出一版粗剪；每一步都能跳过，之后在编辑器里补" : "建一个空白项目，自己在时间线上剪"}
      footer={<div className="wz-foot">
            {step > 0 && <Button icon={<ArrowLeft />} onClick={() => setStep(step - 1)}>上一步</Button>}
            <span className="grow" />
            {!last && <Button variant="ghost" onClick={create} disabled={creating}>直接创建</Button>}
            {last ? (
              <Button variant="primary" className="wz-go" onClick={create} loading={creating} icon={mode === "ai" ? <Wand2 /> : <Check />}>
                {creating ? "创建中" : mode === "ai" ? "创建并选择剪辑方案" : "创建项目"}
              </Button>
            ) : (
              <Button variant="primary" className="wz-go" iconRight={<ArrowRight />} onClick={() => setStep(step + 1)}>下一步</Button>
            )}
          </div>}
    >
      <div className="wizard">
        <aside className="wz-side">
          <ol>
            {STEPS.map((s, i) => (
              <li key={s} className={i === step ? "on" : i < step ? "done" : ""} onClick={() => setStep(i)}>
                <i>{i < step ? <Check size={12} /> : i + 1}</i>
                <span>{s}</span>
                <em>{[`${name.trim() || "未命名"} · ${fps}fps`, paths.length ? `${paths.length} 项` : "可跳过", script ? `${script.length} 字` : mode === "ai" ? "必填" : "可跳过", TEMPLATES.find((t) => t.id === template)?.name][i]}</em>
              </li>
            ))}
          </ol>
          <CatFace size={112} className="wz-cat" />
        </aside>

        <div className="wz-main">

          {step === 0 && (
            <div className="wz-page">
              <h3>基本信息</h3>
              <div className="wz-row">
                <Field label="名称" extra="选填" className="wz-grow">
                  <Input autoFocus placeholder="不填按时间命名" value={name} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === "Enter" && setStep(1)} />
                </Field>
                <Field label="帧率">
                  <Seg aria-label="帧率" value={String(fps)} onChange={(v) => setFps(Number(v) as typeof fps)} options={FPS.map((f) => ({ value: String(f), label: `${f}` }))} />
                </Field>
              </div>
              <Field label="画幅" hint="默认「原始」：画布就是素材的实际大小。分辨率不用现在选，导出时再定；画幅之后也能在编辑器里改。">
                <span />
              </Field>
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
                  takeDrop(e.dataTransfer);
                }}
              >
                <Upload size={30} />
                <b>把文件或文件夹拖到这里</b>
                <div className="wz-drop-btns">
                  <Button icon={<ImagePlus />} onClick={async () => addPaths(await native.pickFiles("media"))}>选择文件</Button>
                  <Button icon={<FolderInput />} onClick={async () => addPaths(await native.pickFolders())}>选择文件夹</Button>
                </div>
              </div>
              {paths.length > 0 && (
                <div className="wz-files">
                  {paths.map((p) => (
                    <div key={p} className="wz-file" title={p}>
                      {/\.[a-z0-9]{2,4}$/i.test(p) ? <Film size={14} /> : <FolderInput size={14} />}
                      <span>{baseName(p)}</span>
                      {!/[\\/]uploads[\\/][0-9a-f]{16}[\\/]/.test(p) && <em>{p}</em>}
                      <IconButton size="sm" label="移除" icon={<X />} onClick={() => { discardStaged([p]); setPaths(paths.filter((x) => x !== p)); }} />
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {step === 2 && (
            <div className="wz-page">
              <h3>剧本{mode === "ai" && <Chip tone="accent" size="sm" style={{ marginLeft: 8 }}>AI 成片必填</Chip>}</h3>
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
                  <Button size="sm" icon={<FileText />} onClick={() => fileRef.current?.click()}>导入剧本文件</Button>
                  <input ref={fileRef} type="file" accept={SCRIPT_EXT} hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) importScriptFile(f); e.target.value = ""; }} />
                  <span className="grow" />
                  <span className="count">{script.length} 字</span>
                </div>
              </div>
              <div className="wz-ai">
                <Input className="wz-grow" prefix={<Wand2 />} placeholder="说一句视频要讲什么，例如：给小区门口新开的咖啡店拍 45 秒探店" value={idea} onChange={(e) => setIdea(e.target.value)} onKeyDown={(e) => e.key === "Enter" && !writing && aiWrite()} />
                {/* 一屏只留一个白色主按钮（底部「下一步 / 创建」），这里用中性按钮 */}
                <Button loading={writing} disabled={!(idea.trim() || script.trim())} onClick={aiWrite}>
                  {writing ? "写作中" : cloud.loggedIn ? "AI 帮写" : "AI 帮写（需工具箱账号）"}
                </Button>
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
                <span>{paths.length ? `${paths.length} 项素材` : "未导入素材"}</span><span>{script ? `剧本 ${script.length} 字` : "无剧本"}</span>
              </div>
            </div>
          )}

        </div>
      </div>
    </Dialog>
  );
}
