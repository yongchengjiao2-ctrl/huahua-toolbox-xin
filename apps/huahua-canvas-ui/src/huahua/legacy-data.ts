// HC-18：设置 → 旧版画布数据。接口是引擎 internal/huahua/legacy.go（HC-20）；工具箱的首次提示见 workspace-ui LegacyDataPrompt.tsx。
export type LegacySource = {
    id: string;
    path: string;
    state: "pending" | "done" | "dismissed" | "claimed" | "empty" | "unreadable";
    counts?: { canvases?: number; projects?: number; assets?: number; resources?: number; error?: string };
    report?: { imported?: Record<string, number>; missingFiles?: number; remoteFiles?: number };
};
export type LegacyStatus = { prompt: boolean; running: boolean; done: number; total: number; lastError?: string; sources: LegacySource[] };

/** 能不能点「迁移」：待迁移、点过「不再提示」、已迁移（再跑一次只补缺的）都可以。 */
export function legacyMigratable(status: LegacyStatus | undefined) {
    return Boolean(status && !status.running && status.sources.some((source) => ["pending", "dismissed", "done"].includes(source.state)));
}

export function describeLegacySource(source: LegacySource): { label: string; detail: string; tone: "default" | "success" | "warning" | "processing" } {
    switch (source.state) {
        case "pending": {
            const { canvases = 0, projects = 0, assets = 0 } = source.counts ?? {};
            return { label: "可以迁移", tone: "processing", detail: source.counts ? `有 ${canvases} 张画布、${projects} 个短剧项目、${assets} 个素材。` : "正在统计内容。" };
        }
        case "dismissed":
            return { label: "可以迁移", tone: "processing", detail: "之前选过「不再提示」，现在仍然可以迁移。" };
        case "done": {
            const imported = Object.entries(source.report?.imported ?? {}).filter(([, count]) => count > 0);
            const notes = [imported.length ? `上次迁移了：${imported.map(([name, count]) => `${name} ${count}`).join("、")}。` : "上次没有需要新增的内容。"];
            if (source.report?.missingFiles) notes.push(`有 ${source.report.missingFiles} 个文件在旧目录里已经不存在。`);
            if (source.report?.remoteFiles) notes.push(`有 ${source.report.remoteFiles} 个素材在你自己的对象存储上，需要重新上传。`);
            return { label: "已迁移", tone: "success", detail: notes.join("") };
        }
        case "claimed":
            return { label: "已被其他账号迁移", tone: "default", detail: "这份数据已经迁到本机的另一个花花账号，请用那个账号打开画布查看。" };
        case "unreadable":
            return { label: "读取失败", tone: "warning", detail: source.counts?.error || "旧版画布数据读不出来，请关闭旧版画布后重新检查。" };
        default:
            return { label: "没有内容", tone: "default", detail: "这个目录里没有画布、项目或素材。" };
    }
}
