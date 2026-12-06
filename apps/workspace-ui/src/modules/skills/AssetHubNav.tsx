import { Boxes, FileArchive, Music, Users } from "lucide-react";
import { navigate } from "@/core/router";
import { Button } from "@/ui";

export type AssetHubSection = "skills" | "characters" | "audio" | "bundles";

interface AssetHubNavProps {
  active: AssetHubSection;
  onSelectLocalView?: (view: "skills" | "bundles") => void;
}

export function AssetHubNav({ active, onSelectLocalView }: AssetHubNavProps) {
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
          📦 资产与Skill
        </span>
        <Button
          size="sm"
          variant={active === "skills" ? "primary" : "ghost"}
          icon={<Boxes size={13} />}
          onClick={() => {
            if (onSelectLocalView) onSelectLocalView("skills");
            else navigate("skill-hub", { sub: { view: "skills" } });
          }}
        >
          Skill 汇总
        </Button>
        <Button
          size="sm"
          variant={active === "characters" ? "primary" : "ghost"}
          icon={<Users size={13} />}
          onClick={() => navigate("ai-manga-assistant")}
        >
          角色视觉库
        </Button>
        <Button
          size="sm"
          variant={active === "audio" ? "primary" : "ghost"}
          icon={<Music size={13} />}
          onClick={() => navigate("audio-library")}
        >
          音效配乐库
        </Button>
        <Button
          size="sm"
          variant={active === "bundles" ? "primary" : "ghost"}
          icon={<FileArchive size={13} />}
          onClick={() => {
            if (onSelectLocalView) onSelectLocalView("bundles");
            else navigate("skill-hub", { sub: { view: "bundles" } });
          }}
        >
          安装包导入
        </Button>
      </div>
    </div>
  );
}
