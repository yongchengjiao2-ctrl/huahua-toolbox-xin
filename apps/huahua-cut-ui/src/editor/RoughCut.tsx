import { Captions, Check, Clapperboard, Scissors, ShieldCheck, Sparkles, Wand2, X, AudioLines } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { AIService, AITask } from "@/lib/types";
import { TEMPLATES } from "@/home/NewWizard";
import { AutoText } from "@/ui/AutoText";
import { priceText } from "./AIGen";

// 剪法说明（界面只讲效果，背后用的是哪个 Skill 只在引擎里）
const METHODS: Record<string, { icon: ReactNode; desc: string; fit: string }> = {
  "rc.quickcut": { icon: <Scissors />, desc: "找出镜头切换和说话停顿，把长素材切成一段一段，方便挑镜头、删废片。", fit: "适合一条长原片、Vlog" },
  "rc.polish": { icon: <AudioLines />, desc: "剪掉说话中间的停顿空白，再把音量统一到短视频平台推荐的响度。", fit: "适合口播、讲解" },
  "rc.subs": { icon: <Captions />, desc: "在本机逐字识别说的话，按停顿自动断句，生成和声音对齐的字幕。", fit: "第一次用要下载识别模型" },
  "rc.check": { icon: <ShieldCheck />, desc: "检查最近一次导出的成片：黑屏、卡帧、静音、爆音、分辨率和帧率。", fit: "先导出一次再体检" },
};

function priceChip(s: AIService) {
  if (s.tags?.includes("测试") && s.price <= 0) return <span className="chip cy" title="测试期间不扣积分，正式价格以后台为准">测试中 · 免费</span>;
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

/** AI 对话 → AI 粗剪：按剧本粗剪（分镜表）+ 一键剪法 */
export function RoughCutTab() {
  const p = useCut((s) => s.project)!;
  const stored = useCut((s) => s.storyboard);
  const catalog = useCut((s) => s.catalog);
  const tasks = useCut((s) => s.tasks);
  const selection = useCut((s) => s.selection);
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  const { toast, setStoryboardOpen, runAI, setAgentTab } = useCut.getState();
  const [script, setScript] = useState(stored?.script || p.script || "");
  const [template, setTemplate] = useState(stored?.template || p.template || "free");
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (stored?.script && !script) setScript(stored.script); }, [stored?.script]);

  const methods = catalog?.capabilities.find((c) => c.id === "roughcut")?.services || [];
  const last = (id: string) =>
    Object.values(tasks).filter((t) => t.serviceId === id && t.projectId === p.id).sort((a, b) => b.seq - a.seq)[0];

  const build = async (e: React.MouseEvent) => {
    if (!script.trim()) { toast("先写剧本：一行一个镜头，【】里写画面提示", "info"); return; }
    setBusy(true);
    try {
      burst(e.clientX, e.clientY, 14);
      const r = await api.buildStoryboard(p.id, { script, template, useAI: loggedIn });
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

  return (
    <div className="panel-body rc-body">
      <section className="rc-sec">
        <div className="rc-h"><Clapperboard /> 按剧本粗剪</div>
        <p className="rc-p">剧本拆成镜头段落，自动配上素材，确认后多光标排到时间线。</p>
        <AutoText className="txt rc-script" minRows={5} maxRows={16} value={script} spellCheck={false}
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
      </section>

      <section className="rc-sec">
        <div className="rc-h"><Wand2 /> 一键剪法</div>
        <p className="rc-p">{selection.length ? `只处理选中的 ${selection.length} 段。` : "处理主轨全部片段；先在时间线上选中，就只处理选中的。"}结果先出修改计划，点「应用」才改，能整组撤销。</p>
        {methods.length === 0 && <div className="rc-p">剪法目录还没加载</div>}
        {methods.map((s) => {
          const m = METHODS[s.id];
          const t = last(s.id);
          const running = t && (t.status === "running" || t.status === "queued");
          return (
            <div key={s.id} className="rc-card">
              <div className="top">
                <div className="ic">{m?.icon || <Wand2 />}</div>
                <b>{s.name}</b>
                {priceChip(s)}
              </div>
              {m && <div className="desc">{m.desc}<small>{m.fit}</small></div>}
              <div className="rc-row">
                {t?.result?.planId && <button className="btn ghost" onClick={() => setAgentTab("chat")}>看计划</button>}
                <div className="grow" />
                <button className="btn" disabled={!!running || !s.available} title={s.reason || ""} onClick={(e) => tryMethod(s, e)}>{running ? "处理中…" : "试一试"}</button>
              </div>
              <MethodResult t={t} />
            </div>
          );
        })}
      </section>
    </div>
  );
}
