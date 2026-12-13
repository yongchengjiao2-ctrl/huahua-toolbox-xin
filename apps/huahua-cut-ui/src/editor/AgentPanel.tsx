import { Bot, Check, Copy, Play, Plug, X } from "lucide-react";
import { useState } from "react";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import type { EditPlan } from "@/lib/types";
import { CURSOR_COLORS } from "@/lib/util";

function McpCard() {
  const info = useCut((s) => s.info);
  const clients = useCut((s) => s.clients);
  const toast = useCut((s) => s.toast);
  const [open, setOpen] = useState(false);
  if (!info) return null;
  const { url, token } = info.mcp;
  const exe = (info as any).exe as string | undefined;
  const live = Object.entries(clients).filter(([, t]) => Date.now() - t < 10 * 60 * 1000);
  const json = JSON.stringify({ mcpServers: { "huahua-cut": { type: "http", url, headers: { Authorization: `Bearer ${token}` } } } }, null, 2);
  const cc = `claude mcp add --transport http huahua-cut ${url} --header "Authorization: Bearer ${token}"`;
  const stdio = exe ? `claude mcp add huahua-cut -- "${exe}" mcp-stdio` : "";
  const skillsDir = (info as any).skillsDir as string | undefined;
  const win = !!skillsDir && /^[a-zA-Z]:\\/.test(skillsDir);
  const skills = !skillsDir ? "" : win
    ? `New-Item -ItemType Directory -Force "$env:USERPROFILE\\.claude\\skills" | Out-Null; Copy-Item -Recurse -Force "${skillsDir}\\huahua-cut-*" "$env:USERPROFILE\\.claude\\skills\\"`
    : `mkdir -p ~/.claude/skills && cp -R "${skillsDir}"/huahua-cut-* ~/.claude/skills/`;
  const copy = (t: string) => {
    native.copy(t);
    toast("已复制", "ok");
  };
  return (
    <div className="mcpcard">
      <div className="hd"><Plug size={15} color="#22d3ee" /> MCP <span className="chip cy" style={{ marginLeft: "auto" }}><i className={`dot ${live.length ? "" : "off"}`} /> {live.length ? `${live.length} 个连接` : "等待连接"}</span></div>
      <code>{url}</code>
      <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
        <button className="btn" style={{ height: 26 }} onClick={() => copy(cc)}><Copy /> Claude Code</button>
        <button className="btn" style={{ height: 26 }} onClick={() => copy(json)}><Copy /> JSON 配置</button>
        {stdio && <button className="btn" style={{ height: 26 }} onClick={() => copy(stdio)}><Copy /> stdio</button>}
        {skills && <button className="btn" style={{ height: 26 }} title="复制安装命令：配音 / 识别字幕 / 文稿匹配 Skill" onClick={() => copy(skills)}><Copy /> Skills</button>}
        <button className="btn ghost" style={{ height: 26 }} onClick={() => setOpen(!open)}>{open ? "收起" : `${info.mcp.tools.length} 个工具`}</button>
      </div>
      {open && <div className="tools">{info.mcp.tools.map((t) => <span key={t} className="chip">{t}</span>)}</div>}
      {live.length > 0 && <div className="clients">{live.map(([n]) => <span key={n} className="chip ok"><Bot size={11} /> {n}</span>)}</div>}
    </div>
  );
}

const PACES = [1, 1.5, 2, 5];

