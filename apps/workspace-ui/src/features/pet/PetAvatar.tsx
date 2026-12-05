import { useId, type CSSProperties } from "react";
import { clsx } from "@/core/format";
import s from "./pet.module.css";

/** 角色外观：花花（金渐层小猫）/ 鲸鱼娘 / 其他角色（按 id 映射柔和配色的小猫） */
export type PetVariant = "huahua" | "whale" | "cat";

export function petVariantOf(characterId: string | undefined): PetVariant {
  const id = String(characterId || "").toLowerCase();
  if (!id || id.includes("huahua")) return "huahua";
  if (id.includes("whale")) return "whale";
  return "cat";
}

/** 非花花角色的配色：从 --chart-2..8 中按 id 稳定选取 */
export function petTintOf(characterId: string | undefined): string {
  const id = String(characterId || "");
  let h = 0;
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0;
  return `var(--chart-${2 + (h % 7)})`;
}

export interface PetAvatarProps {
  characterId?: string;
  action?: string;
  size?: number;
  /** 是否播放动作动画 */
  animated?: boolean;
  className?: string;
}

/**
 * 网页桌宠形象（SVG，全部颜色来自 CSS 变量，深浅外观自适应）。
 * 花花：金渐层小猫；鲸鱼娘：海蓝兜帽 + 鲸尾发饰。
 */
