import { clsx } from "@/core/format";

/**
 * 品牌形象（v8 花花金）：品牌标与探头小猫使用花花星点开屏里的真实头像（金渐层，绿眼睛）；
 * 线条小猫仅用于空状态等小插画，颜色跟随当前强调色。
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

/** 品牌标：黑色底圆角方块 + 金渐层花花头像 */
export function HuahuaLogo({ size = 32, className }: { size?: number; className?: string }) {
  const src =
    size <= 40
      ? "/brand/huahua-face-64.png"
      : size <= 96
        ? "/brand/huahua-face-128.png"
        : size <= 200
          ? "/brand/huahua-face-256.png"
          : "/brand/huahua-face-512.png";
  return (
    <span
      className={clsx("hh-logo", className)}
      role="img"
      aria-label="花花工具箱"
      style={{
        width: size,
        height: size,
        borderRadius: Math.round(size * 0.24),
        flexShrink: 0,
        display: "inline-block",
      }}
    >
      <img
        src={src}
        alt=""
        width={size}
        height={size}
        draggable={false}
        style={{
          display: "block",
          width: "100%",
          height: "100%",
          borderRadius: Math.round(size * 0.24),
          filter: "drop-shadow(0 4px 10px rgba(0, 0, 0, 0.28))",
        }}
      />
    </span>
  );
}

/** App 大图标 */
export function HuahuaAppIcon({ size = 64, className }: { size?: number; className?: string }) {
  return <HuahuaLogo size={size} className={className} />;
}

/** 探头小猫：趴在输入框 / 卡片上沿，完整露出双耳、脑袋和两只爪子 */
export function CatPeek({ width = 96, className }: { width?: number; className?: string }) {
  const h = Math.round(width * 0.58);
  const face = Math.round(width * 0.74);
  return (
    <span className={clsx("hh-cat-peek", className)} aria-hidden="true" style={{ display: "block", width, height: h }}>
      <span
        style={{
          position: "absolute",
          left: (width - face) / 2,
          top: -4,
          width: face,
          height: h + 4,
          paddingTop: 4,
          overflow: "hidden",
        }}
      >
        <img
          src="/brand/huahua-face-cut-128.png"
          alt=""
          width={face}
          height={face}
          draggable={false}
          style={{ display: "block", width: face, height: face, filter: "drop-shadow(0 3px 7px rgba(140, 70, 0, 0.22))" }}
        />
      </span>
      <svg viewBox="0 0 120 20" width={width} height={(width * 20) / 120} style={{ position: "absolute", left: 0, bottom: -2 }}>
        <g fill="#fff4e0" stroke="#d08a35" strokeWidth={2.2} strokeLinecap="round">
          <path d="M26 20 q0 -12 11 -12 q11 0 11 12" />
          <path d="M72 20 q0 -12 11 -12 q11 0 11 12" />
          <path d="M33 16 v3 M37 15 v4 M41 16 v3 M79 16 v3 M83 15 v4 M87 16 v3" strokeWidth={1.5} />
        </g>
      </svg>
    </span>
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
