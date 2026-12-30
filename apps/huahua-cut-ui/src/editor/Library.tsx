import { ContextMenu, MenuKeys } from "./ContextMenu";
import { Key, keyAction } from "./Shortcuts";
import { PaneGrip } from "./Panes";
import { ImportStatus } from "./ImportStatus";
import { useImports } from "@/lib/imports";
import { deleteFolder, deletePicked, movePicked, pickedMedia } from "./mediaActions";
import { PublishedPlans } from "./PublishedPlans";
import {
  AudioLines, Bot, Captions, ChevronRight, Copy, Folder, FolderPlus, FolderSymlink, Pencil, Trash2, Play, Plus, Search, X,
} from "lucide-react";
import { memo, useEffect, useMemo, useRef, useState } from "react";
import { CapIcon, ImportFolderIcon, ImportIcon } from "@/fx/icons";
import { api, thumbUrl } from "@/lib/api";
import { mediaDir } from "@/lib/mediaDir";
import { native, takeDrop } from "@/lib/native";
import { findClip, useCut, type LeftTab } from "@/lib/store";
import type { AIInput, Clip, Grade, Media, Op } from "@/lib/types";
import { SpeechInstall } from "./SpeechSetup";
import { useSpeech } from "@/lib/speech";
import { CloudCapCard, priceText, TaskList } from "./AIGen";
import { Button, Popover, Progress } from "@hh/ui";
import { shortDur, US } from "@/lib/util";
import { AdjustFields } from "./Inspector";
import { addMediaHere, chosen, joinTargets, landed, mainAt, pictureTargets, place, say, stripAt } from "./land";
import { AddButton, LibCard } from "./LibCard";
import { endTrial, tryEffect, tryGrade, tryStrip, tryText, tryTransition } from "./trial";
import { MusicTab } from "./MusicTab";
import { FX_DRAG, type FxCard } from "./fx/lane";
import { clipFx } from "@/lib/fx";
import { PresetTab } from "./presets";
import { OrderBar } from "./media/OrderBar";
import { useMadeTimes, useOrder } from "./media/order";
import { clickSource, notClick, openSource } from "./media/source";
import { madeOf, sortFolders, sortMedia } from "@/lib/mediaOrder";
import { ADJUSTS, DEFAULT_GRADE, EFFECTS, LOOKS, STICKERS, TEXT_PRESETS, TRANSITIONS } from "./looks";

