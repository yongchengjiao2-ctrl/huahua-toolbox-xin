import { ask } from "@/fx/confirm";
import {
  ArrowDown, ArrowUp, AudioLines, Captions, Clapperboard, Eye, Film, Image as ImageIcon, Lock, Mic, Music, Pause, Play, Plus, RefreshCw, ScanSearch, Sparkles, Trash2, Wand2, X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { burst } from "@/fx/fx";
import { api, thumbUrl } from "@/lib/api";
import { fmtPts, useCut } from "@/lib/store";
import type { AnalysisEstimate, Media, MediaAnalysis, SBPick, SBRow, Shot, Storyboard as SB } from "@/lib/types";
import { US } from "@/lib/util";
import { TEMPLATES } from "@/home/NewWizard";
import { AutoText } from "@/ui/AutoText";

const sec = (us: number) => `${(us / US).toFixed(1)}s`;
const VOICES: [string, string][] = [["", "默认"], ["nova", "温柔女声"], ["shimmer", "活力女声"], ["alloy", "中性"], ["onyx", "沉稳男声"], ["echo", "清亮男声"], ["fable", "讲故事"]];
const newRowId = () => `row_${Math.random().toString(16).slice(2, 14)}`;

/** 一个素材的分析状态：镜头 / 人声 / 画面 / 节拍 四个小标记 */
function MediaStatus({ m, a }: { m: Media; a?: MediaAnalysis }) {
  const pid = useCut((s) => s.project?.id || "");
  const done = (k: string) => a?.done?.includes(k);
  const skip = (k: string) => a?.skipped?.[k];
  const marks: [string, string, boolean][] = m.kind === "audio"
    ? [["beats", a?.bpm ? `节拍 ${Math.round(a.bpm)}` : "节拍", true], ["speech", a?.speech?.length ? `人声 ${a.speech.length} 句` : "人声", false]]
    : [["shots", a?.shots?.length ? `镜头 ${a.shots.length}` : "镜头", true], ["speech", a?.speech?.length ? `人声 ${a.speech.length} 句` : "人声", false], ["vision", "画面", false]];
  const running = a?.status === "running";
  return (
    <div className={`sb-media ${running ? "run" : ""}`}>
      {m.kind === "audio" ? <div className="th aud"><Music /></div> : <img className="th" src={thumbUrl(pid, m.id, 0, 90)} alt="" loading="lazy" />}
      <div className="info">
        <b title={m.name}>{m.name}</b>
        <div className="marks">
          {marks.map(([k, n, local]) => (
            <span key={k} className={`mk ${done(k) ? "ok" : skip(k) ? "skip" : ""}`} title={skip(k) || (done(k) ? "已完成" : local ? "本机分析，免费" : "云端分析，扣积分")}>{n}</span>
          ))}
        </div>
        {running && <div className="bar"><i style={{ width: `${Math.round((a?.progress || 0) * 100)}%` }} /><span>{a?.stage}</span></div>}
        {a?.status === "failed" && <small className="bad">{a.error}</small>}
        {a?.status === "paused" && <small>已暂停</small>}
      </div>
    </div>
  );
}

/** 换镜头：先列备选，再列全部镜头（带画面描述） */
function ShotPicker({ row, onPick, onClose }: { row: SBRow; onPick: (p: SBPick) => void; onClose: () => void }) {
  const p = useCut((s) => s.project)!;
  const analysis = useCut((s) => s.analysis);
  const [q, setQ] = useState("");
  const shots = useMemo(() => {
    const out: { m: Media; s: Shot }[] = [];
    for (const m of p.media) {
      if (m.kind === "audio") continue;
      const a = analysis?.media.find((x) => x.mediaId === m.id);
      const list = a?.shots?.length ? a.shots : [{ inUs: 0, outUs: m.kind === "image" ? 3 * US : m.durationUs }];
      for (const s of list) out.push({ m, s });
    }
    const k = q.trim();
    return k ? out.filter(({ m, s }) => (s.desc || "").includes(k) || (s.tags || []).some((t) => t.includes(k)) || m.name.includes(k)) : out;
  }, [p.media, analysis, q]);
  const fit = (m: Media, s: Shot): SBPick => {
    const d = row.durUs;
    let inUs = s.inUs + Math.max(0, (s.outUs - s.inUs - d) / 2);
    if (m.kind !== "image") inUs = Math.max(0, Math.min(inUs, m.durationUs - d));
    return { mediaId: m.id, inUs: Math.round(inUs), outUs: Math.round(m.kind === "image" ? d : Math.min(m.durationUs, inUs + d)), why: "手动" };
  };
  const card = (pk: SBPick, m: Media | undefined, desc: string, key: string, tag?: string) =>
    m && (
      <button key={key} className={`sb-shot ${row.pick?.mediaId === pk.mediaId && Math.abs((row.pick?.inUs || 0) - pk.inUs) < US / 2 ? "on" : ""}`} onClick={() => onPick({ ...pk, why: "手动" })}>
        <img src={thumbUrl(p.id, m.id, (pk.inUs + pk.outUs) / 2, 120)} alt="" loading="lazy" />
        {tag && <em>{tag}</em>}
        <span>{desc || m.name}</span>
        <small>{m.name} · {sec(pk.inUs)}</small>
      </button>
    );
  return (
    <div className="modal-mask" onClick={onClose}>
      <div className="modal sb-picker" onClick={(e) => e.stopPropagation()}>
        <div className="hd">
          <span className="grow">换镜头 · {row.text || row.visual || "这一段"}</span>
          <input className="sb-search" placeholder="搜画面描述、关键词、文件名" value={q} onChange={(e) => setQ(e.target.value)} />
          <button className="btn ghost icon" onClick={onClose}><X /></button>
        </div>
        <div className="bd">
          {!!row.alts?.length && !q && (
            <>
              <div className="subhead">推荐</div>
              <div className="sb-shots">{row.alts.map((a, i) => card(a, p.media.find((m) => m.id === a.mediaId), shotDesc(analysis?.media, a), `alt${i}`, a.why))}</div>
            </>
          )}
          <div className="subhead">全部镜头 · {shots.length}</div>
          <div className="sb-shots">{shots.map(({ m, s }, i) => card(fit(m, s), m, s.desc || "", `s${i}`))}</div>
        </div>
      </div>
    </div>
  );
}

function shotDesc(list: MediaAnalysis[] | undefined, pk?: SBPick) {
  if (!pk) return "";
  const a = list?.find((x) => x.mediaId === pk.mediaId);
  const mid = (pk.inUs + pk.outUs) / 2;
  return a?.shots?.find((s) => s.inUs <= mid && mid < s.outUs)?.desc || "";
}

function Row({ row, i, n, onChange, onMove, onDelete, onPick }: {
  row: SBRow; i: number; n: number; onChange: (r: SBRow) => void; onMove: (d: number) => void; onDelete: () => void; onPick: () => void;
}) {
  const p = useCut((s) => s.project)!;
  const analysis = useCut((s) => s.analysis);
  const m = row.pick ? p.media.find((x) => x.id === row.pick!.mediaId) : undefined;
  const [text, setText] = useState(row.text);
  const [visual, setVisual] = useState(row.visual || "");
  useEffect(() => { setText(row.text); setVisual(row.visual || ""); }, [row.id, row.text, row.visual]);
  const setDur = (v: number) => {
    const d = Math.round(Math.max(0.3, Math.min(60, v)) * US);
    const pick = row.pick && m ? { ...row.pick, outUs: m.kind === "image" ? row.pick.inUs + d : Math.min(m.durationUs, row.pick.inUs + d) } : row.pick;
    onChange({ ...row, durUs: d, pick });
  };
  return (
    <div className={`sb-row k-${row.kind}`}>
      <div className="no">{i + 1}</div>
      <button className="pick" onClick={onPick} title="换镜头">
        {m ? <img src={thumbUrl(p.id, m.id, row.pick ? (row.pick.inUs + row.pick.outUs) / 2 : 0, 120)} alt="" /> : <div className="empty"><ImageIcon /> 选镜头</div>}
        {row.locked && <i className="lk"><Lock /></i>}
        <span className="swap">换镜头</span>
      </button>
      <div className="txt">
        <textarea value={text} rows={2} placeholder="台词 / 旁白" onChange={(e) => setText(e.target.value)} onBlur={() => text !== row.text && onChange({ ...row, text })} />
        <input value={visual} placeholder="画面要求，如：面馆门口招牌特写" onChange={(e) => setVisual(e.target.value)} onBlur={() => visual !== (row.visual || "") && onChange({ ...row, visual })} />
      </div>
      <div className="meta">
        <span className={`kind ${row.kind}`} title={row.kind === "talk" ? "素材自带人声，按台词对齐" : "空镜，配旁白配音"}>{row.kind === "talk" ? <><Mic /> 口播</> : <><Film /> 空镜</>}</span>
        {m && <small title={m.name}>{m.name}</small>}
        {row.pick && <small>{sec(row.pick.inUs)} → {sec(row.pick.outUs)}</small>}
        <small className="why">{row.pick?.why}{shotDesc(analysis?.media, row.pick) ? ` · ${shotDesc(analysis?.media, row.pick)}` : ""}</small>
      </div>
      <label className="dur" title="时长（秒）">
        <input type="number" step={0.1} min={0.3} value={(row.durUs / US).toFixed(1)} disabled={row.kind === "talk"} onChange={(e) => setDur(Number(e.target.value))} />
        <span>秒</span>
      </label>
      <div className="acts">
        <button className="btn ghost icon" disabled={i === 0} title="上移" onClick={() => onMove(-1)}><ArrowUp /></button>
        <button className="btn ghost icon" disabled={i === n - 1} title="下移" onClick={() => onMove(1)}><ArrowDown /></button>
        <button className="btn ghost icon" title="删除这一段" onClick={onDelete}><Trash2 /></button>
      </div>
    </div>
  );
}

export function StoryboardPanel() {
  const p = useCut((s) => s.project)!;
  const analysis = useCut((s) => s.analysis);
  const stored = useCut((s) => s.storyboard);
  const stage = useCut((s) => s.sbStage);
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  const settings = useCut((s) => s.settings);
  const { toast, setStoryboardOpen, setLoginOpen } = useCut.getState();
  const [sb, setSb] = useState<SB | undefined>(stored);
  const [script, setScript] = useState(stored?.script || p.script || "");
  const [template, setTemplate] = useState(stored?.template || p.template || "free");
  const [useAI, setUseAI] = useState(loggedIn);
  const [busy, setBusy] = useState("");
  const [picking, setPicking] = useState<SBRow | null>(null);
  const [est, setEst] = useState<AnalysisEstimate | null>(null);
  const saveTimer = useRef(0);

  useEffect(() => {
    if (!stored) return;
    setSb((cur) => (!cur || cur.updatedAt !== stored.updatedAt ? stored : cur));
  }, [stored]);
  useEffect(() => { setUseAI(loggedIn); }, [loggedIn]);
  useEffect(() => {
    api.analysisEstimate(p.id).then(setEst).catch(() => setEst(null));
  }, [p.id, p.media.length, analysis?.running, loggedIn]);
  useEffect(() => () => window.clearTimeout(saveTimer.current), []);

  const save = (next: SB, now = false) => {
    setSb(next);
    window.clearTimeout(saveTimer.current);
    const go = () => api.saveStoryboard(p.id, next).then((r) => setSb((cur) => (cur === next ? r : cur))).catch((e) => toast(e.message, "err"));
    if (now) return go();
    saveTimer.current = window.setTimeout(go, 500);
  };
  const run = async (label: string, fn: () => Promise<void>) => {
    setBusy(label);
    try {
      await fn();
    } catch (e: any) {
      if (/登录/.test(e.message)) setLoginOpen(true);
      toast(e.message || String(e), "err");
    } finally {
      setBusy("");
    }
  };

  const media = p.media;
  const byId = (id: string) => analysis?.media.find((a) => a.mediaId === id);
  const pendingCloud = (est?.shots || 0) > 0 || (est?.speechMinutes || 0) > 0;
  const analyze = (e: React.MouseEvent) =>
    run("analyze", async () => {
      if (!loggedIn) { setLoginOpen(true); return; }
      const limit = settings.confirmCost || 0;
      if (est && limit > 0 && est.cost > limit && !(await ask({ title: `素材分析预计 ${fmtPts(est.cost)} 积分`, body: `超过你设置的 ${limit} 积分提醒线，继续？`, ok: "继续" }))) return;
      burst(e.clientX, e.clientY, 14);
      await api.analyze(p.id, true);
    });
  const build = (e: React.MouseEvent) =>
    run("build", async () => {
      if (!script.trim()) { toast("先写剧本：一行一个镜头，【】里写画面提示", "info"); return; }
      if (sb?.rows.length && !(await ask({ title: "重新拆分剧本？", body: "会覆盖当前分镜表里的修改", ok: "重新拆分", danger: true }))) return;
      burst(e.clientX, e.clientY, 14);
      const r = await api.buildStoryboard(p.id, { script, template, useAI });
      setSb(r);
      toast(`拆成 ${r.rows.length} 段${r.cost > (sb?.cost || 0) ? ` · 累计 ${fmtPts(r.cost)} 积分` : ""}`, "ok");
    });
  const rematch = () =>
    run("match", async () => {
      if (sb) await save(sb, true);
      setSb(await api.rematch(p.id, undefined, useAI));
      toast("已重新匹配（锁定的镜头保留）", "ok");
    });
  const generate = (e: React.MouseEvent) =>
    run("gen", async () => {
      if (!sb) return;
      await save(sb, true);
      burst(e.clientX, e.clientY, 30);
      const r = await api.generateRoughCut(p.id);
      setSb(r.storyboard);
      toast("开始生成粗剪，光标正在时间线上排镜头", "ok");
      setStoryboardOpen(false);
    });

  const rows = sb?.rows || [];
  const total = rows.reduce((t, r) => t + (r.pick ? r.durUs : 0), 0);
  const setRows = (rs: SBRow[]) => sb && save({ ...sb, rows: rs });
  const audios = media.filter((m) => m.kind === "audio" && m.source !== "ai");

  return (
    <div className="sb-mask">
      <div className="sb-panel">
        <div className="sb-hd">
          <Clapperboard />
          <b>AI 粗剪 · 分镜表</b>
          <span className="sub">剧本拆成镜头段落，每段配好素材；逐行改完点「生成粗剪」，多光标落到时间线，整组可一次撤销</span>
          <span className="grow" />
          <button className="btn ghost icon" title="关闭（不影响时间线）" onClick={() => setStoryboardOpen(false)}><X /></button>
        </div>
        <div className="sb-body">
          <aside className="sb-side">
            <section>
              <div className="sb-sec-h">
                <span>① 素材分析</span>
                {analysis?.running
                  ? <button className="btn" onClick={() => run("pause", async () => { await api.analysisPause(p.id); })}><Pause /> 暂停</button>
                  : analysis?.paused || analysis?.media.some((a) => a.status === "paused")
                    ? <button className="btn" onClick={() => run("resume", async () => { await api.analysisResume(p.id); })}><Play /> 继续</button>
                    : null}
              </div>
              <div className="sb-medias">
                {media.length === 0 && <div className="hint">还没有素材：在左侧媒体库导入视频、图片和配乐</div>}
                {media.map((m) => <MediaStatus key={m.id} m={m} a={byId(m.id)} />)}
              </div>
              {pendingCloud && (
                <div className="sb-est">
                  <div>
                    <ScanSearch />
                    <span>
                      识别人声 {est!.speechMinutes ? `${est!.speechMinutes} 分钟` : "—"} · 理解画面 {est!.shots} 个镜头
                      <br />
                      <small>{est!.vision || est!.asr ? `预计 ${fmtPts(est!.cost)} 积分` : ""}{est!.notes?.length ? ` ${est!.notes.join("；")}` : ""}</small>
                    </span>
                  </div>
                  <button className="btn btn-glow" disabled={!!busy || analysis?.running} onClick={analyze}><Eye /> {loggedIn ? "云端分析" : "云端分析（需工具箱账号）"}</button>
                </div>
              )}
              {!!analysis?.cost && <div className="hint">素材分析累计 {fmtPts(analysis.cost)} 积分</div>}
            </section>
            <section>
              <div className="sb-sec-h"><span>② 剧本</span><small>{script.length} 字</small></div>
              <AutoText className="txt sb-script" minRows={7} maxRows={22} value={script} onChange={(e) => setScript(e.target.value)} onKeyDown={(e) => e.stopPropagation()}
                placeholder={"一行一个镜头，【】里写画面提示，例如：\n今天带你逛遍老城区【街景全景】\n先来这家开了三十年的面馆【店门口特写】"} />
              <div className="sb-tpl">
                {TEMPLATES.map((t) => <button key={t.id} className={template === t.id ? "on" : ""} title={t.desc} onClick={() => setTemplate(t.id)}>{t.emoji} {t.name}</button>)}
              </div>
              <label className="sb-ai">
                <input type="checkbox" checked={useAI} disabled={!loggedIn} onChange={(e) => setUseAI(e.target.checked)} />
                <span>用 AI 分段和匹配镜头{loggedIn ? "（按次扣积分）" : "（需从花花工具箱打开以同步账号；现在按行分段、按关键词匹配）"}</span>
              </label>
              <button className="btn btn-glow sb-build" disabled={!!busy} onClick={build}><Sparkles /> {busy === "build" ? "拆分中…" : rows.length ? "重新拆分剧本" : "拆分剧本并匹配素材"}</button>
            </section>
          </aside>

          <main className="sb-main">
            {rows.length === 0 ? (
              <div className="sb-empty">
                <Clapperboard />
                <p>还没有分镜</p>
                <small>在左边写好剧本，点「拆分剧本并匹配素材」。先做一次云端素材分析，空镜会按画面内容匹配，口播会按台词对齐人声。</small>
              </div>
            ) : (
              <>
                <div className="sb-thead"><span>#</span><span>镜头</span><span>台词 · 画面要求</span><span>素材</span><span>时长</span><span /></div>
                <div className="sb-rows">
                  {rows.map((r, i) => (
                    <Row key={r.id} row={r} i={i} n={rows.length}
                      onChange={(nr) => setRows(rows.map((x) => (x.id === r.id ? nr : x)))}
                      onMove={(d) => { const rs = [...rows]; [rs[i], rs[i + d]] = [rs[i + d], rs[i]]; setRows(rs); }}
                      onDelete={() => setRows(rows.filter((x) => x.id !== r.id))}
                      onPick={() => setPicking(r)} />
                  ))}
                  <button className="sb-add" onClick={() => setRows([...rows, { id: newRowId(), text: "", visual: "", durUs: 3 * US, kind: "broll" }])}><Plus /> 加一段</button>
                </div>
                {!!sb?.notes?.length && <div className="sb-notes">{sb.notes.map((n, i) => <div key={i}>· {n}</div>)}</div>}
              </>
            )}
            {sb && rows.length > 0 && (
              <div className="sb-ft">
                <label className="sb-opt" title="空镜段落用 AI 配音读旁白（扣积分）">
                  <input type="checkbox" checked={sb.voice} onChange={(e) => save({ ...sb, voice: e.target.checked })} />
                  <AudioLines /> AI 配音
                </label>
                {sb.voice && (
                  <select className="sel sb-voice" value={sb.voiceName || ""} onChange={(e) => save({ ...sb, voiceName: e.target.value })}>
                    {VOICES.map(([v, n]) => <option key={v} value={v}>{n}</option>)}
                  </select>
                )}
                <label className="sb-opt"><input type="checkbox" checked={sb.captions} onChange={(e) => save({ ...sb, captions: e.target.checked })} /><Captions /> 字幕</label>
                <label className="sb-opt">
                  <Music /> 配乐
                  <select className="sel sb-voice" value={sb.music || ""} onChange={(e) => save({ ...sb, music: e.target.value })}>
                    <option value="">自动</option>
                    <option value="none">不要配乐</option>
                    {audios.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                  </select>
                </label>
                <span className="grow" />
                <span className="sb-total">{rows.length} 段 · 约 {sec(total)}{sb.cost ? ` · 已用 ${fmtPts(sb.cost)} 积分` : ""}</span>
                <button className="btn" disabled={!!busy} onClick={rematch}><RefreshCw /> {busy === "match" ? "匹配中…" : "重新匹配"}</button>
                <button className="btn btn-glow" disabled={!!busy || sb.status === "generating"} onClick={generate}>
                  <Wand2 /> {busy === "gen" || sb.status === "generating" ? stage || "生成中…" : "生成粗剪"}
                </button>
              </div>
            )}
          </main>
        </div>
      </div>
      {picking && (
        <ShotPicker row={picking} onClose={() => setPicking(null)}
          onPick={(pk) => { setRows(rows.map((x) => (x.id === picking.id ? { ...x, pick: pk, locked: true, kind: "broll" } : x))); setPicking(null); }} />
      )}
    </div>
  );
}
