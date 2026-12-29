// 画布顶栏的花花定制（从旧编译产物移植）：
// - 「常用模型」：模型通道与密钥由花花站长后台统一配置，用户只选日常偏好的模型；
// - 「独立大窗」：内嵌在工具箱里时，请宿主在独立任务栏大窗口中打开当前画布（postMessage huahua:open-standalone-canvas）。
import { useState } from "react";
import { Button, Modal } from "antd";
import { Boxes, ExternalLink } from "lucide-react";

import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { ModelDefaultGrid } from "@/pages/settings/model-default-grid";
import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { HUAHUA_BRAND, HUAHUA_LOGO } from "./brand";
import { canOpenStandaloneCanvas, openStandaloneCanvasWindow } from "./host-bridge";

export function HuahuaCanvasTopBarActions({ color, accent }: { color: string; accent: string }) {
    const [modelsOpen, setModelsOpen] = useState(false);
    const config = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const standaloneAvailable = canOpenStandaloneCanvas();
    return (
        <>
            <Tooltip title="选择常用 AI 模型（站长后台统一配置通道）">
                <Button type="text" className="canvas-topbar-action !h-9 !rounded-xl !px-2.5 !font-medium" style={{ color }} icon={<Boxes className="size-4" />} onClick={() => setModelsOpen(true)} aria-label="常用模型">
                    <span className="hidden lg:inline">常用模型</span>
                </Button>
            </Tooltip>
            {standaloneAvailable ? (
                <Tooltip title={`在独立任务栏大窗口中打开${HUAHUA_BRAND.name}`}>
                    <Button type="text" className="canvas-topbar-action !h-9 !rounded-xl !px-2.5 !font-semibold" style={{ color: accent }} icon={<ExternalLink className="size-4" />} onClick={() => openStandaloneCanvasWindow()} aria-label="打开独立大窗">
                        <span className="hidden lg:inline">独立大窗</span>
                    </Button>
                </Tooltip>
            ) : null}
            <Modal
                open={modelsOpen}
                onCancel={() => setModelsOpen(false)}
                footer={null}
                width={860}
                destroyOnHidden
                title={
                    <div className="flex items-center gap-2.5">
                        <img src={HUAHUA_LOGO.small} alt="" className="size-6 rounded-md" />
                        <div>
                            <div className="text-base font-semibold">选择常用 AI 模型</div>
                            <div className="text-xs font-normal opacity-65">模型通道与算力密钥由花花站长后台统一配置，您只需选用日常偏好的生图、生视频、文本与配音模型</div>
                        </div>
                    </div>
                }
            >
                <div className="max-h-[70vh] overflow-y-auto pr-1 pt-2">
                    <ModelDefaultGrid config={config} onChange={(key, model) => updateConfig(key, model)} />
                </div>
            </Modal>
        </>
    );
}
