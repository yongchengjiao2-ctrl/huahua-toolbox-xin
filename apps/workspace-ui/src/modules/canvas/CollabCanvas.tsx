import { useEffect, useState } from "react";
import type { ToolPageProps } from "@/registry/tools";
import { useRoute } from "@/core/router";
import { Page } from "@/ui";
import { EmbeddedYingceCanvasHost } from "./EmbeddedYingceCanvasHost";

/**
 * 花花画布（内置无限画布引擎 + 无中间页直达画布 + 一键独立大窗）
 * - 打开「花花画布」直接进入无限画布，无欢迎/目录中间页；
 * - 模型通道由花花后台统一配置，用户端仅需在顶栏「常用模型」一键选用偏好模型；
 * - 顶栏右侧提供「独立大窗」，一键在独立任务栏窗口或 /canvas/ 全屏运行。
 */
export default function CollabCanvas(_props: ToolPageProps) {
  const routeSub = useRoute((st) => st.sub);
  const roomId = String(routeSub.roomId || "").trim();
  // 只在打开时带上要进的画布；之后路由参数变化不重新加载画布，免得打断正在编辑的内容。
  const [targetRoomId, setTargetRoomId] = useState(roomId || undefined);
  useEffect(() => {
    if (roomId) setTargetRoomId(roomId);
  }, [roomId]);

  return (
    <Page width="flush">
      <EmbeddedYingceCanvasHost
        mode="embedded"
        initialRoomId={targetRoomId}
      />
    </Page>
  );
}
