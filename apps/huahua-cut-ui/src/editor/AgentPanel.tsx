import { AudioCandidates, LocalExamples } from "./LocalAudio";
import { parseLocalEdit } from "@/lib/localEdit";
import { useLocalRounds, LocalSend } from "./LocalChat";
import { ChatRound,chatReason } from "./ChatRound";
import { ConfirmedTasks, useAgentSpend } from "./PublishedPlans";
import { ChatRefs, clipLabel } from "./ChatRefs";
import { ChatSend } from "./ChatSend";
import { Composer } from "./Composer";
import { LookedAt } from "./LookedAt";
import { PlanCardView, type PlanState } from "./PlanCardView";
import { LOCAL_SKILL, SkillPicker } from "./SkillPicker";
import { skillName, useAgentSkill } from "@/lib/agentSkill";
import { testPlan } from "./releasePrice";
import { PublishedAgent } from "./PublishedAgent";
import { ask } from "@/fx/confirm";
import { Check, Crosshair, FolderPlus, LogIn, MessageSquarePlus, Square, Trash2 } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Seg } from "@hh/ui";
import { api, planSoundUrl } from "@/lib/api";
import { openExport } from "./ExportModal";
import { native } from "@/lib/native";
import { useCut, accountHint } from "@/lib/store";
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
      setSound(prefs.soundMode);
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
          {(Object.keys(soundSources) as SoundSource[]).map(k =>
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
        <div className="sl"><b>我的 Skill</b><span>只给外接工具用。内置 Agent 的 Skill 由后台发布</span></div>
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
  const sounds = plan.steps.flatMap((s, i) => s.op?.type === "add_media" ? [{ i, name: ((s.op.args as { media?: { name?: string } })?.media?.name || "声音").replace(/\.[a-z0-9]{2,4}$/i, "") }] : []);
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
  useSyncExternalStore(onCrew, crewVersion);
  const { planAction, setHoverPlan, select, seek, project } = useCut.getState();
  // 光标数和速度默认取「设置 → Agent 与执行」，这一次想改就在步骤里改
  const [own, setOwn] = useState<{ cursors?: number; pace?: number }>({});
  const cursors = own.cursors ?? settings.cursors, pace = own.pace ?? settings.pace;
  const [approving,setApproving]=useState(false);
  const [approvalError,setApprovalError]=useState("");
  useEffect(()=>{setApproving(false);setApprovalError("")},[plan.id,plan.status]);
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
        state={state} title={state === "stopped" ? (plan.status === "failed" ? "剪辑未应用" : plan.status === "discarded" ? planStatus(plan) : undefined) : undefined}
        total={total} done={done} text={text} steps={plan.steps} workers={workers} paused={plan.status === "paused"} queued={plan.status === "queued"}
        restored={restored} reason={restored ? undefined : plan.error} alert={(state === "confirm" && approvalError) || undefined}
        extra={<>
          <PlanNotes plan={plan} open={state === "confirm"} />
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
        hint={state === "confirm" ? (audioPreview ? `共 ${audioPreview} 条` : undefined) : state === "running" && plan.status !== "queued" ? "停止后时间线回到执行前" : state === "done" && onTop ? (plan.offerExport ? "播放看看，满意就导出" : "播放看看，不满意可以整组撤销") : undefined}
        actions={
          state === "confirm" ? <>
            <button type="button" className="btn" disabled={approving} onClick={() => planAction(plan.id, "discard")}>取消</button>
            <button type="button" className="btn go plan-apply" disabled={approving} onClick={async () => {
              if (approving) return;
              setApproving(true);
              setApprovalError("");
              setHoverPlan(undefined);
              try {
                await api.approve(plan.id, cursors, pace);
              } catch (e) {
                setApprovalError(plan.taskId ? (e as Error).message : "未确认应用，请先核对草稿进度");
                setApproving(false);
              }
            }}>{plan.manual && !plan.taskId ? "应用" : "执行"}</button>
          </> : state === "running" ? <>
            {plan.status === "running" && <button type="button" className="btn ghost" onClick={() => planAction(plan.id, "pause")}>暂停</button>}
            {plan.status === "paused" && <button type="button" className="btn" onClick={() => planAction(plan.id, "resume")}>继续</button>}
            <button type="button" className="btn" onClick={() => planAction(plan.id, "stop")}>{plan.status === "queued" ? "取消排队" : "停止执行"}</button>
          </> : <>
            {onTop && !plan.undone && <button type="button" className="btn" title="把这一轮的修改整组撤销" onClick={() => planAction(plan.id, "undo")}>撤销整组</button>}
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

function Bubble({ m, plan }: { m: ChatMsg; plan?: EditPlan }) {
  if (m.role === "user") {
    return (
      <div className="cm user">
        {!!m.selection?.length && <div className="chat-refs">{m.selection.map((id) => <span key={id} className="chat-token">{clipLabel(id)}</span>)}</div>}
        <div className="bb">{m.text}</div>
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
  const mine = plans.filter((p) => p.projectId === pid);
  const active = mine.filter((p) => ["pending", "queued", "running", "paused"].includes(p.status));
  const past = mine.filter((p) => !active.includes(p)).sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
  const local = Object.values(tasks).filter((t) => t.projectId === pid).sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
  return (
    <div className="panel-body tasks" aria-label="任务">
      {!mine.length && !local.length && (
        <div className="tasks-none"><b>还没有任务</b><span>对话、粗剪向导和外接工具排出的剪辑计划，以及响度统一、镜头分割这些本机工具，做过的都会列在这里。</span></div>
      )}
      {active.length > 0 && <section><h4>进行中</h4>{active.map((p) => <PlanCard key={p.id} plan={p} />)}</section>}
      {local.length > 0 && <section><h4>工具</h4>{local.map((t) => <TaskRow key={t.id} t={t} capName={capName} />)}</section>}
      {past.length > 0 && <section><h4>剪辑计划</h4>{past.map((p) => (
        <div className="trow" key={p.id}>
          <div className="trow__h"><b>{p.title}</b><span className={p.status === "failed" ? "is-bad" : ""}>{p.undone ? "已撤销" : planStatus(p)}</span></div>
          <p>{[when(p.createdAt), p.source, `${p.steps.filter((s) => s.status === "done").length} / ${p.steps.length} 步`].filter(Boolean).join(" · ")}</p>
          {p.error && <p className="is-bad">{p.error}</p>}
          <details className="pc__s"><summary>查看步骤</summary><ol>{p.steps.map((s, i) => <li key={i} className={s.status}><span>{s.label}</span></li>)}</ol></details>
        </div>
      ))}</section>}
    </div>
  );
}

/** Agent 抽屉三个标签的名称。data-cut-entry 是后台功能目录登记的入口（catalog/features.go：right.chat / right.rough） */
export const AGENT_TAB_LABELS = {
  chat: <span data-cut-entry="right.chat" data-feature-id="cut.agent">对话</span>,
  rough: <span data-cut-entry="right.rough">粗剪向导</span>,
  tasks: <span>任务</span>,
};

/** 对话改片、粗剪向导、任务（对话、分镜表、外接编程工具提交的计划都在这里） */
export function AgentPanel() {
  const chat = useCut((s) => s.chat);
  const plans = useCut((s) => s.plans);
  const tasks = useCut((s) => s.tasks);
  const catalog = useCut((s) => s.catalog);
  const cloud = useCut((s) => s.cloud);
  const selection = useCut((s) => s.selection);

  const project = useCut(s=>s.project);
  const projectId = project?.id;
  const requestedTab = useCut((s) => s.agentTab);
  const { sendChat, stopChat, resetChat, setLoginOpen, settings } = useCut.getState();
  const session=JSON.stringify([projectId,cloud.loggedIn?cloud.user?.id:null,cloud.url]);
  const [draft,setDraft]=useState({session,text:""});
  const text=draft.session===session?draft.text:"";
  const setText=(value:string)=>setDraft({session,text:value});
  const localRounds=useLocalRounds();
  const undoPlanId=useCut(s=>s.history.undoPlanId);
  const edit=async(instruction:string)=>{
    const field=scroller.current?.parentElement?.querySelector<HTMLTextAreaElement>(".chat-foot textarea");
    if(!field||field.disabled){useCut.getState().toast("请等待本轮完成再编辑","info");return}
    if(text.trim()&&text!==instruction&&!await ask({title:"替换当前输入？",body:"输入框中已有未发送的内容。",ok:"替换"}))return;
    if(!field.isConnected||field.disabled||field.value!==text)return;
    setText(instruction);
    field.focus();
  };
  const scroller = useRef<HTMLDivElement>(null);
  const tab = requestedTab;
  const capName = (id: string) => catalog?.capabilities.find((c) => c.id === id)?.name || id;
  const svc = chat?.service;
  const job=useFlow(s=>s.job?.pid===projectId?s.job:undefined);
  const busy = chat?.projectId===projectId&&!!chat?.busy;
  const owner=cloud.loggedIn?cloud.user?.id:undefined;
  const agentPlan=!!catalog?.release?.plans.some(p=>p.featureId==="cut.agent");
  // 「本机 · 免费」只认本机指令（示例里的那几类），不会产生费用；「云端 · 按次」可自由描述，按方案计费
  // 只记住用户手动选过的方式。没选过时：一旦看到云端方案就默认「云端」并保持（之后登录、离线等变化只显示原因）。
  // 面板在目录加载完之前就已挂载，若在挂载那一刻定死默认值，会误落到「本机」，云端价格就看不到了。
  const [picked,setPicked]=useState<ChatMode|null>(()=>{
    const saved=localStorage.getItem("cut-chat-mode");
    return saved==="local"||saved==="cloud"?saved:null;
  });
  const cloudReady=agentPlan||!!svc;
  const [sawCloud,setSawCloud]=useState(cloudReady);
  if(cloudReady&&!sawCloud)setSawCloud(true);
  const mode:ChatMode=picked??(sawCloud?"cloud":"local");
  const setMode=(m:ChatMode)=>{setPicked(m);try{localStorage.setItem("cut-chat-mode",m)}catch{}};
  const legacySpend=(chat?.projectId===projectId?chat?.messages||[]:[]).reduce((n,m)=>n+(m.cost||0),0);
  const spend=useAgentSpend(owner,projectId);
  const charged=spend.charged+legacySpend;

  // 聊天消息、不属于对话的计划（分镜表 / 编程工具 / 本机 AI）、本机任务，按时间排在一条流里
  const items = useMemo(() => {
    const msgs = chat?.projectId===projectId?chat?.messages||[]:[];
    const chatPlans = new Set(msgs.map((m) => m.planId).filter(Boolean) as string[]);
    const out: { at: number; key: string; node: ReactNode }[] = [];
    const byId = Object.fromEntries(plans.map((p) => [p.id, p]));
    for(const [key,row] of Object.entries(localRounds)){
      if(row.planId)chatPlans.add(row.planId);
      if(row.scope!==session)continue;
      const plan=row.planId&&byId[row.planId]?.projectId===projectId?byId[row.planId]:undefined;
      const failed=plan?.status==="failed";
      const stale=row.audio&&plan?.status==="pending"&&row.revision!==project?.rev;
      const error=row.error||(stale?"草稿已变化，请重新生成预览":failed?chatReason(plan.error):undefined);
      const done=plan?.status==="done"&&!plan.undone;
      const status=row.pending?(row.audio?"正在本机挑选声音…":"正在本机分析…"):error?"修改失败":plan?.undone?"已撤销":
        done?"已成功应用":plan?.status==="pending"?row.message||"请确认预览":
        plan?planStatus(plan):row.planId?"正在读取预览…":row.message||"未发现新的镜头切点";
      const caption=plan?.status==="pending"&&plan.steps.length===1&&plan.steps[0].op?.type==="add_text"
        ?plan.steps[0].op.args:undefined;
      out.push({at:row.at,key,node:<ChatRound local at={row.at} text={row.instruction} status={status}
        success={done} error={error} onEdit={()=>edit(row.instruction)}
        previewing={!error&&!stale&&plan?.status==="pending"} cost={{label:"本机执行 · 0 积分",tone:"success"}}>
        {row.items&&plan?.status==="pending"&&!error&&<AudioCandidates items={row.items}/>}
        {stale&&plan&&<button type="button" className="btn" onClick={()=>useCut.getState().planAction(plan.id,"discard")}>丢弃旧预览</button>}
        {caption&&typeof caption.startUs==="number"&&typeof caption.durationUs==="number"&&
          <span>字幕 · {caption.startUs/1e6} 秒起，持续 {caption.durationUs/1e6} 秒</span>}
        {done&&plan.id===undoPlanId&&<button className="btn" type="button"
          onClick={()=>useCut.getState().planAction(plan.id,"undo")}>撤销整组</button>}
        {plan&&!stale&&!done&&!plan.undone&&plan.status!=="discarded"&&<PlanCard key={plan.id} audioPreview={row.items?.length} plan={{...plan,error:plan.error?chatReason(plan.error):undefined,
          steps:plan.steps.map(step=>step.error?{...step,error:chatReason(step.error)}:step)}} compact/>}
      </ChatRound>});
    }
    msgs.forEach((m) => out.push({ at: Date.parse(m.at), key: m.id, node: <Bubble m={m} plan={m.planId ? byId[m.planId] : undefined} /> }));
    // 正在处理的这一轮提交的计划，等回复到了跟着回复显示
    // The plan event can precede the local response. Wait for the named candidates
    // before exposing a separate approval button for the same plan.
    const awaitingAudio=Object.values(localRounds).some(r=>r.scope===session&&r.audio&&r.pending);
    plans.filter((p) => !(awaitingAudio&&p.manual&&p.status==="pending") && p.projectId===projectId && !p.taskId && !chatPlans.has(p.id) && (p.status !== "discarded" || !!p.error) && !(busy && p.manual)).forEach((p) => out.push({ at: Date.parse(p.createdAt), key: p.id, node: <PlanCard plan={p} /> }));
    Object.values(tasks)
      .filter((t) => !t.cloud && t.projectId === projectId)
      .forEach((t) => out.push({ at: Date.parse(t.createdAt), key: t.id, node: <TaskRow t={t} capName={capName} /> }));
    return out.sort((a, b) => a.at - b.at);
  }, [chat?.messages,chat?.projectId, plans, tasks, projectId, busy,localRounds,session,text,undoPlanId,project?.rev]);
  const inflight = busy ? plans.find((p) => p.manual && p.status === "pending" && !(chat?.messages || []).some((m) => m.planId === p.id)) : undefined;

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [items.length, busy, chat?.stage, job?.running]);

  const { plans: skills, plan: skill, pick } = useAgentSkill();
  const examples=mode==="local"?LOCAL_EXAMPLES:SKILL_EXAMPLES[skill?.planId||""]||EXAMPLES;
  const hello=<div className="chat-hello">
    <b>{mode==="local"?"在这台电脑上改片，不花积分":"说说想怎么剪"}</b>
    <span>{mode==="local"
      ?"先出方案并在预览里标出来，点「应用」才会改，改完可整组撤销。本机能做这些："
      :agentPlan||svc?`${skill?`正在用「${skillName(skill)}」。`:""}${catalog?.agentTurns?"它会先看画面、排好计划给你看，点「执行」才会动时间线。":"先排好计划给你看，点「应用」才会动时间线。"}`:"站长还没有开放云端对话，可以先用「本机指令」。"}</span>
    <div className="ex">
      {examples.map((x) => <button key={x} type="button" onClick={() => setText(x)}>{x}</button>)}
    </div>
  </div>;
  const localOnly=mode==="local"?"本机模式只认上面的示例指令，自由描述请在输入框旁换一个 Skill":"";
  const send = async (t = text) => {
    const v = t.trim();
    if (parseLocalEdit(v)) return;
    if (!v || busy || !svc || !cloud.loggedIn || catalog?.billingLocked || catalog?.configOffline || useCut.getState().catalog?.release) return;
    const limit = settings.confirmCost || 0;
    if (svc && (job || (limit > 0 && svc.price > limit)) && !(await ask({ title: `「${svc.name}」每轮 ${priceText(svc)}`, body: job ? "这次改片使用独立的云端对话服务，按上方价格结算，确认发送？" : `超过你设置的 ${limit} 积分提醒线，继续？`, ok: "继续" }))) return;
    if (await sendChat(v)) setText("");
  };

  const picker=<SkillPicker plans={skills} value={mode==="local"?LOCAL_SKILL:skill?.planId||""} test={testPlan(catalog,owner)} disabled={busy}
    legacy={!catalog?.release&&svc?{name:svc.name,price:priceText(svc)}:undefined}
    onPick={id=>{if(id===LOCAL_SKILL)setMode("local");else{setMode("cloud");if(id)pick(id)}}}/>;
  const foot=<>
    <span className="agent-spend" title="这个草稿、这个账号在本次打开后的对话积分。冻结的积分做成了才扣，没做成会退回">本次对话已扣 <b className="num">{fmtPts(charged)}</b>{spend.held>0&&<> · 冻结 <b className="num">{fmtPts(spend.held)}</b></>} 积分</span>
    <span className="agent-rule">成功才扣，失败退回</span>
    <i />
    {!catalog?.release && <button type="button" className="ic" title="新对话" aria-label="新对话" disabled={busy || !chat?.messages.length} onClick={() => resetChat()}><MessageSquarePlus /></button>}
    <LocalExamples fill={edit}/>
  </>;

  return (
    <div className="agent r17-agent">
      {tab === "tasks" ? <TasksTab capName={capName} /> : tab === "rough" ? <RoughCutTab /> : (<>
      <div className="panel-body chat-body" ref={scroller}>
        {catalog?.release && project && cloud.loggedIn && cloud.user?.id ? <ConfirmedTasks
          feed={items} onEdit={edit} empty={!job&&!busy?hello:null}
          api={api} projectId={project.id} project={project} catalog={catalog} owner={cloud.user.id} agentView
          undo={async revision=>{
            try{
              await api.undo(project.id,revision);
              if(useCut.getState().project?.id===project.id)await useCut.getState().reloadProject();
              useCut.getState().toast("已撤销本次修改","ok");
            }catch{useCut.getState().toast("撤销失败，请核对草稿版本","err");throw Error("撤销失败")}
          }}/>:items.length===0&&!job&&!busy?hello:items.map(it=><Fragment key={it.key}>{it.node}</Fragment>)}
        {job&&<TrialCard job={job}/>}
        {busy && !inflight && (
          <div className="cm bot">
            {!!chat?.frames?.length && <LookedAt frames={chat.frames} busy />}
            <PlanCardView state="planning" total={chat?.draftSteps || 0} looking={chat?.stage || "正在读草稿"} actions={<button type="button" className="btn" onClick={() => stopChat()}>停止</button>} />
          </div>
        )}
        {busy && inflight && <PlanCard plan={inflight} compact />}
      </div>
      {catalog?.release ? (
        <PublishedAgent key={session} catalog={catalog} session={session} text={text} setText={setText} localOnly={localOnly} skill={picker} foot={foot} />
      ) : (
        <Composer text={text} setText={setText} placeholder={selection.length ? "说说这几段要怎么改" : mode==="local"?"比如：为我增加一个背景音乐":"说说想怎么剪，@ 引用素材"} skill={picker} foot={foot}
          above={!cloud.loggedIn&&<button type="button" className="btn chat-login" onClick={() => setLoginOpen(true)} title={accountHint(cloud)}><LogIn /> {cloud.signIn ? "登录" : "登录花花工具箱"}</button>}
          stop={busy&&<button type="button" className="ic" title="停止" aria-label="停止" onClick={() => stopChat()}><Square /></button>}
          send={parseLocalEdit(text)?<LocalSend text={text} scope={session} onDone={()=>setText("")}/>:localOnly?<ChatSend price="本机免费" reason={text.trim()?localOnly:"请输入本机指令，或点上方示例"} scope="本机指令只在这台电脑上分析和预览，不上传、不扣积分。"/>:<ChatSend reason={!cloud.loggedIn?"请先登录花花工具箱":catalog?.configOffline?"当前离线，请重新连接后发送":
            catalog?.billingLocked?"站长还没有开放收费功能，暂不能发送":!svc?"当前没有可用的对话服务":
            busy?"正在处理上一条指令":!text.trim()?"请输入改片指令":""}
            price={svc?priceText(svc):undefined} scope="发送指令、片段与素材信息和已保存剧本" onSend={()=>send()}/>} />
      )}
      </>)}
    </div>
  );
}
