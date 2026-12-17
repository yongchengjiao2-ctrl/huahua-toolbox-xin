import { useMemo } from "react";
import { useSession } from "@/core/session";
import { useRoute } from "@/core/router";
import { resolveTools, SPACES, type ResolvedTool, type SpaceDef } from "@/registry/tools";

const NAME_OVERRIDES: Record<string, string> = {
  "team-chat": "好友聊天",
  "huahua-edit": "花花剪辑",
  "codex-edit": "花花剪辑",
  "cover-generator": "封面生成",
  "copywriting": "文案处理",
  "series-workflow": "智能分集",
  "831-episode-download": "831 工具箱",
  "skill-hub": "资产与 Skill 库",
  "entertainment-suite": "影音与单机游戏",
  "overseas-drama-ranking": "剧查查热榜",
  "tts-studio": "TTS 配音 1/2",
  "review-workspace": "审片交付",
  "video-sequence-rename": "视频重命名",
  "first-frame": "首帧替换",
  "jianying-batch": "剪映批处理",
  "jianying-draft-library": "剪映草稿库",
};

/** 合并后的工具列表（后端目录 + 前端注册表） */
export function useTools(): ResolvedTool[] {
  const catalog = useSession((s) => s.tools);
  const entries = useSession((s) => s.publishedEntries);
  return useMemo(
    () =>
      resolveTools(catalog).filter(t => !entries || t.id === "home" || t.hidden || entries.has(t.id)).map((t) => {
        const override = NAME_OVERRIDES[t.id];
        return override ? { ...t, name: override, short: override } : t;
      }),
    [catalog, entries]
  );
}

/** 仅返回可在导航、切换条与搜索中展示的非隐藏工具 */
export function useVisibleTools(): ResolvedTool[] {
  const tools = useTools();
  return useMemo(() => tools.filter((t) => !t.hidden), [tools]);
}

export function useActiveTool(): { tool: ResolvedTool | undefined; space: SpaceDef | undefined } {
  const tools = useTools();
  const toolId = useRoute((s) => s.toolId);
  const tool = tools.find((t) => t.id === toolId) || tools.find((t) => t.id === "home");
  const space = tool ? SPACES.find((s) => s.id === tool.space) : undefined;
  return { tool, space };
}
