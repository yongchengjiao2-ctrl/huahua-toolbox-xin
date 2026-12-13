import { Check, Coins, Copy, Crosshair, LogIn, LogOut, Mic, Pause, Pencil, Play, Plus, RefreshCw, Sparkles, Type, X } from "lucide-react";
import { useEffect, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { fmtPts, useCut } from "@/lib/store";
import type { AICapability, AIInput, AIService, AITask } from "@/lib/types";

// 云端一键生成：按次扣花花积分（失败 / 暂停自动退回），结果直接放进时间线；
// 每条生成记录都可以暂停、改参数重新生成、定位到时间线上修改。

export const LANGS = ["英语", "日语", "韩语", "中文", "西班牙语", "法语", "德语", "泰语", "越南语", "印尼语"];
const VOICES: [string, string][] = [["", "默认"], ["nova", "温柔女声"], ["shimmer", "活力女声"], ["alloy", "中性"], ["onyx", "沉稳男声"], ["echo", "清亮男声"], ["fable", "讲故事"]];
const SPEEDS = [0.8, 1, 1.2, 1.5];

const STATUS: Record<AITask["status"], [string, string]> = {
  queued: ["排队中", "cy"], running: ["生成中", "cy"], done: ["已完成", "ok"], failed: ["失败", "hot"], paused: ["已暂停", ""],
};

export function priceText(s?: AIService) {
  if (!s) return "";
  return s.price > 0 ? `${fmtPts(s.price)} 积分/${s.unit || "次"}` : "免费";
}

/** 花花账号：余额、登录、新建项目 */
export function CloudBar() {
  const cloud = useCut((s) => s.cloud);
  const project = useCut((s) => s.project);
  const { setLoginOpen, logout, loadCloud } = useCut.getState();
  return (
    <div className="cloud-bar">
      {cloud.loggedIn ? (
        <>
          <div className="avatar">{(cloud.user?.displayName || cloud.user?.username || "花").slice(0, 1)}</div>
          <div className="who">
            <b>{cloud.user?.displayName || cloud.user?.username || "花花账号"}</b>
            <span className="pts" title="按次扣费，失败或暂停自动退回"><Coins size={12} />{cloud.balance === undefined ? "—" : fmtPts(cloud.balance)} 积分</span>
          </div>
          <button className="btn ghost icon" title="刷新余额" onClick={() => loadCloud()}><RefreshCw /></button>
          <button className="btn ghost icon" title="退出登录" onClick={() => logout()}><LogOut /></button>
        </>
      ) : (
        <>
          <div className="who"><b>登录花花账号</b><span>一键生成 · 按次扣积分</span></div>
          <button className="btn btn-glow" style={{ height: 28 }} onClick={() => setLoginOpen(true)}><LogIn /> 登录</button>
        </>
      )}
      <button className="btn icon" title="新建项目（生成中的任务会继续，结果放回原项目）" onClick={() => useCut.getState().setWizard("create")}><Plus /></button>
    </div>
  );
}

export function LoginModal() {
  const cloud = useCut((s) => s.cloud);
  const { setLoginOpen, loadCloud, toast } = useCut.getState();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [url, setUrl] = useState(cloud.url);
  const [adv, setAdv] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const submit = async () => {
    setBusy(true);
    setErr("");
    try {
      await api.cloudLogin({ url: url !== cloud.url ? url : undefined, username, password });
      await loadCloud();
      useCut.setState({ catalog: await api.catalog(true) });
      setLoginOpen(false);
      toast("已登录 · 点一下就能生成", "ok");
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="modal-mask" onClick={() => setLoginOpen(false)}>
      <div className="modal" style={{ width: 380 }} onClick={(e) => e.stopPropagation()}>
        <div className="hd"><LogIn size={16} style={{ marginRight: 8 }} />登录花花账号<div className="grow" /><button className="btn ghost icon" onClick={() => setLoginOpen(false)}><X /></button></div>
        <form className="bd" onSubmit={(e) => { e.preventDefault(); submit(); }}>
          <div className="field"><label>账号</label><input className="gen-in" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} placeholder="用户名或邮箱" /></div>
          <div className="field"><label>密码</label><input className="gen-in" type="password" value={password} onChange={(e) => setPassword(e.target.value)} /></div>
          {adv ? (
            <div className="field"><label>云端地址</label><input className="gen-in" value={url} onChange={(e) => setUrl(e.target.value)} /></div>
          ) : (
            <div className="subhead" style={{ cursor: "pointer" }} onClick={() => setAdv(true)}>云端地址：{cloud.url}</div>
          )}
          {err && <div className="gen-err">{err}</div>}
          <button className="btn btn-glow" style={{ width: "100%", height: 34, justifyContent: "center" }} disabled={busy || !username || !password}>{busy ? "登录中…" : "登录"}</button>
          <div className="subhead" style={{ marginTop: 10 }}>和花花工具箱同一个账号，积分通用。每次生成按服务单价扣积分，失败或暂停自动退回。</div>
        </form>
      </div>
    </div>
  );
}

/** 各能力的参数表单（生成和「修改后重新生成」共用） */
export function GenFields({ cap, value, onChange }: { cap: string; value: AIInput; onChange: (v: AIInput) => void }) {
  const set = (patch: Partial<AIInput>) => onChange({ ...value, ...patch });
  switch (cap) {
    case "copywrite":
      return <textarea className="gen-in" rows={3} value={value.prompt || ""} onChange={(e) => set({ prompt: e.target.value })} placeholder="写一句要求：30 秒介绍新品口红，突出持久不脱色" />;
    case "title":
      return <input className="gen-in" value={value.prompt || ""} onChange={(e) => set({ prompt: e.target.value })} placeholder="视频讲什么（留空则根据字幕生成）" />;
    case "cover":
      return <textarea className="gen-in" rows={2} value={value.prompt || ""} onChange={(e) => set({ prompt: e.target.value })} placeholder="描述画面：黄昏海边，女孩回头，电影感" />;
    case "tts":
      return (
        <>
          <textarea className="gen-in" rows={3} value={value.text || ""} onChange={(e) => set({ text: e.target.value })} placeholder="输入要配音的文字，生成后放在播放头位置" />
          <div className="gen-row">
            <select className="gen-in" value={value.voice || ""} onChange={(e) => set({ voice: e.target.value || undefined })}>
              {VOICES.map(([v, n]) => <option key={v} value={v}>{n}</option>)}
            </select>
            <div className="seg">{SPEEDS.map((s) => <button type="button" key={s} className={(value.speed || 1) === s ? "on" : ""} onClick={() => set({ speed: s === 1 ? undefined : s })}>{s}x</button>)}</div>
          </div>
        </>
      );
    case "asr":
      return (
        <div className="gen-row">
          <select className="gen-in" value={value.lang || ""} onChange={(e) => set({ lang: e.target.value || undefined })}>
            <option value="">自动识别语言</option><option value="zh">中文</option><option value="en">英语</option><option value="ja">日语</option>
          </select>
          <span className="subhead" style={{ margin: 0 }}>选中片段；不选则识别主轨</span>
        </div>
      );
    case "translate":
      return (
        <div className="gen-row">
          <select className="gen-in" value={value.lang || "英语"} onChange={(e) => set({ lang: e.target.value })}>
            {LANGS.map((l) => <option key={l}>{l}</option>)}
          </select>
          <span className="subhead" style={{ margin: 0 }}>译文放在新字幕轨</span>
        </div>
      );
  }
  return null;
}

function ready(cap: string, v: AIInput) {
  if (cap === "copywrite" || cap === "cover") return !!v.prompt?.trim();
  if (cap === "tts") return !!v.text?.trim();
  return true;
}

/** 云端能力卡：填参数 → 点「生成」，直接扣积分出结果 */
export function CloudCapCard({ cap, svc, services, pick, draft, setDraft }: {
  cap: AICapability; svc: AIService; services: AIService[]; pick: (id: string) => void; draft: AIInput; setDraft: (v: AIInput) => void;
}) {
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  const runAI = useCut((s) => s.runAI);
  const tasks = useCut((s) => s.tasks);
  const projectId = useCut((s) => s.project?.id);
  const live = Object.values(tasks).filter((t) => t.cloud && t.capability === cap.id && t.projectId === projectId && (t.status === "running" || t.status === "queued"));
  const [sending, setSending] = useState(false);
  const go = async (e: React.MouseEvent) => {
    const st = useCut.getState();
    if (!loggedIn) { st.setLoginOpen(true); return; }
    // 设置 → AI 与账号 → 生成前确认
    const limit = st.settings.confirmCost || 0;
    if (limit > 0 && svc.price > limit && !confirm(`「${svc.name}」单价 ${priceText(svc)}，超过你设置的 ${limit} 积分提醒线，继续生成？`)) return;
    burst(e.clientX, e.clientY, 14);
    setSending(true);
    const input: AIInput = { ...draft, atUs: Math.round(st.playheadUs) };
    if (cap.id === "asr" || cap.id === "translate") input.clipIds = st.selection.length ? st.selection : undefined;
    const t = await runAI(cap.id, svc.id, input);
    setSending(false);
    if (t && (cap.id === "tts" || cap.id === "cover" || cap.id === "copywrite")) setDraft({ ...draft, prompt: "", text: "" });
  };
  return (
    <>
      <div className="svcs">
        {services.map((s) => (
          <span key={s.id} className={`svc ${s.id === svc.id ? "on" : ""} ${s.available || (s.cloud && !loggedIn) ? "" : "off"}`} onClick={() => (s.available || s.cloud) && pick(s.id)} title={s.reason || ""}>
            {s.name}
            {s.tags?.slice(0, 1).map((t) => <span key={t} className={`chip ${t === "推荐" ? "hot" : ""}`} style={{ height: 16, fontSize: 10 }}>{t}</span>)}
            <small>{s.cloud ? priceText(s) : s.available ? "" : s.reason}</small>
          </span>
        ))}
      </div>
      <div className="gen-form">
        <GenFields cap={cap.id} value={draft} onChange={setDraft} />
        <button className="btn btn-glow gen-go" disabled={sending || (loggedIn && !ready(cap.id, draft))} onClick={go}>
          {!loggedIn ? <><LogIn size={13} /> 登录后生成</> : <><Sparkles size={13} /> 生成 · {priceText(svc)}</>}
        </button>
        {live.map((t) => (
          <div key={t.id} className="gen-row">
            <div className="gt-prog" style={{ flex: 1, marginTop: 0 }}><i style={{ width: `${Math.max(6, t.progress * 100)}%` }} /><span>{t.stage || "排队中"}</span></div>
            <button className="btn" style={{ height: 22, fontSize: 11, padding: "0 8px" }} onClick={() => useCut.getState().pauseAI(t.id)}><Pause size={11} /> 暂停</button>
          </div>
        ))}
      </div>
    </>
  );
}

/** 生成记录：暂停 / 继续 / 修改后重新生成 / 定位 / 移除 */
export function TaskList({ onUse }: { onUse: (cap: string, input: AIInput) => void }) {
  const project = useCut((s) => s.project);
  const tasks = useCut((s) => s.tasks);
  const list = Object.values(tasks)
    .filter((t) => t.cloud && t.projectId === project?.id)
    .sort((a, b) => (a.createdAt < b.createdAt ? 1 : -1));
  if (!list.length) return null;
  const running = list.filter((t) => t.status === "running" || t.status === "queued");
  return (
    <div className="gen-tasks">
      <div className="subhead" style={{ display: "flex", alignItems: "center" }}>
        生成记录
        <div className="grow" />
        {running.length > 1 && <button className="btn ghost" style={{ height: 22, fontSize: 11 }} onClick={() => running.forEach((t) => useCut.getState().pauseAI(t.id))}><Pause size={11} /> 全部暂停</button>}
      </div>
      {list.slice(0, 12).map((t) => <TaskCard key={t.id} t={t} onUse={onUse} />)}
    </div>
  );
}

function TaskCard({ t, onUse }: { t: AITask; onUse: (cap: string, input: AIInput) => void }) {
  const catalog = useCut((s) => s.catalog);
  const { pauseAI, rerunAI, dismissAI, select, seek, apply, toast } = useCut.getState();
  const playhead = () => Math.round(useCut.getState().playheadUs);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState<AIInput>(t.input || {});
  const [text, setText] = useState<string>(t.result?.text || "");
  useEffect(() => setText(t.result?.text || ""), [t.result?.text]);
  useEffect(() => { if (!editing) setDraft(t.input || {}); }, [t.input, editing]);
  const svc = catalog?.capabilities.find((c) => c.id === t.capability)?.services.find((s) => s.id === t.serviceId);
  const live = t.status === "running" || t.status === "queued";
  const [label, tone] = STATUS[t.status] || [t.status, ""];
  const summary = t.input?.prompt || t.input?.text || (t.input?.lang ? `→ ${t.input.lang}` : "") || "";
  const locate = () => {
    const ids = t.applied || [];
    const p = useCut.getState().project;
    const first = p?.tracks.flatMap((tr) => tr.clips).filter((c) => ids.includes(c.id)).sort((a, b) => a.startUs - b.startUs)[0];
    if (!first) { toast("片段已被删除或修改过，点「重新生成」可再放一次", "info"); return; }
    select(ids);
    seek(first.startUs);
  };
  return (
    <div className={`gen-task ${t.status}`}>
      <div className="gt-top">
        <b>{t.service || t.capability}</b>
        <span className={`chip ${tone}`}>{label}</span>
        {t.runs > 1 && <span className="chip">第 {t.runs} 次</span>}
        <div className="grow" />
        {t.cost > 0 && <span className="gt-cost">−{fmtPts(t.cost)}</span>}
        <button className="btn ghost icon" title="移除记录（不影响时间线）" onClick={() => dismissAI(t.id)}><X /></button>
      </div>
      {summary && !editing && <div className="gt-sum" title={summary}>{summary}</div>}
      {live && (
        <div className="gt-prog"><i style={{ width: `${Math.max(6, t.progress * 100)}%` }} /><span>{t.stage || "排队中"}</span></div>
      )}
      {t.status === "failed" && <div className="gen-err">{t.error}</div>}
      {t.status === "done" && t.capability === "copywrite" && (
        <>
          <textarea className="gen-in gt-text" rows={4} value={text} onChange={(e) => setText(e.target.value)} />
          <div className="gt-acts">
            <button className="btn" onClick={() => onUse("tts", { text })}><Mic /> 拿去配音</button>
            <button className="btn" onClick={() => apply([{ type: "add_text", args: { text, startUs: playhead(), durationUs: 5_000_000 } }], "文案上屏")}><Type /> 加到画面</button>
            <button className="btn ghost icon" title="复制" onClick={() => { navigator.clipboard?.writeText(text); toast("已复制", "ok"); }}><Copy /></button>
          </div>
        </>
      )}
      {t.status === "done" && t.capability !== "copywrite" && t.result?.text && <div className="gt-sum">「{t.result.text}」</div>}
      {t.status === "done" && t.result?.count !== undefined && <div className="gt-sum">已放入 {t.result.count} 条{t.result.missing ? `，${t.result.missing} 条没对上` : ""}</div>}
      {editing && (
        <div className="gen-form" style={{ marginTop: 6 }}>
          <GenFields cap={t.capability} value={draft} onChange={setDraft} />
          <div className="gt-acts">
            <button className="btn btn-glow" disabled={!ready(t.capability, draft)} onClick={() => { setEditing(false); rerunAI(t.id, { ...draft, atUs: t.input?.atUs ?? playhead() }); }}>
              <Check /> 按新要求生成{svc ? ` · ${priceText(svc)}` : ""}
            </button>
            <button className="btn ghost" onClick={() => setEditing(false)}>取消</button>
          </div>
        </div>
      )}
      {!editing && (
        <div className="gt-acts">
          {live && <button className="btn" onClick={() => pauseAI(t.id)}><Pause /> 暂停</button>}
          {(t.status === "paused" || t.status === "failed") && <button className="btn btn-glow" onClick={() => rerunAI(t.id)}><Play /> 继续</button>}
          {t.status === "done" && <button className="btn" title={t.applied?.length ? "替换时间线上这次生成的内容" : ""} onClick={() => rerunAI(t.id)}><RefreshCw /> 重新生成</button>}
          {!live && <button className="btn" onClick={() => setEditing(true)}><Pencil /> 修改</button>}
          {t.status === "done" && !!t.applied?.length && <button className="btn ghost" onClick={locate}><Crosshair /> 定位</button>}
        </div>
      )}
    </div>
  );
}
