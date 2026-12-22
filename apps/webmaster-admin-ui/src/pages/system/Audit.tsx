/* 管理员与审计：旧版没有界面，后端已有 webmaster/audit（分页）、audit/export（JSON 导出）、webmaster/roles（查询 / 分配岗位）。只读与分配，均仅站长 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { Download, RefreshCw, ScrollText, UserCog } from "lucide-react";
import { Button, Card, Chip, EmptyState, Select, Table, useToast, type Column } from "@hh/ui";
import { buildUrl, request, session } from "@/api/client";
import { ROLE_LABEL } from "@/access";
import { useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { displayName, useApp } from "@/store/app";

interface Entry {
  id: number;
  occurredAt: string;
  actorId: string;
  role: string;
  action: string;
  reason: string;
  httpStatus: number;
  diff: Record<string, string | number | boolean>;
}
const REASON: Record<string, string> = {
  access: "访问",
  support: "客服处理",
  billing: "财务处理",
  correction: "更正",
  configuration: "配置",
  publishing: "发布",
  maintenance: "站长维护",
  legacy: "旧客户端",
  permission_denied: "无权限被拒",
  invalid_reason: "缺少原因被拒",
  audit_export: "导出审计",
  onboarding: "入职",
  reassignment: "调岗",
  offboarding: "离职",
};
const DIFF: Record<string, string> = { targetId: "对象", ledgerId: "流水", orderId: "订单", before: "原", after: "新", deltaMicros: "积分(微)", refundFen: "退款(分)", receivedFen: "实收(分)", pointsDelta: "积分", bonusFenDelta: "赠金(分)", monthGranted: "赠送会员", replay: "重放", redacted: "已脱敏" };

export function Audit() {
  return (
    <>
      <Roles />
      <AuditLog />
    </>
  );
}

function AuditLog() {
  const toast = useToast();
  const { users, loadUsers } = useApp();
  const [page, setPage] = useState(1);
  const [data, setData] = useState<{ items: Entry[]; total: number; pageSize: number } | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(async (p: number) => {
    try {
      const r = await request<{ items: Entry[]; total: number; pageSize: number }>("/api/v1/webmaster/audit", { query: { page: p, pageSize: 20 } });
      setData({ ...r, items: r.items || [] });
      setPage(p);
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load(1);
    loadUsers().catch(() => undefined);
  }, [load, loadUsers]);
  const names = useMemo(() => new Map((users || []).map((u) => [u.id, displayName(u)])), [users]);
  const exportJson = async () => {
    try {
      const res = await fetch(buildUrl("/api/v1/webmaster/audit/export", { page: 1, pageSize: 100 }), { headers: { Authorization: "Bearer " + session.token }, cache: "no-store" });
      if (!res.ok) throw new Error("导出失败（" + res.status + "）");
      const blob = await res.blob();
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = "admin-audit.json";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 2000);
    } catch (e) {
      toast.show({ tone: "danger", title: "导出失败", description: (e as Error).message });
    }
  };
  const columns: Column<Entry>[] = [
    { key: "at", title: "时间", muted: true, render: (e) => fmtTime(e.occurredAt) },
    {
      key: "actor",
      title: "操作人",
      render: (e) => (
        <>
          <b>{names.get(e.actorId) || e.actorId}</b>
          <small className="u6-sub">{ROLE_LABEL[e.role as keyof typeof ROLE_LABEL] || e.role}</small>
        </>
      ),
    },
    { key: "action", title: "动作", mono: true, render: (e) => e.action },
    { key: "reason", title: "原因", render: (e) => REASON[e.reason] || e.reason },
    {
      key: "status",
      title: "结果",
      render: (e) => (
        <Chip size="sm" dot tone={e.httpStatus >= 200 && e.httpStatus < 300 ? "success" : e.httpStatus === 0 ? "warning" : "danger"}>
          {e.httpStatus || "未完成"}
        </Chip>
      ),
    },
    {
      key: "diff",
      title: "变更摘要",
      render: (e) =>
        Object.entries(e.diff || {})
          .filter(([, v]) => v !== "" && v !== false)
          .map(([k, v]) => (DIFF[k] || k) + (v === true ? "" : " " + v))
          .join(" · ") || "无",
    },
  ];
  const pages = data ? Math.max(1, Math.ceil(data.total / (data.pageSize || 20))) : 1;
  return (
    <Card
      padding="none"
      title="审计记录"
      icon={<ScrollText />}
      subtitle={data ? `共 ${data.total} 条 · 后台的写操作与越权访问都会记一条，金额只记服务端核算值，不记备注与凭证` : "读取中…"}
      actions={
        <>
          <Button size="sm" variant="ghost" icon={<Download />} onClick={exportJson}>
            导出 JSON
          </Button>
          <Button size="sm" variant="secondary" icon={<RefreshCw />} onClick={() => load(page)}>
            刷新
          </Button>
        </>
      }
    >
      <Table
        columns={columns}
        rows={data?.items || []}
        rowKey={(e) => String(e.id)}
        minWidth={860}
        loading={!data && !err}
        aria-label="审计记录"
        empty={<EmptyState size="sm" icon={<ScrollText />} title={err ? "审计记录读取失败" : "还没有审计记录"} reason={err || "岗位账号访问后台、任何账号做写操作后，这里会逐条记录。"} actions={<Button size="sm" variant="secondary" onClick={() => load(1)}>重新读取</Button>} />}
      />
      <div className="adm-pager">
        <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => load(page - 1)}>
          上一页
        </Button>
        <span>
          {page} / {pages}
        </span>
        <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => load(page + 1)}>
          下一页
        </Button>
      </div>
    </Card>
  );
}

function Roles() {
  const toast = useToast();
  const { users, loadUsers } = useApp();
  const [confirmNode, ask] = useConfirm();
  const [uid, setUid] = useState("");
  const [current, setCurrent] = useState<string | null>(null);
  const [role, setRole] = useState("none");
  const [reason, setReason] = useState("onboarding");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    loadUsers().catch(() => undefined);
  }, [loadUsers]);
  const members = (users || []).filter((u) => u.tier !== "admin");
  const query = async (id: string) => {
    setUid(id);
    setCurrent(null);
    if (!id) return;
    try {
      const r = await request<{ role: string }>("/api/v1/webmaster/roles", { query: { userId: id } });
      setCurrent(r.role || "none");
      setRole(r.role || "none");
    } catch (e) {
      setCurrent("");
      toast.show({ tone: "danger", title: "岗位读取失败", description: (e as Error).message });
    }
  };
  const save = async () => {
    const u = members.find((x) => x.id === uid);
    if (!u) return;
    const label = role === "none" ? "撤销岗位" : ROLE_LABEL[role as keyof typeof ROLE_LABEL] + "岗位";
    if (!(await ask({ title: `把 @${u.username} 设为「${label}」？`, body: "岗位决定这个账号能进入后台的哪些页面；撤销后该账号无法登录后台。变更会写入审计记录。", confirm: "确认分配", tone: role === "none" ? "danger" : "primary" }))) return;
    setBusy(true);
    try {
      await request("/api/v1/webmaster/roles", { method: "PUT", json: { userId: uid, role, reason } });
      toast.show({ tone: "success", title: "岗位已更新" });
      setCurrent(role);
    } catch (e) {
      toast.show({ tone: "danger", title: "分配失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card padding="md" title="岗位分配" icon={<UserCog />} subtitle="给普通账号开通客服、财务、内容、发布或 AI 岗位；站长账号固定拥有全部权限">
      <div className="u6-form3">
        <label className="u6-field">
          <span>账号</span>
          <Select value={uid} onChange={query} placeholder={members.length ? "选择一个普通账号" : "还没有普通账号"} options={members.map((u) => ({ value: u.id, label: `${displayName(u)} · @${u.username}` }))} />
        </label>
        <label className="u6-field">
          <span>岗位{current !== null && uid ? `（当前：${current === "none" || !current ? "未分配" : ROLE_LABEL[current as keyof typeof ROLE_LABEL] || current}）` : ""}</span>
          <Select value={role} onChange={setRole} options={[...(["support", "finance", "content", "release", "ai"] as const).map((r) => ({ value: r, label: ROLE_LABEL[r] })), { value: "none", label: "撤销岗位" }]} />
        </label>
        <label className="u6-field">
          <span>变更原因</span>
          <Select
            value={reason}
            onChange={setReason}
            options={["onboarding", "reassignment", "offboarding", "correction"].map((r) => ({ value: r, label: REASON[r] }))}
          />
        </label>
      </div>
      <Button variant="primary" onClick={save} loading={busy} disabled={!uid || current === null || current === role}>
        保存岗位
      </Button>
      {confirmNode}
    </Card>
  );
}
