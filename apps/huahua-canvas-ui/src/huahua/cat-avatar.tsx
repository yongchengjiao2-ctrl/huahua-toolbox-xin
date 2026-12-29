// HC-27：花花画布助手的默认形象是花花小猫正脸，和 Logo 同一只。
//
// 站点外观里「内置动画包」（avatarType=bundle 且没有上传资源）原来指上游的蓝发小人视频。
// 站点配置和用户偏好的存储格式都不改，只在取用时换成小猫：没有改过形象的用户升级后直接看到小猫，
// 上传过动画包、Live2D，或者自己选过别的形象的都不受影响。
import type { CanvasAppearance } from "@/lib/canvas/agent-appearance";

export const HUAHUA_CAT_ID = "huahua-cat";
export const HUAHUA_CAT_CHOICE = `preset:${HUAHUA_CAT_ID}` as const;
export const HUAHUA_CAT_IMAGE = "/doll/presets/huahua-cat.webp";
/** 以前选过上游「默认小人」（classic）的：它的视频不再随产物发布，换成同一角色的静态形象「蓝狐」。 */
export const LEGACY_CLASSIC_CHOICE = "preset:bluefox" as const;
/** 正脸没有身体，同样的「形象高度」会显得大很多，按比例缩小；后台的高度设置仍然有效。 */
const CAT_HEIGHT_RATIO = 0.6;

/** 站点没有上传过自己的形象，用的是内置默认。 */
export function isBuiltinSiteAvatar(appearance: Pick<CanvasAppearance, "avatarType" | "avatarBundleResourceId">) {
    return appearance.avatarType === "bundle" && !appearance.avatarBundleResourceId;
}

export function withHuahuaDefaultAvatar(appearance: CanvasAppearance): CanvasAppearance {
    return isBuiltinSiteAvatar(appearance) ? { ...appearance, avatarType: "image", avatarImage: HUAHUA_CAT_IMAGE } : appearance;
}

export function isHuahuaCat(appearance: Pick<CanvasAppearance, "avatarType" | "avatarImage">) {
    return appearance.avatarType === "image" && appearance.avatarImage === HUAHUA_CAT_IMAGE;
}

export function huahuaCatHeight(preferred: number) {
    return Math.round(preferred * CAT_HEIGHT_RATIO);
}

export function HuahuaCat({ size, className }: { size: number; className?: string }) {
    return <img src={HUAHUA_CAT_IMAGE} width={size} height={size} className={className ? `huahua-cat ${className}` : "huahua-cat"} alt="" aria-hidden="true" draggable={false} />;
}
