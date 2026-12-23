import { ChevronDown, RefreshCw } from "lucide-react";
import { Fragment, useEffect, useMemo, useState } from "react";
import { Button, Field, Input, Seg } from "@hh/ui";
import { requestRecharge } from "@/editor/TopBar";
import { api, type Receipt, type Wallet } from "@/lib/api";
import { refreshAccountBalance, useAccountBalance } from "@/lib/balance";
import { fmtPts, useCut } from "@/lib/store";
import type { AICatalog } from "@/lib/types";
import { when } from "@/lib/util";
import { Row } from "./SettingsCenter";

const pts = (micros: number) => (micros / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
/** 接口没给的数字一律显示「—」，不推算 */
const known = (v?: number) => (typeof v === "number" && Number.isFinite(v) ? pts(v) : "—");

const PAYER: Record<Receipt["payer"], string> = { team: "团队", personal: "个人", none: "—", unknown: "待核对" };
const PRODUCT: Record<string, string> = { cut: "花花剪辑", canvas: "花花画布" };
const PROVIDER: Record<string, string> = { wechat_native: "微信支付", alipay: "支付宝", manual: "人工转账", local_sandbox: "测试支付" };
const ORDER: Record<string, string> = {
  pending: "待支付", pending_review: "待站长核实", credited: "", rejected: "已驳回", cancelled: "已取消", expired: "已过期", closed: "已关闭", failed: "支付失败", create_failed: "下单失败",
};

type Kind = "use" | "back" | "topup" | "other";
interface Line { key: string; kind: Kind; at: number; title: string; sub: string; time: string; payer: string; amount: string; detail: [string, string][] }

function capName(catalog: AICatalog | undefined, id: string) {
  const plain = id.replace(/^cut\./, "");
  return catalog?.capabilities.find((c) => c.id === plain)?.name || catalog?.release?.plans.find((p) => p.featureId === `cut.${plain}`)?.name || "云端调用";
}

function fromReceipt(r: Receipt, catalog?: AICatalog): Line {
  const cap = capName(catalog, r.capability);
  const back = r.billingStatus === "refunded" || r.billingStatus === "uncharged";
  const state = r.billingStatus === "charged" ? "" : r.billingStatus === "refunded" ? "没有扣费，已退回" : r.billingStatus === "uncharged" ? "未扣费" : "待核对";
  const where = [r.skillName ? cap : "", r.projectName || "", r.product !== "cut" ? PRODUCT[r.product] || "" : ""].filter(Boolean).join(" · ");
  return {
    key: r.receiptId || `${r.time}:${r.capability}`, kind: back ? "back" : "use", at: Date.parse(r.time) || 0,
    title: r.skillName || cap, sub: [r.simulated ? "模拟" : "", state || where].filter(Boolean).join(" · ") || (PRODUCT[r.product] || ""), time: when(r.time), payer: PAYER[r.payer],
    amount: r.micros > 0 ? `−${pts(r.micros)}` : "0",
    detail: [
      ["状态", r.billingStatus === "charged" ? `已扣 ${pts(r.micros)} 积分` : r.billingStatus === "refunded" ? (r.reservedMicros > 0 ? `已退回 ${pts(r.reservedMicros)} 积分` : "已退回") : r.billingStatus === "uncharged" ? "未扣费" : r.micros > 0 ? `已扣 ${pts(r.micros)} 积分，余款待核对` : "待核对"],
      ["结果", r.attempted ? (r.success ? "已完成" : "没有改动草稿") : "没有调用模型"],
      ...(where && state ? [["用在", where] as [string, string]] : []),
      ["时间", new Date(r.time).toLocaleString("zh-CN")],
      ["回执号", r.receiptId],
    ],
  };
}

function fromOrder(o: NonNullable<Wallet["orders"]>[number]): Line {
  const state = ORDER[o.status] ?? "";
  const done = o.status === "credited";
  return {
    key: "order:" + o.id, kind: "topup", at: Date.parse(o.createdAt) || 0, title: o.title || "充值", sub: [PROVIDER[o.provider] || "", state].filter(Boolean).join(" · "), time: when(o.createdAt), payer: "个人",
    amount: done && Number.isFinite(o.points) ? `+${o.points.toLocaleString("zh-CN")}` : done ? "—" : "0",
    detail: [["金额", Number.isFinite(o.amountFen) ? `¥${(o.amountFen / 100).toFixed(2)}` : "—"], ["时间", new Date(o.createdAt).toLocaleString("zh-CN")], ["订单号", o.id]],
  };
}

/** 名字、放在哪一栏。「充值」只放用户自己买的和兑换的，站长加减只在「全部」里，退分也算退回 */
const CHANGE: Record<string, [string, Kind]> = {
  welcome: ["注册赠送", "other"], admin_grant: ["站长赠送", "other"], promotion: ["活动赠送", "other"], membership_gift: ["会员赠送", "other"], support_compensation: ["客服补偿", "other"],
  adjustment: ["站长调整", "other"], points_refund: ["站长退分", "back"], order_reversal: ["站长扣回", "other"], redeem: ["兑换码", "topup"], revoke_license: ["解绑激活码扣回", "other"], expire: ["积分到期", "other"], team_transfer_out: ["转给团队", "other"],
};

function fromChange(c: NonNullable<Wallet["changes"]>[number]): Line {
  const [title, kind] = CHANGE[c.kind] || ["积分变动", "other" as Kind];
  return {
    key: "change:" + c.id, kind, at: Date.parse(c.createdAt) || 0, title, sub: c.micros > 0 ? "已加到余额" : "已从余额扣除", time: when(c.createdAt), payer: "个人",
    amount: `${c.micros > 0 ? "+" : "−"}${pts(Math.abs(c.micros))}`,
    detail: [["时间", new Date(c.createdAt).toLocaleString("zh-CN")], ["流水号", c.id]],
  };
}

/** 积分与账号：余额、冻结、近 30 天已用，使用 / 退回 / 充值明细，充值，生成前确认 */
export function CreditsPage() {
  const cloud = useCut((s) => s.cloud);
  const settings = useCut((s) => s.settings);
  const catalog = useCut((s) => s.catalog);
  const account = useAccountBalance();
  const { saveSettings, loadCloud } = useCut.getState();
  const [wallet, setWallet] = useState<Wallet>();
  const [rows, setRows] = useState<Receipt[]>([]);
  const [errors, setErrors] = useState<{ wallet?: boolean; receipts?: string }>({});
  const [loading, setLoading] = useState(cloud.loggedIn);
  const [turn, setTurn] = useState(0);
  const [kind, setKind] = useState<"all" | Exclude<Kind, "other">>("all");
  const [open, setOpen] = useState("");
  const uid = cloud.loggedIn ? cloud.user?.id : undefined;
  useEffect(() => {
    setWallet(undefined);
    setRows([]);
    if (!uid) { setLoading(false); return; }
    let gone = false;
    setLoading(true);
    Promise.allSettled([api.wallet(), api.receipts()]).then(([w, r]) => {
      if (gone) return;
      if (w.status === "fulfilled") setWallet(w.value);
      if (r.status === "fulfilled") setRows(r.value.items || []);
      setErrors({ wallet: w.status === "rejected", receipts: r.status === "rejected" ? (r.reason as Error).message : undefined });
      setLoading(false);
    });
    return () => { gone = true; };
  }, [uid, cloud.url, turn]);

  const lines = useMemo(() => [...rows.map((r) => fromReceipt(r, catalog)), ...(wallet?.orders || []).map(fromOrder), ...(wallet?.changes || []).map(fromChange)].sort((a, b) => b.at - a.at), [rows, wallet, catalog]);
  const shown = kind === "all" ? lines : lines.filter((l) => l.kind === kind);
  const tbName = cloud.toolboxUser?.displayName || cloud.toolboxUser?.username;
  // 余额以顶栏同一来源为准（刚结算完时更新更快），没有时才用钱包接口的值
  const balance = account.status === "ready" && account.balance != null ? fmtPts(account.balance) : known(wallet?.balanceMicros);
  const refresh = () => { void refreshAccountBalance().catch(() => undefined); setTurn((n) => n + 1); };
  const recharge = () => { useCut.setState({ settingsTab: null }); requestRecharge("credits"); };
  const none = errors.receipts ? `明细没有读到：${errors.receipts}` : { all: "还没有记录。用过云端 AI 或充值后，每一笔都会列在这里", use: "还没有扣费记录", back: "没有退回的记录", topup: errors.wallet ? "充值记录暂时读不到，点「刷新」重试" : "还没有充值记录" }[kind];

  if (!cloud.loggedIn && cloud.signIn) {
    return (
      <>
        <SignIn url={cloud.url} notice={cloud.error} done={() => loadCloud()} />
        <ConfirmRow value={settings.confirmCost || 0} save={(v) => saveSettings({ confirmCost: v })} />
      </>
    );
  }
  if (!cloud.loggedIn) {
    return (
      <>
        <div className="cr-out">
          <b>{tbName ? `${tbName} · 本机模式` : "还没有同步账号"}</b>
          <p>{cloud.error || "花花剪辑不单独登录。在花花工具箱里打开花花剪辑，账号和积分会自动同步过来。没有账号也能剪辑和用全部本机工具。"}</p>
          <button className="btn" onClick={() => loadCloud()}>重新同步</button>
        </div>
        <ConfirmRow value={settings.confirmCost || 0} save={(v) => saveSettings({ confirmCost: v })} />
      </>
    );
  }
  return (
    <>
      <div className="bal">
        <div><strong className="num">{balance}</strong><p>当前可用积分</p></div>
        <div><b className="num">{known(wallet?.reservedMicros)}</b><p>冻结中</p></div>
        <div><b className="num">{known(wallet?.used30dMicros)}</b><p>近 30 天已用</p></div>
        <i />
        <button type="button" className="btn" disabled={loading} onClick={refresh}>{loading ? <><RefreshCw className="spin" />刷新中</> : "刷新"}</button>
        <button type="button" className="pill w" onClick={recharge}>充值</button>
      </div>
      <div className="cr-bar">
        <Seg size="sm" aria-label="明细类型" value={kind} onChange={(v) => setKind(v as typeof kind)} options={[{ value: "all", label: "全部" }, { value: "use", label: "使用" }, { value: "back", label: "退回" }, { value: "topup", label: "充值" }]} />
        <span>成功才扣，失败自动退回</span>
      </div>
      <table className="cr-t">
        <thead><tr><th>项目</th><th>时间</th><th>付款方</th><th>积分</th></tr></thead>
        <tbody>
          {shown.map((l) => (
            <Fragment key={l.key}>
              <tr className={open === l.key ? "is-open" : ""} onClick={() => setOpen(open === l.key ? "" : l.key)}>
                <td><button type="button" aria-expanded={open === l.key} title="看详情">{l.title}<ChevronDown aria-hidden /></button><small>{l.sub}</small></td>
                <td className="num">{l.time}</td><td>{l.payer}</td><td className="num"><b>{l.amount}</b></td>
              </tr>
              {open === l.key && <tr className="cr-d"><td colSpan={4}><dl>{l.detail.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl></td></tr>}
            </Fragment>
          ))}
          {!shown.length && <tr className="cr-none"><td colSpan={4}>{loading ? "正在读取…" : none}</td></tr>}
        </tbody>
      </table>
      <ConfirmRow value={settings.confirmCost || 0} save={(v) => saveSettings({ confirmCost: v })} />
      <Row name="云端地址" desc={cloud.signIn ? "启动时指定的服务器" : "跟随花花工具箱"}><span className="mono">{cloud.url || "未连接"}</span></Row>
      {cloud.signIn && <Row name="退出登录" desc="换一个账号时用，草稿不受影响"><button type="button" className="btn" onClick={() => void useCut.getState().logout()}>退出登录</button></Row>}
      <Row name="已开放的云端功能" desc="站长在后台发布后出现在这里">
        <span className="cr-svcs">{cloudFeatures(catalog) || "站长还没有发布云端功能"}</span>
      </Row>
    </>
  );
}

/** 连自己的服务器时的登录表单。从花花工具箱打开的用户不会看到 */
function SignIn({ url, notice, done }: { url: string; notice?: string; done: () => Promise<void> }) {
  const [name, setName] = useState("");
  const [pass, setPass] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const go = async () => {
    setBusy(true);
    setError("");
    try {
      await api.cloudLogin({ username: name.trim(), password: pass });
      await done();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <form className="cr-out cr-in" onSubmit={(e) => { e.preventDefault(); void go(); }}>
      <b>登录</b>
      <p>登录后能用站长发布的 Skill 和积分。不登录也能剪辑、用全部本机工具。</p>
      <Field label="账号"><Input value={name} autoComplete="username" onChange={(e) => setName(e.target.value)} /></Field>
      <Field label="密码" error={error || notice || undefined}><Input type="password" value={pass} autoComplete="current-password" onChange={(e) => setPass(e.target.value)} /></Field>
      <div className="cr-in__go"><Button type="submit" variant="primary" loading={busy} disabled={!name.trim() || !pass}>登录</Button><small>服务器 {url}</small></div>
    </form>
  );
}

/** 只写功能名，不写模型编号 */
function cloudFeatures(catalog?: AICatalog) {
  const names = catalog?.release
    ? catalog.release.plans.map((p) => p.planName || p.name)
    : (catalog?.capabilities || []).filter((c) => c.services.some((s) => s.cloud && s.available)).map((c) => c.name);
  return [...new Set(names)].join("、");
}

function ConfirmRow({ value, save }: { value: number; save: (v: number) => void }) {
  return (
    <Row name="生成前确认" desc="单次预计超过设定积分时先弹窗确认">
      <Seg size="sm" aria-label="生成前确认" value={String(value)} onChange={(v) => save(Number(v))}
        options={[...new Set([0, 1, 5, 10, 50, value])].sort((a, b) => a - b).map((v) => ({ value: String(v), label: v === 0 ? "不确认" : `>${v}` }))} />
    </Row>
  );
}
