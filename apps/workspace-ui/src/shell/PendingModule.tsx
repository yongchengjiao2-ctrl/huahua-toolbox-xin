import { Construction } from "lucide-react";
import { Page, PageHeader, EmptyState } from "@/ui";
import type { ResolvedTool } from "@/registry/tools";

/** 迁移期占位：模块尚未完成新版重构时显示 */
export function PendingModule({ tool }: { tool: ResolvedTool }) {
  const Icon = tool.Icon;
  return (
    <Page>
      <PageHeader icon={<Icon />} title={tool.name} description={tool.description} />
      <EmptyState cat title="这个工具正在换新装" description="新版界面即将上线。" icon={<Construction />} />
    </Page>
  );
}
