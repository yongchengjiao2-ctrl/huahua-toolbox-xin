/* UI-06 共用小件：确认弹窗、页内分栏、无权限卡、大图预览、键值行。只用 @hh/ui 组件和 --hh-* 令牌 */
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Lock, X } from "lucide-react";
import { Button, Card, Checkbox, Dialog, EmptyState, Seg, Textarea } from "@hh/ui";
import { canSee, rolesFor } from "@/access";
import type { PageKey } from "@/nav";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

/* ---------------- 确认弹窗：取代旧版 window.confirm / prompt ---------------- */
export interface ConfirmOptions {
  title: ReactNode;
  body?: ReactNode;
  /** 确认按钮文字，默认「确认」 */
  confirm?: string;
  /** danger：删除、撤回类；primary：本面板唯一的提交 */
  tone?: "primary" | "danger" | "secondary";
  /** 必须先勾选这句话才能确认（如切到正式运营） */
  consent?: string;
  /** 需要填写说明（取代旧版 prompt），返回填写的文字 */
  input?: { label: string; maxLength?: number; required?: boolean; placeholder?: string };
}
type Pending = ConfirmOptions & { resolve: (v: string | false) => void };

/** 用法：const [confirmNode, ask] = useConfirm(); if (!(await ask({...}))) return; */
export function useConfirm(): [ReactNode, (o: ConfirmOptions) => Promise<string | false>] {
  const [p, setP] = useState<Pending | null>(null);
  const [agreed, setAgreed] = useState(false);
  const [text, setText] = useState("");
  const ask = useCallback(
    (o: ConfirmOptions) =>
      new Promise<string | false>((resolve) => {
        setAgreed(false);
        setText("");
        setP({ ...o, resolve });
      }),
    [],
  );
  const close = (v: string | false) => {
    p?.resolve(v);
    setP(null);
  };
  const blocked = (!!p?.consent && !agreed) || (!!p?.input?.required && !text.trim());
  const node = (
    <Dialog
      open={!!p}
      onClose={() => close(false)}
      title={p?.title}
      width={480}
      footer={
        <>
          <Button variant="ghost" onClick={() => close(false)}>
            取消
          </Button>
          <Button variant={p?.tone || "primary"} disabled={blocked} onClick={() => close(p?.input ? text.trim() : "ok")}>
            {p?.confirm || "确认"}
          </Button>
        </>
      }
    >
      {p?.body && <div className="u6-confirm__body">{p.body}</div>}
      {p?.input && (
        <label className="u6-field">
          <span>{p.input.label}</span>
          <Textarea rows={3} maxLength={p.input.maxLength} placeholder={p.input.placeholder} value={text} onChange={(e) => setText(e.target.value)} autoFocus />
        </label>
      )}
      {p?.consent && (
        <div className="u6-confirm__consent">
          <Checkbox checked={agreed} onChange={setAgreed} label={p.consent} />
        </div>
      )}
    </Dialog>
  );
  return [node, ask];
}

/* ---------------- 页内分栏：随地址 #/<页>/<分栏> 切换，并按岗位隐藏 ---------------- */
export interface SubTab {
  value: string;
  label: string;
  count?: number;
}
export function useSubTab(page: PageKey, tabs: SubTab[]) {
  const role = useAuth((s) => s.role);
  const { sub, args, goSub } = useApp();
  const visible = tabs.filter((t) => canSee(role, page, t.value));
  const known = tabs.some((t) => t.value === sub);
  const current = known ? (sub as string) : visible[0]?.value || tabs[0].value;
  const allowed = canSee(role, page, current);
  return {
    current,
    args: known ? args || [] : [],
    allowed,
    visible,
    set: (v: string, a?: string[]) => goSub(page, v, a),
    replaceArgs: (a: string[]) => goSub(page, current, a, true),
  };
}
export function SubTabs({ tabs, value, onChange, label }: { tabs: SubTab[]; value: string; onChange: (v: string) => void; label: string }) {
  if (tabs.length < 2) return null;
  return (
    <div className="adm-scrollx u6-subtabs">
      <Seg aria-label={label} value={value} onChange={onChange} options={tabs.map((t) => ({ value: t.value, label: t.label, count: t.count }))} />
    </div>
  );
}

/* ---------------- 无权限 ---------------- */
export function NoAccess({ page, sub, label }: { page: PageKey; sub?: string; label: string }) {
  const role = useAuth((s) => s.role);
  const go = useApp((s) => s.go);
  const need = rolesFor(page, sub);
  return (
    <Card padding="md" className="adm-placeholder">
      <EmptyState
        icon={<Lock />}
        tone="warning"
        title="无权限"
        reason={`「${label}」需要${need.join("、")}岗位。当前账号是${roleName(role)}岗位，请联系站长在「系统与审计 → 岗位分配」里开通，或换用有权限的账号登录。`}
        actions={
          <Button variant="secondary" onClick={() => go("overview")}>
            回到总览
          </Button>
        }
      />
    </Card>
  );
}
export function roleName(role: string) {
  return ({ super: "站长", support: "客服", finance: "财务", content: "内容", release: "发布", ai: "AI" } as Record<string, string>)[role] || role || "未分配";
}

/* ---------------- 键值行 ---------------- */
export function KV({ rows }: { rows: [ReactNode, ReactNode][] }) {
  return (
    <div className="adm-kv">
      {rows.map(([k, v], i) => (
        <div className="adm-kv__row" key={i}>
          <span>{k}</span>
          <b>{v}</b>
        </div>
      ))}
    </div>
  );
}

/* ---------------- 大图预览（旧版 lightbox） ---------------- */
export function useLightbox(): [ReactNode, (src: string) => void] {
  const [src, setSrc] = useState("");
  const btn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!src) return;
    btn.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setSrc("");
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [src]);
  const node = src ? (
    <div className="u6-lightbox" role="dialog" aria-modal="true" aria-label="图片预览" onClick={(e) => e.target === e.currentTarget && setSrc("")}>
      <button ref={btn} type="button" className="u6-lightbox__close" aria-label="关闭预览" onClick={() => setSrc("")}>
        <X />
      </button>
      <img src={src} alt="放大预览" />
    </div>
  ) : null;
  return [node, setSrc];
}

/** 带 token 的媒体地址（与旧版 mediaUrl 相同：客服图片、Bug 截图走鉴权下载） */
export function mediaUrl(raw: string, token: string, apiBase = "") {
  if (!raw) return "";
  if (/^(data:|blob:|https?:\/\/)/i.test(raw)) return raw;
  const sep = raw.includes("?") ? "&" : "?";
  return `${apiBase}${raw.startsWith("/") ? raw : "/" + raw}${token ? `${sep}token=${encodeURIComponent(token)}` : ""}`;
}

/** 页面级状态行：读取中 / 失败原因 */
export function StatusLine({ children, tone }: { children: ReactNode; tone?: "error" | "muted" }) {
  if (!children) return null;
  return (
    <p className={tone === "error" ? "u6-status adm-error" : "u6-status"} role="status">
      {children}
    </p>
  );
}
