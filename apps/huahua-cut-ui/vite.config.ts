import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
// 开发时把 /api 和 /mcp 代理到本机 cut-engine
const ENGINE = process.env.HUAHUA_CUT_ENGINE || "http://127.0.0.1:18688";
// 开机动画直接用花花工具箱的星点开屏（apps/huahua-splash），不另存一份：开发时直接读，打包时复制到 dist/splash
const SPLASH = path.resolve(here, "../huahua-splash");

function toolboxSplash(): Plugin {
  const types: Record<string, string> = { ".html": "text/html; charset=utf-8", ".jpg": "image/jpeg", ".png": "image/png" };
  return {
    name: "huahua-toolbox-splash",
    configureServer(server) {
      server.middlewares.use("/splash", (req, res, next) => {
        const rel = decodeURIComponent((req.url || "/").split("?")[0]).replace(/^\/+/, "");
        const file = path.resolve(SPLASH, rel);
        if (!file.startsWith(SPLASH + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) return next();
        res.setHeader("Content-Type", types[path.extname(file)] || "application/octet-stream");
        fs.createReadStream(file).pipe(res);
      });
    },
    writeBundle(opts) {
      const out = path.join(opts.dir || path.resolve(here, "dist"), "splash");
      fs.mkdirSync(path.join(out, "assets"), { recursive: true });
      fs.copyFileSync(path.join(SPLASH, "dots.html"), path.join(out, "dots.html"));
      fs.copyFileSync(path.join(SPLASH, "assets", "dots2.jpg"), path.join(out, "assets", "dots2.jpg"));
    },
  };
}

export default defineConfig({
  plugins: [react(), toolboxSplash()],
  resolve: {
    alias: {
      "@": path.resolve(here, "src"),
      // 花花 UI 共享包（packages/huahua-ui）：纯源码引用，样式随组件自动带入
      "@hh/ui": path.resolve(here, "../../packages/huahua-ui/src"),
    },
    // 包源码里的 react / lucide-react / 字体一律用本 app node_modules 里的那份，避免两份 React
    dedupe: ["react", "react-dom", "lucide-react", "@fontsource-variable/inter", "@fontsource-variable/noto-sans-sc", "@fontsource/smiley-sans"],
  },
  base: "./",
  server: { port: 5188, proxy: { "/api": { target: ENGINE, changeOrigin: false }, "/mcp": ENGINE, "/cut-ui": ENGINE } },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    chunkSizeWarningLimit: 1200,
  },
});
