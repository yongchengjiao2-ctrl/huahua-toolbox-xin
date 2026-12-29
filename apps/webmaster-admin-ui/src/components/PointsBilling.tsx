/* HC-28 积分收费开关：GET / PUT webmaster/points-billing。
 * 关 = 首月全开放、不扣积分；开 = 按价格扣积分。切换立即生效，管整个工具箱。只有站长能切换，财务和 AI 岗位只读。 */
import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Coins, Info, RefreshCw } from "lucide-react";
import { Button, Card, Chip, EmptyState, IconButton, useToast } from "@hh/ui";
import { ApiError } from "@/api/client";
import { finance } from "@/api/endpoints";
import type { PointsBillingState } from "@/api/types";
import { KV, useConfirm } from "@/components/kit";
import { fmtTime } from "@/lib/format";
import { displayName, useApp } from "@/store/app";

function decidedBy(s: PointsBillingState) {
  if (s.source === "admin") return `站长后台（环境变量现在是「${s.envEnabled ? "收费" : "不收费"}」，已不起作用）`;
  if (s.source === "damaged") return "保存的设置读不出来，暂时不扣积分";
  return `环境变量 HUAHUA_ENABLE_POINTS_BILLING（${s.envEnabled ? "收费" : "不收费"}）。在这里切换过一次后，以后台为准`;
}

function Impact({ on, state }: { on: boolean; state: PointsBillingState }) {
  return (
    <>
      <p>
        <b>影响整个工具箱，不只是花花画布：</b>AI 生图、生视频、文案、配音、粗剪、桌宠对话等所有按积分计价的功能{on ? "都会开始扣用户或小组的积分" : "都不再扣积分"}。
      </p>
      <ul className="adm-impact">
        <li>点确认后立即生效，不用重启。</li>
        <li>正在进行的任务按开始时冻结的金额结算，失败照常退回。</li>
        {on ? <li>画布会先弹窗告诉用户新价格，用户点「知道了」之前不会扣积分。工具箱里的配音、粗剪、AI 初审等目前不显示价格，打开后会直接扣，建议先发公告。</li> : <li>已经扣掉的积分不会退回。</li>}
        <li>素材解析始终免费。会员价格、充值和积分余额不变。</li>
        {state.mode === "local" && <li>这是本机版，只影响这台电脑自己的账本，不影响云端。</li>}
      </ul>
    </>
  );
}

export function PointsBillingCard() {
  const toast = useToast();
  const { users, loadUsers } = useApp();
  const [state, setState] = useState<PointsBillingState | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmNode, ask] = useConfirm();
  const load = useCallback(async () => {
    try {
      setState(await finance.pointsBilling());
      setError("");
    } catch (e) {
      setState(null);
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  const by = state?.updatedBy;
  useEffect(() => {
    if (by) loadUsers().catch(() => undefined);
  }, [by, loadUsers]);

  const toggle = async () => {
    if (!state) return;
    const on = !state.enabled;
    const ok = await ask({
      title: on ? "打开积分收费？" : "关闭积分收费？",
      body: <Impact on={on} state={state} />,
      confirm: on ? "确认开始收费" : "确认停止收费",
      tone: on ? "danger" : "primary",
      consent: on ? "我确认整个工具箱开始扣用户积分" : "我确认整个工具箱停止扣积分",
    });
    if (!ok) return;
    setBusy(true);
    try {
      setState(await finance.setPointsBilling(on, state.rev));
      toast.show({ tone: "success", title: on ? "积分收费已打开" : "积分收费已关闭", description: "已立即生效，并记入审计日志" });
    } catch (e) {
      const conflict = (e as ApiError).status === 409;
      toast.show({ tone: "danger", title: conflict ? "状态已被别人修改" : "切换没有成功", description: conflict ? "已重新读取，请核对后再切换" : (e as Error).message });
      await load();
    } finally {
      setBusy(false);
    }
  };

  const user = by && users?.find((u) => u.id === by);
  return (
    <Card
      id="price-billing"
      padding="md"
      icon={<Coins />}
      title="积分收费"
      subtitle="管整个工具箱：关 = 首月全开放、不扣积分，开 = 按价格扣积分"
      actions={
        <>
          {state && (
            <Chip tone={state.enabled ? "warning" : "success"} dot role="status">
              {state.enabled ? "收费中" : "不扣积分"}
            </Chip>
          )}
          <IconButton size="sm" label="刷新积分收费状态" icon={<RefreshCw />} variant="secondary" onClick={load} disabled={busy} />
          {state?.canEdit && (
            <Button size="sm" variant={state.enabled ? "secondary" : "primary"} loading={busy} onClick={toggle}>
              {state.enabled ? "关闭积分收费" : "打开积分收费"}
            </Button>
          )}
        </>
      }
    >
      {error ? (
        <EmptyState size="sm" icon={<AlertTriangle />} tone="danger" title="积分收费状态读取失败" reason={error} actions={<Button size="sm" variant="secondary" onClick={load}>重试</Button>} />
      ) : !state ? (
        <p className="hh-muted">正在读取…</p>
      ) : (
        <>
          <KV
            rows={[
              ["当前由谁决定", decidedBy(state)],
              ...(state.source === "admin" ? ([["上次切换", `${user ? displayName(user) : by} · ${fmtTime(state.updatedAt)}`]] as [string, string][]) : []),
              ["始终免费", "素材解析"],
            ]}
          />
          {state.source === "damaged" && (
            <p className="u6-callout is-danger">
              <AlertTriangle /> 数据目录里的 points_billing.json 已损坏。为避免误扣，现在不扣积分。请在这里重新切换一次。
            </p>
          )}
          {state.mode === "local" && (
            <p className="u6-callout is-warning">
              <Info />
              {state.cloudServer
                ? `这是本机版，已连接云端 ${state.cloudServer}。画布的官方模型在云端扣费，是否收费由云端站长决定；这里只管本机自己的账本。`
                : "这是本机版，这里只管这台电脑自己的账本。要控制所有用户的收费，请登录云端站长后台切换。"}
            </p>
          )}
          {!state.canEdit && <p className="adm-card-foot">只有站长能切换，当前账号只能查看。</p>}
        </>
      )}
      {confirmNode}
    </Card>
  );
}
