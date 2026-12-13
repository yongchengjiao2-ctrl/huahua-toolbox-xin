import { useEffect, useState } from "react";

/**
 * 浏览器里打开时的开机动画：直接用花花工具箱的星点开屏（splash/dots.html，app 模式）。
 * 宿主里由开屏窗口播放，这里不重复。动画播完或点「跳过」/ ESC，且引擎已就绪时淡出。
 */
export function BootSplash({ ready, onDone }: { ready: boolean; onDone: () => void }) {
  const [finished, setFinished] = useState(false);
  const [out, setOut] = useState(false);

  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      if (e.data?.type === "splash_finished") setFinished(true);
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, []);

  useEffect(() => {
    if (!finished || !ready) return;
    setOut(true);
    const id = window.setTimeout(onDone, 500);
    return () => window.clearTimeout(id);
  }, [finished, ready, onDone]);

  return (
    <div className={`boot ${out ? "out" : ""}`}>
      <iframe src="./splash/dots.html?mode=app" title="花花工具箱开屏" onLoad={(e) => e.currentTarget.focus()} />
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
