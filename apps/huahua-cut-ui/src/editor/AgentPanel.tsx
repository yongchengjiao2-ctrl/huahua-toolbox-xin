import { useSpeech, speech, loadSpeech, mb } from "@/lib/speech";
import "./agent.css";
import { AudioCandidates, LocalExamples } from "./LocalAudio";
import { parseLocalEdit } from "@/lib/localEdit";
import { useLocalRounds, LocalSend } from "./LocalChat";
import { ChatRound,chatReason } from "./ChatRound";
import { ConfirmedTasks, useAgentSpend } from "./PublishedPlans";
import { ChatRefs, clipLabel } from "./ChatRefs";
import { AutoEditDialog, needsAutoEdit, type AutoDraft } from "./AutoEditDialog";
import { filmListed, type FilmQuote } from "../../../../packages/dialog-skills";
import { FilmSkillDialog, filmSkillFor } from "./FilmSkillDialog";
import { DialogGuide } from "./DialogGuide";
import { DialogStream } from "./DialogStream";
import { ChatSend } from "./ChatSend";
import { Composer } from "./Composer";
import { LookedAt } from "./LookedAt";
import { PlanCardView, type PlanState } from "./PlanCardView";
import { groupPlans, RunControls, StreamCard } from "./StreamCard";
import { LOCAL_SKILL, SkillPicker } from "./SkillPicker";
import { skillName, useAgentSkill } from "@/lib/agentSkill";
import { testPlan } from "./releasePrice";
import { PublishedAgent } from "./PublishedAgent";
import { ask } from "@/fx/confirm";
import { Check, Copy, Crosshair, FolderPlus, LogIn, MessageSquarePlus, RefreshCw, Square, Trash2, LoaderCircle, Pause, Play, Clock3 } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Seg } from "@hh/ui";
import { api, planSoundUrl } from "@/lib/api";
import { openExport } from "./ExportModal";
import { isHost, native } from "@/lib/native";
import { useCut, accountHint } from "@/lib/store";
import { pickTab as pickSoundTab } from "./design/state";
import type { AITask, ChatMsg, EditPlan, SkillInfo } from "@/lib/types";
import { when } from "@/lib/util";
import { crew, snapshot as crewVersion, subscribe as onCrew } from "./crew/state";
import { fmtPts } from "@/lib/store";
import { priceText } from "./AIGen";
import { TrialCard,useFlow } from "./ScriptFlow";
import { RoughCutTab } from "./RoughCut";

const SKILL_TEMPLATE = `---
name: my-skill
description: 什么时候用这个 Skill（一句话，编程工具据此判断）
---

# 我的剪辑方法

1. get_project 读取时间线
2. ……
`;

const presetName = (name:string) => ({"manju-single":"漫剧 · 单行字幕","manju-bilingual":"漫剧 · 中英双语"} as Record<string,string>)[name] || name;
export const soundSources = {
  cloud: "画面分析（收费）",
  local: "本机音效库（免费）",
  lx: "洛雪音乐（免费）",
};
type SoundSource = keyof typeof soundSources;

