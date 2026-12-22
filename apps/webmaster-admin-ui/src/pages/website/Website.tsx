/* 网站、版本与公告：公告 · 网站与版本 · 音乐与影视（旧版 announcements / website / media） */
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, SubTabs, useSubTab } from "@/components/kit";
import { Announcements } from "./Announcements";
import { Media } from "./Media";
import { Site } from "./Site";

const TABS = [
  { value: "announcements", label: "公告" },
  { value: "site", label: "网站与版本" },
  { value: "media", label: "音乐与影视" },
];

export function WebsitePage() {
  const t = useSubTab("website", TABS);
  return (
    <div className="adm-page">
      <PageHeader title="网站、版本与公告" subtitle="官网、客户端版本、公告与音乐影视" actions={<SubTabs label="网站分栏" tabs={t.visible} value={t.current} onChange={(v) => t.set(v)} />} />
      {!t.allowed ? (
        <NoAccess page="website" sub={t.current} label={TABS.find((x) => x.value === t.current)!.label} />
      ) : t.current === "site" ? (
        <Site />
      ) : t.current === "media" ? (
        <Media />
      ) : (
        <Announcements focusId={t.args[0]} />
      )}
    </div>
  );
}
