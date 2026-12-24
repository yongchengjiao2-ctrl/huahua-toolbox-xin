import { ContextMenu, MenuKeys } from "./ContextMenu";
import { Key } from "./Shortcuts";
import { PaneGrip } from "./Panes";
import { ImportStatus } from "./ImportStatus";
import { useImports } from "@/lib/imports";
import { deleteFolder, deleteMedia } from "./mediaActions";
import { PublishedPlans } from "./PublishedPlans";
import {
  AudioLines, Bot, Captions, ChevronRight, Copy, Folder, FolderPlus, FolderSymlink, Image as ImageIcon, Pencil, Trash2, Play, Plus, Search,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { CapIcon, ImportFolderIcon, ImportIcon } from "@/fx/icons";
import { api, thumbUrl } from "@/lib/api";
import { mediaDir } from "@/lib/mediaDir";
import { native, takeDrop } from "@/lib/native";
import { findClip, useCut, type LeftTab } from "@/lib/store";
import type { AIInput, Clip, Media, Op } from "@/lib/types";
import { SpeechInstall } from "./SpeechSetup";
import { useSpeech } from "@/lib/speech";
import { CloudCapCard, priceText, TaskList } from "./AIGen";
import { Button, Popover, Progress } from "@hh/ui";
import { shortDur, US } from "@/lib/util";
import { AdjustFields } from "./Inspector";
import { MusicTab } from "./MusicTab";
import { DEFAULT_GRADE, EFFECTS, LOOKS, STICKERS, TEXT_PRESETS, TRANSITIONS } from "./looks";

/** 左侧五个分页。贴纸、特效、转场、滤镜、调节收在「效果」里 */
const GROUPS: { id: string; name: string; tabs: LeftTab[] }[] = [
  { id: "media", name: "素材", tabs: ["media"] },
  { id: "music", name: "音频", tabs: ["music"] },
  { id: "text", name: "文字", tabs: ["text"] },
  { id: "fx", name: "效果", tabs: ["sticker", "effect", "transition", "filter", "adjust"] },
  { id: "ai", name: "工具", tabs: ["ai"] },
];
const FX_NAMES: Partial<Record<LeftTab, string>> = { sticker: "贴纸", effect: "特效", transition: "转场", filter: "滤镜", adjust: "调节" };

/** data-cut-entry 是后台功能目录登记的入口（left.tab.*），「效果」里的五类各有自己的入口 */
function LibTabs() {
  const leftTab = useCut((s) => s.leftTab);
  const setLeftTab = useCut((s) => s.setLeftTab);
  const lastFx = useRef<LeftTab>("transition");
  if (FX_NAMES[leftTab]) lastFx.current = leftTab;
  return (
    <div className="lt" role="tablist" aria-label="素材面板">
      <PaneGrip id="lib" />
      {GROUPS.map((g) => {
        const on = g.tabs.includes(leftTab);
        return (
          <button key={g.id} type="button" role="tab" aria-selected={on} className={on ? "on" : ""} data-lib-group={g.id}
            data-cut-entry={g.tabs.length === 1 ? "left.tab." + g.tabs[0] : undefined}
            onClick={() => { if (!on) setLeftTab(g.tabs.length === 1 ? g.tabs[0] : lastFx.current); }}>{g.name}</button>
        );
      })}
      <span className="lt-gap" />
      <ImportMenu />
    </div>
  );
}

function FxTabs() {
  const leftTab = useCut((s) => s.leftTab);
  const setLeftTab = useCut((s) => s.setLeftTab);
  return (
    <div className="fxt" role="tablist" aria-label="效果分类">
      {GROUPS[3].tabs.map((t) => (
        <button key={t} type="button" role="tab" aria-selected={leftTab === t} className={leftTab === t ? "on" : ""} data-cut-entry={"left.tab." + t} onClick={() => setLeftTab(t)}>{FX_NAMES[t]}</button>
      ))}
    </div>
  );
}

const NEW_FOLDER = "cut:new-folder";

function ImportMenu() {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLButtonElement>(null);
  const { importPaths, setLeftTab } = useCut.getState();
  const run = (f: () => void | Promise<void>) => { setOpen(false); setLeftTab("media"); void f(); };
  return (
    <>
      <button type="button" ref={anchor} className="ic lt-in" title="导入素材：视频、图片、音频或整个文件夹" aria-label="导入" aria-expanded={open} onClick={() => setOpen(!open)}><ImportIcon /></button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" className="menu-pop">
        <MenuKeys label="导入">
        <button type="button" role="menuitem" onClick={() => run(async () => importPaths(await native.pickFiles("media"), mediaDir.current))}><ImportIcon /> 导入文件</button>
        <button type="button" role="menuitem" onClick={() => run(async () => importPaths(await native.pickFolders(), mediaDir.current))}><ImportFolderIcon /> 导入文件夹</button>
        <button type="button" role="menuitem" onClick={() => run(() => { requestAnimationFrame(() => window.dispatchEvent(new Event(NEW_FOLDER))); })}><FolderPlus /> 新建文件夹</button>
        </MenuKeys>
      </Popover>
    </>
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

/** 拖动已选中的素材 = 一起移动；拖没选中的只动它自己 */
const movedWith = (id: string) => { const sel = useCut.getState().mediaSel; return sel.includes(id) ? sel : [id]; };
const addClips = (ids: string[]) => useCut.getState().apply(ids.map((mediaId) => ({ type: "add_clip", args: { mediaId } })), "添加素材");

function MediaCard({ m, on, flash, onPick, onMenu }: { m: Media; on: boolean; flash: boolean; onPick: (e: React.MouseEvent | React.KeyboardEvent) => void; onMenu: (e: React.MouseEvent) => void }) {
  const pid = useCut((s) => s.project!.id);
  const [hover, setHover] = useState(false);
  return (
    <div
      className={`as${on ? " on" : ""}${flash ? " flash" : ""}`}
      data-media-id={m.id}
      role="option"
      aria-selected={on}
      aria-label={m.name}
      tabIndex={0}
      title={`${m.name}（双击或点「＋」放进时间线）`}
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("application/x-cut-media", m.id);
        e.dataTransfer.effectAllowed = "copy";
      }}
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onClick={(e) => { e.stopPropagation(); onPick(e); }}
      onKeyDown={(e) => { if (e.key === "Enter" && e.target === e.currentTarget) onPick(e); }}
      onContextMenu={onMenu}
      onDoubleClick={() => addClips([m.id])}
    >
      <div className="as__pic">
        {m.kind === "audio"
          ? <AudioLines className="as__wave" />
          : <img src={thumbUrl(pid, m.id, hover && m.kind === "video" ? Math.min(m.durationUs / 2, 3 * US) : 0, 200)} alt="" loading="lazy" draggable={false} />}
        {m.kind !== "image" && <em>{shortDur(m.durationUs)}</em>}
        <button type="button" className="as__add" aria-label={`把 ${m.name} 放进时间线`} title="放进时间线"
          onClick={(e) => { e.stopPropagation(); addClips([m.id]); }} onDoubleClick={(e) => e.stopPropagation()}><Plus /></button>
        <button type="button" className="as__del" aria-label={`删除 ${m.name}`} title="从草稿删除（不动原文件）"
          onClick={(e) => { e.stopPropagation(); void deleteMedia(movedWith(m.id)); }} onDoubleClick={(e) => e.stopPropagation()}><Trash2 /></button>
      </div>
      <p>{m.name.replace(/\.(mp4|mov|m4v|mkv|webm|avi|ts|jpe?g|png|webp|bmp|gif)$/i, "")}</p>
    </div>
  );
}

/** 素材右键菜单：放进时间线、移到文件夹、删除。选了几个就对几个一起做 */
function MediaMenu({ x, y, ids, onClose }: { x: number; y: number; ids: string[]; onClose: () => void }) {
  const folders = useCut((s) => s.project!.folders) || [];
  const media = useCut((s) => s.project!.media);
  const [move, setMove] = useState(false);
  const n = ids.length > 1 ? ` ${ids.length} 个` : "";
  const at = new Set(media.filter((m) => ids.includes(m.id)).map((m) => m.folder || ""));
  const to = (folder: string) => useCut.getState().apply([{ type: "move_media", args: { mediaIds: ids, folder } }], "移到文件夹");
  const here = (f: string) => at.size === 1 && at.has(f);
  if (move) return (
    <ContextMenu key="move" x={x} y={y} label="移到文件夹" onClose={onClose}>
      <button role="menuitem" disabled={here("")} onClick={() => to("")}><Folder /> 最外层</button>
      {folders.map((f) => <button key={f} role="menuitem" title={f} disabled={here(f)} onClick={() => to(f)}><Folder /> <span className="menu-cut">{f.split("/").join(" / ")}</span></button>)}
    </ContextMenu>
  );
  return (
    <ContextMenu key="main" x={x} y={y} label="素材操作" onClose={onClose}>
      <button role="menuitem" onClick={() => addClips(ids)}><Plus /> 放进时间线{n}</button>
      {/* 换成文件夹列表，不走「选完就关」 */}
      <button role="menuitem" disabled={!folders.length} title={folders.length ? undefined : "还没有文件夹，先在「导入」里新建"} onClick={(e) => { e.stopPropagation(); setMove(true); }}><FolderSymlink /> 移到文件夹<ChevronRight className="menu-more" /></button>
      <hr />
      <button role="menuitem" className="danger" onClick={() => void deleteMedia(ids)}><Trash2 /> 删除{n}<Key id="media.delete" /></button>
    </ContextMenu>
  );
}

const FORMATS = "视频：mp4 mov m4v mkv webm avi ts mts m2ts flv wmv 3gp mpg\n图片：jpg png webp bmp\n音频：mp3 wav m4a aac flac ogg opus wma";

/** 文件夹卡片：点一下进入；把素材拖到上面就移进去；悬停出现重命名 / 删除 */
function FolderCard({ path, count, renaming, onOpen, onRename, onRenamed }: { path: string; count: number; renaming: boolean; onOpen: () => void; onRename: () => void; onRenamed: () => void }) {
  const apply = useCut((s) => s.apply);
  const [over, setOver] = useState(false);
  const name = path.split("/").pop()!;
  const [val, setVal] = useState(name);
  useEffect(() => setVal(name), [name, renaming]);
  const commit = () => {
    const v = val.trim();
    if (v && v !== name) apply([{ type: "rename_folder", args: { path, name: v } }], "重命名文件夹");
    onRenamed();
  };
  return (
    <div
      draggable={!renaming}
      onDragStart={e=>{e.dataTransfer.setData("application/x-cut-folder",path); e.dataTransfer.effectAllowed="copy";}}
      className={`mfolder ${over ? "over" : ""}`}
      onClick={() => !renaming && onOpen()}
      onDragOver={(e) => { if (e.dataTransfer.types.includes("application/x-cut-media")) { e.preventDefault(); setOver(true); } }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        setOver(false);
        const id = e.dataTransfer.getData("application/x-cut-media");
        if (!id) return;
        e.preventDefault();
        e.stopPropagation();
        apply([{ type: "move_media", args: { mediaIds: movedWith(id), folder: path } }], "移到文件夹");
      }}
    >
      <div className="fic"><Folder /></div>
      {renaming ? (
        <input autoFocus className="fname-in" value={val} onClick={(e) => e.stopPropagation()} onChange={(e) => setVal(e.target.value)}
          onFocus={(e) => e.target.select()} onBlur={commit}
          onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") (e.target as HTMLInputElement).blur(); if (e.key === "Escape") { setVal(name); onRenamed(); } }} />
      ) : (
        <div className="fname" title={path}>{name}</div>
      )}
      <span className="fcount">{count ? `${count} 个` : "空"}</span>
      {!renaming && (
        <div className="facts" onClick={(e) => e.stopPropagation()}>
          <button title="重命名" onClick={onRename}><Pencil /></button>
          <button title="删除文件夹" aria-label={`删除文件夹 ${name}`} onClick={() => void deleteFolder(path)}><Trash2 /></button>
        </div>
      )}
    </div>
  );
}

