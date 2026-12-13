import type { ToolPageProps } from "@/registry/tools";
import { Badge, Page, PageHeader } from "@/ui";
import { FlexibleSplitStudio } from "./FlexibleSplitStudio";
import { useEditingRuntime } from "./SandboxBar";

export interface JianyingDraftSplitProps extends ToolPageProps {
  /** 嵌入智能分集标签页时隐藏外层 Page 与重复页头 */
  embedded?: boolean;
}

export default function JianyingDraftSplit({ tool, embedded = false }: JianyingDraftSplitProps) {
  useEditingRuntime();

  if (embedded) {
    return <FlexibleSplitStudio defaultMode="by_company_preset" defaultSourceType="draft" />;
  }

  return (
    <Page width="full">
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="把剪映长草稿拆成每集草稿，特效和关键帧都保留"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone="accent">剪映小工具套件</Badge>
            <Badge tone="info">无损拆分</Badge>
          </div>
        }
      />

      <FlexibleSplitStudio defaultMode="by_company_preset" defaultSourceType="draft" />
    </Page>
  );
}
