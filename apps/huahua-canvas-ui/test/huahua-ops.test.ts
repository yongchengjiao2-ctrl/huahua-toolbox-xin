import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

import { describeLegacySource, legacyMigratable, type LegacyStatus } from "../src/huahua/legacy-data";
import { workspaceAgentDestination } from "../src/lib/agent-page-context";

const source = (path: string) => readFileSync(new URL(`../src/${path}`, import.meta.url), "utf8");

describe("HC-18 画布运维迁出画布", () => {
    test("画布本体的路由不再引用任何运维页，/admin 只剩说明页", () => {
        const router = source("router.tsx");
        expect(router).not.toContain("@/pages/admin");
        expect(router).toContain('path: "/admin/*"');
        expect(router).toContain("HuahuaOpsMovedPage");
    });
    test("账号菜单里没有运维入口", () => {
        for (const file of ["components/layout/workspace-account-card.tsx", "components/layout/workspace-sidebar-footer.tsx"]) expect(source(file)).not.toContain('"/admin');
    });
    test("画布里的 Agent 不会跳去运维页，站长也一样", () => {
        expect(workspaceAgentDestination({ pageId: "channels" }, { admin: true, features: {} as never })).toBeUndefined();
    });
    test("运维入口与画布分开记账号和主题，免得互相挤掉登录", () => {
        expect(source("lib/user-scope.ts")).toContain("huahua:ops-active-user-scope");
        expect(source("stores/use-theme-store.ts")).toContain("huahua:ops_theme_store");
    });
});

describe("HC-18 重新检查旧版画布数据", () => {
    const status = (state: LegacyStatus["sources"][number]["state"], running = false): LegacyStatus => ({ prompt: false, running, done: 0, total: 0, sources: [{ id: "a", path: "C:/old", state }] });
    test("点过「不再提示」后仍可迁移；别人迁走、空目录、正在迁移时不可以", () => {
        for (const state of ["pending", "dismissed", "done"] as const) expect(legacyMigratable(status(state))).toBe(true);
        for (const state of ["claimed", "empty", "unreadable"] as const) expect(legacyMigratable(status(state))).toBe(false);
        expect(legacyMigratable(status("dismissed", true))).toBe(false);
        expect(legacyMigratable(undefined)).toBe(false);
    });
    test("状态说明", () => {
        expect(describeLegacySource({ id: "a", path: "", state: "dismissed" }).detail).toContain("不再提示");
        expect(describeLegacySource({ id: "a", path: "", state: "done", report: { imported: { 画布: 2, 素材: 0 } } }).detail).toBe("上次迁移了：画布 2。");
        expect(describeLegacySource({ id: "a", path: "", state: "unreadable", counts: { error: "库损坏" } }).detail).toBe("库损坏");
    });
});