/** 左侧五个分页。贴纸、特效、转场、滤镜、调节收在「效果」里 */
const GROUPS: { id: string; name: string; tabs: LeftTab[] }[] = [
  { id: "media", name: "素材", tabs: ["media"] },
  { id: "music", name: "音频", tabs: ["music"] },
  { id: "text", name: "文字", tabs: ["text"] },
  { id: "fx", name: "效果", tabs: ["sticker", "effect", "transition", "filter", "adjust"] },
  { id: "preset", name: "预设", tabs: ["preset"] },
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
            title={g.id === "preset" ? "我的预设" : undefined} data-cut-entry={g.id === "preset" ? undefined : g.tabs.length === 1 ? "left.tab." + g.tabs[0] : undefined}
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

const NONE: string[] = [];
/** 当前操作对象：选中的片段，否则主轨播放头下的片段 */
function useTargetClip() {
  const project = useCut((s) => s.project);
  const selection = useCut((s) => (chosen(s).length ? s.selection : NONE));
  // 播放头只取到「在哪个片段上」这一级，避免每帧重渲染
  const playheadUs = useCut((s) => {
    if (!s.project || chosen(s).length) return 0;
    return mainAt(s.project, s.playheadUs)?.startUs ?? -1;
  });
  if (!project) return undefined;
  if (selection.length) { const c = findClip(project, selection[0])?.clip; return c?.kind === "transition" ? c.host : c; }
  return mainAt(project, playheadUs);
}

interface Picked { ids: string[]; folders: string[] }
/** 对选中的一个做什么，就对选中的全部一起做；没选中的只动它自己 */
const withMedia = (id: string): Picked => { const s = useCut.getState(); return s.mediaSel.includes(id) ? { ids: s.mediaSel, folders: s.folderSel } : { ids: [id], folders: [] }; };
const withFolder = (path: string): Picked => { const s = useCut.getState(); return s.folderSel.includes(path) ? { ids: s.mediaSel, folders: s.folderSel } : { ids: [], folders: [path] }; };
const MEDIA_DRAG = "application/x-cut-media", FOLDER_DRAG = "application/x-cut-folder";
const carries = (dt: DataTransfer) => dt.types.includes(MEDIA_DRAG) || dt.types.includes(FOLDER_DRAG);
const dropped = (dt: DataTransfer): Picked | undefined => {
  const id = dt.getData(MEDIA_DRAG), path = dt.getData(FOLDER_DRAG);
  return id ? withMedia(id) : path ? withFolder(path) : undefined;
};
const countText = (n: Picked) => [n.folders.length && `${n.folders.length} 个文件夹`, n.ids.length && `${n.ids.length} 个素材`].filter(Boolean).join("、");
/** 一起拖几个时，跟着鼠标的是「5 个素材」，不是单独一张卡片 */
function dragBadge(e: React.DragEvent, n: Picked) {
  if (n.ids.length + n.folders.length < 2) return;
  const el = document.createElement("div");
  el.className = "drag-badge";
  el.textContent = countText(n);
  document.body.appendChild(el);
  e.dataTransfer.setDragImage(el, -10, -6);
  setTimeout(() => el.remove());
}
const addPicked = (n: Picked) => addMediaHere(pickedMedia(useCut.getState().project!, n.ids, n.folders));
/** 双击、右键「放进时间线」：接在片尾 */
const addClips = (ids: string[]) => place(ids.map((mediaId) => ({ type: "add_clip", args: { mediaId } })), "添加素材");
const appendPicked = (n: Picked) => {
  const list = pickedMedia(useCut.getState().project!, n.ids, n.folders);
  if (list.length) void addClips(list.map((m) => m.id));
  else say("选中的文件夹里没有素材");
};

const day = (ms: number) => { const d = new Date(ms), n = (v: number) => String(v).padStart(2, "0"); return `${d.getFullYear()}-${n(d.getMonth() + 1)}-${n(d.getDate())} ${n(d.getHours())}:${n(d.getMinutes())}`; };

interface CardActs { pick(id: string, e: React.MouseEvent | React.KeyboardEvent): void; menu(e: React.MouseEvent, id: string): void }
/** acts 一直是同一个对象：换排序、换视图时只挪位置，几百张卡片不用重画 */
const MediaCard = memo(function MediaCard({ m, on, flash, acts }: { m: Media; on: boolean; flash: boolean; acts: { current: CardActs } }) {
  const onPick = (e: React.MouseEvent | React.KeyboardEvent) => acts.current.pick(m.id, e), onMenu = (e: React.MouseEvent) => acts.current.menu(e, m.id);
  const pid = useCut((s) => s.project!.id);
  const [hover, setHover] = useState(false);
  const [unavailable,setUnavailable] = useState("");
  const mediaVersion = m.id + ":" + (m.edition || 0);
  const read = useOrder((s) => s.times[m.id]), made = madeOf(m, read ? { [m.id]: read } : {}), list = useOrder((s) => s.view === "list");
  const when = [made && (made.byMod ? `修改时间 ${day(made.at)}（取不到创建时间，按它排）` : `创建时间 ${day(made.at)}`), m.addedAt && `导入时间 ${day(m.addedAt)}`].filter(Boolean).join("\n");
  return (
    <div
      className={`as${on ? " on" : ""}${flash ? " flash" : ""}`}
      data-media-id={m.id}
      role="option"
      aria-selected={on}
      aria-label={m.name}
      tabIndex={0}
      title={`${m.name}\n点一下播放，双击接在片尾，点「＋」放到播放头处${when ? `\n${when}` : ""}`}
      draggable
      onDragStart={(e) => {
        notClick();
        e.dataTransfer.setData(MEDIA_DRAG, m.id);
        dragBadge(e, withMedia(m.id));
        e.dataTransfer.effectAllowed = "copy";
      }}
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onClick={(e) => { e.stopPropagation(); onPick(e); }}
      onKeyDown={(e) => { if (e.key === "Enter" && e.target === e.currentTarget) onPick(e); }}
      onContextMenu={onMenu}
      onDoubleClick={() => { notClick(); void addClips([m.id]); }}
    >
      <div className="as__pic">
        {m.kind === "audio"
          ? <AudioLines className="as__wave" />
          : unavailable === mediaVersion ? <button type="button" className="retry-thumb" title="重新读取素材缩略图" onClick={ev=>{ev.stopPropagation();setUnavailable("");}}>重试缩略图</button>
            : <img key={mediaVersion} src={thumbUrl(pid, m.id, hover && m.kind === "video" ? Math.min(m.durationUs / 2, 3 * US) : 0, 200)} onError={()=>setUnavailable(mediaVersion)} alt="" loading="lazy" draggable={false} />}
        {m.kind !== "image" && <em>{shortDur(m.durationUs)}</em>}
        <AddButton className="as__add" label={`把 ${m.name} 放进时间线`} title="放到播放头处" onAdd={() => addMediaHere([m])} />
        <button type="button" className="as__del" aria-label={`删除 ${m.name}`} title="从草稿删除（不动原文件）"
          onClick={(e) => { e.stopPropagation(); const n = withMedia(m.id); void deletePicked(n.ids, n.folders); }} onDoubleClick={(e) => e.stopPropagation()}><Trash2 /></button>
      </div>
      <p>{m.name.replace(/\.(mp4|mov|m4v|mkv|webm|avi|ts|jpe?g|png|webp|bmp|gif)$/i, "")}</p>
      {list && <span className="as__meta">{[m.kind === "image" ? "图片" : shortDur(m.durationUs), made && day(made.at).slice(5, 10)].filter(Boolean).join(" · ")}</span>}
    </div>
  );
});

/** 素材右键菜单：放进时间线、移到文件夹、删除。选了几个就对几个一起做 */
function MediaMenu({ x, y, ids, folders: dirs, moving, onClose }: Picked & { x: number; y: number; moving?: boolean; onClose: () => void }) {
  const folders = useCut((s) => s.project!.folders) || [];
  const media = useCut((s) => s.project!.media);
  const [move, setMove] = useState(!!moving);
  const total = ids.length + dirs.length, n = total > 1 ? ` ${total} 个` : "";
  const at = new Set([...media.filter((m) => ids.includes(m.id)).map((m) => m.folder || ""), ...dirs.map((f) => f.split("/").slice(0, -1).join("/"))]);
  const to = (folder: string) => movePicked(ids, dirs, folder);
  const here = (f: string) => (at.size === 1 && at.has(f)) || dirs.some((d) => f === d || f.startsWith(d + "/")); // 已经在那里，或者是它自己里面
  if (move) return (
    <ContextMenu key="move" x={x} y={y} label="移到文件夹" onClose={onClose}>
      <button role="menuitem" disabled={here("")} onClick={() => to("")}><Folder /> 最外层</button>
      {folders.map((f) => <button key={f} role="menuitem" title={f} disabled={here(f)} onClick={() => to(f)}><Folder /> <span className="menu-cut">{f.split("/").join(" / ")}</span></button>)}
    </ContextMenu>
  );
  return (
    <ContextMenu key="main" x={x} y={y} label="素材操作" onClose={onClose}>
      <button role="menuitem" title="接在片尾" onClick={() => appendPicked({ ids, folders: dirs })}><Plus /> 放进时间线{n}</button>
      {/* 换成文件夹列表，不走「选完就关」 */}
      <button role="menuitem" disabled={!folders.length} title={folders.length ? undefined : "还没有文件夹，先在「导入」里新建"} onClick={(e) => { e.stopPropagation(); setMove(true); }}><FolderSymlink /> 移到文件夹<ChevronRight className="menu-more" /></button>
      <hr />
      <button role="menuitem" className="danger" onClick={() => void deletePicked(ids, dirs)}><Trash2 /> 删除{n}<Key id="media.delete" /></button>
    </ContextMenu>
  );
}

const FORMATS = "视频：mp4 mov m4v mkv webm avi ts mts m2ts flv wmv 3gp mpg\n图片：jpg png webp bmp\n音频：mp3 wav m4a aac flac ogg opus wma";

/** 文件夹卡片：点一下进入；把素材拖到上面就移进去；悬停出现重命名 / 删除 */
function FolderCard({ path, count, on, renaming, onOpen, onPick, onMenu, onRename, onRenamed }: { path: string; count: number; on: boolean; renaming: boolean; onOpen: () => void; onPick: () => void; onMenu: (e: React.MouseEvent) => void; onRename: () => void; onRenamed: () => void }) {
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
      onDragStart={e=>{e.dataTransfer.setData(FOLDER_DRAG,path); e.dataTransfer.effectAllowed="copy"; dragBadge(e, withFolder(path));}}
      className={`mfolder${over ? " over" : ""}${on ? " on" : ""}`}
      data-folder={path}
      role="option"
      aria-selected={on}
      aria-label={`文件夹 ${name}`}
      onClick={(e) => { e.stopPropagation(); if (renaming) return; if (e.ctrlKey || e.metaKey || e.shiftKey) onPick(); else onOpen(); }}
      onContextMenu={onMenu}
      onDragOver={(e) => { if (carries(e.dataTransfer)) { e.preventDefault(); setOver(true); } }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        setOver(false);
        const n = dropped(e.dataTransfer);
        if (!n) return;
        e.preventDefault();
        e.stopPropagation();
        movePicked(n.ids, n.folders, path);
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
  const dirs = useCut((s) => s.folderSel);
  const selectMedia = useCut((s) => s.selectMedia);
  const from = useRef(""); // Shift 连选的起点
  const [menu, setMenu] = useState<(Picked & { x: number; y: number; moving?: boolean }) | null>(null);
  // 换了文件夹、搜索或离开素材页，看不见的素材不能还选着
  useEffect(() => () => { mediaDir.current = ""; }, []);
  useEffect(() => () => selectMedia([]), [dir, q, sub, selectMedia]);
  const find = q.trim().toLowerCase();
  // 搜索时跨文件夹找
  const here = p.media.filter((m) => (find ? m.name.toLowerCase().includes(find) : (m.folder || "") === dir));
  const count = (k: string) => here.filter((m) => m.kind === k).length;
  const { view, sort, times } = useOrder();
  useMadeTimes();
  const list = useMemo(() => sortMedia(here.filter((m) => sub === "all" || m.kind === sub), sort, times), [p.media, find, dir, sub, sort, times]); // eslint-disable-line react-hooks/exhaustive-deps
  const children = find ? [] : sortFolders(folders.filter((f) => f.startsWith(dir ? dir + "/" : "") && !f.slice(dir ? dir.length + 1 : 0).includes("/") && f !== dir), sort);
  const itemsIn = (f: string) => p.media.filter((m) => m.folder === f || m.folder?.startsWith(f + "/")).length; // 含所有子文件夹
  const pick = (id: string, e: React.MouseEvent | React.KeyboardEvent) => {
    const ids = list.map((m) => m.id), a = ids.indexOf(from.current), b = ids.indexOf(id);
    if (e.shiftKey && a >= 0) return selectMedia(ids.slice(Math.min(a, b), Math.max(a, b) + 1));
    from.current = id;
    if (e.ctrlKey || e.metaKey) selectMedia(picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id], dirs);
    else {
      selectMedia([id]);
      if (e.type === "keydown") openSource(id); // 回车
      else if ((e as React.MouseEvent).detail <= 1) clickSource(id);
    }
  };
  const pickFolder = (f: string) => selectMedia(picked, dirs.includes(f) ? dirs.filter((x) => x !== f) : [...dirs, f]);

  // ---------- 框选：从空白处按下拖动 ----------
  const root = useRef<HTMLDivElement>(null), frame = useRef<HTMLDivElement>(null);
  const [boxing, setBoxing] = useState(false);
  const everything = useRef<Picked>({ ids: [], folders: [] });
  everything.current = { ids: list.map((m) => m.id), folders: children };
  useEffect(() => {
    const tab = root.current!, body = tab.closest<HTMLElement>(".lib-body")!;
    let stop: (() => void) | undefined;
    const down = (e: PointerEvent) => {
      const el = e.target as HTMLElement;
      if (e.button !== 0 || el.closest(".as, .mfolder, .srch-row, .mcrumbs, .media-empty, .msel, button, input, select")) return;
      const rect = body.getBoundingClientRect();
      if (e.clientX >= rect.left + body.clientLeft + body.clientWidth) return; // 滚动条
      e.preventDefault(); // 不选中文字
      (document.activeElement as HTMLElement | null)?.blur?.();
      stop?.();
      const st = useCut.getState, add = e.ctrlKey || e.metaKey || e.shiftKey;
      const before = { ids: st().mediaSel, folders: st().folderSel }, base = add ? before : { ids: [], folders: [] };
      // 起点记在内容上，滚动以后框跟着变长
      const at = (x: number, y: number) => { const r = tab.getBoundingClientRect(); return { x: x - r.left, y: y - r.top }; };
      const p0 = at(e.clientX, e.clientY);
      let x = e.clientX, y = e.clientY, raf = 0, moving = false;
      const draw = () => {
        const r = body.getBoundingClientRect(), p = at(Math.min(r.left + body.clientWidth - 2, Math.max(r.left + 1, x)), Math.min(r.bottom - 2, Math.max(r.top + 1, y)));
        const l = Math.min(p0.x, p.x), t = Math.min(p0.y, p.y), w = Math.abs(p.x - p0.x), h = Math.abs(p.y - p0.y);
        Object.assign(frame.current!.style, { display: "block", left: `${l}px`, top: `${t}px`, width: `${w}px`, height: `${h}px` });
        const o = tab.getBoundingClientRect();
        const hit = (sel: string, key: "mediaId" | "folder") => [...tab.querySelectorAll<HTMLElement>(sel)].filter((c) => {
          const b = c.getBoundingClientRect();
          return b.right - o.left >= l && b.left - o.left <= l + w && b.bottom - o.top >= t && b.top - o.top <= t + h;
        }).map((c) => c.dataset[key]!);
        const ids = [...new Set([...base.ids, ...hit(".as", "mediaId")])], folders = [...new Set([...base.folders, ...hit(".mfolder", "folder")])];
        const s = st();
        if (ids.join() !== s.mediaSel.join() || folders.join("|") !== s.folderSel.join("|")) s.selectMedia(ids, folders);
      };
      const tick = () => {
        raf = requestAnimationFrame(tick);
        const r = body.getBoundingClientRect(), over = y < r.top + 24 ? y - r.top - 24 : y > r.bottom - 24 ? y - r.bottom + 24 : 0, old = body.scrollTop;
        if (over) body.scrollTop += Math.sign(over) * Math.min(16, Math.ceil(Math.abs(over) / 3));
        if (body.scrollTop !== old) draw();
      };
      const move = (ev: PointerEvent) => {
        x = ev.clientX; y = ev.clientY;
        if (!moving) {
          if (Math.abs(x - e.clientX) + Math.abs(y - e.clientY) < 4) return;
          moving = true;
          setBoxing(true);
          tick();
        }
        draw();
      };
      const end = () => {
        cancelAnimationFrame(raf);
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
        window.removeEventListener("pointercancel", cancel);
        window.removeEventListener("blur", cancel);
        window.removeEventListener("keydown", esc, true);
        if (frame.current) frame.current.style.display = "none";
        setBoxing(false);
        stop = undefined;
      };
      const up = () => { if (!moving && !add) st().selectMedia([]); from.current = st().mediaSel[0] || ""; end(); };
      const cancel = () => { if (moving) st().selectMedia(before.ids, before.folders); end(); };
      const esc = (ev: KeyboardEvent) => {
        if (ev.key !== "Escape" || !moving) return;
        ev.preventDefault();
        ev.stopImmediatePropagation();
        cancel();
      };
      stop = end;
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
      window.addEventListener("pointercancel", cancel);
      window.addEventListener("blur", cancel);
      window.addEventListener("keydown", esc, true);
    };
    body.addEventListener("pointerdown", down);
    // 鼠标或焦点在素材栏时，全选的是当前文件夹；其他时候照旧全选时间线
    const all = (e: KeyboardEvent) => {
      const lib = tab.closest(".lib")!;
      if (!(lib.matches(":hover") || lib.contains(document.activeElement)) || document.querySelector(".modal-mask, .hh-layer") || keyAction(e, "media") !== "media.all") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      useCut.getState().selectMedia(everything.current.ids, everything.current.folders);
    };
    window.addEventListener("keydown", all);
    return () => { stop?.(); body.removeEventListener("pointerdown", down); window.removeEventListener("keydown", all); };
  }, []);
  // 移走、撤销、改名以后，看不见的不再算选中
  useEffect(() => {
    const now = useCut.getState(), { ids, folders: shown } = everything.current;
    const a = now.mediaSel.filter((x) => ids.includes(x)), b = now.folderSel.filter((x) => shown.includes(x));
    if (a.length !== now.mediaSel.length || b.length !== now.folderSel.length) now.selectMedia(a, b);
  }, [p.media, p.folders]);
  const total = picked.length + dirs.length;
  const menuFor = (e: React.MouseEvent, n: Picked) => {
    e.preventDefault();
    if (n.ids !== picked || n.folders !== dirs) { from.current = n.ids[0] || ""; selectMedia(n.ids, n.folders); }
    setMenu({ x: e.clientX, y: e.clientY, ...n });
  };
  const acts = useRef<CardActs>(null!);
  acts.current = { pick, menu: (e, id) => menuFor(e, withMedia(id)) };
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
    const n = dropped(e.dataTransfer);
    if (!n) return;
    e.preventDefault();
    e.stopPropagation();
    movePicked(n.ids, n.folders, target);
  };
  const allowMedia = (e: React.DragEvent) => { if (carries(e.dataTransfer)) e.preventDefault(); };
  return (
    <div
      ref={root}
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
      <div className="srch-row">
      <div className="srch">
        <Search />
        <input aria-label="搜索素材" placeholder="搜索" value={q} onChange={(e) => setQ(e.target.value)} />
        <select aria-label="素材类型" value={sub} onChange={(e) => setSub(e.target.value as typeof sub)}>
          {(["all", "video", "image", "audio"] as const).map((k) => <option key={k} value={k}>{{ all: "全部", video: "视频", image: "图片", audio: "音频" }[k]}{k !== "all" && count(k) > 0 ? ` ${count(k)}` : ""}</option>)}
        </select>
      </div>
      <OrderBar />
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
        <div className="gd" data-view={view} role="listbox" aria-label="素材" aria-multiselectable>
          {children.map((f) => (
            <FolderCard key={f} path={f} count={itemsIn(f)} on={dirs.includes(f)} renaming={renaming === f} onOpen={() => setDir(f)} onPick={() => pickFolder(f)} onMenu={(e) => menuFor(e, withFolder(f))} onRename={() => setRenaming(f)} onRenamed={() => setRenaming("")} />
          ))}
          {list.map((m) => <MediaCard key={m.id} m={m} on={picked.includes(m.id)} flash={flash.includes(m.id)} acts={acts} />)}
          {!children.length && !list.length && <div className="mfolder-empty">{find ? `没有名字里带「${q}」的素材` : sub !== "all" ? "这里没有这一类素材" : "这个文件夹是空的，把素材拖到上面的路径上就能移进来"}</div>}
        </div>
      )}
      <div ref={frame} className="media-box" aria-hidden />
      {(total > 1 || dirs.length > 0) && (
        <div className={`msel${boxing ? " boxing" : ""}`} role="status">
          <span title={`已选 ${countText({ ids: picked, folders: dirs })}`}>已选 {total} 个</span>
          <button type="button" className="ic" title="放到播放头处" aria-label="把选中的放进时间线" onClick={() => void addPicked({ ids: picked, folders: dirs })}><Plus /></button>
          <button type="button" className="ic" title="移到文件夹" aria-label="把选中的移到文件夹" disabled={!folders.length} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setMenu({ x: r.left, y: r.top - 4, ids: picked, folders: dirs, moving: true }); }}><FolderSymlink /></button>
          <button type="button" className="ic" title="从草稿删除（不动原文件）" aria-label="删除选中的" onClick={() => void deletePicked()}><Trash2 /></button>
          <button type="button" className="ic" title="取消选择" aria-label="取消选择素材" onClick={() => selectMedia([])}><X /></button>
        </div>
      )}
      {menu && <MediaMenu key={`${menu.x},${menu.y},${total}`} {...menu} onClose={() => setMenu(null)} />}
      {over && <div className="media-drop"><ImportIcon /> 松开导入{dir ? `到「${dir.split("/").pop()}」` : ""}</div>}
    </div>
  );
}

