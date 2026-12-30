import { featureName } from "@/lib/features";
import { useEffect, useState } from "react";
import { Activity, Trash2 } from "lucide-react";
import { Button, Card, Field, Input, Chip, EmptyState, Table, useToast, type Column } from "@hh/ui";
import { ApiError, request } from "@/api/client";
import { useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useConfirm, useSubTab } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { DeviceSync } from "./DeviceSync";
import { SharedModels } from "../canvas/Canvas";

const TABS = [
  { value: "channels", label: "渠道与模型" },
  { value: "calls", label: "调用记录" },
];

export function ChannelsPage() {
  const t = useSubTab("channels", TABS);
  const owner = useAuth(s => s.role === "super");
  return (
    <div className="adm-page hc7">
      <PageHeader title="渠道、模型与成本" subtitle="花花剪辑与花花画布共用渠道和默认文本模型，使用权限由 AI 运行模式控制"
        actions={<SubTabs label="渠道分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {!t.allowed || (!owner && t.current !== "calls") ? <NoAccess page="channels" sub={t.current} label={TABS.find(x => x.value === t.current)?.label || "渠道"} />
        : t.current === "calls" ? <Calls /> : <><SharedModels /><HistoricalChannels /><SpeechSource /></>}
    </div>
  );
}

interface ArchivedChannel { id: string; name: string; baseUrl: string; rev: number; models?: { id: string }[] }

function HistoricalChannels() {
  const [list, setList] = useState<ArchivedChannel[]>([]);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const [dialog, ask] = useConfirm();
  const toast = useToast();
  useEffect(() => {
    const controller = new AbortController();
    request<{items?: ArchivedChannel[]; readOnly?: boolean}>("/api/v1/cut/admin/channels", { signal: controller.signal })
      .then(data => { if (data.readOnly) setList(data.items || []); })
      .catch(() => { if (!controller.signal.aborted) setErr("暂时无法读取历史渠道，请刷新后重试。"); });
    return () => controller.abort();
  }, []);
  async function remove(c: ArchivedChannel) {
    if (!await ask({ title: `删除历史渠道「${c.name}」？`, body: `将永久删除 ${c.baseUrl} 的历史渠道记录和对应密钥。共享渠道不受影响。`, confirm: "删除", tone: "danger" })) return;
    setBusy(c.id); setErr("");
    try {
      await request("/api/v1/cut/admin/archived-channel", {json:{channelId:c.id,rev:c.rev}});
      setList(prev => prev.filter(row => row.id !== c.id));
      toast.show({tone:"success",title:"已删除历史渠道"});
    } catch(e) { setErr((e as Error).message); }
    finally { setBusy(""); }
  }
  if (!list.length && !err) return null;
  return <Card title="历史渠道" subtitle="以下剪辑配置已停用，不参与画布或对话改片。仍有方案引用的渠道会保留。">
    {dialog}
    {err && <p role="alert" className="hc7-sync__err">{err}</p>}
    {list.map(c => <div className="hc7-history" key={c.id}>
      <div className="hc7-model"><span className="hc7-model__name">{c.name}</span><span className="hc7-model__key">{c.baseUrl}</span></div>
      <span className="hh-muted">{c.models?.map(m => m.id).join(" · ") || "未绑定模型"}</span>
      <Button size="sm" variant="ghost" className="hc7-delete" icon={<Trash2 />} aria-label={`删除历史渠道 ${c.name}`}
        loading={busy===c.id} disabled={!!busy} onClick={()=>remove(c)}>删除渠道</Button>
    </div>)}
  </Card>;
}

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
              reason={lock ? "暂无历史任务，当前对话改片不会生成计费任务。" : "用户在花花剪辑里确认 AI 任务后，这里会实时列出排队、执行、重试和结算进度。运行模式为「关闭」时不会产生任务。"}
              actions={<span className="hh-muted">{status}</span>}
            />
          }
        />
      </Card>
      <DeviceSync />
    </>
  );
}
