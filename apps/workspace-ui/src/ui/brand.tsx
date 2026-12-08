import { clsx } from "@/core/format";

/**
 * 品牌形象（v7.2 玻璃工作台）：极简线条小猫。
 * 统一用 SVG 绘制，任意尺寸清晰；颜色跟随当前强调色。
 */

/** 小猫头部线稿（viewBox 0 0 64 64） */
function CatFacePaths({ stroke = "currentColor", fill = "none", sw = 3 }: { stroke?: string; fill?: string; sw?: number }) {
  return (
    <g fill="none" stroke={stroke} strokeWidth={sw} strokeLinecap="round" strokeLinejoin="round">
      <path
        d="M15 27 L13 11 L25 19 Q32 16.5 39 19 L51 11 L49 27 Q53 34 50 42 Q45 52 32 52 Q19 52 14 42 Q11 34 15 27 Z"
        fill={fill}
      />
      <path d="M24.5 33.5 v2.5 M39.5 33.5 v2.5" strokeWidth={sw * 1.15} />
      <path d="M30 40 h4 l-2 2.2 z" fill={stroke} strokeWidth={sw * 0.6} />
      <path d="M32 42.2 q-2.6 3.4 -5.6 1.6 M32 42.2 q2.6 3.4 5.6 1.6" strokeWidth={sw * 0.75} />
      <path d="M8 37 l9 1.5 M8.5 43 l8.5 -1.5 M56 37 l-9 1.5 M55.5 43 l-8.5 -1.5" strokeWidth={sw * 0.6} opacity={0.75} />
    </g>
  );
}

/** 品牌标：玻璃渐变圆角方块 + 白色线条小猫 */
export function HuahuaLogo({ size = 32, className }: { size?: number; className?: string }) {
  return (
    <span
      className={clsx("hh-logo", className)}
      role="img"
      aria-label="花花工具箱"
      style={{
        width: size,
        height: size,
        borderRadius: Math.round(size * 0.28),
        flexShrink: 0,
        display: "inline-grid",
        placeItems: "center",
        background: "linear-gradient(140deg, #6f8cff 0%, #5b6cff 45%, #9a6bff 100%)",
        boxShadow:
          "inset 0 1px 0 rgba(255,255,255,0.45), inset 0 -2px 6px rgba(40,30,120,0.18), 0 4px 12px -4px rgba(80,90,230,0.55)",
      }}
    >
      <svg viewBox="0 0 64 64" width={size * 0.72} height={size * 0.72} aria-hidden="true">
        <CatFacePaths stroke="#fff" sw={size < 28 ? 4.2 : 3.4} />
      </svg>
    </span>
  );
}

/** App 大图标 */
export function HuahuaAppIcon({ size = 64, className }: { size?: number; className?: string }) {
  return <HuahuaLogo size={size} className={className} />;
}

/** 探头小猫：趴在输入框 / 卡片上沿，露出脑袋和两只爪子 */
export function CatPeek({ width = 96, className }: { width?: number; className?: string }) {
  return (
    <svg
      className={clsx("hh-cat-peek", className)}
      viewBox="0 0 120 56"
      width={width}
      height={(width * 56) / 120}
      aria-hidden="true"
    >
      <g transform="translate(28 -2) scale(1)">
        <CatFacePaths stroke="var(--accent)" fill="#fff" sw={2.6} />
      </g>
      <g fill="#fff" stroke="var(--accent)" strokeWidth={2.6} strokeLinecap="round">
        <path d="M33 56 q0 -9 8.5 -9 q8.5 0 8.5 9" />
        <path d="M70 56 q0 -9 8.5 -9 q8.5 0 8.5 9" />
        <path d="M38 52 v3 M41.5 51 v4 M45 52 v3 M75 52 v3 M78.5 51 v4 M82 52 v3" strokeWidth={1.6} />
      </g>
    </svg>
  );
}

/** 小猫插画（空状态 / 加载 / 引导）：坐着的线条小猫，sleepy 时眯眼 */
export function HuahuaCat({
  mood = "happy",
  className,
  size = 72,
}: {
  mood?: "happy" | "sleepy" | "curious";
  className?: string;
  size?: number;
}) {
  return (
    <svg className={clsx("hh-cat-art", className)} viewBox="0 0 80 84" width={size} height={size} aria-hidden="true">
      <g fill="none" stroke="var(--accent)" strokeWidth={2.4} strokeLinecap="round" strokeLinejoin="round">
        <path d="M24 46 Q15 64 22 78 L58 78 Q65 64 56 46" fill="var(--accent-soft, #eef1ff)" />
        <path d="M57 74 Q76 76 71 60 Q69 54 64 56" />
        <path d="M33 78 v-7 M47 78 v-7" opacity={0.6} />
      </g>
      <g transform="translate(8 0) scale(1)">
        {mood === "sleepy" ? (
          <g fill="none" stroke="var(--accent)" strokeWidth={2.6} strokeLinecap="round" strokeLinejoin="round">
            <path
              d="M15 27 L13 11 L25 19 Q32 16.5 39 19 L51 11 L49 27 Q53 34 50 42 Q45 52 32 52 Q19 52 14 42 Q11 34 15 27 Z"
              fill="#fff"
            />
            <path d="M21.5 35 q3 2.5 6 0 M36.5 35 q3 2.5 6 0" />
            <path d="M30 40 h4 l-2 2.2 z" fill="var(--accent)" strokeWidth={1.6} />
          </g>
        ) : (
          <CatFacePaths stroke="var(--accent)" fill="#fff" sw={2.6} />
        )}
      </g>
    </svg>
  );
}

/** 小爪印（装饰点缀） */
export function PawPrint({ size = 14, className }: { size?: number; className?: string }) {
  return (
    <svg className={className} viewBox="0 0 24 24" width={size} height={size} aria-hidden="true" fill="currentColor">
      <ellipse cx="12" cy="16" rx="5" ry="4.2" />
      <ellipse cx="5.5" cy="10" rx="2.1" ry="2.6" />
      <ellipse cx="9.5" cy="6" rx="2.1" ry="2.7" />
      <ellipse cx="14.5" cy="6" rx="2.1" ry="2.7" />
      <ellipse cx="18.5" cy="10" rx="2.1" ry="2.6" />
    </svg>
  );
}
