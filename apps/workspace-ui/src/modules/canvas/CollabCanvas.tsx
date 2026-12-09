import { useEffect, useRef, useState } from "react";
import type { ToolPageProps } from "@/registry/tools";
import { useRoute } from "@/core/router";
import { Page } from "@/ui";
import { EmbeddedYingceCanvasHost } from "./EmbeddedYingceCanvasHost";

/**
 * 花花画布（内置真实影策无限画布引擎 + 无中间页直达画布 + 一键独立大窗）
 * - 打开「花花画布」直接进入无限画布，无欢迎/目录中间页；
 * - 模型通道由花花后台统一配置，用户端仅需在顶栏「常用模型」一键选用偏好模型；
 * - 顶栏右侧提供「独立大窗」，一键在独立任务栏窗口或 /canvas/ 全屏运行。
 */
export default function CollabCanvas(_props: ToolPageProps) {
  const routeSub = useRoute((st) => st.sub);
  const handledNonceRef = useRef("");
  const [targetRoomId, setTargetRoomId] = useState<string | undefined>(undefined);
  const [importedText, setImportedText] = useState<string | undefined>(undefined);

  useEffect(() => {
    const skillId = String(routeSub.importedSkillId || "").trim();
    const rid = String(routeSub.roomId || "").trim();
    if (!skillId && !rid) return;
    const nonce = String(routeSub.importNonce || skillId || rid);
    if (handledNonceRef.current === nonce) return;
    handledNonceRef.current = nonce;

    if (rid) setTargetRoomId(rid);
    if (skillId) {
      const name = String(routeSub.importedSkillName || skillId);
      setImportedText(`已载入技能「${name}」`);
    }
  }, [
    routeSub.importNonce,
    routeSub.importedSkillId,
    routeSub.importedSkillName,
    routeSub.roomId,
  ]);

  return (
    <Page width="flush">
      <EmbeddedYingceCanvasHost
        mode="embedded"
        initialRoomId={targetRoomId}
        importedBannerText={importedText}
      />
    </Page>
  );
}
