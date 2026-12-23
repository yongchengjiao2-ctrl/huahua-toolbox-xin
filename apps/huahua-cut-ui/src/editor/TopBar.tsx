import { CircleDollarSign, Folder, Plus, SlidersHorizontal, X } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { IconButton, Logo } from "@hh/ui";
import { WinButtons } from "@/fx/fx";
import { useAccountBalance } from "@/lib/balance";
import { native } from "@/lib/native";
import { accountHint, fmtPts, useCut } from "@/lib/store";
import { AvatarMenu } from "@/ui/AvatarMenu";
import { ExportQueue } from "./ExportQueue";

/** 「充值」只发事件，由 App 里的 RechargeDrawer 接住并 preventDefault()。没人接时跳回花花工具箱。 */
export const RECHARGE_EVENT = "cut:recharge";
/** source：从哪里打开；needMicros：本次需要的积分（微积分），Drawer 用来算缺口 */
export type RechargeDetail = { source: string; needMicros?: number };
export function requestRecharge(source: string, needMicros?: number) {
  const ev = new CustomEvent<RechargeDetail>(RECHARGE_EVENT, { detail: { source, needMicros }, cancelable: true });
  if (window.dispatchEvent(ev)) {
    const a = document.createElement("a");
    a.href = "huahua-toolbox://";
    a.click();
  }
}

const LIVE_MS = 10 * 60 * 1000;
export const liveClients = (clients: Record<string, number>, now = Date.now()) =>
  Object.entries(clients).filter(([, t]) => now - t < LIVE_MS).sort((a, b) => b[1] - a[1]);

/** 积分：点开是「积分与账号」。没登录、离线时写明，不显示数字 */
export function PointsPill() {
  const cloud = useCut((s) => s.cloud);
  const account = useAccountBalance();
  const open = () => useCut.getState().openSettings("credits");
  const ready = account.status === "ready" && account.balance != null;
  const [text, title] = !cloud.loggedIn
    ? ["未登录", accountHint(cloud)]
    : account.status === "offline"
      ? ["积分离线", cloud.error || "连不上花花工具箱，点开可以重试"]
      : ready
        ? [fmtPts(account.balance!), `可用 ${fmtPts(account.balance!)} 积分 · 点开看明细和充值`]
        : ["读取中", "正在读取余额"];
  return (
    <button type="button" className="pill tb-points" title={title} aria-label={ready ? `积分 ${text}` : text} onClick={open}>
      <CircleDollarSign />
      <span className={ready ? "num cut-points-num" : "cut-points-num"}>{text}</span>
    </button>
  );
}

/** MCP：绿点表示近 10 分钟有工具调用过 */
export function McpButton() {
  const clients = useCut((s) => s.clients);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 15000);
    return () => window.clearInterval(t);
  }, []);
  const live = liveClients(clients, Math.max(now, ...Object.values(clients)));
  return (
    <button
      type="button"
      className={live.length ? "pill tb-mcp is-live" : "pill tb-mcp"}
      title={live.length ? `近 10 分钟连接过：${live.map(([n]) => n).join("、")}` : "连接 Claude Code、Codex 等本机工具（MCP）"}
      onClick={() => useCut.getState().openSettings("mcp")}
    >
      <i className={live.length ? "gdot" : "gdot is-off"} aria-hidden />MCP
    </button>
  );
}

/** 打开着的草稿：点一下切换，双击改名，× 关闭。切换和关闭前都会等修改写完 */
function DraftTabs() {
  const tabs = useCut((s) => s.openTabs);
  const project = useCut((s) => s.project);
  const view = useCut((s) => s.view);
  const saving = useCut((s) => s.busy);
  const running = useCut((s) => s.running);
  const [edit, setEdit] = useState<string | null>(null);
  const { openProject, closeTab, apply, toast } = useCut.getState();
  const list = useRef<HTMLDivElement>(null);
  const active = view === "editor" ? project?.id : undefined;
  useEffect(() => {
    list.current?.querySelector(".tab.on")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [active, tabs.length]);
  if (!tabs.length) return null;
  return (
    <div className="tabs" role="tablist" aria-label="打开的草稿" ref={list}>
      {tabs.map((t) => {
        const on = t.id === active;
        const name = on ? project!.name : t.name;
        return (
          <div key={t.id} className={on ? "tab on" : "tab"} data-draft-tab={t.id}
            title={on && project ? `${name} · ${project.ratio === "original" ? "原始比例" : project.ratio} · ${project.width}×${project.height} · ${project.fps}fps · ${saving ? "正在保存" : "已自动保存"}（双击改名）` : name}
            onAuxClick={(e) => { if (e.button === 1) void closeTab(t.id); }}>
            {on && edit !== null ? (
              <input className="namebox" aria-label="草稿名称" autoFocus value={edit} onFocus={(e) => e.target.select()} onChange={(e) => setEdit(e.target.value)}
                onBlur={() => { const v = edit.trim(); setEdit(null); if (v && v !== name) void apply([{ type: "set_project", args: { name: v } }], "重命名"); }}
                onKeyDown={(e) => { e.stopPropagation(); if (e.key === "Enter") e.currentTarget.blur(); if (e.key === "Escape") setEdit(null); }} />
            ) : (
              <button type="button" role="tab" aria-selected={on} className="tab__name" onDoubleClick={() => on && setEdit(name)}
                onClick={() => { if (!on) openProject(t.id).catch((e) => toast(e.message || "草稿打不开", "err")); }}>
                {running[t.id] && <i className="tab__run" title="正在执行" />}
                <span>{name || "未命名"}</span>
              </button>
            )}
            <button type="button" className="tab__x" aria-label={`关闭 ${name}`} onClick={() => void closeTab(t.id)}><X /></button>
          </div>
        );
      })}
    </div>
  );
}

/** 顶栏：首页和剪辑台共用一条 */
export function AppBar({ children }: { children?: ReactNode }) {
  const view = useCut((s) => s.view);
  const { goHome, setWizard, openSettings } = useCut.getState();
  const drag = {
    onMouseDown: (e: React.MouseEvent) => { if (e.button === 0 && e.detail === 1) native.windowAction("drag"); },
    onDoubleClick: () => native.windowAction("max"),
  };
  return (
    <header className="topbar">
      <button type="button" className="topbar__brand" onClick={goHome} title="回到项目列表" aria-label="花花剪辑，回到项目列表">
        <Logo size={30} />
        <b>花花剪辑</b>
      </button>
      <IconButton className="ic" label="项目列表" icon={<Folder />} active={false} onClick={goHome} aria-current={view === "home" ? "page" : undefined} />
      <span className="vl" />
      <DraftTabs />
      <IconButton className="ic" label="新建项目" icon={<Plus />} onClick={() => setWizard("create")} />
      <div className="drag" {...drag} />
      <PointsPill />
      <McpButton />
      <ExportQueue />
      <IconButton className="ic" label="设置" icon={<SlidersHorizontal />} onClick={() => openSettings("general")} />
      <AvatarMenu />
      {children}
      <WinButtons />
    </header>
  );
}
