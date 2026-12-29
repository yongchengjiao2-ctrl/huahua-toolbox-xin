// 登录、注册、找回密码界面在花花画布里一律不出现：账号来自花花工具箱（core-engine 注入 X-Huahua-* 头）。
import { useEffect } from "react";
import { Button, Modal } from "antd";
import { Navigate } from "react-router";

import { useAuthDialogStore } from "@/stores/use-auth-dialog-store";
import { HUAHUA_BRAND, HUAHUA_LOGO, HUAHUA_OPS } from "./brand";
import { postToHost } from "./host-bridge";
import { OPS_MESSAGE, postToConsole } from "./ops";

/** /login、/register、/forgot-password：直接回到首页。 */
export function HuahuaAuthRedirect() {
    return <Navigate to="/" replace />;
}

function SignInNotice() {
    return (
        <div className="flex flex-col items-center gap-3 px-2 py-4 text-center">
            <img src={HUAHUA_LOGO.large} alt="" width={72} height={72} className="rounded-2xl" draggable={false} />
            <h2 className="m-0 text-lg font-semibold">请从{HUAHUA_BRAND.hostName}打开{HUAHUA_BRAND.name}</h2>
            <p className="m-0 max-w-sm text-sm leading-6 text-foreground/60">
                {HUAHUA_BRAND.name}使用{HUAHUA_BRAND.hostName}的账号，不需要单独注册或登录。请在{HUAHUA_BRAND.hostName}里登录后，点击「{HUAHUA_BRAND.name}」进入。
            </p>
        </div>
    );
}

/** 受保护页面没有识别到花花账号时显示（替代上游的登录跳转）。 */
export function HuahuaSignInRequired({ next }: { next: string }) {
    useEffect(() => {
        if (HUAHUA_OPS) postToConsole({ type: OPS_MESSAGE.signedOut });
        else postToHost({ type: "huahua:request-login", next });
    }, [next]);
    if (HUAHUA_OPS) return <main className="flex h-dvh items-center justify-center bg-background text-sm text-foreground/60">登录已失效，请重新登录花花站长后台。</main>;
    return (
        <main className="flex h-dvh items-center justify-center bg-background text-foreground">
            <SignInNotice />
        </main>
    );
}

/** 替代上游全局登录弹窗：有代码请求登录时，只提示去花花工具箱登录。 */
export function HuahuaAuthDialogHost() {
    const open = useAuthDialogStore((state) => state.open);
    const next = useAuthDialogStore((state) => state.next);
    const close = useAuthDialogStore((state) => state.closeDialog);
    useEffect(() => {
        if (open) postToHost({ type: "huahua:request-login", next: next || "/" });
    }, [next, open]);
    return (
        <Modal open={open} onCancel={close} footer={<Button onClick={close}>知道了</Button>} width={420} centered>
            <SignInNotice />
        </Modal>
    );
}
