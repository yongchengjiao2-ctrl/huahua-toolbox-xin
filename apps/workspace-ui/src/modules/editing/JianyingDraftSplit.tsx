import type { ToolPageProps } from "@/registry/tools";
import { Badge, Page, PageHeader } from "@/ui";
import { FlexibleSplitStudio } from "./FlexibleSplitStudio";
import { SandboxBar } from "./SandboxBar";

export default function JianyingDraftSplit({ tool }: ToolPageProps) {
  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持按目标集数、单集时长、手动标记点、剧本章节与公司模板 5 种完全自由分集模式，自动对白防腰斩并一键输出独立剪映草稿与核对清单"
        badge={<Badge tone="accent">5 模式自由分集引擎</Badge>}
      />

      <SandboxBar />

      <FlexibleSplitStudio defaultMode="by_company_preset" />
    </Page>
  );
}