/** 素材：视频 / 图片 / 音频合在一起，可以分文件夹。导入条很小，拖文件或文件夹到这一栏任意位置也能导入 */
function MediaTab() {
  const p = useCut((s) => s.project)!;
  const importPaths = useCut((s) => s.importPaths);
  const apply = useCut((s) => s.apply);
  const [q, setQ] = useState("");
  const [sub, setSub] = useState<"all" | "video" | "image" | "audio">("all");
  const [over, setOver] = useState(false);
  const [dir, setDir] = useState("");
  const [renaming, setRenaming] = useState("");
  mediaDir.current = dir;
  const folders = p.folders || [];
  // 当前文件夹被删 / 改名后回到最外层
  useEffect(() => { if (dir && !folders.includes(dir)) setDir(""); }, [folders.join("|")]); // eslint-disable-line react-hooks/exhaustive-deps
  // 再次导入已有的素材：翻到它所在的文件夹，闪几下指给用户看
  const reveal = useImports((s) => s.reveal);
  const [flash, setFlash] = useState<string[]>([]);
  useEffect(() => {
    if (!reveal || reveal.projectId !== p.id || Date.now() - reveal.at > 3000) return;
    const all = p.media.filter((m) => reveal.ids.includes(m.id));
    if (!all.length) return;
    if (!all.some((m) => (m.folder || "") === dir)) setDir(all[0].folder || "");
    setQ("");
    setSub("all");
    setFlash(reveal.ids);
    const show = window.setTimeout(() => document.querySelector(".as.flash")?.scrollIntoView({ block: "nearest" }), 60);
    const end = window.setTimeout(() => setFlash([]), 2600);
    return () => { clearTimeout(show); clearTimeout(end); };
  }, [reveal]); // eslint-disable-line react-hooks/exhaustive-deps
  const picked = useCut((s) => s.mediaSel);
  const selectMedia = useCut((s) => s.selectMedia);
  const from = useRef(""); // Shift 连选的起点
  const [menu, setMenu] = useState<{ x: number; y: number; ids: string[] } | null>(null);
  // 换了文件夹、搜索或离开素材页，看不见的素材不能还选着
  useEffect(() => () => { mediaDir.current = ""; }, []);
  useEffect(() => () => selectMedia([]), [dir, q, sub, selectMedia]);
  const find = q.trim().toLowerCase();
  // 搜索时跨文件夹找
  const here = p.media.filter((m) => (find ? m.name.toLowerCase().includes(find) : (m.folder || "") === dir));
  const count = (k: string) => here.filter((m) => m.kind === k).length;
  const list = here.filter((m) => sub === "all" || m.kind === sub);
  const children = find ? [] : folders.filter((f) => f.startsWith(dir ? dir + "/" : "") && !f.slice(dir ? dir.length + 1 : 0).includes("/") && f !== dir);
  const itemsIn = (f: string) => p.media.filter((m) => m.folder === f || m.folder?.startsWith(f + "/")).length; // 含所有子文件夹
  const pick = (id: string, e: React.MouseEvent | React.KeyboardEvent) => {
    const ids = list.map((m) => m.id), a = ids.indexOf(from.current), b = ids.indexOf(id);
    if (e.shiftKey && a >= 0) return selectMedia(ids.slice(Math.min(a, b), Math.max(a, b) + 1));
    from.current = id;
    selectMedia(e.ctrlKey || e.metaKey ? (picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id]) : [id]);
  };
  const crumbs = dir ? dir.split("/") : [];
  const newFolder = () => {
    let name = "新建文件夹";
    for (let i = 2; folders.includes(dir ? `${dir}/${name}` : name); i++) name = `新建文件夹 ${i}`;
    apply([{ type: "create_folder", args: { parent: dir, name } }], "新建文件夹").then((ok) => ok && setRenaming(dir ? `${dir}/${name}` : name));
  };
  const create = useRef(newFolder);
  create.current = newFolder;
  useEffect(() => {
    const on = () => create.current();
    window.addEventListener(NEW_FOLDER, on);
    return () => window.removeEventListener(NEW_FOLDER, on);
  }, []);
  const dropOnCrumb = (e: React.DragEvent, target: string) => {
    const id = e.dataTransfer.getData("application/x-cut-media");
    if (!id) return;
    e.preventDefault();
    e.stopPropagation();
    apply([{ type: "move_media", args: { mediaIds: movedWith(id), folder: target } }], "移到文件夹");
  };
  const allowMedia = (e: React.DragEvent) => { if (e.dataTransfer.types.includes("application/x-cut-media")) e.preventDefault(); };
  return (
    <div
      className={`media-tab ${over ? "over" : ""}`}
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(false); }}
      onDrop={(e) => {
        if (!e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        setOver(false);
        takeDrop(e.dataTransfer);
      }}
    >
      <div className="srch">
        <Search />
        <input aria-label="搜索素材" placeholder="搜索" value={q} onChange={(e) => setQ(e.target.value)} />
        <select aria-label="素材类型" value={sub} onChange={(e) => setSub(e.target.value as typeof sub)}>
          {(["all", "video", "image", "audio"] as const).map((k) => <option key={k} value={k}>{{ all: "全部", video: "视频", image: "图片", audio: "音频" }[k]}{k !== "all" && count(k) > 0 ? ` ${count(k)}` : ""}</option>)}
        </select>
      </div>
      {dir && !find && (
        <div className="mcrumbs">
          <button onClick={() => setDir("")} onDragOver={allowMedia} onDrop={(e) => dropOnCrumb(e, "")}>全部素材</button>
          {crumbs.map((c, i) => {
            const path = crumbs.slice(0, i + 1).join("/");
            return (
              <span key={path}>
                <ChevronRight />
                <button className={path === dir ? "on" : ""} onClick={() => setDir(path)} onDragOver={allowMedia} onDrop={(e) => dropOnCrumb(e, path)}>{c}</button>
              </span>
            );
          })}
        </div>
      )}
      {p.media.length === 0 && folders.length === 0 ? (
        <div className="media-empty">
          <ImportIcon />
          <b>把文件或文件夹拖到这里</b>
          <div className="btn-row"><button className="btn" onClick={async () => importPaths(await native.pickFiles("media"), dir)}>导入文件</button><button className="btn" onClick={async () => importPaths(await native.pickFolders(), dir)}>导入文件夹</button></div>
          <span title={FORMATS}>视频、图片、音频都可以</span>
        </div>
      ) : (
        <div className="gd" role="listbox" aria-label="素材" aria-multiselectable onClick={() => selectMedia([])}>
          {children.map((f) => (
            <FolderCard key={f} path={f} count={itemsIn(f)} renaming={renaming === f} onOpen={() => setDir(f)} onRename={() => setRenaming(f)} onRenamed={() => setRenaming("")} />
          ))}
          {list.map((m) => <MediaCard key={m.id} m={m} on={picked.includes(m.id)} flash={flash.includes(m.id)} onPick={(e) => pick(m.id, e)}
            onMenu={(e) => {
              e.preventDefault();
              const ids = picked.includes(m.id) ? picked : [m.id];
              if (ids !== picked) { from.current = m.id; selectMedia(ids); }
              setMenu({ x: e.clientX, y: e.clientY, ids });
            }} />)}
          {!children.length && !list.length && <div className="mfolder-empty">{find ? `没有名字里带「${q}」的素材` : sub !== "all" ? "这里没有这一类素材" : "这个文件夹是空的，把素材拖到上面的路径上就能移进来"}</div>}
        </div>
      )}
      {menu && <MediaMenu {...menu} onClose={() => setMenu(null)} />}
      {over && <div className="media-drop"><ImportIcon /> 松开导入{dir ? `到「${dir.split("/").pop()}」` : ""}</div>}
    </div>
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
          <div key={t.name} className="preset" onClick={() => { apply([{ type: "add_text", args: { text: t.name === "默认" ? "默认文本" : t.name, startUs: playheadUs(), style: { align: "center", ...t.style } } }], "添加文本"); }}>
            <div className="sw" style={{ color: t.style.color, WebkitTextStroke: t.style.stroke ? `3px ${t.style.stroke}` : undefined, paintOrder: "stroke fill", background: (t.style as any).background || "rgba(255,255,255,.04)", textShadow: t.name === "霓虹" ? "0 0 10px #ff5fa2" : undefined }}>字</div>
            {t.name}
          </div>
        ))}
      </div>
      <div className="subhead">字幕</div>
      <button className="btn" style={{ width: "100%", justifyContent: "center" }} data-cut-entry="left.text.asr" onClick={() => useCut.getState().setLeftTab("ai")}><Captions /> 识别字幕 / 文稿匹配</button>
    </>
  );
}

