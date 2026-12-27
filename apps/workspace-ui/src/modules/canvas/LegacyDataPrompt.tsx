import { useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@/ui";

/** HC-20：旧版画布数据迁移接口（引擎 internal/huahua/legacy.go），经 core-engine 反代，身份由画布 Cookie 决定。 */
const LEGACY_API = "/yingce-canvas/api/huahua/legacy-data";
const LATER_KEY = "huahua:legacy-canvas-later";

interface LegacyReport {
  imported?: Record<string, number>;
  importedRows?: number;
  missingFiles?: number;
  remoteFiles?: number;
}

export interface LegacyStatus {
  prompt: boolean;
  running: boolean;
  done: number;
  total: number;
  lastError?: string;
  sources: { id: string; path: string; state: string; counts?: Record<string, number | string>; report?: LegacyReport }[];
}

async function legacyRequest(path = "", method: "GET" | "POST" = "GET"): Promise<LegacyStatus> {
  const resp = await fetch(LEGACY_API + path, { method, credentials: "same-origin", cache: "no-store" });
  const body = await resp.json().catch(() => null);
  if (!resp.ok || !body || body.code !== 0) throw new Error(body?.msg || "读取旧版画布数据失败，请稍后重试");
  return body.data as LegacyStatus;
}

function sumCounts(status: LegacyStatus, key: string) {
  return status.sources.filter((it) => it.state === "pending").reduce((n, it) => n + Number(it.counts?.[key] || 0), 0);
}

export function summarizeLegacyReport(status: LegacyStatus): string {
  const imported: Record<string, number> = {};
  let missing = 0;
  let remote = 0;
  for (const src of status.sources) {
    for (const [name, n] of Object.entries(src.report?.imported || {})) imported[name] = (imported[name] || 0) + n;
    missing += src.report?.missingFiles || 0;
    remote += src.report?.remoteFiles || 0;
  }
  const parts = ["画布", "短剧项目", "素材", "素材文件"].filter((k) => imported[k]).map((k) => `${k} ${imported[k]}`);
  let text = parts.length ? `已迁移：${parts.join("、")}。` : "没有需要新增的内容。";
  if (missing) text += `有 ${missing} 个文件在旧目录里已经不存在。`;
  if (remote) text += `有 ${remote} 个素材存在你自己的对象存储上，需要重新上传。`;
  return text + "旧数据原样保留。";
}

/**
 * 首次打开花花画布时，发现本机有旧版画布数据就提示一键迁移。
 * ready：画布 iframe 已加载（此时身份 Cookie 已写好）；onMigrated：迁移完成后用户点「刷新画布查看」时重新加载画布，不打断正在进行的编辑。
 */
export function LegacyDataPrompt({ ready, onMigrated }: { ready: boolean; onMigrated: () => void }) {
  const [status, setStatus] = useState<LegacyStatus | null>(null);
  const [phase, setPhase] = useState<"idle" | "ask" | "running" | "done">("idle");
  const [error, setError] = useState("");
  const checkedRef = useRef(false);

  useEffect(() => {
    if (!ready || checkedRef.current) return;
    checkedRef.current = true;
    legacyRequest()
      .then((st) => {
        setStatus(st);
        if (st.running) setPhase("running");
        else if (st.prompt && !sessionStorage.getItem(LATER_KEY)) setPhase("ask");
      })
      .catch(() => undefined); // 引擎没装好或还没就绪：不打扰用户，下次打开再查
  }, [ready]);

  useEffect(() => {
    if (phase !== "running") return;
    let stop = false;
    let timer = 0;
    const poll = async () => {
      try {
        const st = await legacyRequest();
        if (stop) return;
        setStatus(st);
        if (!st.running) {
          setError(st.lastError || "");
          setPhase(st.lastError ? "ask" : "done");
          return;
        }
      } catch {
        /* 短暂断开时继续等 */
      }
      if (!stop) timer = window.setTimeout(poll, 1000);
    };
    void poll();
    return () => {
      stop = true;
      window.clearTimeout(timer);
    };
  }, [phase]);

  const start = useCallback(async () => {
    setError("");
    try {
      setStatus(await legacyRequest("/migrate", "POST"));
      setPhase("running");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  const later = () => {
    sessionStorage.setItem(LATER_KEY, "1");
    setPhase("idle");
  };
  const never = async () => {
    setPhase("idle");
    await legacyRequest("/dismiss", "POST").catch(() => undefined);
  };

  if (phase === "idle" || !status) return null;
  return (
    <div
      role="dialog"
      aria-label="旧版画布数据迁移"
      data-testid="legacy-data-prompt"
      style={{
        position: "absolute",
        right: 20,
        top: 72, // 右下角是桌宠，放在画布顶栏下方
        zIndex: 40,
        width: "min(400px, calc(100% - 40px))",
        padding: 16,
        borderRadius: 14,
        background: "var(--surface-solid, Canvas)",
        color: "var(--text-1)",
        border: "1px solid var(--border)",
        boxShadow: "0 12px 40px rgba(0, 0, 0, 0.28)",
        fontSize: 13,
        lineHeight: 1.6,
      }}
    >
      <strong style={{ display: "block", fontSize: 15, marginBottom: 6 }}>
        {phase === "done" ? "旧版画布数据已迁移" : phase === "running" ? "正在迁移旧版画布数据…" : "发现旧版画布的数据"}
      </strong>
      {phase === "ask" && (
        <>
          <div>
            旧版画布里有 {sumCounts(status, "canvases")} 张画布、{sumCounts(status, "projects")} 个短剧项目、
            {sumCounts(status, "assets")} 个素材，可以一键迁移到新的花花画布。不会覆盖新画布里的内容，旧数据原样保留。
          </div>
          {error && <div style={{ marginTop: 8, color: "var(--danger)" }}>{error}</div>}
          <div style={{ display: "flex", gap: 8, marginTop: 12, flexWrap: "wrap" }}>
            <Button size="sm" variant="primary" onClick={() => void start()}>
              {error ? "重试" : "一键迁移"}
            </Button>
            <Button size="sm" onClick={later}>
              以后再说
            </Button>
            <Button size="sm" variant="ghost" onClick={() => void never()}>
              不再提示
            </Button>
          </div>
        </>
      )}
      {phase === "running" && (
        <div>{status.total ? `正在复制素材 ${status.done} / ${status.total}，` : "正在读取旧数据，"}可以继续使用画布。</div>
      )}
      {phase === "done" && (
        <>
          <div>{summarizeLegacyReport(status)}</div>
          <div style={{ marginTop: 12 }}>
            <Button size="sm" variant="primary" onClick={() => { setPhase("idle"); onMigrated(); }}>
              刷新画布查看
            </Button>
          </div>
        </>
      )}
    </div>
  );
}
