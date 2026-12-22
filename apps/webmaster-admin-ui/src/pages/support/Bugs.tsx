/* Bug 反馈：照搬旧版 app.js 第 7 节。GET webmaster/bugs；回复 POST {reportId, status, reply} */
import { useCallback, useEffect, useRef, useState } from "react";
import { Bug, CheckCircle2, Hourglass, ListChecks, RefreshCw, Reply } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, SearchInput, Seg, Select, Stat, useToast } from "@hh/ui";
import { request, session } from "@/api/client";
import { mediaUrl, useLightbox } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useApp } from "@/store/app";
import { surfaceLabel } from "./Chat";
import { onSupportEvent } from "./socket";

interface BugReport {
  id: string;
  title: string;
  module?: string;
  steps?: string;
  status: string;
  statusLabel?: string;
  severity?: string;
  authorName?: string;
  authorUsername?: string;
  contactWay?: string;
  clientSurface?: string;
  createdAt?: string;
  diagSummary?: string;
  adminReply?: string;
  screenshots?: (string | { url: string })[];
}
interface Counts {
  total: number;
  open: number;
  inProgress: number;
  fixed: number;
}
const SEV: Record<string, string> = { critical: "严重", high: "重要", low: "建议", normal: "一般" };
const STATUS_TONE = (s: string) => (s === "fixed" ? "success" : s === "in_progress" ? "info" : s === "closed" ? "neutral" : "warning");
const STATUS_LABEL: Record<string, string> = { open: "待处理", in_progress: "处理中", fixed: "已修复", closed: "已归档" };

