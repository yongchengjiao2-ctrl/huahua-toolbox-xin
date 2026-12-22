/* 联系我们：照搬旧版 app.js 第 8 节。留言 GET contact/tickets?status=，回复 POST {ticketId, status, reply}；
 * 对外联系方式 GET/PUT contact/config。客服岗位看不到资料表单，内容岗位看不到留言（与旧版 applyAccess 相同） */
import { useCallback, useEffect, useState } from "react";
import { Mail, Reply, Save } from "lucide-react";
import { Button, Card, Chip, EmptyState, Input, Seg, Select, Textarea, useToast } from "@hh/ui";
import { request } from "@/api/client";
import { canSee } from "@/access";
import { fmtTime } from "@/lib/format";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";
import { onSupportEvent } from "./socket";

interface Ticket {
  id: string;
  status: string;
  category: string;
  subject: string;
  content: string;
  authorName: string;
  contactWay: string;
  createdAt: string;
  adminReply?: string;
}
const CAT: Record<string, string> = { support: "产品咨询", business: "商务合作", billing: "充值账单", custom: "定制开发", other: "其他留言" };

/** 对外联系方式字段：键名与旧版 saveContactConfig 的请求体一致 */
const FIELDS: { key: string; label: string; more?: boolean; area?: boolean; lines?: boolean }[] = [
  { key: "supportWeChat", label: "客服微信" },
  { key: "officialQqGroup", label: "QQ 群" },
  { key: "supportEmail", label: "客服邮箱" },
  { key: "businessEmail", label: "商务邮箱" },
  { key: "workingHours", label: "服务时间" },
  { key: "wechatQrUrl", label: "微信二维码图片地址" },
  { key: "brandTitle", label: "标题", more: true },
  { key: "supportWeChatNote", label: "加微信备注提示", more: true },
  { key: "hotline", label: "客服专线", more: true },
  { key: "companyName", label: "主体 / 备案", more: true },
  { key: "welcomeText", label: "联系页说明", more: true, area: true },
  { key: "autoWelcomeMessage", label: "在线客服欢迎语", more: true, area: true },
  { key: "quickQuestions", label: "用户快捷提问（每行一条）", more: true, area: true, lines: true },
  { key: "cannedReplies", label: "我的快捷回复（每行一条）", more: true, area: true, lines: true },
];

export function Contact({ focusId }: { focusId?: string }) {
  const role = useAuth((s) => s.role);
  const tickets = canSee(role, "support", "tickets");
  const profile = canSee(role, "support", "profile");
  return (
    <div className={tickets && profile ? "u6-split" : ""}>
      {tickets && <Tickets focusId={focusId} />}
      {profile && <Profile />}
    </div>
  );
}

