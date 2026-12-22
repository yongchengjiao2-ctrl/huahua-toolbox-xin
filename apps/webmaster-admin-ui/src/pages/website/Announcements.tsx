/* 公告：照搬旧版 app.js 第 4 节。GET/POST/DELETE webmaster/announcements；发布前预览确认 */
import { useCallback, useEffect, useState } from "react";
import { FilePlus2, Megaphone, PencilLine, Send, Trash2 } from "lucide-react";
import { Button, Card, Checkbox, Chip, Dialog, EmptyState, Input, Select, Textarea, useToast } from "@hh/ui";
import { request } from "@/api/client";
import { useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { useApp } from "@/store/app";

interface Ann {
  id: string;
  version?: number;
  title: string;
  marqueeText?: string;
  content: string;
  category?: string;
  level?: string;
  showOnWebsite?: boolean;
  popupOnBoot?: boolean;
  pinned?: boolean;
  actionLabel?: string;
  actionUrl?: string;
  author?: string;
  updatedAt?: string;
}
interface Form {
  id: string;
  title: string;
  category: string;
  level: string;
  marquee: string;
  content: string;
  actionLabel: string;
  actionUrl: string;
  showWeb: boolean;
  popup: boolean;
  pinned: boolean;
}
const BLANK: Form = { id: "", title: "", category: "version", level: "important", marquee: "", content: "", actionLabel: "", actionUrl: "", showWeb: true, popup: true, pinned: false };

/** 旧版 ANN_TEMPLATES，内容原样保留 */
const TEMPLATES: Record<string, { label: string } & Omit<Form, "id" | "pinned">> = {
  version: {
    label: "版本更新",
    title: "花花工具箱新版发布 · 剪辑与协同体验全面升级",
    category: "version",
    level: "important",
    marquee: "新版现已上线！支持软件内 SHA-256 校验一键升级，网页与桌面端权益实时同步。",
    content:
      "亲爱的创作者们：\n花花工具箱迎来了新一轮功能升级：\n1. 新增站长在线实时客服沟通与快捷工单回执；\n2. 优化 831 批量剧本下载与剪映草稿分集稳定性；\n3. 桌面端点击右上角菜单「检查更新」即可无损升级（保留全部本地作品与草稿）。",
    actionLabel: "查看更新日志",
    actionUrl: "#changelog",
    showWeb: true,
    popup: true,
  },
  maintenance: {
    label: "维护",
    title: "云端节点例行升级维护预告",
    category: "maintenance",
    level: "urgent",
    marquee: "今晚 02:00 - 02:30 进行云端服务平滑升级，桌面本机微内核离线创作不受影响。",
    content:
      "各位团队伙伴请注意：\n我们将于今日凌晨 02:00 - 02:30 进行云服务器性能优化与安全加固。\n• 维护期间云端充值与多人画布可能出现短暂闪断；\n• Windows 客户端「本机离线微内核」及已缓存的离线会员租约 100% 正常可用，请放心剪辑出片！",
    actionLabel: "了解双模架构",
    actionUrl: "#modes",
    showWeb: true,
    popup: true,
  },
  promo: {
    label: "活动",
    title: "限时充值加赠福利 · 充积分立享额外赠金",
    category: "promo",
    level: "important",
    marquee: "限时福利开启：开通专业会员或购买积分加油包，自动加赠额外积分与账户赠金！",
    content:
      "花花创作季福利开启：\n1. 活动期间在官网或客户端充值指定档位，立享额外赠送积分与赠金余额；\n2. 网页端与 Windows 桌面客户端共享同一份实时账单，一次充值全端通用；\n3. 团队批量采购欢迎点击「联系我们」直连站长获取专属折扣。",
    actionLabel: "前往会员与加赠",
    actionUrl: "#pricing",
    showWeb: true,
    popup: false,
  },
  notice: {
    label: "通知",
    title: "花花工具箱日常运营服务提示",
    category: "notice",
    level: "info",
    marquee: "遇到任何软件问题可随时点击右下角「在线客服」或提交「Bug 反馈」，站长实时跟进处理。",
    content:
      "感谢大家使用花花工具箱！\n如果您在日常短剧剪辑、配音或团队协作中有任何功能建议或遇到异常，欢迎通过「实时沟通」或「Bug 反馈中心」告诉我们，每一条反馈都会收到站长的跟进回执。",
    actionLabel: "",
    actionUrl: "",
    showWeb: true,
    popup: false,
  },
};
const CAT: Record<string, string> = { version: "版本更新", notice: "官方公告", promo: "限时活动", maintenance: "维护预告" };

const fromAnn = (a: Ann): Form => ({
  id: a.id || "",
  title: a.title || "",
  category: a.category || "notice",
  level: a.level || "important",
  marquee: a.marqueeText || "",
  content: a.content || "",
  actionLabel: a.actionLabel || "",
  actionUrl: a.actionUrl || "",
  showWeb: a.showOnWebsite !== false,
  popup: !!a.popupOnBoot,
  pinned: !!a.pinned,
});

export function Announcements({ focusId }: { focusId?: string }) {
  const toast = useToast();
  const loadBadges = useApp((s) => s.loadBadges);
  const [list, setList] = useState<Ann[] | null>(null);
  const [error, setError] = useState("");
  const [f, setF] = useState<Form>(BLANK);
  const [hint, setHint] = useState("新建模式");
  const [preview, setPreview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [previewErr, setPreviewErr] = useState("");
  const [confirmNode, ask] = useConfirm();

  const edit = (a?: Ann) => {
    if (!a) return;
    setF(fromAnn(a));
    setHint(`正在编辑 v${a.version || 1}（发布后自动递增版本号推动未读提醒）`);
  };
  const load = useCallback(async () => {
    try {
      const res = await request<{ announcements?: Ann[] }>("/api/v1/webmaster/announcements");
      const items = res.announcements || [];
      setList(items);
      setError("");
      return items;
    } catch (e) {
      setError((e as Error).message);
      return null;
    }
  }, []);
  useEffect(() => {
    load().then((items) => {
      if (!items) return;
      // 进入时编辑器为空：载入指定（总览待办）或最新一条
      const a = (focusId && items.find((x) => x.id === focusId)) || items[0];
      if (a) edit(a);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusId]);

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }));
  const useTpl = (k: string) => {
    const { label: _l, ...t } = TEMPLATES[k];
    void _l;
    setF({ ...t, id: "", pinned: f.pinned });
  };
  const publish = () => {
    if (!f.title.trim() || !f.content.trim()) return toast.show({ tone: "warning", title: "请填写标题和正文" });
    setPreviewErr("");
    setPreview(true);
  };
  const submit = async () => {
    setBusy(true);
    try {
      // 请求体字段与旧版 submitAnnouncement 相同
      const res = await request<{ announcements?: Ann[]; announcement?: Ann }>("/api/v1/webmaster/announcements", {
        json: {
          id: f.id.trim(),
          title: f.title.trim(),
          marqueeText: f.marquee.trim(),
          content: f.content.trim(),
          category: f.category,
          level: f.level,
          showOnWebsite: f.showWeb,
          popupOnBoot: f.popup,
          pinned: f.pinned,
          published: true,
          actionLabel: f.actionLabel.trim(),
          actionUrl: f.actionUrl.trim(),
        },
      });
      setList(res.announcements || []);
      if (res.announcement) edit(res.announcement);
      setPreview(false);
      toast.show({ tone: "success", title: "公告已发布" });
      loadBadges();
    } catch (e) {
      setPreviewErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const remove = async (a: Ann) => {
    if (!(await ask({ title: "删除这条历史公告？", body: a.title, confirm: "删除", tone: "danger" }))) return;
    try {
      const res = await request<{ announcements?: Ann[] }>("/api/v1/webmaster/announcements", { method: "DELETE", query: { id: a.id } });
      setList(res.announcements || []);
      toast.show({ tone: "success", title: "公告已删除" });
    } catch (e) {
      toast.show({ tone: "danger", title: "删除失败", description: (e as Error).message });
    }
  };

  const title = f.title.trim() || "公告标题预览";
  const content = f.content.trim() || "在这里输入公告正文，右侧将实时展示官网横幅与客户端弹窗效果…";
  const summary = f.marquee.trim() || content.replace(/\s+/g, " ").slice(0, 72);
  const previewNode = (
    <>
      <div className="u6-banner">
        {f.showWeb ? (
          <>
            <div>
              <Chip size="sm" tone="success">
                {CAT[f.category] || "公告"}
              </Chip>
              <b>{title}</b>
              <span className="hh-muted"> · {summary}</span>
            </div>
            <Chip size="sm" tone="info">
              {f.actionLabel.trim() || "查看全文 →"}
            </Chip>
          </>
        ) : (
          <span className="hh-muted">（当前未勾选「官网横幅」，仅在客户端通知中心生效）</span>
        )}
      </div>
      <div className="u6-modal-prev">
        <div className="u6-row">
          <Chip size="sm" tone={f.popup ? "success" : "neutral"}>
            {f.popup ? "下次启动主动弹窗" : "仅静默收入通知中心"}
          </Chip>
          <span className="hh-muted">发布人：站长</span>
        </div>
        <h4>{title}</h4>
        <div className="u6-prewrap">{content}</div>
      </div>
    </>
  );

  return (
    <div className="u6-split">
      <Card
        padding="md"
        title="编辑公告"
        icon={<Megaphone />}
        subtitle={hint}
        actions={
          <Button
            size="sm"
            variant="ghost"
            icon={<FilePlus2 />}
            onClick={() => {
              setF(BLANK);
              setHint("新建模式");
            }}
          >
            新建
          </Button>
        }
      >
        <div className="u6-tpl" aria-label="模板">
          {Object.entries(TEMPLATES).map(([k, t]) => (
            <button key={k} type="button" className="u6-canned__chip" onClick={() => useTpl(k)}>
              {t.label}
            </button>
          ))}
        </div>
        <div className="u6-form2">
          <label className="u6-field is-wide">
            <span>标题</span>
            <Input maxLength={160} value={f.title} onChange={(e) => set("title", e.target.value)} />
          </label>
          <label className="u6-field">
            <span>类型</span>
            <Select
              value={f.category}
              onChange={(v) => set("category", v)}
              options={[
                { value: "version", label: "版本发布" },
                { value: "notice", label: "通知" },
                { value: "promo", label: "活动" },
                { value: "maintenance", label: "维护" },
              ]}
            />
          </label>
          <label className="u6-field">
            <span>级别</span>
            <Select
              value={f.level}
              onChange={(v) => set("level", v)}
              options={[
                { value: "important", label: "重要" },
                { value: "urgent", label: "紧急" },
                { value: "info", label: "普通" },
              ]}
            />
          </label>
          <label className="u6-field is-wide">
            <span>一句话摘要（可空）</span>
            <Input maxLength={480} value={f.marquee} onChange={(e) => set("marquee", e.target.value)} />
          </label>
          <label className="u6-field is-wide">
            <span>正文</span>
            <Textarea rows={6} value={f.content} onChange={(e) => set("content", e.target.value)} />
          </label>
          <label className="u6-field">
            <span>按钮文字（可空）</span>
            <Input maxLength={32} value={f.actionLabel} onChange={(e) => set("actionLabel", e.target.value)} />
          </label>
          <label className="u6-field">
            <span>按钮链接（可空）</span>
            <Input value={f.actionUrl} onChange={(e) => set("actionUrl", e.target.value)} />
          </label>
        </div>
        <div className="u6-row">
          <Checkbox checked={f.showWeb} onChange={(v) => set("showWeb", v)} label="官网横幅" />
          <Checkbox checked={f.popup} onChange={(v) => set("popup", v)} label="客户端弹窗" />
          <Checkbox checked={f.pinned} onChange={(v) => set("pinned", v)} label="置顶" />
        </div>
        <div className="u6-row u6-mt">
          <Button variant="primary" icon={<Send />} onClick={publish}>
            发布预览
          </Button>
        </div>
      </Card>
      <div className="u6-stack">
        <Card padding="md" title="预览">
          {previewNode}
        </Card>
        <Card padding="none" title="历史公告">
          <div className="u6-items">
            {error ? (
              <p className="adm-error u6-pad">读取失败：{error}</p>
            ) : list === null ? (
              <p className="hh-muted u6-pad">正在读取…</p>
            ) : list.length === 0 ? (
              <EmptyState size="sm" icon={<Megaphone />} title="还没有发布过公告" reason="在左侧选一个模板或直接填写，发布后会出现在这里。" actions={<Button size="sm" variant="secondary" onClick={() => useTpl("notice")}>用「通知」模板起草</Button>} />
            ) : (
              list.map((a) => (
                <article key={a.id} className="u6-item u6-item--row">
                  <div>
                    <div className="u6-item__chips">
                      <Chip size="sm" tone="info">
                        v{a.version}
                      </Chip>
                      {a.pinned && (
                        <Chip size="sm" tone="warning">
                          置顶
                        </Chip>
                      )}
                      {a.showOnWebsite && (
                        <Chip size="sm" tone="success">
                          官网
                        </Chip>
                      )}
                      {a.popupOnBoot && <Chip size="sm">客户端弹窗</Chip>}
                      <b>{a.title}</b>
                    </div>
                    <small>
                      {fmtTime(a.updatedAt)} · 发布人：{a.author || "站长"}
                    </small>
                  </div>
                  <div className="u6-row">
                    <Button size="sm" variant="ghost" icon={<PencilLine />} onClick={() => edit(a)}>
                      载入编辑
                    </Button>
                    <Button size="sm" variant="ghost" icon={<Trash2 />} onClick={() => remove(a)}>
                      删除
                    </Button>
                  </div>
                </article>
              ))
            )}
          </div>
        </Card>
      </div>
      <Dialog
        open={preview}
        onClose={() => !busy && setPreview(false)}
        title="公告发布预览"
        description="确认后将按所选渠道发布公告。"
        width={560}
        footer={
          <>
            {previewErr && <span className="adm-error u6-grow">{previewErr}</span>}
            <Button variant="ghost" onClick={() => setPreview(false)} disabled={busy}>
              取消
            </Button>
            <Button variant="primary" onClick={submit} loading={busy}>
              确认发布
            </Button>
          </>
        }
      >
        {previewNode}
      </Dialog>
      {confirmNode}
    </div>
  );
}
