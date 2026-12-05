import "./overseas.css";
import { useCallback, useEffect, useState } from "react";
import { BarChart3, Building2, Flame, Grid2X2, Music, RefreshCw, Upload } from "lucide-react";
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
import { DramaDashboardTab } from "./components/DramaDashboardTab";
import { DramaChartsTab } from "./components/DramaChartsTab";
import { DramaMusicTab } from "./components/DramaMusicTab";
import { DramaOpsTab } from "./components/DramaOpsTab";
import { DramaImportDialog } from "./components/DramaImportDialog";
import { OverseasLegacyBiView } from "./components/OverseasLegacyBiView";

const INTEL_TABS: TabItem<IntelTabId>[] = [
  { value: "dashboard", label: "数据大盘与风向", icon: <BarChart3 /> },
  { value: "charts", label: "剧查查短剧榜单（日/周/月）", icon: <Flame /> },
  { value: "music", label: "爆款短剧音乐（国内 + 海外）", icon: <Music /> },
  { value: "ops", label: "承制方公司库 & 每日定时任务", icon: <Building2 /> },
  { value: "legacy-bi", label: "四维交叉热力 BI", icon: <Grid2X2 /> },
];

function consumeStoredTab(): IntelTabId | null {
  try {
    const raw = window.sessionStorage.getItem(DRAMA_INTEL_TAB_STORAGE_KEY);
    if (isValidIntelTab(raw)) {
      window.sessionStorage.removeItem(DRAMA_INTEL_TAB_STORAGE_KEY);
      return raw;
    }
  } catch {
    /* ignore storage restrictions */
  }
  return null;
}

function resolveInitialTab(): IntelTabId {
  const fromStorage = consumeStoredTab();
  if (fromStorage) return fromStorage;

  const fromSub = useRoute.getState().sub?.tab;
  if (isValidIntelTab(fromSub)) return fromSub;

  try {
    const fromUrl = new URLSearchParams(window.location.search).get("tab");
    if (isValidIntelTab(fromUrl)) return fromUrl;
  } catch {
    /* ignore */
  }
  return "dashboard";
}

export default function OverseasRanking({ tool }: ToolPageProps) {
  const active = useIsActiveWindow();
  const routeSubTab = useRoute((s) => s.sub?.tab);
  const routeToolId = useRoute((s) => s.toolId);

  const [activeTab, setActiveTab] = useState<IntelTabId>(resolveInitialTab);
  const [refreshToken, setRefreshToken] = useState(0);
  const [drillPreset, setDrillPreset] = useState<ChartDrillPreset | null>(null);
  const [drillSeq, setDrillSeq] = useState(0);
  const [importModal, setImportModal] = useState<{ open: boolean; kind: "drama" | "music" }>({
    open: false,
    kind: "drama",
  });

  // 响应 URL/路由子参数 (?tab=music 等)
  useEffect(() => {
    if (routeToolId === tool.id && isValidIntelTab(routeSubTab)) {
      setActiveTab(routeSubTab);
    }
  }, [routeToolId, routeSubTab, tool.id]);

  // 窗口重新聚焦激活时，消费 sessionStorage 中的待切换目标页签
  useEffect(() => {
    if (!active) return;
    const target = consumeStoredTab();
    if (target) {
      setActiveTab(target);
    }
  }, [active]);

  // 响应站内其他模块（如 BGM 推荐页）派发的直跳事件
  useEffect(() => {
    const onTabEvent = (evt: Event) => {
      const detail = (evt as CustomEvent<{ tab?: string }>).detail;
      if (isValidIntelTab(detail?.tab)) {
        consumeStoredTab();
        setActiveTab(detail.tab);
      }
    };
    window.addEventListener(DRAMA_INTEL_TAB_EVENT, onTabEvent);
    return () => window.removeEventListener(DRAMA_INTEL_TAB_EVENT, onTabEvent);
  }, []);

  const handleTabChange = useCallback(
    (next: IntelTabId) => {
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

  const handleDrillCharts = useCallback(
    (preset: ChartDrillPreset) => {
      setDrillPreset(preset);
      setDrillSeq((n) => n + 1);
      handleTabChange("charts");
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
        title="剧查查 · 国内外短剧情报与爆款短剧音乐中心"
        badge={
          <Badge tone="accent" dot>
            日 / 周 / 月实时追踪
          </Badge>
        }
        description="一站式追踪国内热力/飙升/新剧/端原生/免费短剧与海外出海榜单、国内外爆款短剧卡点配乐、承制方公司库及每日强制定时采集"
        actions={
          activeTab !== "legacy-bi" ? (
            <>
              <IconButton label="刷新当前情报视图" onClick={handleDataMutated}>
                <RefreshCw />
              </IconButton>
              <Button
                icon={<Upload />}
                onClick={() => handleOpenImport(activeTab === "music" ? "music" : "drama")}
              >
                导入 JSON/CSV
              </Button>
            </>
          ) : undefined
        }
      />

      <Tabs items={INTEL_TABS} value={activeTab} onChange={handleTabChange} />

      {activeTab === "dashboard" && (
        <DramaDashboardTab
          refreshToken={refreshToken}
          onDataMutated={handleDataMutated}
          onDrillCharts={handleDrillCharts}
          onOpenOps={() => handleTabChange("ops")}
        />
      )}

      {activeTab === "charts" && (
        <DramaChartsTab
          refreshToken={refreshToken}
          drillPreset={drillPreset}
          drillSeq={drillSeq}
          onOpenImport={handleOpenImport}
        />
      )}

      {activeTab === "music" && (
        <DramaMusicTab
          refreshToken={refreshToken}
          onOpenImport={handleOpenImport}
          onDrillDrama={handleDrillCharts}
        />
      )}

      {activeTab === "ops" && (
        <DramaOpsTab
          refreshToken={refreshToken}
          onDataMutated={handleDataMutated}
          onDrillCompany={handleDrillCharts}
        />
      )}

      {activeTab === "legacy-bi" && <OverseasLegacyBiView />}

      <DramaImportDialog
        open={importModal.open}
        defaultKind={importModal.kind}
        onClose={() => setImportModal((prev) => ({ ...prev, open: false }))}
        onImported={() => handleDataMutated()}
      />
    </Page>
  );
}