export function MethodPrompt() {
  const [client,setClient] = useState("");
  const [options,setOptions] = useState<SkillInfo[]>([]);
  const [sound,setSound] = useState<SoundSource>();
  const [folder,setFolder] = useState({path:"",count:0});
  const [scanning,setScanning] = useState(false);
  const [folderError,setFolderError] = useState("");
  const scanId = useRef(0);
  const ready = sound !== "local" || (!scanning && !!folder.path && folder.count > 0 && !folderError);
  async function scanFolder(pick:boolean) {
    const request=++scanId.current;
    setScanning(true);
    try {
      const path=pick ? await native.pickFolder(folder.path,"选择音乐音效库（支持共享盘，含子文件夹）") : (await api.soundFolder()).path;
      if(request!==scanId.current || !path)return;
      setFolder({path,count:0});
      const info=await api.soundFolder(path,true);
      if(request!==scanId.current)return;
      setFolder(info);
      setFolderError(info.count ? "" : "没有找到音频，请更换文件夹。");
    } catch(e) {
      if(request===scanId.current)setFolderError((e as Error).message);
    } finally {
      if(request===scanId.current)setScanning(false);
    }
  }
  const [method,setMethod] = useState("");
  const [saving,setSaving] = useState(false);
  const [error,setError] = useState("");
  const save = useCut(s => s.saveSettings);
  useEffect(() => {
    let sequence = 0;
    const connect = (e: Event) => {
      const request = ++sequence;
      setClient((e as CustomEvent<string>).detail);
      ++scanId.current;
      setScanning(false);
      setFolder({path:"",count:0});
      setFolderError("");
      const prefs = useCut.getState().settings;
      setSound(prefs.soundMode==="cloud"?"local":prefs.soundMode);
      setMethod(prefs.editingSkill || "");
      if (prefs.soundMode==="local") void scanFolder(false);
      setError("");
      setOptions([]);
      api.skills().then(x => {
        if (request === sequence) setOptions(x.skills);
      }).catch(() => {
        if (request === sequence) setError("没有读到剪辑方法，请从 MCP 设置重试");
      });
    };
    window.addEventListener("cut-method",connect);
    return () => { sequence++; window.removeEventListener("cut-method",connect); };
  },[]);
  if (!client) return null;

  async function confirmMethod() {
    if (!sound || !method || saving || !ready) return;
    setSaving(true);
    try {
      if(sound==="local"){
        await api.soundFolder(folder.path);
        window.dispatchEvent(new Event("cut-library-changed"));
      }
      await save({soundMode:sound, editingSkill:method, confirmMethod:true});
      setClient("");
      useCut.getState().toast(soundSources[sound]+" · "+presetName(method),"ok");
    } catch(e) { setError((e as Error).message || "未能保存，请重试"); }
    finally { setSaving(false); }
  }
  const buttons = {display:"grid",gridTemplateColumns:"repeat(auto-fit,minmax(min(134px,100%),1fr))",gap:6};
  return <div className="modal-mask" style={{zIndex:1250}}>
    <div className="modal method-prompt" role="dialog" aria-label="选择声音与字幕" style={{width:"min(560px,94vw)",maxHeight:"92vh"}}>
      <div className="hd">{client} · 剪辑方案</div>
      <div className="bd">
        <p>1　选择声音来源</p>
        <div style={buttons}>
          {(Object.keys(soundSources) as SoundSource[]).filter(k=>k!=="cloud").map(k =>
            <button key={k} disabled={saving} aria-pressed={sound===k} className={sound===k?"btn is-picked":"btn"}
              onClick={() => {
                setSound(k);
                if(k==="local" && !folder.path && !scanning)void scanFolder(false);
              }}>{soundSources[k]}</button>)}
        </div>
        {sound==="local" ? <div className="method-library">
          <div><strong>音乐音效库位置</strong>
            <button className="btn" disabled={saving || scanning} onClick={()=>void scanFolder(true)}>
              <FolderPlus size={14}/>{folder.path?"更换文件夹":"选择文件夹"}
            </button>
          </div>
          <div className="method-path">{folder.path || "请选择音乐和音效所在的文件夹"}</div>
          <small role="status">{scanning ? "正在读取目录…" : folderError || (folder.path ?
            "共 "+folder.count.toLocaleString()+" 个音频文件，含子文件夹。确认后记住此位置。" :
            "支持本机、共享文件夹和映射盘，只读取所选位置。")}</small>
        </div> : <small>{sound==="lx" ? "通过洛雪搜索，下载后添加到工程。" : sound==="cloud" ? "画面分析单独计费，选择方案不会上传或扣费。" : "请选择本次剪辑的声音来源。"}</small>}
        <p>2　选择字幕或本地 Skill</p>
        <div style={buttons}>
          {options.map(m => <button key={m.name} disabled={!sound || saving} aria-pressed={method===m.name}
            className={method===m.name?"btn is-picked":"btn"} onClick={() => setMethod(m.name)}>
            {presetName(m.name)}</button>)}
        </div>
        {error && <p role="alert">{error}</p>}
      </div>
      <div className="ft" style={{flexWrap:"wrap"}}>
        <button className="btn" disabled={saving} onClick={() => {setClient("");useCut.getState().openSettings("mcp");}}>管理 Skill</button>
        <button className="btn" disabled={saving} onClick={() => setClient("")}>稍后选择</button>
        <button className="btn btn-primary" disabled={!method || !sound || saving || !ready} onClick={confirmMethod}>确认选择</button>
      </div>
    </div>
  </div>;
}
export function SkillsCard() {
  const toast = useCut((s) => s.toast);
  const active=useCut(s=>s.settings.editingSkill);
  const save=useCut(s=>s.saveSettings);
  const [original,setOriginal]=useState("");
  const [list, setList] = useState<SkillInfo[]>([]);
  const [draft, setDraft] = useState<string | null>(null);
  const load = () => api.skills().then((r) => setList(r.skills)).catch(() => {});
  useEffect(() => { load(); }, []);
  const add = async (body: { path?: string; content?: string },update=false) => {
    try {
      const s = update ? await api.skillUpdate(original,body.content!) : await api.skillAdd(body);
      toast(`已保存 Skill · ${s.name}`, "ok");
      setDraft(null);
      await save({editingSkill:s.name});
      load();
    } catch (e: any) {
      toast(e.message || String(e), "err");
    }
  };
  const importFolder = async () => {
    const dir = await native.pickFolder("");
    if (dir) add({ path: dir });
  };
  const remove = async (name: string) => {
    if (!(await ask({ title: `删除 Skill「${name}」？`, ok: "删除", danger: true }))) return;
    await api.skillRemove(name).catch((e) => toast(e.message, "err"));
    if(active===name) await save({editingSkill:""});
    load();
  };
  return (
    <div className="skillcard">
      <div className="srow">
        <div className="sl"><b>我的 Skill</b><span>只给外接工具用。内置技能在「指令示例 → Skill」中调用</span></div>
        <div className="sr">
          <button className="btn" title="选一个含 SKILL.md 的文件夹" onClick={importFolder}>导入</button>
          <button className="btn" onClick={() => {setOriginal("");setDraft(SKILL_TEMPLATE)}}>新建</button>
        </div>
      </div>
      {draft !== null && (
        <div className="draft">
          <p className="sdesc">{original?"内置方法可另存副本，请为副本填写新的 name。本地方法可直接保存修改。":"填写唯一的 name、说明和剪辑步骤，保存到本机。"}</p>
          <textarea aria-label="Skill 全文" value={draft} spellCheck={false} onChange={(e) => setDraft(e.target.value)} />
          <div className="draft-ft">
            <button className="btn ghost" onClick={() => setDraft(null)}>取消</button>
            {list.some(m=>m.name===original&&m.source==="user")&&<button className="btn" onClick={()=>add({content:draft},true)}>保存修改</button>}
            <button className="btn btn-primary" onClick={() => add({ content: draft })}>{original?"另存到本机":"保存到本机"}</button>
          </div>
        </div>
      )}
      {list.length === 0 && draft === null && <p className="sdesc">导入或新建自己的剪辑方法，连接 MCP 的编程工具即可使用</p>}
      {list.map((s) => (
        <div key={s.name} className="method-row">
          <div title={s.description}><b>{presetName(s.name)}</b><em>{s.source==="builtin"?"内置":"本地"}</em></div>
          {s.source==="user"&&<button className="btn ghost icon" title="删除" aria-label={"删除 "+presetName(s.name)} onClick={() => remove(s.name)}><Trash2 /></button>}
          <button className="btn" onClick={async()=>{try{const {content}=await api.skillText(s.name);setOriginal(s.name);setDraft(content);requestAnimationFrame(()=>document.querySelector(".skillcard textarea")?.scrollIntoView({block:"center"}))}catch{toast("读取失败","err")}}}>查看与编辑</button>
          <button className={active===s.name?"btn is-picked":"btn"} aria-pressed={active===s.name} onClick={()=>save({editingSkill:s.name})}>{active===s.name?"已选用":"选用"}</button>
        </div>
      ))}
    </div>
  );
}

const PACES = [1, 1.5, 2, 5];

