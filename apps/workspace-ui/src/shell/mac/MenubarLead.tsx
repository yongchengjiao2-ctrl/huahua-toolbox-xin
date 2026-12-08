import type { CSSProperties } from "react";
import { Search } from "lucide-react";
import { clsx } from "@/core/format";
import { useUi } from "@/core/ui-store";
import { HuahuaLogo, Menu } from "@/ui";
import { showDesk, showSettings } from "../deskStore";
import { goSpace, MAC_SPACES, useCurrentSpaceId, useMac } from "./macStore";

/** 菜单栏左侧：花花应用菜单 + 全局搜索；正中：空间页码点（点击或横扫切换） */
export function MacMenubarLead() {
  const current = useCurrentSpaceId();
  return (
    <>
      <Menu
        width={220}
        items={[
          { label: "回到首页桌面", onSelect: () => showDesk("home") },
          { label: "调度中心（Ctrl + ↑ 或 F3）", onSelect: () => useMac.getState().openMission(true) },
          { label: "启动台（F4）", onSelect: () => useMac.getState().openLaunchpad(true) },
          { separator: true },
          { label: "系统设置…", onSelect: () => showSettings("general") },
          { label: "切换回经典侧栏界面", onSelect: () => useMac.getState().setShellStyle("classic") },
        ]}
        trigger={
          <button type="button" className="hh-menubar__brand" aria-label="花花工具箱菜单">
            <HuahuaLogo size={20} />
            <strong>花花工具箱</strong>
          </button>
        }
      />
      <button
        type="button"
        className="hh-menubar__icon-btn"
        title="搜索全部工具 (Ctrl+K)"
        aria-label="搜索全部工具"
        onClick={() => useUi.getState().setPaletteOpen(true)}
      >
        <Search size={14} />
      </button>
      <div className="hh-menubar__pager" role="tablist" aria-label="工作空间">
        {MAC_SPACES.map((sp, i) => (
          <button
            key={sp.id}
            type="button"
            role="tab"
            aria-selected={current === sp.id}
            title={`${i + 1}. ${sp.name}`}
            className={clsx("hh-menubar__pager-dot", current === sp.id && "hh-menubar__pager-dot--on")}
            style={{ ["--c1" as any]: sp.color } as CSSProperties}
            onClick={() => goSpace(sp.id)}
          />
        ))}
      </div>
    </>
  );
}
