import { Calculator, Clock, Download, FilePlus2, FileText, FolderUp, Sparkles } from "lucide-react";
import { navigate } from "@/core/router";
import { Button } from "@/ui";

export type Assistant831Category =
  | "add"
  | "analysis"
  | "assets"
  | "generation"
  | "download"
  | "cost";

interface Assistant831NavProps {
  active: Assistant831Category;
  onSelectEpisodeSubTab?: (tab: "download" | "generation" | "cost") => void;
}

const ITEMS: Array<{
  key: Assistant831Category;
  label: string;
  toolId: string;
  sub?: Record<string, string>;
  icon: typeof FilePlus2;
}> = [
  { key: "add", label: "添加剧本", toolId: "831-add-script", icon: FilePlus2 },
  { key: "analysis", label: "批量分析", toolId: "831-batch-analysis", icon: Sparkles },
  { key: "assets", label: "资产管理", toolId: "831-asset-upload", icon: FolderUp },
  { key: "generation", label: "定时生视频", toolId: "831-episode-download", sub: { tab: "generation" }, icon: Clock },
  { key: "download", label: "剧集下载", toolId: "831-episode-download", sub: { tab: "download" }, icon: Download },
  { key: "cost", label: "费用统计", toolId: "831-episode-download", sub: { tab: "cost" }, icon: Calculator },
];

export function Assistant831Nav({ active, onSelectEpisodeSubTab }: Assistant831NavProps) {
  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        justifyContent: "space-between",
        gap: 8,
        padding: "8px 14px",
        borderBottom: "1px solid var(--border)",
        background: "var(--surface)",
        flexWrap: "wrap",
      }}
    >
      <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
        <span style={{ fontSize: 12, fontWeight: 700, color: "var(--accent)", marginRight: 4 }}>
          ⚡ 831 助手
        </span>
        {ITEMS.map((item) => {
          const Icon = item.icon;
          const isActive = item.key === active;
          return (
            <Button
              key={item.key}
              size="sm"
              variant={isActive ? "primary" : "ghost"}
              icon={<Icon size={13} />}
              onClick={() => {
                if (
                  onSelectEpisodeSubTab &&
                  (item.key === "generation" || item.key === "download" || item.key === "cost")
                ) {
                  onSelectEpisodeSubTab(item.key);
                  navigate("831-episode-download", { sub: { tab: item.key } });
                  return;
                }
                navigate(item.toolId, item.sub ? { sub: item.sub } : undefined);
              }}
            >
              {item.label}
            </Button>
          );
        })}
      </div>

      <div style={{ display: "flex", alignItems: "center", gap: 4 }}>
        <Button size="sm" variant="secondary" icon={<FileText size={12} />} onClick={() => navigate("831-script-download")}>
          剧本导出
        </Button>
        <Button size="sm" variant="secondary" onClick={() => navigate("script-viewer")}>
          剧本阅读
        </Button>
      </div>
    </div>
  );
}
