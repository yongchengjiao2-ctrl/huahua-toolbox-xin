import { Clapperboard, Film, MoreHorizontal, Pencil, Plus, Search, Settings2, Trash2, Wand2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { burst, Logo, TitleBar } from "@/fx/fx";
import { ExportQueue } from "@/editor/ExportQueue";
import { CapIcon } from "@/fx/icons";
import { api, thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import { ago, shortDur } from "@/lib/util";
import { SettingsModal } from "@/editor/SettingsModal";

const RATIOS = ["9:16", "16:9", "1:1", "3:4", "4:3"];
const FEATURED = ["oneclick", "tts", "asr", "align", "autocut", "highlights", "beat", "grade", "upscale", "matting", "desub", "agent"];

export function Home() {
  const { projects, createProject, openProject, deleteProject, catalog, info, refreshProjects } = useCut();
  const [ratio, setRatio] = useState(localStorage.getItem("cut-ratio") || "9:16");
  const [q, setQ] = useState("");
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null);
  const [showSettings, setShowSettings] = useState(false);

  useEffect(() => {
    const close = () => setMenu(null);
    window.addEventListener("click", close);
    return () => window.removeEventListener("click", close);
  }, []);

  const tools = useMemo(() => {
    const caps = catalog?.capabilities || [];
    return FEATURED.map((id) => caps.find((c) => c.id === id)).filter(Boolean) as NonNullable<typeof catalog>["capabilities"];
  }, [catalog]);

  const list = projects.filter((p) => !q || p.name.includes(q));

  const start = (e: React.MouseEvent) => {
    burst(e.clientX, e.clientY, 26);
    localStorage.setItem("cut-ratio", ratio);
    createProject(ratio);
  };

  return (
    <div className="home">
      <TitleBar right={<ExportQueue />}>
        <Logo />
        <div style={{ width: 24 }} />
        <div className="num" style={{ width: 240, height: 30 }}>
          <Search size={14} color="rgba(255,255,255,.4)" />
          <input placeholder="搜索草稿" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <button className="btn ghost icon" title="设置" onClick={() => setShowSettings(true)}><Settings2 /></button>
      </TitleBar>
      <div className="home-body">
        <div className="hero">
          <button className="create" onClick={start}>
            <div className="plus"><Plus /></div>
            <b>开始创作</b>
            <div className="ratios" onClick={(e) => e.stopPropagation()}>
              {RATIOS.map((r) => (
                <span key={r} className={r === ratio ? "on" : ""} onClick={() => setRatio(r)}>{r}</span>
              ))}
            </div>
          </button>
          <div className="aitools">
            <h4><Wand2 size={16} color="#ff8fc0" /> AI 工具 {info && <span className="chip cy" style={{ marginLeft: "auto" }}>MCP 已开放</span>}</h4>
            <div className="aitools-grid">
              {tools.map((c) => (
                <div
                  key={c.id}
                  className="aitile"
                  onClick={async (e) => {
                    burst(e.clientX, e.clientY, 12);
                    await createProject(ratio, c.name);
                    useCut.getState().setLeftTab("ai");
                  }}
                >
                  <div className="ic"><CapIcon name={c.icon} /></div>
                  <b>{c.name}</b>
                </div>
              ))}
            </div>
          </div>
        </div>

        <div className="sec">
          <div className="sec-head">
            <h4><Clapperboard size={16} color="#c9a8ff" /> 草稿 <span className="chip">{projects.length}</span></h4>
          </div>
          {list.length === 0 ? (
            <div className="empty">暂无草稿</div>
          ) : (
            <div className="drafts">
              {list.map((p) => (
                <div key={p.id} className="draft" onClick={() => openProject(p.id)}>
                  <div className="cov">
                    {p.cover ? <img src={thumbUrl(p.id, p.cover, 0, 240)} alt="" loading="lazy" /> : <div className="ph"><Film size={28} /></div>}
                    <span className="dur">{shortDur(p.durationUs)}</span>
                    <button
                      className="btn icon more"
                      style={{ width: 26, height: 26, background: "rgba(0,0,0,.55)" }}
                      onClick={(e) => {
                        e.stopPropagation();
                        setMenu({ id: p.id, x: e.clientX, y: e.clientY });
                      }}
                    >
                      <MoreHorizontal size={14} />
                    </button>
                  </div>
                  <div className="nm">{p.name}</div>
                  <div className="meta">{p.ratio} · {ago(p.updatedAt)}</div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {menu && (
        <div className="menu" style={{ left: menu.x, top: menu.y }} onClick={(e) => e.stopPropagation()}>
          <button onClick={() => { const p = projects.find((x) => x.id === menu.id); setRenaming({ id: menu.id, name: p?.name || "" }); setMenu(null); }}>
            <Pencil /> 重命名
          </button>
          <button className="danger" onClick={() => { if (confirm("删除草稿？素材文件不会被删除")) deleteProject(menu.id); setMenu(null); }}>
            <Trash2 /> 删除
          </button>
        </div>
      )}
      {renaming && (
        <div className="modal-mask" onClick={() => setRenaming(null)}>
          <div className="modal" style={{ width: 380 }} onClick={(e) => e.stopPropagation()}>
            <div className="hd">重命名</div>
            <div className="bd">
              <input className="input" autoFocus value={renaming.name} onChange={(e) => setRenaming({ ...renaming, name: e.target.value })} />
            </div>
            <div className="ft">
              <button className="btn" onClick={() => setRenaming(null)}>取消</button>
              <button
                className="btn btn-glow"
                onClick={async () => {
                  await api.ops(renaming.id, [{ type: "set_project", args: { name: renaming.name } }], "重命名");
                  setRenaming(null);
                  refreshProjects();
                }}
              >
                确定
              </button>
            </div>
          </div>
        </div>
      )}
      {showSettings && <SettingsModal onClose={() => setShowSettings(false)} />}
    </div>
  );
}
