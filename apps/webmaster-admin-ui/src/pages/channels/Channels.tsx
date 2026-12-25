/* 渠道、模型与成本：旧版「渠道与模型」（同源嵌入剪辑接口管理页）+「调用记录」（cut-progress 轮询）+ 设备同步，
 * 外加 cut admin 的 channels / route-health / operations 概览（只读） */
import { featureName } from "@/lib/features";
import { useCallback, useEffect, useRef, useState } from "react";
import { Activity, Cpu, ExternalLink, Gauge, ReceiptText, RefreshCw, ShieldAlert } from "lucide-react";
import { Button, Card, Field, Input, Chip, EmptyState, Stat, Table, useToast, type Column } from "@hh/ui";
import { ApiError, request, session } from "@/api/client";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { consoleReady, openConsole } from "@/lib/console";
import { fmtTime, num, yuan } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { DeviceSync } from "./DeviceSync";
import { useAdminTheme } from "../../store/theme";

const TABS = [
  { value: "channels", label: "渠道与模型" },
  { value: "calls", label: "调用记录" },
];

/**
 * 渠道管理是同源的独立文档，样式里写死了一份旧的浅色 --hh-*。
 * 载入后和切换外观时把当前令牌写进去，颜色才跟着后台走；读不到（跨源、未载入）就保持原样。
 */
const FRAME_TOKENS = ["bg", "surface", "surface-2", "surface-3", "surface-hover", "border", "border-strong", "text", "text-2", "text-3", "accent", "accent-hover", "accent-soft", "accent-text", "on-accent", "success-text", "danger-soft", "danger-text", "overlay"];
const FRAME_CSS = `
.embed #protocols button,.embed .interface{background:transparent}
.embed #protocols button.sel{background:var(--hh-surface-3);border-color:var(--hh-border-strong)}
.embed #protocols button.sel:after{background:var(--hh-accent);box-shadow:inset 0 0 0 2px var(--hh-surface)}
.embed button.iconOnly.del:hover:enabled{background:var(--hh-danger-soft)}
.embed .conflict{background:var(--hh-surface-3);color:var(--hh-text)}
.embed input::placeholder{color:var(--hh-text-3)}`;
function paintFrame(el: HTMLIFrameElement | null) {
  try {
    const doc = el?.contentDocument;
    if (!el || !doc?.body?.classList.contains("embed")) return;
    const from = getComputedStyle(el);
    for (const k of FRAME_TOKENS) doc.body.style.setProperty(`--hh-${k}`, from.getPropertyValue(`--hh-${k}`));
    doc.body.style.setProperty("--hh-accent-grad", from.getPropertyValue("--hh-accent"));
    doc.documentElement.style.colorScheme = from.colorScheme;
    if (!doc.getElementById("hh-frame-css")) {
      const st = doc.createElement("style");
      st.id = "hh-frame-css";
      st.textContent = FRAME_CSS;
      doc.head.append(st);
    }
  } catch {
    /* 忽略 */
  }
}

