// HC-18：站长后台内嵌的画布运维入口。只有运维页，没有画布、创作台、导航和访问统计。
import React, { useEffect } from "react";
import { createRoot } from "react-dom/client";
import "antd/dist/reset.css";
import "@/styles/globals.css";
import "@/styles/shared/model-picker.css";
import "@/styles/shared/overlays.css";
import "@/styles/shared/scrollbars.css";
import "@/themes/load";
import { createBrowserRouter, Navigate, Outlet, RouterProvider, useLocation } from "react-router";

import { RequireAuth } from "@/components/auth/require-auth";
import { AppProviders } from "@/components/layout/app-providers";
import AdminPage from "@/pages/admin";
import RouteErrorPage from "@/pages/route-error";
import { useThemeStore } from "@/stores/use-theme-store";
import { adminRoutes } from "./admin-routes";
import { HUAHUA_OPS_BASE_PATH } from "./brand";
import { OPS_MESSAGE, postToConsole } from "./ops";
import "./ops.css";

const router = createBrowserRouter(
    [
        {
            element: <OpsLayout />,
            errorElement: <RouteErrorPage />,
            children: [
                { path: "/admin", element: <AdminPage />, children: adminRoutes },
                { path: "*", element: <Navigate to="/admin" replace /> },
            ],
        },
    ],
    { basename: HUAHUA_OPS_BASE_PATH },
);

function OpsLayout() {
    const { pathname, search } = useLocation();
    useEffect(() => postToConsole({ type: OPS_MESSAGE.route, path: pathname, search }), [pathname, search]);
    return (
        <RequireAuth>
            <div className="huahua-ops h-dvh overflow-hidden">
                <Outlet />
            </div>
        </RequireAuth>
    );
}

window.addEventListener("message", (event: MessageEvent) => {
    if (event.origin !== window.location.origin || event.source !== window.parent) return;
    const data = event.data as { type?: string; path?: unknown; theme?: unknown } | null;
    if (data?.type === OPS_MESSAGE.theme && (data.theme === "light" || data.theme === "dark")) useThemeStore.getState().setTheme(data.theme);
    if (data?.type === OPS_MESSAGE.navigate && typeof data.path === "string" && /^\/admin(?:\/|$)/.test(data.path)) void router.navigate(data.path, { replace: true });
});

document.body.style.fontFamily = '"SF Pro Display","SF Pro Text","PingFang SC","Microsoft YaHei","Helvetica Neue",sans-serif';

createRoot(document.getElementById("root")!).render(
    <React.StrictMode>
        <AppProviders>
            <RouterProvider router={router} />
        </AppProviders>
    </React.StrictMode>,
);
