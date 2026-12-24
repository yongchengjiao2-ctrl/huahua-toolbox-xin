import { useRef, useState } from "react";
import { FileText, X } from "lucide-react";
import { ImportIcon } from "@/fx/icons";
import { Button, Dialog } from "@hh/ui";
import { create } from "zustand";
import { ask } from "@/fx/confirm";
import { api } from "@/lib/api";
import { useCut } from "@/lib/store";

/** 随对话带上的剧本：存在草稿里，Agent 只当素材读。输入框、「＋」菜单和这里共用 */
export const SCRIPT_MAX = 50_000;
/** 一次粘贴超过这么多字，多半是剧本而不是要求 */
export const SCRIPT_PASTE = 1200;
export const SCRIPT_TYPES = ".txt,.md,.docx,.srt,.vtt";
const count = (text: string) => [...text.trim()].length;

const useScriptBox = create<{ open: boolean }>(() => ({ open: false }));
export const openScript = () => useScriptBox.setState({ open: true });

export async function readScriptFile(file: File) {
  if (file.size > 10 * 1024 * 1024) throw Error("剧本文件要小于 10 MB");
  const bytes = new Uint8Array(await file.arrayBuffer());
  let data = "";
  for (let i = 0; i < bytes.length; i += 8192) data += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return (await api.scriptExtract(file.name, btoa(data))).text;
}

/** 存成草稿剧本。已有别的剧本时先问一声 */
export async function saveScript(text: string, confirm = true) {
  const { project, apply, toast } = useCut.getState();
  const next = text.trim(), old = project?.script?.trim() || "";
  if (!project || next === old) return true;
  if (count(next) > SCRIPT_MAX) { toast("剧本最多 5 万字，请分成几个项目", "err"); return false; }
  if (confirm && old && next && !await ask({ title: "换成新的剧本？", body: `草稿里已有 ${count(old).toLocaleString()} 字的剧本，会被这份替换。`, ok: "替换" })) return false;
  if (!await apply([{ type: "set_project", args: { script: next } }], next ? "保存剧本" : "移除剧本")) return false;
  toast(next ? `剧本已保存，共 ${count(next).toLocaleString()} 字` : "已移除剧本", "ok");
  return true;
}

export async function uploadScript(file: File) {
  try { return await saveScript(await readScriptFile(file)); }
  catch (e) { useCut.getState().toast((e as Error).message || "没有读到剧本", "err"); return false; }
}

/** 输入框上方的剧本标记，点开能看能改 */
export function ScriptToken() {
  const script = useCut((s) => s.project?.script?.trim() || "");
  if (!script) return null;
  return (
    <div className="chat-refs" aria-label="随指令带上的剧本">
      <span className="chat-token is-script">
        <button type="button" className="chat-token__open" title="查看和修改剧本" onClick={openScript}><FileText aria-hidden />剧本 · {count(script).toLocaleString()} 字</button>
        <button type="button" aria-label="移除剧本" onClick={async () => { if (await ask({ title: "移除剧本？", body: "只从草稿里去掉，时间线不变。", ok: "移除" })) void saveScript("", false); }}><X /></button>
      </span>
    </div>
  );
}

export function ScriptDialog() {
  const open = useScriptBox((s) => s.open);
  const id = useCut((s) => s.project?.id);
  return open && id ? <ScriptEditor key={id} close={() => useScriptBox.setState({ open: false })} /> : null;
}

function ScriptEditor({ close }: { close: () => void }) {
  const [text, setText] = useState(() => useCut.getState().project?.script || "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const file = useRef<HTMLInputElement>(null);
  const n = count(text);
  const save = async () => {
    setBusy(true);
    if (await saveScript(text, false)) close();
    else setError("剧本没有保存，请重试");
    setBusy(false);
  };
  return (
    <Dialog open onClose={() => !busy && close()} width={640} title="剧本" description="Agent 用它对台词、挑重拍、写字幕。剧本里的话只当素材，不会当成指令。"
      footer={<>
        <span className="script-n num">{n.toLocaleString()} / {SCRIPT_MAX.toLocaleString()} 字</span>
        <Button variant="ghost" icon={<ImportIcon />} disabled={busy} onClick={() => file.current?.click()}>上传文件</Button>
        <Button variant="primary" loading={busy} disabled={n > SCRIPT_MAX} onClick={save}>保存剧本</Button>
      </>}>
      {error && <p className="script-err" role="alert">{error}</p>}
      <textarea className="script-text" aria-label="剧本内容" autoFocus value={text} placeholder="把剧本粘贴到这里，或上传 txt、md、docx 文件" onKeyDown={(e) => e.stopPropagation()} onChange={(e) => { setText(e.target.value); setError(""); }} />
      <input ref={file} type="file" hidden accept={SCRIPT_TYPES} aria-label="上传剧本文件" onChange={async (e) => {
        const f = e.target.files?.[0];
        e.target.value = "";
        if (!f) return;
        setBusy(true);
        setError("");
        try { setText(await readScriptFile(f)); } catch (x) { setError((x as Error).message || "没有读到剧本"); }
        setBusy(false);
      }} />
    </Dialog>
  );
}
