import type { ToolPageProps } from "@/registry/tools";
import { EditingStudioShell } from "./EditingStudioShell";

/**
 * Codex 实时剪辑（已彻底废除旧版纯表单页，合并至唯一完整花花剪辑界面）：
 * - 桌面壳检测到原版 huahua-edit/engine/server.py 或 codex-edit/server.py 时，默认直接停靠呈现原版三栏 + 7 轨完整花花剪辑界面（含 M27 抽屉与置顶浮窗）；
 * - 无本地 Python 引擎或浏览器模式时，直接呈现完整真视频播放 + 多轨时间线 + M27 双行字幕 + 右侧默认展开 Codex 直连流与 MCP 13 工具执行流！
 */
export default function CodexEdit({ tool }: ToolPageProps) {
  return <EditingStudioShell tool={tool} initialMode="codex" />;
}
