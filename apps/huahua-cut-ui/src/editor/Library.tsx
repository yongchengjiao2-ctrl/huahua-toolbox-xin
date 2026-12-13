import {
  ArrowLeftRight, Bot, Clapperboard, Copy, Film, Image as ImageIcon, Music, Play, Plus, SlidersHorizontal, Smile, Sparkles, Type, Upload, Wand2,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { burst } from "@/fx/fx";
import { CapIcon } from "@/fx/icons";
import { thumbUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { findClip, useCut, type LeftTab } from "@/lib/store";
import type { AIInput, Media, Op } from "@/lib/types";
import { CloudBar, CloudCapCard, priceText, TaskList } from "./AIGen";
import { shortDur, US } from "@/lib/util";
import { AdjustFields } from "./Inspector";
import { DEFAULT_GRADE, EFFECTS, LOOKS, STICKERS, TEXT_PRESETS, TRANSITIONS } from "./looks";

const TABS: { id: LeftTab; name: string; icon: typeof Film }[] = [
  { id: "media", name: "媒体", icon: Clapperboard },
  { id: "audio", name: "音频", icon: Music },
  { id: "text", name: "文本", icon: Type },
  { id: "sticker", name: "贴纸", icon: Smile },
  { id: "effect", name: "特效", icon: Sparkles },
  { id: "transition", name: "转场", icon: ArrowLeftRight },
  { id: "filter", name: "滤镜", icon: Film },
  { id: "adjust", name: "调节", icon: SlidersHorizontal },
  { id: "ai", name: "AI", icon: Wand2 },
];

export function Rail() {
  const leftTab = useCut((s) => s.leftTab);
  const setLeftTab = useCut((s) => s.setLeftTab);
  return (
    <div className="rail">
      {TABS.map((t) => (
        <button key={t.id} className={leftTab === t.id ? "on" : ""} onClick={() => setLeftTab(t.id)}>
          <t.icon />
          {t.name}
        </button>
      ))}
    </div>
  );
}

/** 当前操作对象：选中的片段，否则主轨播放头下的片段 */
function useTargetClip() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => s.selection);
  // 播放头只取到「在哪个片段上」这一级，避免每帧重渲染
  const playheadUs = useCut((s) => {
    if (!s.project || s.selection.length) return 0;
    const main = s.project.tracks.find((t) => t.main);
    return main?.clips.find((c) => s.playheadUs >= c.startUs && s.playheadUs < c.startUs + c.durationUs)?.startUs ?? -1;
  });
  if (!project) return undefined;
  if (selection.length) return findClip(project, selection[0])?.clip;
  const main = project.tracks.find((t) => t.main);
  return main?.clips.find((c) => playheadUs >= c.startUs && playheadUs < c.startUs + c.durationUs);
}

function MediaCard({ m }: { m: Media }) {
  const project = useCut((s) => s.project);
  const apply = useCut((s) => s.apply);
  const [hover, setHover] = useState(false);
  const pid = project!.id;
  return (
    <div
      className="mcard"
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("application/x-cut-media", m.id);
        e.dataTransfer.effectAllowed = "copy";
      }}
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onDoubleClick={() => apply([{ type: "add_clip", args: { mediaId: m.id } }], "添加素材")}
    >
      {m.kind === "audio" ? (
        <div className="ph" style={{ background: "linear-gradient(135deg,#123d3a,#1d6b62)" }}><Music /></div>
      ) : (
        <img src={thumbUrl(pid, m.id, hover && m.kind === "video" ? Math.min(m.durationUs / 2, 3 * US) : 0, 160)} alt="" loading="lazy" draggable={false} />
      )}
      <div className="nm">{m.name}</div>
      {m.kind !== "image" && <span className="dur">{shortDur(m.durationUs)}</span>}
      <button
        className="add"
        title="添加到轨道"
        onClick={(e) => {
          e.stopPropagation();
          burst(e.clientX, e.clientY, 10);
          apply([{ type: "add_clip", args: { mediaId: m.id } }], "添加素材");
        }}
      >
        <Plus />
      </button>
    </div>
  );
}

