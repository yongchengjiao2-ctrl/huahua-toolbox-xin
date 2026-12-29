import { forwardRef, type CSSProperties } from "react";
import type { LucideIcon } from "lucide-react";

/** 花花画布的工具图标：花花小猫 Logo（与花花剪辑、packages/huahua-ui 的 LOGO_URL 同图）。
 *  外形和 lucide 图标一样接收 size / className / style，所以能直接放进工具注册表的 icon 字段。 */
const HuahuaCanvasIconImpl = forwardRef<HTMLImageElement, { size?: number | string; className?: string; style?: CSSProperties }>(
  function HuahuaCanvasIcon({ size = 24, className, style }, ref) {
    const px = typeof size === "number" ? size : parseFloat(size) || 24;
    const src = px <= 40 ? "/brand/huahua-logo-64.png" : px <= 96 ? "/brand/huahua-logo-128.png" : "/brand/huahua-logo-256.png";
    return (
      <img
        ref={ref}
        src={src}
        alt=""
        aria-hidden="true"
        draggable={false}
        width={px}
        height={px}
        className={className}
        style={{ width: size, height: size, borderRadius: Math.round(px * 0.24), objectFit: "cover", flexShrink: 0, ...style }}
      />
    );
  }
);

export const HuahuaCanvasIcon = HuahuaCanvasIconImpl as unknown as LucideIcon;