const PLAN_STATUS: Record<EditPlan["status"], string> = {
  pending: "等待确认", queued: "排队中", running: "正在执行", paused: "已暂停", done: "已完成",
  failed: "未应用", stopped: "已停止", discarded: "已取消",
};
/** 自己点「取消」没有原因；时间线变了被引擎作废的带原因 */
const planStatus = (plan: EditPlan) => plan.status === "discarded" && plan.error ? "已作废" : PLAN_STATUS[plan.status];
const planState = (plan: EditPlan): PlanState => plan.undone ? "undone" :
  plan.status === "pending" ? "confirm" : plan.status === "done" ? "done" :
  plan.status === "running" || plan.status === "queued" || plan.status === "paused" ? "running" : "stopped";

/** 每场的选条说明、缺的音效 */
function PlanNotes({ plan, open }: { plan: EditPlan; open: boolean }) {
  if (!plan.notes?.length) return null;
  return (
    <details className="pc__note" open={open}>
      <summary>剪辑说明（{plan.notes.length}）</summary>
      <dl tabIndex={0} aria-label="剪辑说明">{plan.notes.map((n, i) => <Fragment key={i}><dt>{n.title}</dt><dd>{n.text}</dd></Fragment>)}</dl>
    </details>
  );
}

/** 确认之前先听：新作的曲子、生成的音效、曲库里的音乐 */
function PlanSounds({ plan }: { plan: EditPlan }) {
  const sounds = plan.steps.flatMap((s, i) => s.previewSound ? [{ i, name: s.previewSound }] : s.op?.type === "add_media" ? [{ i, name: ((s.op.args as { media?: { name?: string } })?.media?.name || "声音").replace(/\.[a-z0-9]{2,4}$/i, "") }] : []);
  if (!sounds.length) return null;
  return (
    <details className="pc__note">
      <summary>试听新加的声音（{sounds.length}）</summary>
      <ul>{sounds.map((s) => <li key={s.i}><span>{s.name}</span><audio controls preload="none" src={planSoundUrl(plan.id, s.i)} aria-label={"试听 " + s.name} /></li>)}</ul>
    </details>
  );
}

