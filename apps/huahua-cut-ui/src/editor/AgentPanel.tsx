import { ask } from "@/fx/confirm";
import { ArrowUp, BookOpen, Bot, Check, Crosshair, FolderPlus, LogIn, MessageSquarePlus, Pause, Play, Plug, Plus, Square, Trash2, Undo2, X } from "lucide-react";
import { type ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut, ACCOUNT_HINT } from "@/lib/store";
import type { AITask, ChatMsg, EditPlan, SkillInfo } from "@/lib/types";
import { CURSOR_COLORS, tc } from "@/lib/util";
import { fmtPts } from "@/lib/store";
import { priceText } from "./AIGen";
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

// 用户自己的 Skill：编程工具通过 MCP 的 list_skills / get_skill 读取。内置 Skill 不在这里列出。
export function SkillsCard() {
  const toast = useCut((s) => s.toast);
  const [list, setList] = useState<SkillInfo[]>([]);
  const [draft, setDraft] = useState<string | null>(null);
  const load = () => api.skills().then((r) => setList(r.skills)).catch(() => {});
  useEffect(() => { load(); }, []);
  const add = async (body: { path?: string; content?: string }) => {
    try {
      const s = await api.skillAdd(body);
      toast(`已添加 Skill · ${s.name}`, "ok");
      setDraft(null);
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
    load();
  };
  return (
    <div className="skillcard">
      <div className="hd">
        <BookOpen size={15} color="#ffb547" /> 我的 Skill
        <div style={{ flex: 1 }} />
        <button className="btn ghost icon" title="导入文件夹（含 SKILL.md）" onClick={importFolder}><FolderPlus /></button>
        <button className="btn ghost icon" title="新建" onClick={() => setDraft(draft === null ? SKILL_TEMPLATE : null)}><Plus /></button>
      </div>
      {draft !== null && (
        <div className="draft">
          <textarea value={draft} spellCheck={false} onChange={(e) => setDraft(e.target.value)} />
          <div style={{ display: "flex", gap: 6, justifyContent: "flex-end" }}>
            <button className="btn ghost" style={{ height: 26 }} onClick={() => setDraft(null)}>取消</button>
            <button className="btn btn-glow" style={{ height: 26 }} onClick={() => add({ content: draft })}><Check size={12} /> 保存</button>
          </div>
        </div>
      )}
      {list.length === 0 && draft === null && <div className="empty">导入或新建自己的剪辑方法，连接 MCP 的编程工具即可使用</div>}
      {list.map((s) => (
        <div key={s.name} className="row" title={s.description}>
          <b>{s.name}</b>
          <span>{s.description}</span>
          <button className="btn ghost icon" title="删除" onClick={() => remove(s.name)}><Trash2 /></button>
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
export function PlanCard({ plan, compact }: { plan: EditPlan; compact?: boolean }) {
  const settings = useCut((s) => s.settings);
  const onTop = useCut((s) => s.history.undoPlanId === plan.id);
  const { planAction, setHoverPlan, select, seek, project } = useCut.getState();
  const [cursors, setCursors] = useState(settings.cursors);
  const [pace, setPace] = useState(settings.pace);
  const [open, setOpen] = useState(!compact);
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
        <Bot size={15} color="#ff8fc0" />
        <b>{plan.title}</b>
        <span className={`chip ${tone}`}>{live ? `${plan.status === "paused" ? "暂停 " : ""}${done}/${plan.steps.length}` : label}</span>
      </div>
      <div className="src">
        {plan.summary || plan.source} · {plan.steps.length} 步{groups.length ? ` · ${groups.join(" / ")}` : ""}
      </div>
      {marks.length > 0 && plan.status === "pending" && (
        <div className="marks-sum">
          {cnt("change") > 0 && <span className="mk change">改 {cnt("change")}</span>}
          {cnt("add") > 0 && <span className="mk add">新增 {cnt("add")}</span>}
          {cnt("delete") > 0 && <span className="mk delete">删除 {cnt("delete")}</span>}
          {cnt("shift") > 0 && <span className="mk shift">挪动 {cnt("shift")}</span>}
          <button className="btn ghost" onClick={locate}><Crosshair size={12} /> 定位</button>
          <button className="btn ghost" onClick={() => setOpen(!open)}>{open ? "收起步骤" : "看步骤"}</button>
        </div>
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
          <select className="input" style={{ width: 86, height: 28 }} value={cursors} onChange={(e) => setCursors(Number(e.target.value))} title="光标数">
            {[1, 2, 4, 6, 8, 12, 16].map((n) => <option key={n} value={n}>{n} 光标</option>)}
          </select>
          {!compact && <div className="seg">{PACES.map((p) => <button key={p} className={pace === p ? "on" : ""} onClick={() => setPace(p)}>{p}x</button>)}</div>}
          <div className="grow" />
          <button className="btn icon" title="不要了" onClick={() => planAction(plan.id, "discard")}><X /></button>
          <button className="btn btn-glow" onClick={(e) => { burst(e.clientX, e.clientY, 24); setHoverPlan(undefined); api.approve(plan.id, cursors, pace); }}>
            <Play size={13} /> {plan.manual ? "应用" : "执行"}
          </button>
        </div>
      )}
      {live && (
        <div className="ft">
          <div className="grow" />
          {plan.status === "queued" && <span className="src" style={{ padding: 0 }}>等上一轮完成后开始</span>}
          {plan.status === "running" && <button className="btn" onClick={() => planAction(plan.id, "pause")}><Pause size={13} /> 暂停</button>}
          {plan.status === "paused" && <button className="btn btn-glow" onClick={() => planAction(plan.id, "resume")}><Play size={13} /> 继续</button>}
          <button className="btn" title={plan.status === "queued" ? "不执行这一轮" : "停在这里，已完成的步骤保留"} onClick={() => planAction(plan.id, "stop")}><Square size={12} /> {plan.status === "queued" ? "取消" : "停止"}</button>
        </div>
      )}
      {(plan.status === "done" || plan.status === "failed" || plan.status === "stopped") && !plan.undone && (onTop || plan.error) && (
        <div className="ft">
          {plan.error && <span className="src" style={{ color: "#ff8b8f", padding: 0 }}>{plan.error}</span>}
          <div className="grow" />
          {onTop && <button className="btn" title="把这一轮的修改整组撤销" onClick={() => planAction(plan.id, "undo")}><Undo2 size={13} /> 撤销这一轮</button>}
        </div>
      )}
    </div>
  );
}

const EXAMPLES = ["第三段换成海边的镜头", "字幕改成黄色描边", "整体节奏快一点", "开头加个标题"];

function Bubble({ m, plan }: { m: ChatMsg; plan?: EditPlan }) {
  if (m.role === "user") {
    return (
      <div className="cm user">
        <div className="bb">{m.text}</div>
        {!!m.selection?.length && <div className="ctx">针对选中的 {m.selection.length} 个片段</div>}
      </div>
    );
  }
  return (
    <div className="cm bot">
      <img className="av" src="./brand/huahua-logo-64.png" alt="" />
      <div className="col">
        {!!m.looked?.length && <div className="looked">{m.looked.map((l) => <span key={l}>{l}</span>)}</div>}
        {m.text && <div className="bb">{m.text}</div>}
        {m.error && <div className="bb err">{m.error}</div>}
        {plan && <PlanCard plan={plan} compact />}
        {!!m.cost && <div className="cost">−{fmtPts(m.cost)} 积分</div>}
      </div>
    </div>
  );
}

function TaskRow({ t, capName }: { t: AITask; capName: (id: string) => string }) {
  return (
    <div className="cap">
      <div className="top"><b>{t.capability === "roughcut" ? t.service || "AI 粗剪" : capName(t.capability)}</b><span className={`chip ${t.status === "done" ? "ok" : t.status === "failed" ? "" : "hot"}`}>{t.status === "done" ? "完成" : t.status === "failed" ? "失败" : `${Math.round(t.progress * 100)}%`}</span></div>
      {t.status === "running" && <div className="progress" style={{ marginTop: 8 }}><i style={{ width: `${Math.max(5, t.progress * 100)}%` }} /></div>}
      {t.error && <div className="kbd" style={{ color: "#ff8b8f", marginTop: 6 }}>{t.error}</div>}
      {t.status === "done" && t.result?.message && <div className="kbd" style={{ marginTop: 6 }}>{t.result.message}</div>}
    </div>
  );
}

/** 剪辑台右侧：内置 AI 对话改片 + 计划卡（对话、分镜表、外部编程工具提交的都在这里） */
export function AgentPanel() {
  const chat = useCut((s) => s.chat);
  const plans = useCut((s) => s.plans);
  const tasks = useCut((s) => s.tasks);
  const catalog = useCut((s) => s.catalog);
  const cloud = useCut((s) => s.cloud);
  const selection = useCut((s) => s.selection);
  const playheadUs = useCut((s) => s.playheadUs);
  const fps = useCut((s) => s.project?.fps || 30);
  const projectId = useCut((s) => s.project?.id);
  const clients = useCut((s) => s.clients);
  const tab = useCut((s) => s.agentTab);
  const { setAgentOpen, setAgentTab, sendChat, stopChat, resetChat, setLoginOpen, settings } = useCut.getState();
  const [text, setText] = useState("");
  const scroller = useRef<HTMLDivElement>(null);
  const live = Object.values(clients).filter((t) => Date.now() - t < 10 * 60 * 1000).length;
  const capName = (id: string) => catalog?.capabilities.find((c) => c.id === id)?.name || id;
  const svc = chat?.service;
  const busy = !!chat?.busy;

  // 聊天消息、不属于对话的计划（分镜表 / 编程工具 / 本机 AI）、本机任务，按时间排在一条流里
  const items = useMemo(() => {
    const msgs = chat?.messages || [];
    const chatPlans = new Set(msgs.map((m) => m.planId).filter(Boolean) as string[]);
    const out: { at: number; key: string; node: ReactNode }[] = [];
    const byId = Object.fromEntries(plans.map((p) => [p.id, p]));
    msgs.forEach((m) => out.push({ at: Date.parse(m.at), key: m.id, node: <Bubble m={m} plan={m.planId ? byId[m.planId] : undefined} /> }));
    // 正在处理的这一轮提交的计划，等回复到了跟着回复显示
    plans.filter((p) => !chatPlans.has(p.id) && p.status !== "discarded" && !(busy && p.manual)).forEach((p) => out.push({ at: Date.parse(p.createdAt), key: p.id, node: <PlanCard plan={p} /> }));
    Object.values(tasks)
      .filter((t) => !t.cloud && t.projectId === projectId)
      .forEach((t) => out.push({ at: Date.parse(t.createdAt), key: t.id, node: <TaskRow t={t} capName={capName} /> }));
    return out.sort((a, b) => a.at - b.at);
  }, [chat?.messages, plans, tasks, projectId, busy]);
  const inflight = busy ? plans.find((p) => p.manual && p.status === "pending" && !(chat?.messages || []).some((m) => m.planId === p.id)) : undefined;

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [items.length, busy, chat?.stage]);

  const send = async (t = text) => {
    const v = t.trim();
    if (!v || busy) return;
    const limit = settings.confirmCost || 0;
    if (svc && limit > 0 && svc.price > limit && !(await ask({ title: `「${svc.name}」每轮 ${priceText(svc)}`, body: `超过你设置的 ${limit} 积分提醒线，继续？`, ok: "继续" }))) return;
    if (await sendChat(v)) setText("");
  };

  return (
    <div className="agent">
      <div className="panel-head">
        <Bot size={15} color="#ff8fc0" />
        <div className="seg agent-tabs">
          <button className={tab === "chat" ? "on" : ""} onClick={() => setAgentTab("chat")}>对话</button>
          <button className={tab === "rough" ? "on" : ""} onClick={() => setAgentTab("rough")}>AI 粗剪</button>
        </div>
        {tab === "chat" && svc && <span className="chip" title={svc.name}>{priceText(svc)}</span>}
        <div style={{ flex: 1 }} />
        {tab === "chat" && <button className="btn ghost icon" title="新对话" disabled={busy || !chat?.messages.length} onClick={() => resetChat()}><MessageSquarePlus /></button>}
        <button className={`btn ghost icon ${live ? "on" : ""}`} title={live ? `${live} 个编程工具在线（MCP）` : "连接 AI 编程工具（MCP）"} onClick={() => useCut.getState().openSettings("mcp")}><Plug /></button>
        <button className="btn ghost icon" onClick={() => setAgentOpen(false)}><X /></button>
      </div>
      {tab === "rough" ? <RoughCutTab /> : (<>
      <div className="panel-body chat-body" ref={scroller}>
        {items.length === 0 && !busy && (
          <div className="chat-hello">
            <img src="./brand/huahua-logo-64.png" alt="" />
            <b>用一句话改片</b>
            <span>说清楚要改哪里，我先出修改计划并在时间线上标出来，你点「应用」才会改，改完也能一键撤销。</span>
            <div className="ex">
              {EXAMPLES.map((x) => <button key={x} onClick={() => (cloud.loggedIn ? send(x) : setText(x))}>{x}</button>)}
            </div>
          </div>
        )}
        {items.map((it) => <div key={it.key}>{it.node}</div>)}
        {busy && (
          <div className="cm bot">
            <img className="av" src="./brand/huahua-logo-64.png" alt="" />
            <div className="col">
              <div className="bb typing"><i /><i /><i /> <span>{chat?.stage || "思考中"}</span></div>
              {inflight && <PlanCard plan={inflight} compact />}
            </div>
          </div>
        )}
      </div>
      <div className="chat-foot">
        <div className="chat-ctx">
          {selection.length ? <span className="chip hot">已选 {selection.length} 个片段</span> : <span className="chip">播放头 {tc(playheadUs, fps)}</span>}
          {chat && chat.cost > 0 && <span className="spent">本草稿已用 {fmtPts(chat.cost)} 积分</span>}
        </div>
        {!cloud.loggedIn ? (
          <button className="btn chat-login" onClick={() => setLoginOpen(true)} title={ACCOUNT_HINT}><LogIn size={13} /> 从花花工具箱打开后可用一句话改片</button>
        ) : !svc ? (
          <div className="chat-off">云端还没开通「对话改片」服务，请联系管理员在后台添加</div>
        ) : (
          <div className="chat-in">
            <AutoText
              minRows={2}
              maxRows={8}
              value={text}
              placeholder={selection.length ? "说说这几段要怎么改…" : "比如：第三段换成海边的镜头"}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                e.stopPropagation(); // 不触发剪辑快捷键
                if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  send();
                }
              }}
            />
            {busy ? (
              <button className="btn send stop" title="停止" onClick={() => stopChat()}><Square size={13} /></button>
            ) : (
              <button className="btn btn-glow send" title="发送（Enter）" disabled={!text.trim()} onClick={() => send()}><ArrowUp size={15} /></button>
            )}
          </div>
        )}
      </div>
      </>)}
    </div>
  );
}
