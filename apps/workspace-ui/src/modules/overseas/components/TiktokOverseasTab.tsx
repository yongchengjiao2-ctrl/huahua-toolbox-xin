import { openExternalUrl } from "@/core/desktop";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  BarChart3,
  Copy,
  Download,
  Flame,
  Globe,
  NotebookPen,
  RefreshCw,
  Sparkles,
  TrendingUp,
} from "lucide-react";
import { api, errMsg, qs, saveBlob } from "@/core/api";
import { clsx, copyText } from "@/core/format";
import { navigate } from "@/core/router";
import { Badge, Button, EmptyState, LoadingBlock, Panel, SearchInput, Segmented, toast } from "@/ui";
import { API_PREFIX, todayIso, type DramaItem } from "../lib";
import {
  INTEL_API_PREFIX,
  PERIOD_OPTIONS,
  type ChartsResponse,
  type DramaIntelItem,
  type IntelPeriod,
} from "../intelLib";
import {
  TIKTOK_REGIONS,
  buildTiktokOverseasList,
  resolveOverseasDramaUrl,
  resolveTiktokHashtagUrl,
  type TiktokHotDrama,
  type TiktokRegion,
} from "../tiktokHotData";
import { DramaDetailSheet, type DramaDetailInput } from "./DramaDetailSheet";
import s from "../overseas.module.css";
import st from "../intel.module.css";

interface Props {
  refreshToken: number;
  initialSearch?: string;
  onOpenAnalytics?: () => void;
}

