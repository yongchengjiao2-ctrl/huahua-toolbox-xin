import { useEffect, useMemo, useState } from "react";
import {
  Ban,
  Copy,
  KeyRound,
  Laptop,
  Lock,
  Plus,
  RotateCcw,
  Save,
  ShieldAlert,
  Snowflake,
  Unlock,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { copyText } from "@/core/format";
import { useSession } from "@/core/session";
import {
  Badge,
  Button,
  Field,
  FormGrid,
  IconButton,
  Input,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Switch,
  Table,
  Textarea,
  confirm,
  prompt,
  toast,
  type Column,
} from "@/ui";
import type {
  AccountBindingItem,
  LicenseCodeItem,
  LicensesListResponse,
  MachineRecordItem,
} from "./types";
import s from "./admin.module.css";

interface Props {
  data: LicensesListResponse;
  onRefresh: () => Promise<void>;
}

const PLAN_OPTIONS = [
  { value: "perpetual", label: "永久授权 (perpetual)" },
  { value: "days_30", label: "月卡 30 天 (days_30)" },
  { value: "days_365", label: "年卡 365 天 (days_365)" },
  { value: "uses_pack", label: "按次包 (uses_pack)" },
];

const TIER_OPTIONS = [
  { value: "", label: "不附赠会员等级" },
  { value: "pro_monthly", label: "附赠个人月卡 (pro_monthly)" },
  { value: "pro_yearly", label: "附赠个人年卡 (pro_yearly)" },
  { value: "studio_flagship", label: "附赠团队旗舰版 (studio_flagship)" },
];

export function LicensesTab({ data, onRefresh }: Props) {
  const policy = data.policy || { defaultMachineFreeUses: 10, enforceSingleMachinePerAccount: false };
  const licenses = data.licenses || [];
  const machines = data.machines || [];
  const bindings = data.accountBindings || [];

  // 全局策略表单
  const [defaultFreeUses, setDefaultFreeUses] = useState(String(policy.defaultMachineFreeUses ?? 10));
  const [enforceSingleMachine, setEnforceSingleMachine] = useState(Boolean(policy.enforceSingleMachinePerAccount));
  const [savingPolicy, setSavingPolicy] = useState(false);

  useEffect(() => {
    setDefaultFreeUses(String(policy.defaultMachineFreeUses ?? 10));
    setEnforceSingleMachine(Boolean(policy.enforceSingleMachinePerAccount));
  }, [policy.defaultMachineFreeUses, policy.enforceSingleMachinePerAccount]);

  // 批量制码表单
  const [count, setCount] = useState("5");
  const [planType, setPlanType] = useState("days_365");
  const [grantUses, setGrantUses] = useState("0");
  const [grantPoints, setGrantPoints] = useState("500");
  const [grantTier, setGrantTier] = useState("pro_yearly");
  const [note, setNote] = useState("");
  const [generating, setGenerating] = useState(false);
  const [generatedCodes, setGeneratedCodes] = useState<string[]>([]);

  // 台账子视图 & 检索
  const [ledgerTab, setLedgerTab] = useState<"licenses" | "machines" | "bindings">("licenses");
  const [search, setSearch] = useState("");
  const [busyKey, setBusyKey] = useState("");

  const syncAndRefresh = async () => {
    await useSession.getState().refreshLicense({ silent: true });
    await onRefresh();
  };

  const handleSavePolicy = async () => {
    const parsed = parseInt(defaultFreeUses, 10);
    if (Number.isNaN(parsed) || parsed < 0 || parsed > 100000) {
      toast.warning("全局默认免费次数需为 0–100000 之间的整数");
      return;
    }
    setSavingPolicy(true);
    try {
      await api.post("/api/v1/admin/licenses/machine-quota", {
        defaultMachineFreeUses: parsed,
        enforceSingleMachinePerAccount: enforceSingleMachine,
      });
      toast.success("全局设备免费次数与账号单机强绑策略已生效");
      await syncAndRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleGenerate = async () => {
    const cnt = Math.max(1, Math.min(500, parseInt(count, 10) || 1));
    const uses = parseInt(grantUses, 10) || 0;
    const pts = parseInt(grantPoints, 10) || 0;
    if (planType === "uses_pack" && uses <= 0) {
      toast.warning("按次包 (uses_pack) 请填写大于 0 的授权次数");
      return;
    }
    setGenerating(true);
    try {
      const res = await api.post<{ codes?: string[] }>("/api/v1/admin/licenses/generate", {
        count: cnt,
        planType,
        grantUses: uses,
        grantPoints: pts,
        grantTier,
        note: note.trim(),
      });
      const codes = res?.codes || [];
      setGeneratedCodes(codes);
      toast.success(`已成功生成 ${codes.length} 张一机一码激活卡密`);
      await onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setGenerating(false);
    }
  };

  const handleUnbindOrRevokeLicense = async (code: string, revoke: boolean) => {
    if (revoke) {
      const ok = await confirm({
        title: `吊销激活码 ${code}？`,
        message: "吊销后该卡密将立即失效并解除已绑定设备的授权，此操作不可恢复。",
        confirmText: "确认吊销",
        danger: true,
      });
      if (!ok) return;
    } else {
      const ok = await confirm({
        title: `解绑激活码 ${code}？`,
        message: "解绑后该激活码可在新设备上重新激活（计入一次换机次数）。",
        confirmText: "确认解绑",
      });
      if (!ok) return;
    }
    setBusyKey(`lic:${code}`);
    try {
      await api.post("/api/v1/admin/licenses/unbind", {
        code,
        revoke,
        reason: revoke ? "管理员后台吊销激活码" : "管理员后台一键解绑换机",
      });
      toast.success(revoke ? `已吊销激活码 ${code}` : `已解绑激活码 ${code}，现可在新设备重新激活`);
      await syncAndRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handleAdjustMachine = async (machineId: string, patch: Record<string, any>, confirmOpts?: { title: string; message: string; danger?: boolean }) => {
    if (confirmOpts) {
      const ok = await confirm(confirmOpts);
      if (!ok) return;
    }
    setBusyKey(`mach:${machineId}`);
    try {
      await api.post("/api/v1/admin/licenses/machine-quota", { machineId, ...patch });
      toast.success(`设备 ${machineId} 配额/状态已更新`);
      await syncAndRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handlePromptMachineQuota = async (machineId: string, currentTotal: number) => {
    const val = await prompt({
      title: "修改设备免费试用总配额",
      message: `请输入设备 ${machineId} 的总免费使用次数（整数 ≥ 0）：`,
      defaultValue: String(currentTotal),
      placeholder: "例如 20",
    });
    if (val === null) return;
    const parsed = parseInt(val.trim(), 10);
    if (Number.isNaN(parsed) || parsed < 0) {
      toast.warning("请输入大于等于 0 的整数");
      return;
    }
    await handleAdjustMachine(machineId, { freeTotal: parsed });
  };

  const handleUnbindMachine = async (machineId: string) => {
    const ok = await confirm({
      title: `解绑设备 ${machineId} 的卡密？`,
      message: "解绑后该设备将恢复未激活状态，原卡密可在其他设备重新激活。",
      confirmText: "确认解绑",
    });
    if (!ok) return;
    setBusyKey(`mach:${machineId}`);
    try {
      await api.post("/api/v1/admin/licenses/unbind", {
        machineId,
        reason: "管理员按机器码解绑",
      });
      toast.success(`已解绑设备 ${machineId}`);
      await syncAndRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const handleUnbindAccountMachine = async (userId: string) => {
    const ok = await confirm({
      title: "解绑账号单机登录锁？",
      message: `清空账号 ${userId} 当前绑定的硬件机器锁后，下次登录将自动绑定新设备。`,
      confirmText: "确认解绑",
    });
    if (!ok) return;
    setBusyKey(`bind:${userId}`);
    try {
      await api.post("/api/v1/admin/licenses/unbind", {
        userId,
        reason: "管理员解绑账号单机登录锁",
      });
      toast.success("已清空该账号绑定的设备机器锁");
      await onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyKey("");
    }
  };

  const filteredLicenses = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return licenses;
    return licenses.filter((l) =>
      `${l.code} ${l.planType} ${l.boundMachineId || ""} ${l.boundUserId || ""} ${l.note || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [licenses, search]);

  const filteredMachines = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return machines;
    return machines.filter((m) =>
      `${m.machineId} ${m.deviceLabel || ""} ${m.lastIp || ""} ${m.boundLicenseCode || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [machines, search]);

  const filteredBindings = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return bindings;
    return bindings.filter((b) =>
      `${b.username || ""} ${b.userId} ${b.boundMachineId || ""}`.toLowerCase().includes(q)
    );
  }, [bindings, search]);

  const licenseCols: Column<LicenseCodeItem>[] = [
    {
      key: "code",
      title: "激活码",
      render: (l) => (
        <span className="hh-row hh-gap-1">
          <code className={s.codeMono}>{l.code}</code>
          <IconButton
            size="sm"
            label="复制激活码"
            onClick={async () => {
              await copyText(l.code);
              toast.success("已复制激活码");
            }}
          >
            <Copy />
          </IconButton>
        </span>
      ),
    },
    {
      key: "planType",
      title: "套餐类型",
      render: (l) => (
        <span className="hh-small">
          <code>{l.planType}</code>{" "}
          <span className="hh-muted">
            {l.planType === "uses_pack"
              ? `(${l.remainingUses ?? 0}/${l.grantUses ?? 0} 次)`
              : l.durationDays
                ? `(${l.durationDays} 天)`
                : "(永久)"}
          </span>
        </span>
      ),
    },
    {
      key: "benefits",
      title: "附赠权益",
      render: (l) => (
        <span className="hh-small hh-row-wrap hh-gap-1">
          {l.grantPoints ? <Badge tone="accent">+{l.grantPoints} 积分</Badge> : null}
          {l.grantTier ? <Badge tone="info">{l.grantTier}</Badge> : null}
          {!l.grantPoints && !l.grantTier ? <span className="hh-subtle">—</span> : null}
        </span>
      ),
    },
    {
      key: "boundMachineId",
      title: "绑定机器码",
      render: (l) =>
        l.boundMachineId ? <code className={s.codeMono}>{l.boundMachineId}</code> : <span className="hh-subtle">未绑定</span>,
    },
    {
      key: "boundUserId",
      title: "绑定用户",
      render: (l) => (l.boundUserId ? <code>{l.boundUserId}</code> : <span className="hh-subtle">—</span>),
    },
    {
      key: "unbindCount",
      title: "换机",
      numeric: true,
      width: 72,
      render: (l) => (
        <code>
          {l.unbindCount || 0}/{l.maxUnbinds || 3}
        </code>
      ),
    },
    {
      key: "status",
      title: "状态",
      width: 105,
      render: (l) => (
        <Badge tone={l.revoked ? "danger" : l.boundMachineId ? "success" : "warning"} dot>
          {l.revoked ? "已吊销" : l.boundMachineId ? "已激活绑定" : "待激活"}
        </Badge>
      ),
    },
    {
      key: "actions",
      title: "管理操作",
      width: 175,
      render: (l) => (
        <div className={s.inlineActions}>
          {l.boundMachineId && !l.revoked && (
            <Button
              size="sm"
              variant="soft"
              icon={<Unlock />}
              loading={busyKey === `lic:${l.code}`}
              onClick={() => handleUnbindOrRevokeLicense(l.code, false)}
            >
              解绑换机
            </Button>
          )}
          {!l.revoked && (
            <Button
              size="sm"
              variant="danger-ghost"
              icon={<Ban />}
              loading={busyKey === `lic:${l.code}`}
              onClick={() => handleUnbindOrRevokeLicense(l.code, true)}
            >
              吊销
            </Button>
          )}
        </div>
      ),
    },
  ];

  const machineCols: Column<MachineRecordItem>[] = [
    {
      key: "machineId",
      title: "设备机器码",
      render: (m) => (
        <span className="hh-row hh-gap-1">
          <code className={s.codeMono}>{m.machineId}</code>
          <IconButton
            size="sm"
            label="复制机器码"
            onClick={async () => {
              await copyText(m.machineId);
              toast.success("已复制设备机器码");
            }}
          >
            <Copy />
          </IconButton>
        </span>
      ),
    },
    {
      key: "deviceLabel",
      title: "设备标识 / 最近 IP",
      render: (m) => (
        <span className="hh-small">
          <span>{m.deviceLabel || "—"}</span>
          {m.lastIp && <span className="hh-subtle" style={{ marginLeft: 6 }}>{m.lastIp}</span>}
        </span>
      ),
    },
    {
      key: "quota",
      title: "免费剩余 / 总次数",
      numeric: true,
      sortValue: (m) => m.freeRemaining,
      render: (m) => (
        <span>
          <strong>{m.freeRemaining}</strong> / {m.freeTotal}{" "}
          <span className="hh-xs hh-subtle">(已用 {m.freeUsed})</span>
        </span>
      ),
    },
    {
      key: "boundLicenseCode",
      title: "已绑激活码",
      render: (m) => (m.boundLicenseCode ? <code>{m.boundLicenseCode}</code> : <span className="hh-subtle">无</span>),
    },
    {
      key: "status",
      title: "状态",
      width: 88,
      render: (m) => (
        <Badge tone={m.status === "frozen" ? "danger" : "success"} dot>
          {m.status === "frozen" ? "已冻结" : "正常"}
        </Badge>
      ),
    },
    {
      key: "actions",
      title: "配额 / 冻结 / 解绑",
      width: 315,
      render: (m) => {
        const busy = busyKey === `mach:${m.machineId}`;
        const frozen = m.status === "frozen";
        return (
          <div className={s.inlineActions}>
            <Button size="sm" disabled={busy} onClick={() => handleAdjustMachine(m.machineId, { addFreeUses: 5 })}>
              +5次
            </Button>
            <Button
              size="sm"
              icon={<RotateCcw />}
              disabled={busy}
              onClick={() => handleAdjustMachine(m.machineId, { resetFreeUsed: true })}
            >
              重置已用
            </Button>
            <Button size="sm" disabled={busy} onClick={() => handlePromptMachineQuota(m.machineId, m.freeTotal || 10)}>
              改配额
            </Button>
            <Button
              size="sm"
              variant={frozen ? "soft" : "danger-ghost"}
              icon={<Snowflake />}
              disabled={busy}
              onClick={() =>
                handleAdjustMachine(
                  m.machineId,
                  { status: frozen ? "active" : "frozen" },
                  frozen
                    ? undefined
                    : {
                        title: `冻结设备 ${m.machineId}？`,
                        message: "冻结后该设备将无法继续调用工具箱受控功能，可随时解冻。",
                        danger: true,
                      }
                )
              }
            >
              {frozen ? "解冻" : "冻结"}
            </Button>
            {m.boundLicenseCode && (
              <Button size="sm" icon={<Unlock />} disabled={busy} onClick={() => handleUnbindMachine(m.machineId)}>
                解绑
              </Button>
            )}
          </div>
        );
      },
    },
  ];

  const bindingCols: Column<AccountBindingItem>[] = [
    {
      key: "user",
      title: "账号",
      render: (b) => (
        <span>
          <strong>{b.username || b.userId}</strong>{" "}
          <code className="hh-xs">{b.userId}</code>
        </span>
      ),
    },
    {
      key: "boundMachineId",
      title: "当前绑定机器码",
      render: (b) =>
        b.boundMachineId ? <code className={s.codeMono}>{b.boundMachineId}</code> : <span className="hh-subtle">已解绑待重绑</span>,
    },
    {
      key: "unbindCount",
      title: "累计换机次数",
      numeric: true,
      width: 120,
      render: (b) => <code>{b.unbindCount || 0}</code>,
    },
    {
      key: "actions",
      title: "操作",
      width: 150,
      render: (b) =>
        b.boundMachineId ? (
          <Button
            size="sm"
            icon={<Unlock />}
            loading={busyKey === `bind:${b.userId}`}
            onClick={() => handleUnbindAccountMachine(b.userId)}
          >
            解绑单机锁
          </Button>
        ) : (
          <span className="hh-subtle">—</span>
        ),
    },
  ];

  return (
    <div className={s.stack}>
      <Panel
        title="全局设备试用与单机登录策略"
        subtitle="动态调整新设备默认免费试用次数与账号单机登录强绑开关"
        icon={<ShieldAlert />}
      >
        <div className={s.policyBar}>
          <div className="hh-row-wrap hh-gap-4" style={{ alignItems: "flex-end" }}>
            <Field label="全局默认每机免费次数" style={{ width: 180 }}>
              <Input
                type="number"
                min={0}
                max={100000}
                value={defaultFreeUses}
                onChange={(e) => setDefaultFreeUses(e.target.value)}
              />
            </Field>
            <div style={{ paddingBottom: 6 }}>
              <Switch
                checked={enforceSingleMachine}
                onChange={setEnforceSingleMachine}
                label="开启账号强绑单机登录 (enforceSingleMachinePerAccount)"
              />
            </div>
          </div>
          <Button variant="primary" icon={<Save />} loading={savingPolicy} onClick={handleSavePolicy}>
            保存全局策略
          </Button>
        </div>
      </Panel>

      <Panel
        title="一键批量生成一机一码激活卡密"
        subtitle="支持永久授权、月卡/年卡与按次包，激活时可自动附赠积分与会员等级"
        icon={<KeyRound />}
      >
        <FormGrid cols={3}>
          <Field label="生成数量 (1–500)" required>
            <Input
              type="number"
              min={1}
              max={500}
              value={count}
              onChange={(e) => setCount(e.target.value)}
            />
          </Field>
          <Field label="套餐类型">
            <Select options={PLAN_OPTIONS} value={planType} onChange={(e) => setPlanType(e.target.value)} />
          </Field>
          <Field label="按次授权次数" hint={planType === "uses_pack" ? "按次包必填" : "仅 uses_pack 生效"}>
            <Input
              type="number"
              min={0}
              value={grantUses}
              disabled={planType !== "uses_pack"}
              onChange={(e) => setGrantUses(e.target.value)}
            />
          </Field>
          <Field label="首次激活附赠积分">
            <Input
              type="number"
              min={0}
              value={grantPoints}
              onChange={(e) => setGrantPoints(e.target.value)}
            />
          </Field>
          <Field label="附赠会员等级">
            <Select options={TIER_OPTIONS} value={grantTier} onChange={(e) => setGrantTier(e.target.value)} />
          </Field>
          <Field label="批次备注">
            <Input
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="例如：代理商首批年卡"
            />
          </Field>
        </FormGrid>

        <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 14 }}>
          <Button variant="primary" icon={<Plus />} loading={generating} onClick={handleGenerate}>
            批量制码
          </Button>
        </div>

        {generatedCodes.length > 0 && (
          <div className={s.generatedBox}>
            <div className="hh-between" style={{ marginBottom: 8 }}>
              <span className="hh-small hh-muted">
                刚生成的 <strong>{generatedCodes.length}</strong> 张一机一码卡密：
              </span>
              <Button
                size="sm"
                icon={<Copy />}
                onClick={async () => {
                  const ok = await copyText(generatedCodes.join("\n"));
                  if (ok) toast.success("已复制全部新生成卡密到剪贴板");
                  else toast.warning("复制失败，请手动选中文本框复制");
                }}
              >
                一键复制全部卡密
              </Button>
            </div>
            <Textarea mono readOnly rows={4} value={generatedCodes.join("\n")} />
          </div>
        )}
      </Panel>

      <Panel
        title="卡密、设备与账号单机锁台账"
        icon={<Laptop />}
        flush
        actions={
          <div className="hh-row-wrap">
            <Segmented
              value={ledgerTab}
              onChange={setLedgerTab}
              items={[
                { value: "licenses", label: "激活码", icon: <KeyRound />, count: licenses.length },
                { value: "machines", label: "设备配额", icon: <Laptop />, count: machines.length },
                { value: "bindings", label: "账号单机锁", icon: <Lock />, count: bindings.length },
              ]}
            />
            <SearchInput
              size="sm"
              value={search}
              onChange={setSearch}
              placeholder="筛选码 / 机器码 / 账号…"
              style={{ width: 200 }}
            />
          </div>
        }
      >
        {ledgerTab === "licenses" && (
          <Table
            flush
            compact
            columns={licenseCols}
            data={filteredLicenses.slice(0, 100)}
            rowKey={(r) => r.code}
            maxHeight={420}
            empty="暂无激活码记录"
          />
        )}
        {ledgerTab === "machines" && (
          <Table
            flush
            compact
            columns={machineCols}
            data={filteredMachines.slice(0, 100)}
            rowKey={(r) => r.machineId}
            maxHeight={420}
            empty="暂无设备上报记录"
          />
        )}
        {ledgerTab === "bindings" && (
          <Table
            flush
            compact
            columns={bindingCols}
            data={filteredBindings}
            rowKey={(r) => r.userId}
            maxHeight={380}
            empty="暂无账号单机绑定记录"
          />
        )}
      </Panel>
    </div>
  );
}
