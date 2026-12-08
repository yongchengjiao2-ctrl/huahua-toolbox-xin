import type { ToolPageProps } from "@/registry/tools";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * 花花剪辑 · AI 实时剪辑入口：
 * 桌面端自动拉起底部任务栏独立运行的「花花剪辑」软件窗口（不内嵌黑框遮挡侧栏）并提供全流程工作流快捷卡片；
 * 网页端提供全屏真视频流播放 + 多轨时间线 + M27 双行字幕 + 右侧花花剪辑 AI 对话流。
 */
export default function CodexEdit({ tool }: ToolPageProps) {
  return <EditingStudioShell tool={tool} initialMode="ai" />;
}