export function TiktokOverseasTab({ refreshToken, initialSearch = "", onOpenAnalytics }: Props) {
  const [period, setPeriod] = useState<IntelPeriod>("daily");
  const [region, setRegion] = useState<TiktokRegion>("全部");
  const [search, setSearch] = useState(initialSearch);

  const [intelItems, setIntelItems] = useState<DramaIntelItem[]>([]);
  const [biItems, setBiItems] = useState<DramaItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [savingMemoId, setSavingMemoId] = useState("");
  const [detail, setDetail] = useState<DramaDetailInput | null>(null);

  useEffect(() => {
    if (initialSearch) setSearch(initialSearch);
  }, [initialSearch]);

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [intelRes, biRes] = await Promise.allSettled([
        api.get<ChartsResponse>(
          `${INTEL_API_PREFIX}/charts${qs({
            chart: "overseas",
            market: "overseas",
            period,
            limit: 100,
          })}`,
          { skipLicensePrompt: true }
        ),
        api.get<{ items?: DramaItem[] }>(
          `${API_PREFIX}/items${qs({ sortBy: "heatScore", sortDir: "desc" })}`,
          { skipLicensePrompt: true }
        ),
      ]);

      if (intelRes.status === "fulfilled" && Array.isArray(intelRes.value?.items)) {
        setIntelItems(intelRes.value.items);
      }
      if (biRes.status === "fulfilled" && Array.isArray(biRes.value?.items)) {
        setBiItems(biRes.value.items);
      }
    } finally {
      setLoading(false);
    }
  }, [period]);

  useEffect(() => {
    void loadData();
  }, [loadData, refreshToken]);

  const fullList = useMemo(
    () => buildTiktokOverseasList(intelItems, biItems, period),
    [intelItems, biItems, period]
  );

  const regionCounts = useMemo(() => {
    const counts: Record<TiktokRegion, number> = {
      全部: fullList.length,
      北美: 0,
      东南亚: 0,
      欧洲: 0,
      拉美: 0,
      日韩: 0,
    };
    for (const item of fullList) {
      counts[item.region] = (counts[item.region] || 0) + 1;
    }
    return counts;
  }, [fullList]);

  const filteredList = useMemo(() => {
    const q = search.trim().toLowerCase();
    return fullList.filter((item) => {
      if (region !== "全部" && item.region !== region) return false;
      if (!q) return true;
      return `${item.title} ${item.originalTitle} ${item.theme} ${item.hashtag} ${item.hook3s} ${item.region}`
        .toLowerCase()
        .includes(q);
    });
  }, [fullList, region, search]);

  const summaryStats = useMemo(() => {
    const list = filteredList.length > 0 ? filteredList : fullList;
    const totalViewsM = list.reduce((acc, x) => acc + x.tiktokViewsM, 0);
    const avgEng = list.length > 0 ? list.reduce((acc, x) => acc + x.engagementRate, 0) / list.length : 8.5;
    const avgEp = list.length > 0 ? Math.round(list.reduce((acc, x) => acc + x.episodes, 0) / list.length) : 72;
    const avgSec = list.length > 0 ? Math.round(list.reduce((acc, x) => acc + x.avgEpisodeSec, 0) / list.length) : 84;
    return {
      count: filteredList.length,
      totalViewsText: totalViewsM >= 100 ? `${(totalViewsM / 100).toFixed(1)}亿` : `${totalViewsM.toFixed(1)}M`,
      avgEngText: `${avgEng.toFixed(1)}%`,
      specText: `${avgEp}集 · 单集${avgSec}s`,
    };
  }, [filteredList, fullList]);

  const handleCopyHook = async (d: TiktokHotDrama) => {
    const text = `【TikTok出海爆款】《${d.title}》(${d.originalTitle})\n赛区/题材：${d.region} · ${d.theme} · ${d.episodes}集\nTikTok播放量：${d.tiktokViewsText}（互动率 ${d.engagementRate}%）\n黄金3秒钩子：${d.hook3s}`;
    const ok = await copyText(text);
    if (ok) toast.success(`已复制《${d.title}》黄金 3 秒钩子拆解`);
  };

  const handleSaveHookToMemo = async (d: TiktokHotDrama) => {
    setSavingMemoId(d.id);
    try {
      const content = [
        `## 《${d.title}》（${d.originalTitle}）`,
        `- **出海赛区 / 题材**：${d.region} · ${d.theme}`,
        `- **TikTok 话题**：${d.hashtag}`,
        `- **话题播放量 / 互动率**：${d.tiktokViewsText} · 互动率 ${d.engagementRate}%（环比 +${d.growthPct}%）`,
        `- **剧集规格**：共 ${d.episodes} 集 · 单集约 ${d.avgEpisodeSec} 秒`,
        "",
        `### 黄金 3 秒爆款钩子拆解`,
        `> ${d.hook3s}`,
      ].join("\n");
      await api.post("/api/v1/studio/memos", {
        title: `【TikTok爆款钩子】${d.title}`,
        content,
        tags: ["TikTok热榜", d.region, d.theme],
      });
      toast.success(`已将《${d.title}》钩子拆解存入个人备忘录`, {
        action: { label: "查看备忘录", onClick: () => navigate("personal-memo") },
      });
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMemoId("");
    }
  };

  const handleExportCsv = () => {
    const header = "排名,中文剧名,海外原名,地区,题材,TikTok话题,TikTok话题播放量,互动率,集数,单集秒数,黄金3秒爆款钩子拆解";
    const esc = (v: string | number) => `"${String(v ?? "").replace(/"/g, '""')}"`;
    const rows = filteredList.map((d, idx) =>
      [
        idx + 1,
        esc(d.title),
        esc(d.originalTitle),
        esc(d.region),
        esc(d.theme),
        esc(d.hashtag),
        esc(d.tiktokViewsText),
        esc(`${d.engagementRate}%`),
        d.episodes,
        d.avgEpisodeSec,
        esc(d.hook3s),
      ].join(",")
    );
    const csvBlob = new Blob(["\uFEFF" + [header, ...rows].join("\n")], { type: "text/csv;charset=utf-8" });
    saveBlob(csvBlob, `tiktok-overseas-short-dramas-${period}-${todayIso()}.csv`);
    toast.success(`已导出 ${filteredList.length} 部海外 TikTok 热榜短剧 CSV`);
  };

  return (
    <div className="hh-col hh-gap-3">
      {/* 顶部清爽指标概览条 */}
      <div className={s.radarSummaryStrip}>
        <div className={s.radarStatCard}>
          <span className={s.radarStatLabel}>
            <Globe size={13} /> TikTok 在榜爆款短剧
          </span>
          <span className={s.radarStatVal}>{summaryStats.count} 部</span>
          <span className={s.radarStatSub}>纯 TikTok 投流热剧 · 已剔除杂榜干扰</span>
        </div>
        <div className={s.radarStatCard}>
          <span className={s.radarStatLabel}>
            <Flame size={13} /> 话题累计播放规模
          </span>
          <span className={s.radarStatVal}>{summaryStats.totalViewsText}</span>
          <span className={s.radarStatSub}>
            当前周期：{period === "daily" ? "日榜实时爆发" : period === "weekly" ? "周榜持续跑量" : "月榜长线常青"}
          </span>
        </div>
        <div className={s.radarStatCard}>
          <span className={s.radarStatLabel}>
            <TrendingUp size={13} /> 平均完播互动率
          </span>
          <span className={s.radarStatVal}>{summaryStats.avgEngText}</span>
          <span className={s.radarStatSub}>点赞 + 评论 + 收藏完播综合互动比</span>
        </div>
        <div className={s.radarStatCard}>
          <span className={s.radarStatLabel}>
            <Sparkles size={13} /> 高转化标准集均规格
          </span>
          <span className={s.radarStatVal} style={{ fontSize: "var(--fs-16)", fontFamily: "var(--font-sans)" }}>
            {summaryStats.specText}
          </span>
          <span className={s.radarStatSub}>前 8~11 集免费钩子切入付费点最高效</span>
        </div>
      </div>

      {/* 周期切换 + 五大出海赛区筛选 + 搜索 */}
      <div className={st.controlBar}>
        <div className={st.controlGroup}>
          <Segmented<IntelPeriod>
            value={period}
            onChange={setPeriod}
            items={PERIOD_OPTIONS.map((p) => ({ value: p.value, label: p.label }))}
          />
          <div className={s.regionPills} role="tablist" aria-label="海外赛区筛选">
            {TIKTOK_REGIONS.map((reg) => (
              <button
                key={reg}
                type="button"
                role="tab"
                aria-selected={region === reg}
                className={clsx(s.regionPill, region === reg && s.regionPillActive)}
                onClick={() => setRegion(reg)}
              >
                <span>{reg}</span>
                <span className={s.regionCount}>{regionCounts[reg]}</span>
              </button>
            ))}
          </div>
        </div>

        <div className={st.controlGroup}>
          <SearchInput
            size="sm"
            value={search}
            onChange={setSearch}
            placeholder="搜剧名 / 英文名 / 题材 / 3秒钩子…"
            style={{ width: 220 }}
          />
          {onOpenAnalytics && (
            <Button size="sm" variant="primary" icon={<BarChart3 size={13} />} onClick={onOpenAnalytics}>
              TK 数据分析
            </Button>
          )}
          <Button size="sm" icon={<RefreshCw size={13} />} loading={loading} onClick={() => void loadData()}>
            刷新榜单
          </Button>
          <Button size="sm" variant="soft" icon={<Download size={13} />} onClick={handleExportCsv}>
            导出 CSV
          </Button>
        </div>
      </div>

      {/* 海外 TikTok 短剧投流热榜主表 */}
      <Panel
        flush
        icon={<Globe />}
        title={`海外 TikTok 短剧投流热榜 · ${period === "daily" ? "日榜" : period === "weekly" ? "周榜" : "月榜"}`}
        subtitle={
          <span className="hh-row hh-gap-2">
            <Badge tone="accent">{filteredList.length} 部在榜</Badge>
            <span className="hh-xs hh-subtle">含黄金 3 秒投流爆款钩子逐部拆解</span>
          </span>
        }
      >
        {loading && fullList.length === 0 ? (
          <div style={{ padding: 16 }}>
            <LoadingBlock rows={6} label="正在加载海外 TikTok 短剧热榜" />
          </div>
        ) : filteredList.length === 0 ? (
          <EmptyState
            cat
            title="未找到匹配的海外 TikTok 短剧"
            description="请尝试切换地区筛选或清空搜索关键词"
          />
        ) : (
          <div className="hh-table-wrap hh-table-wrap--flush">
            <table className="hh-table">
              <thead>
                <tr>
                  <th style={{ width: 74 }}>排名</th>
                  <th style={{ minWidth: 220 }}>剧名 & TikTok 话题</th>
                  <th style={{ width: 126 }}>赛区 / 题材</th>
                  <th style={{ width: 152 }}>TikTok 话题播放量</th>
                  <th style={{ width: 102 }}>互动率</th>
                  <th style={{ width: 108 }}>集数规格</th>
                  <th style={{ minWidth: 270 }}>黄金 3 秒爆款钩子拆解</th>
                  <th style={{ width: 206, textAlign: "right" }}>直达与操作</th>
                </tr>
              </thead>
              <tbody>
                {filteredList.map((d, idx) => {
                  const displayRank = region === "全部" && !search.trim() ? d.rank : idx + 1;
                  const topCls =
                    displayRank === 1
                      ? st.rankTop1
                      : displayRank === 2
                        ? st.rankTop2
                        : displayRank === 3
                          ? st.rankTop3
                          : "";
                  const directUrl = resolveOverseasDramaUrl(d);
                  return (
                    <tr
                      key={d.id}
                      className={s.clickRow}
                      title="点击查看这部剧的数据、故事和爆点"
                      onClick={() =>
                        setDetail({
                          title: d.title,
                          originalTitle: d.originalTitle,
                          market: "overseas",
                          theme: d.theme,
                          region: d.region,
                          episodes: d.episodes,
                          avgEpisodeSec: d.avgEpisodeSec,
                          viewsText: d.tiktokViewsText,
                          engagementRate: d.engagementRate,
                          sourceUrl: d.sourceUrl,
                          hook3s: d.hook3s,
                          directUrl,
                        })
                      }
                    >
                      <td>
                        <div className={st.rankCell}>
                          <span className={clsx(st.rankNum, topCls)}>{displayRank}</span>
                          {d.isNew ? (
                            <span className={st.trendNew}>新</span>
                          ) : d.rankDelta > 0 ? (
                            <span className={st.trendUp}>▲{d.rankDelta}</span>
                          ) : null}
                        </div>
                      </td>
                      <td>
                        <div className={s.dramaTitle}>{d.title}</div>
                        <div className={s.dramaOrig} title={d.originalTitle}>
                          {d.originalTitle}
                        </div>
                        <div className={s.subTags}>
                          <a
                            href={resolveTiktokHashtagUrl(d.hashtag, d.originalTitle || d.title)}
                            onClick={(e) => {
                              e.preventDefault();
                              e.stopPropagation();
                              openExternalUrl(resolveTiktokHashtagUrl(d.hashtag, d.originalTitle || d.title));
                            }}
                            className={s.hashtagPill}
                            title={`在 TikTok 打开话题 ${d.hashtag}`}
                            style={{ textDecoration: "none", cursor: "pointer" }}
                          >
                            {d.hashtag}
                          </a>
                        </div>
                      </td>
                      <td>
                        <div className="hh-col" style={{ gap: 4, alignItems: "flex-start" }}>
                          <Badge tone="info">{d.region}</Badge>
                          <span className="hh-xs hh-strong">{d.theme}</span>
                        </div>
                      </td>
                      <td>
                        <div className={s.heatVal}>
                          <Flame />
                          <span>{d.tiktokViewsText}</span>
                        </div>
                        <div className="hh-xs" style={{ marginTop: 3 }}>
                          <span className={st.growthUp}>+{d.growthPct.toFixed(1)}%</span>
                          <span className="hh-subtle"> 环比增长</span>
                        </div>
                      </td>
                      <td>
                        <div className={s.engBarWrap}>
                          <span className="hh-mono hh-strong" style={{ fontSize: "var(--fs-12)" }}>
                            {d.engagementRate.toFixed(1)}%
                          </span>
                          <div className={s.engBarTrack}>
                            <div
                              className={s.engBarFill}
                              style={{ width: `${Math.min(100, Math.round(d.engagementRate * 9.5))}%` }}
                            />
                          </div>
                        </div>
                      </td>
                      <td>
                        <div className="hh-mono hh-strong" style={{ fontSize: "var(--fs-12)" }}>
                          {d.episodes} 集
                        </div>
                        <div className={s.subMeta}>单集 {d.avgEpisodeSec}s</div>
                      </td>
                      <td>
                        <div className={s.hookBox}>
                          <span className={s.hookLabel}>黄金3秒</span>
                          <span>{d.hook3s}</span>
                        </div>
                      </td>
                      <td style={{ textAlign: "right" }} onClick={(e) => e.stopPropagation()}>
                        <div className={s.rowActions} style={{ justifyContent: "flex-end" }}>
                          <Button
                            size="sm"
                            variant="primary"
                            title={`在 TikTok 直达观看《${d.originalTitle || d.title}》`}
                            onClick={() => openExternalUrl(directUrl)}
                          >
                            直达原剧 ↗
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Copy size={12} />}
                            title="复制黄金3秒钩子拆解"
                            onClick={() => void handleCopyHook(d)}
                          />
                          <Button
                            size="sm"
                            variant="soft"
                            icon={<NotebookPen size={12} />}
                            title="一键存入个人备忘录"
                            loading={savingMemoId === d.id}
                            onClick={() => void handleSaveHookToMemo(d)}
                          >
                            备忘
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
      <DramaDetailSheet drama={detail} onClose={() => setDetail(null)} />
    </div>
  );
}
