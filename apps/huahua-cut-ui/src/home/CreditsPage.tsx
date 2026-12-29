import { useCut } from "@/lib/store";

export function CreditsPage() {
  const cloud = useCut(s => s.cloud);
  const user = cloud.toolboxUser || cloud.user;
  return <div className="cr-out">
    <b>{user?.displayName || user?.username || "花花工具箱统一账号"}</b>
    <p>请在花花工具箱中登录或切换账号。登录后可用对话改片。本机 MCP 剪辑无需单独登录。</p>
    <button className="btn" onClick={()=>useCut.getState().openSettings("mcp")}>查看 MCP 连接</button>
  </div>;
}
