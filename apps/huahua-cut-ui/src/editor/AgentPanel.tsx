import { AudioCandidates, LocalExamples } from "./LocalAudio";
import { parseLocalEdit } from "@/lib/localEdit";
import { useLocalRounds, LocalSend } from "./LocalChat";
import { ChatRound,chatReason } from "./ChatRound";
import { ConfirmedTasks, useAgentSpend } from "./PublishedPlans";
import { ChatRefs, clipLabel } from "./ChatRefs";
import { ChatSend } from "./ChatSend";
import { PublishedAgent } from "./PublishedAgent";
import { ask } from "@/fx/confirm";
import { BookOpen, Bot, Check, Crosshair, FolderPlus, LogIn, MessageSquarePlus, Pause, Play, Plus, Sparkles, Square, Trash2, Undo2, X } from "lucide-react";
import { Fragment, type ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { Chip, Logo as HHLogo, Seg } from "@hh/ui";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut, ACCOUNT_HINT } from "@/lib/store";
import type { AITask, ChatMsg, EditPlan, SkillInfo } from "@/lib/types";
import { CURSOR_COLORS } from "@/lib/util";
import { fmtPts } from "@/lib/store";
import { priceText } from "./AIGen";
import { TrialCard,useFlow } from "./ScriptFlow";
import { RoughCutTab } from "./RoughCut";
import { AutoText } from "@/ui/AutoText";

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
  return <div className="modal-mask" style={{zIndex:130}}>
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
      <div className="hd">
        <BookOpen size={15} className="skill-ic" /> 我的 Skill
        <div style={{ flex: 1 }} />
        <button className="btn ghost icon" title="导入文件夹（含 SKILL.md）" onClick={importFolder}><FolderPlus /></button>
        <button className="btn ghost icon" title="新建" onClick={() => {setOriginal("");setDraft(SKILL_TEMPLATE)}}><Plus /></button>
      </div>
      {draft !== null && (
        <div className="draft">
          <p className="sdesc">{original?"内置方法可另存副本，请为副本填写新的 name。本地方法可直接保存修改。":"填写唯一的 name、说明和剪辑步骤，保存到本机。"}</p>
          <textarea aria-label="Skill 全文" value={draft} spellCheck={false} onChange={(e) => setDraft(e.target.value)} />
          <div style={{ display: "flex", gap: 6, justifyContent: "flex-end" }}>
            <button className="btn ghost" style={{ height: 26 }} onClick={() => setDraft(null)}>取消</button>
            {list.some(m=>m.name===original&&m.source==="user")&&<button className="btn" onClick={()=>add({content:draft},true)}>保存修改</button>}
            <button className="btn btn-primary" style={{ height: 26 }} onClick={() => add({ content: draft })}><Check size={12} /> {original?"另存到本机":"保存到本机"}</button>
          </div>
        </div>
      )}
      {list.length === 0 && draft === null && <div className="empty">导入或新建自己的剪辑方法，连接 MCP 的编程工具即可使用</div>}
      {list.map((s) => (
        <div key={s.name} className="method-row">
          <div><b>{presetName(s.name)}</b><small>{s.source==="builtin"?"内置":"本地"} · {s.description}</small></div>
          <button className="btn" onClick={async()=>{try{const {content}=await api.skillText(s.name);setOriginal(s.name);setDraft(content);requestAnimationFrame(()=>document.querySelector(".skillcard textarea")?.scrollIntoView({block:"center"}))}catch{toast("读取失败","err")}}}>查看与编辑</button>
          <button className={active===s.name?"btn is-picked":"btn"} onClick={()=>save({editingSkill:s.name})}>{active===s.name?"已选用":"选用"}</button>
          {s.source==="user"&&<button className="btn ghost icon" title="删除" onClick={() => remove(s.name)}><Trash2 /></button>}
        </div>
      ))}
    </div>
  );
}

const PACES = [1, 1.5, 2, 5];

const PLAN_STATUS: Record<EditPlan["status"], [string, string]> = {
  pending: ["待应用", "hot"], queued: ["排队中", ""], running: ["执行中", ""], paused: ["已暂停", ""], done: ["已应用", "ok"],
  failed: ["部分失败", ""], stopped: ["已停止", ""], discarded: ["已放弃", ""],
};

