import { Dices, Sparkles } from "lucide-react";
import type { DiceStageState } from "./types";

const PIPS_BY_VAL: Record<number, Array<[number, number, number, "red" | "ink"]>> = {
  1: [[28, 28, 6.2, "red"]],
  2: [
    [17, 17, 4.4, "ink"],
    [39, 39, 4.4, "ink"],
  ],
  3: [
    [16, 16, 4.2, "ink"],
    [28, 28, 4.2, "ink"],
    [40, 40, 4.2, "ink"],
  ],
  4: [
    [17, 17, 4.5, "red"],
    [39, 17, 4.5, "red"],
    [17, 39, 4.5, "red"],
    [39, 39, 4.5, "red"],
  ],
  5: [
    [16, 16, 4.2, "ink"],
    [40, 16, 4.2, "ink"],
    [28, 28, 4.2, "ink"],
    [16, 40, 4.2, "ink"],
    [40, 40, 4.2, "ink"],
  ],
  6: [
    [18, 14, 4.1, "ink"],
    [38, 14, 4.1, "ink"],
    [18, 28, 4.1, "ink"],
    [38, 28, 4.1, "ink"],
    [18, 42, 4.1, "ink"],
    [38, 42, 4.1, "ink"],
  ],
};

export function DiceFaceSvg({
  value,
  size = 46,
  rolling = false,
}: {
  value: number;
  size?: number;
  rolling?: boolean;
}) {
  const v = Math.min(6, Math.max(1, Number(value) || 1));
  const pips = PIPS_BY_VAL[v] || PIPS_BY_VAL[1];
  return (
    <svg
      className={rolling ? "hh-chat-dice-svg hh-chat-dice-svg--rolling" : "hh-chat-dice-svg"}
      width={size}
      height={size}
      viewBox="0 0 56 56"
      aria-label={`骰子 ${v} 点`}
    >
      <rect
        x="3"
        y="3"
        width="50"
        height="50"
        rx="12"
        className="hh-chat-dice-body"
      />
      {pips.map(([cx, cy, r, tone], idx) => (
        <circle
          key={idx}
          cx={cx}
          cy={cy}
          r={r}
          className={tone === "red" ? "hh-chat-dice-pip--red" : "hh-chat-dice-pip--ink"}
        />
      ))}
    </svg>
  );
}

/** 固定位置 56×56 摇骰动画舞台 */
export function DiceStageBanner({ stage }: { stage: DiceStageState | null }) {
  if (!stage) return null;
  return (
    <div className="hh-chat-dice-stage" role="status" aria-live="polite">
      <div className="hh-chat-dice-stage__box">
        <DiceFaceSvg value={stage.face} size={48} rolling={stage.rolling} />
      </div>
      <div className="hh-chat-dice-stage__info">
        {stage.rolling ? (
          <>
            <div className="hh-chat-dice-stage__title">
              <Dices size={14} />
              <span>正在摇骰子…</span>
            </div>
            <div className="hh-chat-dice-stage__sub">服务端真随机防作弊生成</div>
          </>
        ) : (
          <>
            <div className="hh-chat-dice-stage__title hh-chat-dice-stage__title--done">
              <Sparkles size={14} />
              <span>定格：{stage.finalValue ?? stage.face} 点</span>
            </div>
            <div className="hh-chat-dice-stage__sub">已同步写入群聊消息流</div>
          </>
        )}
      </div>
    </div>
  );
}
