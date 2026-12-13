import { isInDesktopShell, onNativeAppLaunched } from "@/core/desktop";
import { toast } from "@/ui";

/**
 * 独立程序（洛雪音乐 / 花花影视 / WeftCut）启动提示：全局只订阅一次，并按应用 4 秒去重，
 * 避免多个已挂载页面各自弹出一条。
 */
const NAMES: Record<string, string> = {
  "lx-music": "洛雪音乐",
  "huahua-cut": "花花剪辑",
  "huahua-film": "花花影视",
  weftcut: "花花剪辑",
};

const last = new Map<string, number>();
let installed = false;

export function notifyAppLaunch(app: string, ok: boolean, error?: string) {
  const now = Date.now();
  const key = `${app}:${ok ? 1 : 0}`;
  if (now - (last.get(key) || 0) < 4000) return;
  last.set(key, now);
  const name = NAMES[app] || app;
  if (ok) toast.success(`已打开${name}`);
  else toast.error(error || `${name}启动失败`);
}

export function installLaunchToasts() {
  if (installed || !isInDesktopShell()) return;
  installed = true;
  onNativeAppLaunched((ev) => {
    if (!NAMES[ev.app]) return;
    notifyAppLaunch(ev.app, ev.ok, ev.error);
  });
}