/** 计划卡：待应用时可调光标数与节奏；执行中可暂停 / 停止；完成后可「撤销这一轮」。悬停时在时间线上高亮改动 */
export function PlanCard({ plan, compact, audioPreview }: { plan: EditPlan; compact?: boolean; audioPreview?: number }) {
  const settings = useCut((s) => s.settings);
  const onTop = useCut((s) => s.history.undoPlanId === plan.id);
  const { planAction, setHoverPlan, select, seek, project } = useCut.getState();
  const [cursors, setCursors] = useState(settings.cursors);
  const [pace, setPace] = useState(settings.pace);
  const [open, setOpen] = useState(!compact);
  const [approving,setApproving]=useState(false);
  const [approvalError,setApprovalError]=useState("");
  useEffect(()=>{setApproving(false);setApprovalError("")},[plan.id,plan.status]);
  const done = plan.steps.filter((s) => s.status === "done").length;
  const groups = Array.from(new Set(plan.steps.map((s) => s.group).filter(Boolean)));
  const live = plan.status === "running" || plan.status === "paused" || plan.status === "queued";
  const marks = plan.marks || [];
  const cnt = (k: string) => marks.filter((m) => m.kind === k).length;
  const [label, tone] = plan.undone ? ["已撤销", ""] : PLAN_STATUS[plan.status] || [plan.status, ""];
  const locate = () => {
    const ids = new Set(project?.tracks.flatMap((t) => t.clips.map((c) => c.id)) || []);
    const hit = marks.filter((m) => m.clipId && ids.has(m.clipId) && m.kind !== "shift");
    if (hit.length) select(hit.map((m) => m.clipId!));
    const first = [...marks].sort((a, b) => a.startUs - b.startUs)[0];
    if (first) seek(first.startUs);
  };
  return (
    <div className={`plan ${plan.status}${plan.undone ? " undone" : ""}`} onMouseEnter={() => setHoverPlan(plan.id)} onMouseLeave={() => setHoverPlan(undefined)}>
      {live && <div className="progress"><i style={{ width: `${(done / plan.steps.length) * 100}%` }} /></div>}
      <div className="hd">

        <b>{plan.title}</b>
        <span className={`chip ${tone}`}>{live ? `${plan.status === "paused" ? "暂停 " : ""}${done}/${plan.steps.length}` : label}</span>
      </div>
      {!audioPreview&&<div className="src">
        {(plan.summary||plan.source)?(plan.summary||plan.source)+" · ":""}{plan.steps.length} 步{groups.length ? ` · ${groups.join(" / ")}` : ""}
      </div>}
      {marks.length > 0 && plan.status === "pending" && (
        <>
          <div className="plan-diff" aria-label="改动统计">
            {cnt("change") > 0 && <div className="mk change">修改<b>{cnt("change")} 处</b></div>}
            {cnt("add") > 0 && <div className="mk add">新增<b>+{cnt("add")}</b></div>}
            {cnt("delete") > 0 && <div className="mk delete">删除<b>−{cnt("delete")}</b></div>}
            {cnt("shift") > 0 && <div className="mk shift">挪动<b>{cnt("shift")} 处</b></div>}
          </div>
          <div className="marks-sum">
            <button className="btn ghost" onClick={locate}><Crosshair size={12} /> 定位</button>
            <button className="btn ghost" onClick={() => setOpen(!open)}>{open ? "收起步骤" : "看步骤"}</button>
          </div>
        </>
      )}
      {open && (
        <div className="steps">
          {plan.steps.map((s, i) => (
            <div key={i} className={`step ${s.status}`} style={{ ["--c" as any]: CURSOR_COLORS[s.cursor % CURSOR_COLORS.length] }} title={s.error || ""}>
              <span className="st">{s.status === "done" && <Check />}{s.status === "failed" && <X size={10} />}</span>
              <span>{s.label}</span>
              {s.group && <span className="chip grp">{s.group}</span>}
            </div>
          ))}
        </div>
      )}
      {plan.status === "pending" && (
        <div className="ft">
          {audioPreview ? <span>共 {audioPreview} 条</span> : <select className="input" style={{ width: 86, height: 28 }} value={cursors} onChange={(e) => setCursors(Number(e.target.value))} title="光标数">
            {[1, 2, 4, 6, 8, 12, 16].map((n) => <option key={n} value={n}>{n} 光标</option>)}
          </select>}
          {!compact && <div className="seg">{PACES.map((p) => <button key={p} className={pace === p ? "on" : ""} onClick={() => setPace(p)}>{p}x</button>)}</div>}
          <div className="grow" />
          <button className="btn icon" title="不要了" disabled={approving} onClick={() => planAction(plan.id, "discard")}><X /></button>
          {approvalError&&<span role="alert">{approvalError}</span>}
          <button className="btn plan-apply" disabled={approving} onClick={async e=>{
            if(approving)return;
            setApproving(true);
            setApprovalError("");
            setHoverPlan(undefined);
            const {clientX,clientY}=e;
            try{
              await api.approve(plan.id,cursors,pace);
              if(!compact)burst(clientX,clientY,24);
            }catch{
              setApprovalError("未确认应用，请先核对草稿进度");
              setApproving(false);
            }
          }}>
            <Check size={13} /> {plan.manual ? "应用" : "执行"}
          </button>
        </div>
      )}
      {live && (
        <div className="ft">
          <div className="grow" />
          {plan.status === "queued" && <span className="src" style={{ padding: 0 }}>等上一轮完成后开始</span>}
          {plan.status === "running" && <button className="btn" onClick={() => planAction(plan.id, "pause")}><Pause size={13} /> 暂停</button>}
          {plan.status === "paused" && <button className="btn" onClick={() => planAction(plan.id, "resume")}><Play size={13} /> 继续</button>}
          <button className="btn" title={plan.status === "queued" ? "不执行这一轮" : "停在这里，已完成的步骤保留"} onClick={() => planAction(plan.id, "stop")}><Square size={12} /> {plan.status === "queued" ? "取消" : "停止"}</button>
        </div>
      )}
      {(plan.status === "done" || plan.status === "failed" || plan.status === "stopped") && !plan.undone && (onTop || plan.error) && (
        <div className="ft">
          {plan.error && <span className="src plan-error">{plan.error}</span>}
          <div className="grow" />
          {onTop && <button className="btn" title="把这一轮的修改整组撤销" onClick={() => planAction(plan.id, "undo")}><Undo2 size={13} /> 撤销整组</button>}
        </div>
      )}
    </div>
  );
}