export function ChannelsPage() {
  const t = useSubTab("channels", TABS);
  return (
    <div className="adm-page">
      <PageHeader title="渠道、模型与成本" subtitle="接哪家的模型、用哪个密钥，以及今天调用了多少" actions={<SubTabs label="渠道分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {t.allowed && <CutLockBanner />}
      {!t.allowed ? <NoAccess page="channels" sub={t.current} label={TABS.find((x) => x.value === t.current)!.label} /> : t.current === "calls" ? <Calls /> : <ChannelsTab />}
    </div>
  );
}

/* ---------------- 概览：channels / route-health / operations ---------------- */
interface Channel {
  id: string;
  name?: string;
  disabled?: boolean;
  hasKey?: boolean;
  models?: { id: string; disabled?: boolean; status?: string }[];
}
interface Health {
  id: string;
  model: string;
  auth?: string;
  permission?: string;
  protocol?: string;
  lastError?: string;
}
interface Operation {
  inDay?: boolean;
  userId?: string;
  money?: { netFen: number } | null;
  points?: number;
  payer?: string;
}
function Summary({ turn }: { turn: number }) {
  const lock = useCutLock();
  const role = useAuth((s) => s.role);
  const [data, setData] = useState<{ ch?: Channel[]; locked?: boolean; health?: Health[]; ops?: Operation[]; date?: string; opsErr?: string; err?: string } | null>(null);
  const load = useCallback(async () => {
    const [ch, health, ops] = await Promise.allSettled([
      request<{ items?: Channel[]; locked?: boolean }>("/api/v1/cut/admin/channels"),
      request<{ items?: Health[] }>("/api/v1/cut/admin/route-health"),
      // 当日成本（operations）只对站长开放，岗位账号不请求，免得在审计里留下越权记录
      role === "super" ? request<{ items?: Operation[]; date?: string }>("/api/v1/cut/admin/operations") : Promise.reject(Object.assign(new Error("当日成本只对站长开放"), { status: 403 })),
    ]);
    setData({
      ch: ch.status === "fulfilled" ? ch.value.items || [] : undefined,
      locked: ch.status === "fulfilled" ? ch.value.locked : undefined,
      err: ch.status === "rejected" ? (ch.reason as Error).message : undefined,
      health: health.status === "fulfilled" ? health.value.items || [] : [],
      ops: ops.status === "fulfilled" ? ops.value.items || [] : undefined,
      date: ops.status === "fulfilled" ? ops.value.date : undefined,
      opsErr: ops.status === "rejected" ? ((ops.reason as ApiError).status === 403 ? "当日成本只对站长开放" : (ops.reason as Error).message) : undefined,
    });
  }, [role]);
  useEffect(() => {
    load();
  }, [load, turn]);
  if (!data) return <p className="hh-muted">正在读取渠道概览…</p>;
  if (data.err)
    return (
      <Card padding="md">
        <EmptyState
          size="sm"
          icon={<Cpu />}
          tone="warning"
          title="渠道概览没有读到"
          reason={data.err}
          actions={
            <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
              重新读取
            </Button>
          }
        />
      </Card>
    );
  const ch = data.ch || [];
  const models = ch.flatMap((c) => c.models || []);
  const usable = ch.filter((c) => !c.disabled && c.hasKey).length;
  const bad = (data.health || []).filter((h) => ["拒绝", "缺少可用凭据"].includes(h.auth || "") || h.permission === "模型不匹配" || ["配置不匹配", "模型不匹配", "响应不匹配"].includes(h.protocol || ""));
  const today = (data.ops || []).filter((r) => r.inDay);
  const net = today.reduce((s, r) => s + (r.money?.netFen || 0), 0);
  const pending = today.filter((r) => !r.money).length;
  const pts = today.reduce((s, r) => s + (r.points || 0), 0);
  return (
    <div className="adm-kpis u6-kpis">
      <Stat
        size="sm"
        icon={<Cpu />}
        tone={ch.length ? "accent" : "warning"}
        label="渠道"
        value={`${usable} / ${ch.length}`}
        hint={ch.length ? (lock ? "配置完整的 / 全部。云端 AI 关闭期间都不会调用" : "能用的 / 全部。能用是指已启用且填了密钥") : lock ? "以前没有添加过渠道" : "点下面的「新增渠道」添加"}
      />
      <Stat size="sm" icon={<Gauge />} tone="info" label="模型" value={num(models.length)} hint={`停用或已移除 ${models.filter((m) => m.disabled || ["missing", "disabled"].includes(m.status || "")).length} 个`} />
      <Stat
        size="sm"
        icon={<ShieldAlert />}
        tone={bad.length ? "danger" : "success"}
        valueTone={bad.length ? "danger" : undefined}
        label="接口健康"
        value={bad.length ? `${bad.length} 项异常` : (data.health || []).length ? "无异常" : "还没有接口"}
        hint={(data.health || []).length ? `共 ${(data.health || []).length} 个接口，按最近一次检测和调用判断` : "给 Skill 选好模型后，这里会显示接口状态"}
      />
      <Stat
        size="sm"
        icon={<Activity />}
        tone="accent"
        label={`当日调用${data.date ? " · " + data.date : ""}`}
        value={data.opsErr ? (role === "super" ? "读取失败" : "仅站长") : `${num(today.length)} 次`}
        hint={data.opsErr || (today.length ? `净实收 ${yuan(net, true)} · ${pending} 笔待核 · 个人扣 ${num(pts)} 积分` : "今天还没有 AI 调用")}
      />
    </div>
  );
}

/* ---------------- 渠道与模型：嵌入剪辑接口管理页 ---------------- */
function ChannelsTab() {
  const role = useAuth((s) => s.role);
  const goSub = useApp((s) => s.goSub);
  const frame = useRef<HTMLIFrameElement>(null);
  const appearance = useAdminTheme((s) => s.appearance);
  useEffect(() => paintFrame(frame.current), [appearance]);
  const [nonce, setNonce] = useState(0);
  const [blocked, setBlocked] = useState("");
  /** 嵌入页能不能打开：先探测再挂 iframe，拒绝或出错时显示说明，不让浏览器直接显示返回的内容 */
  const [page, setPage] = useState<"checking" | "ok" | string>("checking");
  const lock = useCutLock();
  const [turn, setTurn] = useState(0);
  const toast = useToast();

  useEffect(() => {
    if (!/^https?:$/.test(location.protocol) || (session.apiBase && session.apiBase !== location.origin)) {
      setBlocked("请在目标服务器的 /admin/ 页面登录后管理渠道。");
      return;
    }
    try {
      // 与旧版 mountChannels 相同：同源 sessionStorage 交接登录，载入后清除
      sessionStorage.setItem("cut.admin.token", session.token);
      setBlocked("");
    } catch {
      return setBlocked("请允许同源会话存储后刷新。");
    }
    let off = false;
    setPage("checking");
    consoleReady().then((reason) => !off && setPage(reason || "ok"));
    return () => {
      off = true;
    };
  }, [nonce]);

  // 嵌入页「功能管理」：postMessage({type:'hh:configure', featureId, routeId, channelId, modelId})
  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      if (e.origin !== location.origin || !frame.current || e.source !== frame.current.contentWindow) return;
      if (e.data?.type === "hh:channels") return setTurn((n) => n + 1);
      if (e.data?.type !== "hh:configure") return;
      const d: Record<string, string> = {};
      for (const key of ["featureId", "routeId", "skillId", "modelId", "channelId"]) {
        const v = e.data?.[key] ?? "";
        if (typeof v !== "string" || v.length > 256) return;
        d[key] = v;
      }
      goSub("features", "models", d.featureId ? ["edit", d.featureId, d.routeId, d.channelId, d.modelId, d.skillId] : undefined);
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, [goSub]);

  const openBills = () => {
    if (role !== "super") return toast.show({ tone: "warning", title: "请先使用站长管理员账号登录" });
    openConsole("?view=bills#bills").catch((e) => toast.show({ tone: "danger", title: "接口消费账单没有打开", description: (e as Error).message }));
  };

  return (
    <>
      <Summary turn={turn} />
      <Card
        padding="none"
        title="渠道与模型"
        subtitle={lock ? "以前接过的渠道和模型，只能查看" : "保存后，到「Agent Skill」和「功能与剪辑方案」里就能选用"}
        actions={
          <>
            {role === "super" && (
              <Button size="sm" variant="ghost" icon={<ReceiptText />} onClick={openBills}>
                接口消费账单
              </Button>
            )}
            <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={() => setNonce((n) => n + 1)}>
              重新载入
            </Button>
          </>
        }
      >
        {blocked ? (
          <EmptyState
            icon={<ExternalLink />}
            tone="warning"
            title="无法在此嵌入渠道管理"
            reason={blocked}
            actions={
              <Button variant="secondary" onClick={() => location.assign("/admin/")}>
                打开本服务器后台
              </Button>
            }
          />
        ) : page === "checking" ? (
          <p className="hh-muted u6-frame-wait">正在打开渠道管理…</p>
        ) : page !== "ok" ? (
          <EmptyState
            icon={<Cpu />}
            tone="warning"
            title="渠道管理暂时打不开"
            reason={page}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={() => setNonce((n) => n + 1)}>
                重新载入
              </Button>
            }
          />
        ) : (
          <iframe
            key={nonce}
            ref={frame}
            className="u6-frame"
            title="渠道管理"
            src="/api/v1/cut/admin-ui/?embed=1"
            onLoad={() => {
              try {
                sessionStorage.removeItem("cut.admin.token");
              } catch {
                /* 忽略 */
              }
              // 探测之后又变成别的内容（例如网关报错）时，换成说明
              if (!frame.current?.contentDocument?.getElementById("channelHead")) return setPage("服务器返回的不是渠道管理页，请稍后重新载入");
              paintFrame(frame.current);
            }}
          />
        )}
      </Card>
      {!blocked && role === "super" && <SpeechSource />}
    </>
  );
}

