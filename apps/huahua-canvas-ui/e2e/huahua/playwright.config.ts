// 花花画布第 3 批走查的 Playwright 配置（HC-1x）。
// 需要已经起好的整套环境（core-engine --mode local + yingce-engine + 前端产物），见 e2e/huahua/README.md。
// 运行：NODE_PATH=$(npm root -g) npx playwright test -c e2e/huahua            （本机全局 playwright 即可，不进 package.json）
import { defineConfig } from "playwright/test";

export default defineConfig({
    testDir: ".",
    testMatch: /HC-\d+.*\.spec\.ts$/,
    timeout: 180_000,
    expect: { timeout: 15_000 },
    workers: 1,
    retries: 0,
    reporter: [["list"]],
    outputDir: "test-results",
    use: {
        baseURL: process.env.BASE || "http://127.0.0.1:18790",
        viewport: { width: 1440, height: 900 },
        locale: "zh-CN",
        actionTimeout: Number(process.env.ACTION_TIMEOUT || 15_000),
        // 没有 UTF-8 语言环境时（容器默认 LANG 为空），Chromium 会丢掉含中文的下载文件名，suggestedFilename() 恒为 "download"。
        launchOptions: { env: { ...process.env, LC_ALL: process.env.LC_ALL || "C.UTF-8" } as Record<string, string> },
        trace: "off",
        screenshot: "off",
    },
});