/** 计划卡：等待确认 → 正在执行 → 已完成 / 已停止。悬停时在时间线上标出会改动的地方 */
export function PlanCard({ plan, compact, audioPreview }: { plan: EditPlan; compact?: boolean; audioPreview?: number }) {
  const settings = useCut((s) => s.settings);
  const onTop = useCut((s) => s.history.undoPlanId === plan.id);
  const job = useCut(s => plan.exportJobId ? s.exports.find(j => j.id === plan.exportJobId) : undefined);
  const delivery = !plan.dialogExport ? undefined : plan.status === "pending" ? plan.title :
    plan.status !== "done" ? undefined : plan.exportError ? "导出未启动" : !job ? "已提交导出" :
    ({ queued: "导出排队中", running: "正在导出", done: "成片已导出", failed: "导出失败", canceled: "已取消导出" } as const)[job.status];
  useSyncExternalStore(onCrew, crewVersion);
  const { planAction, setHoverPlan, select, seek, project } = useCut.getState();
  // 光标数和速度默认取「设置 → Agent 与执行」，这一次想改就在步骤里改
  const [own, setOwn] = useState<{ cursors?: number; pace?: number }>({});
  const cursors = own.cursors ?? settings.cursors, pace = own.pace ?? settings.pace;
  const [approving,setApproving]=useState(false);
  const [approvalError,setApprovalError]=useState("");
  useEffect(()=>{setApproving(false);setApprovalError("")},[plan.id,plan.status]);
  const approve = async (withExport: boolean) => {
    if (approving) return;
    setApproving(true);
    setApprovalError("");
    setHoverPlan(undefined);
    try {
      await api.approve(plan.id, cursors, pace, withExport);
    } catch (e) {
      setApprovalError(plan.taskId || plan.source === "对话改片" ? (e as Error).message : "未确认应用，请先核对草稿进度");
      setApproving(false);
    }
  };
  const total = plan.steps.length;
  const done = plan.steps.filter((s) => s.status === "done").length;
  const state = planState(plan);
  const marks = plan.marks || [];
  const cnt = (k: string) => marks.filter((m) => m.kind === k).length;
  const locate = () => {
    const ids = new Set(project?.tracks.flatMap((t) => t.clips.map((c) => c.id)) || []);
    const hit = marks.filter((m) => m.clipId && ids.has(m.clipId) && m.kind !== "shift");
    if (hit.length) select(hit.map((m) => m.clipId!));
    const first = [...marks].sort((a, b) => a.startUs - b.startUs)[0];
    if (first) seek(first.startUs);
  };
  // 每个正在干活的光标一行，和时间线上的光标同色同名
  const workers = [...crew.values()].filter((c) => c.key.startsWith(plan.id + ":")).map((c) => ({
    key: c.key, text: `${c.roleName} · ${c.verb}`, role: c.role,
  }));
  // 停止由卡片统一写一句；失败时引擎给的原因里已经写明第几步、时间线已恢复
  const restored = plan.status === "stopped" && /已恢复/.test(plan.error || "");
  const text = compact && plan.manual ? plan.summary || plan.title : [plan.title, plan.summary].filter(Boolean).join("。");
  const stat = [["修改", cnt("change")], ["新增", cnt("add")], ["删除", cnt("delete")], ["挪动", cnt("shift")]].filter(([, n]) => n);

  return (
    <div className={`plan ${plan.status}${plan.undone ? " undone" : ""}`} onMouseEnter={() => setHoverPlan(plan.id)} onMouseLeave={() => setHoverPlan(undefined)}>
      <PlanCardView
        state={state} title={state === "stopped" ? (plan.status === "failed" ? (plan.dialogExport && total === 1 ? "导出未启动" : "剪辑未应用") : plan.status === "discarded" ? planStatus(plan) : undefined) : delivery}
        total={total} done={done} text={text} steps={plan.steps} workers={workers} paused={plan.status === "paused"} queued={plan.status === "queued"}
        restored={restored} reason={restored ? undefined : plan.error} alert={(state === "confirm" && approvalError) || undefined}
        extra={<>
          <PlanNotes plan={plan} open={state === "confirm"} />
          {(state === "confirm" || plan.status === "done") && !!plan.notice && <p className="dialog-local-note">{plan.notice}</p>}
          {state === "confirm" && plan.dialogExport && total > 3 &&
            <p className="dialog-local-note">{plan.steps[total - 1].label}</p>}
          {plan.dialogExport && state === "done" && <div className="dialog-job" role="status">
            {job?.status === "running" && <><progress value={job.progress} max={1} />
              <span>{job.stage} {Math.round(job.progress * 100)}%</span></>}
            {job?.status === "done" && <>
              <span>{job.width} × {job.height} · {job.fps} 帧/秒<br/>{job.output}</span>
              {isHost && <div className="dialog-actions">
                <button type="button" className="btn go" onClick={() => native.openPath(job.output)}>播放成片</button>
                <button type="button" className="btn" onClick={() => native.revealPath(job.output)}>打开文件夹</button>
              </div>}
            </>}
            {(plan.exportError || job?.error) && <span className="is-bad">{plan.exportError || job?.error}</span>}
            {job && <button type="button" className="btn ghost" onClick={() => useCut.getState().setQueueOpen(true)}>查看导出任务</button>}
          </div>}
          {state === "confirm" && <PlanSounds plan={plan} />}
          {state === "confirm" && stat.length > 0 && (
            <div className="pc__d" aria-label="改动统计"><span>{stat.map(([n, v]) => `${n} ${v} 处`).join(" · ")}</span><button type="button" className="btn ghost" onClick={locate}><Crosshair /> 定位</button></div>
          )}
        </>}
        more={state === "confirm" && !audioPreview && (
          <div className="pc__o">
            <label>光标 <select className="sel" value={cursors} onChange={(e) => setOwn({ ...own, cursors: Number(e.target.value) })}>
              {[...new Set([1, 2, 4, 6, 8, 12, 16, cursors])].sort((a, b) => a - b).map((n) => <option key={n} value={n}>{n}</option>)}
            </select></label>
            <Seg size="sm" aria-label="执行速度" value={String(pace)} onChange={(v) => setOwn({ ...own, pace: Number(v) })} options={PACES.map((p) => ({ value: String(p), label: `${p}×` }))} />
          </div>
        )}
        hint={plan.dialogExport && plan.status === "done" && total > 1 ? "撤销剪辑不会删除已导出的文件" : state === "confirm" ? (audioPreview ? `共 ${audioPreview} 条` : undefined) : state === "running" && plan.status !== "queued" ? "停止后时间线回到执行前" : state === "done" && onTop ? (plan.offerExport ? "播放看看，满意就导出" : "播放看看，不满意可以整组撤销") : undefined}
        controls={state === "running" && plan.status !== "queued" && <RunControls pinned={plan.source === "对话改片"} paused={plan.status === "paused"} pace={plan.pace}
          act={(a, v) => a === "pace" ? void api.planPace(plan.id, v!).catch((e) => useCut.getState().toast(e.message, "info"))
            : a === "finish" ? void api.planFinish(plan.id).catch((e) => useCut.getState().toast(e.message, "info")) : void planAction(plan.id, a)} />}
        actions={
          state === "confirm" ? plan.dialogDirect ? <span className="dialog-hint">正在校验直接应用权限…</span> : <>
            <button type="button" className="btn" disabled={approving} onClick={() => planAction(plan.id, "discard")}>取消</button>
            {plan.dialogExport && total > 1 &&
              <button type="button" className="btn plan-export" disabled={approving} onClick={() => void approve(true)}>应用并导出</button>}
            <button type="button" className="btn go plan-apply" disabled={approving} onClick={() => void approve(!!plan.dialogExport && total === 1)}>
              {plan.dialogExport ? (total === 1 ? "确认导出" : "仅应用") : plan.manual && !plan.taskId ? "应用" : "执行"}
            </button>
          </> : state === "running" ? plan.source !== "对话改片" && plan.status === "queued" && <button type="button" className="btn" onClick={() => planAction(plan.id, "stop")}>取消排队</button> : <>
            {onTop && !plan.undone && <button type="button" className="btn" title="把这一轮的修改整组撤销" onClick={() => planAction(plan.id, "undo")}>撤销整组</button>}
            {onTop && state === "done" && !plan.undone && plan.exportLater &&
              <button type="button" className="btn go confirm-later" disabled={approving} onClick={async () => {
                setApproving(true);
                try { await api.dialogExport(plan.id); }
                catch (e) { useCut.getState().toast((e as Error).message, "info"); }
                finally { setApproving(false); }
              }}>导出 {plan.exportLater}</button>}
            {state === "done" && plan.offerExport && <button type="button" className="btn go" onClick={openExport}>导出成片</button>}
          </>
        }
      />
    </div>
  );
}

const EXAMPLES = ["整体节奏快一点", "开头加个标题", "去掉口播停顿", "把这段切短一点"];
/** 示例要和所选 Skill 能做的事对得上，不然点了只会得到「做不了」 */
const SKILL_EXAMPLES: Record<string, string[]> = {
  "agent-auto-cut": ["把开头的空白剪掉", "去掉口播停顿", "整体节奏快一点", "把选中的这段切短"],
  "agent-captions": ["按台词铺一版字幕", "检查字幕有没有错字", "太长的字幕拆成两句"],
  "agent-audio-polish": ["说话的时候把音乐压低", "把各段音量调到一致", "片头片尾加淡入淡出"],
  "agent-film-bilingual": ["按剧本剪成一条完整的片子", "挑出每场最好的一条，配好字幕和音乐", "节奏快一点，控制在两分钟以内"],
  "agent-render-qc": ["检查有没有黑帧和跳帧", "看看字幕有没有挡住脸", "没问题就导出成片"],
};
const LOCAL_EXAMPLES = ["为我增加一个背景音乐", "为我增加 5 条音效 从本地音效库中", "为我智能分割镜头", "为我增加一个花花工具箱字幕"];
export type ChatMode = "local" | "cloud";

