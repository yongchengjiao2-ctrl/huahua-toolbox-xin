import { useState } from "react";
import type { ToolPageProps } from "@/registry/tools";
import { AiyouMovieStudio } from "./AiyouMovieStudio";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * 花花剪辑 Pro（无中间跳板直达比例封面 + AIYOUMOVIE 酷炫多光标暗黑 NLE + 内置 4 大 GitHub 开源剪辑 Skills + 官方算力计费）
 * 同时支持一键切换回传统分轨烧录面板或弹出独立任务栏大窗运行。
 */
export default function HuahuaEdit({ tool }: ToolPageProps) {
  const [classicMode, setClassicMode] = useState(false);

  if (classicMode) {
    return (
      <div style={{ position: "relative" }}>
        <div
          style={{
            position: "sticky",
            top: 0,
            zIndex: 40,
            padding: "6px 14px",
            display: "flex",
            justifyContent: "flex-end",
            background: "var(--surface-1)",
            borderBottom: "1px solid var(--border-subtle)",
          }}
        >
          <button
            type="button"
            onClick={() => setClassicMode(false)}
            style={{
              padding: "4px 12px",
              borderRadius: 8,
              border: "1px solid rgba(245, 184, 65, 0.45)",
              background: "linear-gradient(135deg, #f5b841, #df8b17)",
              color: "#171105",
              fontSize: 12,
              fontWeight: 700,
              cursor: "pointer",
            }}
          >
            ✦ 返回花花剪辑 Pro（多光标 AI 酷炫版）
          </button>
        </div>
        <EditingStudioShell tool={tool} initialMode="edit" />
      </div>
    );
  }

  return <AiyouMovieStudio onSwitchClassic={() => setClassicMode(true)} />;
}
