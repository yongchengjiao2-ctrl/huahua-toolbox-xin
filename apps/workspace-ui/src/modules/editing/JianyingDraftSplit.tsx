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
        description="100% 无损 Raw JSON 拆分（保留全部特效/滤镜/动画/关键帧 + 支持 jy-draftc.exe 加密草稿），接入 Silero v5.1.2 VAD 防切嘴间隙对齐，支持导出独立草稿与 FFmpeg 分集视频"
        badge={<Badge tone="accent">无损拆分 + Silero VAD 防切嘴</Badge>}
      />

      <SandboxBar />

      <FlexibleSplitStudio defaultMode="by_company_preset" />
    </Page>
  );
}