function DropZone({ kind = "media" }: { kind?: "media" | "audio" }) {
  const importPaths = useCut((s) => s.importPaths);
  const busy = useCut((s) => s.busy);
  const [over, setOver] = useState(false);
  useEffect(() => {
    const onFiles = (e: Event) => {
      if (useCut.getState().wizard) return; // 新建向导打开时文件归向导
      importPaths((e as CustomEvent).detail as string[]);
    };
    window.addEventListener("cut-files", onFiles);
    return () => window.removeEventListener("cut-files", onFiles);
  }, [importPaths]);
  return (
    <div
      className={`drop ${over ? "over" : ""}`}
      onClick={async () => importPaths(await native.pickFiles(kind))}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        // WebView2：把 File 对象交给宿主换成本机路径
        const wv = (window as any).chrome?.webview;
        if (wv?.postMessageWithAdditionalObjects && e.dataTransfer.files.length) wv.postMessageWithAdditionalObjects("files-dropped", e.dataTransfer.files);
      }}
    >
      <Upload />
      <span>{busy ? "导入中…" : "导入"}</span>
    </div>
  );
}

function MediaTab({ filter }: { filter: (m: Media) => boolean }) {
  const p = useCut((s) => s.project)!;
  const [sub, setSub] = useState<"all" | "video" | "image">("all");
  const list = p.media.filter(filter).filter((m) => sub === "all" || m.kind === sub);
  return (
    <>
      <DropZone />
      <div className="seg" style={{ marginBottom: 10 }}>
        {(["all", "video", "image"] as const).map((k) => (
          <button key={k} className={sub === k ? "on" : ""} onClick={() => setSub(k)}>{{ all: "全部", video: "视频", image: "图片" }[k]}</button>
        ))}
      </div>
      <div className="mgrid">{list.map((m) => <MediaCard key={m.id} m={m} />)}</div>
    </>
  );
}

