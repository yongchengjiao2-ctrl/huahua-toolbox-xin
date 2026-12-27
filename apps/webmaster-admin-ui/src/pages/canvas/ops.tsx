/* HC-18 · 花花画布运维：公告、素材、技能、设置等，从画布里迁来。
 *
 * 页面内容复用画布前端的运维页，内嵌在 /yingce-canvas-admin/admin/…；导航、分栏、深浅色、搜索用后台自己的。
 * 先 POST /api/v1/portal/admin/yingce/canvas-ops/session 用站长令牌换一个 HttpOnly Cookie，再加载内嵌页；
 * 后端每次请求都重新校验令牌和站长角色（core-engine yingce_canvas_ops_routes.go），这里的判断只决定显示什么。
 * 消息约定见 apps/huahua-canvas-ui/src/huahua/ops.ts。
 */
import "./ops.css";
import { useCallback, useEffect, useRef, useState } from "react";
import { PlugZap } from "lucide-react";
import { Button, Card, EmptyState } from "@hh/ui";
import { request, session } from "@/api/client";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";
import { useAdminTheme } from "@/store/theme";
import { locateOps, opsPath, OPS_PAGES, type OpsPageKey } from "./ops-pages";

const PREFIX = "/yingce-canvas-admin";
const SESSION = "/api/v1/portal/admin/yingce/canvas-ops/session";
const THEME_KEY = "huahua:ops_theme_store";

export function CanvasOpsPage({ page }: { page: OpsPageKey }) {
  const role = useAuth((s) => s.role);
  const def = OPS_PAGES[page];
  const t = useSubTab(page, def.tabs);
  return (
    <div className="adm-page hc18">
      <PageHeader title={def.label} subtitle={def.subtitle} actions={role === "super" && <SubTabs label={def.label + "分栏"} tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {role !== "super" ? <NoAccess page={page} label={def.label} /> : <OpsFrame path={opsPath(def.tabs.find((x) => x.value === t.current)!, t.args)} label={def.tabs.find((x) => x.value === t.current)!.label} />}
    </div>
  );
}

function OpsFrame({ path, label }: { path: string; label: string }) {
  const goSub = useApp((s) => s.goSub);
  const token = useAuth((s) => s.user?.id);
  const appearance = useAdminTheme((s) => s.appearance);
  const frame = useRef<HTMLIFrameElement>(null);
  /** 内嵌页当前地址；正在等它切过去的地址 */
  const at = useRef("");
  const pending = useRef<{ path: string; until: number } | null>(null);
  const renewedAt = useRef(0);
  const want = useRef(path);
  want.current = path;
  const [src, setSrc] = useState("");
  const [err, setErr] = useState("");
  const [loadId, setLoadId] = useState(0);
  const remote = !!session.apiBase && new URL(session.apiBase, location.href).origin !== location.origin;

  const send = useCallback((message: object) => frame.current?.contentWindow?.postMessage(message, location.origin), []);

  const open = useCallback(async () => {
    setErr("");
    setSrc("");
    at.current = "";
    pending.current = null;
    try {
      await request(SESSION, { method: "POST", json: {} });
      // 首帧就用后台的深浅色，免得先白一下
      localStorage.setItem(THEME_KEY, JSON.stringify({ state: { theme: useAdminTheme.getState().appearance }, version: 0 }));
      setSrc(PREFIX + want.current);
      setLoadId((n) => n + 1);
    } catch (e) {
      setErr((e as Error).message || "打不开画布运维");
    }
  }, []);

  useEffect(() => {
    if (!remote) open();
  }, [open, remote, token]);

  // 后台切分栏 → 内嵌页跟着切（内嵌页自己跳转引起的变化不回发）
  useEffect(() => {
    if (!at.current || (at.current === path && !pending.current)) return;
    pending.current = { path, until: Date.now() + 3000 };
    send({ type: "huahua-ops:navigate", path });
  }, [path, send]);

  useEffect(() => {
    if (at.current) send({ type: "huahua-ops:theme", theme: appearance });
  }, [appearance, send]);

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== location.origin || e.source !== frame.current?.contentWindow) return;
      const d = e.data as { type?: string; path?: string } | null;
      if (d?.type === "huahua-ops:signed-out") {
        // 令牌换过（例如在别处重新登录）：重新换一次 Cookie；10 秒内又失效就停下，免得反复刷新
        if (Date.now() - renewedAt.current < 10_000) return setErr("画布运维登录失效，请退出后重新登录站长后台");
        renewedAt.current = Date.now();
        open();
        return;
      }
      if (d?.type !== "huahua-ops:route" || typeof d.path !== "string") return;
      const first = !at.current;
      at.current = d.path;
      if (first) {
        send({ type: "huahua-ops:theme", theme: useAdminTheme.getState().appearance });
        if (d.path !== want.current) {
          // 加载期间后台已经切到别的分栏
          pending.current = { path: want.current, until: Date.now() + 3000 };
          send({ type: "huahua-ops:navigate", path: want.current });
          return;
        }
      }
      if (pending.current) {
        if (d.path !== pending.current.path && Date.now() < pending.current.until) return;
        pending.current = null;
      }
      const hit = locateOps(d.path);
      if (hit && d.path !== want.current) goSub(hit.page, hit.tab.value, hit.args, true);
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [goSub, open, send]);

  if (remote)
    return (
      <Card padding="md">
        <EmptyState icon={<PlugZap />} title="请到服务器自己的站长后台打开" reason={`当前后台连接的是 ${session.apiBase}，画布运维只能在同一个地址下打开。`} actions={<Button onClick={() => window.open(new URL("/admin/next/", session.apiBase).href + location.hash, "_blank", "noopener")}>打开服务器后台</Button>} />
      </Card>
    );
  if (err)
    return (
      <Card padding="md">
        <EmptyState tone="danger" icon={<PlugZap />} title="画布运维打不开" reason={err} actions={<Button onClick={() => open()}>重试</Button>} />
      </Card>
    );
  return <div className="hc18-frame">{src ? <iframe key={loadId} ref={frame} src={src} title={"花花画布 · " + label} allow="clipboard-read; clipboard-write" /> : <p className="hh-muted">正在打开…</p>}</div>;
}