/* ---------------- 本机语音识别：用户电脑从哪里下载 ---------------- */
interface SpeechFile {
  path: string;
  size: number;
  sha256: string;
  for: string;
}
function SpeechSource() {
  const toast = useToast();
  const lock = useCutLock();
  const [data, setData] = useState<{ mirror: string; defaultBase: string; files: SpeechFile[] } | null>(null);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const path = "/api/v1/cut/admin/speech";
  useEffect(() => {
    request<{ mirror: string; defaultBase: string; files: SpeechFile[] }>(path)
      .then((v) => {
        setData(v);
        setValue(v.mirror);
      })
      .catch((e) => setError((e as Error).message));
  }, []);
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const v = await request<{ mirror: string; defaultBase: string; files: SpeechFile[] }>(path, { method: "PUT", json: { mirror: value.trim() } });
      setData(v);
      setValue(v.mirror);
      toast.show({ tone: "success", title: v.mirror ? "已改成你的下载地址" : "已恢复从 GitHub 下载", description: "剪辑端一分钟内更新" });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card title="本机语音识别" subtitle="用户电脑上识别台词，免费，不用配模型。这里只管从哪里下载">
      <Field label="下载地址" hint="国内访问 GitHub 慢，可以把下面的文件放到自己的服务器或网盘直链，填文件所在的目录。留空就从 GitHub 下载，你的地址连不上时也会改从 GitHub 下载">
        <Input value={value} disabled={!!lock} title={lock || undefined} placeholder={data?.defaultBase} aria-label="本机语音识别下载地址" onChange={(e) => setValue(e.target.value)} />
      </Field>
      {error && (
        <p className="u6-callout is-danger" role="alert">
          {error}
        </p>
      )}
      <div style={{ marginTop: 12 }}>
        <Button variant="secondary" loading={busy} disabled={!!lock || !data || value.trim() === data.mirror} title={lock || undefined} onClick={save}>
          保存下载地址
        </Button>
      </div>
      <details style={{ marginTop: 12 }}>
        <summary>要放哪些文件</summary>
        <p className="hh-muted">文件名不能改。剪辑端会核对每个文件，内容不对不会安装。</p>
        <Table
          columns={[
            { key: "for", title: "用途", render: (f: SpeechFile) => f.for },
            { key: "path", title: "文件", render: (f: SpeechFile) => <a href={`${data?.defaultBase}/${f.path}`} target="_blank" rel="noreferrer" className="hh-mono">{f.path.split("/").pop()}</a> },
            { key: "size", title: "大小", mono: true, render: (f: SpeechFile) => `${Math.max(1, Math.round(f.size / 1e6))} MB` },
          ]}
          rows={data?.files || []}
          rowKey={(f) => f.path}
          minWidth={640}
          aria-label="本机语音识别的文件"
        />
      </details>
    </Card>
  );
}