const EXAMPLES = ["第三段换成海边的镜头", "字幕改成黄色描边", "整体节奏快一点", "开头加个标题", "去掉口播停顿", "把这段切短一点"];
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
      <HHLogo size={28} className="av" />
      <div className="col">
        {!!m.looked?.length && <div className="looked">{m.looked.map((l) => <span key={l}>{l}</span>)}</div>}
        {m.text && <div className="bb">{m.text}</div>}
        {m.error && <div className="bb err">{m.error}</div>}
        {plan && <PlanCard plan={plan} compact />}
        {!!m.cost && <Chip size="sm" tone="accent" className="cost">云端 · {fmtPts(m.cost)} 积分</Chip>}
      </div>
    </div>
  );
}

function TaskRow({ t, capName }: { t: AITask; capName: (id: string) => string }) {
  return (
    <div className="cap">
      <div className="top"><b>{t.capability === "roughcut" ? t.service || "粗剪" : capName(t.capability)}</b><span className={`chip ${t.status === "done" ? "ok" : t.status === "failed" ? "" : "hot"}`}>{t.status === "done" ? "完成" : t.status === "failed" ? "失败" : `${Math.round(t.progress * 100)}%`}</span></div>
      {t.status === "running" && <div className="progress" style={{ marginTop: 8 }}><i style={{ width: `${Math.max(5, t.progress * 100)}%` }} /></div>}
      {t.error && <div className="kbd task-error">{t.error}</div>}
      {t.status === "done" && t.result?.message && <div className="kbd" style={{ marginTop: 6 }}>{t.result.message}</div>}
    </div>
  );
}

