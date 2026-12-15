import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { percent, type Controls } from "./SoundAutomation";

type Source = { name: string; libraryId?: string; mediaId?: string; key: string };
type Annotation = { tags: string[]; description: string; syncUs: number };
type Result = Annotation & {
  previousTags: string[]; previousSyncUs: number; previousDescription: string;
  confidence: number; model: string; cached: boolean;
};
type Review = {
  source: Source; result: Result; tags: string; description: string; sync: string;
  selected: boolean; saved?: boolean; written?: Annotation;
};
type Listener = { available: boolean; model: string; error?: string };
const base = "/api/cut/sfx/";
const errorText = (err: unknown) => err instanceof Error ? err.message : String(err);

export function SoundAutomationTags({ p, run, status, current, listen, active, disabled }:
  Controls & { active: boolean; disabled: boolean }) {
  const [engine, setEngine] = useState<Listener>();
  const [library, setLibrary] = useState(true);
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [items, setItems] = useState<Source[]>([]);
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const [checked, setChecked] = useState<string[]>([]);
  const [reviews, setReviews] = useState<Review[]>([]);
  const [errors, setErrors] = useState<string[]>([]);
  const [processing, setProcessing] = useState(false);
  const stop = useRef(false);
  const output = useRef<HTMLDivElement>(null);
  const sources = library ? items : p.media.filter(m => m.kind === "audio")
    .map(m => ({ mediaId: m.id, name: m.name, key: "m:" + m.id }));
  const pending = sources.filter(s => !reviews.some(r => r.source.key === s.key));
  const selected = pending.filter(s => checked.includes(s.key));
  const approved = reviews.filter(r => !r.saved && r.selected);
  const saved = reviews.filter(r => r.saved);
  function address({ libraryId, mediaId }: Source) {
    return { projectId: p.id, libraryId, mediaId };
  }
  useEffect(() => {
    if (!active) return;
    let live = true;
    api.sound<Listener>(base + "listener").then(r => { if (live) setEngine(r); })
      .catch(e => { if (live) setEngine({ available: false, model: "", error: errorText(e) }); });
    return () => { live = false; };
  }, [active]);
  async function find(next: number) {
    const text = next === 1 ? query.trim() : search;
    const result = await api.music(text, "音效", next);
    if (result.meta?.error) throw Error(result.meta.error);
    const rows = (result.items || []).filter(m => m.kind === "音效")
      .map(m => ({ name: m.name, libraryId: m.id, key: "l:" + m.id }));
    setItems(next === 1 ? rows : [...items, ...rows]);
    setPage(next);
    setSearch(text);
    setTotal(rows.length ? result.total : 0);
    if (next === 1) setChecked([]);
    if (!rows.length) status("没有更多音效");
  }
  function edit(row: Review, update: Partial<Review>) {
    setReviews(old => old.map(item => item === row ? { ...row, ...update } : item));
  }
  function batch<T extends { name: string }>(title: string, list: T[], action: (item: T) => Promise<void>) {
    run(title, async () => {
      stop.current = false;
      setErrors([]);
      setProcessing(true);
      let done = 0, failed = 0;
      try {
        for (const item of list) {
          if (stop.current) break;
          current();
          status((done + failed + 1) + "/" + list.length + " · " + item.name);
          try { await action(item); done++; }
          catch (err) {
            failed++;
            setErrors(old => [...old, item.name + " · " + errorText(err)]);
          }
        }
        status((stop.current ? "已停止 · " : "") + title + "成功 " + done + " 条，失败 " + failed + " 条");
        output.current?.scrollIntoView({ block: "nearest" });
      } finally { setProcessing(false); }
    });
  }
  function analyze(list: Source[]) {
    batch("听音", list, async source => {
      const result = await api.sound<Result>(base + "listen", address(source));
      if (!result.model || !Number.isSafeInteger(result.syncUs)) throw Error("未取得有效听音结果");
      setReviews(old => [...old, { source, result, tags: (result.tags || []).join("，"),
        description: result.description || "", sync: String(result.syncUs / 1e6), selected: false }]);
    });
  }
  function save(list: Review[], undo = false) {
    batch(undo ? "撤销" : "保存", list.map(row => ({ row, name: row.source.name })), async ({ row }) => {
      const { source, result } = row;
      const annotation: Annotation = undo ? {
        tags: result.previousTags || [], description: result.previousDescription || "", syncUs: result.previousSyncUs || 0
      } : {
        tags: [...new Set(row.tags.split(/[,，、\n]/).map(v => v.trim()).filter(Boolean))],
        description: row.description.trim(), syncUs: Math.round(Number(row.sync) * 1e6)
      };
      if (!undo && (!annotation.tags.length || !row.sync || !Number.isSafeInteger(annotation.syncUs) || annotation.syncUs < 0))
        throw Error("请填写标签及非负同步点");
      const response = await api.sound<{ ok: boolean }>(base + "listen/save", { ...address(source), ...annotation, expected: undo ? row.written : {tags:result.previousTags, description:result.previousDescription, syncUs:result.previousSyncUs} });
      if (!response.ok) throw Error("保存未确认");
      edit(row, { saved: !undo, selected: false, written: undo ? undefined : annotation });
    });
  }
  return <>
    {processing && <button className="sound-stop" onClick={() => { stop.current = true; status("当前条目完成后停止"); }}>停止队列</button>}
    <fieldset disabled={disabled}>
      {engine?.available ? <small>听音模型 · {engine.model} · 结果须审核，可能误识别</small> :
        <div>{engine ? engine.error || "听音模型不可用" : "正在检查听音模型…"}
          <button onClick={() => run("检测中", async () => setEngine(await api.sound<Listener>(base + "listener")))}>重新检测</button>
        </div>}
      <div className="sfx-studio-line">
        <button aria-pressed={library} onClick={() => setLibrary(true)}>音效库</button>
        <button aria-pressed={!library} onClick={() => setLibrary(false)}>工程音频</button>
      </div>
      {library && <form className="sfx-studio-line" onSubmit={e => { e.preventDefault(); run("搜索中", () => find(1)); }}>
        <input aria-label="检索音效库" placeholder="留空浏览全部" value={query} onChange={e => setQuery(e.target.value)}/>
        <button>检索音效</button>
      </form>}
      {library && page > 0 && <small>{search || "全部音效"} · 已加载 {items.length} / {total}</small>}
      {!library && !sources.length && <small>请先导入音频素材</small>}
      {!!sources.length && <>
        <div className="sound-sources">
          {sources.map(s => {
            const reviewed = reviews.some(r => r.source.key === s.key);
            return <div key={s.key} className="sfx-studio-line">
              <label><input type="checkbox" disabled={reviewed} checked={!reviewed && checked.includes(s.key)}
                onChange={e => setChecked(e.target.checked ? [...checked,s.key] : checked.filter(k => k !== s.key))}/>{s.name}</label>
              {listen(s)}
              <button disabled={reviewed || !engine?.available} onClick={() => analyze([s])}>{reviewed ? "见下方" : "听音"}</button>
            </div>;
          })}
          {library && items.length < total && <button onClick={() => run("搜索中", () => find(page + 1))}>加载更多</button>}
        </div>
        <div className="sfx-studio-line">
          <button disabled={!pending.length} onClick={() => setChecked(selected.length === pending.length ? [] : pending.map(s => s.key))}>
            {selected.length === pending.length ? "取消全选" : "全选已加载"}</button>
          <button className="sound-primary" disabled={!engine?.available || !selected.length} onClick={() => analyze(selected)}>批量听音（{selected.length}）</button>
        </div>
      </>}
      <div ref={output}>
        {errors.map((err,i) => <div key={i} role="alert" className="sound-risk">{err}</div>)}
        {!!reviews.length && <strong>审核标签 · 已保存 {saved.length} / {reviews.length}</strong>}
      </div>
      {!!reviews.length && <>
        <small>保存会覆盖旧标注。撤销恢复听音时的旧值，可能覆盖其他窗口的修改。离开音效页后本次撤销记录失效。</small>
        <div className="sfx-studio-line">
          <button disabled={!approved.length} onClick={() => save(approved)}>保存勾选（{approved.length}）</button>
          <button disabled={!saved.length} onClick={() => save(saved,true)}>撤销已保存（{saved.length}）</button>
        </div>
      </>}
      {reviews.map(row => <section key={row.source.key}>
        <div className="sfx-studio-line">
          <label>{row.saved ? "已保存 · " : <input type="checkbox" checked={row.selected} onChange={e => edit(row,{selected:e.target.checked})}/>}
            {row.source.libraryId ? "库" : "工程"} · {row.source.name}</label>{listen(row.source)}
        </div>
        <small>{row.result.model} · 置信度 {percent(row.result.confidence)}{row.result.cached && " · 缓存"}
          {" · 原标签 " + ((row.result.previousTags || []).join("、") || "无")}</small>
        <input aria-label="标签" placeholder="多个标签用逗号分隔" disabled={row.saved} value={row.tags} onChange={e => edit(row,{tags:e.target.value})}/>
        <textarea aria-label="声音描述" disabled={row.saved} value={row.description} onChange={e => edit(row,{description:e.target.value})}/>
        <label>同步点（秒）<input type="number" min="0" step="any" disabled={row.saved} value={row.sync} onChange={e => edit(row,{sync:e.target.value})}/></label>
        <div className="sfx-studio-line">
          <button onClick={() => save([row], row.saved)}>{row.saved ? "撤销保存" : "审核并保存"}</button>
          {!row.saved && <button onClick={() => setReviews(reviews.filter(r => r !== row))}>丢弃建议</button>}
        </div>
      </section>)}
    </fieldset>
  </>;
}