function StickerTab() {
  const apply = useCut((s) => s.apply);
  return (
    <>
    <div className="lib-hint">点一下加到播放头处</div>
    <div className="preset-grid">
      {STICKERS.map((s) => (
        <div key={s} className="preset" style={{ fontSize: 30 }} onClick={() => apply([{ type: "add_text", args: { text: s, sticker: true, startUs: useCut.getState().playheadUs, durationUs: 2 * US, y: 0.2, style: { size: 0.12, color: "#FFFFFF", animation: "bounce" } } }], "贴纸")}>
          {s}
        </div>
      ))}
    </div>
    </>
  );
}

/** 特效：加到特效轨（作用于下面所有画面）；选中片段时也可只给这一段加 */
function EffectTab({ target, setClip }: { target?: Clip; setClip: (patch: Record<string, unknown>, label: string) => void }) {
  const apply = useCut((s) => s.apply);
  const add = (id: string) => apply([{ type: "add_effect", args: { effect: id, startUs: useCut.getState().playheadUs, durationUs: 2 * US } }], "特效");
  const canClip = target && target.kind !== "effect" && target.kind !== "audio";
  return (
    <>
      <div className="lib-hint">点一下加到播放头处，作用于整个画面</div>
      <div className="preset-grid">
        {EFFECTS.map((it) => (
          <div key={it.id} className="preset" onClick={() => add(it.id)}>
            <div className={`sw fxsw fx-${it.id}`} />
            {it.name}
            {canClip && <button className="mini" title="只加给选中的片段" onClick={(e) => { e.stopPropagation(); setClip({ effects: Array.from(new Set([...(target!.effects || []), it.id])) }, "片段特效"); }}>仅此段</button>}
          </div>
        ))}
      </div>
    </>
  );
}