function PlanCard({ plan }: { plan: EditPlan }) {
  const settings = useCut((s) => s.settings);
  const [cursors, setCursors] = useState(settings.cursors);
  const [pace, setPace] = useState(settings.pace);
  const done = plan.steps.filter((s) => s.status === "done").length;
  const groups = Array.from(new Set(plan.steps.map((s) => s.group).filter(Boolean)));
  return (
    <div className={`plan ${plan.status}`}>
      {plan.status === "running" && <div className="progress"><i style={{ width: `${(done / plan.steps.length) * 100}%` }} /></div>}
      <div className="hd">
        <Bot size={15} color="#ff8fc0" />
        <b>{plan.title}</b>
        <span className={`chip ${plan.status === "done" ? "ok" : plan.status === "pending" ? "hot" : ""}`}>
          {{ pending: "待执行", running: `${done}/${plan.steps.length}`, done: "完成", failed: "部分失败", discarded: "已放弃" }[plan.status]}
        </span>
      </div>
      <div className="src">{plan.source} · {plan.steps.length} 步{groups.length ? ` · ${groups.join(" / ")}` : ""}</div>
      <div className="steps">
        {plan.steps.map((s, i) => (
          <div key={i} className={`step ${s.status}`} style={{ ["--c" as any]: CURSOR_COLORS[s.cursor % CURSOR_COLORS.length] }} title={s.error || ""}>
            <span className="st">{s.status === "done" && <Check />}{s.status === "failed" && <X size={10} />}</span>
            <span>{s.label}</span>
            {s.group && <span className="chip grp">{s.group}</span>}
          </div>
        ))}
      </div>
      {plan.status === "pending" && (
        <div className="ft">
          <select className="input" style={{ width: 86, height: 28 }} value={cursors} onChange={(e) => setCursors(Number(e.target.value))} title="光标数">
            {[1, 2, 4, 6, 8, 12, 16].map((n) => <option key={n} value={n}>{n} 光标</option>)}
          </select>
          <div className="seg">{PACES.map((p) => <button key={p} className={pace === p ? "on" : ""} onClick={() => setPace(p)}>{p}x</button>)}</div>
          <div className="grow" />
          <button className="btn icon" title="放弃" onClick={() => api.discard(plan.id)}><X /></button>
          <button className="btn btn-glow" onClick={(e) => { burst(e.clientX, e.clientY, 24); api.approve(plan.id, cursors, pace); }}><Play size={13} /> 执行</button>
        </div>
      )}
      {plan.error && <div className="src" style={{ color: "#ff8b8f" }}>{plan.error}</div>}
    </div>
  );
}

export function AgentPanel() {
  const plans = useCut((s) => s.plans);
  const tasks = useCut((s) => s.tasks);
  const catalog = useCut((s) => s.catalog);
  const setAgentOpen = useCut((s) => s.setAgentOpen);
  const taskList = Object.values(tasks).slice(-6).reverse();
  const capName = (id: string) => catalog?.capabilities.find((c) => c.id === id)?.name || id;
  return (
    <div className="agent">
      <div className="panel-head">
        <Bot size={15} color="#ff8fc0" />
        <b>Agent</b>
        <div style={{ flex: 1 }} />
        <button className="btn ghost icon" onClick={() => setAgentOpen(false)}><X /></button>
      </div>
      <div className="panel-body">
        <McpCard />
        {taskList.map((t) => (
          <div key={t.id} className="cap">
            <div className="top"><b>{capName(t.capability)}</b><span className={`chip ${t.status === "done" ? "ok" : t.status === "failed" ? "" : "hot"}`}>{t.status === "done" ? "完成" : t.status === "failed" ? "失败" : `${Math.round(t.progress * 100)}%`}</span></div>
            {t.status === "running" && <div className="progress" style={{ marginTop: 8 }}><i style={{ width: `${Math.max(5, t.progress * 100)}%` }} /></div>}
            {t.error && <div className="kbd" style={{ color: "#ff8b8f", marginTop: 6 }}>{t.error}</div>}
            {t.status === "done" && t.result?.message && <div className="kbd" style={{ marginTop: 6 }}>{t.result.message}</div>}
          </div>
        ))}
        {plans.filter((p) => p.status !== "discarded").map((p) => <PlanCard key={p.id} plan={p} />)}
        {plans.length === 0 && taskList.length === 0 && (
          <div className="placeholder" style={{ height: 200 }}>
            <Bot />
            <span>剪辑计划会出现在这里</span>
          </div>
        )}
      </div>
    </div>
  );
}
