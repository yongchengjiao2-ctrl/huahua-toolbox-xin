#!/usr/bin/env node
// 花花画布：精简安装包用的大文件清单（HC-19）。Linux 与 Windows 打包脚本都调用它。
//
//   node packaging/canvas-resources.mjs export <画布目录> <输出目录>
//       把大文件按 SHA-256 命名复制出来（即要上传到下载服务器的文件），并生成 upload-list.txt、SHA256SUMS。
//   node packaging/canvas-resources.mjs slim <画布目录> <下载地址>
//       先逐个确认下载地址上的文件存在、大小正确、支持断点续传，全部通过才从画布目录删掉大文件，
//       并写入 huahua-resources.json。任何一个不对就报错退出，画布目录不动。
//
// <画布目录> 是暂存安装目录里的 ui/yingce-canvas。运行时由 core-engine 下载，见 yingce_canvas_resources.go。
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { join, relative, sep } from "node:path";

const MANIFEST = "huahua-resources.json";
// 只收「打开某个功能才用到」的大文件；首页、画布首屏和主题会用到的不收。
const GROUPS = [
    { label: "视频处理组件", pattern: /^assets\/ffmpeg-core-[^/]+\.wasm$/ },
    { label: "人声分离组件", pattern: /^assets\/ort-wasm-[^/]+\.wasm$/ },
    { label: "人脸识别组件", pattern: /^mediapipe\/wasm\/[^/]+\.wasm$/ },
    { label: "电商模特图", pattern: /^ecommerce-models\/[^/]+\.png$/ },
    { label: "打光预设图", pattern: /^lighting-presets\/[^/]+\.png$/ },
];

function fail(message) {
    console.error(message);
    process.exit(1);
}

function collect(dir) {
    if (!existsSync(join(dir, "index.html"))) fail(`不是画布前端目录：${dir}`);
    const files = readdirSync(dir, { recursive: true })
        .map((name) => String(name).split(sep).join("/"))
        .sort();
    const found = [];
    for (const { label, pattern } of GROUPS) {
        const hits = files.filter((name) => pattern.test(name));
        if (!hits.length) fail(`画布目录里没有找到「${label}」的文件，请检查 packaging/canvas-resources.mjs 里的规则`);
        for (const path of hits) {
            const full = join(dir, path);
            found.push({ path, size: statSync(full).size, sha256: createHash("sha256").update(readFileSync(full)).digest("hex"), label });
        }
    }
    return found;
}

const megabytes = (files) => (files.reduce((sum, file) => sum + file.size, 0) / 1048576).toFixed(1);

function exportFiles(dir, out) {
    const files = collect(dir);
    mkdirSync(out, { recursive: true });
    for (const file of files) copyFileSync(join(dir, file.path), join(out, file.sha256));
    writeFileSync(join(out, "SHA256SUMS"), files.map((file) => `${file.sha256}  ${file.sha256}\n`).join(""));
    writeFileSync(join(out, "upload-list.txt"), files.map((file) => `${file.sha256}\t${file.size}\t${file.label}\t${file.path}\n`).join(""));
    console.log(`已导出 ${files.length} 个文件（${megabytes(files)} MB）到 ${relative(process.cwd(), out) || out}`);
}

async function checkRemote(base, file) {
    const url = `${base}/${file.sha256}`;
    const response = await fetch(url, { headers: { Range: "bytes=1-1", "Accept-Encoding": "identity" }, signal: AbortSignal.timeout(20_000) });
    await response.body?.cancel();
    if (response.status !== 206) throw new Error(response.status === 200 ? "下载服务器不支持断点续传（Range）" : `HTTP ${response.status}`);
    if (response.headers.get("content-range") !== `bytes 1-1/${file.size}`) throw new Error(`大小不对：${response.headers.get("content-range")}，应为 ${file.size}`);
}

async function slim(dir, address) {
    if (!/^https?:\/\/[^/]+/.test(address)) fail(`下载地址要以 http:// 或 https:// 开头：${address}`);
    const base = address.replace(/\/+$/, "");
    const files = collect(dir);
    const errors = [];
    const queue = [...files];
    await Promise.all(
        Array.from({ length: 6 }, async () => {
            for (let file = queue.shift(); file; file = queue.shift()) {
                try {
                    await checkRemote(base, file);
                } catch (error) {
                    errors.push(`  ${file.sha256}（${file.path}）：${error.message}`);
                }
            }
        }),
    );
    if (errors.length) fail(`下载地址上有 ${errors.length} 个文件不可用，没有精简：\n${errors.join("\n")}\n先用 export 导出文件并上传，再重新打包。`);
    writeFileSync(join(dir, MANIFEST), JSON.stringify({ version: 1, baseUrl: base, files }, null, 1));
    for (const file of files) rmSync(join(dir, file.path));
    console.log(`画布资源精简：${files.length} 个文件（${megabytes(files)} MB）改为首次使用时下载`);
}

const [command, dir, target] = process.argv.slice(2);
if (command === "export" && dir && target) exportFiles(dir, target);
else if (command === "slim" && dir && target) await slim(dir, target);
else fail("用法：canvas-resources.mjs export <画布目录> <输出目录> | slim <画布目录> <下载地址>");
