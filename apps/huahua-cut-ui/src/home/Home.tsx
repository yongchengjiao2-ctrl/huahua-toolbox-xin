import { ask } from "@/fx/confirm";
import { Clapperboard, Coins, FileText, Film, FolderInput, MoreHorizontal, Pencil, Plug, Plus, Search, Settings2, Sparkles, Trash2, UserRound, Wand2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { burst, Logo, TitleBar } from "@/fx/fx";
import { ExportQueue } from "@/editor/ExportQueue";
import { CapIcon } from "@/fx/icons";
import { api, thumbUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { ACCOUNT_HINT, fmtPts, useCut } from "@/lib/store";
import { ago, shortDur } from "@/lib/util";

/** 首页：大横幅（开始创作 / AI 一键成片）→ 常用 → 最近项目 → 更多工具（横向拖动条） */
export function Home() {
  const { projects, openProject, deleteProject, refreshProjects, setWizard, openSettings } = useCut();
  const [q, setQ] = useState("");
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null);

  useEffect(() => {
    const close = () => setMenu(null);
    window.addEventListener("click", close);
    return () => window.removeEventListener("click", close);
  }, []);

  const list = projects.filter((p) => !q || p.name.toLowerCase().includes(q.toLowerCase()));
  const open = (mode: "create" | "ai") => (e: React.MouseEvent) => {
    burst(e.clientX, e.clientY, 26);
    setWizard(mode);
  };
  // 导入文件夹：先选文件夹，再进向导（素材那一步已经填好）
  const importFolder = async (e: React.MouseEvent) => {
    burst(e.clientX, e.clientY, 14);
    const dirs = await native.pickFolders();
    if (!dirs.length) return;
    sessionStorage.setItem("cut-wizard-paths", JSON.stringify(dirs));
    setWizard("create");
  };

  return (
    <div className="home">
      <TitleBar right={<><AccountChip /><ExportQueue /><button className="btn ghost icon" title="设置" onClick={() => openSettings()}><Settings2 /></button></>}>
        <Logo />
        <div style={{ width: 24 }} />
        <div className="num" style={{ width: 240, height: 30 }}>
          <Search size={14} color="rgba(255,255,255,.4)" />
          <input placeholder="搜索草稿" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
      </TitleBar>
      <div className="home-body">
        <section className="banner">
          <div className="banner-text">
            <div className="banner-kicker"><Sparkles size={14} /> 花花工具箱 · AI 智能剪辑</div>
            <h1>有剧本，就有好片子</h1>
            <p>自己剪：新建空白草稿，导入素材在时间线上剪。交给 AI：给素材和剧本，AI 挑镜头、配字幕和音乐，先出一版粗剪再精修。</p>
            <div className="banner-actions">
              <button className="cta" onClick={open("create")}>
                <span><Plus /> 开始创作</span><small>空白草稿 · 自己在时间线上剪</small>
              </button>
              <button className="cta2" onClick={open("ai")}>
                <span><Wand2 /> AI 一键成片</span><small>素材 + 剧本 · AI 出一版粗剪</small>
              </button>
            </div>
          </div>
          <div className="banner-art">
            <i className="orb o1" /><i className="orb o2" /><i className="orb o3" />
            <img src="./brand/huahua-face-cut-256.png" alt="" draggable={false} />
          </div>
        </section>

        <section className="quick">
          <Quick icon={<Plus />} name="开始创作" desc="空白草稿，自己剪" tone="pink" onClick={open("create")} />
          <Quick icon={<Wand2 />} name="AI 一键成片" desc="给剧本，AI 出粗剪" tone="violet" onClick={open("ai")} />
          <Quick icon={<FolderInput />} name="导入素材文件夹" desc="整个文件夹一次导入" tone="amber" onClick={importFolder} />
          <Quick icon={<FileText />} name="从剧本开始" desc="txt / docx / srt / AI 帮写" tone="cyan" onClick={(e) => { sessionStorage.setItem("cut-wizard-step", "2"); open("ai")(e); }} />
          <Quick icon={<Plug />} name="连接 AI 编程工具" desc="MCP：让 Claude 等帮你剪" tone="green" onClick={() => openSettings("mcp")} />
        </section>

        <section className="sec">
          <div className="sec-head">
            <h4><Clapperboard size={16} color="#ffc27a" /> 最近项目 <span className="chip">{projects.length}</span></h4>
          </div>
          {list.length === 0 ? (
            <div className="empty-big" onClick={open("create")}>
              <img src="./brand/huahua-face-cut-256.png" alt="" />
              <b>{q ? "没有找到草稿" : "还没有作品"}</b>
              <span>{q ? "换个关键词试试" : "点这里开始第一个创作"}</span>
            </div>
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
                  <div className="meta">{p.ratio === "original" ? "原始" : p.ratio} · {ago(p.updatedAt)}</div>
                </div>
              ))}
            </div>
          )}
        </section>

        <MoreTools />
      </div>

      {menu && (
        <div className="menu" style={{ left: menu.x, top: menu.y }} onClick={(e) => e.stopPropagation()}>
          <button onClick={() => { const p = projects.find((x) => x.id === menu.id); setRenaming({ id: menu.id, name: p?.name || "" }); setMenu(null); }}>
            <Pencil /> 重命名
          </button>
          <button className="danger" onClick={async () => {
            const id = menu.id;
            const name = projects.find((x) => x.id === id)?.name || "";
            setMenu(null);
            if (await ask({ title: `删除「${name}」？`, body: "草稿会移到回收目录，素材文件不会被删除", ok: "删除", danger: true })) deleteProject(id);
          }}>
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
    </div>
  );
}

