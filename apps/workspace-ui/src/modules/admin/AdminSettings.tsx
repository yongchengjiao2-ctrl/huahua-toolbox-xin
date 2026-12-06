import { useCallback, useEffect, useState } from "react";
import {
  CreditCard,
  Globe,
  KeyRound,
  Lock,
  Megaphone,
  Plug,
  RefreshCw,
  ShieldCheck,
  Users,
} from "lucide-react";
import { ApiError, api, errMsg } from "@/core/api";
import { useRoute } from "@/core/router";
import { useUi } from "@/core/ui-store";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  EmptyState,
  ErrorState,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  StatCard,
  Tabs,
  type TabItem,
} from "@/ui";
import { AccountServerTab } from "./AccountServerTab";
import { LicensesTab } from "./LicensesTab";
import { NoticesAndBugsTab } from "./NoticesAndBugsTab";
import { PaymentChannelsTab } from "./PaymentChannelsTab";
import { TeamsAdminTab } from "./TeamsAdminTab";
import { UsersTab } from "./UsersTab";
import { YingceChannelsTab } from "./YingceChannelsTab";
import type {
  AccountServerConfig,
  AdminUserItem,
  LicensesListResponse,
  PaymentNotificationItem,
  PaymentProvidersResponse,
} from "./types";
import s from "./admin.module.css";

type AdminTab = "payment" | "licenses" | "users" | "teams" | "cloud" | "yingce" | "notices";

interface AdminOverviewData {
  provData: PaymentProvidersResponse;
  users: AdminUserItem[];
  notifications: PaymentNotificationItem[];
  licensesData: LicensesListResponse;
  accountServer: AccountServerConfig;
}

const VALID_TABS: AdminTab[] = ["payment", "licenses", "users", "teams", "cloud", "yingce", "notices"];