export function Bugs({ focusId }: { focusId?: string }) {
  const loadBadges = useApp((s) => s.loadBadges);
  const toast = useToast();
  const [list, setList] = useState<BugReport[] | null>(null);
  const [counts, setCounts] = useState<Counts>({ total: 0, open: 0, inProgress: 0, fixed: 0 });
  const [filter, setFilter] = useState("");
  const [kw, setKw] = useState("");
  const [error, setError] = useState("");
  const [lightbox, openImage] = useLightbox();

  const load = useCallback(async () => {
    try {
      const res = await request<{ reports?: BugReport[] | null; counts?: Counts }>("/api/v1/webmaster/bugs");
      setList(res.reports || []);
      setCounts(res.counts || { total: 0, open: 0, inProgress: 0, fixed: 0 });
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  useEffect(() => onSupportEvent((e) => e.type === "bug.created" && load()), [load]);

  // 从用户抽屉跳来：清空筛选并定位到这条反馈的回复框
  useEffect(() => {
    if (!focusId || !list) return;
    setFilter("");
    setKw("");
    requestAnimationFrame(() => {
      const el = document.getElementById("bugRp_" + focusId) as HTMLInputElement | null;
      if (!el) return toast.show({ tone: "warning", title: "未找到对应记录，请刷新" });
      el.scrollIntoView({ block: "center" });
      el.focus({ preventScroll: true });
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusId, !!list]);

  const q = kw.trim().toLowerCase();
  const shown = (list || []).filter((b) => (!filter || b.status === filter) && (!q || `${b.title} ${b.module} ${b.steps} ${b.authorName} ${b.diagSummary || ""}`.toLowerCase().includes(q)));

  return (
    <>
      <div className="adm-kpis u6-kpis">
        <Stat size="sm" icon={<Bug />} tone={counts.open ? "warning" : "neutral"} valueTone={counts.open ? "warning" : undefined} label="待处理 Bug" value={counts.open} />
        <Stat size="sm" icon={<Hourglass />} tone="info" label="处理跟进中" value={counts.inProgress} />
        <Stat size="sm" icon={<CheckCircle2 />} tone="success" label="已修复归档" value={counts.fixed} />
        <Stat size="sm" icon={<ListChecks />} tone="neutral" label="累计反馈总数" value={counts.total} />
      </div>
      <Card padding="none">
        <div className="adm-toolbar">
          <div className="adm-scrollx">
            <Seg
              aria-label="Bug 状态"
              value={filter}
              onChange={setFilter}
              options={[
                { value: "", label: "全部" },
                { value: "open", label: "待处理", count: counts.open },
                { value: "in_progress", label: "处理中", count: counts.inProgress },
                { value: "fixed", label: "已修复", count: counts.fixed },
              ]}
            />
          </div>
          <SearchInput className="adm-toolbar__search" value={kw} onChange={setKw} placeholder="搜索标题、模块、步骤、作者或诊断摘要" aria-label="搜索 Bug" />
          <Button variant="secondary" icon={<RefreshCw />} onClick={load}>
            刷新反馈
          </Button>
        </div>
        <div className="u6-items">
          {error ? (
            <p className="adm-error u6-pad">读取失败：{error}</p>
          ) : list === null ? (
            <p className="hh-muted u6-pad">正在读取反馈…</p>
          ) : shown.length === 0 ? (
            <EmptyState
              icon={<Bug />}
              title={list.length ? "没有符合条件的反馈" : "还没有 Bug 反馈"}
              reason={list.length ? "换一个状态，或清空搜索再看。" : "用户在客户端「Bug 反馈」提交后会出现在这里，同时实时提醒。"}
              actions={
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setFilter("");
                    setKw("");
                  }}
                >
                  查看全部
                </Button>
              }
            />
          ) : (
            shown.map((b) => <BugItem key={b.id} b={b} onImage={openImage} onSaved={() => Promise.all([load(), loadBadges()])} />)
          )}
        </div>
      </Card>
      {lightbox}
    </>
  );
}

function BugItem({ b, onImage, onSaved }: { b: BugReport; onImage: (src: string) => void; onSaved: () => Promise<unknown> }) {
  const toast = useToast();
  // 与旧版 select 的默认选中项相同：处理中 → 处理中；已归档 → 已归档；其他 → 已修复
  const [status, setStatus] = useState(b.status === "in_progress" ? "in_progress" : b.status === "closed" ? "closed" : "fixed");
  const [reply, setReply] = useState(b.adminReply || "");
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const token = session.token;
  const save = async () => {
    const text = reply.trim();
    if (!text) {
      toast.show({ tone: "warning", title: "请写一句回复" });
      return input.current?.focus();
    }
    setBusy(true);
    try {
      await request("/api/v1/webmaster/bugs", { json: { reportId: b.id, status, reply: text } });
      toast.show({ tone: "success", title: "已回复，用户会收到通知" });
      await onSaved();
    } catch (e) {
      toast.show({ tone: "danger", title: "回复失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <article className="u6-item">
      <header className="u6-item__head">
        <div className="u6-item__chips">
          <Chip size="sm" tone={STATUS_TONE(b.status)} dot>
            {b.statusLabel || STATUS_LABEL[b.status] || b.status}
          </Chip>
          <Chip size="sm">{SEV[b.severity || ""] || "一般"}</Chip>
          <Chip size="sm" tone="info">
            {b.module || "综合"}
          </Chip>
          <b>{b.title}</b>
        </div>
        <small>
          {b.authorName || b.authorUsername || "用户"}
          {b.contactWay ? `（${b.contactWay}）` : ""} · {surfaceLabel(b.clientSurface)} · {fmtTime(b.createdAt)}
        </small>
      </header>
      {b.steps && <p className="u6-item__body">{b.steps}</p>}
      {b.diagSummary && <p className="u6-diag">{b.diagSummary}</p>}
      {!!b.screenshots?.length && (
        <div className="u6-shots">
          {b.screenshots.map((sh, i) => {
            const u = mediaUrl(typeof sh === "string" ? sh : sh.url, token, session.apiBase);
            return (
              <button key={i} type="button" onClick={() => onImage(u)} aria-label={`查看截图 ${i + 1}`}>
                <img src={u} alt="Bug 截图" />
              </button>
            );
          })}
        </div>
      )}
      <div className="u6-reply">
        <Select
          size="sm"
          aria-label="处理状态"
          value={status}
          onChange={setStatus}
          options={[
            { value: "in_progress", label: "处理中" },
            { value: "fixed", label: "已修复" },
            { value: "closed", label: "已归档" },
          ]}
        />
        <Input ref={input} id={"bugRp_" + b.id} size="sm" value={reply} onChange={(e) => setReply(e.target.value)} placeholder="回复用户（会通知到用户）" aria-label="回复用户" />
        <Button size="sm" variant="secondary" icon={<Reply />} onClick={save} loading={busy}>
          回复
        </Button>
      </div>
    </article>
  );
}