export function PetAvatar({ characterId, action = "idle", size = 160, animated = true, className }: PetAvatarProps) {
  const uid = useId().replace(/:/g, "");
  const variant = petVariantOf(characterId);
  // 花花始终呈现标志性的金渐层暖金毛色（--warning 为暖金，不随主题强调色漂移）
  const tint = variant === "huahua" ? "var(--warning)" : variant === "whale" ? "var(--info)" : petTintOf(characterId);
  const furId = `pet-fur-${uid}`;
  const shineId = `pet-shine-${uid}`;
  const act = ["idle", "wave", "jump", "focus"].includes(action) ? action : "idle";

  return (
    <svg
      viewBox="0 0 200 200"
      width={size}
      height={size}
      className={clsx(s.avatar, animated && s[`act_${act}`], className)}
      style={{ ["--pet-tint" as any]: tint } as CSSProperties}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={furId} x1="0.15" y1="0" x2="0.85" y2="1">
          <stop offset="0" className={s.furLight} />
          <stop offset="0.55" className={s.furMid} />
          <stop offset="1" className={s.furDeep} />
        </linearGradient>
        <radialGradient id={shineId} cx="0.35" cy="0.3" r="0.6">
          <stop offset="0" className={s.shineStop} />
          <stop offset="1" className={s.shineStopEnd} />
        </radialGradient>
      </defs>

      {/* 地面阴影 */}
      <ellipse className={s.shadow} cx="100" cy="186" rx="50" ry="8" />

      <g className={s.bodyGroup}>
        {/* 尾巴 */}
        <path
          className={s.tail}
          d="M140 160 C 172 160, 182 132, 168 112 C 162 104, 152 108, 156 116 C 164 130, 158 146, 136 148 Z"
          fill={`url(#${furId})`}
        />
        {/* 身体 */}
        <ellipse className={s.line} cx="100" cy="152" rx="44" ry="32" fill={`url(#${furId})`} />
        <ellipse className={s.belly} cx="100" cy="160" rx="24" ry="18" />
        {/* 前爪 */}
        <ellipse className={s.line} cx="82" cy="180" rx="12" ry="7" fill={`url(#${furId})`} />
        <g className={s.wavePaw}>
          <ellipse className={s.line} cx="118" cy="180" rx="12" ry="7" fill={`url(#${furId})`} />
        </g>

        <g className={s.headGroup}>
          {/* 耳朵 / 兜帽 */}
          {variant === "whale" ? (
            <>
              <path className={s.line} d="M52 92 C 52 50, 148 50, 148 92 Z" fill={`url(#${furId})`} />
              <path className={s.tailFin} d="M100 40 C 92 30, 80 30, 76 22 C 90 22, 96 28, 100 34 C 104 28, 110 22, 124 22 C 120 30, 108 30, 100 40 Z" />
            </>
          ) : (
            <>
              <path className={s.line} d="M56 74 L 60 30 L 92 54 Z" fill={`url(#${furId})`} />
              <path className={s.line} d="M144 74 L 140 30 L 108 54 Z" fill={`url(#${furId})`} />
              <path className={s.innerEar} d="M63 64 L 65 41 L 84 55 Z" />
              <path className={s.innerEar} d="M137 64 L 135 41 L 116 55 Z" />
            </>
          )}
          {/* 头 */}
          <circle className={s.line} cx="100" cy="96" r="50" fill={`url(#${furId})`} />
          <circle cx="100" cy="96" r="50" fill={`url(#${shineId})`} />
          {/* 金渐层额头纹 */}
          {variant !== "whale" && <path className={s.stripes} d="M92 50 v10 M100 48 v13 M108 50 v10" />}
          {/* 眼睛（花花标志性圆润翠绿大眼） */}
          {act === "jump" || act === "wave" ? (
            <>
              <path className={s.eyeArc} d="M72 98 q 8 -9 16 0" />
              <path className={s.eyeArc} d="M112 98 q 8 -9 16 0" />
            </>
          ) : variant === "huahua" ? (
            <>
              <ellipse className={s.eyeRim} cx="80" cy="98" rx="9" ry={act === "focus" ? 6.5 : 9.5} />
              <ellipse className={s.eyeRim} cx="120" cy="98" rx="9" ry={act === "focus" ? 6.5 : 9.5} />
              <ellipse className={s.eyeGreen} cx="80" cy="98" rx="7.2" ry={act === "focus" ? 5 : 7.8} />
              <ellipse className={s.eyeGreen} cx="120" cy="98" rx="7.2" ry={act === "focus" ? 5 : 7.8} />
              <ellipse className={s.eye} cx="80" cy="98.5" rx="3.8" ry={act === "focus" ? 3 : 4.8} />
              <ellipse className={s.eye} cx="120" cy="98.5" rx="3.8" ry={act === "focus" ? 3 : 4.8} />
              <circle className={s.eyeHi} cx="83" cy="94.5" r="2.4" />
              <circle className={s.eyeHi} cx="123" cy="94.5" r="2.4" />
              <circle className={s.eyeHiSub} cx="77" cy="101" r="1.2" />
              <circle className={s.eyeHiSub} cx="117" cy="101" r="1.2" />
            </>
          ) : (
            <>
              <ellipse className={s.eye} cx="80" cy="98" rx="7" ry={act === "focus" ? 5 : 8} />
              <ellipse className={s.eye} cx="120" cy="98" rx="7" ry={act === "focus" ? 5 : 8} />
              <circle className={s.eyeHi} cx="82.5" cy="95" r="2.4" />
              <circle className={s.eyeHi} cx="122.5" cy="95" r="2.4" />
            </>
          )}
          {/* 腮红 */}
          <ellipse className={s.cheek} cx="66" cy="114" rx="9" ry="5" />
          <ellipse className={s.cheek} cx="134" cy="114" rx="9" ry="5" />
          {/* 鼻子 + 嘴 */}
          <path className={s.nose} d="M95 109 h10 l-5 5 Z" />
          <path className={s.mouth} d="M100 114 q -2 6 -8 6 M100 114 q 2 6 8 6" />
          {/* 胡须 */}
          {variant !== "whale" && <path className={s.whisker} d="M40 104 l 18 3 M40 116 l 18 -2 M160 104 l -18 3 M160 116 l -18 -2" />}
          {/* 专注陪剪：小眼镜 */}
          {act === "focus" && (
            <g className={s.glasses}>
              <circle cx="80" cy="98" r="12" />
              <circle cx="120" cy="98" r="12" />
              <path d="M92 98 h16" />
            </g>
          )}
        </g>
      </g>
    </svg>
  );
}
