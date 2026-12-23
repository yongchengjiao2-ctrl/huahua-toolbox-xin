import { ScanEye } from "lucide-react";
import { thumbUrl } from "@/lib/api";
import { useCut } from "@/lib/store";
import type { LookedFrame } from "@/lib/types";
import { US } from "@/lib/util";

/**
 * 对话里「看了哪些素材」的缩略图行。
 * frames 按看的先后排（素材编号 + 时间，微秒），画面直接取本机缩略图；src 是合成好的成片画面。
 */
/** 超过一分钟写成 1:23、1:02:03 */
const clock = (us: number) => {
  const s = Math.floor(us / US), two = (n: number) => String(n).padStart(2, "0");
  return s < 3600 ? `${Math.floor(s / 60)}:${two(s % 60)}` : `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
};

export function LookedAt({ frames, busy, max = 6 }: { frames: LookedFrame[]; busy?: boolean; max?: number }) {
  const project = useCut((s) => s.project);
  const seen = project ? frames.filter((f) => f.src || project.media.some((m) => m.id === f.mediaId && m.kind !== "audio")) : [];
  if (!project || !seen.length) return null;
  const ids = [...new Set(seen.map((f) => f.mediaId))];
  const clips = ids.filter(Boolean); // 空的是成片画面
  // 正在看时点名最新的一段，看完点名第一段
  const lead = (busy ? seen[seen.length - 1] : seen[0]).mediaId;
  const name = (project.media.find((m) => m.id === lead)?.name || (lead ? "素材" : "成片")).replace(/\.[a-z0-9]{2,4}$/i, "");
  const shown = busy ? seen.slice(-max) : seen.slice(0, max);
  return (
    <div className="lookat" aria-label="看过的画面">
      <div className="lookat__t"><ScanEye aria-hidden />{busy ? `正在看「${name}」` : `看了「${name}」${clips.length > 1 ? `等 ${clips.length} 段素材` : ""}${clips.length && ids.length > clips.length ? "和成片" : ""}的画面`}</div>
      <div className="lookat__row">
        {shown.map((f, i) => (
          <i key={`${f.mediaId}:${f.atUs}:${i}`} style={{ backgroundImage: `url("${f.src || thumbUrl(project.id, f.mediaId, f.atUs, 200)}")` }}>
            <em>{f.atUs < 60 * US ? `${(f.atUs / US).toFixed(1)}s` : clock(f.atUs)}</em>
            {!busy && i === max - 1 && seen.length > max && <b>+{seen.length - max}</b>}
          </i>
        ))}
      </div>
    </div>
  );
}
