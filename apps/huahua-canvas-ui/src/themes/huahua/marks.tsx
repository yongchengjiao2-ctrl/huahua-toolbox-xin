import { useId } from "react";
import { motion } from "motion/react";

import { HUAHUA_LOGO } from "@/huahua/brand";

import type { ThemeSignalArtProps } from "../types";

/** 空状态 / 加载 / 错误图标：换成花花小猫；错误时右下角加一个危险色圆点。 */
export function HuahuaSignalArt({ error, reducedMotion }: ThemeSignalArtProps) {
    const uid = useId().replace(/[^a-zA-Z0-9_-]/g, "");
    return (
        <g>
            <defs>
                <clipPath id={`${uid}-clip`}>
                    <rect x="4" y="4" width="40" height="40" rx="12" />
                </clipPath>
            </defs>
            <motion.image
                href={HUAHUA_LOGO.medium}
                x="4"
                y="4"
                width="40"
                height="40"
                clipPath={`url(#${uid}-clip)`}
                preserveAspectRatio="xMidYMid slice"
                initial={reducedMotion ? false : { opacity: 0 }}
                animate={{ opacity: 1 }}
                transition={{ duration: 0.2, ease: "easeOut" }}
            />
            {error ? <circle cx="40" cy="40" r="5" fill="var(--status-error, #e5534b)" stroke="var(--background, #fff)" strokeWidth="2" /> : null}
        </g>
    );
}

/** 404 标题上方的图标。 */
export function HuahuaNotFoundEmblem() {
    return <img src={HUAHUA_LOGO.large} alt="" width={72} height={72} className="huahua-not-found-emblem mx-auto mb-5 rounded-2xl" draggable={false} />;
}
