import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { BookOpen, Copy, ExternalLink, Film, RefreshCw, X } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { isInDesktopShell, postDesktopShellMessage } from "@/core/desktop";
import { copyText } from "@/core/format";
import { useIsActiveWindow } from "@/core/window";
import {
  Badge,
  Button,
  EmptyState,
  IconButton,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Tag,
  Toolbar,
  toast,
} from "@/ui";
import { Remote831Bar } from "./Remote831Bar";
import { Assistant831Nav } from "./Assistant831Nav";
import {
  useScriptStore,
  type RemoteChapter,
  type RemoteChapterView,
} from "./scriptStore";
import s from "./script.module.css";

const ROLE_VARS = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
  "var(--chart-6)",
];

function renderHighlighted(text: string, query: string): ReactNode {
  const q = query.trim();
  if (!q) return text;
  const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const re = new RegExp(`(${escaped})`, "gi");
  const parts = text.split(re);
  if (parts.length <= 1) return text;
  const lowerQ = q.toLowerCase();
  return parts.map((part, idx) =>
    part.toLowerCase() === lowerQ ? (
      <mark key={idx} className={s.mark}>
        {part}
      </mark>
    ) : (
      part
    )
  );
}

export default function ScriptViewer({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const isActive = useIsActiveWindow();

  const session = useScriptStore((st) => st.remoteSession);
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const viewerFontSize = useScriptStore((st) => st.viewerFontSize);
  const setViewerFontSize = useScriptStore((st) => st.setViewerFontSize);

  const [remoteChapters, setRemoteChapters] = useState<RemoteChapter[]>([]);
  const [chaptersLoading, setChaptersLoading] = useState(false);
  const [activeChapterId, setActiveChapterId] = useState("");
  const [chapterView, setChapterView] = useState<RemoteChapterView | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");

  const loadRemoteChapters = useCallback(async (cid: string) => {
    if (!cid) {
      setRemoteChapters([]);
      setActiveChapterId("");
      setChapterView(null);
      return;
    }
    setChaptersLoading(true);
    try {
      const res = await api.get<{ chapters: RemoteChapter[] }>(
        `/api/v1/831/remote/chapters${qs({ creationId: cid })}`
      );
      const list = res.chapters || [];
      setRemoteChapters(list);
      setActiveChapterId((prev) => (prev && list.some((c) => c.id === prev) ? prev : list[0]?.id || ""));
    } catch (e) {
      toast.error(errMsg(e));
      setRemoteChapters([]);
    } finally {
      setChaptersLoading(false);
    }
  }, []);

  const loadChapterDetail = useCallback(async (chapId: string) => {
    if (!chapId) {
      setChapterView(null);
      return;
    }
    setDetailLoading(true);
    try {
      const res = await api.get<{ view: RemoteChapterView }>(
        `/api/v1/831/remote/chapter-detail${qs({ chapterId: chapId })}`
      );
      setChapterView(res.view || null);
    } catch (e) {
      toast.error(errMsg(e));
      setChapterView(null);
    } finally {
      setDetailLoading(false);
    }
  }, []);

  useEffect(() => {
    if (creationId && session?.connected) {
      void loadRemoteChapters(creationId);
    }
  }, [creationId, session?.connected, loadRemoteChapters]);

  useEffect(() => {
    if (activeChapterId && session?.connected) {
      void loadChapterDetail(activeChapterId);
    }
  }, [activeChapterId, session?.connected, loadChapterDetail]);

  // 键盘上下键快速切换 831 在线章节
  useEffect(() => {
    if (!isActive || remoteChapters.length <= 1) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      const idx = remoteChapters.findIndex((c) => c.id === activeChapterId);
      if (idx < 0) return;
      const next = e.key === "ArrowDown" ? Math.min(remoteChapters.length - 1, idx + 1) : Math.max(0, idx - 1);
      if (next !== idx) {
        e.preventDefault();
        setActiveChapterId(remoteChapters[next].id);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [isActive, remoteChapters, activeChapterId]);

  const roleColorMap = useMemo(() => {
    const map = new Map<string, string>();
    const roles: string[] = [];
    for (const ln of chapterView?.lines || []) {
      if (ln.character && !roles.includes(ln.character)) {
        roles.push(ln.character);
      }
    }
    roles.forEach((role, idx) => map.set(role, ROLE_VARS[idx % ROLE_VARS.length]));
    return map;
  }, [chapterView]);

  const activeChapMeta = useMemo(
    () => remoteChapters.find((c) => c.id === activeChapterId) || null,
    [remoteChapters, activeChapterId]
  );

  const handleOpenFloatingScriptViewer = () => {
    const epMatch = String(activeChapMeta?.name || "").match(/\d+/);
    const episodeNumber = epMatch ? Math.max(1, Number(epMatch[0])) : 1;
    const chapterTitle = chapterView?.chapter?.name || activeChapMeta?.name || "";
    const chapterContent = chapterView?.chapter?.content || "";

    if (inShell) {
      const sent = postDesktopShellMessage({
        type: "open_script_viewer",
        action: "open_script_viewer",
        feishuUrl: "",
        episodeNumber,
        chapterTitle,
        chapterContent,
      });
      if (sent) {
        toast.success("已弹出原版悬浮提词窗（支持飞书内嵌、定位本集、移出半透明、置顶锁定与 F4 无边框）");
        return;
      }
    }
    toast.info("独立无边框悬浮提词窗（飞书 + 移出半透明 + 置顶 + F4）需在花花 Windows 桌面端打开");
  };

  const handleCopyPrompt = async (txt: string) => {
    const ok = await copyText(txt);
    if (ok) toast.success("分镜提示词已复制");
    else toast.error("复制失败");
  };

  const filteredLines = useMemo(() => {
    const lines = chapterView?.lines || [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return lines;
    return lines.filter((ln) => `${ln.character || ""} ${ln.text}`.toLowerCase().includes(q));
  }, [chapterView, searchQuery]);

  return (
    <Page className={s.cq}>
      <Assistant831Nav active="download" />
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="在线章节浏览与分镜提示词阅读"
        actions={
          <div className={s.actionGroup}>
            <Button variant="primary" icon={<ExternalLink size={14} />} onClick={handleOpenFloatingScriptViewer}>
              悬浮提词窗
            </Button>
            <Button icon={<RefreshCw />} loading={chaptersLoading} onClick={() => creationId && loadRemoteChapters(creationId)}>
              刷新章节
            </Button>
          </div>
        }
      />

      <Remote831Bar onWorkChange={(cid) => void loadRemoteChapters(cid)} />

      <div className="hh-col hh-gap-3">
        <Toolbar>
          <div className="hh-row" style={{ flex: "1 1 240px", maxWidth: 360 }}>
            <SearchInput
              size="sm"
              value={searchQuery}
              onChange={setSearchQuery}
              placeholder="筛选本章角色或台词关键词…"
              className="hh-grow"
            />
            {searchQuery && (
              <Button size="sm" variant="ghost" icon={<X size={13} />} onClick={() => setSearchQuery("")}>
                清除
              </Button>
            )}
          </div>
          <Toolbar.Spacer />
          <span className="hh-small hh-subtle">字号</span>
          <Segmented<"14" | "16" | "18">
            value={String(viewerFontSize) as "14" | "16" | "18"}
            onChange={(v) => setViewerFontSize(Number(v) as 14 | 16 | 18)}
            items={[
              { value: "14", label: "14px" },
              { value: "16", label: "16px" },
              { value: "18", label: "18px" },
            ]}
          />
        </Toolbar>

        {chaptersLoading && remoteChapters.length === 0 ? (
          <Panel>
            <LoadingBlock rows={5} label="正在从 w2.831xz.com 拉取真实在线章节…" />
          </Panel>
        ) : remoteChapters.length === 0 ? (
          <Panel>
            <EmptyState
              cat
              title="尚未连接 831 在线剧本"
              description="在顶部登录 w2.831xz.com 并选择作品后，即可实时浏览真实章节、角色着色台词与关联分镜；也可点击右上角弹出飞书悬浮提词窗"
            />
          </Panel>
        ) : (
          <div className={s.splitViewer}>
            <Panel
              title="831 在线章节目录"
              icon={<BookOpen />}
              subtitle={`${remoteChapters.length} 章`}
              flush
              className={s.stickyCol}
            >
              <div className={s.chapterTree}>
                {remoteChapters.map((c) => {
                  const active = c.id === activeChapterId;
                  return (
                    <button
                      key={c.id}
                      type="button"
                      className={`${s.chapterItem} ${active ? s.chapterItemActive : ""}`}
                      onClick={() => setActiveChapterId(c.id)}
                    >
                      <span className={s.chapterItemName}>{c.name}</span>
                      <span className={s.chapterItemMeta}>
                        {c.wordCount || 0} 字 · #{c.id}
                      </span>
                    </button>
                  );
                })}
              </div>
            </Panel>

            <Panel
              title={chapterView?.chapter?.name || activeChapMeta?.name || "章节正文"}
              subtitle={
                chapterView
                  ? `${chapterView.lines.length} 行正文 · ${chapterView.shots.length} 个 831 关联分镜`
                  : undefined
              }
              actions={
                roleColorMap.size > 0 ? (
                  <div className={s.chips}>
                    {Array.from(roleColorMap.entries())
                      .slice(0, 6)
                      .map(([role, color]) => (
                        <Tag key={role}>
                          <span style={{ width: 7, height: 7, borderRadius: "50%", background: color, display: "inline-block" }} />
                          {role}
                        </Tag>
                      ))}
                  </div>
                ) : undefined
              }
            >
              {detailLoading ? (
                <LoadingBlock rows={6} label="正在拉取本章正文与关联分镜…" />
              ) : !chapterView ? (
                <EmptyState compact title="请选择左侧章节" description="点击左侧章节目录加载真实在线正文" />
              ) : (
                <div className="hh-col hh-gap-4">
                  <div className={s.readerBody} style={{ fontSize: viewerFontSize }}>
                    {filteredLines.length === 0 ? (
                      <div className="hh-muted">没有匹配的台词或正文内容</div>
                    ) : (
                      filteredLines.map((ln, idx) => {
                        if (ln.kind === "dialogue") {
                          const color = roleColorMap.get(ln.character || "") || "var(--accent)";
                          return (
                            <div key={`${ln.lineNo}-${idx}`} className={s.dialogueCard} style={{ borderLeftColor: color }}>
                              <span className={s.dialogueRole} style={{ color }}>
                                {ln.character}：
                              </span>
                              <span>「{renderHighlighted(ln.text, searchQuery)}」</span>
                            </div>
                          );
                        }
                        if (ln.kind === "heading") {
                          return (
                            <div key={`${ln.lineNo}-${idx}`} className={s.headingLine}>
                              {renderHighlighted(ln.text, searchQuery)}
                            </div>
                          );
                        }
                        return (
                          <p key={`${ln.lineNo}-${idx}`} className={s.actionLine}>
                            {renderHighlighted(ln.text, searchQuery)}
                          </p>
                        );
                      })
                    )}
                  </div>

                  {chapterView.shots.length > 0 && (
                    <div style={{ paddingTop: 12, borderTop: "1px solid var(--border)" }}>
                      <div className="hh-between" style={{ marginBottom: 8 }}>
                        <span className="hh-strong hh-row">
                          <Film size={15} />
                          831 实时分镜提示词（{chapterView.shots.length} 镜）
                        </span>
                      </div>
                      <div className={s.shotList}>
                        {chapterView.shots.map((sh, idx) => (
                          <div key={sh.id || idx} className={s.shotItem}>
                            <div className={s.shotHead}>
                              <span className="hh-strong">
                                {sh.title || `镜头 ${idx + 1}`}{" "}
                                <Badge tone="neutral">{sh.refImageCount} 张参考图</Badge>
                              </span>
                              <IconButton label="复制分镜提示词" size="sm" onClick={() => handleCopyPrompt(sh.content || sh.videoPrompt || "")}>
                                <Copy />
                              </IconButton>
                            </div>
                            <div className="hh-muted">{renderHighlighted(sh.content || sh.videoPrompt || "", searchQuery)}</div>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </Panel>
          </div>
        )}
      </div>
    </Page>
  );
}
