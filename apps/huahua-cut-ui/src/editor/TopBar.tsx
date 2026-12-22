import { Coins, LogIn, Plug, Plus, RefreshCw } from "lucide-react";
import { Button, Chip, Tooltip } from "@hh/ui";
import { useAccountBalance } from "@/lib/balance";
import { ACCOUNT_HINT, fmtPts, useCut } from "@/lib/store";

/** 顶栏「充值」只发事件；就地充值面板由 UI-03 监听并 preventDefault()。没人接时沿用原来的跳转。 */
export const RECHARGE_EVENT = "cut:recharge";
/** source：从哪里打开；needMicros：本次需要的积分（微积分），Drawer 用来算缺口 */
export type RechargeDetail = { source: string; needMicros?: number };
export function requestRecharge(source: string, needMicros?: number) {
  const ev = new CustomEvent<RechargeDetail>(RECHARGE_EVENT, { detail: { source, needMicros }, cancelable: true });
  if (window.dispatchEvent(ev)) {
    // 兜底：和原先各处「去充值」链接相同，打开花花工具箱
    const a = document.createElement("a");
    a.href = "huahua-toolbox://";
    a.click();
  }
}

const LIVE_MS = 10 * 60 * 1000;
export const liveClientNames = (clients: Record<string, number>) =>
  Object.entries(clients).filter(([, t]) => Date.now() - t < LIVE_MS).map(([n]) => n);

/** 本机状态：原 AI 面板顶部「本机空闲 / 对话处理中 / N 项执行中」 */
export function LocalStatus() {
  const pid = useCut((s) => s.project?.id);
  const busy = useCut((s) => s.chat?.projectId === pid && !!s.chat?.busy);
  const running = useCut((s) => Object.values(s.tasks).filter((t) => t.projectId === pid && (t.status === "queued" || t.status === "running")).length);
  const label = busy ? "对话处理中" : running ? `${running} 项执行中` : "本机空闲";
  return (
    <Chip tone={busy || running ? "info" : "success"} dot role="status" className="tb-status" title="本机剪辑引擎状态">
      {label}
    </Chip>
  );
}

/** 积分胶囊：数字 + 「充值」。未登录 / 离线时写明原因并给出下一步 */
export function PointsPill() {
  const cloud = useCut((s) => s.cloud);
  const account = useAccountBalance();
  const { setLoginOpen, loadCloud } = useCut.getState();
  if (!cloud.loggedIn) {
    return (
      <Tooltip content={ACCOUNT_HINT}>
        <Button size="sm" icon={<LogIn />} className="tb-pill-login" onClick={() => setLoginOpen(true)}>登录后显示积分</Button>
      </Tooltip>
    );
  }
  if (account.status === "offline") {
    return (
      <Button size="sm" icon={<RefreshCw />} className="tb-pill-login" title={cloud.error || "连不上花花工具箱"} onClick={() => loadCloud()}>积分离线 · 重试</Button>
    );
  }
  const ready = account.status === "ready" && account.balance != null;
  return (
    <div className="tb-pill" title={ready ? `余额 ${fmtPts(account.balance!)} 积分` : "正在读取余额"}>
      <Coins className="tb-pill__ic" />
      <span className="tb-pill__num cut-points-num">{ready ? fmtPts(account.balance!) : "读取中"}</span>
      <button type="button" className="tb-pill__add" onClick={() => requestRecharge("topbar")}><Plus /> 充值</button>
    </div>
  );
}

/** MCP：原 AI 面板「Codex · N 个 MCP 连接」和标题栏的连接 chip，合成一个按钮 */
export function McpButton() {
  const clients = useCut((s) => s.clients);
  const live = liveClientNames(clients);
  return (
    <Button
      size="md"
      icon={<Plug />}
      className={live.length ? "tb-mcp is-live" : "tb-mcp"}
      title={live.length ? `正在通过 MCP 连接：${live.join("、")}` : "连接 AI 编程工具（MCP）"}
      onClick={() => useCut.getState().openSettings("mcp")}
    >
      MCP{live.length > 0 && <span className="tb-mcp__n">{live.length}</span>}
    </Button>
  );
}
