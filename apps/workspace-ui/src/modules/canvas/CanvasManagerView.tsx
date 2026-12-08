import { useMemo, useState } from "react";
import {
  Copy,
  Download,
  Edit3,
  FolderKanban,
  KeyRound,
  Layers,
  Plus,
  Trash2,
  Upload,
  Users,
  Waypoints,
} from "lucide-react";
import { fmtDateTime } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Input,
  SearchInput,
  Segmented,
  confirm,
  useFilePicker,
} from "@/ui";
import {
  kindMeta,
  type CanvasStorageMode,
  type RoomState,
  type RoomSummary,
} from "./types";
import s from "./canvas.module.css";

interface CanvasManagerViewProps {
  storageMode: CanvasStorageMode;
  onChangeStorageMode: (mode: CanvasStorageMode) => void;
  personalCanvases: RoomState[];
  activePersonalId: string;
  onCreatePersonalCanvas: (name?: string) => void;
  onOpenPersonalCanvas: (id: string) => void;
  onDuplicatePersonalCanvas: (id: string) => void;
  onRenamePersonalCanvas: (nextName: string, id: string) => void;
  onDeletePersonalCanvas: (id: string) => void;
  onExportPersonalCanvas: (canvas: RoomState) => void;
  onImportCanvasFile: (file: File, asNewPersonal: boolean) => void;
  roomsList: RoomSummary[];
  activeRoomId: string;
  onOpenCollabRoom: (roomId: string) => void;
  onRequestCreateCollabRoom: () => void;
  onRequestJoinCollabRoom: () => void;
}

