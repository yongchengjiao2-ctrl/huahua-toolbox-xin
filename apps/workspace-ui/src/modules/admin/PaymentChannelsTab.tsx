import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  CheckCircle2,
  Copy,
  CreditCard,
  FlaskConical,
  Lock,
  QrCode,
  Radio,
  RefreshCw,
  ShieldCheck,
  XCircle,
} from "lucide-react";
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
import {
  diagnoseProvider,
  drillAllFiveChannels,
  listScanTasks,
  orderStatus,
  providerLabel,
  syncOrderStatus,
  type ChannelDiagnosticResult,
  type DrillAllResult,
  type ScanTask,
} from "@/features/account/commerce";
import type { PaymentNotificationItem, PaymentProviderAdmin, PaymentProvidersResponse } from "./types";
import s from "./admin.module.css";

interface Props {
  provData: PaymentProvidersResponse;
  notifications: PaymentNotificationItem[];
  onRefresh: () => Promise<void>;
}

const MATRIX_STEP_COLUMNS = [
  { key: "config_validate", label: "1. 密钥校验" },
  { key: "create_order", label: "2. 扫码下单" },
  { key: "qr_generate", label: "3. 二维码" },
  { key: "query_order", label: "4. 主动查单" },
  { key: "callback_verify", label: "5. 验签入账" },
];

function isMultilineKeyField(key: string): boolean {
  return /Key$/i.test(key) && (key.includes("Private") || key.includes("Public") || key === "privateKey");
}