function Tickets({ focusId }: { focusId?: string }) {
  const loadBadges = useApp((s) => s.loadBadges);
  const toast = useToast();
  const [filter, setFilter] = useState("all");
  const [list, setList] = useState<Ticket[] | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(async (status = filter) => {
    try {
      const res = await request<{ tickets?: Ticket[] }>("/api/v1/webmaster/contact/tickets", { query: { status } });
      setList(res.tickets || []);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [filter]);
  useEffect(() => {
    load(focusId ? "all" : filter);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => onSupportEvent((e) => e.type === "contact.ticket_created" && load()), [load]);
  useEffect(() => {
    if (!focusId || !list) return;
    requestAnimationFrame(() => {
      const el = document.getElementById("tktRp_" + focusId) as HTMLInputElement | null;
      if (!el) return toast.show({ tone: "warning", title: "未找到对应记录，请刷新" });
      el.scrollIntoView({ block: "center" });
      el.focus({ preventScroll: true });
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusId, !!list]);

  return (
    <Card
      padding="none"
      title="留言"
      actions={
        <div className="adm-scrollx">
          <Seg
            size="sm"
            aria-label="留言筛选"
            value={filter}
            onChange={(v) => {
              setFilter(v);
              load(v);
            }}
            options={[
              { value: "all", label: "全部" },
              { value: "open", label: "待跟进" },
              { value: "resolved", label: "已办结" },
            ]}
          />
        </div>
      }
    >
      <div className="u6-items">
        {error ? (
          <p className="adm-error u6-pad">读取失败：{error}</p>
        ) : list === null ? (
          <p className="hh-muted u6-pad">正在读取留言…</p>
        ) : list.length === 0 ? (
          <EmptyState
            icon={<Mail />}
            title={filter === "all" ? "还没有留言" : "这个状态下没有留言"}
            reason={filter === "all" ? "用户在官网「联系我们」提交后会出现在这里，并实时提醒。" : "切到「全部」查看所有留言。"}
            actions={
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setFilter("all");
                  load("all");
                }}
              >
                查看全部
              </Button>
            }
          />
        ) : (
          list.map((t) => <TicketItem key={t.id} t={t} onSaved={() => Promise.all([load(), loadBadges()])} />)
        )}
      </div>
    </Card>
  );
}

function TicketItem({ t, onSaved }: { t: Ticket; onSaved: () => Promise<unknown> }) {
  const toast = useToast();
  const [status, setStatus] = useState(t.status === "in_progress" ? "in_progress" : "resolved");
  const [reply, setReply] = useState(t.adminReply || "");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (!reply.trim()) return toast.show({ tone: "warning", title: "请写一句回复" });
    setBusy(true);
    try {
      await request("/api/v1/webmaster/contact/tickets", { json: { ticketId: t.id, status, reply: reply.trim() } });
      toast.show({ tone: "success", title: "已保存" });
      await onSaved();
    } catch (e) {
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <article className="u6-item">
      <header className="u6-item__head">
        <div className="u6-item__chips">
          <Chip size="sm" dot tone={t.status === "resolved" ? "success" : "warning"}>
            {t.status === "resolved" ? "已办结" : "待跟进"}
          </Chip>
          <Chip size="sm" tone="info">
            {CAT[t.category] || t.category}
          </Chip>
          <b>{t.subject}</b>
        </div>
        <small>
          {t.authorName} · 联系方式：<b>{t.contactWay}</b> · {fmtTime(t.createdAt)}
        </small>
      </header>
      <p className="u6-item__body">{t.content}</p>
      <div className="u6-reply">
        <Select
          size="sm"
          aria-label="跟进状态"
          value={status}
          onChange={setStatus}
          options={[
            { value: "in_progress", label: "跟进中" },
            { value: "resolved", label: "已办结" },
          ]}
        />
        <Input id={"tktRp_" + t.id} size="sm" value={reply} onChange={(e) => setReply(e.target.value)} placeholder="回复" aria-label="回复" />
        <Button size="sm" variant="secondary" icon={<Reply />} onClick={save} loading={busy}>
          保存
        </Button>
      </div>
    </article>
  );
}

function Profile() {
  const toast = useToast();
  const loadBadges = useApp((s) => s.loadBadges);
  const [form, setForm] = useState<Record<string, string> | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [more, setMore] = useState(false);
  useEffect(() => {
    request<{ config?: Record<string, unknown> }>("/api/v1/webmaster/contact/config")
      .then((res) => {
        const c = res.config || {};
        setForm(Object.fromEntries(FIELDS.map((f) => [f.key, f.lines ? ((c[f.key] as string[]) || []).join("\n") : ((c[f.key] as string) || "")])));
      })
      .catch((e) => setError((e as Error).message));
  }, []);
  const save = async () => {
    if (!form) return;
    setBusy(true);
    const lines = (v: string) => v.split("\n").map((s) => s.trim()).filter(Boolean);
    // 字段顺序与旧版 saveContactConfig 相同
    const order = ["brandTitle", "workingHours", "welcomeText", "supportWeChat", "supportWeChatNote", "wechatQrUrl", "officialQqGroup", "supportEmail", "businessEmail", "hotline", "companyName", "autoWelcomeMessage", "quickQuestions", "cannedReplies"];
    const json = Object.fromEntries(order.map((k) => [k, FIELDS.find((f) => f.key === k)?.lines ? lines(form[k]) : form[k].trim()]));
    try {
      await request("/api/v1/webmaster/contact/config", { method: "PUT", json });
      toast.show({ tone: "success", title: "已保存", description: "快捷回复已同步到用户沟通台。" });
      loadBadges();
    } catch (e) {
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  const field = (f: (typeof FIELDS)[number]) => (
    <label key={f.key} className={"u6-field" + (f.area ? " is-wide" : "")}>
      <span>{f.label}</span>
      {f.area ? (
        <Textarea rows={f.lines ? 3 : 2} value={form![f.key]} onChange={(e) => setForm({ ...form!, [f.key]: e.target.value })} />
      ) : (
        <Input value={form![f.key]} onChange={(e) => setForm({ ...form!, [f.key]: e.target.value })} />
      )}
    </label>
  );
  return (
    <Card
      padding="md"
      title="对外联系方式"
      subtitle="官网「联系我们」与在线客服读取这些内容"
      actions={
        <Button variant="primary" icon={<Save />} onClick={save} loading={busy} disabled={!form}>
          保存
        </Button>
      }
    >
      {error ? (
        <p className="adm-error">读取失败：{error}</p>
      ) : !form ? (
        <p className="hh-muted">正在读取…</p>
      ) : (
        <>
          <div className="u6-form2">{FIELDS.filter((f) => !f.more).map(field)}</div>
          <button type="button" className="u6-more" aria-expanded={more} onClick={() => setMore(!more)}>
            {more ? "收起" : "更多（标题、话术、欢迎语）"}
          </button>
          {more && <div className="u6-form2">{FIELDS.filter((f) => f.more).map(field)}</div>}
        </>
      )}
    </Card>
  );
}