function CopyMessage({text}: {text: string}) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1800);
    return () => clearTimeout(timer);
  }, [copied]);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // The desktop webview may have clipboard.writeText disabled.
      const before = document.activeElement as HTMLElement | null;
      const field = document.createElement("textarea");
      field.value = text;
      field.readOnly = true;
      field.style.cssText = "position:fixed;top:0;left:-9999px;opacity:0";
      document.body.appendChild(field);
      let ok = false;
      try { field.select(); ok = document.execCommand("copy"); } catch { /* handled below */ }
      finally { field.remove(); before?.focus({preventScroll: true}); }
      if (!ok) {
        useCut.getState().toast("复制失败，请选中文字后按 Ctrl+C", "info");
        return;
      }
    }
    setCopied(true);
  }
  if (!text) return null;
  return <button className="message-copy" type="button" title="复制文本" onClick={copy}>
    {copied ? <Check size={13} /> : <Copy size={13} />}<span aria-live="polite">{copied ? "已复制" : "复制文本"}</span>
  </button>;
}

function Bubble({ m, plan }: { m: ChatMsg; plan?: EditPlan }) {
  if (m.role === "user") {
    return (
      <div className="cm user">
        {!!m.selection?.length && <div className="chat-refs">{m.selection.length > 4 ? <span className="chat-token" title={m.selection.map(id=>clipLabel(id)).join("、")}>已选 {m.selection.length} 个片段</span> : m.selection.map((id) => <span key={id} className="chat-token">{clipLabel(id)}</span>)}</div>}
        <div className="bb">{m.text}</div>
        <CopyMessage text={m.text} />
      </div>
    );
  }
  return (
    <div className="cm bot">
      {!!m.frames?.length && <LookedAt frames={m.frames} />}
      {!m.frames?.length && !!m.looked?.length && <div className="looked">{m.looked.map((l) => <span key={l}>{l}</span>)}</div>}
      {m.text && <div className="bb">{m.text}</div>}
      {m.error && <div className="bb err">{m.error}</div>}
      {plan && <PlanCard plan={plan} compact />}
      <CopyMessage text={[m.text, m.error, plan?.summary || plan?.title, plan?.notice, plan?.error, plan?.exportError].filter((x, i, all) => x && all.indexOf(x) === i).join("\n")} />
      {!!m.cost && <small className="cost">云端 · {fmtPts(m.cost)} 积分</small>}
    </div>
  );
}

function TaskRow({ t, capName }: { t: AITask; capName: (id: string) => string }) {
  const live = t.status === "running" || t.status === "queued";
  return (
    <div className="trow">
      <div className="trow__h"><b>{t.capability === "roughcut" ? t.service || "粗剪" : capName(t.capability)}</b>
        <span className={t.status === "failed" ? "is-bad" : ""}>{t.status === "done" ? "已完成" : t.status === "failed" ? "没有完成" : t.status === "paused" ? "已暂停" : t.status === "queued" ? "排队中" : `${Math.round(t.progress * 100)}%`}</span></div>
      {live && <div className="pc__bar"><i style={{ width: `${Math.max(4, t.progress * 100)}%` }} /></div>}
      {live && t.stage && <p>{t.stage}</p>}
      {t.error && <p className="is-bad">{t.error}</p>}
      {t.status === "done" && t.result?.message && <p>{t.result.message}</p>}
    </div>
  );
}

/** 「任务」：这个草稿的剪辑计划历史和本机工具任务，新的在上 */
function TasksTab({ capName }: { capName: (id: string) => string }) {
  const pid = useCut((s) => s.project?.id);
  const plans = useCut((s) => s.plans);
  const tasks = useCut((s) => s.tasks);
  const mine = plans.filter((p) => p.projectId === pid && !p.taskId);
  const active = mine.filter((p) => ["pending", "queued", "running", "paused"].includes(p.status));
  const past = mine.filter((p) => !active.includes(p)).sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
  const local = Object.values(tasks).filter((t) => t.projectId === pid && !t.cloud && t.serviceId==="scenes.local").sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
  return (
    <div className="panel-body tasks" aria-label="任务">
      {!mine.length && !local.length && (
        <div className="tasks-none"><b>还没有任务</b><span>MCP 工具排出的剪辑计划，以及本机镜头分割，做过的都会列在这里。</span></div>
      )}
      {active.length > 0 && <section><h4>进行中</h4>{groupPlans(active).map((g) => g[0].streamId ? <StreamCard key={g[0].streamId} plans={mine.filter((p) => p.streamId === g[0].streamId).reverse().sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt))} /> : <PlanCard key={g[0].id} plan={g[0]} />)}</section>}
      {local.length > 0 && <section><h4>工具</h4>{local.map((t) => <TaskRow key={t.id} t={t} capName={capName} />)}</section>}
      {past.length > 0 && <section><h4>剪辑计划</h4>{groupPlans(past).map((g) => {
        const p = g[g.length - 1], steps = g.flatMap((x) => x.steps);
        return (
          <div className="trow" key={g[0].streamId || p.id}>
            <div className="trow__h"><b>{g.length > 1 ? `${g[0].title} 等 ${g.length} 批` : p.title}</b><span className={p.status === "failed" ? "is-bad" : ""}>{g.every((x) => x.undone) ? "已撤销" : p.status === "failed" && g.some((x) => x.status === "done") ? "有一批没有应用" : planStatus(p)}</span></div>
            <p>{[when(p.createdAt), p.source, `${steps.filter((s) => s.status === "done").length} / ${steps.length} 步`].filter(Boolean).join(" · ")}</p>
            {p.error && <p className="is-bad">{p.error}</p>}
            <details className="pc__s"><summary>查看步骤</summary><ol>{steps.map((s, i) => <li key={i} className={s.status}><span>{s.label}</span></li>)}</ol></details>
          </div>
        );
      })}</section>}
    </div>
  );
}

export const AGENT_TAB_LABELS = {
  chat: <span data-cut-entry="right.chat">对话改片</span>,
  mcp: <span>MCP</span>,
  rough: <span data-cut-entry="right.rough">方法</span>,
  tasks: <span>任务</span>,
};

