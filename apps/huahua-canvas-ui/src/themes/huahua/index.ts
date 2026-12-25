import { registerThemePack } from "../registry";
import type { ThemePack } from "../types";

import { HuahuaNotFoundEmblem, HuahuaSignalArt } from "./marks";
import { HUAHUA_SKIN, HUAHUA_SKIN_ID } from "./skin";

import "./theme.css";

/**
 * 花花主题包：花花画布的默认皮肤（后端没选皮肤时由 src/huahua/policy.ts 换成它）。
 * 配色走皮肤令牌；空状态与 404 图标换成花花小猫，样式挂在 html[data-skin="huahua"] 下。
 */
export const huahuaTheme: ThemePack = {
    id: HUAHUA_SKIN_ID,
    name: "花花",
    skin: HUAHUA_SKIN,
    signalArt: HuahuaSignalArt,
    notFound: { emblem: HuahuaNotFoundEmblem },
};

registerThemePack(huahuaTheme);

export default huahuaTheme;
