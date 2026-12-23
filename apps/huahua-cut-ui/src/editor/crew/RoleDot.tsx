import { roleColor } from "./motion";

/**
 * 工种圆点，颜色与时间线上的光标一致。
 * 用法：<RoleDot role={step.role} /> {step.roleName} · {step.verb}
 * role 由引擎写在每个计划步骤上（等待确认时就有）；没有 role 的旧数据显示中性灰。
 */
export function RoleDot({ role, size = 8 }: { role?: string; size?: number }) {
  return <i aria-hidden data-role={role} style={{ display: "inline-block", flex: "none", width: size, height: size, borderRadius: "50%", background: roleColor(role) }} />;
}
