/* 客服与反馈：用户沟通（实时客服）· Bug 反馈 · 联系我们。旧版 support / bugs / contact 三页合并 */
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { useApp } from "@/store/app";
import { Bugs } from "./Bugs";
import { Chat } from "./Chat";
import { Contact } from "./Contact";

export function SupportPage() {
  const k = useApp((s) => s.dashboard?.kpis);
  const tabs = [
    { value: "chat", label: "用户沟通", count: k ? k.waitingSupportSessions || 0 : undefined },
    { value: "bugs", label: "Bug 反馈", count: k ? (k.openBugs || 0) + (k.inProgressBugs || 0) : undefined },
    { value: "contact", label: "联系我们", count: k ? k.openContactTickets || 0 : undefined },
  ];
  const t = useSubTab("support", tabs);
  const label = tabs.find((x) => x.value === t.current)?.label || "客服与反馈";
  return (
    <div className="adm-page">
      <PageHeader title="客服与反馈" subtitle="用户沟通、Bug 反馈与联系工单" actions={<SubTabs label="客服与反馈分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {!t.allowed ? (
        <NoAccess page="support" sub={t.current} label={label} />
      ) : t.current === "chat" ? (
        <Chat focusId={t.args[0]} />
      ) : t.current === "bugs" ? (
        <Bugs focusId={t.args[0]} />
      ) : (
        <Contact focusId={t.args[0]} />
      )}
    </div>
  );
}
