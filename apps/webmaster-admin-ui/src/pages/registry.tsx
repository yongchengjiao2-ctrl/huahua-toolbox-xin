/* UI-06 迁移的页面。Shell 按 PageKey 渲染；UI-05 的财务页合入时在 Shell 里各自加分支即可，与此表互不影响 */
import "@/pages/ui06.css";
import type { ReactNode } from "react";
import type { PageKey } from "@/nav";
import { AgentsPage } from "@/pages/agents/Agents";
import { CanvasPage } from "@/pages/canvas/Canvas";
import { CanvasOpsPage } from "@/pages/canvas/ops";
import { OPS_KEYS } from "@/pages/canvas/ops-pages";
import { ChannelsPage } from "@/pages/channels/Channels";
import { FeaturesPage } from "@/pages/features/Features";
import { ReportPage } from "@/pages/report/Report";
import { RuntimePage } from "@/pages/runtime/Runtime";
import { SoundPage } from "@/pages/sound/Sound";
import { SupportPage } from "@/pages/support/Support";
import { SystemPage } from "@/pages/system/System";
import { WebsitePage } from "@/pages/website/Website";

export const UI06_PAGES: Partial<Record<PageKey, () => ReactNode>> = {
  runtime: () => <RuntimePage />,
  features: () => <FeaturesPage />,
  agents: () => <AgentsPage />,
  sound: () => <SoundPage />,
  channels: () => <ChannelsPage />,
  canvas: () => <CanvasPage />,
  // HC-18：同一个组件，切页时内嵌页不重新加载
  ...Object.fromEntries(OPS_KEYS.map((key) => [key, () => <CanvasOpsPage page={key} />])),
  support: () => <SupportPage />,
  website: () => <WebsitePage />,
  system: () => <SystemPage />,
  report: () => <ReportPage />,
};