const now = () => useCut.getState().playheadUs;

function TextTab() {
  return (
    <>
      <div className="subhead">花字</div>
      <div className="preset-grid" role="listbox" aria-label="花字">
        {TEXT_PRESETS.map((t) => {
          const text = t.name === "默认" ? "默认文本" : t.name, style = { align: "center", ...t.style };
          return (
            <LibCard key={t.name} id={`text:${t.name}`} name={t.name} onPreview={() => tryText(`text:${t.name}`, text, style)}
              onAdd={() => place([{ type: "add_text", args: { text, startUs: now(), style } }], "添加文本")}>
              <div className="sw" style={{ color: t.style.color, WebkitTextStroke: t.style.stroke ? `3px ${t.style.stroke}` : undefined, paintOrder: "stroke fill", background: (t.style as any).background || "rgba(255,255,255,.04)", textShadow: t.name === "霓虹" ? "0 0 10px #ff5fa2" : undefined }}>字</div>
            </LibCard>
          );
        })}
      </div>
      <div className="subhead">字幕</div>
      <button className="btn" style={{ width: "100%", justifyContent: "center" }} data-cut-entry="left.text.asr" onClick={() => useCut.getState().setLeftTab("ai")}><Captions /> 识别字幕 / 文稿匹配</button>
    </>
  );
}

