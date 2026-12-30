import { Construction } from "lucide-react";
import { Card, EmptyState } from "@hh/ui";
import type { NavPage } from "@/nav";
import { PageHeader } from "./PageHeader";

export function Placeholder({ page }: { page: NavPage }) {
  return <div className="adm-page">
    <PageHeader title={page.label} subtitle={page.subtitle} />
    <Card padding="md" className="adm-placeholder">
      <EmptyState icon={<Construction />} tone="accent" title="该页面暂不可用" reason="请检查当前账号权限，或刷新后重试。" actions={null} />
    </Card>
  </div>;
}
