import { useState } from "react";
import { clsx } from "@/core/format";

/**
 * 品牌形象：摇尾巴金渐层小猫「花花」。
 * 资源位于 public/brand/，暖白奶油底色 + 灵动摇尾巴金渐层形象全线统一。
 */

/** 品牌标：暖奶油圆角底 + 摇尾巴金渐层小猫花花动态图标（零黑边，32px 以上均清晰灵动） */
export function HuahuaLogo({ size = 32, className }: { size?: number; className?: string }) {
  const src =
    size > 128
      ? "/brand/huahua-logo-512.png"
      : size > 64
        ? "/brand/huahua-logo-256.png"
        : size > 40
          ? "/brand/huahua-logo-128.png"
          : "/brand/huahua-logo-64.png";
  const radius = Math.round(size * 0.25);
  return (
    <img
      src={src}
      width={size}
      height={size}
      className={clsx("hh-logo", className)}
      alt="花花工具箱"
      draggable={false}
      style={{
        objectFit: "cover",
        borderRadius: radius,
        backgroundColor: "#FAF5EB",
        border: "1px solid rgba(217, 130, 43, 0.16)",
        boxShadow: "0 1px 3px rgba(42, 26, 8, 0.06)",
        flexShrink: 0,
      }}
    />
  );
}

/** App 大图标（关于 / 启动 / 引导） */
export function HuahuaAppIcon({ size = 64, className }: { size?: number; className?: string }) {
  const src = size > 192 ? "/brand/huahua-icon-512.png" : size > 96 ? "/brand/huahua-icon-192.png" : "/brand/huahua-icon-128.png";
  return (
    <img
      src={src}
      width={size}
      height={size}
      className={className}
      alt="花花工具箱"
      draggable={false}
      style={{
        objectFit: "cover",
        borderRadius: Math.round(size * 0.23),
        backgroundColor: "#FAF5EB",
        border: "1px solid rgba(217, 130, 43, 0.16)",
        boxShadow: "0 2px 8px rgba(42, 26, 8, 0.08)",
      }}
    />
  );
}

/**
 * 花花灵动摇尾巴插画（欢迎、引导、空状态、关于、加载）。
 * 默认优先加载 32-bit RGBA 无损透明动图 /brand/huahua-tail-wag.webp，异常时平滑回退至 /brand/huahua-wave-512.png。
 */
export function HuahuaCat({
  mood = "happy",
  className,
  size,
}: {
  mood?: "happy" | "sleepy" | "curious";
  className?: string;
  size?: number;
}) {
  const fallbackSrc =
    mood === "sleepy"
      ? "/brand/huahua-sleepy-512.png"
      : mood === "curious"
        ? "/brand/huahua-about-512.png"
        : "/brand/huahua-wave-512.png";
  const [useFallback, setUseFallback] = useState(false);

  return (
    <img
      src={useFallback ? fallbackSrc : "/brand/huahua-tail-wag.webp"}
      width={size}
      height={size}
      className={clsx("hh-cat-art", className)}
      alt=""
      aria-hidden="true"
      draggable={false}
      onError={() => {
        if (!useFallback) setUseFallback(true);
      }}
      style={{
        objectFit: "contain",
        borderRadius: mood === "curious" ? 18 : undefined,
      }}
    />
  );
}
