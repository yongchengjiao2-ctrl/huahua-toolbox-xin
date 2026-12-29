import { Maximize2, Minimize2 } from "lucide-react";
import { useRef, useState } from "react";
import { IconButton, Tabs } from "@hh/ui";
import { useCut, type DockTab } from "@/lib/store";
import { AGENT_DEFAULT, AGENT_MIN } from "@/lib/workspace";
import { PaneGrip } from "./Panes";
import { AGENT_TAB_LABELS, AgentPanel } from "./AgentPanel";


/** 本机状态：只在有事情在做时出现（对话处理中 / N 项执行中） */
function LocalStatus() {
  const pid = useCut((s) => s.project?.id);
  const chatting = useCut((s) => s.chat?.projectId === pid && !!s.chat?.busy);
  const running = useCut((s) => Object.values(s.tasks).filter((t) => t.projectId === pid && (t.status === "queued" || t.status === "running")).length);
  const agent = useCut((s) => s.agentRuns.find((r) => r.projectId === pid && r.status === "planning"));
  if (!chatting && !running && !agent) return null;
  return <span className="ag-status" role="status"><i aria-hidden />{chatting || agent ? "对话处理中" : `本机 ${running} 项进行中`}</span>;
}

/**
 * 计划版块：对话 / 粗剪向导 / 任务。右上角展开到半屏，顶栏按钮收起。over：窗口较窄时浮在最右侧，拖左边缘调宽。
 * 收起时只隐藏不卸载，输入框里没发出的内容不会丢。
 */
export function AgentDrawer({ open, over, width, full, onWidth, onFull }: { open: boolean; over: boolean; width: number; full: boolean; onWidth: (w: number) => void; onFull: (v: boolean) => void }) {
  const tab = useCut((s) => s.agentTab);
  const pending = useCut((s) => s.plans.filter((p) => p.projectId === s.project?.id && p.status === "pending" && p.source !== "对话改片").length);
  const { setAgentTab } = useCut.getState();
  const [drag, setDrag] = useState(false);
  const cb = useRef(onWidth);
  cb.current = onWidth;
  return (
    <aside className="ag" hidden={!open} aria-label="Agent">
      <PaneGrip id="agent" />
      {over && <div
        className={drag ? "ag-grip drag" : "ag-grip"}
        role="separator" aria-orientation="vertical" aria-label="拖动调整 Agent 宽度" aria-valuemin={AGENT_MIN} aria-valuenow={width} tabIndex={0}
        title="拖动调宽 · 双击恢复默认"
        onDoubleClick={() => onWidth(AGENT_DEFAULT)}
        onKeyDown={(e) => {
          const d = e.key === "ArrowLeft" ? 16 : e.key === "ArrowRight" ? -16 : 0;
          if (!d) return;
          e.preventDefault();
          e.stopPropagation();
          onWidth(width + d);
        }}
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          setDrag(true);
          const x0 = e.clientX, w0 = width;
          const move = (ev: PointerEvent) => cb.current(w0 + x0 - ev.clientX);
          const up = () => {
            setDrag(false);
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", up);
          };
          window.addEventListener("pointermove", move);
          window.addEventListener("pointerup", up);
        }}
      />}
      <Tabs<DockTab>
        className="dock-tabs ag-tabs"
        aria-label="Agent 标签"
        value={tab}
        onChange={setAgentTab}
        items={[
          { value: "chat", label: AGENT_TAB_LABELS.chat },
          { value: "mcp", label: AGENT_TAB_LABELS.mcp, count: pending || undefined },
          { value: "rough", label: AGENT_TAB_LABELS.rough },
          { value: "tasks", label: AGENT_TAB_LABELS.tasks },
        ]}
        extra={
          <>
            <LocalStatus />
            <IconButton className="ic" label={full ? "恢复宽度" : "展开"} icon={full ? <Minimize2 /> : <Maximize2 />} onClick={() => onFull(!full)} />
          </>
        }
      />
      <div className="ag-body" role="tabpanel"><AgentPanel /></div>
    </aside>
  );
}
