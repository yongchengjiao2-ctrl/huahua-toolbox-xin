import { useEffect, useRef, useState } from "react";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
import s from "./pet.module.css";

/** 角色外观分类（保留导出兼容性） */
export type PetVariant = "huahua" | "whale" | "cat";

export function petVariantOf(characterId: string | undefined): PetVariant {
  const id = String(characterId || "").toLowerCase();
  if (!id || id.includes("huahua")) return "huahua";
  if (id.includes("whale")) return "whale";
  return "cat";
}

/** 按角色 id 稳定生成强调色标签（保留导出兼容性） */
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
  /** 是否播放真实 RGBA 精灵帧动画 */
  animated?: boolean;
  /** 可选：来自 /api/v1/ecosystem/pets/library 的精灵图元信息 */
  spriteUrl?: string;
  previewUrl?: string;
  frames?: number;
  columns?: number;
  kind?: string;
  localReady?: boolean;
  /** 可选：按需同步完成后用于刷新图片缓存的版本号 */
  cacheKey?: string | number;
  className?: string;
}

const HUAHUA_TAIL_WAG_WEBP = "/brand/huahua-tail-wag.webp";
const FALLBACK_HUAHUA_PNG = "/brand/huahua-wave-256.png";

const KNOWN_SHEET_META: Record<string, { frames: number; columns: number; kind: "atlas" | "video" }> = {
  "dsh-default": { frames: 48, columns: 8, kind: "video" },
  "default-dsh": { frames: 48, columns: 8, kind: "video" },
  "corgi-companion": { frames: 72, columns: 8, kind: "atlas" },
  "corgi-companion--cxian0928-afk": { frames: 72, columns: 8, kind: "atlas" },
  "desk-otter": { frames: 72, columns: 8, kind: "atlas" },
  "desk-otter--zihualiu1997": { frames: 72, columns: 8, kind: "atlas" },
};

function appendCacheKey(url: string, cacheKey?: string | number): string {
  if (cacheKey === undefined || cacheKey === "" || cacheKey === 0) return url;
  const sep = url.includes("?") ? "&" : "?";
  return `${url}${sep}v=${encodeURIComponent(String(cacheKey))}`;
}

function isHuahuaDefaultId(characterId: string | undefined): boolean {
  const norm = String(characterId || "").trim().toLowerCase();
  return !norm || norm === "huahua-kitten" || norm === "huahua" || norm.startsWith("huahua-");
}

function resolveSheetMeta(
  characterId: string | undefined,
  frames?: number,
  columns?: number,
  kind?: string,
  localReady?: boolean
): { frames: number; columns: number; kind: string } | null {
  const id = String(characterId || "").trim().toLowerCase();
  if (isHuahuaDefaultId(id) || id === "whale-musume") return null;
  if (KNOWN_SHEET_META[id]) return KNOWN_SHEET_META[id];
  if (localReady && (frames || 0) > 1 && (columns || 0) > 1) {
    return {
      frames: frames || 48,
      columns: columns || 8,
      kind: kind || "atlas",
    };
  }
  return null;
}

/**
 * 真实透明 RGBA 精灵桌宠组件：
 *  - 默认/金渐层花花（huahua-kitten）：直接渲染 32-bit RGBA 灵动摇尾巴动图 /brand/huahua-tail-wag.webp
 *  - 本地已就绪的多帧精灵图集（469 桌宠库）：用 <canvas> 逐帧渲染真实 RGBA 精灵图集动画
 *  - 卡片静态预览 / 按需下载角色：统一请求 /api/v1/ecosystem/pets/preview?id=<id>&mode=frame
 *  - 接口异常时平滑回退至摇尾巴花花动图与内置透明 PNG
 */
