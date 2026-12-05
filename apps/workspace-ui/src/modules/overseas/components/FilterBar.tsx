import type { RefObject } from "react";
import { FilterX } from "lucide-react";
import { clsx } from "@/core/format";
import { Button, Card, SearchInput, Select, Tag } from "@/ui";
import {
  buildFilterChips,
  countActiveFilters,
  DURATION_PRESETS,
  EPISODE_PRESETS,
  uniqueOptions,
  type Analytics,
  type ChipKey,
  type Filters,
} from "../lib";
import s from "../overseas.module.css";

interface Props {
  filters: Filters;
  searchDraft: string;
  onSearchDraftChange: (v: string) => void;
  onSearchCommit: (v: string) => void;
  filterOptions?: Analytics["filterOptions"];
  onFilterChange: (patch: Partial<Filters>) => void;
  onRemoveChip: (key: ChipKey) => void;
  onClearAll: () => void;
  searchWrapRef: RefObject<HTMLDivElement | null>;
}

export function FilterBar({
  filters,
  searchDraft,
  onSearchDraftChange,
  onSearchCommit,
  filterOptions,
  onFilterChange,
  onRemoveChip,
  onClearAll,
  searchWrapRef,
}: Props) {
  const opts = filterOptions || {};
  const platforms = uniqueOptions(opts.platforms, filters.platform);
  const themes = uniqueOptions(opts.themes, filters.theme);
  const regions = uniqueOptions(opts.regions, filters.region);
  const languages = uniqueOptions(opts.languages, filters.language);

  const activeCount = countActiveFilters(filters);
  const chips = buildFilterChips(filters);

  return (
    <Card className={s.filterCard}>
      <div className={s.filterRow}>
        <div className={s.filterField}>
          <span className={s.filterLabel}>平台</span>
          <Select
            className={s.filterSelect}
            aria-label="按平台筛选"
            placeholder="全部平台"
            value={filters.platform}
            options={platforms.map((v) => ({ value: v, label: v }))}
            onChange={(e) => onFilterChange({ platform: e.target.value })}
          />
        </div>

        <div className={s.filterField}>
          <span className={s.filterLabel}>主题</span>
          <Select
            className={s.filterSelect}
            aria-label="按主题筛选"
            placeholder="全部主题"
            value={filters.theme}
            options={themes.map((v) => ({ value: v, label: v }))}
            onChange={(e) => onFilterChange({ theme: e.target.value })}
          />
        </div>

        <div className={s.filterField}>
          <span className={s.filterLabel}>地区</span>
          <Select
            className={s.filterSelect}
            aria-label="按地区筛选"
            placeholder="全部地区"
            value={filters.region}
            options={regions.map((v) => ({ value: v, label: v }))}
            onChange={(e) => onFilterChange({ region: e.target.value })}
          />
        </div>

        <div className={s.filterField}>
          <span className={s.filterLabel}>语种</span>
          <Select
            className={s.filterSelect}
            aria-label="按语种筛选"
            placeholder="全部语种"
            value={filters.language}
            options={languages.map((v) => ({ value: v, label: v }))}
            onChange={(e) => onFilterChange({ language: e.target.value })}
          />
        </div>

        <div
          ref={searchWrapRef}
          className={s.searchWrap}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              onSearchCommit(searchDraft);
            }
          }}
        >
          <SearchInput
            value={searchDraft}
            onChange={onSearchDraftChange}
            placeholder="搜索剧名 / 英文原名 / 标签 / 备注（/ 聚焦）"
          />
        </div>

        <Button variant="ghost" icon={<FilterX />} disabled={activeCount === 0} onClick={onClearAll}>
          {activeCount > 0 ? `清空筛选 (${activeCount})` : "清空筛选"}
        </Button>
      </div>

      <div className={s.pillRows}>
        <div className={s.pillGroup}>
          <span className={s.pillGroupTitle}>集数区间</span>
          {EPISODE_PRESETS.map((p) => {
            const active = filters.minEpisodes === p.min && filters.maxEpisodes === p.max;
            return (
              <button
                key={p.key}
                type="button"
                className={clsx(s.pillBtn, active && s.pillBtnActive)}
                onClick={() => onFilterChange({ minEpisodes: p.min, maxEpisodes: p.max })}
              >
                {p.label}
              </button>
            );
          })}
        </div>

        <div className={s.pillGroup}>
          <span className={s.pillGroupTitle}>单集时长</span>
          {DURATION_PRESETS.map((p) => {
            const active = filters.minEpSec === p.min && filters.maxEpSec === p.max;
            return (
              <button
                key={p.key}
                type="button"
                className={clsx(s.pillBtn, active && s.pillBtnActive)}
                onClick={() => onFilterChange({ minEpSec: p.min, maxEpSec: p.max })}
              >
                {p.label}
              </button>
            );
          })}
        </div>
      </div>

      {chips.length > 0 && (
        <div className={s.chipsRow}>
          <span className={s.pillGroupTitle}>已选条件</span>
          {chips.map((ch) => (
            <Tag key={ch.key} active onRemove={() => onRemoveChip(ch.key)}>
              {ch.label}
            </Tag>
          ))}
        </div>
      )}
    </Card>
  );
}
