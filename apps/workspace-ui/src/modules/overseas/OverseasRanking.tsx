import "./overseas.css";
import { useCallback, useEffect, useState } from "react";
import { BarChart3, Flame, Music, RefreshCw, Upload } from "lucide-react";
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
import { DramaImportDialog } from "./components/DramaImportDialog";

type FocusedTabId = "charts" | "music" | "dashboard";

const INTEL_TABS: TabItem<FocusedTabId>[] = [
  { value: "charts", label: "今日热榜", icon: <Flame /> },
  { value: "music", label: "热门音乐 (洛雪直播)", icon: <Music /> },
  { value: "dashboard", label: "深度洞察与采集", icon: <BarChart3 /> },
];

function normalizeTab(raw: string | null | undefined): FocusedTabId | null {
  if (!raw) return null;
  if (raw === "charts" || raw === "music" || raw === "dashboard") return raw;
  if (raw === "ops" || raw === "legacy-bi") return "dashboard";
  if (isValidIntelTab(raw)) return "dashboard";
  return null;
}

function consumeStoredTab(): FocusedTabId | null {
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

function resolveInitialTab(): FocusedTabId {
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
  return "charts";
}

export default function OverseasRanking({ tool }: ToolPageProps) {
  const active = useIsActiveWindow();
  const routeSubTab = useRoute((s) => s.sub?.tab);
  const routeToolId = useRoute((s) => s.toolId);

  const [activeTab, setActiveTab] = useState<FocusedTabId>(resolveInitialTab);
  const [refreshToken, setRefreshToken] = useState(0);
  const [drillPreset, setDrillPreset] = useState<ChartDrillPreset | null>(null);
  const [drillSeq, setDrillSeq] = useState(0);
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
    (next: FocusedTabId) => {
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
        title="剧查查热榜 · 短剧与洛雪配乐"
        badge={
          <Badge tone="accent" dot>
            红果实时 + 海外榜单
          </Badge>
        }
        description="精简三栏视图：直看今日红果与海外热榜、热门配乐一键洛雪直连试听、按需展开深度趋势洞察与实时采集"
        actions={
          <>
            <IconButton label="刷新当前视图" onClick={handleDataMutated}>
              <RefreshCw />
            </IconButton>
            <Button
              size="sm"
              icon={<Upload />}
              onClick={() => handleOpenImport(activeTab === "music" ? "music" : "drama")}
            >
              导入
            </Button>
          </>
        }
      />

      <Tabs items={INTEL_TABS} value={activeTab} onChange={handleTabChange} />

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

      {activeTab === "dashboard" && (
        <DramaDashboardTab
          refreshToken={refreshToken}
          onDataMutated={handleDataMutated}
          onDrillCharts={handleDrillCharts}
          onOpenOps={() => handleTabChange("dashboard")}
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