function Quick({ icon, name, desc, tone, onClick }: { icon: ReactNode; name: string; desc: string; tone: string; onClick: (e: React.MouseEvent) => void }) {
  return (
    <button className={`qtile ${tone}`} onClick={onClick}>
      <div className="ic">{icon}</div>
      <div><b>{name}</b><span>{desc}</span></div>
    </button>
  );
}

function AccountChip() {
  const cloud = useCut((s) => s.cloud);
  const openSettings = useCut((s) => s.openSettings);
  if (!cloud.loggedIn) {
    const name = cloud.toolboxUser?.displayName || cloud.toolboxUser?.username;
    return (
      <button className="btn ghost acct" title={ACCOUNT_HINT} onClick={() => openSettings("account")}>
        <UserRound /> {name || "未同步账号"}
      </button>
    );
  }
  return (
    <button className="btn ghost acct" title="AI 与账号" onClick={() => openSettings("account")}>
      <UserRound /> {cloud.user?.displayName || cloud.user?.username}
      {cloud.balance !== undefined && <span className="chip hot"><Coins size={11} /> {fmtPts(cloud.balance)}</span>}
    </button>
  );
}

/** 更多工具：不常用的 AI 能力收在这里，横向拖动 / 滚轮浏览，点一下新建草稿并打开对应工具 */
function MoreTools() {
  const catalog = useCut((s) => s.catalog);
  const createProject = useCut((s) => s.createProject);
  const ref = useRef<HTMLDivElement>(null);
  const drag = useRef<{ x: number; left: number; moved: boolean } | null>(null);
  const [edge, setEdge] = useState({ l: false, r: true });
  const caps = useMemo(() => catalog?.capabilities || [], [catalog]);

  const onScroll = () => {
    const el = ref.current;
    if (!el) return;
    setEdge({ l: el.scrollLeft > 4, r: el.scrollLeft + el.clientWidth < el.scrollWidth - 4 });
  };
  useEffect(onScroll, [caps]);
  if (caps.length === 0) return null;

  return (
    <section className="sec">
      <div className="sec-head">
        <h4><Sparkles size={16} color="#c9a8ff" /> 更多工具 <span className="chip">{caps.length}</span></h4>
        <span className="hint">拖动或滚轮浏览</span>
      </div>
      <div className={`strip ${edge.l ? "fl" : ""} ${edge.r ? "fr" : ""}`}>
        <div
          ref={ref}
          className="strip-in"
          onScroll={onScroll}
          onWheel={(e) => { if (ref.current && Math.abs(e.deltaY) > Math.abs(e.deltaX)) ref.current.scrollLeft += e.deltaY; }}
          onPointerDown={(e) => { drag.current = { x: e.clientX, left: ref.current!.scrollLeft, moved: false }; }}
          onPointerMove={(e) => {
            const d = drag.current;
            if (!d || !(e.buttons & 1)) return;
            const dx = e.clientX - d.x;
            if (Math.abs(dx) > 4) d.moved = true;
            ref.current!.scrollLeft = d.left - dx;
          }}
          onPointerUp={() => setTimeout(() => (drag.current = null))}
        >
          {caps.map((c) => (
            <div
              key={c.id}
              className="stile"
              onClick={async (e) => {
                if (drag.current?.moved) return;
                burst(e.clientX, e.clientY, 12);
                await createProject({ ratio: "original", name: c.name });
                if (c.id === "agent") useCut.getState().setAgentOpen(true);
                else useCut.getState().setLeftTab("ai");
              }}
            >
              <div className="ic"><CapIcon name={c.icon} /></div>
              <b>{c.name}</b>
              <span>{c.services.some((s) => s.cloud) ? "云端" : "本地"}</span>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
