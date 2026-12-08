import { useEffect, useRef, useState } from "react";
import type { ToolPageProps } from "@/registry/tools";
import { useRoute } from "@/core/router";
import { Page } from "@/ui";
import { HuahuaCanvasStudio } from "./workbench/HuahuaCanvasStudio";

/**
 * 花花画布（工具箱内一体直用 + 一键独立窗口运行双模）
 * - 在花花工具箱内点击「漫剧创作 -> 花花画布」即可直接使用完整 1:1 影策架构工作台（创作 / 短剧制作7大工序 / 自由画布 / 关联画布 / 资产 / 技能 / 创作历史 / 内置设置计费）；
 * - 顶栏右侧同时提供「独立窗口打开」，一键在 /canvas/ 或 HuahuaCanvas.exe 独立进程全屏运行，账本、API节点与项目资产 100% 实时互通。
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
      <HuahuaCanvasStudio
        mode="embedded"
        initialRoomId={targetRoomId}
        importedBannerText={importedText}
      />
    </Page>
  );
}
