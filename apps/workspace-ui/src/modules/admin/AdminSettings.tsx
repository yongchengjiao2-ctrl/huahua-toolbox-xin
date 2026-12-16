import { useCallback, useEffect, useState } from "react";
import {
  Activity,
  CreditCard,
  ExternalLink,
  Globe,
  Headset,
  KeyRound,
  Lock,
  Mail,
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
  Tabs,
  type TabItem,
} from "@/ui";
import { AccountServerTab } from "./AccountServerTab";
import { LicensesTab } from "./LicensesTab";
import { NoticesAndBugsTab } from "./NoticesAndBugsTab";
import { PaymentChannelsTab } from "./PaymentChannelsTab";
import { TeamsAdminTab } from "./TeamsAdminTab";
import { UsersTab } from "./UsersTab";
import {
  WebmasterContactTab,
  WebmasterOverviewTab,
  WebmasterSupportTab,
  openStandaloneWebmasterConsole,
  type WebmasterDashboardData,
} from "./WebmasterHubTabs";
import { CutConnectorsTab } from "./CutConnectorsTab";
import { YingceChannelsTab } from "./YingceChannelsTab";
import type {
  AccountServerConfig,
  AdminUserItem,
  LicensesListResponse,
  PaymentNotificationItem,
  PaymentProvidersResponse,
} from "./types";
import s from "./admin.module.css";

type AdminTab =
  | "overview"
  | "notices"
  | "support"
  | "contact"
  | "payment"
  | "licenses"
  | "users"
  | "teams"
  | "cloud"
  | "yingce"
  | "connectors";

interface AdminOverviewData {
  dashboard: WebmasterDashboardData | null;
  provData: PaymentProvidersResponse;
  users: AdminUserItem[];
  notifications: PaymentNotificationItem[];
  licensesData: LicensesListResponse;
  accountServer: AccountServerConfig;
}

const VALID_TABS: AdminTab[] = [
  "overview",
  "notices",
  "support",
  "contact",
  "payment",
  "licenses",
  "users",
  "teams",
  "cloud",
  "yingce",
  "connectors",
];

export default function AdminSettings({ tool }: ToolPageProps) {
  const sub = useRoute((st) => st.sub);
  const openLogin = useUi((st) => st.openLogin);

  const initialTab: AdminTab = VALID_TABS.includes(sub.tab as AdminTab) ? (sub.tab as AdminTab) : "overview";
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
      const [wmRes, provRes, usersRes, notifRes, licListRes, accSrvRes] = await Promise.all([
        api.get<{ dashboard?: WebmasterDashboardData }>("/api/v1/webmaster/dashboard").catch(() => ({ dashboard: undefined })),
        api.get<PaymentProvidersResponse>("/api/v1/admin/payment/providers"),
        api.get<{ users?: AdminUserItem[] }>("/api/v1/admin/users"),
        api.get<{ notifications?: PaymentNotificationItem[] }>("/api/v1/admin/payment/notifications"),
        api.get<LicensesListResponse>("/api/v1/admin/licenses/list"),
        api.get<{ config?: AccountServerConfig }>("/api/v1/admin/account-server/config"),
      ]);
      setData({
        dashboard: wmRes?.dashboard || null,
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
    void reload(false);
  }, [reload]);

  const providers = data?.provData.providers || [];
  const configuredProviders = providers.filter((p) => p.configured && p.enabled).length;
  const kpis = data?.dashboard?.kpis;
  const maintAlerts = (kpis?.urgentMaintenanceCount || 0) + (kpis?.warningMaintenanceCount || 0);
  const openBugsCount = (kpis?.openBugs || 0) + (kpis?.inProgressBugs || 0);

  const tabItems: TabItem<AdminTab>[] = [
    { value: "overview", label: "全站数据与待维护", icon: <Activity />, count: maintAlerts || undefined },
    { value: "notices", label: "写公告与 Bug 回执", icon: <Megaphone />, count: openBugsCount || undefined },
    { value: "support", label: "实时与用户沟通", icon: <Headset />, count: kpis?.waitingSupportSessions || undefined },
    { value: "contact", label: "联系我们与工单", icon: <Mail />, count: kpis?.openContactTickets || undefined },
    { value: "payment", label: "支付渠道与审计", icon: <CreditCard />, count: configuredProviders },
    { value: "licenses", label: "激活码与设备", icon: <KeyRound />, count: data?.licensesData.licenses.length },
    { value: "users", label: "账号与权限", icon: <Users />, count: data?.users.length },
    { value: "teams", label: "小组与负责人总控", icon: <ShieldCheck /> },
    { value: "cloud", label: "云端双模与账号服", icon: <Globe /> },
    { value: "yingce", label: "官方模型渠道", icon: <Plug /> },
    { value: "connectors", label: "模型连接管控", icon: <Plug /> },
  ];

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title="站长总控后台 & 系统设置"
        description="实时掌握网页端与桌面端运营数据、待维护巡检清单、撰写全端公告、实时沟通用户、小组算力池与官方模型渠道"
        badge={
          data ? (
            <Badge tone={data.provData.mode === "server" ? "info" : "success"} dot>
              {data.provData.mode === "server" ? "云端服务器" : "本机"}
            </Badge>
          ) : undefined
        }
        actions={
          <div className="hh-row-wrap hh-gap-2">
            <Button variant="soft" icon={<ExternalLink />} onClick={openStandaloneWebmasterConsole}>
              独立全屏打开站长台
            </Button>
            <Button icon={<RefreshCw />} loading={loading} onClick={() => reload(false)}>
              刷新数据
            </Button>
          </div>
        }
      />

      {loading && !data ? (
        <Panel title="正在加载站长总控后台">
          <LoadingBlock rows={6} />
        </Panel>
      ) : forbiddenMsg ? (
        <Panel>
          <EmptyState
            icon={<Lock />}
            title="需要站长管理员权限"
            description={`访问「站长总控后台」需要管理员身份（${forbiddenMsg}）`}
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
          <Tabs items={tabItems} value={tab} onChange={setTab} />

          {tab === "overview" && (
            <WebmasterOverviewTab
              dashboard={data.dashboard}
              onNavigateTab={(t) => setTab(t as AdminTab)}
              onRefresh={() => void reload(true)}
            />
          )}
          {tab === "notices" && <NoticesAndBugsTab onRefreshDashboard={() => void reload(true)} />}
          {tab === "support" && <WebmasterSupportTab onCountsChange={() => void reload(true)} />}
          {tab === "contact" && <WebmasterContactTab onSaved={() => void reload(true)} />}
          {tab === "payment" && (
            <PaymentChannelsTab
              provData={data.provData}
              notifications={data.notifications}
              onRefresh={() => reload(true)}
            />
          )}
          {tab === "licenses" && <LicensesTab data={data.licensesData} onRefresh={() => reload(true)} />}
          {tab === "users" && <UsersTab users={data.users} onRefresh={() => reload(true)} />}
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
          {tab === "connectors" && <CutConnectorsTab />}
        </div>
      ) : null}
    </Page>
  );
}
