import "./overseas.css";
import { useCallback, useEffect, useState } from "react";
import { BarChart3, Flame, Globe, Music, RefreshCw, Upload } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { useRoute } from "@/core/router";
import { useIsActiveWindow } from "@/core/window";
import { Badge, Button, IconButton, Page, PageHeader, Tabs, type TabItem } from "@/ui";
import {
  DRAMA_INTEL_TAB_EVENT,
  DRAMA_INTEL_TAB_STORAGE_KEY,
  isValidIntelTab,
  type ChartDrillPreset,
  type IntelTabId,
} from "./intelLib";
import { TiktokOverseasTab } from "./components/TiktokOverseasTab";
import { TiktokAnalyticsTab } from "./components/TiktokAnalyticsTab";
import { DomesticRankingTab } from "./components/DomesticRankingTab";
import { DramaMusicTab } from "./components/DramaMusicTab";
import { DramaImportDialog } from "./components/DramaImportDialog";

type RadarTabId = "tiktok" | "analytics" | "domestic" | "music";

const RADAR_TABS: TabItem<RadarTabId>[] = [
  { value: "tiktok", label: "海外 TikTok 短剧热榜", icon: <Globe /> },
  { value: "analytics", label: "TikTok 数据分析", icon: <BarChart3 /> },
  { value: "domestic", label: "国内短剧排行榜 & 爆火题材拆解", icon: <Flame /> },
  { value: "music", label: "热门配乐（点击即听 · 洛雪直播）", icon: <Music /> },
];

function normalizeTab(raw: string | null | undefined): RadarTabId | null {
  if (!raw) return null;
  if (raw === "tiktok" || raw === "overseas" || raw === "charts") return "tiktok";
  if (raw === "analytics" || raw === "tk-analytics" || raw === "dashboard" || raw === "bi" || raw === "legacy-bi") {
    return "analytics";
  }
  if (raw === "domestic") return "domestic";
  if (raw === "music") return "music";
  if (isValidIntelTab(raw)) return "analytics";
  return null;
}

function consumeStoredTab(): RadarTabId | null {
  try {
    const raw = window.sessionStorage.getItem(DRAMA_INTEL_TAB_STORAGE_KEY);
    const norm = normalizeTab(raw);
    if (norm) {
      window.sessionStorage.removeItem(DRAMA_INTEL_TAB_STORAGE_KEY);
      return norm;
    }
  } catch {
    /* ignore storage restrictions */
  }
  return null;
}

function resolveInitialTab(): RadarTabId {
  const fromStorage = consumeStoredTab();
  if (fromStorage) return fromStorage;

  const fromSub = normalizeTab(useRoute.getState().sub?.tab);
  if (fromSub) return fromSub;

  try {
    const fromUrl = normalizeTab(new URLSearchParams(window.location.search).get("tab"));
    if (fromUrl) return fromUrl;
  } catch {
    /* ignore */
  }
  return "tiktok";
}

export default function OverseasRanking({ tool }: ToolPageProps) {
  const active = useIsActiveWindow();
  const routeSubTab = useRoute((s) => s.sub?.tab);
  const routeToolId = useRoute((s) => s.toolId);

  const [activeTab, setActiveTab] = useState<RadarTabId>(resolveInitialTab);
  const [refreshToken, setRefreshToken] = useState(0);
  const [drillSearch, setDrillSearch] = useState("");
  const [importModal, setImportModal] = useState<{ open: boolean; kind: "drama" | "music" }>({
    open: false,
    kind: "drama",
  });

  useEffect(() => {
    const norm = normalizeTab(routeSubTab);
    if (routeToolId === tool.id && norm) {
      setActiveTab(norm);
    }
  }, [routeToolId, routeSubTab, tool.id]);

  useEffect(() => {
    if (!active) return;
    const target = consumeStoredTab();
    if (target) setActiveTab(target);
  }, [active]);

  useEffect(() => {
    const onTabEvent = (evt: Event) => {
      const detail = (evt as CustomEvent<{ tab?: IntelTabId | string }>).detail;
      const norm = normalizeTab(detail?.tab);
      if (norm) {
        consumeStoredTab();
        setActiveTab(norm);
      }
    };
    window.addEventListener(DRAMA_INTEL_TAB_EVENT, onTabEvent);
    return () => window.removeEventListener(DRAMA_INTEL_TAB_EVENT, onTabEvent);
  }, []);

  const handleTabChange = useCallback(
    (next: RadarTabId) => {
      setActiveTab(next);
      if (active) {
        useRoute.getState().setSub({ tab: next });
      }
    },
    [active]
  );

  const handleDataMutated = useCallback(() => {
    setRefreshToken((n) => n + 1);
  }, []);

  const handleDrillDrama = useCallback(
    (preset: ChartDrillPreset) => {
      setDrillSearch(preset.search || preset.theme || "");
      handleTabChange(preset.market === "overseas" ? "tiktok" : "domestic");
    },
    [handleTabChange]
  );

  const handleOpenImport = useCallback((kind: "drama" | "music") => {
    setImportModal({ open: true, kind });
  }, []);

  return (
    <Page width="full" className="hh-overseas-root">
      <PageHeader
        icon={<tool.Icon />}
        title="短剧风向 · TikTok 数据分析与热歌雷达"
        badge={
          <Badge tone="accent" dot>
            TikTok 热榜 & 数据分析 · 爆火题材拆解 · 洛雪直连
          </Badge>
        }
        description="海外聚焦 TikTok 短剧投流热榜、五大出海赛区数据分析与黄金 3 秒钩子拆解；国内常驻爆火题材底层原因与剪辑建议；热门配乐单击即听"
        actions={
          <>
            <IconButton label="刷新当前榜单" onClick={handleDataMutated}>
              <RefreshCw />
            </IconButton>
            <Button
              size="sm"
              icon={<Upload />}
              onClick={() => handleOpenImport(activeTab === "music" ? "music" : "drama")}
            >
              导入榜单
            </Button>
          </>
        }
      />

      <Tabs items={RADAR_TABS} value={activeTab} onChange={handleTabChange} />

      {activeTab === "tiktok" && (
        <TiktokOverseasTab
          refreshToken={refreshToken}
          initialSearch={drillSearch}
          onOpenAnalytics={() => handleTabChange("analytics")}
        />
      )}

      {activeTab === "analytics" && (
        <TiktokAnalyticsTab
          refreshToken={refreshToken}
          onDrillRegionOrTheme={(q) => {
            setDrillSearch(q);
            handleTabChange("tiktok");
          }}
        />
      )}

      {activeTab === "domestic" && (
        <DomesticRankingTab refreshToken={refreshToken} initialSearch={drillSearch} />
      )}

      {activeTab === "music" && (
        <DramaMusicTab
          refreshToken={refreshToken}
          onOpenImport={handleOpenImport}
          onDrillDrama={handleDrillDrama}
        />
      )}

      <DramaImportDialog
        open={importModal.open}
        defaultKind={importModal.kind}
        onClose={() => setImportModal((prev) => ({ ...prev, open: false }))}
        onImported={() => handleDataMutated()}
      />
    </Page>
  );
}
