import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { BookOpen, Copy, Film, RefreshCw, Search, X } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, qs } from "@/core/api";
import { copyText } from "@/core/format";
import { useIsActiveWindow } from "@/core/window";
import {
  Badge,
  Button,
  EmptyState,
  ErrorState,
  IconButton,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Tag,
  Toolbar,
  toast,
} from "@/ui";
import { useScriptStore, type ScriptProject, type ScriptSearchHit } from "./scriptStore";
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
  const isActive = useIsActiveWindow();

  const meta = useScriptStore((st) => st.meta);
  const metaLoading = useScriptStore((st) => st.metaLoading);
  const metaError = useScriptStore((st) => st.metaError);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedProjectId = useScriptStore((st) => st.selectedProjectId);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);
  const viewerChapterId = useScriptStore((st) => st.viewerChapterId);
  const setViewerChapterId = useScriptStore((st) => st.setViewerChapterId);
  const viewerFontSize = useScriptStore((st) => st.viewerFontSize);
  const setViewerFontSize = useScriptStore((st) => st.setViewerFontSize);
  const searchQuery = useScriptStore((st) => st.viewerSearchQuery);
  const searchHits = useScriptStore((st) => st.viewerSearchHits);
  const setViewerSearch = useScriptStore((st) => st.setViewerSearch);

  const [project, setProject] = useState<ScriptProject | null>(null);
  const [projLoading, setProjLoading] = useState(false);
  const [projError, setProjError] = useState<unknown>(null);
  const [searching, setSearching] = useState(false);

  useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  const effectiveProjectId = selectedProjectId || meta?.projects?.[0]?.id || "";

  const loadProject = useCallback(async (pid: string) => {
    if (!pid) {
      setProject(null);
      return;
    }
    setProjLoading(true);
    setProjError(null);
    try {
      const res = await api.get<{ project: ScriptProject }>(`/api/v1/831/projects${qs({ id: pid })}`);
      const p = res.project || null;
      setProject(p);
      const chaps = p?.chapters || [];
      const curCid = useScriptStore.getState().viewerChapterId;
      if (!curCid || !chaps.some((c) => c.id === curCid)) {
        setViewerChapterId(chaps[0]?.id || "");
      }
    } catch (e) {
      setProjError(e);
    } finally {
      setProjLoading(false);
    }
  }, [setViewerChapterId]);

  useEffect(() => {
    loadProject(effectiveProjectId);
  }, [effectiveProjectId, loadProject]);

  const chapters = project?.chapters || [];
  const activeChap = useMemo(
    () => chapters.find((c) => c.id === viewerChapterId) || chapters[0] || null,
    [chapters, viewerChapterId]
  );

  // 仅在当前工具窗口激活时支持方向键切章
  useEffect(() => {
    if (!isActive || chapters.length <= 1) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      const idx = chapters.findIndex((c) => c.id === activeChap?.id);
      if (idx < 0) return;
      const next = e.key === "ArrowDown" ? Math.min(chapters.length - 1, idx + 1) : Math.max(0, idx - 1);
      if (next !== idx) {
        e.preventDefault();
        setViewerChapterId(chapters[next].id);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [isActive, chapters, activeChap, setViewerChapterId]);

  const roleColorMap = useMemo(() => {
    const map = new Map<string, string>();
    (project?.characters || []).forEach((role, idx) => {
      map.set(role, ROLE_VARS[idx % ROLE_VARS.length]);
    });
    return map;
  }, [project]);

  const runSearch = async () => {
    const q = searchQuery.trim();
    if (!q || !effectiveProjectId) {
      setViewerSearch(q, []);
      return;
    }
    setSearching(true);
    try {
      const res = await api.get<{ hits: ScriptSearchHit[] }>(
        `/api/v1/831/scripts/search${qs({ projectId: effectiveProjectId, q })}`
      );
      const hits = res.hits || [];
      setViewerSearch(q, hits);
      if (hits[0]) {
        setViewerChapterId(hits[0].chapterId);
      } else {
        toast.info(`未在当前剧本中找到「${q}」`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSearching(false);
    }
  };

  const handleCopyPrompt = async (txt: string) => {
    const ok = await copyText(txt);
    if (ok) toast.success("分镜提示词已复制");
    else toast.error("复制失败");
  };

  const projects = meta?.projects || [];

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按章节目录树浏览角色着色台词与关联分镜，支持跨章全文检索与字号调节"
        actions={
          <Button
            icon={<RefreshCw />}
            onClick={() => {
              loadMeta({ force: true });
              if (effectiveProjectId) loadProject(effectiveProjectId);
            }}
          >
            刷新
          </Button>
        }
      />

      {metaLoading && !meta ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : metaError && !meta ? (
        <ErrorState error={metaError} onRetry={() => loadMeta({ force: true })} />
      ) : projects.length === 0 ? (
        <Panel>
          <EmptyState
            cat
            title="还没有可浏览的剧本"
            description="先在「添加剧本」导入文稿，即可在这里按章节和角色着色阅读"
          />
        </Panel>
      ) : (
        <div className="hh-col hh-gap-3">
          <Toolbar>
            <Select
              size="sm"
              value={effectiveProjectId}
              onChange={(e) => {
                setSelectedProjectId(e.target.value);
                setViewerChapterId("");
                setViewerSearch("", []);
              }}
              options={projects.map((p) => ({
                value: p.id,
                label: `${p.title} (${(p.chapters || []).length}章)`,
              }))}
              style={{ minWidth: 200, maxWidth: 280 }}
            />
            <div
              className="hh-row"
              style={{ flex: "1 1 220px", maxWidth: 340 }}
              onKeyDown={(e) => {
                if (e.key === "Enter") runSearch();
              }}
            >
              <SearchInput
                size="sm"
                value={searchQuery}
                onChange={(v) => {
                  setViewerSearch(v, v.trim() ? searchHits : []);
                }}
                placeholder="跨章搜索角色或台词，回车检索…"
                className="hh-grow"
              />
              <Button size="sm" variant="primary" icon={<Search />} loading={searching} onClick={runSearch}>
                检索
              </Button>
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

          {searchHits.length > 0 && (
            <Panel
              title={`跨章命中 ${searchHits.length} 处`}
              subtitle="点击直接定位所在章节"
              actions={
                <Button size="sm" variant="ghost" icon={<X />} onClick={() => setViewerSearch("", [])}>
                  清除高亮
                </Button>
              }
            >
              <div className={s.hitList}>
                {searchHits.map((h, idx) => (
                  <button
                    key={`${h.chapterId}-${h.lineNo}-${idx}`}
                    type="button"
                    className={s.hitBtn}
                    onClick={() => setViewerChapterId(h.chapterId)}
                  >
                    <Badge tone="accent">
                      {h.chapterName} #L{h.lineNo}
                    </Badge>
                    <span className={s.hitSnippet}>{h.snippet}</span>
                  </button>
                ))}
              </div>
            </Panel>
          )}

          {projLoading && !project ? (
            <Panel>
              <LoadingBlock rows={6} />
            </Panel>
          ) : projError ? (
            <ErrorState error={projError} onRetry={() => loadProject(effectiveProjectId)} />
          ) : (
            <div className={s.splitViewer}>
              <Panel
                title="章节目录"
                icon={<BookOpen />}
                subtitle={`${chapters.length} 章`}
                flush
                className={s.stickyCol}
              >
                <div className={s.chapterTree}>
                  {chapters.map((c) => {
                    const active = c.id === activeChap?.id;
                    return (
                      <button
                        key={c.id}
                        type="button"
                        className={`${s.chapterItem} ${active ? s.chapterItemActive : ""}`}
                        onClick={() => setViewerChapterId(c.id)}
                      >
                        <span className={s.chapterItemName}>{c.name}</span>
                        <span className={s.chapterItemMeta}>
                          {(c.lines || []).length} 行台词 · {(c.shots || []).length} 镜
                        </span>
                      </button>
                    );
                  })}
                </div>
              </Panel>

              <Panel
                title={activeChap ? activeChap.name : "剧本正文"}
                subtitle={
                  activeChap
                    ? `${(activeChap.lines || []).length} 行 · ${(activeChap.shots || []).length} 个关联分镜`
                    : undefined
                }
                actions={
                  (project?.characters || []).length > 0 ? (
                    <div className={s.chips}>
                      {project!.characters.slice(0, 6).map((role) => (
                        <Tag key={role}>
                          <span
                            style={{
                              width: 7,
                              height: 7,
                              borderRadius: "50%",
                              background: roleColorMap.get(role) || "var(--accent)",
                              display: "inline-block",
                            }}
                          />
                          {role}
                        </Tag>
                      ))}
                    </div>
                  ) : undefined
                }
              >
                {!activeChap ? (
                  <EmptyState compact title="暂无章节内容" description="请在左侧选择章节" />
                ) : (
                  <div className="hh-col hh-gap-4">
                    <div className={s.readerBody} style={{ fontSize: viewerFontSize }}>
                      {(activeChap.lines || []).length === 0 ? (
                        <div className="hh-muted">本章节暂无台词行</div>
                      ) : (
                        activeChap.lines.map((ln, idx) => {
                          if (ln.kind === "dialogue") {
                            const color = roleColorMap.get(ln.character || "") || "var(--accent)";
                            return (
                              <div
                                key={`${ln.lineNo}-${idx}`}
                                className={s.dialogueCard}
                                style={{ borderLeftColor: color }}
                              >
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

                    {(activeChap.shots || []).length > 0 && (
                      <div style={{ paddingTop: 12, borderTop: "1px solid var(--border)" }}>
                        <div className="hh-between" style={{ marginBottom: 8 }}>
                          <span className="hh-strong hh-row">
                            <Film size={15} />
                            关联 7.2 分镜提示词（{activeChap.shots.length} 镜）
                          </span>
                        </div>
                        <div className={s.shotList}>
                          {activeChap.shots.map((sh) => (
                            <div key={sh.id} className={s.shotItem}>
                              <div className={s.shotHead}>
                                <span className="hh-strong">{sh.title}</span>
                                <IconButton label="复制分镜提示词" size="sm" onClick={() => handleCopyPrompt(sh.videoPrompt)}>
                                  <Copy />
                                </IconButton>
                              </div>
                              <div className="hh-muted">{renderHighlighted(sh.videoPrompt, searchQuery)}</div>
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
      )}
    </Page>
  );
}
