// 素材选择器里的「花花素材库」来源（HC-08）：图片 / 视频 / 声音，共享 / 我的，搜索与分页都走服务端。
// 选择器只需要：来源按钮、左侧「范围」筛选、这一页的条目和分页；插入时由 asset-picker-modal 转成画布节点。
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";

import type { AssetLibraryPickerItem, AssetPickerMediaKind } from "@/components/assets/asset-library-picker-modal";
import { cn } from "@/lib/utils";

import { HUAHUA_ASSET_SCOPE_LABELS, huahuaAssetDescription, huahuaAssetKindLabel, listHuahuaAssets, type HuahuaAsset, type HuahuaAssetKind, type HuahuaAssetScope } from "./assets";

export const HUAHUA_PICKER_ID_PREFIX = "huahua:";

export function huahuaAssetToPickerItem(asset: HuahuaAsset): AssetLibraryPickerItem {
    return {
        id: HUAHUA_PICKER_ID_PREFIX + asset.id,
        title: asset.name,
        category: asset.mine ? "mine" : "shared",
        kindLabel: huahuaAssetKindLabel(asset.kind),
        mediaKind: asset.kind,
        imageUrl: asset.kind === "image" ? asset.mediaUrl : undefined,
        description: huahuaAssetDescription(asset),
        searchText: [asset.name, ...(asset.tags || []), asset.prompt || ""].join(" "),
        huahuaAsset: asset,
    };
}

function pickerKind(mediaKind: AssetPickerMediaKind | "all"): HuahuaAssetKind | "all" | null {
    if (mediaKind === "all") return "all";
    if (mediaKind === "image" || mediaKind === "video" || mediaKind === "audio") return mediaKind;
    return null; // 文本、角色卡：花花素材库没有
}

export function useHuahuaPickerSource({ open, enabled, active, mediaKind, keyword }: { open: boolean; enabled: boolean; active: boolean; mediaKind: AssetPickerMediaKind | "all"; keyword: string }) {
    const [scope, setScope] = useState<HuahuaAssetScope>("all");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(40);
    const kind = pickerKind(mediaKind);
    useEffect(() => setPage(1), [scope, kind, keyword, open]);
    useEffect(() => {
        if (open) setScope("all");
    }, [open]);
    const query = useQuery({
        queryKey: ["huahua-assets-picker", scope, kind, keyword, page, pageSize],
        queryFn: ({ signal }) => listHuahuaAssets({ kind: kind || "all", scope, q: keyword, page, pageSize, signal }),
        enabled: open && enabled && kind !== null,
        placeholderData: keepPreviousData,
        staleTime: 5_000,
    });
    const items = useMemo(() => (kind === null ? [] : (query.data?.items || []).map(huahuaAssetToPickerItem)), [kind, query.data]);
    const total = kind === null ? 0 : query.data?.total ?? 0;
    return {
        enabled,
        active,
        scope,
        setScope,
        items,
        total,
        countLabel: !enabled ? "" : query.isPlaceholderData || (!query.data && query.isFetching) ? "…" : String(total),
        loading: kind !== null && query.isPending,
        refreshing: query.isFetching,
        error: query.error instanceof Error ? query.error.message : query.isError ? "花花素材库读取失败" : "",
        refetch: () => void query.refetch(),
        pagination: {
            current: page,
            pageSize,
            total,
            onChange: (nextPage: number, nextPageSize: number) => {
                setPage(nextPage);
                setPageSize(nextPageSize);
            },
        },
    };
}

export type HuahuaPickerSource = ReturnType<typeof useHuahuaPickerSource>;

/** 左侧「范围」筛选：全部 / 共享 / 我的。 */
export function HuahuaScopeNav({ source }: { source: HuahuaPickerSource }) {
    return (
        <>
            <span className="asset-picker-nav-label">范围</span>
            {(Object.keys(HUAHUA_ASSET_SCOPE_LABELS) as HuahuaAssetScope[]).map((value) => (
                <button key={value} type="button" className={cn("assets-filter-item", source.scope === value && "is-active")} aria-pressed={source.scope === value} onClick={() => source.setScope(value)}>
                    <span className="assets-filter-item-label">{HUAHUA_ASSET_SCOPE_LABELS[value]}</span>
                    {source.scope === value ? <span className="assets-filter-count">{source.countLabel}</span> : null}
                </button>
            ))}
            <span className="asset-picker-nav-label" style={{ textTransform: "none", lineHeight: 1.5 }}>
                来自花花工具箱「资产与 Skill 库」；插入后会复制进当前画布。
            </span>
        </>
    );
}
