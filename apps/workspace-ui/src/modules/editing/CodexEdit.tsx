import type { ToolPageProps } from "@/registry/tools";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * 花花剪辑 · AI 剪辑工作台：
 * 全屏真视频流播放 + 多轨时间线 + M27 双行字幕 + 右侧默认展开 AI 剪辑对话流与 MCP 13 项剪辑工具；
 * 桌面端若检测到本机原生引擎则自动无缝停靠三栏 + 7 轨工作台。
 */
export default function CodexEdit({ tool }: ToolPageProps) {
  return <EditingStudioShell tool={tool} initialMode="codex" />;
}
