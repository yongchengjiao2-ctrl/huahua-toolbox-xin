import { useEffect, useState } from "react";
import { ArrowLeft, FolderOpen, Link2, Unlink } from "lucide-react";
import { api, type SoundCollection, type SoundFolder } from "@/lib/api";
import { native } from "@/lib/native";
import { ask } from "@/fx/confirm";

type Props = { folder?: SoundFolder; back: () => void; onChange: (next: SoundFolder) => void };

export function ToolboxSounds({ folder, back, onChange }: Props) {
  const [choices, setChoices] = useState<SoundCollection[]>(folder?.collections ?? []);
  const [busy, setBusy] = useState("正在读取本机索引…");
  const [error, setError] = useState("");
  useEffect(() => {
    let alive = true;
    api.soundCollections().then(r => {
      if (alive) setChoices(r.collections || []);
    }, e => { if (alive) setError(e.message); }).finally(() => { if (alive) setBusy(""); });
    return () => { alive = false; };
  }, []);
  async function update(item: SoundCollection, path?: string) {
    if (busy) return;
    setError("");
    try {
      const target = path ?? await native.pickFolder(item.path || item.suggested || item.source, "选择索引对应的音频根目录");
      if (path === undefined && !target) return;
      if (target && !(await ask({
        title: "接入这份工具箱索引？",
        body: `将从以下目录核对 ${item.indexed.toLocaleString("zh-CN")} 条记录。\n${target}\n仅接入匹配的音频。原有目录、文件和工具箱索引都不会变动。`, ok: "核对并接入"
      }))) return;
      setBusy(target ? "正在核对目录和文件，较大的共享盘需要一些时间…" : "正在移除绑定…");
      const next = await api.setSoundCollection(item.source, target);
      onChange(next);
      setChoices(list => list.map(entry => next.collections?.find(x => x.source === entry.source)
        ?? { ...entry, path: undefined, count: 0, missing: 0 }));
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(""); }
  }
  return <div className="snd-body sfx-sub">
    <button type="button" className="sfx-back" disabled={!!busy} onClick={back}><ArrowLeft /> 本机库</button>
    <div className="sfx-collections">
      <b>工具箱音乐与音效</b>
      <p>沿用工具箱里的分类。共享盘换了地址时，选择新盘上同名的目录。对话改片只会使用你接入的素材。</p>
      {busy && <p role="status"><i className="snd-spin" /> {busy}</p>}
      {error && <p role="alert" className="snd-warn">{error}</p>}
      {!busy && !error && choices.length === 0 && <p>本机暂无工具箱索引，可返回本机库直接绑定目录。</p>}
      {choices.map(item => <section key={item.source}>
        <strong>{item.source.split(/[/\\]/).pop()}</strong>
        <span>{item.path ? `已接入 ${item.count} 条${item.missing ? " · 跳过 " + item.missing + " 条" : ""}` : `索引 ${item.indexed} 条`}</span>
        <p>{item.path || item.source}</p>
        {!item.path && item.suggested && <p>当前共享盘上的对应目录<br/>{item.suggested}</p>}
        <div>
          {!item.path && <button className="btn" disabled={!!busy} onClick={() => void update(item, item.suggested || item.source)}>
            <Link2 size={13} />{item.suggested ? "使用当前共享盘" : "接入原目录"}
          </button>}
          <button className="btn" disabled={!!busy} onClick={() => void update(item)}><FolderOpen size={13} />另选目录</button>
          {item.path && <button className="btn" disabled={!!busy} onClick={() => void update(item, "")}><Unlink size={13} />解绑</button>}
        </div>
      </section>)}
    </div>
  </div>;
}