function StickerTab() {
  const style = { size: 0.12, color: "#FFFFFF", animation: "bounce" };
  return (
    <>
      <div className="lib-hint">点一下预览，点「＋」加到播放头处</div>
      <div className="preset-grid" role="listbox" aria-label="贴纸">
        {STICKERS.map((s) => (
          <LibCard key={s} id={`sticker:${s}`} name={`贴纸 ${s}`} showName={false} onPreview={() => tryText(`sticker:${s}`, s, style, 0.2, true)}
            onAdd={() => place([{ type: "add_text", args: { text: s, sticker: true, startUs: now(), durationUs: 2 * US, y: 0.2, style } }], "贴纸")}>
            <div className="sw stk">{s}</div>
          </LibCard>
        ))}
      </div>
    </>
  );
}

/** 卡片可以直接拖到时间线：放在片段上只作用于那一段，放在空白处是独立的一条 */
const dragCard = (card: FxCard) => ({
  draggable: true,
  onDragStart: (e: React.DragEvent) => { endTrial(); e.dataTransfer.setData(FX_DRAG, JSON.stringify(card)); e.dataTransfer.effectAllowed = "copy"; },
});
const addStrip = (args: Record<string, unknown>, label: string) => place([{ type: "add_effect", args: { ...stripAt(useCut.getState().project!), ...args } }], label);
const canCarry = (c?: Clip) => !!c && ["video", "image", "freeze", "solid", "compound"].includes(c.kind);
/** 卡片左上角的小按钮：另一种加法 */
const Mini = ({ title, run, children }: { title: string; run: () => unknown; children: string }) => <button type="button" className="mini" title={title} onClick={(e) => { e.stopPropagation(); void run(); }}>{children}</button>;