const examples = ["智能分割镜头，分离音频", "分离音频，画面缩放106%", "字幕去标点", "添加背景音乐和音效", "自动调色，轻度美颜"];
const assemblyExamples = ["按导入顺序自动排片", "智能排片，跳过重复对白的素材", "自动排片并按镜头分割", "按导入顺序排片，按镜头分割，自动调色美颜，听写原声字幕，最后导出 1080P 成片"];
const needsTranslation = /(中英|双语|翻译|中文字幕|中文翻译|译成中文|译为中文|译成英文|译为英文|bilingual|translate)/i;
const existingSubtitles = /(?:去[掉除]?|清[除理]|没有|不要|删除|移除).{0,5}(?:标点|变电)|(?:保留|只留|仅留|切换到)(?:纯中文|纯英文|双语|中英双语)|(?:纯中文|纯英文)(?:版|版本)?[，,。 ]*$/;
function SpeechInstall({ retry }: { retry?: () => void }) {
  const status = useSpeech(s => s.status);
  const error = useSpeech(s => s.error);
  useEffect(() => { void loadSpeech(); }, []);
  if (!status) return null;
  const phase = status.state === "ready" ? status.english : status.state;
  const active = phase === "downloading" || phase === "installing";
  const basic = status.state === "ready";
  const enhanced = status.engine === "english" && status.english === "ready";
  return <div className="dialog-speech">
    <span role="status">{active ?
      `${phase === "installing" ? "正在安装" : "正在下载"} ${mb(status.doneBytes)} / ${mb(status.totalBytes)}` :
      status.state === "unsupported" ? "当前系统不支持本机听写。" :
      basic ? `${enhanced ? "英文增强" : "标准听写"}已就绪。${retry ? "可继续刚才的指令。" : "音频留在本机。"}` : "安装后即可在本机听写，音频不会上传。"}</span>
    {!active && (status.error || error) && <span role="alert">{status.error || error}</span>}
    <div className="dialog-actions">
      {basic && retry && !active && <button type="button" className="btn go" disabled={status.running} onClick={retry}>继续原指令</button>}
      {active ? <button type="button" className="btn" onClick={() => void speech.cancel()}>暂停下载</button> :
        status.state === "unsupported" ? null : !basic ?
          <button type="button" className="btn" onClick={() => void speech.install()}>{phase === "partial" ? "继续下载" : "安装本机识别"} · {mb(status.needBytes)}</button> :
          status.english !== "ready" ?
            <button type="button" className="btn" disabled={status.running} onClick={() => void speech.install(true)}>{phase === "partial" ? "继续下载英文增强" : "下载英文增强"} · {mb(status.needEnglishBytes)}</button> :
            <button type="button" className="btn" disabled={status.running} onClick={() => void speech.use(enhanced ? "standard" : "english")}>{enhanced ? "切换标准听写" : "启用英文增强"}</button>}
      <button type="button" className="btn ghost" onClick={() => useCut.getState().openSettings("edit")}>识别设置</button>
    </div>
  </div>;
}
const sentFields = "本机处理明确的编辑指令和音乐匹配。让 AI 选曲时只发送匿名选项、时长和节奏。其他需要模型时发送指令、选区、时间线参数和最近的模型对话。提及剧本时附上剧本，翻译前会单独询问。";

// Keep the controls pinned to the composer edge, even when the plan scrolls out of view.
// A generation can only be stopped. Only the local plan runner supports pause/resume.
function DialogActivity({ plan, stage, starting }: { plan?: EditPlan; stage?: string; starting: boolean }) {
  const [seconds, setSeconds] = useState(0);
  const [acting, setActing] = useState(false);
  const paused = plan?.status === "paused";
  const queued = plan?.status === "queued";
  useEffect(() => {
    if (paused) return;
    let last = performance.now();
    const id = window.setInterval(() => {
      const n = Math.floor((performance.now() - last) / 1000);
      if (n > 0) { last += n * 1000; setSeconds(s => s + n); }
    }, 1000);
    return () => window.clearInterval(id);
  }, [paused]);
  const done = plan?.steps.filter(s => s.status === "done" || s.status === "skipped").length ?? 0;
  const total = plan?.steps.length ?? 0;
  const label = paused ? "已暂停" : queued ? "等待执行" : plan ? "正在应用" : starting ? "正在发送" : "正在改片";
  const detail = plan ? (queued ? "等待上一项任务完成" :
    plan.steps.find(s => s.status === "running")?.label || plan.steps.find(s => s.status === "waiting")?.label || "正在保存时间线")
    : stage || (starting ? "正在提交改片指令" : "正在准备改片方案");
  const act = async (action: "pause" | "resume" | "stop") => {
    if (acting) return;
    setActing(true);
    try {
      if (plan) await useCut.getState().planAction(plan.id, action);
      else await useCut.getState().stopChat();
    } finally { setActing(false); }
  };
  const Icon = paused ? Pause : queued ? Clock3 : LoaderCircle;
  return <div className={"dialog-activity" + (paused ? " is-paused" : "")}>
    <div className="dialog-activity-title">
      <Icon className={!paused && !queued ? "is-running" : ""} size={16} aria-hidden />
      <strong role="status">{label}</strong>
      {total > 0 && <span>已完成 {done}/{total} 步</span>}
      <time aria-label="本轮用时">{Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}</time>
    </div>
    <div className="dialog-activity-detail" title={detail}>{detail}</div>
    {total > 0 && <progress aria-label="写入时间线进度" value={done} max={total} />}
    <div className="dialog-activity-controls">
      {plan && !queued && <button className="btn activity-pause" type="button" disabled={acting}
        onClick={() => void act(paused ? "resume" : "pause")}>
        {paused ? <><Play />继续</> : <><Pause />暂停</>}
      </button>}
      <button className="btn activity-stop" type="button" disabled={acting || starting}
        title={plan && !queued ? "停止并撤回本轮未完成的剪辑" : undefined}
        onClick={() => void act("stop")}><Square fill="currentColor" />{queued ? "取消排队" : plan ? "停止执行" : "停止生成"}</button>
    </div>
  </div>;
}