/* ---------------- 调用记录：GET cut-progress?after=<cursor> 轮询 ---------------- */
interface ProgressEvent {
  taskId: string;
  featureId?: string;
  seq: number;
  state?: string;
  phase?: string;
  step?: string;
  total?: number;
  done?: number;
  elapsedMs?: number | null;
  stepMs?: number;
  retries: number;
  error?: string;
  at: string;
}
const PHASES: Record<string, string> = {
  confirmed: "等待执行", queued: "排队中", running: "执行中", step_started: "步骤执行中", step_done: "步骤完成", attempt_failed: "调用失败", retry: "正在重试", failed: "执行失败",
  cancelled: "已取消", ready: "等待应用", applied: "已应用", expired: "结果已过期", interrupted: "中断", timed_out: "超时", released: "已解冻", settled: "已结算",
};
const phaseText = (e: ProgressEvent) =>
  PHASES[e.state || ""] && ["released", "settled"].includes(e.phase || "") ? PHASES[e.state!] + " · " + PHASES[e.phase!] : PHASES[e.phase || ""] || e.phase || PHASES[e.state || ""] || "未记录";
const phaseTone = (e: ProgressEvent) => {
  const s = e.state || e.phase || "";
  return ["failed", "timed_out", "interrupted", "attempt_failed"].includes(s) ? "danger" : ["applied", "settled"].includes(s) || e.phase === "settled" ? "success" : ["queued", "running", "retry", "step_started", "confirmed"].includes(s) ? "warning" : "info";
};

