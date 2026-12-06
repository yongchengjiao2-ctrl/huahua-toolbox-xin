import type { ToolPageProps } from "@/registry/tools";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * 花花剪辑（唯一完整 NLE 工作台入口）：
 * 真 HTML5 <video> HTTP 206 流播放 + 多轨时间线 + M27 自由画幅与双行独立高度字幕 +
 * 真实 FFmpeg MP4 烧录导出 + 剪映 6.0.1 真登记 + Codex 侧栏直连流 + 专业桌面版 WeftCut 一键拉起。
 */
export default function HuahuaEdit({ tool }: ToolPageProps) {
  return <EditingStudioShell tool={tool} initialMode="edit" />;
}
