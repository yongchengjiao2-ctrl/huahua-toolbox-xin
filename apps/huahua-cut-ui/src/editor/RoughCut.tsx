import { Captions, Check, ChevronLeft, ChevronRight, Clapperboard, Cpu, Scissors, ShieldCheck, Sparkles, Wand2, X, AudioLines } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AIService, AITask } from "@/lib/types";
import { TEMPLATES } from "@/home/NewWizard";
import { AutoText } from "@/ui/AutoText";
import { priceText } from "./AIGen";

// 剪法说明（界面只讲效果，背后用的是哪个 Skill 只在引擎里）
const METHODS: Record<string, { icon: ReactNode; short: string; desc: string; fit: string; how: string; tone: string }> = {
  "rc.quickcut": { icon: <Scissors />, short: "按镜头和停顿切段", desc: "找出镜头切换和说话停顿，把长素材切成一段一段，方便挑镜头、删废片。", fit: "适合一条长原片、Vlog", how: "本机画面 / 声音分析，不用 AI 模型", tone: "pink" },
  "rc.polish": { icon: <AudioLines />, short: "去停顿 + 响度统一", desc: "剪掉说话中间的停顿空白，再把音量统一到短视频平台推荐的响度。", fit: "适合口播、讲解", how: "本机声音分析，不用 AI 模型", tone: "violet" },
  "rc.subs": { icon: <Captions />, short: "逐字识别出字幕", desc: "逐字识别说的话，按停顿自动断句，生成和声音对齐的字幕。", fit: "登录花花云端时用云端识别；否则用本机语音模型（第一次要下载）", how: "语音识别模型", tone: "cyan" },
  "rc.check": { icon: <ShieldCheck />, short: "导出后自动体检", desc: "检查最近一次导出的成片：黑屏、卡帧、静音、爆音、分辨率和帧率。", fit: "先导出一次再体检", how: "本机检测，不用 AI 模型", tone: "amber" },
};

function priceChip(s: AIService) {
  if (s.tags?.includes("测试") && s.price <= 0) return <span className="chip cy" title="测试期间不扣积分，正式价格以后台为准">本机 · 免费</span>;
  return <span className="chip">{priceText(s)}</span>;
}

