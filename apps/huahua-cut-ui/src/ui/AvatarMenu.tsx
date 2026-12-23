import { CircleDollarSign, Info, Keyboard, Plug, RefreshCw, SlidersHorizontal, Sparkles, UserRound } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { ACCOUNT_HINT, fmtPts, useCut } from "@/lib/store";
import { Avatar } from "@hh/ui";

/** 标题栏右上角的头像：点开是账号、积分和设置入口（设置不再单独占一个按钮） */
export function AvatarMenu() {
  const cloud = useCut((s) => s.cloud);
  const openSettings = useCut((s) => s.openSettings);
  const loadCloud = useCut((s) => s.loadCloud);
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false); };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("mousedown", close);
    window.addEventListener("keydown", esc);
    return () => { window.removeEventListener("mousedown", close); window.removeEventListener("keydown", esc); };
  }, [open]);
  const tbName = cloud.toolboxUser?.displayName || cloud.toolboxUser?.username;
  const name = cloud.loggedIn ? cloud.user?.displayName || cloud.user?.username || "花花用户" : tbName || "未同步账号";
  const initial = cloud.loggedIn || tbName ? name.slice(0, 1).toUpperCase() : "";
  const go = (tab: string) => { setOpen(false); openSettings(tab); };
  return (
    <div data-cut-entry="top.account" className="avm" ref={ref}>
      <button className={`ic avm-btn ${open ? "on" : ""}`} aria-expanded={open} aria-label="账号" title={cloud.loggedIn ? `${name} · 账号与设置` : "账号与设置"} onClick={() => setOpen(!open)}>
        <UserRound />
      </button>
      {open && (
        <div className="avm-pop">
          <div className="avm-head">
            {initial ? <Avatar name={name} size={38} tone="accent" /> : <span className="avm-face big"><UserRound /></span>}
            <div>
              <b>{name}</b>
              <span>{cloud.loggedIn ? (cloud.balance === undefined ? "花花工具箱账号 · 正在读取积分" : `花花工具箱账号 · 积分 ${fmtPts(cloud.balance)}`) : cloud.error || (tbName ? "已同步工具箱账号 · 本机模式" : ACCOUNT_HINT)}</span>
            </div>
            <button className="avm-ref" title="刷新账号" onClick={() => loadCloud()}><RefreshCw /></button>
          </div>
          <div className="avm-list">
            <button onClick={() => go("credits")}><CircleDollarSign /> 积分与账号</button>
            <button onClick={() => go("agent")}><Sparkles /> Agent 与执行</button>
            <button onClick={() => go("mcp")}><Plug /> MCP 连接</button>
            <button onClick={() => go("edit")}><Keyboard /> 快捷键与剪辑偏好</button>
            <button onClick={() => go("general")}><SlidersHorizontal /> 设置</button>
            <button onClick={() => go("about")}><Info /> 关于花花剪辑</button>
          </div>
        </div>
      )}
    </div>
  );
}
