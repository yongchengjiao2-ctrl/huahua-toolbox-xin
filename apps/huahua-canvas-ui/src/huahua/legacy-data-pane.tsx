// HC-18：设置 → 旧版画布数据。用户点过「不再提示」后，从这里重新检查并迁移；普通用户也能用。
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Tag } from "antd";
import { RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { http } from "@/services/api/request";
import { describeLegacySource, legacyMigratable, type LegacyStatus } from "./legacy-data";

const queryKey = ["huahua-legacy-data"];

export function HuahuaLegacyDataPane() {
    const { t } = useTranslation();
    const { message } = App.useApp();
    const client = useQueryClient();
    const [starting, setStarting] = useState(false);
    const wasRunning = useRef(false);
    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => http.get<LegacyStatus>("/huahua/legacy-data", { signal }),
        staleTime: 0,
        refetchInterval: ({ state }) => (state.data?.running ? 1000 : false),
    });
    const status = query.data;
    const running = Boolean(status?.running);

    useEffect(() => {
        if (wasRunning.current && !running && status && !status.lastError) message.success("旧版画布数据已迁移，刷新画布后就能看到");
        wasRunning.current = running;
    }, [message, running, status]);

    const recheck = async () => {
        const result = await query.refetch();
        if (result.data && !result.data.sources.length) message.info("没有找到旧版画布数据");
    };
    const migrate = async () => {
        setStarting(true);
        try {
            const next = await http.post<LegacyStatus>("/huahua/legacy-data/migrate");
            wasRunning.current = true; // 数据很少时，接口返回前就可能已经迁完
            client.setQueryData(queryKey, next);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "迁移没有开始，请稍后重试");
        } finally {
            setStarting(false);
        }
    };

    return (
        <>
            <div className="settings-pane-header">
                <div className="min-w-0">
                    <h2>{t("settings.sections.legacy-data.label")}</h2>
                    <p>把这台电脑上旧版画布的画布、短剧项目和素材迁到花花画布。不会覆盖新画布里的内容，旧数据原样保留。</p>
                </div>
            </div>
            <div className="settings-section space-y-4" data-testid="huahua-legacy-data">
                {query.isError ? <Alert type="error" showIcon message="检查失败" description={query.error instanceof Error ? query.error.message : "请稍后重试"} /> : null}
                {status?.lastError ? <Alert type="error" showIcon message="上次迁移没有完成" description={status.lastError} /> : null}
                {status && !status.sources.length ? <Alert type="info" showIcon message="没有找到旧版画布数据" description="这台电脑上没有旧版画布的数据目录；用网页版或云端画布时也不会有。" /> : null}
                {status?.sources.map((source) => {
                    const view = describeLegacySource(source);
                    return (
                        <div key={source.id} className="rounded-lg border border-border p-3 text-sm">
                            <div className="flex flex-wrap items-center gap-2">
                                <Tag color={view.tone}>{view.label}</Tag>
                                <span className="min-w-0 break-all text-xs text-foreground/55">{source.path}</span>
                            </div>
                            <p className="m-0 mt-2 leading-6">{view.detail}</p>
                        </div>
                    );
                })}
                {running ? <p role="status">{status?.total ? `正在复制素材 ${status.done} / ${status.total}，` : "正在读取旧数据，"}可以继续使用画布。</p> : null}
                <div className="flex flex-wrap gap-2">
                    <Button icon={<RefreshCw className="size-4" />} loading={query.isFetching && !running} disabled={running} onClick={() => void recheck()}>
                        重新检查旧版画布数据
                    </Button>
                    {legacyMigratable(status) || running ? (
                        <Button type="primary" loading={starting || running} onClick={() => void migrate()}>
                            {status?.sources.some((source) => source.state === "pending" || source.state === "dismissed") ? "一键迁移" : "再迁移一次（只补缺的）"}
                        </Button>
                    ) : null}
                </div>
            </div>
        </>
    );
}