/** 一个剪法最近一次的运行结果 */
function MethodResult({ t }: { t?: AITask }) {
  if (!t) return null;
  if (t.status === "running" || t.status === "queued") {
    return <div className="rc-res"><div className="progress"><i style={{ width: `${Math.max(6, t.progress * 100)}%` }} /></div><small>正在处理…</small></div>;
  }
  if (t.status === "failed") return <div className="rc-res err">{t.error}</div>;
  if (t.status !== "done") return null;
  const r = t.result || {};
  return (
    <div className="rc-res">
      <small>{r.message || (r.planId ? "已生成修改计划，在「对话」里点「应用」后生效" : "完成")}</small>
      {Array.isArray(r.report) && (
        <div className="rc-report">
          {r.report.map((c: any, i: number) => (
            <div key={i} className={c.ok ? "ok" : c.level === "warn" ? "warn" : "bad"} title={c.expected != null ? `要求 ${c.expected}` : ""}>
              {c.ok ? <Check /> : <X />}<span>{c.name}</span><em>{c.value != null ? String(c.value) : ""}</em>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** AI 对话 → 粗剪：按剧本粗剪（分镜表）+ 一键剪法 */
export function RoughCutTab() {
  const p = useCut((s) => s.project)!;
  const stored = useCut((s) => s.storyboard);
  const catalog = useCut((s) => s.catalog);
  const tasks = useCut((s) => s.tasks);
  const selection = useCut((s) => s.selection);

  const { toast, setStoryboardOpen, runAI, setAgentTab } = useCut.getState();
  const [script, setScript] = useState(stored?.script || p.script || "");
  const [template, setTemplate] = useState(stored?.template || p.template || "free");
  const [busy, setBusy] = useState(false);
  /** 当前打开的卡片：null = 总览，"script" = 按剧本粗剪，其它 = 剪法 ID */
  const [open, setOpen] = useState<string | null>(null);
  useEffect(() => { if (stored?.script && !script) setScript(stored.script); }, [stored?.script]);

  const methods = catalog?.capabilities.find((c) => c.id === "roughcut")?.services.filter(s=>s.local && ["rc.quickcut","rc.polish","rc.check"].includes(s.id)) || [];
  const last = (id: string) =>
    Object.values(tasks).filter((t) => t.serviceId === id && t.projectId === p.id).sort((a, b) => b.seq - a.seq)[0];

  const build = async (e: React.MouseEvent) => {
    if (!script.trim()) { toast("先写剧本：一行一个镜头，【】里写画面提示", "info"); return; }
    setBusy(true);
    try {
      burst(e.clientX, e.clientY, 14);
      const r = await api.buildStoryboard(p.id, { script, template, useAI: false });
      useCut.setState({ storyboard: r });
      toast(`拆成 ${r.rows.length} 段，在分镜表里逐行确认后生成粗剪`, "ok");
      setStoryboardOpen(true);
    } catch (err: any) {
      toast(err.message || String(err), "err");
    } finally {
      setBusy(false);
    }
  };
  const tryMethod = async (s: AIService, e: React.MouseEvent) => {
    burst(e.clientX, e.clientY, 12);
    const t = await runAI("roughcut", s.id, selection.length ? { clipIds: selection } : {});
    if (t) toast(`「${s.name}」开始处理${selection.length ? `（选中的 ${selection.length} 段）` : "（主轨全部片段）"}`, "ok");
  };

  const stateOf = (t?: AITask) => (!t ? "" : t.status === "running" || t.status === "queued" ? "run" : t.status === "failed" ? "err" : t.status === "done" ? "ok" : "");
  const cur = open && open !== "script" ? methods.find((s) => s.id === open) : undefined;

  // ---- 详情：按剧本粗剪 ----
  if (open === "script") {
    return (
      <div className="panel-body rc-body">
        <button className="rc-back" onClick={() => setOpen(null)}><ChevronLeft /> 全部剪法</button>
        <div className="rc-hero pink"><div className="ic"><Clapperboard /></div><div><b>按剧本粗剪</b><span>剧本拆成镜头段落，自动配上素材，确认后多光标排到时间线</span></div></div>
        <label className="btn" style={{cursor:"pointer"}}>导入剧本 · TXT / DOCX / SRT
          <input type="file" hidden accept=".txt,.docx,.srt,.md" onChange={async e=>{
            const file=e.target.files?.[0];e.target.value="";
            if(!file)return;
            setBusy(true);
            try{
              const buf=new Uint8Array(await file.arrayBuffer());
              let bin="";
              for(let i=0;i<buf.length;i+=32768)bin+=String.fromCharCode(...buf.subarray(i,i+32768));
              setScript((await api.scriptExtract(file.name,btoa(bin))).text);
            }catch(e){toast((e as Error).message,"err")}finally{setBusy(false)}
          }}/>
        </label>
        <AutoText className="txt rc-script" minRows={5} maxRows={14} value={script} spellCheck={false}
          onChange={(e) => setScript(e.target.value)} onKeyDown={(e) => e.stopPropagation()}
          placeholder={"一行一个镜头，【】里写画面提示，例如：\n今天带你逛遍老城区【街景全景】\n先来这家开了三十年的面馆【店门口特写】"} />
        <div className="rc-tpl">
          {TEMPLATES.map((t) => <button key={t.id} className={template === t.id ? "on" : ""} title={t.desc} onClick={() => setTemplate(t.id)}>{t.emoji} {t.name}</button>)}
        </div>
        <div className="rc-row">
          {stored?.rows.length ? <button className="btn" onClick={() => setStoryboardOpen(true)}>打开分镜表</button> : null}
          <div className="grow" />
          <button className="btn btn-glow" disabled={busy} onClick={build}><Sparkles size={13} /> {busy ? "拆分中…" : "拆分剧本"}</button>
        </div>
      </div>
    );
  }

  // ---- 详情：某个剪法 ----
  if (cur) {
    const m = METHODS[cur.id];
    const t = last(cur.id);
    const running = stateOf(t) === "run";
    return (
      <div className="panel-body rc-body">
        <button className="rc-back" onClick={() => setOpen(null)}><ChevronLeft /> 全部剪法</button>
        <div className={`rc-hero ${m?.tone || "pink"}`}>
          <div className="ic">{m?.icon || <Wand2 />}</div>
          <div><b>{cur.name}</b><span>{m?.short}</span></div>
          {priceChip(cur)}
        </div>
        {m && <p className="rc-desc">{m.desc}</p>}
        <div className="rc-facts">
          {m && <div><Cpu /> {m.how}</div>}
          {m && <div><Sparkles /> {m.fit}</div>}
          <div><Scissors /> {selection.length ? `只处理选中的 ${selection.length} 段` : "处理主轨全部片段（先在时间线上选中就只处理选中的）"}</div>
        </div>
        <div className="rc-row">
          {t?.result?.planId && <button className="btn ghost" onClick={() => setAgentTab("chat")}>看计划</button>}
          <div className="grow" />
          <button className="btn btn-glow rc-try" disabled={running || !cur.available} title={cur.reason || ""} onClick={(e) => tryMethod(cur, e)}>
            <Wand2 size={13} /> {running ? "处理中…" : t ? "再试一次" : "试一试"}
          </button>
        </div>
        {!cur.available && cur.reason && <div className="rc-res err">{cur.reason}</div>}
        <MethodResult t={t} />
        <p className="rc-p">结果先出修改计划，点「应用」才改，能整组撤销。</p>
      </div>
    );
  }

  // ---- 总览：4 张剪法卡片 + 按剧本粗剪入口 ----
  return (
    <div className="panel-body rc-body">
      <button className="rc-entry" onClick={() => setOpen("script")}>
        <div className="ic"><Clapperboard /></div>
        <div><b>引用剧本剪辑</b><span>{stored?.rows.length ? `已拆 ${stored.rows.length} 段，继续编辑` : "首次剪辑从这里开始，导入剧本并匹配素材"}</span></div>
        <ChevronRight />
      </button>
      <div className="rc-grid">
        {methods.length === 0 && <div className="rc-p">剪法目录还没加载</div>}
        {methods.map((s) => {
          const m = METHODS[s.id];
          const st = stateOf(last(s.id));
          return (
            <button key={s.id} className={`rc-tile ${m?.tone || "pink"}`} onClick={() => setOpen(s.id)} title={m?.desc}>
              <div className="ic">{m?.icon || <Wand2 />}{st && <i className={`dot ${st}`} />}</div>
              <b>{s.name}</b>
              <span>{m?.short || s.name}</span>
              <em>{s.tags?.includes("测试") && s.price <= 0 ? "本机 · 免费" : priceText(s)}</em>
            </button>
          );
        })}
      </div>

    </div>
  );
}
