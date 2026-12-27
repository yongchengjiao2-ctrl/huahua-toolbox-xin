// 花花画布：先记下宿主传来的会话身份与进入方式，并从地址栏去掉 hh_*（见 src/huahua/sso.ts）。
import { HUAHUA_OPS } from "@/huahua/brand";
import { captureHuahuaEntry } from "@/huahua/sso";
import "@/huahua/huahua.css";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import { reportStartupLoadFailure } from "@/lib/chunk-recovery";
import { bootstrapAppearance } from "@/services/appearance-bootstrap";
import { isIsolatedPrevisRepro } from "@/lib/dev-repro";

if (!HUAHUA_OPS) captureHuahuaEntry();

if (HUAHUA_OPS) {
    // HC-18：站长后台内嵌的画布运维。
    void bootstrapAppearance().catch(() => undefined);
    void import("./huahua/ops-application").catch(reportStartupLoadFailure);
} else if (
    // The public film entry checks its availability independently of workspace bootstrap.
    /^\/welcome\/?$/.test(window.location.pathname)
) {
    void bootstrapAppearance().catch(() => undefined);
    void import("./welcome-application").catch(reportStartupLoadFailure);
} else {
    // The backend-free DEV lab must not make requests before AppProviders isolates it.
    const appearanceReady = isIsolatedPrevisRepro(import.meta.env.DEV, window.location.pathname) ? Promise.resolve() : bootstrapAppearance();
    void import("./application").catch(reportStartupLoadFailure);
    void appearanceReady.catch(() => undefined);
}