export function CanvasManagerView({
  storageMode,
  onChangeStorageMode,
  personalCanvases,
  activePersonalId,
  onCreatePersonalCanvas,
  onOpenPersonalCanvas,
  onDuplicatePersonalCanvas,
  onRenamePersonalCanvas,
  onDeletePersonalCanvas,
  onExportPersonalCanvas,
  onImportCanvasFile,
  roomsList,
  activeRoomId,
  onOpenCollabRoom,
  onRequestCreateCollabRoom,
  onRequestJoinCollabRoom,
}: CanvasManagerViewProps) {
  const [query, setQuery] = useState("");
  const [renamingTarget, setRenamingTarget] = useState<{ id: string; name: string } | null>(null);

  const [pickImportJson, importJsonInput] = useFilePicker(
    (files) => {
      if (files[0]) onImportCanvasFile(files[0], true);
    },
    { accept: ".json,application/json" }
  );

  const normQ = query.trim().toLowerCase();

  const filteredPersonal = useMemo(() => {
    if (!normQ) return personalCanvases;
    return personalCanvases.filter((c) => {
      const nodeTitles = Object.values(c.nodes || {})
        .map((n) => `${n.title} ${n.prompt}`)
        .join(" ");
      return `${c.name} ${nodeTitles}`.toLowerCase().includes(normQ);
    });
  }, [personalCanvases, normQ]);

  const filteredCollab = useMemo(() => {
    if (!normQ) return roomsList;
    return roomsList.filter((r) => `${r.name} ${r.id}`.toLowerCase().includes(normQ));
  }, [roomsList, normQ]);

  return (
    <div className={s.scrollPage}>
      {importJsonInput}
      <div className={s.pageInner}>
        {/* 顶栏：我的画布管理与个人/团队切换 */}
        <div className={s.sectionHead}>
          <div>
            <h2 className={s.sectionTitle}>
              <Waypoints size={19} style={{ color: "#D97706" }} />
              <span>我的画布 · 自由无限节点空间</span>
            </h2>
            <span className={s.sectionSub}>
              支持本机零延迟个人画布与团队多人实时协同画布，所有漫剧分镜、打戏、配音、资产工具围绕画布无缝流转
            </span>
          </div>

          <div className="hh-row-wrap hh-gap-2">
            <Segmented<CanvasStorageMode>
              value={storageMode}
              onChange={onChangeStorageMode}
              items={[
                { value: "personal", label: `本机个人画布 (${personalCanvases.length})`, icon: <FolderKanban size={13} /> },
                { value: "collab", label: `团队多人协作房间 (${roomsList.length})`, icon: <Users size={13} /> },
              ]}
            />
          </div>
        </div>

        {/* 搜索与创建操作条 */}
        <div className={s.studioCard} style={{ padding: "14px 16px" }}>
          <div className="hh-row-wrap hh-between hh-gap-3">
            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder={
                storageMode === "personal"
                  ? "搜索个人画布名称或内部镜头提示词…"
                  : "搜索团队多人协作房间…"
              }
              style={{ width: 320, maxWidth: "100%" }}
            />

            <div className="hh-row-wrap hh-gap-2">
              {storageMode === "personal" ? (
                <>
                  <Button
                    variant="primary"
                    icon={<Plus size={14} />}
                    onClick={() => onCreatePersonalCanvas("新建花花创作画布")}
                  >
                    新建空白画布
                  </Button>
                  <Button variant="soft" icon={<Upload size={14} />} onClick={pickImportJson}>
                    导入 .json 画布工程
                  </Button>
                </>
              ) : (
                <>
                  <Button variant="primary" icon={<Plus size={14} />} onClick={onRequestCreateCollabRoom}>
                    新建团队协作房间
                  </Button>
                  <Button variant="soft" icon={<KeyRound size={14} />} onClick={onRequestJoinCollabRoom}>
                    凭邀请码加入房间
                  </Button>
                </>
              )}
            </div>
          </div>
        </div>

        {/* 画布列表网格 */}
        {storageMode === "personal" ? (
          <div className={s.cardsGrid}>
            <button
              type="button"
              className={s.newCanvasCard}
              style={{ minHeight: 176 }}
              onClick={() => onCreatePersonalCanvas("新建花花创作画布")}
            >
              <Plus size={24} />
              <strong style={{ fontSize: 14 }}>+ 新建空白个人画布</strong>
              <span style={{ fontSize: 12 }}>本机实时自动保存 · 随时导出备份</span>
            </button>

            {filteredPersonal.map((cvs) => {
              const nodeList = Object.values(cvs.nodes || {});
              const edgeCount = Object.keys(cvs.edges || {}).length;
              const isCurrent = cvs.id === activePersonalId;
              const kindsSet = Array.from(new Set(nodeList.map((n) => n.kind))).slice(0, 4);

              return (
                <div
                  key={cvs.id}
                  className={s.canvasProjectCard}
                  style={{
                    minHeight: 176,
                    borderColor: isCurrent ? "rgba(217, 119, 6, 0.5)" : undefined,
                  }}
                  onClick={() => onOpenPersonalCanvas(cvs.id)}
                >
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <strong style={{ fontSize: 14.5 }} className="hh-ellipsis">
                        {cvs.name}
                      </strong>
                      {isCurrent && <Badge tone="accent">当前活跃</Badge>}
                    </div>

                    <div className="hh-row-wrap hh-gap-1">
                      <Badge tone="neutral">{nodeList.length} 节点</Badge>
                      <Badge tone="neutral">{edgeCount} 连线</Badge>
                      {kindsSet.map((k) => (
                        <Badge key={k} tone="info">
                          {kindMeta(k).shortLabel}
                        </Badge>
                      ))}
                    </div>

                    <span style={{ fontSize: 11.5, color: "var(--hc-text-3)" }}>
                      更新于 {cvs.updatedAt ? fmtDateTime(cvs.updatedAt) : "刚刚"}
                    </span>
                  </div>

                  <div
                    className="hh-row-wrap hh-between hh-gap-1"
                    style={{ paddingTop: 8, borderTop: "1px solid #F1ECE2" }}
                    onClick={(e) => e.stopPropagation()}
                  >
                    <Button size="sm" variant="primary" onClick={() => onOpenPersonalCanvas(cvs.id)}>
                      打开画布
                    </Button>
                    <div className="hh-row hh-gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Edit3 size={12} />}
                        title="重命名"
                        onClick={() => setRenamingTarget({ id: cvs.id, name: cvs.name })}
                      />
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Copy size={12} />}
                        title="复制副本"
                        onClick={() => onDuplicatePersonalCanvas(cvs.id)}
                      />
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Download size={12} />}
                        title="导出 .json"
                        onClick={() => onExportPersonalCanvas(cvs)}
                      />
                      <Button
                        size="sm"
                        variant="danger-ghost"
                        icon={<Trash2 size={12} />}
                        title="删除画布"
                        onClick={async () => {
                          const ok = await confirm({
                            title: `确认删除画布「${cvs.name}」？`,
                            message: "删除后不可恢复，如需保留建议先导出 .json 备份文件。",
                            confirmText: "确认删除",
                            danger: true,
                          });
                          if (ok) onDeletePersonalCanvas(cvs.id);
                        }}
                      />
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        ) : filteredCollab.length === 0 ? (
          <EmptyState
            title="暂无团队多人协作画布房间"
            description="点击「新建团队协作房间」即可创建支持多光标实时同步、角色权限邀请码与版本快照的共享画布。"
            action={
              <div className="hh-row hh-gap-2">
                <Button variant="primary" icon={<Plus size={14} />} onClick={onRequestCreateCollabRoom}>
                  新建团队协作房间
                </Button>
                <Button variant="soft" icon={<KeyRound size={14} />} onClick={onRequestJoinCollabRoom}>
                  输入邀请码加入
                </Button>
              </div>
            }
          />
        ) : (
          <div className={s.cardsGrid}>
            {filteredCollab.map((rm) => {
              const nodeCount = Object.keys(rm.nodes || {}).length;
              const isCurrent = rm.id === activeRoomId;
              return (
                <div
                  key={rm.id}
                  className={s.canvasProjectCard}
                  style={{ minHeight: 164 }}
                  onClick={() => onOpenCollabRoom(rm.id)}
                >
                  <div className="hh-col hh-gap-2">
                    <div className="hh-row hh-between hh-gap-2">
                      <strong style={{ fontSize: 14.5 }} className="hh-ellipsis">
                        {rm.name}
                      </strong>
                      <Badge tone={isCurrent ? "accent" : "success"}>
                        {isCurrent ? "当前房间" : "实时协同"}
                      </Badge>
                    </div>
                    <div className="hh-row hh-gap-1">
                      <Badge tone="neutral">
                        <Layers size={11} /> {nodeCount} 节点
                      </Badge>
                      <code style={{ fontSize: 11, color: "var(--hc-text-3)" }}>{rm.id}</code>
                    </div>
                  </div>
                  <div className="hh-row hh-between" style={{ paddingTop: 8, borderTop: "1px solid #F1ECE2" }}>
                    <span style={{ fontSize: 11.5, color: "var(--hc-text-3)" }}>多光标实时同步</span>
                    <Button size="sm" variant="primary" onClick={() => onOpenCollabRoom(rm.id)}>
                      进入协作画布
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* 重命名个人画布弹窗 */}
      <Dialog
        open={Boolean(renamingTarget)}
        size="sm"
        title="重命名画布"
        onClose={() => setRenamingTarget(null)}
        footer={
          <>
            <Button onClick={() => setRenamingTarget(null)}>取消</Button>
            <Button
              variant="primary"
              onClick={() => {
                if (renamingTarget) {
                  onRenamePersonalCanvas(renamingTarget.name, renamingTarget.id);
                  setRenamingTarget(null);
                }
              }}
            >
              确认修改
            </Button>
          </>
        }
      >
        <Field label="画布名称" required>
          <Input
            autoFocus
            value={renamingTarget?.name || ""}
            onChange={(e) =>
              setRenamingTarget((prev) => (prev ? { ...prev, name: e.target.value } : prev))
            }
            onKeyDown={(e) => {
              if (e.key === "Enter" && renamingTarget) {
                onRenamePersonalCanvas(renamingTarget.name, renamingTarget.id);
                setRenamingTarget(null);
              }
            }}
          />
        </Field>
      </Dialog>
    </div>
  );
}
