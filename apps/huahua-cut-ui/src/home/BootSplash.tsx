import { useEffect, useState } from "react";

/**
 * 浏览器里打开时的开机动画：花花工具箱的星点开屏，只播到品牌亮相（splash/cut.html 包装 dots.html，不播登录和之后的内容）。
 * 宿主里由开屏窗口播放，这里不重复。动画播完或点「跳过」/ ESC（最多等 16 秒），且引擎已就绪时淡出。
 */
export function BootSplash({ ready, onDone }: { ready: boolean; onDone: () => void }) {
  const [finished, setFinished] = useState(false);
  const [out, setOut] = useState(false);

  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      if (e.data?.type === "splash_finished") setFinished(true);
    };
    window.addEventListener("message", onMsg);
    // 开屏约 7.6 秒；万一没收到「播完」消息（加载失败、机器太慢），最多 16 秒后照样进入
    const safety = window.setTimeout(() => setFinished(true), 16_000);
    return () => { window.removeEventListener("message", onMsg); window.clearTimeout(safety); };
  }, []);

  useEffect(() => {
    if (!finished || !ready) return;
    setOut(true);
    const id = window.setTimeout(onDone, 500);
    return () => window.clearTimeout(id);
  }, [finished, ready, onDone]);

  return (
    <div className={`boot ${out ? "out" : ""}`}>
      <iframe src="./splash/cut.html" title="花花工具箱开屏" onLoad={(e) => e.currentTarget.focus()} />
    </div>
  );
}

/** 每个浏览器会话只播一次；设置里可以关掉 */
export function shouldPlayBootSplash(isHost: boolean) {
  if (isHost || localStorage.getItem("cut-splash-off")) return false;
  if (new URLSearchParams(location.search).get("splash") === "0") return false;
  if (sessionStorage.getItem("cut-splash-played")) return false;
  sessionStorage.setItem("cut-splash-played", "1");
  return true;
}
