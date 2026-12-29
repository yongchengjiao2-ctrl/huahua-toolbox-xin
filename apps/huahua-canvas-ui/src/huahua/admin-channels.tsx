// HC-17：画布运维里的「渠道与模型」。官方渠道由花花站长后台下发，这里只读：同步状态（含失败数量和原因）+ 已同步的模型。
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Table, Tag } from "antd";
import { RefreshCw } from "lucide-react";
import { useMemo, useState } from "react";

import { AdminPageFrame } from "@/pages/admin/components/admin-shell";
import { CreationModelCatalogDialog } from "@/pages/admin/channels/creation-model-catalog-dialog";
import { AdminStatTile, AdminStatusBadge, type AdminStatusTone } from "@/pages/admin/components/admin-ui";
import { listAdminAllChannelModels, type AdminChannelModelListItem } from "@/services/api/admin-channels";
import { http } from "@/services/api/request";

type SyncFailure = { modelKey: string; reason: string };
type SyncStatus = {
    engineRunning: boolean;
    lastResult: "" | "ok" | "partial" | "failed" | "engine_not_running";
    lastError?: string;
    lastTrigger?: string;
    lastModelCount: number;
    lastFailedCount?: number;
    lastFailures?: SyncFailure[] | null;
    lastAttemptAt?: string;
    lastSuccessAt?: string;
};

const RESULT: Record<string, { label: string; tone: AdminStatusTone }> = {
    ok: { label: "全部成功", tone: "success" },
    partial: { label: "部分失败", tone: "warning" },
    failed: { label: "同步失败", tone: "error" },
    engine_not_running: { label: "引擎未启动", tone: "warning" },
    "": { label: "还没有同步过", tone: "neutral" },
};
const TRIGGER: Record<string, string> = { startup: "引擎启动", periodic: "定时", manual: "手动", auto: "改模型或售价后自动" };
const CAPABILITY: Record<string, string> = { text: "文本", image: "图片", video: "视频", audio: "音频" };
const syncKey = ["huahua-ops-sync"];
const modelsKey = ["huahua-ops-models"];

const formatTime = (value?: string) => (value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—");

export default function HuahuaChannelsPage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [busy, setBusy] = useState(false);
    const [previewOpen, setPreviewOpen] = useState(false);
    const [keyword, setKeyword] = useState("");
    const sync = useQuery({ queryKey: syncKey, queryFn: ({ signal }) => http.get<SyncStatus>("/admin/huahua-sync", { signal }), refetchInterval: 20_000 });
    const models = useQuery({ queryKey: modelsKey, queryFn: async () => (await listAdminAllChannelModels()).models });

    const syncNow = async () => {
        setBusy(true);
        try {
            const next = await http.post<SyncStatus>("/admin/huahua-sync");
            queryClient.setQueryData(syncKey, next);
            if (next.lastResult === "ok") message.success("已同步给画布引擎");
            else message.warning(next.lastResult === "partial" ? `已同步，但有 ${next.lastFailedCount} 个模型没有同步成功` : next.lastError || "没有同步");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步失败");
            void sync.refetch();
        } finally {
            setBusy(false);
            void models.refetch();
        }
    };

    const status = sync.data;
    const result = RESULT[status?.lastResult ?? ""] ?? RESULT[""];
    const failures = status?.lastFailures ?? [];
    const rows = useMemo(() => {
        const text = keyword.trim().toLowerCase();
        return (models.data ?? []).filter((item) => !text || `${item.displayName} ${item.modelKey}`.toLowerCase().includes(text));
    }, [keyword, models.data]);

    return (
        <AdminPageFrame
            title="渠道与模型"
            description="模型、售价和上下架在花花站长后台「花花画布 → 模型与同步」里改，保存后自动同步到这里；本页只读。"
            scroll
            actions={
                <>
                    <Button onClick={() => setPreviewOpen(true)}>创作端模型预览</Button>
                    <Button type="primary" loading={busy} icon={<RefreshCw className="size-4" />} onClick={() => void syncNow()}>
                        立即同步
                    </Button>
                </>
            }
        >
            {previewOpen ? <CreationModelCatalogDialog onClose={() => setPreviewOpen(false)} /> : null}
            <div className="huahua-ops-sync" data-testid="huahua-ops-sync">
                <AdminStatTile label="上次结果" value={result.label} detail={status?.lastTrigger ? TRIGGER[status.lastTrigger] || status.lastTrigger : undefined} />
                <AdminStatTile label="没同步成功" value={status?.lastFailedCount ?? 0} detail={`下发 ${status?.lastModelCount ?? 0} 个模型`} />
                <AdminStatTile label="上次尝试" value={formatTime(status?.lastAttemptAt)} />
                <AdminStatTile label="上次全部成功" value={formatTime(status?.lastSuccessAt)} />
            </div>
            {sync.isError ? <Alert type="error" showIcon message="同步状态没有读到" description={sync.error instanceof Error ? sync.error.message : undefined} /> : null}
            {status?.lastResult === "failed" ? <Alert type="error" showIcon message="上次同步失败，画布还在用之前的模型" description={status.lastError} /> : null}
            {failures.length ? (
                <Alert
                    type="warning"
                    showIcon
                    message={`${status?.lastFailedCount ?? failures.length} 个模型没有同步成功，用户在画布里看不到它们或仍是旧配置`}
                    description={
                        <ul className="huahua-ops-failures">
                            {failures.map((item, index) => (
                                <li key={`${item.modelKey}-${index}`}>
                                    {item.modelKey ? <code>{item.modelKey}</code> : null} {item.reason}
                                </li>
                            ))}
                        </ul>
                    }
                />
            ) : null}
            <Input.Search className="huahua-ops-search" allowClear placeholder="搜索模型名称或标识" aria-label="搜索模型" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
            {models.isError ? <Alert type="error" showIcon message="模型清单没有读到" description={models.error instanceof Error ? models.error.message : undefined} /> : null}
            <Table<AdminChannelModelListItem>
                rowKey="id"
                size="middle"
                loading={models.isPending}
                dataSource={rows}
                pagination={{ pageSize: 50, hideOnSinglePage: true }}
                scroll={{ x: 820 }}
                locale={{ emptyText: keyword ? "没有匹配的模型" : "还没有同步过来的模型" }}
                columns={[
                    {
                        title: "模型",
                        key: "model",
                        render: (_, item) => (
                            <div>
                                <div>
                                    {item.displayName || item.modelKey}{" "}
                                    {(item.tags ?? []).map((tag) => (
                                        <Tag key={tag.text}>{tag.text}</Tag>
                                    ))}
                                </div>
                                <code className="huahua-ops-key">{item.modelKey}</code>
                            </div>
                        ),
                    },
                    { title: "能力", key: "capability", width: 90, render: (_, item) => CAPABILITY[item.capability] ?? "—" },
                    { title: "请求协议", dataIndex: "protocol", width: 180, render: (value?: string) => value || "—" },
                    { title: "渠道", dataIndex: "channelName", width: 220 },
                    { title: "状态", key: "enabled", width: 100, render: (_, item) => <AdminStatusBadge label={item.enabled && item.channelEnabled ? "已上架" : "已下架"} tone={item.enabled && item.channelEnabled ? "success" : "neutral"} /> },
                ]}
            />
        </AdminPageFrame>
    );
}
