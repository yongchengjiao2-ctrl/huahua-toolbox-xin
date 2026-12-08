import type { ToolPageProps } from "@/registry/tools";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * 花花剪辑（完整多轨精剪与独立桌面软件启动中枢）：
 * 桌面端自动拉起底部任务栏独立运行的「花花剪辑」软件窗口并提供全流程快捷入口；
 * 网页端内置真 HTML5 <video> HTTP 206 流播放 + 多轨时间线 + M27 自由画幅与双行独立高度字幕 +
 * 真实 FFmpeg MP4 烧录导出 + 剪映 6.0.1 真登记 + 花花剪辑 AI 直连流。
 */
export default function HuahuaEdit({ tool }: ToolPageProps) {
  return <EditingStudioShell tool={tool} initialMode="edit" />;
}