/** 特效：加到特效轨（作用于下面所有画面）；选中片段时也可只给这一段加 */
function EffectTab({ target }: { target?: Clip }) {
  const own = canCarry(target) ? target! : undefined, on = new Set(own ? clipFx(own).map((f) => f.effects![0]) : []);
  return (
    <>
      <div className="lib-hint">点一下预览，点「＋」加到播放头处，作用于整个画面；拖到片段上，只作用于那一段</div>
      <div className="preset-grid" role="listbox" aria-label="特效">
        {EFFECTS.map((it) => (
          <LibCard key={it.id} id={`effect:${it.id}`} name={it.name} applied={on.has(it.id)} onPreview={() => tryEffect(`effect:${it.id}`, it.id)} drag={dragCard({ effect: it.id, name: it.name })}
            onAdd={() => addStrip({ effect: it.id }, "特效")}
            extra={own && <Mini title="只加给选中的片段" run={() => place([{ type: "add_effect", args: { effect: it.id, clipId: own.id } }], "片段特效")}>仅此段</Mini>}>
            <div className={`sw fxsw fx-${it.id}`} />
          </LibCard>
        ))}
      </div>
    </>
  );
}

/** 改在片段上的（滤镜、调节、转场）：找到该加给哪几段，加不上就说原因；加上后那几段闪一下并选中 */
async function applyTo(find: typeof pictureTargets, patch: (c: Clip) => Record<string, unknown>, label: string): Promise<boolean> {
  const s = useCut.getState();
  endTrial();
  const { clips, problem } = find(s.project!, chosen(), useCut.getState().playheadUs);
  if (problem) { say(problem); return false; }
  const ids = clips.map((c) => c.id);
  const ok = await s.apply(clips.map((c) => ({ type: "set_clip", args: { clipId: c.id, patch: patch(c) } })), label);
  if (ok) landed(ids, ids.map((id) => `tr:${id}`)); // 转场在时间线上另有一行，也一起闪
  return ok;
}

