/* 收款渠道：每个渠道一张大卡（微信、支付宝、易支付、加密货币、人工转账）。
 *  - 状态与依据：lib/launch.ts channelStates（未配置 / 已配置待验证 / 可用 / 异常）
 *  - 编辑配置：POST admin/payment/providers/save；密钥字段只写不回显，留空即保留原值（与旧版相同）
 *  - 验证配置：POST admin/payment/providers/{id}/diagnose（校验已保存配置，不发起支付）
 *  - 沙盒测试支付：POST admin/payment/sandbox 打开本机沙盒通道 + diagnose drill=1（隔离环境走一遍下单、回调验签，不入账）
 *  - 人工转账：PUT membership/catalog 的 manualEnabled / adminContact
 */
import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Bitcoin, CheckCircle2, CreditCard, FlaskConical, Landmark, Pencil, RefreshCw, ShieldCheck, Wallet, XCircle } from "lucide-react";
import { Button, Card, Chip, Dialog, EmptyState, Field, IconButton, Input, Switch, useToast } from "@hh/ui";
import { finance } from "@/api/endpoints";
import type { DiagnoseResult, PaymentProvider } from "@/api/types";
import { PageHeader } from "@/components/PageHeader";
import { CHANNEL_STATUS, channelStates, loadChannelData, saveVerified, type ChannelData, type ChannelState } from "@/lib/launch";
import { rowChannel } from "@/lib/billing";
import { fmtTime, yuan } from "@/lib/format";
import { useApp } from "@/store/app";

const ICON = { wechat_native: CreditCard, alipay: Wallet, epay: Landmark, crypto: Bitcoin, manual: Landmark };

