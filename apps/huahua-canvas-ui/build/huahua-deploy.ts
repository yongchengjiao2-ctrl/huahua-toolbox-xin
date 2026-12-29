// 花花画布：部署与品牌相关的构建插件。上游源码尽量不动，花花的改动集中在这里。
//
// 1. huahuaPublicBase：上游代码里大量写死了 "/themes/…"、"/icons/…" 这类 public 目录的根路径。
//    花花画布部署在 /yingce-canvas/ 子路径下，构建后把这些字符串补上前缀。只改「确实指向 public 里文件」的路径，
//    所以 "/canvas/${id}" 这样的路由、"/images/generations" 这样的接口路径不会被误改。
// 2. huahuaBrandText：源码里用户可见的「影策」统一替换成「花花画布」（i18n 之外散落在组件里的文案）。
// 3. huahuaLicenseFiles：把上游 LICENSE、NOTICE 原文随产物输出（许可证要求随分发保留）。
import { existsSync, readdirSync, readFileSync, rmSync, statSync } from "node:fs";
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

/** 构建时生成、不在 public 里的静态目录（灵感内容包由 build/inspiration-content.ts 输出）。 */
const GENERATED_STATIC_DIRS = ["inspirations", "inspiration-thumbs"];

export function rewritePublicPaths(code: string, base: string, publicDir: string): string {
    const prefix = base.replace(/\/+$/, "");
    if (!prefix) return code;
    const { dirs, files } = publicEntries(publicDir);
    for (const dir of GENERATED_STATIC_DIRS) if (!dirs.has(dir)) dirs.set(dir, ["*"]);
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
        const hit = children.includes("*") || (complete ? children.includes(firstSegment) : children.some((child) => child.startsWith(firstSegment)));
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
            const prefix = base.replace(/\/+$/, "");
            for (const output of Object.values(bundle)) {
                if (output.type !== "asset") continue;
                if (output.fileName.endsWith(".css") && typeof output.source === "string") {
                    output.source = rewritePublicPaths(output.source, base, publicDir);
                }
                // 灵感目录 JSON 里的缩略图地址是 "/inspiration-thumbs/…"，运行时直接当 <img src> 用。
                if (prefix && /^inspirations\/.+\.json$/.test(output.fileName)) {
                    const text = typeof output.source === "string" ? output.source : Buffer.from(output.source).toString("utf8");
                    output.source = text.replace(/"\/inspiration-thumbs\//g, `"${prefix}/inspiration-thumbs/`);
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
    // HC-17：上游电商 Agent 的内部昵称，用户不知道是谁。
    [/小夜/g, "电商 Agent "],
    // HC-23：上游 Agent 的昵称，取自上游品牌名。
    [/小影助手/g, "花花助手"],
    [/小影制作助手/g, "花花制作助手"],
    [/小影/g, "花花助手"],
    // brandStudioLabel()：站点用内置品牌时显示的英文副标。
    [/"YINGCE STUDIO"/g, '"HUAHUA CANVAS"'],
];

/** 外文文案里的品牌名只在 i18n 目录里替换：代码里的 Yingce 多是外部程序名（如 YingceBridge），不能动。 */
export const HUAHUA_I18N_BRAND_REPLACEMENTS: ReadonlyArray<readonly [RegExp, string]> = [[/\bYingce\b/g, "HuahuaCanvas"]];

export function replaceBrandText(code: string, i18nCatalog = false) {
    let next = code;
    for (const [pattern, value] of HUAHUA_BRAND_REPLACEMENTS) next = next.replace(pattern, value);
    if (i18nCatalog) for (const [pattern, value] of HUAHUA_I18N_BRAND_REPLACEMENTS) next = next.replace(pattern, value);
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
            const i18nCatalog = file.startsWith(`${srcDir}/i18n/messages/`);
            if (!code.includes("影策") && !code.includes("小夜") && !code.includes("小影") && !code.includes('"YINGCE STUDIO"') && !(i18nCatalog && /\bYingce\b/.test(code))) return null;
            return { code: replaceBrandText(code, i18nCatalog), map: null };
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

/** 只被没有接入任何页面的组件使用的 public 目录 → 使用它的源文件（HC-19）。 */
const ORPHAN_PUBLIC_DIRS: Readonly<Record<string, string>> = {
    // 28 MB。上游的「模特案例库」组件写好了，但没有页面引用它；以后一旦有页面引用，图片会自动随产物带上。
    "ecommerce-models": "src/pages/ecommerce/model-picker.tsx",
};

/** 产物里去掉没有页面会用到的 public 目录；源码目录不动。 */
export function huahuaOrphanPublicDirs(webDir: string): Plugin {
    const root = webDir.replace(/\\/g, "/");
    const orphans: string[] = [];
    return {
        name: "huahua-orphan-public-dirs",
        apply: "build",
        generateBundle() {
            const modules = new Set([...this.getModuleIds()].map((id) => id.split("?", 1)[0].replace(/\\/g, "/")));
            orphans.length = 0;
            for (const [dir, user] of Object.entries(ORPHAN_PUBLIC_DIRS)) if (existsSync(resolve(webDir, user)) && !modules.has(`${root}/${user}`)) orphans.push(dir);
        },
        writeBundle(options) {
            if (options.dir) for (const dir of orphans) rmSync(resolve(options.dir, dir), { recursive: true, force: true });
        },
    };
}

/** HC-27：默认助手形象换成花花小猫后，上游蓝发小人的视频和占位图不再使用，不进产物；源码目录保留，方便跟进上游。 */
export function isLegacyMascotFile(name: string) {
    return name === "avatar.json" || /^mascot-[\w-]+\.(?:mp4|webp)$/.test(name);
}

export function huahuaLegacyMascot(): Plugin {
    return {
        name: "huahua-legacy-mascot",
        apply: "build",
        writeBundle(options) {
            const doll = options.dir ? resolve(options.dir, "doll") : "";
            if (!doll || !existsSync(doll)) return;
            for (const name of readdirSync(doll)) if (isLegacyMascotFile(name)) rmSync(resolve(doll, name), { force: true });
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
