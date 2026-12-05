import { Boxes } from "lucide-react";
import { Page, PageHeader, EmptyState, Badge } from "@/ui";
import type { ToolPageProps } from "@/registry/tools";

/** 后端目录新增、但前端尚未登记的工具：通用信息页（向前兼容） */
export default function GenericToolPage({ tool }: ToolPageProps) {
  return (
    <Page width="medium">
      <PageHeader
        icon={<Boxes />}
        title={tool.name}
        badge={tool.badge ? <Badge tone="accent">{tool.badge}</Badge> : undefined}
        description={tool.description}
      />
      <EmptyState
        cat
        title="该工具需要更新客户端后使用"
        description={`工具 ID：${tool.id}${tool.legacySource ? ` · 来源：${tool.legacySource}` : ""}。请升级花花工具箱到最新版本。`}
      />
    </Page>
  );
}
