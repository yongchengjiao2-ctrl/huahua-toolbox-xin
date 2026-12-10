import { ArrowRight, Brush, Construction, Download, Eraser, Film, Lock, Mic, Puzzle } from "lucide-react";
import { navigate } from "@/core/router";
import type { ResolvedTool } from "@/registry/tools";
import { Badge, Button, EmptyState, Page, PageHeader, Panel } from "@/ui";

/** 占位视图：当模块标记为 comingSoon（花花画布 / 花花剪辑）时展示灰态「敬请期待」基础占位 */
export function PendingModule({ tool }: { tool: ResolvedTool }) {
  const Icon = tool.Icon;
  const isCanvas = tool.id === "yingce-collab-canvas";

  if (tool.comingSoon) {
    return (
      <Page>
        <div
          style={{
            maxWidth: 960,
            margin: "28px auto",
            display: "flex",
            flexDirection: "column",
            gap: 18,
          }}
        >
          <Panel
            style={{
              padding: "28px 30px",
              background: "var(--bg-elevated, rgba(148, 163, 184, 0.08))",
              border: "1px dashed rgba(148, 163, 184, 0.35)",
              borderRadius: 18,
            }}
          >
            <div style={{ display: "flex", alignItems: "center", gap: 14, flexWrap: "wrap" }}>
              <div
                style={{
                  width: 52,
                  height: 52,
                  borderRadius: 14,
                  display: "grid",
                  placeItems: "center",
                  background: "rgba(148, 163, 184, 0.16)",
                  color: "var(--text-muted, #64748b)",
                  filter: "grayscale(1)",
                }}
              >
                <Icon size={26} />
              </div>
              <div style={{ flex: 1, minWidth: 220 }}>
                <div style={{ display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
                  <h2 style={{ margin: 0, fontSize: 22, fontWeight: 700, color: "var(--text-muted, #64748b)" }}>
                    {tool.name}
                  </h2>
                  <Badge tone="neutral">
                    <Lock size={12} style={{ marginRight: 4 }} />
                    开发中 · 敬请期待
                  </Badge>
                </div>
                <p style={{ margin: "6px 0 0", fontSize: 13.5, color: "var(--text-muted, #64748b)", lineHeight: 1.6 }}>
                  {isCanvas
                    ? "花花画布（无限节点 AI 分镜与协同工作流）当前正在专项开发中，敬请期待。无需额外安装其他桌面端，开发完成后直接在「花花工具箱」内点击即可弹出独立大窗工作台。"
                    : "花花剪辑主引擎（多轨道 NLE 与 AI 剪辑工作台）当前正在专项开发中，敬请期待（开发完成后直接在「花花工具箱」内点击即可打开独立窗口，无需多个桌面端）；本分类下其余剪辑工具现已全部上线并首月免费开放！"}
                </p>
              </div>
            </div>

            {/* 灰态基础骨架预览 */}
            <div
              aria-hidden="true"
              style={{
                marginTop: 22,
                padding: 18,
                borderRadius: 14,
                background: "rgba(148, 163, 184, 0.07)",
                border: "1px solid rgba(148, 163, 184, 0.2)",
                opacity: 0.58,
                filter: "grayscale(1)",
                pointerEvents: "none",
                userSelect: "none",
              }}
            >
              <div style={{ display: "grid", gridTemplateColumns: "200px 1fr 220px", gap: 12, minHeight: 180 }}>
                <div
                  style={{
                    borderRadius: 10,
                    background: "rgba(148, 163, 184, 0.12)",
                    padding: 12,
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  <div style={{ fontSize: 12, fontWeight: 600, color: "#64748b" }}>
                    {isCanvas ? "节点组件库（打磨中）" : "素材与技能轨道（打磨中）"}
                  </div>
                  <div style={{ height: 24, borderRadius: 6, background: "rgba(148, 163, 184, 0.18)" }} />
                  <div style={{ height: 24, borderRadius: 6, background: "rgba(148, 163, 184, 0.14)" }} />
                  <div style={{ height: 24, borderRadius: 6, background: "rgba(148, 163, 184, 0.14)" }} />
                </div>
                <div
                  style={{
                    borderRadius: 10,
                    background: "rgba(148, 163, 184, 0.1)",
                    border: "1px dashed rgba(148, 163, 184, 0.3)",
                    display: "grid",
                    placeItems: "center",
                    color: "#64748b",
                    fontSize: 14,
                    fontWeight: 600,
                  }}
                >
                  {tool.name} · 敬请期待
                </div>
                <div
                  style={{
                    borderRadius: 10,
                    background: "rgba(148, 163, 184, 0.12)",
                    padding: 12,
                    display: "flex",
                    flexDirection: "column",
                    gap: 8,
                  }}
                >
                  <div style={{ fontSize: 12, fontWeight: 600, color: "#64748b" }}>参数检查器（暂未开放）</div>
                  <div style={{ height: 34, borderRadius: 6, background: "rgba(148, 163, 184, 0.16)" }} />
                  <div style={{ height: 34, borderRadius: 6, background: "rgba(148, 163, 184, 0.14)" }} />
                </div>
              </div>
            </div>

            <div style={{ marginTop: 20 }}>
              <div style={{ fontSize: 12.5, fontWeight: 600, marginBottom: 10, color: "var(--text-secondary)" }}>
                ✨ 立即前往已上线工具（首月全功能免费畅享）：
              </div>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
                <Button size="sm" variant="primary" icon={<Brush />} onClick={() => navigate("cover-generator")}>
                  封面批量生成
                </Button>
                <Button size="sm" icon={<Film />} onClick={() => navigate("drama-roughcut")}>
                  剧集粗剪（FFmpeg+语音）
                </Button>
                <Button size="sm" icon={<Mic />} onClick={() => navigate("tts-studio")}>
                  TTS 配音 1/2
                </Button>
                <Button size="sm" icon={<Eraser />} onClick={() => navigate("subtitle-removal")}>
                  视频去字幕
                </Button>
                <Button size="sm" icon={<Download />} onClick={() => navigate("tiktok-drama-downloader")}>
                  前期选片下载
                </Button>
                <Button size="sm" icon={<Puzzle />} onClick={() => navigate("skill-hub")}>
                  AIYOU.LOVE 资产与测评 <ArrowRight size={13} />
                </Button>
              </div>
            </div>
          </Panel>
        </div>
      </Page>
    );
  }

  return (
    <Page>
      <PageHeader icon={<Icon />} title={tool.name} description={tool.description} />
      <EmptyState cat title="这个工具正在换新装" description="新版界面即将上线。" icon={<Construction />} />
    </Page>
  );
}
