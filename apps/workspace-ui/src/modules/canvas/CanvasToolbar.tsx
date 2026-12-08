import {
  Download,
  Hand,
  History,
  KeyRound,
  Link2,
  MousePointer2,
  PanelRightClose,
  PanelRightOpen,
  Pin,
  Plug,
  Plus,
  Redo2,
  Undo2,
  Upload,
} from "lucide-react";
import { clsx } from "@/core/format";
import { Button, IconButton, Segmented, Select, Switch, Tooltip, useFilePicker } from "@/ui";
import type { CanvasTool, RoomSummary } from "./types";
import s from "./canvas.module.css";

interface CanvasToolbarProps {
  roomsList: RoomSummary[];
  activeRoomId: string;
  onSwitchRoom: (roomId: string) => void;
  onCreateRoom: () => void;
  onJoinRoom: () => void;
  onOpenInvite: () => void;
  onOpenSnapshots: () => void;
  onOpenYingce: () => void;
  pluginCount: number;
  tool: CanvasTool;
  onSetTool: (t: CanvasTool) => void;
  canEdit: boolean;
  undoCount: number;
  redoCount: number;
  onUndo: () => void;
  onRedo: () => void;
  onExportJson: () => void;
  onImportJson: (file: File) => void;
  mediaInfoVisible: boolean;
  onToggleMediaInfo: (visible: boolean) => void;
  inspectorOpen: boolean;
  onToggleInspector: () => void;
}

export function CanvasToolbar({
  roomsList,
  activeRoomId,
  onSwitchRoom,
  onCreateRoom,
  onJoinRoom,
  onOpenInvite,
  onOpenSnapshots,
  onOpenYingce,
  pluginCount,
  tool,
  onSetTool,
  canEdit,
  undoCount,
  redoCount,
  onUndo,
  onRedo,
  onExportJson,
  onImportJson,
  mediaInfoVisible,
  onToggleMediaInfo,
  inspectorOpen,
  onToggleInspector,
}: CanvasToolbarProps) {
  const [pickImportFile, importInputNode] = useFilePicker(
    (files) => {
      if (files[0]) onImportJson(files[0]);
    },
    { accept: ".json,application/json" }
  );

  const roomOptions =
    roomsList.length > 0
      ? roomsList.map((r) => ({
          value: r.id,
          label: `${r.name} (${Object.keys(r.nodes || {}).length} 节点)`,
        }))
      : [{ value: activeRoomId, label: "默认协作房间" }];

  return (
    <div className={s.toolbar}>
      {importInputNode}
      <div className={s.toolbarGroup}>
        <Select
          size="sm"
          className={s.roomSelect}
          value={activeRoomId}
          options={roomOptions}
          aria-label="切换协作房间"
          onChange={(e) => onSwitchRoom(e.target.value)}
        />
        <Button size="sm" icon={<Plus />} onClick={onCreateRoom} title="创建新的多人协作房间">
          新建房间
        </Button>
        <Button size="sm" icon={<KeyRound />} onClick={onJoinRoom} title="输入邀请码加入他人协作画布">
          邀请码加入
        </Button>
        <Button size="sm" variant="soft" icon={<Link2 />} onClick={onOpenInvite}>
          邀请 / 权限
        </Button>
        <Button size="sm" icon={<History />} onClick={onOpenSnapshots}>
          历史快照
        </Button>
      </div>

      <div className={s.toolbarGroup}>
        <Segmented<CanvasTool>
          value={tool}
          onChange={onSetTool}
          items={[
            { value: "select", label: "选择", icon: <MousePointer2 size={13} /> },
            { value: "pan", label: "漫游", icon: <Hand size={13} /> },
            { value: "comment", label: "批注", icon: <Pin size={13} /> },
          ]}
        />

        <span className={s.toolbarSep} />

        <IconButton
          size="sm"
          variant="outline"
          label={undoCount > 0 ? `撤销 (Ctrl+Z) · ${undoCount} 步` : "撤销 (Ctrl+Z)"}
          disabled={!canEdit || undoCount === 0}
          onClick={onUndo}
        >
          <Undo2 />
        </IconButton>
        <IconButton
          size="sm"
          variant="outline"
          label={redoCount > 0 ? `重做 (Ctrl+Y) · ${redoCount} 步` : "重做 (Ctrl+Y)"}
          disabled={!canEdit || redoCount === 0}
          onClick={onRedo}
        >
          <Redo2 />
        </IconButton>

        <span className={s.toolbarSep} />

        <IconButton size="sm" variant="outline" label="导出画布工程 JSON 备份" onClick={onExportJson}>
          <Download />
        </IconButton>
        <IconButton
          size="sm"
          variant="outline"
          label="从 JSON 文件导入恢复画布"
          disabled={!canEdit}
          onClick={pickImportFile}
        >
          <Upload />
        </IconButton>

        <span className={s.toolbarSep} />

        <Tooltip content="打开后，在有内容的图片、视频、音频节点上显示产出模型；图片同时显示尺寸和体积">
          <div className={clsx(s.mediaSwitchWrap, mediaInfoVisible && s.mediaSwitchActive)}>
            <Switch
              checked={mediaInfoVisible}
              onChange={(checked) => onToggleMediaInfo(checked)}
              label="媒体信息"
            />
          </div>
        </Tooltip>

        <Button size="sm" icon={<Plug />} onClick={onOpenYingce}>
          模型插件 ({pluginCount}) &amp; 渠道
        </Button>

        <IconButton
          size="sm"
          variant="outline"
          active={inspectorOpen}
          label={inspectorOpen ? "收起右侧检查器面板" : "展开右侧检查器面板"}
          onClick={onToggleInspector}
        >
          {inspectorOpen ? <PanelRightClose /> : <PanelRightOpen />}
        </IconButton>
      </div>
    </div>
  );
}
