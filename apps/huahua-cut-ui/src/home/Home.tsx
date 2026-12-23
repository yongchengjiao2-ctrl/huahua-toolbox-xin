import "./CompactHome.css";
import { ask } from "@/fx/confirm";
import { Folder, MoreHorizontal, Pencil, Plus, Search, Sparkle, Trash2 } from "lucide-react";
import { Button, CatFace, Dialog, Field, Input } from "@hh/ui";
import { useEffect, useState } from "react";
import { AppBar } from "@/editor/TopBar";
import { planPrice } from "@/editor/releasePrice";
import { priceText } from "@/editor/AIGen";
import { CapIcon } from "@/fx/icons";
import { agentPlans, skillName } from "@/lib/agentSkill";
import { api, coverUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import { ago, shortDur } from "@/lib/util";

/** 首页：项目墙 + 本机工具（和已开放的云端工具） */
export function Home() {
  const { projects, openProject, deleteProject, refreshProjects, setWizard, info } = useCut();
  const [q, setQ] = useState("");
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null);
  const [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null);

  useEffect(() => {
    const close = () => setMenu(null);
    window.addEventListener("click", close);
    return () => window.removeEventListener("click", close);
  }, []);

  const list = projects.filter((p) => !q || p.name.toLowerCase().includes(q.toLowerCase()));
  // 导入文件夹：先选文件夹，再进向导（素材那一步已经填好）
  const importFolder = async () => {
    const dirs = await native.pickFolders();
    if (!dirs.length) return;
    sessionStorage.setItem("cut-wizard-paths", JSON.stringify(dirs));
    setWizard("create");
  };
  const fromScript = () => {
    sessionStorage.setItem("cut-wizard-step", "2");
    setWizard("ai");
  };

  return (
    <div className="studio">
      <AppBar />
      <main className="hm">
        <div className="hm-head">
          <div><h1>项目</h1><p>{projects.length ? "继续上次的剪辑，或新建一个" : "从一个新项目开始"}</p></div>
          <span className="hm-gap" />
          {projects.length > 5 && <label className="srch hm-search"><Search /><input aria-label="搜索项目" placeholder="搜索项目" value={q} onChange={(e) => setQ(e.target.value)} /></label>}
          <div className="hm-acts">
            <button type="button" className="pill" onClick={importFolder}><Folder />导入素材文件夹</button>
            <button type="button" className="pill" onClick={fromScript}>从剧本开始</button>
            <button type="button" className="pill" onClick={() => setWizard("ai")}><Sparkle />AI 一键成片</button>
            <button type="button" className="pill w" onClick={() => setWizard("create")}><Plus />新建项目</button>
          </div>
        </div>

        {info && !projects.length ? (
          <div className="hm-empty">
            <CatFace size={132} />
            <b>还没有项目</b>
            <span>新建一个，把视频、图片和音频拖进来就能剪；有剧本的话，可以让 AI 先排一版。</span>
            <div><Button variant="primary" onClick={() => setWizard("create")}>新建项目</Button><Button onClick={() => setWizard("ai")}>AI 一键成片</Button></div>
          </div>
        ) : (
          <div className="pj">
            {!q && (
              <section className="draft-new">
                <button type="button" className="cov new" aria-label="空白项目" onClick={() => setWizard("create")}><Plus /></button>
                <b className="nm">空白项目</b>
              </section>
            )}
            {list.map((p) => (
              <section key={p.id} className="draft" title={`${p.name} · ${p.clipCount} 个片段`} onClick={() => openProject(p.id)}>
                <button type="button" className="cov" aria-label={`打开 ${p.name}`}>
                  {p.cover && <img key={p.updatedAt} src={coverUrl(p.id, p.updatedAt)} alt="" loading="lazy" onError={(e) => { e.currentTarget.style.display = "none"; }} />}
                  {p.durationUs > 0 && <em>{shortDur(p.durationUs)}</em>}
                </button>
                <button type="button" className="more" aria-label={`${p.name} 的更多操作`} onClick={(e) => { e.stopPropagation(); setMenu({ id: p.id, x: Math.min(e.clientX, innerWidth - 170), y: e.clientY }); }}><MoreHorizontal /></button>
                <b className="nm">{p.name}</b>
                <span className="meta">{p.ratio === "original" ? "原始比例" : p.ratio} · {ago(p.updatedAt)}</span>
              </section>
            ))}
          </div>
        )}
        {q && !list.length && <p className="hm-none">没有名字里带「{q}」的项目。<button type="button" onClick={() => setQ("")}>清空搜索</button></p>}

        <Tools />
      </main>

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

const TOOL_DESC: Record<string, string> = {
  loudness: "整片音量拉到同一水平",
  denoise: "压低底噪，人声更清楚",
  autocut: "剪掉口播里的停顿",
  beat: "切点对齐节拍",
  scenes: "按镜头变化切开",
  zoom: "给画面加推拉",
  grade: "套用调色滤镜",
  roughcut: "按剧本排一版",
  copywrite: "写口播和带货文案",
  title: "按内容起标题",
  tts: "把文字念成配音",
  asr: "听写人声，生成字幕",
  translate: "把字幕翻成另一种语言",
  cover: "按描述生成封面图",
  vision: "给镜头写画面描述",
  sfx: "按描述或画面生成音效",
};
const ORDER = ["loudness", "denoise", "autocut", "beat", "scenes", "zoom", "grade", "roughcut"];
const rank = (id: string) => (ORDER.indexOf(id) + 1 || 99);

/** 本机工具：点一下新建草稿并打开对应工具。云端开放了什么，另起一组列出来，写 Skill 名和价格，不写模型编号 */
function Tools() {
  const catalog = useCut((s) => s.catalog);
  const createProject = useCut((s) => s.createProject);
  const caps = catalog?.capabilities || [];
  const local = caps.filter((c) => c.services.some((s) => s.local)).sort((a, b) => rank(a.id) - rank(b.id));
  const skills = agentPlans(catalog);
  const cloud = caps.filter((c) => !local.includes(c));
  const open = async (id: string, name: string) => {
    await createProject({ ratio: "original", name });
    const st = useCut.getState();
    if (id === "agent") st.setAgentTab("chat");
    else if (id === "roughcut") st.setAgentTab("rough");
    else st.setLeftTab("ai");
  };
  const about = (id: string) => id === "agent"
    ? skills.length ? skills.map(skillName).join("、") : "说一句话，按要求改片"
    : TOOL_DESC[id] || "打开后填写要求";
  const cost = (c: (typeof caps)[number]) => {
    if (c.id === "agent" && skills.length) return planPrice(skills[0]);
    const svc = c.services.find((s) => s.cloud);
    return svc ? priceText(svc) : "";
  };
  return (
    <>
      {local.length > 0 && (
        <section className="tools" aria-label="本机工具">
          <h2>本机工具<span>免费，不联网</span></h2>
          <div className="tool">{local.map((c) => (
            <button type="button" key={c.id} title="新建项目并打开这个工具" onClick={() => open(c.id, c.name)}><CapIcon name={c.icon} size={20} /><span><b>{c.name}</b><small>{about(c.id)}</small></span></button>
          ))}</div>
        </section>
      )}
      {cloud.length > 0 && (
        <section className="tools" aria-label="云端工具">
          <h2>云端工具<span>按次扣积分，失败退回</span></h2>
          <div className="tool">{cloud.map((c) => (
            <button type="button" key={c.id} title="新建项目并打开这个工具" onClick={() => open(c.id, c.name)}><CapIcon name={c.icon} size={20} /><span><b>{c.name}</b><small>{[about(c.id), cost(c)].filter(Boolean).join(" · ")}</small></span></button>
          ))}</div>
        </section>
      )}
    </>
  );
}