export function PetAvatar({
  characterId,
  action = "idle",
  size = 160,
  animated = true,
  spriteUrl,
  previewUrl,
  frames,
  columns,
  kind,
  localReady,
  cacheKey,
  className,
}: PetAvatarProps) {
  const id = String(characterId || "huahua-kitten").trim();
  const isHuahua = isHuahuaDefaultId(id);
  const act = ["idle", "walk", "wave", "jump", "focus"].includes(action) ? action : "idle";
  const sheetMeta = animated ? resolveSheetMeta(id, frames, columns, kind, localReady) : null;

  const [fallbackLevel, setFallbackLevel] = useState<0 | 1 | 2>(0);
  const [sheetFailed, setSheetFailed] = useState(false);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    setFallbackLevel(0);
    setSheetFailed(false);
  }, [id, previewUrl, spriteUrl, cacheKey, localReady]);

  // 真实多帧 RGBA 精灵图集 Canvas 逐帧播放器
  useEffect(() => {
    if (!sheetMeta || sheetFailed) return;
    const cv = canvasRef.current;
    if (!cv) return;
    const ctx = cv.getContext("2d");
    if (!ctx) return;

    let cancelled = false;
    let timerId = 0;
    const img = new Image();
    img.crossOrigin = "anonymous";

    const rawSheetUrl = appendCacheKey(
      spriteUrl || `/api/v1/ecosystem/pets/preview?id=${encodeURIComponent(id)}&mode=sheet`,
      cacheKey
    );
    img.src = authMediaUrl(rawSheetUrl);

    img.onerror = () => {
      if (!cancelled) setSheetFailed(true);
    };

    img.onload = () => {
      if (cancelled) return;
      const w = img.naturalWidth;
      const h = img.naturalHeight;
      if (w < 512) {
        setSheetFailed(true);
        return;
      }

      const cols = Math.max(1, sheetMeta.columns || 8);
      const isAtlas = sheetMeta.kind === "atlas";
      const rows = isAtlas ? 9 : Math.max(1, Math.ceil((sheetMeta.frames || 48) / cols));
      const cellW = Math.floor(w / cols);
      const cellH = isAtlas && h >= 208 * rows ? 208 : Math.floor(h / rows);
      if (cellW < 16 || cellH < 16) {
        setSheetFailed(true);
        return;
      }

      const dpr = Math.min(2, window.devicePixelRatio || 1);
      cv.width = Math.round(size * dpr);
      cv.height = Math.round(size * dpr);

      let frameTick = 0;
      const totalCells = isAtlas ? cols : Math.max(1, Math.min(sheetMeta.frames || 48, cols * rows));

      const draw = () => {
        if (cancelled) return;
        ctx.clearRect(0, 0, cv.width, cv.height);

        let sx = 0;
        let sy = 0;
        if (isAtlas) {
          let rowIdx = 0;
          if (act === "walk") rowIdx = Math.min(1, rows - 1);
          else if (act === "wave") rowIdx = Math.min(2, rows - 1);
          else if (act === "jump") rowIdx = Math.min(3, rows - 1);
          else if (act === "focus") rowIdx = Math.min(4, rows - 1);
          const colIdx = frameTick % cols;
          sx = colIdx * cellW;
          sy = rowIdx * cellH;
        } else {
          const idx = frameTick % totalCells;
          sx = (idx % cols) * cellW;
          sy = Math.floor(idx / cols) * cellH;
        }

        const scale = Math.min((cv.width - 8) / cellW, (cv.height - 8) / cellH);
        const dw = cellW * scale;
        const dh = cellH * scale;
        const dx = (cv.width - dw) / 2;
        const dy = cv.height - dh - 4;
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = "high";
        ctx.drawImage(img, sx, sy, cellW, cellH, dx, dy, dw, dh);
        frameTick++;
      };

      draw();
      const fpsMs = act === "walk" || act === "jump" ? 105 : 125;
      timerId = window.setInterval(draw, fpsMs);
    };

    return () => {
      cancelled = true;
      if (timerId) window.clearInterval(timerId);
    };
  }, [id, act, size, sheetMeta, spriteUrl, sheetFailed, cacheKey]);

  if (sheetMeta && !sheetFailed) {
    return (
      <div
        className={clsx(s.spriteWrap, animated && s[`sprite_${act}`], className)}
        style={{ width: size, height: size }}
      >
        <canvas
          ref={canvasRef}
          className={s.spriteCanvas}
          style={{ width: size, height: size }}
          aria-label={id}
        />
      </div>
    );
  }

  let resolvedImgSrc: string;
  if (isHuahua) {
    resolvedImgSrc = fallbackLevel >= 1 ? FALLBACK_HUAHUA_PNG : HUAHUA_TAIL_WAG_WEBP;
  } else if (fallbackLevel === 1) {
    resolvedImgSrc = HUAHUA_TAIL_WAG_WEBP;
  } else if (fallbackLevel >= 2) {
    resolvedImgSrc = FALLBACK_HUAHUA_PNG;
  } else {
    const baseFrameUrl = previewUrl || `/api/v1/ecosystem/pets/preview?id=${encodeURIComponent(id)}&mode=frame`;
    resolvedImgSrc = authMediaUrl(appendCacheKey(baseFrameUrl, cacheKey));
  }

  return (
    <div
      className={clsx(s.spriteWrap, animated && s[`sprite_${act}`], className)}
      style={{ width: size, height: size }}
    >
      <img
        src={resolvedImgSrc}
        alt={id}
        width={size}
        height={size}
        loading="lazy"
        draggable={false}
        className={s.spriteImg}
        onError={() => {
          setFallbackLevel((cur) => (cur < 2 ? ((cur + 1) as 1 | 2) : 2));
        }}
      />
    </div>
  );
}
