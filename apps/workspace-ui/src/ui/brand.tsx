import { clsx } from "@/core/format";

/**
 * 品牌形象：金渐层小猫「花花」。
 * 资源位于 public/brand/，圆脸绿眼金渐层形象全线统一。
 */

/** 品牌标：圆角方块深紫底 + 金渐层小猫花花头像（32px 以上均清晰可爱） */
export function HuahuaLogo({ size = 32, className }: { size?: number; className?: string }) {
  const src = size > 128 ? "/brand/huahua-logo-512.png" : size > 64 ? "/brand/huahua-logo-256.png" : "/brand/huahua-logo-128.png";
  return (
    <img
      src={src}
      width={size}
      height={size}
      className={clsx("hh-logo", className)}
      alt="花花工具箱"
      draggable={false}
      style={{ objectFit: "cover", borderRadius: Math.round(size * 0.24), flexShrink: 0 }}
    />
  );
}

/** App 大图标（关于 / 启动） */
export function HuahuaAppIcon({ size = 64, className }: { size?: number; className?: string }) {
  return (
    <img
      src={size > 128 ? "/brand/huahua-icon-512.png" : "/brand/huahua-icon-192.png"}
      width={size}
      height={size}
      className={className}
      alt="花花工具箱"
      draggable={false}
      style={{ objectFit: "cover", borderRadius: Math.round(size * 0.22) }}
    />
  );
}

/**
 * 花花插画（情绪化时刻：欢迎、空状态、关于、加载）。
 * mood: happy 挥爪打招呼 / sleepy 蜷成一团打盹 / curious 抱星暖心特写
 */
export function HuahuaCat({ mood = "happy", className, size }: { mood?: "happy" | "sleepy" | "curious"; className?: string; size?: number }) {
  const src =
    mood === "sleepy"
      ? "/brand/huahua-sleepy-512.png"
      : mood === "curious"
        ? "/brand/huahua-about-512.png"
        : "/brand/huahua-wave-512.png";
  return (
    <img
      src={src}
      width={size}
      height={size}
      className={clsx("hh-cat-art", className)}
      alt=""
      aria-hidden="true"
      draggable={false}
      style={{ objectFit: "contain", borderRadius: mood === "curious" ? 18 : undefined }}
    />
  );
}
