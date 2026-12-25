// 花花画布：部署与品牌相关的构建插件。上游源码尽量不动，花花的改动集中在这里。
//
// 1. huahuaPublicBase：上游代码里大量写死了 "/themes/…"、"/icons/…" 这类 public 目录的根路径。
//    花花画布部署在 /yingce-canvas/ 子路径下，构建后把这些字符串补上前缀。只改「确实指向 public 里文件」的路径，
//    所以 "/canvas/${id}" 这样的路由、"/images/generations" 这样的接口路径不会被误改。
// 2. huahuaBrandText：源码里用户可见的「影策」统一替换成「花花画布」（i18n 之外散落在组件里的文案）。
// 3. huahuaLicenseFiles：把上游 LICENSE、NOTICE 原文随产物输出（许可证要求随分发保留）。
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { resolve } from "node:path";
import type { Plugin } from "vite";

/** 这些 public 目录同时也是路由前缀，只在后面跟着 public 里真实存在的子项时才改。 */
const ROUTE_LIKE_PUBLIC_DIRS = new Set(["canvas", "welcome"]);

function publicEntries(publicDir: string) {
    const dirs = new Map<string, string[]>();
    const files = new Set<string>();
    for (const name of readdirSync(publicDir)) {
        const full = resolve(publicDir, name);
        if (statSync(full).isDirectory()) dirs.set(name, readdirSync(full));
        else files.add(name);
    }
    return { dirs, files };
}

export function rewritePublicPaths(code: string, base: string, publicDir: string): string {
    const prefix = base.replace(/\/+$/, "");
    if (!prefix) return code;
    const { dirs, files } = publicEntries(publicDir);
    // 引号（或 CSS 的 url( ）后紧跟以 / 开头的路径；路径到引号、空白、反斜杠或模板插值为止。
    const pattern = /(["'`]|url\(\s*["']?)\/([A-Za-z0-9._-]+)((?:\/[^"'`\s\\$)]*)?)(?=(\$\{)|["'`)])/g;
    return code.replace(pattern, (match, quote: string, top: string, rest: string, interpolation: string | undefined) => {
        if (files.has(top)) return rest ? match : `${quote}${prefix}/${top}`;
        const children = dirs.get(top);
        if (!children) return match;
        const firstSegment = (rest.split("/")[1] ?? "").split(/[?#]/, 1)[0];
        if (!firstSegment) {
            // "/short-drama-styles/" + 插值 → 资源；"/canvas/" + 插值 → 路由，不改。
            if (ROUTE_LIKE_PUBLIC_DIRS.has(top) || (!interpolation && !rest)) return match;
            return `${quote}${prefix}/${top}${rest}`;
        }
        const complete = !interpolation || rest.split("/").length > 2 || /[?#]/.test(rest);
        const hit = complete ? children.includes(firstSegment) : children.some((child) => child.startsWith(firstSegment));
        return hit ? `${quote}${prefix}/${top}${rest}` : match;
    });
}

export function huahuaPublicBase(base: string, webDir: string): Plugin {
    const publicDir = resolve(webDir, "public");
    return {
        name: "huahua-public-base",
        apply: "build",
        enforce: "post",
        renderChunk(code) {
            const next = rewritePublicPaths(code, base, publicDir);
            return next === code ? null : { code: next, map: null };
        },
        generateBundle(_options, bundle) {
            for (const output of Object.values(bundle)) {
                if (output.type === "asset" && output.fileName.endsWith(".css") && typeof output.source === "string") {
                    output.source = rewritePublicPaths(output.source, base, publicDir);
                }
            }
        },
    };
}

/** 用户可见品牌替换表；先替换长词组，避免出现「花花画布画布」。 */
export const HUAHUA_BRAND_REPLACEMENTS: ReadonlyArray<readonly [RegExp, string]> = [
    [/在线影策画布/g, "在线花花画布"],
    [/影策画布/g, "花花画布"],
    [/影策/g, "花花画布"],
];

export function replaceBrandText(code: string) {
    let next = code;
    for (const [pattern, value] of HUAHUA_BRAND_REPLACEMENTS) next = next.replace(pattern, value);
    return next;
}

export function huahuaBrandText(webDir: string): Plugin {
    const srcDir = resolve(webDir, "src").replace(/\\/g, "/");
    return {
        name: "huahua-brand-text",
        enforce: "pre",
        transform(code, id) {
            const file = id.split("?", 1)[0].replace(/\\/g, "/");
            // src/huahua/ 是花花自己的代码，里面识别上游品牌名的逻辑不能被替换。
            if (!file.startsWith(srcDir) || file.startsWith(`${srcDir}/huahua/`) || !/\.(?:[cm]?[jt]sx?|css)$/.test(file) || /\.test\.[jt]sx?$/.test(file)) return null;
            if (!code.includes("影策")) return null;
            return { code: replaceBrandText(code), map: null };
        },
    };
}

export function huahuaLicenseFiles(thirdPartyDir: string): Plugin {
    return {
        name: "huahua-license-files",
        apply: "build",
        generateBundle() {
            for (const name of ["LICENSE", "NOTICE"]) {
                const file = resolve(thirdPartyDir, name);
                if (existsSync(file)) this.emitFile({ type: "asset", fileName: name, source: readFileSync(file) });
            }
        },
    };
}

/**
 * 欢迎页的贡献者名单读取上游仓库根目录的 README.md（HC-01 没有引入，花花画布也关闭了欢迎页）。
 * 文件不存在时给一个空字符串模块，名单为空，构建照常进行。
 */
export function huahuaMissingUpstreamFiles(): Plugin {
    const virtualId = "\0huahua-empty-upstream-readme";
    return {
        name: "huahua-missing-upstream-files",
        enforce: "pre",
        resolveId(source, importer) {
            if (!importer || !/(?:^|\/)README\.md\?raw$/.test(source)) return null;
            const file = resolve(importer.split("?", 1)[0], "..", source.split("?", 1)[0]);
            return existsSync(file) ? null : virtualId;
        },
        load(id) {
            return id === virtualId ? 'export default "";' : null;
        },
    };
}
