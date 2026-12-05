import { useEffect, useMemo, useState } from "react";
import { Copy, CreditCard, Lock, Radio, ShieldCheck } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { clsx, copyText, fmtDateTime, fmtMoney } from "@/core/format";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  FormGrid,
  IconButton,
  Input,
  Panel,
  PasswordInput,
  SearchInput,
  Switch,
  Table,
  Textarea,
  confirm,
  toast,
  type Column,
} from "@/ui";
import type { PaymentNotificationItem, PaymentProviderAdmin, PaymentProvidersResponse } from "./types";
import s from "./admin.module.css";

interface Props {
  provData: PaymentProvidersResponse;
  notifications: PaymentNotificationItem[];
  onRefresh: () => Promise<void>;
}

function isMultilineKeyField(key: string): boolean {
  return /Key$/i.test(key) && (key.includes("Private") || key.includes("Public") || key === "privateKey");
}

export function PaymentChannelsTab({ provData, notifications, onRefresh }: Props) {
  const providers = provData.providers || [];
  const [activeId, setActiveId] = useState<string>(() => providers[0]?.id || "wechat_native");
  const activeProv: PaymentProviderAdmin | undefined =
    providers.find((p) => p.id === activeId) || providers[0];

  const [enabled, setEnabled] = useState(true);
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const [togglingSandbox, setTogglingSandbox] = useState(false);
  const [notifSearch, setNotifSearch] = useState("");

  useEffect(() => {
    if (!activeProv) return;
    if (activeProv.id !== activeId) setActiveId(activeProv.id);
    setEnabled(activeProv.enabled || !activeProv.configured);
    const nextVals: Record<string, string> = {};
    for (const f of activeProv.fields || []) {
      if (f.secret) {
        nextVals[f.key] = "";
      } else {
        nextVals[f.key] = (activeProv.maskedValues && activeProv.maskedValues[f.key]) || f.default || "";
      }
    }
    setFieldValues(nextVals);
  }, [activeProv, activeId]);

  const handleToggleSandbox = async () => {
    const next = !provData.sandboxEnabled;
    if (next) {
      const ok = await confirm({
        title: "开启服务器沙盒测试开关？",
        message: "仅建议管理员联调支付流程时临时开启，生产环境请保持关闭。",
        confirmText: "确认开启",
      });
      if (!ok) return;
    }
    setTogglingSandbox(true);
    try {
      await api.post("/api/v1/admin/payment/sandbox", { enabled: next });
      toast.success(next ? "已开启服务器沙盒测试开关" : "已关闭服务器沙盒测试开关");
      await onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setTogglingSandbox(false);
    }
  };

  const handleSaveProvider = async () => {
    if (!activeProv) return;
    setSaving(true);
    try {
      const res = await api.post<{ provider: PaymentProviderAdmin }>(
        `/api/v1/admin/payment/providers/${encodeURIComponent(activeProv.id)}`,
        {
          enabled,
          config: fieldValues,
        }
      );
      toast.success(`已加密保存 ${activeProv.name} 配置，当前锁定版本已升至 v${res?.provider?.version || (activeProv.version || 0) + 1}`);
      await onRefresh();
    } catch (e) {
      toast.error(`配置校验未通过：${errMsg(e)}`);
    } finally {
      setSaving(false);
    }
  };

  const filteredNotifs = useMemo(() => {
    const q = notifSearch.trim().toLowerCase();
    const list = notifications || [];
    if (!q) return list;
    return list.filter((n) =>
      `${n.providerId} ${n.merchantOrderNo || ""} ${n.providerTradeNo || ""} ${n.status} ${n.error || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [notifications, notifSearch]);

  const notifCols: Column<PaymentNotificationItem>[] = [
    {
      key: "createdAt",
      title: "时间",
      width: 150,
      sortValue: (r) => new Date(r.createdAt).getTime(),
      render: (r) => <span className="hh-small hh-num hh-muted">{fmtDateTime(r.createdAt, true)}</span>,
    },
    {
      key: "providerId",
      title: "渠道与版本",
      width: 165,
      render: (r) => (
        <span className="hh-row hh-gap-1">
          <code>{r.providerId}</code>
          {r.providerConfigVersion ? <Badge tone="neutral">v{r.providerConfigVersion}</Badge> : null}
        </span>
      ),
    },
    {
      key: "merchantOrderNo",
      title: "商户订单号",
      render: (r) => <code className="hh-selectable">{r.merchantOrderNo || "—"}</code>,
    },
    {
      key: "amountFen",
      title: "核验金额",
      numeric: true,
      width: 110,
      sortValue: (r) => Number(r.amountFen || 0),
      render: (r) => (r.amountFen ? fmtMoney(r.amountFen / 100) : "—"),
    },
    {
      key: "status",
      title: "处理状态",
      width: 110,
      render: (r) => {
        const ok = r.status === "processed" || r.status === "duplicate";
        return (
          <Badge tone={ok ? "success" : "danger"} dot>
            {r.status === "processed" ? "已入账" : r.status === "duplicate" ? "重复回调" : r.status}
          </Badge>
        );
      },
    },
    {
      key: "detail",
      title: "审计详情 / 流水号",
      render: (r) => (
        <span className={clsx("hh-small", r.error ? "hh-danger" : "hh-muted")}>
          {r.error || r.providerTradeNo || "验签入账成功"}
        </span>
      ),
    },
  ];

  const notifyUrl = activeProv ? `${provData.notifyBaseUrl || ""}${activeProv.id}` : "";

  return (
    <div className={s.stack}>
      <Alert
        tone={provData.mode === "server" && provData.sandboxEnabled ? "warning" : "info"}
        title="支付安全策略与回调地址"
        icon={<ShieldCheck />}
        actions={
          provData.mode === "server" ? (
            <Button
              size="sm"
              variant={provData.sandboxEnabled ? "danger" : "secondary"}
              loading={togglingSandbox}
              onClick={handleToggleSandbox}
            >
              {provData.sandboxEnabled ? "关闭服务器沙盒开关" : "开启服务器沙盒开关"}
            </Button>
          ) : (
            <Badge tone="success" dot>
              本机离线模式（默认允许沙盒演练）
            </Badge>
          )
        }
      >
        <div className="hh-row-wrap hh-small">
          <span>
            引擎模式：<code>{provData.mode || "local"}</code>
          </span>
          <span>
            回调根地址：<code className="hh-selectable">{`${provData.notifyBaseUrl || ""}{provider}`}</code>
          </span>
          <span>
            主密钥存储：<code>AES-256-GCM 已激活</code>
          </span>
        </div>
      </Alert>

      <Panel
        title="五大支付渠道加密配置"
        subtitle="AES-256-GCM 加密落盘 · 不可变版本锁定"
        icon={<CreditCard />}
      >
        <div className={s.providerGrid}>
          {providers.map((p) => {
            const active = activeProv?.id === p.id;
            return (
              <button
                key={p.id}
                type="button"
                className={clsx(s.providerCard, active && s.providerCardActive)}
                onClick={() => setActiveId(p.id)}
              >
                <div className="hh-between" style={{ width: "100%" }}>
                  <span className="hh-strong hh-ellipsis">{p.name}</span>
                  {p.configured ? (
                    <Badge tone={p.enabled ? "success" : "warning"} dot>
                      {p.enabled ? `v${p.version}` : `停用 v${p.version}`}
                    </Badge>
                  ) : (
                    <Badge tone="neutral">未配置</Badge>
                  )}
                </div>
                <div className="hh-row hh-gap-1">
                  <code className="hh-xs">{p.id}</code>
                  {p.badge && <span className="hh-xs hh-subtle hh-ellipsis">{p.badge}</span>}
                </div>
              </button>
            );
          })}
        </div>

        {activeProv ? (
          <>
            <div className={s.providerBanner}>
              <div className="hh-col hh-gap-1" style={{ minWidth: 0 }}>
                <div className="hh-row-wrap">
                  <strong>{activeProv.name}</strong>
                  {activeProv.badge && <Badge tone="accent">{activeProv.badge}</Badge>}
                  <Badge tone={activeProv.configured ? "success" : "neutral"}>
                    {activeProv.configured ? `当前版本 v${activeProv.version}` : "尚未配置"}
                  </Badge>
                </div>
                <div className="hh-row-wrap hh-small hh-muted">
                  <span>
                    配置摘要：<code>{activeProv.configDigest ? `${activeProv.configDigest.slice(0, 16)}…` : "—"}</code>
                  </span>
                  <span className="hh-row hh-gap-1">
                    回调地址：<code className="hh-selectable">{notifyUrl}</code>
                    <IconButton
                      size="sm"
                      label="复制回调地址"
                      onClick={async () => {
                        await copyText(notifyUrl);
                        toast.success("已复制支付异步回调地址");
                      }}
                    >
                      <Copy />
                    </IconButton>
                  </span>
                </div>
              </div>
              <Switch checked={enabled} onChange={setEnabled} label="启用该充值渠道" />
            </div>

            <FormGrid cols={2}>
              {(activeProv.fields || []).map((f) => {
                const maskedVal = (activeProv.maskedValues && activeProv.maskedValues[f.key]) || "";
                const hasSec = Boolean(activeProv.hasSecrets && activeProv.hasSecrets[f.key]);
                const multiline = isMultilineKeyField(f.key);
                const val = fieldValues[f.key] ?? "";

                const labelNode = (
                  <span className="hh-row-wrap hh-gap-1">
                    <span>{f.label}</span>
                    {f.secret && hasSec && (
                      <Badge tone="success" icon={<Lock />}>
                        已加密: {maskedVal}
                      </Badge>
                    )}
                  </span>
                );

                const placeholder = f.secret
                  ? hasSec
                    ? `已加密存储 (${maskedVal}) — 留空保持原密钥不变，输入新值则轮换`
                    : f.placeholder || "请输入密钥（服务端将自动使用 AES-256-GCM 加密）"
                  : f.placeholder || "";

                return (
                  <Field
                    key={f.key}
                    label={labelNode}
                    required={f.required}
                    className={multiline ? "hh-span-all" : undefined}
                    hint={f.secret && hasSec ? "留空提交不会覆盖现有密钥；输入新内容将轮换并生成新版本号" : undefined}
                  >
                    {multiline ? (
                      <Textarea
                        mono
                        rows={3}
                        value={val}
                        placeholder={placeholder}
                        onChange={(e) => setFieldValues((prev) => ({ ...prev, [f.key]: e.target.value }))}
                      />
                    ) : f.secret ? (
                      <PasswordInput
                        mono
                        value={val}
                        placeholder={placeholder}
                        onChange={(e) => setFieldValues((prev) => ({ ...prev, [f.key]: e.target.value }))}
                      />
                    ) : (
                      <Input
                        value={val}
                        placeholder={placeholder}
                        onChange={(e) => setFieldValues((prev) => ({ ...prev, [f.key]: e.target.value }))}
                      />
                    )}
                  </Field>
                );
              })}
            </FormGrid>

            <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 16 }}>
              <Button variant="primary" icon={<Lock />} loading={saving} onClick={handleSaveProvider}>
                加密保存并生成新版本 (v{(activeProv.version || 0) + 1})
              </Button>
            </div>
          </>
        ) : (
          <EmptyState compact title="暂无可用支付渠道" />
        )}
      </Panel>

      <Panel
        title={`支付异步回调验签收件箱审计（${filteredNotifs.length}）`}
        icon={<Radio />}
        flush
        actions={
          <SearchInput
            size="sm"
            value={notifSearch}
            onChange={setNotifSearch}
            placeholder="搜索订单号 / 渠道 / 状态…"
            style={{ width: 220 }}
          />
        }
      >
        <Table
          flush
          compact
          columns={notifCols}
          data={filteredNotifs.slice(0, 50)}
          rowKey={(r) => r.id}
          maxHeight={340}
          empty="暂无支付异步回调记录"
        />
      </Panel>
    </div>
  );
}