function svgDataUrl(svg: string | undefined): string {
  if (!svg || !/<svg[\s>]/i.test(svg)) return "";
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

export function PaymentChannelsTab({ provData, notifications, onRefresh }: Props) {
  const providers = (provData.providers || []).filter(p=>["wechat_native","alipay"].includes(p.id));
  const [activeId, setActiveId] = useState<string>(() => providers[0]?.id || "wechat_native");
  const activeProv: PaymentProviderAdmin | undefined =
    providers.find((p) => p.id === activeId) || providers[0];

  const [enabled, setEnabled] = useState(true);
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const [togglingSandbox, setTogglingSandbox] = useState(false);
  const [notifSearch, setNotifSearch] = useState("");

  // 5-Channel Drill Matrix & Single-Channel Diagnostic State
  const [drillingAll, setDrillingAll] = useState(false);
  const [drillResult, setDrillResult] = useState<DrillAllResult | null>(null);
  const [previewChannel, setPreviewChannel] = useState<ChannelDiagnosticResult | null>(null);

  const [diagnosingId, setDiagnosingId] = useState<string | null>(null);
  const [singleDiagMap, setSingleDiagMap] = useState<Record<string, ChannelDiagnosticResult>>({});

  // Real-Time ScanTask Monitor State
  const [scanTasks, setScanTasks] = useState<ScanTask[]>([]);
  const [loadingTasks, setLoadingTasks] = useState(false);
  const [syncingTaskId, setSyncingTaskId] = useState<string | null>(null);

  const loadScanTasks = useCallback(async () => {
    setLoadingTasks(true);
    try {
      const list = await listScanTasks(40);
      setScanTasks(list);
    } catch {
      /* ignore transient fetch failure */
    } finally {
      setLoadingTasks(false);
    }
  }, []);

  useEffect(() => {
    loadScanTasks();
  }, [loadScanTasks]);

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
      toast.success(
        `已加密保存 ${activeProv.name} 配置，当前锁定版本已升至 v${res?.provider?.version || (activeProv.version || 0) + 1}`
      );
      await onRefresh();
    } catch (e) {
      toast.error(`配置校验未通过：${errMsg(e)}`);
    } finally {
      setSaving(false);
    }
  };

  const handleDrillAllFive = async () => {
    setDrillingAll(true);
    try {
      const res = await drillAllFiveChannels();
      setDrillResult(res);
      if (res.results && res.results.length > 0) {
        setPreviewChannel(res.results[0]);
      }
      if (res.ok) {
        toast.success(`支付渠道扫码全链路演练全部通过 (${res.passedCount}/${res.totalChannels} · ${res.durationMs}ms)`);
      } else {
        toast.warning(`演练完成：通过 ${res.passedCount}/${res.totalChannels} 个渠道，请查看失败步骤`);
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "一键全检演练失败" });
    } finally {
      setDrillingAll(false);
    }
  };

  const handleDiagnoseCurrent = async (runDrill: boolean) => {
    if (!activeProv) return;
    const tag = `${activeProv.id}:${runDrill ? "drill" : "live"}`;
    setDiagnosingId(tag);
    try {
      const res = await diagnoseProvider(activeProv.id, runDrill);
      setSingleDiagMap((prev) => ({ ...prev, [activeProv.id]: res }));
      if (res.passed) {
        toast.success(`${activeProv.name}：${res.summary}`);
      } else {
        toast.warning(`${activeProv.name}：${res.summary}`);
      }
    } catch (e) {
      toast.error(errMsg(e), { title: "渠道检测失败" });
    } finally {
      setDiagnosingId(null);
    }
  };

  const handleSyncTask = async (task: ScanTask) => {
    setSyncingTaskId(task.orderId);
    try {
      const res = await syncOrderStatus(task.orderId);
      if (res?.order?.status === "credited") {
        toast.success(`订单 ${task.merchantOrderNo} 已主动核验入账`);
      } else if (res?.syncError) {
        toast.warning(`同步提示：${res.syncError}`);
      } else {
        toast.info(`已查单同步：${res?.scanTask?.lastUpstreamState || res?.order?.status || "待支付"}`);
      }
      await Promise.all([loadScanTasks(), onRefresh()]);
    } catch (e) {
      toast.error(errMsg(e), { title: "同步失败" });
    } finally {
      setSyncingTaskId(null);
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

  const scanTaskCols: Column<ScanTask>[] = [
    {
      key: "merchantOrderNo",
      title: "商户订单号",
      width: 180,
      render: (t) => <code className="hh-small hh-selectable">{t.merchantOrderNo}</code>,
    },
    {
      key: "provider",
      title: "支付渠道",
      width: 145,
      render: (t) => (
        <span className="hh-row hh-gap-1">
          <span className="hh-strong hh-small">{providerLabel(t.provider)}</span>
          {t.subPayType ? <Badge tone="neutral">{t.subPayType}</Badge> : null}
        </span>
      ),
    },
    {
      key: "amountFen",
      title: "金额",
      numeric: true,
      width: 90,
      render: (t) => <span className="hh-strong">{fmtMoney((t.amountFen || 0) / 100)}</span>,
    },
    {
      key: "pollCount",
      title: "轮询次数",
      numeric: true,
      width: 85,
      render: (t) => <span className="hh-num">{t.pollCount || 0}</span>,
    },
    {
      key: "lastUpstreamState",
      title: "上游状态 / 提示",
      render: (t) => (
        <span className={clsx("hh-small", t.lastError ? "hh-danger" : "hh-muted")}>
          {t.lastUpstreamState ? <code>{t.lastUpstreamState}</code> : "—"}
          {t.lastError ? ` · ${t.lastError}` : ""}
        </span>
      ),
    },
    {
      key: "status",
      title: "状态",
      width: 95,
      render: (t) => {
        const st = orderStatus(t.status);
        return (
          <Badge tone={st.tone} dot>
            {st.label}
          </Badge>
        );
      },
    },
    {
      key: "actions",
      title: "操作",
      width: 110,
      render: (t) =>
        t.status === "pending" && t.provider !== "local_sandbox" ? (
          <Button
            size="sm"
            variant="soft"
            icon={<RefreshCw />}
            loading={syncingTaskId === t.orderId}
            onClick={() => handleSyncTask(t)}
          >
            同步
          </Button>
        ) : (
          <span className="hh-xs hh-subtle">{t.lastPolledAt ? fmtDateTime(t.lastPolledAt, true) : fmtDateTime(t.createdAt, true)}</span>
        ),
    },
  ];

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
  const activeDiag = activeProv ? singleDiagMap[activeProv.id] : undefined;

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

      {/* 支付渠道扫码链路一键全检 / 协议演练 */}
      <Panel
        title="支付渠道扫码链路一键全检 / 协议演练"
        subtitle="在完全隔离的沙盒环境中并发验证 微信 Native v3 / 支付宝 RSA2 全 5 步真实签名与二维码链路（不改动线上配置与余额）"
        icon={<FlaskConical />}
        actions={
          <div className="hh-row-wrap hh-gap-1">
            {drillResult && (
              <Badge tone={drillResult.ok ? "success" : "warning"} dot>
                {drillResult.passedCount}/{drillResult.totalChannels} 渠道通过 · {drillResult.durationMs}ms
              </Badge>
            )}
            <Button
              variant="primary"
              size="sm"
              icon={<FlaskConical />}
              loading={drillingAll}
              onClick={handleDrillAllFive}
            >
              一键全检 5 渠道扫码链路
            </Button>
          </div>
        }
      >
        {drillResult ? (
          <>
            <div className={s.drillMatrixWrap}>
              <table className={s.drillTable}>
                <thead>
                  <tr>
                    <th>支付渠道</th>
                    {MATRIX_STEP_COLUMNS.map((col) => (
                      <th key={col.key}>{col.label}</th>
                    ))}
                    <th>演练二维码</th>
                  </tr>
                </thead>
                <tbody>
                  {drillResult.results.map((ch) => {
                    const stepMap = new Map(ch.steps.map((st) => [st.key, st]));
                    const qrUrl = svgDataUrl(ch.sampleQrSvg);
                    return (
                      <tr key={ch.providerId}>
                        <td>
                          <div className="hh-col" style={{ gap: 2 }}>
                            <span className="hh-strong">{providerLabel(ch.providerId)}</span>
                            <span className="hh-xs hh-subtle">
                              <code>{ch.providerId}</code> · {ch.durationMs}ms
                            </span>
                          </div>
                        </td>
                        {MATRIX_STEP_COLUMNS.map((col) => {
                          const st = stepMap.get(col.key);
                          const pass = Boolean(st?.passed);
                          return (
                            <td key={col.key} title={st?.detail || st?.error || ""}>
                              <span className={clsx(s.stepChip, pass ? s.stepChipPass : s.stepChipFail)}>
                                {pass ? <CheckCircle2 /> : <XCircle />}
                                <span>{pass ? `${st?.durationMs ?? 0}ms` : "失败"}</span>
                              </span>
                            </td>
                          );
                        })}
                        <td>
                          {qrUrl ? (
                            <button
                              type="button"
                              className={s.drillQrThumb}
                              title="点击预览标准 ISO/IEC 18004 演练二维码"
                              onClick={() => setPreviewChannel(ch)}
                            >
                              <img src={qrUrl} alt={`${ch.providerId} 演练二维码`} />
                            </button>
                          ) : (
                            <span className="hh-xs hh-subtle">—</span>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            {previewChannel && (
              <div className={s.drillPreviewCard}>
                {svgDataUrl(previewChannel.sampleQrSvg) && (
                  <div className={s.drillPreviewQrBox}>
                    <img
                      src={svgDataUrl(previewChannel.sampleQrSvg)}
                      alt={`${previewChannel.providerName} 二维码预览`}
                    />
                  </div>
                )}
                <div className="hh-col hh-gap-1" style={{ flex: 1, minWidth: 240 }}>
                  <div className="hh-row-wrap hh-gap-1">
                    <strong>{previewChannel.providerName}</strong>
                    <Badge tone={previewChannel.passed ? "success" : "danger"} dot>
                      {previewChannel.summary}
                    </Badge>
                  </div>
                  {previewChannel.samplePayUrl && (
                    <div className="hh-xs hh-muted">
                      示例码串：<code className="hh-selectable">{previewChannel.samplePayUrl}</code>
                    </div>
                  )}
                  {previewChannel.sampleShortUrl && (
                    <div className="hh-xs hh-muted">
                      手机扫码短链：<code className="hh-selectable">{previewChannel.sampleShortUrl}</code>
                    </div>
                  )}
                  <div className={s.diagStepList}>
                    {previewChannel.steps.map((st) => (
                      <div key={st.key} className={s.diagStepItem}>
                        <div className="hh-between">
                          <span className="hh-strong">{st.name}</span>
                          <Badge tone={st.passed ? "success" : "danger"}>{st.durationMs}ms</Badge>
                        </div>
                        <span className={clsx("hh-xs", st.passed ? "hh-muted" : "hh-danger")}>
                          {st.passed ? st.detail : st.error}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              </div>
            )}
          </>
        ) : (
          <EmptyState
            compact
            icon={<QrCode />}
            title="点击右上角「一键全检 5 渠道扫码链路」运行协议级加密自测"
            description="将自动在隔离沙盒内完整演练 微信与支付宝的 RSA2/AES-GCM 密钥签名、扫码下单、ISO/IEC 18004 二维码生成、主动查单与异步回调幂等入账。"
          />
        )}
      </Panel>

      <Panel
        title="微信支付与支付宝加密配置"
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

            <div className="hh-between" style={{ marginTop: 16, flexWrap: "wrap", gap: 10 }}>
              <div className="hh-row-wrap hh-gap-1">
                <Button
                  size="sm"
                  icon={<Activity />}
                  loading={diagnosingId === `${activeProv.id}:live`}
                  onClick={() => handleDiagnoseCurrent(false)}
                >
                  测试当前渠道
                </Button>
                <Button
                  size="sm"
                  variant="soft"
                  icon={<FlaskConical />}
                  loading={diagnosingId === `${activeProv.id}:drill`}
                  onClick={() => handleDiagnoseCurrent(true)}
                >
                  协议加密演练
                </Button>
              </div>
              <Button variant="primary" icon={<Lock />} loading={saving} onClick={handleSaveProvider}>
                加密保存并生成新版本 (v{(activeProv.version || 0) + 1})
              </Button>
            </div>

            {activeDiag && (
              <div className={clsx(s.probeBox, activeDiag.passed ? s.probeBoxOk : s.probeBoxErr)}>
                <div className="hh-between" style={{ flexWrap: "wrap", gap: 8 }}>
                  <div className="hh-row-wrap hh-gap-1">
                    <strong>{activeDiag.mode === "crypto_drill" ? "单渠道协议演练报告" : "真实配置连通性诊断"}</strong>
                    <Badge tone={activeDiag.passed ? "success" : "danger"} dot>
                      {activeDiag.summary}
                    </Badge>
                  </div>
                  <span className="hh-xs hh-muted">耗时 {activeDiag.durationMs}ms</span>
                </div>
                <div className={s.diagStepList}>
                  {activeDiag.steps.map((st) => (
                    <div key={st.key} className={s.diagStepItem}>
                      <div className="hh-between">
                        <span className="hh-strong">{st.name}</span>
                        <Badge tone={st.passed ? "success" : "danger"}>{st.passed ? "通过" : "失败"}</Badge>
                      </div>
                      <span className={clsx("hh-xs", st.passed ? "hh-muted" : "hh-danger")}>
                        {st.passed ? st.detail : st.error}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </>
        ) : (
          <EmptyState compact title="暂无可用支付渠道" />
        )}
      </Panel>

      {/* 实时扫码任务监控表 */}
      <Panel
        title={`实时扫码任务监控（${scanTasks.length}）`}
        subtitle="追踪每笔扫码订单的二维码生成、上游主动查单轮询次数与入账状态"
        icon={<Activity />}
        flush
        actions={
          <Button size="sm" icon={<RefreshCw />} loading={loadingTasks} onClick={loadScanTasks}>
            刷新任务
          </Button>
        }
      >
        <Table
          flush
          compact
          columns={scanTaskCols}
          data={scanTasks}
          rowKey={(t) => t.taskId || t.orderId}
          maxHeight={300}
          empty="暂无实时扫码任务记录，发起充值下单后将在此实时显示"
        />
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
