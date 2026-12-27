// HC-17：花花环境下的「画布运维」（上游 /admin）。
// - 账号、支付、积分、返佣、短信邮件、上游在线升级：花花里由工具箱和站长后台统一管理，引擎侧也已锁定，
//   菜单里不显示；直接打开地址时给出说明，不再展示点了没用的上游页面。
// - 渠道与模型：官方渠道由站长后台下发、在这里只读，换成同步状态 + 模型清单（huahua/admin-channels.tsx）。
import { Alert, Button } from "antd";
import { ArrowLeft } from "lucide-react";
import { lazy, type ReactNode } from "react";
import { Link } from "react-router";

import { AdminPageFrame } from "@/pages/admin/components/admin-shell";

const HuahuaChannelsPage = lazy(() => import("./admin-channels"));

type ManagedPage = { title: string; where: string };

const TOOLBOX_ACCOUNT = "花花画布只用花花工具箱账号登录，注册、密码、短信和邮箱都在花花工具箱里处理。";
const TOOLBOX_CREDITS = "花花画布的积分、充值、会员和扣费都走花花积分账本，画布自己的积分和支付不启用。请在花花站长后台的会员、订单与价格页面处理。";
const TOOLBOX_MODELS = "模型、请求协议和售价由花花站长后台「AI 服务 → 花花画布」统一配置，并自动同步给画布。";

const MANAGED_PAGES: Record<string, ManagedPage> = {
    "/admin/payments": { title: "支付充值", where: TOOLBOX_CREDITS },
    "/admin/redemption-codes": { title: "兑换码", where: TOOLBOX_CREDITS },
    "/admin/credit-operations": { title: "积分运营", where: TOOLBOX_CREDITS },
    "/admin/user-groups": { title: "用户分组", where: TOOLBOX_CREDITS },
    "/admin/referral": { title: "推广中心", where: "花花画布不开放上游的推广返佣。" },
    "/admin/login-logs": { title: "登录日志", where: TOOLBOX_ACCOUNT },
    "/admin/email-logs": { title: "邮件记录", where: TOOLBOX_ACCOUNT },
    "/admin/settings/access": { title: "登录与注册", where: TOOLBOX_ACCOUNT },
    "/admin/settings/sms": { title: "短信与验证码", where: TOOLBOX_ACCOUNT },
    "/admin/settings/email": { title: "邮件服务", where: TOOLBOX_ACCOUNT },
    "/admin/settings/system-update": { title: "系统更新", where: "花花画布随花花工具箱安装包一起升级，不能在这里单独在线更新。" },
    "/admin/request-protocols": { title: "请求协议", where: TOOLBOX_MODELS },
    "/admin/models": { title: "前台模型", where: TOOLBOX_MODELS },
};

function managedPage(pathname: string): ManagedPage | undefined {
    const path = pathname.replace(/\/+$/, "");
    return MANAGED_PAGES[path];
}

/** 菜单与后台搜索里去掉由花花统一管理的页面。 */
export function huahuaAdminNavVisible(path: string) {
    return !managedPage(path);
}

/** 花花接管的后台页面；返回 null 时照常显示上游页面。 */
export function huahuaAdminPage(pathname: string): ReactNode {
    if (pathname.replace(/\/+$/, "") === "/admin/channels") return <HuahuaChannelsPage />;
    const page = managedPage(pathname);
    if (!page) return null;
    return (
        <AdminPageFrame title={page.title}>
            <Alert
                className="huahua-admin-managed"
                type="info"
                showIcon
                message="这一项由花花工具箱统一管理"
                description={page.where}
                action={
                    <Link to="/admin">
                        <Button size="small" icon={<ArrowLeft className="size-3.5" />}>
                            返回运行总览
                        </Button>
                    </Link>
                }
            />
        </AdminPageFrame>
    );
}