function TransitionTab({ target }: { target?: Clip }) {
  const kindNow = useCut((s) => (s.project ? joinTargets(s.project, chosen(s), s.playheadUs).clips[0]?.transitionIn?.kind : undefined)) ?? target?.transitionIn?.kind;
  const make = (kind: string) => ({ kind, durationUs: useCut.getState().settings.transitionDurUs || US / 2 });
  return (
    <>
      <div className="lib-hint">加在两段画面之间：选中后一段，或把播放头放到接缝附近；也可以拖到片段上</div>
      <div className="preset-grid" role="listbox" aria-label="转场">
        {TRANSITIONS.map((it) => (
          <LibCard key={it.id} id={`transition:${it.id}`} name={it.name} applied={kindNow === it.id} addTitle="加到两段之间" onPreview={() => tryTransition(`transition:${it.id}`, make(it.id))} drag={dragCard({ transition: it.id, name: it.name })}
            onAdd={() => applyTo(joinTargets, () => ({ transitionIn: make(it.id) }), "转场")}>
            <div className={`sw sw-sample smp-${it.id}`} />
          </LibCard>
        ))}
      </div>
    </>
  );
}

const addGrade = (patch: Partial<Grade>, label: string) => applyTo(pictureTargets, (c) => ({ grade: c.grade ? patch : { ...DEFAULT_GRADE, ...patch } }), label);
/** 选中的是滤镜条、调节条时，改它自己 */
const stripOf = (c: Clip | undefined, kind: "filter" | "adjust") => (c?.kind === "effect" && c.effects?.[0] === kind ? c : undefined);
const editStrip = (c: Clip, patch: Record<string, unknown>, label: string) => useCut.getState().apply([{ type: "set_clip", args: { clipId: c.id, patch } }], label);

