import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));

// 组件预览页：npm run dev → http://127.0.0.1:5190/
// 与使用方相同的接入方式：@hh/ui 指向 ../src
export default defineConfig({
  root: here,
  plugins: [react()],
  resolve: {
    alias: { "@hh/ui": path.resolve(here, "../src") },
    dedupe: ["react", "react-dom"],
  },
  server: { port: 5190, host: "127.0.0.1" },
  build: { outDir: path.resolve(here, "../.preview-dist"), emptyOutDir: true },
});
