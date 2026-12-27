// HC-17：设置 → 个人信息。花花画布只用工具箱账号，密码、邮箱、手机号、第三方绑定都不在画布里改（引擎侧接口已关闭）。
import { ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Callout } from "@/components/ui/product/callout";

export function HuahuaAccountNotice() {
    const { t } = useTranslation();
    return (
        <Callout tone="info" icon={ShieldCheck} title={t("account.settings.profile.huahuaTitle")}>
            {t("account.settings.profile.huahuaHint")}
        </Callout>
    );
}
