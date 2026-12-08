import { clsx } from "@/core/format";

/**
 * 品牌标识（v7.1 简约版）：雾蓝圆角方块 + 白色「花」字。
 * 原「花花」小猫形象暂时不在界面中展示（图片资源仍保留在 public/brand/，以后可随时恢复）。
 */
function Mark({ size, radius, className }: { size: number; radius: number; className?: string }) {
  return (
    <span
      className={clsx("hh-logo", className)}
      role="img"
      aria-label="花花工具箱"
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        flexShrink: 0,
        display: "inline-grid",
        placeItems: "center",
        background: "linear-gradient(145deg, #5a7fe0, #3f5fc4)",
        color: "#fff",
        fontSize: Math.round(size * 0.52),
        fontWeight: 700,
        lineHeight: 1,
        boxShadow: "inset 0 1px 0 rgba(255,255,255,0.25), 0 1px 2px rgba(17,24,39,0.12)",
        userSelect: "none",
      }}
    >
      花
    </span>
  );
}

/** 品牌标（侧栏 / 菜单栏 / 登录页） */
export function HuahuaLogo({ size = 32, className }: { size?: number; className?: string }) {
  return <Mark size={size} radius={Math.round(size * 0.26)} className={className} />;
}

/** App 大图标（关于 / 启动 / 引导） */
export function HuahuaAppIcon({ size = 64, className }: { size?: number; className?: string }) {
  return <Mark size={size} radius={Math.round(size * 0.24)} className={className} />;
}

/** 小猫插画：按需求暂时隐藏，保留同名导出以兼容现有调用 */
export function HuahuaCat(_props: { mood?: "happy" | "sleepy" | "curious"; className?: string; size?: number }) {
  return null;
}