export function PaymentsPage() {
  const { openOrder, bumpFinance } = useApp();
  const toast = useToast();
  const [data, setData] = useState<ChannelData | null>(null);
  const [error, setError] = useState("");
  const [edit, setEdit] = useState<PaymentProvider | null>(null);
  const [manual, setManual] = useState(false);
  const [sandbox, setSandbox] = useState<ChannelState | null>(null);
  const [busy, setBusy] = useState("");
  const [, setTick] = useState(0);

  const load = useCallback(async () => {
    setError("");
    try {
      setData(await loadChannelData());
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);

  const verify = async (c: ChannelState) => {
    if (!c.provider) return;
    setBusy(c.key);
    try {
      const r = await finance.diagnose(c.key, false);
      saveVerified(c.key, c.provider.version, r);
      setTick((t) => t + 1);
      bumpFinance();
      toast.show({ tone: r.passed ? "success" : "danger", title: r.passed ? `${c.name} 配置验证通过` : `${c.name} 验证未通过`, description: r.summary || r.steps?.find((s) => !s.passed)?.error });
    } catch (e) {
      toast.show({ tone: "danger", title: "验证失败", description: (e as Error).message });
    } finally {
      setBusy("");
    }
  };

  const states = data ? channelStates(data) : [];
  return (
    <div className="adm-page">
      <PageHeader
        title="收款渠道"
        subtitle="微信、支付宝、易支付、加密货币、人工转账 · 密钥只写不回显"
        actions={<IconButton label="刷新" icon={<RefreshCw />} variant="secondary" onClick={load} />}
      />
      {data && (
        <Card padding="sm" className="adm-sandbox-bar">
          <FlaskConical />
          <span>
            <b>测试支付（本机沙盒通道）</b>
            <small>{data.providers.sandboxEnabled ? "已开启：用户下单页会出现「本机沙盒」，确认后按 0 元实收入账，只用于联调。上线前务必关闭。" : "已关闭：只有真实渠道可以付款。"}</small>
          </span>
          <Switch
            aria-label="测试支付"
            checked={data.providers.sandboxEnabled}
            onChange={async (v) => {
              try {
                const r = await finance.sandbox(v);
                toast.show({ tone: "info", title: r.sandboxEnabled ? "测试支付已开启" : "测试支付已关闭" });
                load();
              } catch (e) {
                toast.show({ tone: "danger", title: "切换失败", description: (e as Error).message });
              }
            }}
          />
        </Card>
      )}
      {error ? (
        <Card>
          <EmptyState icon={<AlertTriangle />} tone="danger" title="收款渠道读取失败" reason={error} actions={<Button variant="secondary" icon={<RefreshCw />} onClick={load}>重试</Button>} />
        </Card>
      ) : !data ? (
        <div className="adm-loading">正在读取收款渠道…</div>
      ) : (
        <div className="adm-paygrid">
          {states.map((c) => {
            const Icon = ICON[c.key];
            const st = CHANNEL_STATUS[c.status];
            return (
              <Card key={c.key} className={"adm-paycard is-" + c.status}>
                <div className="adm-paycard__head">
                  <span className="adm-paycard__icon">
                    <Icon />
                  </span>
                  <span className="adm-paycard__name">
                    <b>{c.name}</b>
                    <small>{c.provider?.badge || (c.key === "manual" ? "用户转账后申报，站长核实入账" : "当前版本未接入")}</small>
                  </span>
                  <Chip tone={st.tone} dot>
                    {st.label}
                  </Chip>
                </div>
                <p className="adm-paycard__reason">{c.reason}</p>
                <div className="adm-kv">
                  <div className="adm-kv__row">
                    <span>最近一笔交易</span>
                    <b>
                      {c.last ? (
                        <button type="button" className="adm-linkbtn" onClick={() => openOrder(c.last!.OrderID)}>
                          {yuan(c.last.AmountFen, true)} · {c.last.Product} · {fmtTime(c.last.At)}
                        </button>
                      ) : c.supported ? (
                        "还没有交易"
                      ) : (
                        "不适用"
                      )}
                    </b>
                  </div>
                  {c.supported && (
                    <div className="adm-kv__row">
                      <span>已到账</span>
                      <b>{c.credited} 笔{c.last ? ` · 最近渠道 ${rowChannel(c.last)}` : ""}</b>
                    </div>
                  )}
                  {c.provider && (
                    <>
                      <div className="adm-kv__row">
                        <span>配置版本</span>
                        <b>{c.provider.version ? `v${c.provider.version} · ${c.provider.updatedBy || ""} ${c.provider.updatedAt ? fmtTime(c.provider.updatedAt) : ""}` : "未保存"}</b>
                      </div>
                      <div className="adm-kv__row">
                        <span>回调地址</span>
                        <b className="hh-mono">{data.providers.notifyBaseUrl + c.key}</b>
                      </div>
                      <div className="adm-kv__row">
                        <span>最近回调</span>
                        <b>{c.lastNotice ? `${c.lastNotice.status === "processed" ? "已处理" : c.lastNotice.status === "duplicate" ? "重复回执已忽略" : "被拒绝"} · ${fmtTime(c.lastNotice.createdAt)}` : "没有回调记录"}</b>
                      </div>
                      {c.verify && (
                        <div className="adm-kv__row">
                          <span>本次验证</span>
                          <b className={c.verify.passed ? "hh-text--success" : "hh-text--danger"}>
                            {c.verify.passed ? "通过" : "未通过"} · {fmtTime(c.verify.at)}
                          </b>
                        </div>
                      )}
                    </>
                  )}
                  {c.key === "manual" && (
                    <div className="adm-kv__row">
                      <span>收款联系方式</span>
                      <b>{data.catalog.settings.adminContact || "未填写"}</b>
                    </div>
                  )}
                </div>
                <div className="adm-paycard__actions">
                  {c.provider && (
                    <>
                      <Button size="sm" variant="secondary" icon={<Pencil />} onClick={() => setEdit(c.provider!)}>
                        编辑配置
                      </Button>
                      <Button size="sm" variant="secondary" icon={<ShieldCheck />} loading={busy === c.key} disabled={!c.provider.configured} title={c.provider.configured ? undefined : "先保存配置再验证"} onClick={() => verify(c)}>
                        验证配置
                      </Button>
                      <Button size="sm" variant="ghost" icon={<FlaskConical />} onClick={() => setSandbox(c)}>
                        沙盒测试支付
                      </Button>
                    </>
                  )}
                  {c.key === "manual" && (
                    <Button size="sm" variant="secondary" icon={<Pencil />} onClick={() => setManual(true)}>
                      编辑配置
                    </Button>
                  )}
                  {!c.supported && <small className="hh-muted">需要时请联系开发接入；现在可以先用人工转账收款。</small>}
                </div>
              </Card>
            );
          })}
        </div>
      )}
      {edit && <ProviderDialog p={edit} notify={data!.providers.notifyBaseUrl + edit.id} onClose={() => setEdit(null)} onSaved={() => (load(), bumpFinance())} />}
      {manual && data && <ManualDialog data={data} onClose={() => setManual(false)} onSaved={() => (load(), bumpFinance())} />}
      {sandbox && data && <SandboxDialog c={sandbox} enabled={data.providers.sandboxEnabled} onClose={() => setSandbox(null)} onChanged={load} />}
    </div>
  );
}

function ProviderDialog({ p, notify, onClose, onSaved }: { p: PaymentProvider; notify: string; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [enabled, setEnabled] = useState(p.configured ? p.enabled : true);
  const [vals, setVals] = useState<Record<string, string>>(Object.fromEntries(p.fields.map((f) => [f.key, f.secret ? "" : p.maskedValues[f.key] || ""])));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = async () => {
    const config: Record<string, string> = {};
    for (const f of p.fields) {
      const v = (vals[f.key] || "").trim();
      if (v) config[f.key] = v;
      else if (f.required && !(f.secret && p.hasSecrets[f.key]) && !f.default) return setErr(`请填写「${f.label}」`);
    }
    setBusy(true);
    try {
      await finance.saveProvider(p.id, enabled, config);
      toast.show({ tone: "success", title: "已保存，配置已加密存储", description: "保存后点「验证配置」确认可用" });
      onSaved();
      onClose();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={() => !busy && onClose()}
      width={560}
      title={`编辑配置 · ${p.name}`}
      description={`回调地址：${notify}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button variant="primary" loading={busy} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      <div className="adm-form">
        <Switch checked={enabled} onChange={setEnabled} label="启用" description="关闭后用户下单页不显示这个渠道，已保存的配置保留" />
        {p.fields.map((f) => (
          <Field key={f.key} label={f.label} required={f.required} hint={f.secret ? (p.hasSecrets[f.key] ? "已保存，留空不修改；密钥不会回显" : "密钥只写不回显") : undefined}>
            <Input
              type={f.secret ? "password" : "text"}
              autoComplete="new-password"
              mono
              value={vals[f.key] || ""}
              placeholder={f.secret && p.hasSecrets[f.key] ? "已保存，留空不修改" : f.placeholder || f.default || ""}
              onChange={(e) => setVals({ ...vals, [f.key]: e.target.value })}
            />
          </Field>
        ))}
        {err && (
          <p className="adm-error" role="alert">
            <AlertTriangle /> {err}
          </p>
        )}
      </div>
    </Dialog>
  );
}

function ManualDialog({ data, onClose, onSaved }: { data: ChannelData; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const st = data.catalog.settings;
  const [on, setOn] = useState(!!st.manualEnabled);
  const [contact, setContact] = useState(st.adminContact || "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = async () => {
    if (on && !contact.trim()) return setErr("开启人工转账时要填写收款联系方式，用户才知道转给谁");
    setBusy(true);
    try {
      await finance.saveCatalog({ manualEnabled: on, adminContact: contact.trim() });
      toast.show({ tone: "success", title: on ? "人工转账已开启" : "人工转账已关闭" });
      onSaved();
      onClose();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={() => !busy && onClose()}
      title="编辑配置 · 人工转账"
      description="用户下单后按联系方式转账并申报，站长在「订单与充值」核实到账后入账"
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button variant="primary" loading={busy} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      <div className="adm-form">
        <Switch checked={on} onChange={setOn} label="开启人工转账" />
        <Field label="收款联系方式（用户可见）" hint="最多 120 字，例如微信号或邮箱；不要填银行卡全号">
          <Input maxLength={120} value={contact} onChange={(e) => setContact(e.target.value)} />
        </Field>
        {err && (
          <p className="adm-error" role="alert">
            <AlertTriangle /> {err}
          </p>
        )}
      </div>
    </Dialog>
  );
}

function SandboxDialog({ c, enabled, onClose, onChanged }: { c: ChannelState; enabled: boolean; onClose: () => void; onChanged: () => void }) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<DiagnoseResult | null>(null);
  const run = async () => {
    setBusy(true);
    try {
      if (!enabled) {
        await finance.sandbox(true);
        onChanged();
      }
      setRes(await finance.diagnose(c.key, true));
    } catch (e) {
      toast.show({ tone: "danger", title: "沙盒测试失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={() => !busy && onClose()}
      width={520}
      title={`沙盒测试支付 · ${c.name}`}
      description="打开测试支付开关，并在隔离环境里走一遍下单、生成收款码、回调验签。不连真实商户，不入账。"
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            关闭
          </Button>
          <Button variant="primary" loading={busy} icon={<FlaskConical />} onClick={run}>
            {res ? "再测一次" : "开始测试"}
          </Button>
        </>
      }
    >
      {!enabled && !res && <p className="adm-confirm__note">测试支付开关当前是关闭的，开始测试时会自动打开（POST admin/payment/sandbox）。上线前记得在本页顶部关闭。</p>}
      {res ? (
        <div className="adm-confirm">
          <p className={res.passed ? "adm-confirm__ok" : "adm-error"}>
            {res.passed ? <CheckCircle2 /> : <XCircle />} {res.passed ? "协议演练通过" : "协议演练未通过"} · {res.summary || ""} · {res.durationMs ?? 0} 毫秒
          </p>
          <ul className="adm-steps">
            {(res.steps || []).map((s) => (
              <li key={s.key} className={s.passed ? "is-ok" : "is-bad"}>
                {s.passed ? <CheckCircle2 /> : <XCircle />}
                <span>
                  <b>{s.name}</b>
                  <small>{s.error || s.detail || `${s.durationMs} 毫秒`}</small>
                </span>
              </li>
            ))}
          </ul>
          <p className="adm-confirm__note">演练只验证协议与签名链路；真实可用还要用正式商户号点「验证配置」，或等第一笔真实到账。</p>
        </div>
      ) : (
        <p className="hh-muted">点「开始测试」运行。</p>
      )}
    </Dialog>
  );
}
