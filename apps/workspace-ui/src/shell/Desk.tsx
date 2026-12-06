import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { ArrowUpRight } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import { useWindows } from "@/core/window";
import { SPACES, type ResolvedTool, type SpaceId } from "@/registry/tools";
import { SettingsCenter } from "@/modules/settings/SettingsCenter";
import { EmptyState, SearchInput } from "@/ui";
import { useTools } from "./useTools";
import { showDesk, useDesk } from "./deskStore";
import { WindowFrame } from "./WindowFrame";
import { ToolHost } from "./ToolHost";

function ToolCard({ tool }: { tool: ResolvedTool }) {
  const Icon = tool.Icon;
  return (
    <button className="hh-tool-card" onClick={() => (tool.id === "home" ? showDesk("home") : navigate(tool.id))}>
      <div className="hh-tool-card__top">
        <span className="hh-tool-card__icon">
          <Icon />
        </span>
      </div>
      <span className="hh-tool-card__name">{tool.short}</span>
      <span className="hh-tool-card__desc">{tool.description}</span>
      <span className="hh-tool-card__meta">
        <span className="hh-spot-cta">
          打开 <ArrowUpRight size={13} />
        </span>
      </span>
    </button>
  );
}

function CategoryView({ spaceId }: { spaceId: SpaceId }) {
  const tools = useTools();
  const space = SPACES.find((s) => s.id === spaceId) || SPACES[0];
  const [q, setQ] = useState("");
  const list = tools.filter((t) => t.space === space.id);
  const query = q.trim().toLowerCase();
  const shown = query ? list.filter((t) => (t.name + t.short + (t.description || "")).toLowerCase().includes(query)) : list;

  const catStyle = {
    ["--cat-c1" as any]: space.color,
    ["--cat-c2" as any]: space.color2,
  } as CSSProperties;

  return (
    <div className="hh-cat" style={catStyle}>
      <div className="hh-cat__head">
        <h1 className="hh-cat__title">
          {space.name}
          <span className="hh-cat__count">{list.length} 项</span>
        </h1>
        <SearchInput value={q} onChange={setQ} placeholder="搜索工具…" style={{ width: 220 }} />
      </div>

      {shown.length === 0 ? (
        <EmptyState cat title="没有匹配工具" />
      ) : (
        <div className="hh-tool-grid">
          {shown.map((t) => (
            <ToolCard key={t.id} tool={t} />
          ))}
        </div>
      )}
    </div>
  );
}

/** 主工作舞台：单窗口 100% 全铺内嵌 + 后台状态保活 */
export function Desk() {
  const view = useDesk((s) => s.view);
  const settingsTab = useDesk((s) => s.settingsTab);
  const wins = useWindows((s) => s.wins);
  const focusedId = useWindows((s) => s.focusedId);
  const setDeskRect = useWindows((s) => s.setDesk);
  const tools = useTools();
  const ref = useRef<HTMLDivElement>(null);
  const byId = useMemo(() => new Map(tools.map((t) => [t.id, t])), [tools]);
  const home = byId.get("home");

  const hasActiveTool = Boolean(focusedId && wins.some((w) => w.id === focusedId && w.mode !== "min"));

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([entry]) => {
      const r = entry.contentRect;
      setDeskRect({ width: Math.round(r.width), height: Math.round(r.height) });
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [setDeskRect]);

  useEffect(() => {
    if (!hasActiveTool) return;
    let raf2 = 0;
    const raf1 = window.requestAnimationFrame(() => {
      window.dispatchEvent(new Event("resize"));
      raf2 = window.requestAnimationFrame(() => {
        window.dispatchEvent(new Event("resize"));
      });
    });
    return () => {
      window.cancelAnimationFrame(raf1);
      window.cancelAnimationFrame(raf2);
    };
  }, [focusedId, hasActiveTool]);

  return (
    <div className="hh-desk" ref={ref}>
      <div className={clsx("hh-desk__view", hasActiveTool && "hh-desk__view--hidden")} aria-hidden={hasActiveTool}>
        {view === "home" || view === "data" ? (
          <ToolHost tool={home} />
        ) : view === "settings" ? (
          <SettingsCenter key={settingsTab} initialTab={settingsTab} />
        ) : (
          <CategoryView spaceId={view} />
        )}
      </div>

      {wins.length > 0 && (
        <div className={clsx("hh-desk__stage hh-desk__stage--full", !hasActiveTool && "hh-desk__stage--idle")}>
          <div key="stage-body" className="hh-stage-body hh-stage-body--full">
            {wins.map((w) => {
              const t = byId.get(w.id);
              return t ? <WindowFrame key={w.id} win={w} tool={t} /> : null;
            })}
          </div>
        </div>
      )}
    </div>
  );
}
