import { useCallback, useEffect, useState } from "react";
import {
  ExternalLink,
  Layers,
  Plus,
  RotateCcw,
  Star,
  Trash2,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { fmtDateTime } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Input,
  LoadingBlock,
  SearchInput,
  Segmented,
  toast,
} from "@/ui";
import { studioApi } from "./studioApi";
import type { StudioCanvasView } from "./studioTypes";
import w from "./workbench.module.css";

interface FreeCanvasListViewProps {
  onOpenCanvas: (roomId: string) => void;
  onOpenProject: (projectId: string) => void;
}

export function FreeCanvasListView({ onOpenCanvas, onOpenProject }: FreeCanvasListViewProps) {
  const [scope, setScope] = useState<"free" | "all" | "trash">("free");
  const [search, setSearch] = useState("");
  const [canvases, setCanvases] = useState<StudioCanvasView[]>([]);
  const [loading, setLoading] = useState(true);

  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [creating, setCreating] = useState(false);

  const loadList = useCallback(async () => {
    setLoading(true);
    try {
      const res = await studioApi.listCanvases({
        scope: scope === "free" ? "free" : "all",
        trashed: scope === "trash",
      });
      setCanvases(res.canvases || []);
    } catch (e) {
      toast.error("加载画布列表失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [scope]);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  const handleCreateFreeCanvas = async () => {
    setCreating(true);
    try {
      const res = await studioApi.createCanvas({
        name: newName.trim() || "新建自由无限画布",
      });
      setCreateOpen(false);
      setNewName("");
      toast.success(`已创建自由画布《${res.canvas.name}》`);
      onOpenCanvas(res.canvas.roomId);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const filtered = canvases.filter((c) => {
    if (!search.trim()) return true;
    const q = search.trim().toLowerCase();
    return (
      c.name.toLowerCase().includes(q) ||
      (c.projectName || "").toLowerCase().includes(q) ||
      c.roomId.toLowerCase().includes(q)
    );
  });

  return (
    <div className={w.scrollPage}>
      <div className={w.pageInner}>
        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 18 }}>自由画布工作空间</h1>
            <div className="hh-xs hh-muted" style={{ marginTop: 3 }}>
              独立于具体短剧项目之外的无限多模态节点画布；支持随时新建、收藏、移入回收站（即使彻底删除画布，已产出的图片/视频资产仍永久保留在「创作历史」中）
            </div>
          </div>
          <Button variant="primary" icon={<Plus size={14} />} onClick={() => setCreateOpen(true)}>
            新建自由画布
          </Button>
        </div>

        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <Segmented
            value={scope}
            onChange={(v) => setScope(v as any)}
            items={[
              { value: "free", label: "我的自由画布" },
              { value: "all", label: "全部画布（含项目关联画布）" },
              { value: "trash", label: "回收站" },
            ]}
          />
          <SearchInput
            placeholder="搜索画布名称…"
            value={search}
            onChange={setSearch}
          />
        </div>

        {loading ? (
          <LoadingBlock rows={4} label="正在加载画布列表…" />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon={<Layers size={24} />}
            title={scope === "trash" ? "回收站为空" : "暂无自由画布"}
            description={
              scope === "trash"
                ? "移入回收站的画布可在此一键恢复。"
                : "点击右上角「新建自由画布」立即开启自由排镜与多模态节点生成。"
            }
            action={
              scope !== "trash" ? (
                <Button size="sm" variant="primary" icon={<Plus size={13} />} onClick={() => setCreateOpen(true)}>
                  立即新建自由画布
                </Button>
              ) : undefined
            }
          />
        ) : (
          <div className={w.projectsGrid}>
            {filtered.map((cv) => (
              <div
                key={cv.roomId}
                className={w.projectCard}
                onClick={() => {
                  if (!cv.trashed) onOpenCanvas(cv.roomId);
                }}
              >
                <div className="hh-row hh-between hh-gap-2">
                  <strong className="hh-ellipsis" style={{ fontSize: 14.5 }}>
                    {cv.name}
                  </strong>
                  <Badge tone={cv.projectId ? "accent" : "info"}>
                    {cv.projectId ? "项目关联画布" : "自由画布"}
                  </Badge>
                </div>

                {cv.projectName && (
                  <div
                    className="hh-xs"
                    style={{ color: "#fbbf24" }}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (cv.projectId) onOpenProject(cv.projectId);
                    }}
                  >
                    所属短剧：{cv.projectName}
                  </div>
                )}

                <div className={w.statPillsRow}>
                  <span className={w.statPill}>{cv.nodeCount} 个节点</span>
                  <span className={w.statPill}>{cv.edgeCount} 条连线</span>
                  <span className={w.statPill}>ID: {cv.roomId}</span>
                </div>

                <div
                  className="hh-row hh-between hh-gap-2"
                  style={{ marginTop: "auto", paddingTop: 6 }}
                  onClick={(e) => e.stopPropagation()}
                >
                  <span className="hh-xs hh-subtle">{fmtDateTime(cv.updatedAt)}</span>

                  {cv.trashed ? (
                    <div className="hh-row hh-gap-1">
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<RotateCcw size={12} />}
                        onClick={() =>
                          studioApi
                            .updateCanvas(cv.roomId, { trashed: false })
                            .then(() => {
                              toast.success("画布已从回收站恢复");
                              void loadList();
                            })
                        }
                      >
                        恢复
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Trash2 size={12} />}
                        onClick={() =>
                          studioApi
                            .permanentDeleteCanvas(cv.roomId)
                            .then(() => {
                              toast.success("画布已彻底删除（历史生成资产已归档保留在「创作历史」）");
                              void loadList();
                            })
                            .catch((e) => toast.error(errMsg(e)))
                        }
                      >
                        彻底删除
                      </Button>
                    </div>
                  ) : (
                    <div className="hh-row hh-gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Star size={12} fill={cv.starred ? "#f59e0b" : "none"} />}
                        onClick={() =>
                          studioApi
                            .updateCanvas(cv.roomId, { starred: !cv.starred })
                            .then(() => loadList())
                        }
                        title="星标置顶"
                      />
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Trash2 size={12} />}
                        onClick={() =>
                          studioApi
                            .updateCanvas(cv.roomId, { trashed: true })
                            .then(() => {
                              toast.success("已移入画布回收站");
                              void loadList();
                            })
                        }
                        title="移入回收站"
                      />
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<ExternalLink size={12} />}
                        onClick={() => onOpenCanvas(cv.roomId)}
                      >
                        打开
                      </Button>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新建自由无限画布"
        size="sm"
        footer={
          <div className="hh-row hh-end hh-gap-2">
            <Button variant="ghost" onClick={() => setCreateOpen(false)}>
              取消
            </Button>
            <Button variant="primary" loading={creating} onClick={() => void handleCreateFreeCanvas()}>
              创建并打开画布
            </Button>
          </div>
        }
      >
        <Field label="自由画布名称">
          <Input
            autoFocus
            placeholder="例如：仙侠打戏多模型试镜自由画布"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void handleCreateFreeCanvas();
            }}
          />
        </Field>
      </Dialog>
    </div>
  );
}
