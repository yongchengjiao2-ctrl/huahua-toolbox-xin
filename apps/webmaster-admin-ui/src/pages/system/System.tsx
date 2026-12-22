/* 系统与审计：配置发布中心 · 登录与注册（含防刷）· 管理员与审计 */
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { Audit } from "./Audit";
import { ConfigRelease } from "./ConfigRelease";
import { LoginSettings } from "./Login";

const TABS = [
  { value: "release", label: "配置发布中心" },
  { value: "login", label: "登录与注册" },
  { value: "audit", label: "管理员与审计" },
];
export function SystemPage() {
  const t = useSubTab("system", TABS);
  return (
    <div className="adm-page">
      <PageHeader title="系统与审计" subtitle="配置发布、登录注册与防刷、岗位与审计记录" actions={<SubTabs label="系统分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {!t.allowed ? (
        <NoAccess page="system" sub={t.current} label={TABS.find((x) => x.value === t.current)!.label} />
      ) : t.current === "login" ? (
        <LoginSettings />
      ) : t.current === "audit" ? (
        <Audit />
      ) : (
        <ConfigRelease />
      )}
    </div>
  );
}
