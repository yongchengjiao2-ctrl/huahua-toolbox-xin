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
        description="100% 无损 Raw JSON 拆分剪映母草稿（保留全部特效/滤镜/动画/关键帧 + 支持 jy-draftc.exe 加密草稿），接入 Silero v5.1.2 VAD 防切嘴间隙对齐，支持导出独立草稿与 FFmpeg 分集视频"
        badge={
          <div className="hh-row hh-gap-1">
            <Badge tone="accent">剪映小工具套件</Badge>
            <Badge tone="info">无损拆分 + Silero VAD 防切嘴</Badge>
          </div>
        }
      />

      <FlexibleSplitStudio defaultMode="by_company_preset" defaultSourceType="draft" />
    </Page>
  );
}
