import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import fs from "node:fs";
import { fileURLToPath } from "node:url";
import path from "node:path";

const here = path.dirname(fileURLToPath(import.meta.url));
const OUT_DIR = path.resolve(here, "../workspace-web");
const ENGINE = process.env.HUAHUA_ENGINE_URL || "http://127.0.0.1:18660";

/**
 * 后端集成测试 & 打包脚本约定的稳定文件名：
 *   app.js / app.css            —— 主入口（外壳 + 设计系统 + 工具注册表）
 *   m8.js / m8.css              —— 聊天与协作通讯模块
 *   m10_overseas.js / .css      —— 海外剧榜单分析模块（index.html 必须显式引用）
 */
const NAMED_CHUNKS = new Set(["m8", "m10_overseas"]);

/**
 * 递归清空目录内的旧文件（显式使用 readdirSync + unlinkSync/rmdirSync，
 * 规避 Node v24 在 Windows 中文路径下 fs.rmSync({ recursive: true }) 偶发静默跳过的问题）。
 */
function clearDirectoryEntriesSync(dir: string) {
  if (!fs.existsSync(dir)) return;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      clearDirectoryEntriesSync(full);
      fs.rmdirSync(full);
    } else {
      fs.unlinkSync(full);
    }
  }
}

function legacyContractPlugin(): Plugin {
  return {
    name: "huahua-legacy-contract",
    apply: "build",
    configResolved(resolved) {
      if (resolved.command !== "build") return;
      // 仅精确清空历史哈希分包目录 chunks/，防止旧分包堆积，同时 100% 保护 ../workspace-web/assets/ 等静态目录
      const realOutDir = path.resolve(resolved.root || process.cwd(), resolved.build.outDir);
      clearDirectoryEntriesSync(path.join(realOutDir, "chunks"));
    },
    generateBundle(_options, bundle) {
      const appChunk = bundle["app.js"];
      if (!appChunk || appChunk.type !== "chunk") return;
      const regSrc = fs.readFileSync(path.resolve(here, "src/registry/tools.ts"), "utf8");
      const ids: string[] = [];
      const re = /\{\s*id:\s*"([^"]+)"/g;
      let m: RegExpExecArray | null;
      while ((m = re.exec(regSrc))) ids.push(m[1]);
      for (const id of ids) {
        if (!appChunk.code.includes(id)) {
          throw new Error(`[huahua] 工具 ${id} 未出现在 app.js 路由表中`);
        }
      }
      appChunk.code = `/* huahua-routes:${JSON.stringify(ids)} */\n` + appChunk.code;
    },
    transformIndexHtml: {
      order: "post",
      handler(html, ctx) {
        const bundle = ctx.bundle || {};
        const files = new Set(Object.keys(bundle));
        for (const required of ["app.js", "app.css", "m8.js", "m8.css", "m10_overseas.js", "m10_overseas.css"]) {
          if (!files.has(required)) {
            throw new Error(`[huahua] 构建产物缺少约定文件 ${required}（后端集成测试依赖）`);
          }
        }
        const buildTag = `6910_${Date.now().toString(36)}`;
        const tags = [
          `<link rel="modulepreload" href="/m8.js" />`,
          `<link rel="stylesheet" href="/m8.css" />`,
          `<link rel="modulepreload" href="/m10_overseas.js" />`,
          `<link rel="stylesheet" href="/m10_overseas.css" />`,
        ].filter((t) => !html.includes(t.match(/href="([^"]+)"/)![1] + '"'));
        let out = html.replace("</head>", `    ${tags.join("\n    ")}\n  </head>`);
        out = out.replace(
          /(\b(?:src|href)="\/(?:app\.js|app\.css|m8\.js|m8\.css|m10_overseas\.js|m10_overseas\.css))"/g,
          `$1?v=${buildTag}"`
        );
        const selfHealScript = `<script>(function(){var K="hh_chunk_recover_v6910";function recover(){try{if(sessionStorage.getItem(K)==="1")return;sessionStorage.setItem(K,"1");var u=new URL(location.href);u.searchParams.delete("splash");u.searchParams.set("_bust",String(Date.now()));location.replace(u.toString());}catch(e){}}window.addEventListener("vite:preloadError",function(ev){if(ev&&ev.preventDefault)ev.preventDefault();recover();});window.addEventListener("error",function(ev){var t=ev&&ev.target;if(t&&t.tagName==="SCRIPT"){var s=String(t.src||"");if(s&&s.indexOf(location.origin)===0&&(/\\/(app|m8|m10_overseas)\\.js/.test(s)||s.indexOf("/chunks/")!==-1))recover();}},true);})();</script>`;
        // 懒加载模块会回引 ../app.js。与带版本号的入口共用同一个模块实例，避免登录后重复挂载。
        const entryMap = `<script type="importmap">{"imports":{"/app.js":"/app.js?v=${buildTag}"}}</script>`;
        return out.replace("<head>", `<head>\n    ${entryMap}\n    ${selfHealScript}`);
      },
    },
  };
}

export default defineConfig({
  base: "/",
  plugins: [react(), legacyContractPlugin()],
  resolve: {
    alias: { "@": path.resolve(here, "src") },
  },
  server: {
    port: 5173,
    strictPort: false,
    proxy: {
      "/api": { target: ENGINE, changeOrigin: true, ws: true },
      "/ws": { target: ENGINE, changeOrigin: true, ws: true },
      "/portal": { target: ENGINE, changeOrigin: true },
      "/media": { target: ENGINE, changeOrigin: true },
      "/files": { target: ENGINE, changeOrigin: true },
    },
  },
  build: {
    outDir: OUT_DIR,
    emptyOutDir: false,
    target: "es2022",
    cssCodeSplit: true,
    sourcemap: false,
    chunkSizeWarningLimit: 1500,
    assetsInlineLimit: 4096,
    rolldownOptions: {
      output: {
        entryFileNames: "app.js",
        chunkFileNames: (chunk) => (NAMED_CHUNKS.has(chunk.name) ? "[name].js" : "chunks/[name]-[hash].js"),
        assetFileNames: (asset) => {
          const name = (asset.names && asset.names[0]) || "";
          if (name.endsWith(".css")) {
            const base = name.replace(/\.css$/, "");
            if (base === "index" || base === "app") return "app.css";
            if (NAMED_CHUNKS.has(base)) return "[name][extname]";
          }
          return "chunks/[name]-[hash][extname]";
        },
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [
            { name: "vendor", test: /[\\/]node_modules[\\/]/, priority: 30 },
            { name: "core", test: /[\\/]src[\\/]core[\\/]/, priority: 25 },
            { name: "ui", test: /[\\/]src[\\/]ui[\\/]/, priority: 20 },
            { name: "m8", test: /[\\/]src[\\/]features[\\/]chat[\\/]/, priority: 10 },
            { name: "m10_overseas", test: /[\\/]src[\\/]modules[\\/]overseas[\\/]/, priority: 10 },
          ],
        },
      },
    },
  },
});
