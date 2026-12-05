import { useCallback, useEffect, useRef, useState } from "react";

/** 短信验证码倒计时：[剩余秒数, start(秒)]，组件卸载自动清理 */
export function useCooldown(): [number, (sec: number) => void] {
  const [left, setLeft] = useState(0);
  const timer = useRef<number | null>(null);
  const stop = () => {
    if (timer.current) window.clearInterval(timer.current);
    timer.current = null;
  };
  const start = useCallback((sec: number) => {
    stop();
    setLeft(Math.max(0, Math.floor(sec)));
    timer.current = window.setInterval(() => {
      setLeft((v) => {
        if (v <= 1) {
          stop();
          return 0;
        }
        return v - 1;
      });
    }, 1000);
  }, []);
  useEffect(() => stop, []);
  return [left, start];
}