/** 滤镜：「＋」加给片段；「独立一条」放在轨道上，可以单独设起止 */
function FilterTab({ target }: { target?: Clip }) {
  const strip = stripOf(target, "filter");
  return (
    <>
      <div className="lib-hint">{strip ? "点「＋」换掉选中的滤镜条" : target ? "「＋」加给片段；「独立一条」放在播放头处，可以单独设起止" : "先选中一个片段，或把播放头放到画面上"}</div>
      <div className="preset-grid" role="listbox" aria-label="滤镜">
        {LOOKS.map((it) => (
          <LibCard key={it.id} id={`filter:${it.id}`} name={it.name} applied={target?.grade?.look === it.id && target.grade.intensity > 0} addTitle={strip ? "换成这个" : "加到当前片段"} drag={dragCard({ effect: "filter", look: it.id, name: it.name })}
            onPreview={() => (strip ? tryStrip(`filter:${it.id}`, strip, { look: it.id }) : tryGrade(`filter:${it.id}`, { look: it.id, intensity: 1, lookMix: true }))}
            onAdd={() => (strip ? editStrip(strip, { grade: { look: it.id }, name: it.name }, `滤镜·${it.name}`) : addGrade({ look: it.id, intensity: 1, lookMix: true }, "滤镜"))}
            extra={!strip && <Mini title="在播放头处放一条独立的滤镜，作用于它下面的所有画面" run={() => addStrip({ effect: "filter", look: it.id }, `滤镜条·${it.name}`)}>独立一条</Mini>}>
            <div className={`sw sw-sample smp-${it.id}`} style={{ filter: it.css }} />
          </LibCard>
        ))}
      </div>
    </>
  );
}