export default function AdminSettings({ tool }: ToolPageProps) {
  const sub = useRoute((st) => st.sub);
  const openLogin = useUi((st) => st.openLogin);

  const initialTab: AdminTab = VALID_TABS.includes(sub.tab as AdminTab) ? (sub.tab as AdminTab) : "payment";
  const [tab, setTab] = useState<AdminTab>(initialTab);
  const [data, setData] = useState<AdminOverviewData | null>(null);
  const [loading, setLoading] = useState(true);
  const [forbiddenMsg, setForbiddenMsg] = useState("");
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    if (sub.tab && VALID_TABS.includes(sub.tab as AdminTab)) {
      setTab(sub.tab as AdminTab);
    }
  }, [sub.tab]);

  const reload = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    setForbiddenMsg("");
    try {
      const [provRes, usersRes, notifRes, licListRes, accSrvRes] = await Promise.all([
        api.get<PaymentProvidersResponse>("/api/v1/admin/payment/providers"),
        api.get<{ users?: AdminUserItem[] }>("/api/v1/admin/users"),
        api.get<{ notifications?: PaymentNotificationItem[] }>("/api/v1/admin/payment/notifications"),
        api.get<LicensesListResponse>("/api/v1/admin/licenses/list"),
        api.get<{ config?: AccountServerConfig }>("/api/v1/admin/account-server/config"),
      ]);
      setData({
        provData: provRes || { providers: [], sandboxEnabled: false, mode: "local", notifyBaseUrl: "" },
        users: usersRes?.users || [],
        notifications: notifRes?.notifications || [],
        licensesData: licListRes || {
          licenses: [],
          machines: [],
          accountBindings: [],
          policy: { defaultMachineFreeUses: 10, enforceSingleMachinePerAccount: false },
        },
        accountServer: accSrvRes?.config || {
          mode: "builtin",
          serverUrl: "",
          appId: "",
          hasAppSecret: false,
          appSecretMasked: "",
          acceptIncomingSignedRequests: true,
          timeoutMs: 5000,
        },
      });
    } catch (e) {
      if (e instanceof ApiError && (e.status === 401 || e.status === 403)) {
        setForbiddenMsg(e.message || "当前账号无管理员权限");
      } else {
        setError(e instanceof Error ? e : new Error(errMsg(e)));
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    reload(false);
  }, [reload]);

  const providers = data?.provData.providers || [];
  const configuredProviders = providers.filter((p) => p.configured && p.enabled).length;
  const activeUsers = (data?.users || []).filter((u) => u.status === "active").length;
  const boundLicenses = (data?.licensesData.licenses || []).filter((l) => l.boundMachineId && !l.revoked).length;

  const tabItems: TabItem<AdminTab>[] = [
    { value: "payment", label: "支付渠道与审计", icon: <CreditCard />, count: configuredProviders },
    { value: "licenses", label: "一机一码与设备", icon: <KeyRound />, count: data?.licensesData.licenses.length },
    { value: "users", label: "账号与权限", icon: <Users />, count: data?.users.length },
    { value: "teams", label: "小组与负责人总控", icon: <ShieldCheck /> },
    { value: "cloud", label: "云端双模与账号服", icon: <Globe /> },
    { value: "yingce", label: "官方模型渠道", icon: <Plug /> },
    { value: "notices", label: "公告与 Bug 回执", icon: <Megaphone /> },
  ];

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="统一管理支付渠道加密密钥、一机一码授权、小组共享算力池与统一负责人、官方模型渠道及全员公告"
        badge={
          data ? (
            <Badge tone={data.provData.mode === "server" ? "info" : "success"} dot>
              {data.provData.mode === "server" ? "云端服务器" : "本机微内核"}
            </Badge>
          ) : undefined
        }
        actions={
          <Button icon={<RefreshCw />} loading={loading} onClick={() => reload(false)}>
            刷新数据
          </Button>
        }
      />

      {loading && !data ? (
        <Panel title="正在加载管理后台">
          <LoadingBlock rows={6} />
        </Panel>
      ) : forbiddenMsg ? (
        <Panel>
          <EmptyState
            icon={<Lock />}
            title="需要管理员权限"
            description={`访问「${tool.name}」需要管理员身份（${forbiddenMsg}）`}
            action={
              <Button variant="primary" icon={<ShieldCheck />} onClick={() => openLogin()}>
                切换管理员账号登录
              </Button>
            }
          />
        </Panel>
      ) : error && !data ? (
        <ErrorState error={error} onRetry={() => reload(false)} />
      ) : data ? (
        <div className={s.stack}>
          <div className={s.statsRow}>
            <StatCard
              label="已启用支付渠道"
              value={configuredProviders}
              unit={`/ ${providers.length}`}
              hint={`回调审计 ${data.notifications.length} 条`}
              icon={<CreditCard />}
              onClick={() => setTab("payment")}
            />
            <StatCard
              label="一机一码授权"
              value={boundLicenses}
              unit={`/ ${data.licensesData.licenses.length}`}
              hint={`上报设备 ${data.licensesData.machines.length} 台`}
              icon={<KeyRound />}
              onClick={() => setTab("licenses")}
            />
            <StatCard
              label="活跃团队账号"
              value={activeUsers}
              unit={`/ ${data.users.length}`}
              hint="支持小组算力池与负责人管控"
              icon={<Users />}
              onClick={() => setTab("teams")}
            />
            <StatCard
              label="账号核验模式"
              value={
                data.accountServer.mode === "remote"
                  ? "远程账号服"
                  : data.accountServer.mode === "hybrid_fallback"
                    ? "混合容灾"
                    : "内置服务"
              }
              hint={data.accountServer.serverUrl || "本节点直接签发与校验"}
              icon={<Globe />}
              onClick={() => setTab("cloud")}
            />
          </div>

          <Tabs items={tabItems} value={tab} onChange={setTab} />

          {tab === "payment" && (
            <PaymentChannelsTab
              provData={data.provData}
              notifications={data.notifications}
              onRefresh={() => reload(true)}
            />
          )}
          {tab === "licenses" && (
            <LicensesTab data={data.licensesData} onRefresh={() => reload(true)} />
          )}
          {tab === "users" && (
            <UsersTab users={data.users} onRefresh={() => reload(true)} />
          )}
          {tab === "teams" && <TeamsAdminTab users={data.users} />}
          {tab === "cloud" && (
            <AccountServerTab
              config={data.accountServer}
              runtimeMode={data.provData.mode}
              notifyBaseUrl={data.provData.notifyBaseUrl}
              onRefresh={() => reload(true)}
            />
          )}
          {tab === "yingce" && <YingceChannelsTab />}
          {tab === "notices" && <NoticesAndBugsTab />}
        </div>
      ) : null}
    </Page>
  );
}