function DialogPanel({ pid, visible }: { pid: string; visible: boolean }) {
  const project = useCut(s => s.project);
  const chat = useCut(s => s.chat?.projectId === pid ? s.chat : undefined);
  const plans = useCut(s => s.plans);
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [speechOpen, setSpeechOpen] = useState(false);
  const [autoDraft, setAutoDraft] = useState<AutoDraft>();
  useEffect(() => {setAutoDraft(undefined);}, [pid, visible]);
  const [status, setStatus] = useState<Awaited<ReturnType<typeof api.dialogStatus>>>();
  const [reload, setReload] = useState(0);
  const scroll = useRef<HTMLDivElement>(null);
  const sendingRef = useRef(false);
  const chatPlans = plans.filter(p => p.projectId === pid && p.source === "对话改片");
  const running = chatPlans.find(p => p.status === "running" || p.status === "paused") || chatPlans.find(p => p.status === "queued");
  const generating = sending || !!chat?.busy;
  const busy = generating || !!running;
  const entries = chat?.messages || [];
  const lastReply = entries.at(-1);
  useEffect(() => {
    if (lastReply?.role === "assistant" && lastReply.text?.startsWith("已刷新本机库")) {
      window.dispatchEvent(new Event("cut-library-changed"));
    }
  }, [lastReply?.id, lastReply?.text]);
  const hasClip = !!project?.tracks.some(track => track.clips.length > 0);
  const direct = useCut(s => !!s.settings.dialogAutoApply);
  const videoCount = project?.media?.filter(m => m.kind === "video").length || 0;
  const canStart = hasClip || videoCount > 0;
  useEffect(() => {
    if (!visible) return;
    const c = new AbortController();
    let seq = 0;
    const check = () => {
      const current = ++seq;
      void api.dialogStatus(c.signal).then(result => {
        if (!c.signal.aborted && current === seq) setStatus(result);
      }).catch(() => {
        if (!c.signal.aborted && current === seq) setStatus({ ready: false, message: "未能读取对话服务，请重试" });
      });
    };
    check();
    window.addEventListener("focus", check);
    return () => { c.abort(); window.removeEventListener("focus", check); };
  }, [pid, visible, reload]);
  useLayoutEffect(() => {
    if (visible && scroll.current) scroll.current.scrollTop = scroll.current.scrollHeight;
  }, [entries.length, busy, visible, chat?.live?.text, chat?.stage, chat?.live?.kinds?.length]);
  const reason = busy ? "上一条指令正在处理" : !status ? "正在检查对话服务" : !status.ready ? status.message || "对话服务暂不可用" :
    !canStart ? "请先导入视频或添加时间线片段" : !text.trim() ? "请输入改片指令" : "";
  const send = async (override?: string, guided?: AutoDraft, quote?: FilmQuote) => {
    const request = (override ?? text).trim();
    if (!request || busy || !canStart || !status?.ready || sendingRef.current || !project) return;
    const film = guided?.film ?? filmSkillFor(request);
    if (film && !filmListed(film, status.film)) {
      useCut.getState().toast("站长已下架「漫剧一键成片」", "info");
      return;
    }
    if (!guided && (film || needsAutoEdit(request))) {
      const refs = useCut.getState().selection;
      if (useCut.getState().inside.length) {
        useCut.getState().toast("请先回到主时间线，再选择要自动剪辑的片段", "info");
        return;
      }
      const main = project.tracks.find(track => track.main);
      const selected = main?.clips.filter(c => refs.includes(c.id) && c.kind === "video") ?? [];
      if (refs.length && selected.length !== refs.length) {
        useCut.getState().toast("请只选中主轨视频，或取消选择后自动剪辑主轨", "info");
        return;
      }
      const sources = selected.length ? selected : main?.clips.length ? main.clips : project.media.filter(m => m.kind === "video" && m.durationUs > 0);
      const imported = !main?.clips.length && film ? sources.length : undefined;
      if (film && (!sources.length || (imported && hasClip))) {
        useCut.getState().toast("请先将需要处理的视频放到主轨", "info");
        return;
      }
      setAutoDraft({id: pid, rev: project.rev, refs: JSON.stringify(refs), film, fromInput: !override,
        imported, original: film ? request : undefined,
        durationUs: sources.reduce((sum, v) => sum + (v.durationUs || 0), 0),
        scope: imported ? "主轨为空，选择素材后显示报价" : selected.length ? `已选 ${selected.length} 段主轨视频` : main?.clips.length ? `整条主轨 · ${main.clips.length} 个片段` : `按导入顺序排列 ${videoCount} 个视频`,
        hasCaptions: project.tracks.some(t => t.kind === "text" && !t.hidden && t.clips.length > 0),
      });
      return;
    }
    sendingRef.current = true;
    setSending(true);
    try {
      const translate = film === "comic" || (!request.startsWith("电商一键成片") && needsTranslation.test(request) && (!existingSubtitles.test(request) || /翻译|译成|生成|听写|转写|识别|补全|补齐|加上|添加|转成|改成/.test(request)));
      if (translate && !(await ask({ title: "允许本轮使用模型翻译字幕？", body: "若本轮需要翻译，会把选区内缺少译文的字幕或本机听写的对白文字分批发给后台绑定的模型。视频和音频保留在本机。只需本机听写时，请改为「识别原声字幕」。", ok: "允许并发送" }))) return;
      const now = useCut.getState();
      if (guided && (now.inside.length || now.project?.id !== guided.id || now.project?.rev !== guided.rev || JSON.stringify(now.selection) !== guided.refs)) {
        now.toast("草稿或选区已变，请核对后重新选择自动剪辑方案", "info");
        setAutoDraft(undefined);
        return;
      }
      if (now.project?.id === pid && await now.sendChat(request, translate, quote)) {
        if (!override || guided?.fromInput) setText("");
        if (guided) setAutoDraft(undefined);
      }
    } finally {
      setSending(false);
      sendingRef.current = false;
    }
  };
  const reset = async () => {
    if (busy || !(await ask({ title: "清空当前草稿的对话记录？", ok: "清空", danger: true }))) return;
    if (useCut.getState().project?.id === pid) await useCut.getState().resetChat();
  };
  return <div className="agent cut-dialog" hidden={!visible}>
    {visible && autoDraft?.id === pid && (autoDraft.film
      ? <FilmSkillDialog draft={autoDraft} film={autoDraft.film} cancel={() => setAutoDraft(undefined)}
          submit={(command, quote) => send(command, autoDraft, quote)} busy={sending} />
      : <AutoEditDialog draft={autoDraft} cancel={() => setAutoDraft(undefined)}
          submit={command => void send(command, autoDraft)} />)}
    <div className="chat-body" ref={scroll} role="log" aria-label="改片对话记录">
      {!entries.length && <div className="chat-hello">
        <img src="/brand/huahua-face-cut-256.png" alt="" />
        <b>想怎么改这段视频？</b>
        <span>{hasClip ? (direct ? "校验通过后直接应用到时间线。可整组撤销，导出前需确认。" : "可处理选中片段或整条主轨。预览确认后才会应用。") : videoCount ? `已导入 ${videoCount} 份视频，可以直接用对话排片。` : "先导入视频，再告诉我怎么排片。"}</span>
        <div className="ex">{(hasClip ? examples : assemblyExamples).map(t => <button type="button" key={t} onClick={() => setText(t)}>{t}</button>)}</div>
      </div>}
      {entries.map((m, i) => {
        const plan = chatPlans.find(p => p.id === m.planId);
        return <Fragment key={m.id}>
          <Bubble m={m} plan={plan} />
          {i === entries.length - 1 && m.role === "assistant" &&
            /本机库|本地库|本地音乐库|本地音效库|专用音效目录|工具箱音乐索引|工具箱索引中|检查音频库/.test([m.error, m.text, plan?.notice].join(" ")) &&
            <div className="dialog-choices" role="group" aria-label="音乐音效库操作">
              <button className="btn" type="button" onClick={() => {
                pickSoundTab("local");
                useCut.getState().setLeftTab("music");
                window.dispatchEvent(new Event("cut-library-home"));
              }}><FolderPlus />打开本机库</button>
              <button className="btn" type="button" disabled={busy || !status?.ready || !canStart}
                onClick={() => void send("检查本地音效库")}><RefreshCw />重新扫描</button>
            </div>}
          {m.planId && !plan && <small className="dialog-hint">本次方案已结束，当前草稿以时间线为准。</small>}
          {m.choices?.length && i === entries.length - 1 ? <div className="dialog-choices" role="group" aria-label="选择字幕语言">
          {m.choices.map(choice => <button key={choice} type="button" className="btn" disabled={busy || !status?.ready}
            onClick={() => void send(choice)}>{choice.split("，")[0]}</button>)}
        </div> : null}
        {!speechOpen && m.error && i === entries.length - 1 && /本机语音识别|正在安装本机/.test(m.error) && <SpeechInstall retry={() => {
          const prev = entries[i - 1], now = useCut.getState();
          if (!prev || prev.role !== "user" || now.project?.id !== pid) return;
          if (prev.choiceRev !== now.project.rev || (prev.selection ?? []).join(",") !== now.selection.join(",")) {
            setText(prev.text);
            now.toast("草稿或选区已变，已填回原指令，请核对后再发送", "info");
            return;
          }
          void send(prev.text);
        }} />}
          {m.error && entries[i-1]?.role === "user" && <button className="btn ghost dialog-retry" disabled={busy} onClick={() => setText(entries[i-1].text)}>重新编辑指令</button>}
        </Fragment>;
      })}
      {chatPlans.filter(p => !entries.some(m => m.planId === p.id) && p.status !== "discarded").map(p => <PlanCard key={p.id} plan={p} compact />)}
      {generating && !running && (visible && chat?.busy && chat.live && project ?
        <DialogStream project={project} chat={chat} /> :
        <div role="status" className="dialog-hint">{chat?.stage || "正在准备改片方案…"}</div>)}
    </div>
    {status && !status.ready && <div className="dialog-warning" role="status">
      <span>{status.message}</span>
      <button className="btn ghost" onClick={() => { setStatus(undefined); setReload(n => n + 1); }}><RefreshCw size={13} /> 重试</button>
    </div>}
    {busy ? <DialogActivity key={running?.id || "generating"} plan={running} stage={chat?.stage}
      starting={!running && !chat?.busy} /> : <>
    <div className="dialog-tools">
    <button type="button" className="dialog-mode" title="执行设置" aria-label="对话改片执行设置" onClick={() => useCut.getState().openSettings("agent")}>
      <span className="dialog-dot" /> 流式输出 <span>·</span> {direct ? "直接应用" : "预览后应用"} <span>›</span>
    </button>
    <DialogGuide fees={status?.fees} film={status?.film} disabled={!canStart || !status?.ready} run={name => void send(name)} insert={value => setText(prior => prior.trim() ? prior.trim().replace(/[，,。]+$/, "") + "，" + value : value)} />
    </div>
    {speechOpen && <div className="dialog-speech-setup"><SpeechInstall /></div>}
    <Composer text={text} setText={setText} busy={busy} placeholder="输入改片要求，@ 引用片段"
      skill={<span className="dialog-model" title={status?.model}>{status?.model || "对话改片"}</span>}
      send={<ChatSend scope={sentFields} reason={reason} price="不扣积分" onSend={() => void send()} />}
      foot={<><span>{canStart ? "Enter 发送，Shift + Enter 换行" : "先导入视频"}</span><i />
        <button className="btn ghost dialog-hear" type="button" aria-expanded={speechOpen} onClick={() => setSpeechOpen(!speechOpen)}>本机听写</button>
        <button className="btn icon" type="button" title="新对话" aria-label="新对话" disabled={busy || !entries.length} onClick={reset}><MessageSquarePlus /></button></>}
    />
    </>}
  </div>;
}

/** 对话改片和 MCP 计划各自展示，切换时保留正在编辑的指令。 */
export function AgentPanel() {
  const { project, plans, agentTab, catalog, openSettings, agentOpen } = useCut();
  const mine = plans.filter(p => p.projectId === project?.id && p.source !== "对话改片" && !p.taskId && p.status !== "discarded");
  return <>
    {project && <DialogPanel key={project.id} pid={project.id} visible={agentTab === "chat" && agentOpen} />}
    {agentTab === "tasks" && <TasksTab capName={id => catalog?.capabilities.find(c => c.id === id)?.name || id} />}
    {agentTab === "rough" && <div className="panel-body tasks"><SkillsCard /></div>}
    {agentTab === "mcp" && <div className="panel-body tasks">
      <section><h4>本机 MCP 剪辑</h4>
        <p className="dialog-hint">在已连接的编程工具中输入要求，在这里查看剪辑计划。</p>
        <button className="btn plan-apply" onClick={() => openSettings("mcp")}>MCP 连接设置</button>
      </section>
      {groupPlans(mine).map(g => g[0].streamId ? <StreamCard key={g[0].streamId} plans={g} /> : <PlanCard key={g[0].id} plan={g[0]} />)}
    </div>}
  </>;
}
