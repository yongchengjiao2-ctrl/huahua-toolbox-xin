// 花花画布 → 关于 → 开源许可。LICENSE、NOTICE 原文直接从 third_party/open-ai-canvas 读取，一字不改。
import { useState } from "react";
import { Segmented } from "antd";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import licenseText from "../../../../third_party/open-ai-canvas/LICENSE?raw";
import noticeText from "../../../../third_party/open-ai-canvas/NOTICE?raw";
import { HUAHUA_BRAND, HUAHUA_LOGO, UPSTREAM_ATTRIBUTION } from "./brand";

type LicenseTab = "license" | "notice";

export default function HuahuaAboutPage() {
    const [tab, setTab] = useState<LicenseTab>("license");
    const version = import.meta.env.VITE_APP_VERSION || "";
    return (
        <WorkspacePage className="huahua-about-page">
            <div className="studio-band">
                <PageHeader title={`关于${HUAHUA_BRAND.name}`} description={HUAHUA_BRAND.description} />
            </div>
            <section className="mx-auto flex w-full max-w-4xl flex-col gap-6 px-1 pb-10">
                <div className="flex items-center gap-4">
                    <img src={HUAHUA_LOGO.large} alt="" width={64} height={64} className="rounded-2xl" draggable={false} />
                    <div className="min-w-0">
                        <div className="text-lg font-semibold">{HUAHUA_BRAND.name}</div>
                        <div className="text-sm text-foreground/55">
                            {HUAHUA_BRAND.englishName}
                            {version ? ` · 基于上游 ${version}` : ""}
                        </div>
                    </div>
                </div>

                <div id="licenses" className="flex flex-col gap-3">
                    <h2 className="m-0 text-base font-semibold">开源许可</h2>
                    <p className="m-0 text-sm leading-7 text-foreground/75">
                        {HUAHUA_BRAND.name}基于 {UPSTREAM_ATTRIBUTION.project}（{UPSTREAM_ATTRIBUTION.authors}），按 {UPSTREAM_ATTRIBUTION.license} 使用、修改与分发。
                        其中的 3D 世界引擎（world engine / 3D previs stage）版权归上海造梦星辰数字科技有限公司所有，按 MIT 许可证授权，声明全文见下方 NOTICE。
                        上游源码：
                        <a href={UPSTREAM_ATTRIBUTION.repository} target="_blank" rel="noreferrer">
                            {UPSTREAM_ATTRIBUTION.repository}
                        </a>
                        （提交 <code>{UPSTREAM_ATTRIBUTION.commit.slice(0, 8)}</code>）。模型图标中的各厂商名称与 Logo 归各自所有者，仅用于标识模型。
                    </p>
                    <Segmented<LicenseTab>
                        value={tab}
                        onChange={setTab}
                        options={[
                            { value: "license", label: "LICENSE" },
                            { value: "notice", label: "NOTICE" },
                        ]}
                    />
                    <pre className="huahua-about-license" aria-label={tab === "license" ? "LICENSE 原文" : "NOTICE 原文"}>
                        {tab === "license" ? licenseText : noticeText}
                    </pre>
                </div>
            </section>
        </WorkspacePage>
    );
}
