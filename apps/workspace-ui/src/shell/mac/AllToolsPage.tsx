import { useMemo, useState, type CSSProperties } from "react";
import { Search } from "lucide-react";
import { clsx } from "@/core/format";
import { navigate } from "@/core/router";
import type { SpaceId } from "@/registry/tools";
import { PawPrint } from "@/ui";
import { useVisibleTools } from "../useTools";
import { MAC_SPACES, useRunningIds } from "./macStore";

/** 更多功能：分类胶囊 + 按空间分组的工具卡片网格（玻璃彩色图标 + 名称 + 一句话说明） */
export function AllToolsPage() {
  const tools = useVisibleTools();
  const running = useRunningIds();
  const [cat, setCat] = useState<SpaceId | "all">("all");
  const [q, setQ] = useState("");
  const runningSet = useMemo(() => new Set(running), [running]);

  const groups = useMemo(() => {
    const k = q.trim().toLowerCase();
    return MAC_SPACES.filter((sp) => sp.id !== "home")
      .filter((sp) => cat === "all" || sp.id === cat)
      .map((sp) => ({
        space: sp,
        list: tools.filter(
          (t) =>
            t.space === sp.id &&
            (!k || `${t.name} ${t.short} ${t.description || ""}`.toLowerCase().includes(k))
        ),
      }))
      .filter((g) => g.list.length > 0);
  }, [tools, cat, q]);

  return (
    <div className="hh-gx-page">
      <div className="hh-gx-page__inner">
        <div className="hh-gx-page__head">
          <div>
            <h1 className="hh-gx-page__title">更多功能</h1>
            <p className="hh-gx-page__sub">全部创作工具一览，点击卡片即可打开</p>
          </div>
          <label className="hh-gx-search">
            <Search size={14} />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索工具" />
          </label>
        </div>

        <div className="hh-gx-chips" role="tablist">
          <button type="button" className={clsx("hh-gx-chip", cat === "all" && "hh-gx-chip--on")} onClick={() => setCat("all")}>
            全部
          </button>
          {MAC_SPACES.filter((sp) => sp.id !== "home").map((sp) => (
            <button
              key={sp.id}
              type="button"
              className={clsx("hh-gx-chip", cat === sp.id && "hh-gx-chip--on")}
              onClick={() => setCat(sp.id)}
            >
              {sp.name}
            </button>
          ))}
        </div>

        {groups.length === 0 && (
          <div className="hh-gx-empty">
            <PawPrint size={18} />
            <span>没有找到相关工具</span>
          </div>
        )}

        {groups.map(({ space, list }) => (
          <section key={space.id} className="hh-gx-group">
            <h2 className="hh-gx-group__title">{space.name}</h2>
            <div className="hh-gx-grid">
              {list.map((t) => {
                const Icon = t.Icon;
                return (
                  <button
                    key={t.id}
                    type="button"
                    className="hh-gx-card"
                    style={
                      {
                        ["--c1" as any]: t.comingSoon ? "#94a3b8" : space.color,
                        ["--c2" as any]: t.comingSoon ? "#cbd5e1" : space.color2,
                        ...(t.comingSoon ? { opacity: 0.56, filter: "grayscale(0.88)" } : {}),
                      } as CSSProperties
                    }
                    onClick={() => navigate(t.id)}
                    title={t.comingSoon ? `${t.name}（敬请期待）` : t.description || t.name}
                  >
                    {(t.comingSoon || t.featured || runningSet.has(t.id)) && (
                      <span
                        className={clsx("hh-gx-card__tag", !t.comingSoon && runningSet.has(t.id) && "hh-gx-card__tag--live")}
                      >
                        {t.comingSoon ? "敬请期待" : runningSet.has(t.id) ? "运行中" : "热门"}
                      </span>
                    )}
                    <span className="hh-glass-icon">
                      <Icon />
                    </span>
                    <span className="hh-gx-card__text">
                      <strong>{t.name}</strong>
                      <span>{t.description || space.desc}</span>
                    </span>
                  </button>
                );
              })}
            </div>
          </section>
        ))}
      </div>
    </div>
  );
}
