import { ArrowUpRight, Construction } from "lucide-react";
import { Button, Card, EmptyState } from "@hh/ui";
import { legacyUrl, type NavPage } from "@/nav";
import { PageHeader } from "@/components/PageHeader";

const TASK: Record<string, string> = { "UI-05": "UI-05 后台财务", "UI-06": "UI-06 其余页面迁移" };

/** 尚未迁移的页面：写明原因，并直达旧版对应页面 */
export function Placeholder({ page }: { page: NavPage }) {
  return (
    <div className="adm-page">
      <PageHeader title={page.label} subtitle={page.subtitle} />
      <Card padding="md" className="adm-placeholder">
        <EmptyState
          icon={<Construction />}
          tone="accent"
          title="迁移中，暂用旧版"
          reason={`这一页在「${TASK[page.owner] || page.owner}」里迁移到新版。在那之前，旧版后台里的功能照常可用，登录状态已共用，点下面直接打开。`}
          actions={page.legacy.map((l, i) => (
            <Button key={l.hash} variant={i === 0 ? "secondary" : "ghost"} iconRight={<ArrowUpRight />} onClick={() => location.assign(legacyUrl(l.hash))}>
              旧版 · {l.label}
            </Button>
          ))}
        />
      </Card>
    </div>
  );
}
