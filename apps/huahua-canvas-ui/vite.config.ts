import { dirname, resolve } from "node:path";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

import { startupChunks } from "./build/startup-chunks";
import { resilientPreload } from "./build/resilient-preload";
import { inspirationContent } from "./build/inspiration-content";
import { huahuaBrandText, huahuaLegacyMascot, huahuaLicenseFiles, huahuaMissingUpstreamFiles, huahuaOrphanPublicDirs, huahuaPublicBase } from "./build/huahua-deploy";

const webDir = dirname(fileURLToPath(import.meta.url));
// 花花画布：上游 VERSION / CHANGELOG 在仓库根目录；本仓库里 VERSION 放在 third_party/open-ai-canvas，CHANGELOG 没有引入。
const thirdPartyDir = resolve(webDir, "../../third_party/open-ai-canvas");
const readOptional = (...candidates: string[]) => {
    const file = candidates.find((candidate) => existsSync(candidate));
    return file ? readFileSync(file, "utf8") : "";
};
const appVersion = process.env.CANVAS_BUILD_VERSION?.trim() || readOptional(resolve(webDir, "../VERSION"), resolve(thirdPartyDir, "VERSION")).trim() || "0.0.0";
const buildCommit = process.env.CANVAS_BUILD_COMMIT?.trim() || process.env.VITE_BUILD_COMMIT?.trim() || "unknown";
const buildTime = process.env.CANVAS_BUILD_TIME?.trim() || process.env.VITE_BUILD_TIME?.trim() || "unknown";
const appChangelog = readOptional(resolve(webDir, "../CHANGELOG.md"), resolve(thirdPartyDir, "CHANGELOG.md"));
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET?.trim() || "http://127.0.0.1:8080";
// 花花画布由 core-engine 在 /yingce-canvas/ 下托管，接口走 /yingce-canvas/api（core-engine 反代到引擎 /api）。
const appBase = `/${(process.env.HUAHUA_CANVAS_BASE?.trim() || "yingce-canvas").replace(/^\/+|\/+$/g, "")}/`;
const canvasBackendURL = process.env.VITE_CANVAS_BACKEND_URL?.trim() || `${appBase}api`;

export default defineConfig({
    base: appBase,
    plugins: [huahuaMissingUpstreamFiles(), huahuaBrandText(webDir), react(), resilientPreload(), startupChunks(), inspirationContent(webDir), huahuaPublicBase(appBase, webDir), huahuaLicenseFiles(thirdPartyDir), huahuaOrphanPublicDirs(webDir), huahuaLegacyMascot()],
    // Worker 单独打包，花花的路径前缀与品牌替换也要作用在 Worker 里（例如人脸检测 Worker 加载 /mediapipe、/canvas/models）。
    worker: { format: "es", plugins: () => [huahuaBrandText(webDir), huahuaPublicBase(appBase, webDir)] },
    define: {
        __APP_VERSION__: JSON.stringify(appVersion),
        __APP_CHANGELOG__: JSON.stringify(appChangelog),
        "import.meta.env.VITE_APP_VERSION": JSON.stringify(appVersion),
        "import.meta.env.VITE_BUILD_COMMIT": JSON.stringify(buildCommit),
        "import.meta.env.VITE_BUILD_TIME": JSON.stringify(buildTime),
        "import.meta.env.VITE_CANVAS_BACKEND_URL": JSON.stringify(canvasBackendURL),
    },
    server: {
        // 许可页直接读取 third_party/open-ai-canvas 下的 LICENSE、NOTICE 原文。
        fs: { allow: [webDir, thirdPartyDir, resolve(webDir, "../../services/yingce-engine")] },
        proxy: {
            [`${appBase}api`]: {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
                ws: true,
                rewrite: (path) => path.slice(appBase.length - 1),
            },
            "/api": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
                ws: true,
            },
            "/oauth/linuxdo/callback": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
            },
        },
    },
    resolve: {
        alias: {
            "@": resolve(webDir, "src"),
        },
    },
    build: {
        rolldownOptions: {
            output: {
                strictExecutionOrder: true,
                codeSplitting: {
                    // Keep route-level lazy imports isolated. Recursively merging dependencies
                    // pulls unrelated pages into the initial modulepreload graph.
                    includeDependenciesRecursively: false,
                    minSize: 40 * 1024,
                    groups: [
                        {
                            // Shared interop helpers must not be emitted into a route entry:
                            // AntD would import that entry back and execute its bootstrap early.
                            name: "vendor-babel-runtime",
                            minSize: 0,
                            test: /node_modules[\\/]@babel[\\/]runtime[\\/]/,
                            priority: 40,
                        },
                        {
                            name: "vendor-react",
                            test: /node_modules[\\/](?:react(?:-dom|-router|-router-dom)?|scheduler|zustand|use-sync-external-store|@tanstack[\\/](?:query-core|react-query))[\\/]/,
                            priority: 30,
                        },
                        {
                            name: "vendor-icons",
                            test: /node_modules[\\/](?:lucide-react|@ant-design[\\/]icons)[\\/]/,
                            priority: 20,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 48 * 1024,
                        },
                        {
                            name: "vendor-antd",
                            test: /node_modules[\\/](?:antd|@ant-design|@rc-component|rc-[^\\/]+|dayjs)[\\/]/,
                            priority: 10,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 80 * 1024,
                        },
                    ],
                },
            },
        },
    },
});
