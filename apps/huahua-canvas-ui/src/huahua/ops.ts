// HC-18：站长后台内嵌的画布运维（/yingce-canvas-admin/admin/…，由 core-engine yingce_canvas_ops_routes.go 校验站长后放行）。
// 与画布本体是同一份产物，main.tsx 按地址决定启动哪一个。
import { HUAHUA_OPS } from "./brand";

/** 与 apps/webmaster-admin-ui/src/pages/canvas/ops.tsx 的约定，改动要两边一起改。 */
export const OPS_MESSAGE = {
    /** iframe → 后台：当前运维页地址（不含部署前缀），后台据此同步导航和地址栏。 */
    route: "huahua-ops:route",
    /** iframe → 后台：运维 Cookie 失效，请后台重新换取。 */
    signedOut: "huahua-ops:signed-out",
    /** 后台 → iframe：切换运维页。 */
    navigate: "huahua-ops:navigate",
    /** 后台 → iframe：浅色 / 深色跟随后台。 */
    theme: "huahua-ops:theme",
} as const;

export function postToConsole(message: { type: string; [key: string]: unknown }) {
    if (!HUAHUA_OPS || window.parent === window) return;
    window.parent.postMessage(message, window.location.origin);
}