function Calls() {
  const lock = useCutLock();
  const [tasks, setTasks] = useState<ProgressEvent[]>([]);
  const [status, setStatus] = useState("正在读取…");
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let cursor = 0;
    const map = new Map<string, ProgressEvent>();
    const poll = async () => {
      if (!alive) return;
      let delay = 1000;
      try {
        const page = await request<{ events: ProgressEvent[]; cursor: number; more: boolean }>("/api/v1/webmaster/cut-progress", { query: { after: cursor } });
        if (!alive) return;
        for (const e of page.events || []) if ((map.get(e.taskId)?.seq || 0) < e.seq) map.set(e.taskId, e);
        cursor = page.cursor;
        if (page.more) delay = 0;
        else if (lock) delay = 30_000; // 锁定后只有历史记录，不会有新进度
        setStatus(page.more ? "同步中…" : map.size ? `${lock ? "历史记录" : "自动更新"} · ${map.size} 个任务` : "暂无任务");
        if ((page.events || []).length) {
          const pri = (e: ProgressEvent) => (["queued", "running"].includes(e.state || "") ? 1 : 0);
          setTasks([...map.values()].sort((a, b) => pri(b) - pri(a) || b.seq - a.seq));
        }
      } catch (e) {
        if (!alive) return;
        if ([401, 403].includes((e as ApiError).status)) {
          setStatus("请重新登录或核对权限");
          return;
        }
        delay = 2500;
        setStatus("进度连接中断，正在重连…");
      }
      if (alive) timer = setTimeout(poll, delay);
    };
    poll();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [lock]);

  const columns: Column<ProgressEvent>[] = [
    {
      key: "task",
      title: "任务 / 功能",
      render: (e) => (
        <div className="adm-user">
          <span>
            <b className="hh-mono">{e.taskId}</b>
            <small title={e.featureId}>{featureName(e.featureId)}</small>
          </span>
        </div>
      ),
    },
    {
      key: "phase",
      title: "阶段",
      render: (e) => (
        <>
          <Chip size="sm" dot tone={phaseTone(e)}>
            {phaseText(e)}
          </Chip>
          {e.step && <small className="u6-sub">{featureName(e.step)}</small>}
        </>
      ),
    },
    { key: "steps", title: "完成步骤", mono: true, render: (e) => (e.total ? `${e.done} / ${e.total}` : "未分步") },
    {
      key: "elapsed",
      title: "累计耗时",
      mono: true,
      render: (e) => (
        <>
          {e.elapsedMs == null ? "未记录" : (e.elapsedMs / 1000).toFixed(1) + " 秒"}
          {e.stepMs ? <small className="u6-sub">本步 {(e.stepMs / 1000).toFixed(1)} 秒</small> : null}
        </>
      ),
    },
    { key: "retries", title: "重试", mono: true, render: (e) => e.retries },
    { key: "error", title: "结果说明", render: (e) => (!e.error || ["applied", "settled"].includes(e.state || "") ? null : <span className={phaseTone(e) === "danger" ? "adm-error" : "hh-muted"}>{e.error}</span>) },
    { key: "at", title: "更新时间", muted: true, render: (e) => fmtTime(e.at) },
  ];
  return (
    <>
      <Card padding="none" title="调用记录" subtitle={status} icon={<Activity />}>
        <Table
          columns={columns}
          rows={tasks}
          rowKey={(e) => e.taskId}
          minWidth={900}
          aria-label="调用记录"
          empty={
            <EmptyState
              size="sm"
              icon={<Activity />}
              title="还没有 AI 任务"
              reason={lock ? "云端 AI 关闭前没有产生过任务，关闭期间也不会有新任务。" : "用户在花花剪辑里确认 AI 任务后，这里会实时列出排队、执行、重试和结算进度。运行模式为「关闭」时不会产生任务。"}
              actions={<span className="hh-muted">{status}</span>}
            />
          }
        />
      </Card>
      <DeviceSync />
    </>
  );
}
