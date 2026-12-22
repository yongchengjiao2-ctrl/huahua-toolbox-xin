import { ListChecks, PanelRightClose, PanelRightOpen, SlidersHorizontal, Sparkles } from "lucide-react";
import type { ReactNode } from "react";
import { IconButton, Tabs } from "@hh/ui";
import { useCut, type DockTab } from "@/lib/store";
import { AgentPanel, DOCK_AI_LABELS } from "./AgentPanel";
import { Inspector } from "./Inspector";
import { ShortcutsButton } from "./Shortcuts";

const ICONS: Record<DockTab, ReactNode> = {
  props: <SlidersHorizontal />,
  chat: <Sparkles />,
  rough: <ListChecks />,
};
const NAMES: Record<DockTab, string> = { props: "属性", chat: "AI 助手", rough: "剪辑方案" };

/**
 * 右侧停靠面板：属性（原 Inspector）/ AI 助手（原 AgentPanel 对话）/ 剪辑方案（原 AgentPanel 智能粗剪）。
 * 三个标签共用一列；切走时 AgentPanel 只是隐藏，输入框里没发出的草稿不会丢。
 * 收起后只留一条图标栏，点任一图标即展开到该标签；收起状态写入 localStorage（store.setAgentOpen）。
 */
export function Dock() {
  const open = useCut((s) => s.agentOpen);
  const tab = useCut((s) => s.agentTab);
  const pending = useCut((s) => s.plans.filter((p) => p.projectId === s.project?.id && p.status === "pending").length);
  const { setAgentTab, setAgentOpen } = useCut.getState();

  if (!open) {
    return (
      <aside className="dock dock--collapsed" aria-label="停靠面板（已收起）">
        <IconButton label="展开面板" icon={<PanelRightOpen />} onClick={() => setAgentOpen(true)} />
        <span className="dock-rail-sep" />
        {(Object.keys(NAMES) as DockTab[]).map((t) => (
          <button key={t} type="button" className={`dock-rail-btn ${t === tab ? "is-on" : ""}`} title={NAMES[t]} aria-label={NAMES[t]} onClick={() => setAgentTab(t)}>
            {ICONS[t]}
            <span>{NAMES[t]}</span>
            {t === "chat" && pending > 0 && <i className="dock-rail-badge">{pending}</i>}
          </button>
        ))}
      </aside>
    );
  }

  return (
    <aside className="dock" aria-label="停靠面板">
      <Tabs<DockTab>
        className="dock-tabs"
        aria-label="停靠面板标签"
        value={tab}
        onChange={setAgentTab}
        items={[
          { value: "props", label: "属性", icon: ICONS.props },
          { value: "chat", label: DOCK_AI_LABELS.chat, icon: ICONS.chat, count: pending || undefined },
          { value: "rough", label: DOCK_AI_LABELS.rough, icon: ICONS.rough },
        ]}
        extra={
          <>
            <ShortcutsButton />
            <IconButton size="sm" label="收起面板" icon={<PanelRightClose />} onClick={() => setAgentOpen(false)} />
          </>
        }
      />
      <div className="dock-body" role="tabpanel" aria-label={NAMES[tab]}>
        {tab === "props" && <Inspector />}
        {/* AI 两个标签共用一个 AgentPanel；在「属性」时隐藏而不卸载 */}
        <div className="dock-agent" hidden={tab === "props"}>
          <AgentPanel />
        </div>
      </div>
    </aside>
  );
}
