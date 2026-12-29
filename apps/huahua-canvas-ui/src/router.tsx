import { lazy, Suspense, type ReactNode } from "react";
import { createBrowserRouter, Navigate, Outlet, redirectDocument, useLocation, type RouteObject } from "react-router";

import { AuthDialogHost } from "@/components/auth/auth-dialog-host";
import { RequireAuth } from "@/components/auth/require-auth";
import { RequireSkillAdmin } from "@/components/auth/require-skill-admin";
// 功能开关守卫包在页面 Suspense 之外，懒加载会让整个工作区退回全屏加载页；体积很小，直接静态引入。
import { RequireFeature } from "@/components/auth/require-feature";
import { FullScreenLoader, WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";
import { StudioOpening } from "@/pages/projects/studio/studio-opening";
import { workspaceRoutePages } from "@/lib/workspace-route-modules";
import { preloadableLazy } from "@/lib/preloadable-lazy";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import { AuthScene } from "@/pages/auth/auth-scene";
import RouteErrorPage from "@/pages/route-error";
import { isGuestWorkspacePath } from "@/lib/guest-workspace";
import { teamIdFromPath } from "@/lib/team-query-keys";
import { workspacePagePath, workspaceTeamId } from "@/lib/workspace-routes";
import { HUAHUA_SSO_ONLY } from "@/huahua/policy";
import { APP_BASE_PATH } from "@/huahua/brand";
import { HuahuaAuthDialogHost, HuahuaAuthRedirect } from "@/huahua/auth-gate";
import { HuahuaWalletHost } from "@/huahua/wallet";

const HuahuaOpsMovedPage = preloadableLazy(() => import("@/huahua/ops-moved"));
const HuahuaAboutPage = preloadableLazy(() => import("@/huahua/about-page"));
const AssetsPage = workspaceRoutePages.assets;
const LoginPage = preloadableLazy(() => import("@/pages/auth/login"));
const RegisterPage = preloadableLazy(() => import("@/pages/auth/register"));
const ForgotPasswordPage = preloadableLazy(() => import("@/pages/auth/forgot-password"));
const CanvasPage = workspaceRoutePages.canvas;
const CanvasProjectPage = workspaceRoutePages.canvasProject;
const SharedCanvasPage = preloadableLazy(() => import("@/pages/canvas/shared"));
const ArkPortraitResultPage = preloadableLazy(() => import("@/pages/ark-portrait-result"));
const CreatePage = workspaceRoutePages.create;
const EcommercePage = workspaceRoutePages.ecommerce;
const ImageWorkbenchPage = workspaceRoutePages.imageWorkbench;
const MediaParsePage = workspaceRoutePages.mediaParse;
const VideoWorkbenchPage = workspaceRoutePages.videoWorkbench;
const NotFound = preloadableLazy(() => import("@/pages/not-found"));
const SkillsPage = workspaceRoutePages.skills;
const SkillWorkbenchPage = workspaceRoutePages.skillWorkbench;
const PluginsPage = workspaceRoutePages.plugins;
const EagleLibraryPage = workspaceRoutePages.eagleLibrary;
const BridgePage = workspaceRoutePages.bridge;
const BridgePairPage = workspaceRoutePages.bridgePair;
const TasksPage = workspaceRoutePages.tasks;
const ProjectsPage = workspaceRoutePages.projects;
const ProjectDetailPage = workspaceRoutePages.projectDetail;
const ProjectCreatePage = workspaceRoutePages.projectCreate;
const SettingsPage = workspaceRoutePages.settings;
const ReferralPage = workspaceRoutePages.referral;
const UserLayout = preloadableLazy(() => import("@/layouts/user-layout"));
const TeamsPage = preloadableLazy(() => import("@/pages/teams"));
const TeamWorkspacePage = preloadableLazy<object>(() => import("@/pages/teams").then((module) => ({ default: module.TeamWorkspacePage })));
// HC-09：团队成员与团队钱包用花花版（名单只读、钱包显示花花团队积分池），管理操作跳工具箱。
const TeamMembersPage = preloadableLazy<object>(() => import("@/huahua/teams").then((module) => ({ default: module.HuahuaTeamMembersPane })));
const TeamWalletPage = preloadableLazy<object>(() => import("@/huahua/teams").then((module) => ({ default: module.HuahuaTeamWalletPane })));

function deferred(element: ReactNode, fallback: ReactNode = <WorkspaceRouteLoader />) {
    return <Suspense fallback={fallback}>{element}</Suspense>;
}

function fullScreenDeferred(element: ReactNode) {
    return <Suspense fallback={<FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />}>{element}</Suspense>;
}

function AuthenticatedWorkspaceLayout() {
    const { pathname } = useLocation();
    const isCanvasProjectRoute = workspacePagePath(pathname).startsWith("/canvas/");
    const fallback = isCanvasProjectRoute ? <CanvasRefreshShell /> : <FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />;
    return (
        <RequireAuth allowAnonymous={isGuestWorkspacePath(pathname)}>
            <Suspense fallback={fallback}>
                <UserLayout>
                    <Outlet />
                </UserLayout>
            </Suspense>
        </RequireAuth>
    );
}

function RootLayout() {
    return (
        <>
            {/* 花花画布：花花积分弹窗与「积分不足 · 去充值」（HC-06）。放在页面前面：直接打开 /wallet 时页面一挂载就发出打开事件，监听要先就位。 */}
            <HuahuaWalletHost />
            <Outlet />
            {/* 花花画布：账号来自花花工具箱，不出现上游登录弹窗。 */}
            {HUAHUA_SSO_ONLY ? <HuahuaAuthDialogHost /> : <AuthDialogHost />}
        </>
    );
}

/**
 * DEV 专用实验室路由。
 *
 * lazy(() => import(...)) 写在函数体内，而不是模块顶层常量：
 * 生产构建时 import.meta.env.DEV 被替换为 false，本函数随之不可达，
 * 摇树会连同其中的动态 import 一起删除，实验室代码不进入生产依赖图。
 * 若把 lazy 提到模块顶层，动态 import 会被静态分析成真实 chunk 并打进 dist。
 */
function devRoutes() {
    const FolderPreviewLab = lazy(() => import("@/pages/dev/folder-preview-lab"));
    const PrevisReproLab = lazy(() => import("@/pages/dev/previs-repro-lab"));
    const TestVoiceRecording = lazy(() => import("@/pages/test-voice-recording"));
    return [
        { path: "/dev/folders", element: fullScreenDeferred(<FolderPreviewLab />), errorElement: <RouteErrorPage /> },
        { path: "/dev/previs-repro", element: fullScreenDeferred(<PrevisReproLab />), errorElement: <RouteErrorPage /> },
        { path: "/test-voice-recording", element: <RequireAuth>{fullScreenDeferred(<TestVoiceRecording />)}</RequireAuth>, errorElement: <RouteErrorPage /> },
    ];
}

const routes: RouteObject[] = [
    {
        element: <AuthScene />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "/login", element: HUAHUA_SSO_ONLY ? <HuahuaAuthRedirect /> : fullScreenDeferred(<LoginPage />) },
            { path: "/register", element: HUAHUA_SSO_ONLY ? <HuahuaAuthRedirect /> : fullScreenDeferred(<RegisterPage />) },
            { path: "/forgot-password", element: HUAHUA_SSO_ONLY ? <HuahuaAuthRedirect /> : fullScreenDeferred(<ForgotPasswordPage />) },
        ],
    },
    // 花花画布没有上游欢迎页；与上游关闭欢迎页时一样回到首页。
    { path: "/welcome", element: <Navigate to="/" replace /> },
    { path: "/share/canvas/:token", element: fullScreenDeferred(<SharedCanvasPage />), errorElement: <RouteErrorPage /> },
    // H5 真人认证回跳页：多在未登录的手机上打开，不进入工作区登录守卫。
    { path: "/ark-portrait/result", element: fullScreenDeferred(<ArkPortraitResultPage />), errorElement: <RouteErrorPage /> },
    ...(import.meta.env.DEV ? devRoutes() : []),
    {
        element: <AuthenticatedWorkspaceLayout />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "/", element: deferred(<CreatePage />) },
            { path: "/create", element: deferred(<CreatePage />) },
            { path: "/ecommerce", element: <RequireAuth>{deferred(<EcommercePage />)}</RequireAuth> },
            { path: "/toolbox/media-parse", element: <RequireAuth>{deferred(<MediaParsePage />)}</RequireAuth> },
            {
                path: "/toolbox/image",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="imageWorkbenchEnabled">{deferred(<ImageWorkbenchPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/toolbox/video",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="videoWorkbenchEnabled">{deferred(<VideoWorkbenchPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/tasks",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="taskCenterEnabled">{deferred(<TasksPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            { path: "/assets", element: <RequireAuth>{deferred(<AssetsPage />)}</RequireAuth> },
            {
                path: "/teams",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="teamsEnabled">{deferred(<TeamsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/teams/:teamId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="teamsEnabled">{deferred(<TeamWorkspacePage />)}</RequireFeature>
                    </RequireAuth>
                ),
                children: [
                    { index: true, element: <Navigate to="canvas" replace /> },
                    { path: "canvas", element: deferred(<CanvasPage />) },
                    { path: "canvas/:id", element: deferred(<CanvasProjectPage />, <CanvasRefreshShell />) },
                    { path: "assets", element: deferred(<AssetsPage />) },
                    { path: "create", element: <RequireFeature feature="creditsEnabled">{deferred(<CreatePage />)}</RequireFeature> },
                    { path: "members", element: deferred(<TeamMembersPage />) },
                    { path: "wallet", element: deferred(<TeamWalletPage />) },
                    { path: "*", element: deferred(<NotFound />) },
                ],
            },
            { path: "/skills", element: <RequireAuth>{deferred(<SkillsPage />)}</RequireAuth> },
            { path: "/skills/:skillId/edit", element: <RequireSkillAdmin>{deferred(<SkillWorkbenchPage />)}</RequireSkillAdmin> },
            {
                path: "/plugins",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="pluginCenterEnabled">{deferred(<PluginsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/plugins/eagle",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="pluginCenterEnabled">{deferred(<EagleLibraryPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/bridge",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="localBridgeEnabled">{deferred(<BridgePage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/bridge/pair",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="localBridgeEnabled">{deferred(<BridgePairPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/wallet",
                element: <RequireAuth>{null}</RequireAuth>,
            },
            { path: "/settings", element: <RequireAuth>{deferred(<SettingsPage />)}</RequireAuth> },
            // 花花画布：关于 → 开源许可。
            { path: "/about", element: deferred(<HuahuaAboutPage />) },
            { path: "/referral", element: <RequireAuth>{deferred(<ReferralPage />)}</RequireAuth> },
            {
                path: "/projects",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/new",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectCreatePage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/:projectId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectDetailPage />, <StudioOpening />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/:projectId/e/:episodeId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectDetailPage />, <StudioOpening />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            { path: "/projects/:projectId/*", element: <Navigate to=".." relative="path" replace /> },
            { path: "/canvas", element: <RequireAuth>{deferred(<CanvasPage />)}</RequireAuth> },
            {
                path: "/canvas/:id",
                element: (
                    <RequireAuth>
                        <CanvasProjectPage />
                    </RequireAuth>
                ),
            },
            // HC-18：画布运维已迁到花花站长后台「花花画布」分组（见 huahua/ops-application.tsx），这里只留一页说明。
            { path: "/admin/*", element: deferred(<HuahuaOpsMovedPage />) },
        ],
    },
    { path: "*", element: fullScreenDeferred(<NotFound />) },
];

export const router = createBrowserRouter([
    {
        element: <RootLayout />,
        children: routes,
        loader: ({ request }) => (teamIdFromPath(new URL(request.url).pathname) !== workspaceTeamId ? redirectDocument(request.url) : null),
        shouldRevalidate: ({ nextUrl }) => teamIdFromPath(nextUrl.pathname) !== workspaceTeamId,
    },
], { basename: APP_BASE_PATH || undefined });