/** 剪辑台右侧：内置 AI 对话改片 + 计划卡（对话、分镜表、外部编程工具提交的都在这里） */
/** 停靠面板里两个 AI 标签的名称。data-cut-entry 是后台功能目录登记的入口（catalog/features.go：right.chat / right.rough） */
export const DOCK_AI_LABELS = {
  chat: <span data-cut-entry="right.chat" data-feature-id="cut.agent">AI 助手</span>,
  rough: <span data-cut-entry="right.rough">剪辑方案</span>,
};

export function AgentPanel() {
  const chat = useCut((s) => s.chat);
  const plans = useCut((s) => s.plans);
  const tasks = useCut((s) => s.tasks);
  const catalog = useCut((s) => s.catalog);
  const cloud = useCut((s) => s.cloud);
  const selection = useCut((s) => s.selection);

  const project = useCut(s=>s.project);
  const projectId = project?.id;
  const clients = useCut((s) => s.clients);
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
  const live = Object.values(clients).filter((t) => Date.now() - t < 10 * 60 * 1000).length;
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
  const spend=useAgentSpend(owner,projectId)+legacySpend;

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
        plan?PLAN_STATUS[plan.status][0]:row.planId?"正在读取预览…":row.message||"未发现新的镜头切点";
      const caption=plan?.status==="pending"&&plan.steps.length===1&&plan.steps[0].op?.type==="add_text"
        ?plan.steps[0].op.args:undefined;
      out.push({at:row.at,key,node:<ChatRound local at={row.at} text={row.instruction} status={status}
        success={done} error={error} onEdit={()=>edit(row.instruction)}
        previewing={!error&&!stale&&plan?.status==="pending"} cost={{label:"本机执行 · 0 积分",tone:"success"}}>
        {row.items&&plan?.status==="pending"&&!error&&<AudioCandidates items={row.items}/>}
        {stale&&plan&&<button type="button" className="btn ghost" onClick={()=>useCut.getState().planAction(plan.id,"discard")}>丢弃旧预览</button>}
        {caption&&typeof caption.startUs==="number"&&typeof caption.durationUs==="number"&&
          <span>字幕 · {caption.startUs/1e6} 秒起，持续 {caption.durationUs/1e6} 秒</span>}
        {done&&plan.id===undoPlanId&&<button className="btn" type="button"
          onClick={()=>useCut.getState().planAction(plan.id,"undo")}><Undo2 size={13}/>撤销整组</button>}
        {plan&&!stale&&!done&&!plan.undone&&plan.status!=="discarded"&&<PlanCard key={plan.id} audioPreview={row.items?.length} plan={{...plan,error:plan.error?chatReason(plan.error):undefined,
          steps:plan.steps.map(step=>step.error?{...step,error:chatReason(step.error)}:step)}} compact/>}
      </ChatRound>});
    }
    msgs.forEach((m) => out.push({ at: Date.parse(m.at), key: m.id, node: <Bubble m={m} plan={m.planId ? byId[m.planId] : undefined} /> }));
    // 正在处理的这一轮提交的计划，等回复到了跟着回复显示
    // The plan event can precede the local response. Wait for the named candidates
    // before exposing a separate approval button for the same plan.
    const awaitingAudio=Object.values(localRounds).some(r=>r.scope===session&&r.audio&&r.pending);
    plans.filter((p) => !(awaitingAudio&&p.manual&&p.status==="pending") && p.projectId===projectId && !chatPlans.has(p.id) && p.status !== "discarded" && !(busy && p.manual)).forEach((p) => out.push({ at: Date.parse(p.createdAt), key: p.id, node: <PlanCard plan={p} /> }));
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

  const examples=mode==="local"?LOCAL_EXAMPLES:EXAMPLES;
  const hello=<div className="chat-hello">
    <HHLogo size={40} />
    <b>{mode==="local"?"本机改片 · 不花积分":"用一句话改片"}</b>
    <span>{mode==="local"
      ?"在这台电脑上分析和挑选素材，先出方案并在预览里标出来，点「应用」才会改，改完可整组撤销。下面是本机能做的事："
      :agentPlan||svc?"说清楚要改哪里，云端先出改片方案，你确认后才会改；每轮按方案价格扣积分，失败自动退回。":"站长还没有开放云端对话，可以先用「本机 · 免费」。"}</span>
    <div className="ex">
      {examples.map((x) => <button key={x} type="button" onClick={() => setText(x)}><Sparkles size={12}/>{x}</button>)}
    </div>
  </div>;
  const localOnly=mode==="local"?"本机模式只认上面的示例指令，自由描述请切换到「云端 · 按次」":"";
  const send = async (t = text) => {
    const v = t.trim();
    if (parseLocalEdit(v)) return;
    if (!v || busy || !svc || !cloud.loggedIn || catalog?.billingLocked || catalog?.configOffline || useCut.getState().catalog?.release) return;
    const limit = settings.confirmCost || 0;
    if (svc && (job || (limit > 0 && svc.price > limit)) && !(await ask({ title: `「${svc.name}」每轮 ${priceText(svc)}`, body: job ? "这次改片使用独立的云端对话服务，按上方价格结算，确认发送？" : `超过你设置的 ${limit} 积分提醒线，继续？`, ok: "继续" }))) return;
    if (await sendChat(v)) setText("");
  };

  return (
    <div className="agent r17-agent">
      {/* 积分、MCP 连接、本机状态已并入顶栏；分页改由停靠面板的「AI 助手 / 剪辑方案」标签切换（DOCK_AI_LABELS） */}
      {tab === "chat" && (
        <div className="panel-head agent-tools">
          <Seg<ChatMode> size="sm" aria-label="对话方式" value={mode} onChange={setMode}
            options={[{value:"local",label:"本机 · 免费"},{value:"cloud",label:"云端 · 按次"}]}/>
          <div style={{ flex: 1 }} />
          <span className="agent-spend" title="这个草稿、这个账号在本次打开后的对话消耗">本次对话已用 <b className="hh-mono-num">{fmtPts(spend)}</b> 积分</span>
          <LocalExamples fill={edit}/>
          {!catalog?.release && <button className="btn ghost icon" title="新对话" disabled={busy || !chat?.messages.length} onClick={() => resetChat()}><MessageSquarePlus /></button>}
        </div>
      )}
      {tab === "rough" ? <RoughCutTab /> : (<>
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
        {busy && (
          <div className="cm bot">
            <HHLogo size={28} className="av" />
            <div className="col">
              <div className="bb typing"><i /><i /><i /> <span>{chat?.stage || "思考中"}</span></div>
              {inflight && <PlanCard plan={inflight} compact />}
            </div>
          </div>
        )}
      </div>
      {catalog?.release ? (
        <PublishedAgent key={session} catalog={catalog} session={session} text={text} setText={setText} localOnly={localOnly} />
      ) : <div className="chat-foot r17-chat">
        <ChatRefs/>
        {!cloud.loggedIn&&<button className="btn chat-login" onClick={() => setLoginOpen(true)} title={ACCOUNT_HINT}><LogIn size={13} /> 登录花花工具箱</button>}
          <div className="chat-in">
            <AutoText
              minRows={2}
              maxRows={8}
              value={text}
              placeholder={selection.length ? "说说这几段要怎么改…" : mode==="local"?"比如：为我增加一个背景音乐":"继续说你想怎么改…"}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                e.stopPropagation(); // 不触发剪辑快捷键
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && !parseLocalEdit(text)) {
                  e.preventDefault();
                  send();
                }
              }}
            />
            {busy&&<button className="btn send stop" title="停止" onClick={() => stopChat()}><Square size={13} /></button>}
          </div>
          {parseLocalEdit(text)?<LocalSend text={text} scope={session} onDone={()=>setText("")}/>:localOnly?<ChatSend price="本机免费" reason={text.trim()?localOnly:"请输入本机指令，或点上方示例"} scope="本机指令只在这台电脑上分析和预览，不上传、不扣积分。"/>:<ChatSend reason={!cloud.loggedIn?"请先登录花花工具箱":catalog?.configOffline?"当前离线，请重新连接后发送":
            catalog?.billingLocked?"后台计费已锁定，暂不能发送":!svc?"当前没有可用的对话服务":
            busy?"正在处理上一条指令":!text.trim()?"请输入改片指令":""}
            price={svc?priceText(svc):undefined} scope="发送指令、片段与素材信息和已保存剧本" onSend={()=>send()}/>}
      </div>}
      </>)}
    </div>
  );
}
