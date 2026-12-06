import { useMemo, useState, type CSSProperties } from "react";
import { Check, Plus, RotateCcw, Star } from "lucide-react";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import { usePrefs } from "@/core/prefs";
import { SPACES, type ResolvedTool, type SpaceId } from "@/registry/tools";
import { Badge, Button, Dialog, Popover, SearchInput, toast } from "@/ui";
import { useConn } from "@/core/conn";
import { useVisibleTools } from "./useTools";

/** 切换「我的常用」并静默同步服务端收藏接口 */
export function togglePinnedSync(toolId: string) {
  usePrefs.getState().togglePinned(toolId);
  api("/api/v1/studio/favorites", {
    method: "POST",
    body: { toolId },
    skipAuthPrompt: true,
    skipLicensePrompt: true,
  }).catch(() => undefined);
}

function useGroupedTools(query: string) {
  const tools = useVisibleTools();
  const isStrictAdmin = useConn((s) => s.user?.role === "admin");
  return useMemo(() => {
    const q = query.trim().toLowerCase();
    const bySpace = new Map<SpaceId, ResolvedTool[]>();
    for (const sp of SPACES) bySpace.set(sp.id, []);
    for (const t of tools) {
      if (t.id === "home") continue;
      if (t.id === "admin-settings" && !isStrictAdmin) continue;
      const arr = bySpace.get(t.space);
      if (arr) arr.push(t);
    }
    return SPACES.filter((sp) => sp.id !== "home")
      .map((sp) => {
        const list = (bySpace.get(sp.id) || []).filter((t) => {
          if (!q) return true;
          return (t.name + " " + t.short + " " + (t.description || "") + " " + sp.name).toLowerCase().includes(q);
        });
        return { space: sp, list };
      })
      .filter((g) => g.list.length > 0);
  }, [tools, query, isStrictAdmin]);
}

/* ------------------------------------------------------------------ 首页「+ 添加常用」大弹窗 */
export function PinnedPickerDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const pinned = usePrefs((s) => s.pinned);
  const resetDefaultPinned = usePrefs((s) => s.resetDefaultPinned);
  const [q, setQ] = useState("");
  const groups = useGroupedTools(q);
  const pinSet = useMemo(() => new Set(pinned), [pinned]);

  return (
    <Dialog
      open={open}
      onClose={() => {
        setQ("");
        onClose();
      }}
      title="管理我的常用工具"
      description="按 7 大工作流分类自由勾选或取消，同步显示在左侧栏「我的常用」"
      icon={<Star />}
      size="lg"
      footerBetween
      footer={
        <>
          <Button
            size="sm"
            variant="ghost"
            icon={<RotateCcw />}
            onClick={() => {
              resetDefaultPinned();
              toast.success("已恢复 6 项精选默认常用工具");
            }}
          >
            恢复默认推荐
          </Button>
          <div className="hh-row hh-gap-2">
            <Badge tone="accent">已选 {pinned.length} 项</Badge>
            <Button
              variant="primary"
              onClick={() => {
                setQ("");
                onClose();
              }}
            >
              完成
            </Button>
          </div>
        </>
      }
    >
      <div className="hh-pin-picker-dialog">
        <SearchInput value={q} onChange={setQ} placeholder="搜索全部工具（按名称、功能或板块）…" autoFocus />
        <div className="hh-pin-picker-dialog__list">
          {groups.length === 0 ? (
            <div className="hh-pin-picker-empty">没有找到与「{q}」匹配的工具</div>
          ) : (
            groups.map(({ space, list }) => {
              const SpaceIcon = space.icon;
              return (
                <section
                  key={space.id}
                  className="hh-pin-picker-group"
                  style={{ ["--pp-c1" as any]: space.color, ["--pp-c2" as any]: space.color2 } as CSSProperties}
                >
                  <div className="hh-pin-picker-group__head">
                    <span className="hh-pin-picker-group__dot" />
                    <SpaceIcon size={13} style={{ color: space.color }} />
                    <span>{space.name}</span>
                    <span className="hh-pin-picker-group__count">{list.length}</span>
                  </div>
                  <div className="hh-pin-picker-grid">
                    {list.map((t) => {
                      const Icon = t.Icon;
                      const on = pinSet.has(t.id);
                      return (
                        <button
                          key={t.id}
                          type="button"
                          className={clsx("hh-pin-picker-card", on && "hh-pin-picker-card--on")}
                          onClick={() => togglePinnedSync(t.id)}
                          aria-pressed={on}
                        >
                          <span className="hh-pin-picker-card__icon">
                            <Icon />
                          </span>
                          <span className="hh-pin-picker-card__body">
                            <span className="hh-pin-picker-card__name hh-ellipsis">{t.short}</span>
                            <span className="hh-pin-picker-card__desc hh-ellipsis">{t.description || t.name}</span>
                          </span>
                          <span className={clsx("hh-pin-picker-card__check", on && "hh-pin-picker-card__check--on")}>
                            {on ? <Check size={13} /> : <Plus size={13} />}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </section>
              );
            })
          )}
        </div>
      </div>
    </Dialog>
  );
}

/* ------------------------------------------------------------------ 左侧栏「+」轻巧气泡选择器 */
export function PinnedPickerPopover({
  open,
  anchorEl,
  onClose,
}: {
  open: boolean;
  anchorEl: HTMLElement | null;
  onClose: () => void;
}) {
  const pinned = usePrefs((s) => s.pinned);
  const [q, setQ] = useState("");
  const groups = useGroupedTools(q);
  const pinSet = useMemo(() => new Set(pinned), [pinned]);

  return (
    <Popover
      open={open}
      anchorEl={anchorEl}
      onClose={() => {
        setQ("");
        onClose();
      }}
      side="right"
      align="start"
      width={300}
    >
      <div className="hh-pin-pop">
        <div className="hh-pin-pop__head">
          <span className="hh-pin-pop__title">
            <Star size={13} />
            管理我的常用
          </span>
          <span className="hh-pin-pop__count">已选 {pinned.length}</span>
        </div>
        <SearchInput size="sm" value={q} onChange={setQ} placeholder="搜索并点击勾选或取消…" autoFocus />
        <div className="hh-pin-pop__list">
          {groups.length === 0 ? (
            <div className="hh-pin-picker-empty">没有匹配的工具</div>
          ) : (
            groups.map(({ space, list }) => (
              <div key={space.id} className="hh-pin-pop__sec">
                <div className="hh-pin-pop__sec-label">
                  <span className="hh-pin-pop__sec-dot" style={{ background: space.color }} />
                  {space.name}
                </div>
                {list.map((t) => {
                  const Icon = t.Icon;
                  const on = pinSet.has(t.id);
                  return (
                    <button
                      key={t.id}
                      type="button"
                      className={clsx("hh-pin-pop__item", on && "hh-pin-pop__item--on")}
                      onClick={() => togglePinnedSync(t.id)}
                    >
                      <span className="hh-pin-pop__icon" style={{ color: space.color }}>
                        <Icon />
                      </span>
                      <span className="hh-ellipsis hh-grow">{t.short}</span>
                      <span className={clsx("hh-pin-pop__mark", on && "hh-pin-pop__mark--on")}>
                        {on ? <Check size={13} /> : <Plus size={13} />}
                      </span>
                    </button>
                  );
                })}
              </div>
            ))
          )}
        </div>
      </div>
    </Popover>
  );
}
