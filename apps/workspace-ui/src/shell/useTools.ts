import { useMemo } from "react";
import { useSession } from "@/core/session";
import { useRoute } from "@/core/router";
import { resolveTools, SPACES, type ResolvedTool, type SpaceDef } from "@/registry/tools";

/** 合并后的工具列表（后端目录 + 前端注册表） */
export function useTools(): ResolvedTool[] {
  const catalog = useSession((s) => s.tools);
  return useMemo(
    () =>
      resolveTools(catalog).map((t) =>
        t.id === "team-chat"
          ? { ...t, name: "好友聊天", short: "好友聊天" }
          : t
      ),
    [catalog]
  );
}

export function useActiveTool(): { tool: ResolvedTool | undefined; space: SpaceDef | undefined } {
  const tools = useTools();
  const toolId = useRoute((s) => s.toolId);
  const tool = tools.find((t) => t.id === toolId) || tools.find((t) => t.id === "home");
  const space = tool ? SPACES.find((s) => s.id === tool.space) : undefined;
  return { tool, space };
}
