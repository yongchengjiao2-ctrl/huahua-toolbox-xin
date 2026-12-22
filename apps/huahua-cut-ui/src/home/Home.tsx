import "./CompactHome.css";
import { ask } from "@/fx/confirm";
import { ChevronLeft, ChevronRight, Clapperboard, FileText, Film, FolderInput, MoreHorizontal, Pencil, Plug, Plus, Search, Sparkles, Trash2, Wand2 } from "lucide-react";
import { Button, Chip, Dialog, EmptyState, Field, IconButton, Input, SearchInput } from "@hh/ui";
import { useEffect, useState, type ReactNode } from "react";
import { burst, Logo, TitleBar } from "@/fx/fx";
import { ExportQueue } from "@/editor/ExportQueue";
import { CapIcon } from "@/fx/icons";
import { api, coverUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import { AvatarMenu } from "@/ui/AvatarMenu";
import { ago, shortDur } from "@/lib/util";

/** 首页：开始（两个主入口 + 三种开始方式）→ 最近项目 → 更多工具（两行大图块） */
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
  const [page,setPage]=useState(0);
  const [width,setWidth]=useState(innerWidth);
  useEffect(()=>{
    const measure=()=>setWidth(innerWidth);
    window.addEventListener("resize",measure);
    return ()=>window.removeEventListener("resize",measure);
  },[]);
  const size=Math.min(9, Math.max(3,Math.floor((width-36)/176)));
  const pages=Math.ceil(list.length/size);
  const current=Math.min(page,Math.max(0,pages-1));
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
      <TitleBar right={<div className="tb-right"><ExportQueue /><AvatarMenu /></div>}>
        <Logo />
        <div style={{ width: 16 }} />
        <SearchInput className="home-search" size="sm" placeholder="搜索草稿" value={q} onChange={(v) => { setQ(v); setPage(0); }} />
      </TitleBar>
      <div className="home-body">
        {/* 开始：两个主入口只出现这一次；右侧是另外三种开始方式 */}
        <section className="home-hero">
          <div className="home-hero__text">
            <Chip tone="accent" icon={<Sparkles />}>花花工具箱 · AI 智能剪辑</Chip>
            <h1>有剧本，就有好片子</h1>
            <p>从空白草稿开始自己剪，或者交给 AI，用素材和剧本先出一版粗剪。</p>
            <div className="home-hero__actions">
              <Button variant="primary" size="lg" icon={<Plus />} onClick={open("create")}>开始创作</Button>
              <Button size="lg" icon={<Wand2 />} onClick={open("ai")}>AI 一键成片</Button>
            </div>
            <small className="home-hero__note">开始创作：空白草稿，在时间线上自己剪 · AI 一键成片：素材 + 剧本，AI 出一版粗剪</small>
          </div>
          <div className="home-hero__more">
            <Quick icon={<FolderInput />} name="导入素材文件夹" desc="整个文件夹一次导入，再进新建向导" onClick={importFolder} />
            <Quick icon={<FileText />} name="从剧本开始" desc="txt / docx / srt，也可以让 AI 帮写" onClick={(e) => { sessionStorage.setItem("cut-wizard-step", "2"); open("ai")(e); }} />
            <Quick icon={<Plug />} name="连接 AI 编程工具" desc="MCP · 让 Codex 等 Agent 直接剪片" onClick={() => openSettings("mcp")} />
          </div>
        </section>

        <section className="sec home-recent">
          <div className="sec-head">
            <h4><Clapperboard size={16} /> 最近项目 <Chip size="sm" mono>{list.length}</Chip></h4>
            {pages>1&&<div className="home-pages">
              <IconButton size="sm" variant="secondary" label="上一页" icon={<ChevronLeft />} disabled={!current} onClick={()=>setPage(current-1)} />
              <span className="mono">{current+1} / {pages}</span>
              <IconButton size="sm" variant="secondary" label="下一页" icon={<ChevronRight />} disabled={current+1>=pages} onClick={()=>setPage(current+1)} />
            </div>}
          </div>
          {list.length === 0 ? (
            <EmptyState
              icon={q ? <Search /> : <Clapperboard />}
              title={q ? "没有找到草稿" : "还没有作品"}
              reason={q ? `没有名字里带「${q}」的草稿` : "新建一个草稿，导入素材后就会出现在这里"}
              actions={q ? <Button onClick={() => setQ("")}>清空搜索</Button> : <Button icon={<Plus />} onClick={open("create")}>新建草稿</Button>}
            />
          ) : (
            <div className="drafts" style={{gridTemplateColumns:`repeat(${size},minmax(0,1fr))`}}>
              {list.slice(current*size,(current+1)*size).map((p) => (
                <div key={p.id} className="draft" onClick={() => openProject(p.id)}>
                  <div className="cov">
                    <div className="ph"><Film size={28} /></div>
                    {p.cover && <img key={p.updatedAt} style={{position:"absolute",inset:0,objectFit:"cover",objectPosition:"50% 36%"}} src={coverUrl(p.id,p.updatedAt)} alt="" loading="lazy" onError={e=>{e.currentTarget.style.display="none"}} />}
                    <span className="dur">{shortDur(p.durationUs)}</span>
                    <button
                      className="btn icon more"
                      aria-label="更多操作"
                      onClick={(e) => {
                        e.stopPropagation();
                        setMenu({ id: p.id, x: e.clientX, y: e.clientY });
                      }}
                    >
                      <MoreHorizontal size={14} />
                    </button>
                  </div>
                  <div className="nm">{p.name}</div>
                  <div className="meta">{p.ratio === "original" ? "原始" : p.ratio} · {p.clipCount} 个片段 · {ago(p.updatedAt)}</div>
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
      <Dialog
        open={!!renaming}
        onClose={() => setRenaming(null)}
        title="重命名草稿"
        width={380}
        footer={<>
          <Button onClick={() => setRenaming(null)}>取消</Button>
          <Button
            variant="primary"
            disabled={!renaming?.name.trim()}
            onClick={async () => {
              if (!renaming) return;
              await api.ops(renaming.id, [{ type: "set_project", args: { name: renaming.name } }], "重命名");
              setRenaming(null);
              refreshProjects();
            }}
          >
            确定
          </Button>
        </>}
      >
        {renaming && (
          <Field label="草稿名称">
            <Input autoFocus value={renaming.name} onChange={(e) => setRenaming({ ...renaming, name: e.target.value })} />
          </Field>
        )}
      </Dialog>
    </div>
  );
}

function Quick({ icon, name, desc, onClick }: { icon: ReactNode; name: string; desc: string; onClick: (e: React.MouseEvent) => void }) {
  return (
    <button className="qtile" onClick={onClick}>
      <div className="ic">{icon}</div>
      <div><b>{name}</b><span>{desc}</span></div>
      <ChevronRight className="go" />
    </button>
  );
}

/** 「更多工具」第二行的一句话说明（没有登记的能力显示服务名） */
const TOOL_DESC: Record<string, string> = {
  loudness: "整片音量拉到同一水平",
  denoise: "压低底噪，人声更清楚",
  autocut: "自动剪掉口播里的停顿",
  beat: "切点对齐音乐节拍",
  scenes: "按镜头变化自动切开",
  zoom: "给静态画面加推拉运镜",
  grade: "一键套用调色 LUT",
  roughcut: "按剧本自动出一版粗剪",
};

/** 更多工具：不常用的 AI 能力收在这里，两行大图块，点一下新建草稿并打开对应工具 */
function MoreTools() {
  const catalog = useCut((s) => s.catalog);
  const createProject = useCut((s) => s.createProject);
  const caps = catalog?.capabilities || [];
  if (caps.length === 0) return null;

  return (
    <section className="sec">
      <div className="sec-head">
        <h4><Sparkles size={16} /> 更多工具 <Chip size="sm" mono>{caps.length}</Chip></h4>
        <span className="sec-hint">点一下会新建草稿并打开这个工具</span>
      </div>
      <div className="tool-grid">
          {caps.map((c) => {
            const cloud = c.services.some((s) => s.cloud);
            return (
              <button
                key={c.id}
                type="button"
                className="stile"
                onClick={async (e) => {
                  burst(e.clientX, e.clientY, 12);
                  await createProject({ ratio: "original", name: c.name });
                  if (c.id === "agent") useCut.getState().setAgentTab("chat");
                  else useCut.getState().setLeftTab("ai");
                }}
              >
                <div className="ic"><CapIcon name={c.icon} /></div>
                <div className="stile__text">
                  <b>{c.name}</b>
                  <span>{TOOL_DESC[c.id] || c.services.map((s) => s.name).join(" · ")}</span>
                </div>
                <Chip size="sm" tone={cloud ? "info" : "success"}>{cloud ? "云端 · 按次" : "本机 · 免费"}</Chip>
              </button>
            );
          })}
      </div>
    </section>
  );
}
