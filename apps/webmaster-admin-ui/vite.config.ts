import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
// 开发时把 /api 代理到本机 core-engine（server 模式，见 docs/ui-refactor/README.md）
const CORE = process.env.HUAHUA_CORE_ENGINE || "http://127.0.0.1:18661";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": path.resolve(here, "src"),
      "@hh/ui": path.resolve(here, "../../packages/huahua-ui/src"),
    },
    // 包源码里 import 的 react / lucide-react 一律用本 app 的那份，避免两份 React
    dedupe: ["react", "react-dom", "lucide-react"],
  },
  // 相对路径：产物放在 /admin/next/ 下，也能在任意子路径打开
  base: "./",
  server: { port: 5190, proxy: { "/api": { target: CORE, changeOrigin: false, ws: true }, "/yingce-canvas": { target: CORE, changeOrigin: false, ws: true } } },
  build: {
    // 由旧后台目录托管：core-engine 的 --admin-dir 直接提供 /admin/next/
    outDir: path.resolve(here, "../webmaster-admin/next"),
    emptyOutDir: true,
    chunkSizeWarningLimit: 900,
  },
});
