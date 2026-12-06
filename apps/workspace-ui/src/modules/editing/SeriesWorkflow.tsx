import { useState } from "react";
import { Layers, Split } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { Badge, Page, PageHeader, Tabs } from "@/ui";
import { FlexibleSplitStudio } from "./FlexibleSplitStudio";
import { ProductionWorkflowView } from "./ProductionWorkflow";
import { SandboxBar } from "./SandboxBar";

/**
 * 剧集分集工作流：
 * 集成「5 模式自由分集工作台（按集数 / 按时长 / 按标记点 / 按章节 / 按公司模板）」
 * 以及「四通道全套制作工作流（分集 / 封面 / 预告 / 推剧 + 断点续作）」。
 */
export default function SeriesWorkflow({ tool }: ToolPageProps) {
  const [tab, setTab] = useState<"flexible" | "workflow">("flexible");

  if (tab === "workflow") {
    return (
      <div className="hh-col" style={{ height: "100%" }}>
        <div style={{ padding: "12px 20px 0", background: "var(--bg)" }}>
          <Tabs
            value={tab}
            onChange={setTab}
            items={[
              { value: "flexible", label: "全模式自由分集（Silero VAD 防切嘴）", icon: <Split size={14} /> },
              { value: "workflow", label: "四通道全套制作工作流（2K MP4 + ffprobe 续传 + PS 封面）", icon: <Layers size={14} /> },
            ]}
          />
        </div>
        <ProductionWorkflowView tool={tool} forceSplit />
      </div>
    );
  }

  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持按时长、按集数、按大小、按场景、按台词、按标记点、按章节与公司模板全模式自由分集，内置 Silero VAD 防切嘴与真实 FFmpeg 切分视频导出"
        badge={<Badge tone="accent">Silero VAD + 真实 FFmpeg 分集</Badge>}
      />

      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { value: "flexible", label: "全模式自由分集（Silero VAD 防切嘴）", icon: <Split size={14} /> },
          { value: "workflow", label: "四通道全套制作工作流（2K MP4 + ffprobe 续传 + PS 封面）", icon: <Layers size={14} /> },
        ]}
      />

      <SandboxBar />

      <FlexibleSplitStudio defaultMode="by_duration" />
    </Page>
  );
}