function ApplyGrid({ items, onApply, preview }: { items: { id: string; name: string }[]; onApply: (id: string) => void; preview?: (id: string) => React.CSSProperties }) {
  const target = useTargetClip();
  return (
    <>
      {!target && <div className="lib-hint">先在时间线上选中一个片段，再点下面的效果</div>}
      <div className="preset-grid">
        {items.map((it) => (
          <div key={it.id} className="preset" style={{ opacity: target ? 1 : 0.5 }} onClick={() => { if (target) onApply(it.id); }}>
            <div className={`sw sw-sample smp-${it.id}`} style={{ ...(preview?.(it.id) || {}) }} />
            {it.name}
          </div>
        ))}
      </div>
    </>
  );
}

/** 每个 AI 功能做什么（本机 = 免费、在这台电脑上跑；云端 = 按次扣积分，模型由后台配置） */
/** AI 工具按「声音 / 剪辑 / 画面」分三组（后台目录的 voice / agent+caption+edit / visual） */
const AI_GROUPS = [
  { name: "声音", note: "配音、降噪、响度", ids: ["voice"] },
  { name: "剪辑", note: "字幕、文案、切点", ids: ["agent", "caption", "edit"] },
  { name: "画面", note: "运镜、调色、封面", ids: ["visual"] },
];

