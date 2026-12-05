import type { CSSProperties, ReactNode } from "react";
import s from "./editing.module.css";

/**
 * 批处理类工具统一骨架：左侧「输入素材 → 参数 → 执行」，右侧「结果 / 日志」。
 * 窗口变窄（< 860px）时自动改为上下分步。
 */
export function BatchLayout({ params, results, paramsWidth = 340 }: { params: ReactNode; results: ReactNode; paramsWidth?: number }) {
  return (
    <div className={s.batchHost}>
      <div className={s.batch} style={{ "--params-w": `${paramsWidth}px` } as CSSProperties}>
        <div className={s.batchParams}>{params}</div>
        <div className={s.batchResults}>{results}</div>
      </div>
    </div>
  );
}

/** 参数分步标题：① 输入素材 ② 参数 ③ 执行 */
export function StepLabel({ n, children }: { n: number; children: ReactNode }) {
  return (
    <div className={s.step}>
      <span className={s.stepNum}>{n}</span>
      <span>{children}</span>
    </div>
  );
}
