import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
// 开发时把 /api 和 /mcp 代理到本机 cut-engine
const ENGINE = process.env.HUAHUA_CUT_ENGINE || "http://127.0.0.1:18688";

export default defineConfig({
  plugins: [react()],
  resolve: { alias: { "@": path.resolve(here, "src") } },
  base: "./",
  server: { port: 5188, proxy: { "/api": { target: ENGINE, changeOrigin: false }, "/mcp": ENGINE } },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      input: { main: path.resolve(here, "index.html"), splash: path.resolve(here, "splash.html") },
    },
  },
});
