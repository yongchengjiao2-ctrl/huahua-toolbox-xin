import { Component, Suspense, useEffect, type ReactNode } from "react";
import { AlertTriangle, RotateCcw } from "lucide-react";
import { usePrefs } from "@/core/prefs";
import { getToolComponent, type ResolvedTool } from "@/registry/tools";
import { Alert, Button, Skeleton } from "@/ui";

class ToolErrorBoundary extends Component<{ toolId: string; children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidUpdate(prev: { toolId: string }) {
    if (prev.toolId !== this.props.toolId && this.state.error) this.setState({ error: null });
  }
  componentDidCatch(error: Error) {
    console.error("[huahua] tool crashed", error);
  }
  render() {
    if (this.state.error) {
      return (
        <div className="hh-tool-error">
          <Alert
            tone="danger"
            icon={<AlertTriangle />}
            title="这个工具遇到了问题"
            actions={
              <Button size="sm" icon={<RotateCcw />} onClick={() => this.setState({ error: null })}>
                重新加载
              </Button>
            }
          >
            <div className="hh-selectable" style={{ fontFamily: "var(--font-mono)", fontSize: 12, marginTop: 4 }}>
              {this.state.error.message}
            </div>
          </Alert>
        </div>
      );
    }
    return this.props.children;
  }
}

function ToolLoading() {
  return (
    <div className="hh-tool-loading" aria-busy="true">
      <div className="hh-row hh-gap-3">
        <Skeleton width={40} height={40} radius={10} />
        <div className="hh-col" style={{ flex: 1 }}>
          <Skeleton width={220} height={20} />
          <Skeleton width={360} height={13} />
        </div>
      </div>
      <div className="hh-grid-3">
        <Skeleton height={96} radius={10} />
        <Skeleton height={96} radius={10} />
        <Skeleton height={96} radius={10} />
      </div>
      <Skeleton height={280} radius={10} />
    </div>
  );
}

/** 渲染当前工具页：懒加载 + 骨架屏 + 错误边界 + 最近使用记录 */
export function ToolHost({ tool }: { tool: ResolvedTool | undefined }) {
  const pushRecent = usePrefs((s) => s.pushRecent);
  useEffect(() => {
    if (!tool) return;
    pushRecent(tool.id);
    document.title = tool.id === "home" ? "花花工具箱" : `${tool.name} · 花花工具箱`;
  }, [tool?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!tool) return <ToolLoading />;
  const Comp = getToolComponent(tool);
  return (
    <ToolErrorBoundary toolId={tool.id}>
      <Suspense fallback={<ToolLoading />}>
        <Comp key={tool.id} tool={tool} />
      </Suspense>
    </ToolErrorBoundary>
  );
}