function AdjustTab({ target }: { target?: Clip }) {
  const strip = stripOf(target, "adjust"), able = strip || (canCarry(target) ? target : undefined);
  const has = (patch: Partial<Grade>) => !!able?.grade && Object.entries(patch).every(([k, v]) => Math.abs(((able.grade as unknown as Record<string, number>)[k] || 0) - (v as number)) < 1e-6);
  return (
    <>
      <button type="button" className="btn fx-new" title="在播放头处放一条调节，作用于它下面的所有画面，可以单独设起止" onClick={() => void addStrip({ effect: "adjust" }, "调节条")} {...dragCard({ effect: "adjust", name: "调节" })}><Plus /> 新建调节条</button>
      <div className="preset-grid" role="listbox" aria-label="常用调节">
        {ADJUSTS.map((it) => (
          <LibCard key={it.id} id={`adjust:${it.id}`} name={it.name} applied={has(it.patch)} addTitle={strip ? "用在选中的调节条" : "加到当前片段"} drag={dragCard({ effect: "adjust", grade: it.patch, name: it.name })}
            onPreview={() => (strip ? tryStrip(`adjust:${it.id}`, strip, it.patch) : tryGrade(`adjust:${it.id}`, it.patch))} onAdd={() => (strip ? editStrip(strip, { grade: it.patch }, `调节 · ${it.name}`) : addGrade(it.patch, `调节 · ${it.name}`))}>
            <div className="sw sw-sample" style={{ filter: it.css }} />
          </LibCard>
        ))}
      </div>
      <div className="subhead">细调</div>
      {able ? <AdjustFields clip={able} /> : <div className="lib-hint">先选中片段</div>}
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
  const inside = useCut((s) => s.inside.length > 0);
  if (inside) return <div className="placeholder"><Bot /><b>这些工具处理整条时间线</b><span>先从复合片段返回</span><button className="btn" onClick={() => useCut.getState().leave(0)}>返回主时间线</button></div>;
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
        {leftTab === "effect" && <EffectTab target={target} />}
        {leftTab === "transition" && <TransitionTab target={target} />}
        {leftTab === "filter" && <FilterTab target={target} />}
        {leftTab === "adjust" && <AdjustTab target={target} />}
        {leftTab === "preset" && <PresetTab />}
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