const CAP_NOTES: Record<string, string> = {
  copywrite: "按主题写一段口播 / 带货文案，可直接上屏或拿去配音",
  title: "按草稿内容起几个标题备选",
  tts: "把文字念成配音放进音频轨，并生成同步字幕",
  asr: "把片段里说的话写成字幕。有剧本时文字按剧本写，时间按声音",
  translate: "把字幕轨翻译成另一种语言，生成新字幕轨",
  cover: "按描述生成封面图，放进素材库",
  vision: "给素材里的镜头写画面描述，粗剪和对话找镜头时用",
  beat: "检测配乐节拍：打上节拍标记，并把主轨切点收到最近的节拍上",
  zoom: "给主轨画面交替加缓慢推近 / 拉远，已有动画的会跳过",
  grade: "给主轨画面套滤镜，强度 80%，之后可在检查器里细调",
  denoise: "给有声音的片段打开降噪和人声增强",
  loudness: "量出每段的平均音量，调到同一水平",
  autocut: "找出口播里的长停顿并剪掉",
  scenes: "按镜头切换把长视频切成多段",
};

function AITab() {
  const owner = useCut(s => s.cloud.loggedIn ? s.cloud.user?.id : undefined);
  const project = useCut(s => s.project);
  const catalog = useCut((s) => s.catalog);
  const runAI = useCut((s) => s.runAI);
  const selection = useCut((s) => s.selection);
  const tasks = useCut((s) => s.tasks);
  const [picked, setPicked] = useState<Record<string, string>>({});
  const [drafts, setDrafts] = useState<Record<string, AIInput>>({ translate: { lang: "英语" } });
  const running = useMemo(() => Object.values(tasks).filter((t) => !t.cloud && (t.status === "running" || t.status === "queued")), [tasks]);
  const [redo, setRedo] = useState(false);
  const speechState = useSpeech((s) => s.status?.state);
  if (!catalog) return <div className="placeholder"><Bot /> 加载中</div>;
  if (!catalog.capabilities.some(c=>c.services.length)) return <div className="placeholder">
    <b>暂无可用的本机处理工具</b><span>仍可使用时间线手动剪辑</span>
    <button className="btn" onClick={()=>useCut.getState().openSettings("mcp")}>MCP 连接设置</button>
  </div>;
  const useDraft = (cap: string, input: AIInput) => {
    setDrafts((d) => ({ ...d, [cap]: { ...d[cap], ...input } }));
    document.getElementById(`cap-${cap}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  };
  return (
    <>
      {/* 余额只在顶栏积分胶囊显示一处（UI-02）；这里只列生成记录 */}
      <TaskList onUse={useDraft} />
      {AI_GROUPS.map((g) => {
        // Published cards carry the immutable plan and quote. Do not offer
        // the legacy one-click cloud route alongside them.
        const caps = catalog.capabilities.filter(c => g.ids.includes(c.group) && c.id !== "agent" && c.group !== "roughcut")
          .map(c => catalog.release ? { ...c, services: c.services.filter(s => s.local || s.skill) } : c)
          .filter(c => c.services.length);
        if (!caps.length) return null;
        return (
          <section key={g.name} className="ai-group" aria-label={g.name}>
            <div className="ai-group__head">{g.name}<small>{g.note}</small></div>
            <div className="ai-grid">
            {caps.map((c) => {
              const sel = c.services.find(s => s.id === picked[c.id])?.id || c.services.find((s) => s.default)?.id || c.services[0]?.id;
              const svc = c.services.find((s) => s.id === sel);
              if (svc?.cloud) {
                return (
                  <div key={c.id} id={`cap-${c.id}`} data-cut-entry={"left.ai." + c.id} data-feature-id={svc?.featureId} className="cap ai-tile ai-tile--wide">
                    <div className="ai-tile__top"><span className="ai-tile__ic"><CapIcon name={c.icon} /></span><b>{c.name}</b><span className="ai-price">{priceText(svc)}</span></div>
                    {CAP_NOTES[c.id] && <div className="cap-note">{CAP_NOTES[c.id]}</div>}
                    <CloudCapCard cap={c} svc={svc} services={c.services} pick={(id) => setPicked({ ...picked, [c.id]: id })}
                      draft={drafts[c.id] || {}} setDraft={(v) => setDrafts((d) => ({ ...d, [c.id]: v }))} />
                  </div>
                );
              }
              const task = running.find((t) => t.capability === c.id);
              const busy = !!task;
              const free = !!svc?.local && !(svc.price > 0);
              const options = c.services.filter((s) => s.available || s.cloud);
              return (
                <div key={c.id} id={`cap-${c.id}`} data-cut-entry={"left.ai." + c.id} data-feature-id={svc?.featureId} className={`cap ai-tile ${svc?.available ? "" : "is-off"}`}>
                  <div className="ai-tile__top"><span className="ai-tile__ic"><CapIcon name={c.icon} /></span><b>{c.name}</b></div>
                  <div className="cap-note">{CAP_NOTES[c.id] || svc?.name}{svc?.local && selection.length ? "（只处理选中的片段）" : ""}</div>
                  {options.length > 1 && (
                    <select className="ai-select" aria-label={c.name + "方式"} value={sel} onChange={(e) => setPicked({ ...picked, [c.id]: e.target.value })}>
                      {options.map((s) => <option key={s.id} value={s.id}>{s.name}{s.cloud ? " · " + priceText(s) : s.price > 0 ? ` · ${s.price}/${s.unit}` : ""}</option>)}
                    </select>
                  )}
                  {c.id === "grade" && svc?.local && (
                    <select className="ai-select" aria-label="调色风格" value={drafts.grade?.look || "clear"}
                      onChange={(e) => setDrafts((d) => ({ ...d, grade: { ...(d.grade || {}), look: e.target.value } }))}>
                      {LOOKS.map(({ id, name }) => <option key={id} value={id}>{name}</option>)}
                    </select>
                  )}
                  {svc?.id === "asr.local" && <div className="cap-note">本机识别，免费，声音不离开这台电脑。</div>}
                  {svc?.id === "asr.local" && !svc.available && speechState !== "ready" && <SpeechInstall />}
                  {svc?.id === "asr.local" && svc.available && !busy && <label className="speech-redo"><input type="checkbox" checked={redo} onChange={(e) => setRedo(e.target.checked)} /> 重新识别（换了识别方式时用）</label>}
                  {busy ? (
                    <>{c.id === "asr" && <Button size="sm" onClick={() => useCut.getState().pauseAI(task!.id)}>停止</Button>}<Progress size="sm" value={task!.progress > 0 ? task!.progress * 100 : undefined} label={task!.stage || (c.id === "asr" ? "正在听声音" : "处理中")} /></>
                  ) : (svc?.id === "asr.local" && !svc.available) ? null : (
                    <div className="ai-tile__foot">
                      {svc?.available ? <span className="ai-price">{free ? "本机免费" : svc.skill ? "MCP 指令" : svc.price > 0 ? `${svc.price}/${svc.unit}` : "本机"}</span>
                        : <span className="ai-tile__why" title={svc?.reason}>{svc?.reason || "当前不可用"}</span>}
                      <Button
                        size="sm"
                        icon={svc?.skill ? <Copy /> : <Play />}
                        disabled={!svc?.available}
                        title={svc?.skill ? "复制指令，粘贴到已连接 MCP 的编程工具" : svc?.available ? "" : svc?.reason}
                        onClick={() => {
                          if (svc?.skill) { copyPrompt(svc.prompt || svc.name); return; }
                          runAI(c.id, sel!, { clipIds: selection, ...(c.id === "grade" ? { look: drafts.grade?.look || "clear" } : {}), ...(sel === "asr.local" && redo ? { redo: true } : {}) });
                          setRedo(false);
                        }}
                      >
                        {svc?.skill ? "复制指令" : "运行"}
                      </Button>
                    </div>
                  )}
                </div>
              );
            })}
            </div>
          </section>
        );
      })}
      {catalog.release ? (
        <details className="ai-cloud" open={!catalog.release.plans.length}>
          <summary>云端方案 · {catalog.release.plans.length} 个 · 按次计费</summary>
          <PublishedPlans owner={owner} api={api} catalog={catalog} project={project}
            refresh={() => useCut.getState().refreshCatalog(true)} />
        </details>
      ) : (
        <PublishedPlans owner={owner} api={api} catalog={catalog} project={project}
          refresh={() => useCut.getState().refreshCatalog(true)} />
      )}
    </>
  );
}

/** 滤镜、特效的示例图：用正在看的片段画面，没有时用中性底图 */
export function useSample(): React.CSSProperties {
  const target = useTargetClip();
  const project = useCut((s) => s.project);
  const pic = (id?: string) => project?.media.find((m) => m.id === id && m.kind !== "audio");
  const m = pic(target?.mediaId) || project?.media.find((x) => x.kind !== "audio");
  if (!project || !m) return {};
  const at = target?.mediaId === m.id ? target.inUs : 0;
  return { "--sample": `url("${thumbUrl(project.id, m.id, at, 120)}")` } as React.CSSProperties;
}

export function Library() {
  const leftTab = useCut((s) => s.leftTab);
  const apply = useCut((s) => s.apply);
  const target = useTargetClip();
  const sample = useSample();
  const setClip = (patch: Record<string, unknown>, label: string) => target && apply([{ type: "set_clip", args: { clipId: target.id, patch } } as Op], label);
  return (
    <section className="lib" data-crew-library aria-label="素材与效果" style={sample}>
      <LibTabs />
      {FX_NAMES[leftTab] && <FxTabs />}
      <ImportStatus />
      <div className="panel-body lib-body" data-tab={leftTab}>
        {leftTab === "media" && <MediaTab />}
        {leftTab === "music" && <MusicTab />}
        {leftTab === "text" && <TextTab />}
        {leftTab === "sticker" && <StickerTab />}
        {leftTab === "effect" && <EffectTab target={target} setClip={setClip} />}
        {leftTab === "transition" && (
          <ApplyGrid items={TRANSITIONS} onApply={(id) => setClip({ transitionIn: { kind: id, durationUs: useCut.getState().settings.transitionDurUs || US / 2 } }, "转场")} />
        )}
        {leftTab === "filter" && (
          <ApplyGrid
            items={LOOKS}
            preview={(id) => ({ filter: LOOKS.find((l) => l.id === id)?.css })}
            onApply={(id) => setClip({ grade: { ...DEFAULT_GRADE, ...(target?.grade || {}), look: id, intensity: 1 } }, "滤镜")}
          />
        )}
        {leftTab === "adjust" && (target ? <AdjustFields clip={target} /> : <div className="placeholder"><ImageIcon /> 先选中片段</div>)}
        {leftTab === "ai" && <AITab />}
      </div>
    </section>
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
