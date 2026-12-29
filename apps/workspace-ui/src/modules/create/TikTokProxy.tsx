import { useEffect, useRef, useState } from "react";
import { Globe } from "lucide-react";
import { api, errMsg } from "@/core/api";
import s from "./VideoDownloader.module.css";

const endpoint = "/api/v1/creation/video/proxy";
const empty = { address: "", forceUS: false };
type Settings = typeof empty;
type Response = { settings: Settings; system?: string };

/** openAt 每变一次就展开并滚到这里，给失败提示里的「代理设置」用 */
export function TikTokProxy({ disabled, openAt }: { disabled: boolean; openAt: number }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const [saved, setSaved] = useState(empty);
  const [draft, setDraft] = useState(empty);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");

  useEffect(() => {
    api.get<Response>(endpoint).then(({ settings }) => {
      if (settings) {
        setSaved(settings);
        setDraft(settings);
      }
    }).catch((err) => setMessage(errMsg(err)));
  }, []);

  useEffect(() => {
    if (!openAt) return;
    setOpen(true);
    root.current?.scrollIntoView({ block: "center", behavior: "smooth" });
  }, [openAt]);

  const change = (value: Settings) => {
    setDraft(value);
    setMessage("");
  };
  const run = async (action: "import" | "test" | "save" | "clear") => {
    setBusy(true);
    setMessage("");
    try {
      if (action === "import") {
        const { system } = await api.get<Response>(endpoint);
        if (system) change({ ...draft, address: system });
        setMessage(system ? "已读取 Windows 代理，请测试后保存。" : "没有检测到 Windows 手动代理，请填写代理软件的本地监听地址和端口。");
      } else if (action === "test") {
        const result = await api.post<{country: string; status: number}>(endpoint + "?test=1", draft);
        setMessage(`出口地区 ${result.country} · TikTok 返回 HTTP ${result.status}${result.status >= 400 ? "，请检查节点或访问权限" : "，网络可达"}`);
      } else {
        const { settings } = await api.post<Response>(endpoint, action === "clear" ? empty : draft);
        if (!settings) throw new Error("请更新本地核心程序后重试");
        setSaved(settings);
        setDraft(settings);
        setMessage(settings.address ? "已保存，重新打开 TikTok 登录窗口即可生效，扫描和下载也会使用此代理。" : "已恢复默认网络。");
      }
    } catch (err) {
      setMessage(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className={s.proxy} ref={root}>
      <button className={s.mini} type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Globe size={13} /> TikTok 代理 · {saved.forceUS ? "强制美国" : saved.address ? "已启用" : "默认网络"} {open ? "收起" : "设置"}
      </button>
      {open && <fieldset disabled={busy || disabled}>
        <div>
          <input type="text" aria-label="TikTok 代理地址" placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"
            autoComplete="off" spellCheck={false} value={draft.address} onChange={e => change({ ...draft, address: e.target.value.trim() })} />
          <button className={s.mini} type="button" onClick={() => run("import")}>导入系统代理</button>
        </div>
        <label><input type="checkbox" checked={draft.forceUS} onChange={e => change({ ...draft, forceUS: e.target.checked })}/> 强制使用美国代理</label>
        <p>请填写这台电脑上的代理地址和端口，测试通过后保存。TikTok 登录、扫描和下载会共用此设置，其他平台不受影响。强制美国模式会在扫描及每集下载前检查出口地区。</p>
        <div>
          <button className={s.loginBtn} type="button" disabled={!draft.address} onClick={() => run("save")}>保存代理</button>
          <button className={s.mini} type="button" disabled={!draft.address} onClick={() => run("test")}>测试连接</button>
          <button className={s.mini} type="button" onClick={() => run("clear")}>恢复默认网络</button>
        </div>
        <span role="status">{busy ? "正在处理…" : message}</span>
      </fieldset>}
    </div>
  );
}