function AudioTab() {
  const p = useCut((s) => s.project)!;
  const apply = useCut((s) => s.apply);
  const list = p.media.filter((m) => m.kind === "audio" || (m.kind === "video" && m.hasAudio));
  return (
    <>
      <DropZone kind="audio" />
      <div className="subhead">音频素材</div>
      {list.map((m) => (
        <div key={m.id} className="cap" style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <div className="ic" style={{ width: 28, height: 28, borderRadius: 8, display: "grid", placeItems: "center", background: "linear-gradient(135deg,#123d3a,#1d6b62)" }}><Music size={14} /></div>
          <div style={{ flex: 1, minWidth: 0 }}>
            <div style={{ whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>{m.name}</div>
            <div className="kbd">{shortDur(m.durationUs)}{m.kind === "video" ? " · 视频原声" : ""}</div>
          </div>
          <button className="btn icon" title="添加" onClick={() => apply([{ type: "add_clip", args: { mediaId: m.id, asAudio: true, trackId: p.tracks.find((t) => t.kind === "audio")?.id } }], "添加音频")}><Plus /></button>
        </div>
      ))}
    </>
  );
}

function TextTab() {
  const apply = useCut((s) => s.apply);
  const playheadUs = () => useCut.getState().playheadUs;
  return (
    <>
      <div className="subhead">花字</div>
      <div className="preset-grid">
        {TEXT_PRESETS.map((t) => (
          <div key={t.name} className="preset" onClick={(e) => { burst(e.clientX, e.clientY, 10); apply([{ type: "add_text", args: { text: t.name === "默认" ? "默认文本" : t.name, startUs: playheadUs(), style: { align: "center", ...t.style } } }], "添加文本"); }}>
            <div className="sw" style={{ color: t.style.color, WebkitTextStroke: t.style.stroke ? `1px ${t.style.stroke}` : undefined, background: (t.style as any).background || "rgba(255,255,255,.04)", textShadow: t.name === "霓虹" ? "0 0 10px #ff5fa2" : undefined }}>T</div>
            {t.name}
          </div>
        ))}
      </div>
      <div className="subhead">字幕</div>
      <button className="btn" style={{ width: "100%", justifyContent: "center" }} onClick={() => useCut.getState().setLeftTab("ai")}><Wand2 /> 识别字幕 / 文稿匹配</button>
    </>
  );
}

function StickerTab() {
  const apply = useCut((s) => s.apply);
  const playheadUs = useCut.getState().playheadUs;
  return (
    <div className="preset-grid">
      {STICKERS.map((s) => (
        <div key={s} className="preset" style={{ fontSize: 30 }} onClick={() => apply([{ type: "add_text", args: { text: s, startUs: playheadUs, durationUs: 2 * US, y: 0.2, style: { size: 0.12, color: "#FFFFFF", animation: "bounce" } } }], "贴纸")}>
          {s}
        </div>
      ))}
    </div>
  );
}

function ApplyGrid({ items, onApply, preview }: { items: { id: string; name: string }[]; onApply: (id: string) => void; preview?: (id: string) => React.CSSProperties }) {
  const target = useTargetClip();
  return (
    <>
      {!target && <div className="subhead">先选中片段</div>}
      <div className="preset-grid">
        {items.map((it) => (
          <div key={it.id} className="preset" style={{ opacity: target ? 1 : 0.5 }} onClick={(e) => { if (!target) return; burst(e.clientX, e.clientY, 10); onApply(it.id); }}>
            <div className="sw" style={{ background: "linear-gradient(135deg,#ff5fa2,#7c5cff 60%,#22d3ee)", ...(preview?.(it.id) || {}) }} />
            {it.name}
          </div>
        ))}
      </div>
    </>
  );
}

const LOCAL_NOTES: Record<string, string> = {
  beat: "检测配乐节拍：打上节拍标记，并把主轨切点收到最近的节拍上",
  zoom: "给主轨画面交替加缓慢推近 / 拉远，已有动画的会跳过",
  grade: "给主轨画面套滤镜，强度 80%，之后可在检查器里细调",
  denoise: "给有声音的片段打开降噪和人声增强",
  loudness: "量出每段的平均音量，调到同一水平",
};

function AITab() {
  const catalog = useCut((s) => s.catalog);
  const runAI = useCut((s) => s.runAI);
  const selection = useCut((s) => s.selection);
  const tasks = useCut((s) => s.tasks);
  const [picked, setPicked] = useState<Record<string, string>>({});
  const [drafts, setDrafts] = useState<Record<string, AIInput>>({ translate: { lang: "英语" } });
  const groups = catalog?.groups || [];
  const running = useMemo(() => Object.values(tasks).filter((t) => !t.cloud && (t.status === "running" || t.status === "queued")), [tasks]);
  if (!catalog) return <div className="placeholder"><Bot /> 加载中</div>;
  const useDraft = (cap: string, input: AIInput) => {
    setDrafts((d) => ({ ...d, [cap]: { ...d[cap], ...input } }));
    document.getElementById(`cap-${cap}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  };
  return (
    <>
      <CloudBar />
      <TaskList onUse={useDraft} />
      {groups.map((g) => {
        const caps = catalog.capabilities.filter((c) => c.group === g.id);
        if (!caps.length) return null;
        return (
          <div key={g.id}>
            <div className="subhead">{g.name}</div>
            {caps.map((c) => {
              const sel = picked[c.id] || c.services.find((s) => s.default)?.id || c.services[0]?.id;
              const svc = c.services.find((s) => s.id === sel);
              // 对话改片 / 一键成片不是一次性任务：分别打开右侧对话和 AI 粗剪分镜表
              if (c.id === "agent" || c.id === "oneclick") {
                const chat = c.id === "agent";
                return (
                  <div key={c.id} id={`cap-${c.id}`} className="cap">
                    <div className="top">
                      <div className="ic"><CapIcon name={c.icon} /></div>
                      <b>{c.name}</b>
                      <button className="btn btn-glow" style={{ height: 26, padding: "0 10px" }}
                        onClick={() => (chat ? useCut.getState().setAgentOpen(true) : useCut.getState().setStoryboardOpen(true))}>
                        {chat ? <><Bot size={12} /> 打开对话</> : <><Clapperboard size={12} /> 打开分镜表</>}
                      </button>
                    </div>
                    <div className="cap-note">{chat ? "在右侧用一句话改片：先出修改计划、标出要改的地方，点「应用」才改，每轮可撤销" : "剧本 + 素材 → 分镜表 → 一键生成粗剪"}</div>
                    {chat && (
                      <div className="svcs">
                        {c.services.map((s) => (
                          <span key={s.id} className={`svc ${s.default ? "on" : ""}`} title={s.reason || ""}>
                            {s.name}<small>{s.cloud ? priceText(s) : ""}</small>
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                );
              }
              if (svc?.cloud) {
                return (
                  <div key={c.id} id={`cap-${c.id}`} className="cap">
                    <div className="top"><div className="ic"><CapIcon name={c.icon} /></div><b>{c.name}</b></div>
                    <CloudCapCard cap={c} svc={svc} services={c.services} pick={(id) => setPicked({ ...picked, [c.id]: id })}
                      draft={drafts[c.id] || {}} setDraft={(v) => setDrafts((d) => ({ ...d, [c.id]: v }))} />
                  </div>
                );
              }
              const busy = running.some((t) => t.capability === c.id);
              return (
                <div key={c.id} id={`cap-${c.id}`} className="cap">
                  <div className="top">
                    <div className="ic"><CapIcon name={c.icon} /></div>
                    <b>{c.name}</b>
                    <button
                      className="btn btn-glow"
                      style={{ height: 26, padding: "0 10px" }}
                      disabled={!svc?.available || busy}
                      title={svc?.skill ? "复制指令，粘贴到已连接 MCP 的编程工具" : svc?.available ? "" : svc?.reason}
                      onClick={(e) => {
                        burst(e.clientX, e.clientY, 12);
                        if (svc?.skill) { copyPrompt(svc.prompt || svc.name); return; }
                        runAI(c.id, sel!, { clipIds: selection, ...(c.id === "grade" ? { look: drafts.grade?.look || "clear" } : {}) });
                      }}
                    >
                      {svc?.skill ? <><Copy size={12} /> 复制指令</> : busy ? "处理中" : <><Play size={12} /> 开始</>}
                    </button>
                  </div>
                  <div className="svcs">
                    {c.services.map((s) => (
                      <span key={s.id} className={`svc ${s.id === sel ? "on" : ""} ${s.available || s.cloud ? "" : "off"}`} onClick={() => (s.available || s.cloud) && setPicked({ ...picked, [c.id]: s.id })} title={s.reason || ""}>
                        {s.name}
                        {s.tags?.slice(0, 1).map((t) => <span key={t} className={`chip ${t === "推荐" ? "hot" : ""}`} style={{ height: 16, fontSize: 10 }}>{t}</span>)}
                        <small>{s.cloud ? priceText(s) : s.price > 0 ? `${s.price}/${s.unit}` : s.available ? "" : s.reason}</small>
                      </span>
                    ))}
                  </div>
                  {c.id === "grade" && svc?.local && (
                    <div className="svcs">
                      {LOOKS.map(({ id, name }) => (
                        <span key={id} className={`svc ${(drafts.grade?.look || "clear") === id ? "on" : ""}`}
                          onClick={() => setDrafts((d) => ({ ...d, grade: { ...(d.grade || {}), look: id } }))}>{name}</span>
                      ))}
                    </div>
                  )}
                  {(c.id === "beat" || c.id === "zoom" || c.id === "grade" || c.id === "denoise" || c.id === "loudness") && svc?.local && (
                    <div className="cap-note">{LOCAL_NOTES[c.id]}{selection.length ? "（只处理选中的片段）" : ""}</div>
                  )}
                </div>
              );
            })}
          </div>
        );
      })}
    </>
  );
}

export function Library() {
  const leftTab = useCut((s) => s.leftTab);
  const apply = useCut((s) => s.apply);
  const target = useTargetClip();
  const tab = TABS.find((t) => t.id === leftTab)!;
  const setClip = (patch: Record<string, unknown>, label: string) => target && apply([{ type: "set_clip", args: { clipId: target.id, patch } } as Op], label);
  return (
    <div className="panel">
      <div className="panel-head"><tab.icon size={15} /><b>{tab.name}</b></div>
      <div className="panel-body">
        {leftTab === "media" && <MediaTab filter={(m) => m.kind !== "audio"} />}
        {leftTab === "audio" && <AudioTab />}
        {leftTab === "text" && <TextTab />}
        {leftTab === "sticker" && <StickerTab />}
        {leftTab === "effect" && (
          <ApplyGrid items={EFFECTS} onApply={(id) => setClip({ effects: Array.from(new Set([...(target?.effects || []), id])) }, "特效")} />
        )}
        {leftTab === "transition" && (
          <ApplyGrid items={TRANSITIONS} onApply={(id) => setClip({ transitionIn: { kind: id, durationUs: useCut.getState().settings.transitionDurUs || US / 2 } }, "转场")} />
        )}
        {leftTab === "filter" && (
          <ApplyGrid
            items={LOOKS}
            preview={(id) => ({ filter: LOOKS.find((l) => l.id === id)?.css, background: "linear-gradient(135deg,#ffb4a2,#e5989b 40%,#6d6875)" })}
            onApply={(id) => setClip({ grade: { ...DEFAULT_GRADE, ...(target?.grade || {}), look: id, intensity: 1 } }, "滤镜")}
          />
        )}
        {leftTab === "adjust" && (target ? <AdjustFields clip={target} /> : <div className="placeholder"><ImageIcon /> 先选中片段</div>)}
        {leftTab === "ai" && <AITab />}
      </div>
    </div>
  );
}

function copyPrompt(prompt: string) {
  const done = () => useCut.getState().toast("已复制 · 粘贴到已连接花花剪辑 MCP 的编程工具", "ok");
  navigator.clipboard?.writeText(prompt).then(done, () => {
    const t = document.createElement("textarea");
    t.value = prompt; document.body.appendChild(t); t.select();
    try { document.execCommand("copy"); done(); } finally { t.remove(); }
  });
}
