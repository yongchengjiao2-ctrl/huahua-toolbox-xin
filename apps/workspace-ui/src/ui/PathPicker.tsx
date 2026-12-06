import { useRef, useState, type CSSProperties } from "react";
import { FileText, FolderOpen, FolderPlus, FolderSearch, Plus, Save, Trash2, X } from "lucide-react";
import { clsx } from "@/core/format";
import {
  isInDesktopShell,
  openInExplorer,
  pickFile,
  pickFiles,
  pickFolder,
  pickFolders,
  saveFile,
  type NativeFileFilter,
} from "@/core/desktop";
import { Button, IconButton } from "./Button";
import { Input } from "./form";
import { Tag } from "./layout";
import { toast } from "./feedback";

export type PathPickerMode = "file" | "files" | "folder" | "folders" | "save" | "file-or-folder";

export interface PathPickerProps {
  mode?: PathPickerMode;
  /** 单选模式路径值（file / folder / save / file-or-folder） */
  value?: string;
  onChange?: (path: string) => void;
  /** 多选模式路径列表（files / folders） */
  values?: string[];
  onChangeValues?: (paths: string[]) => void;
  /** 文件类型过滤（用于 file / files / save / file-or-folder） */
  filters?: NativeFileFilter[];
  /** Windows 对话框标题 */
  title?: string;
  /** 默认打开目录 */
  initialDir?: string;
  /** 保存模式默认文件名 */
  defaultFileName?: string;
  placeholder?: string;
  buttonLabel?: string;
  /** 已有路径时显示「在资源管理器中打开」快捷按钮（默认 true） */
  showOpenButton?: boolean;
  /** 浏览器/云端降级选择文件时透出 File[]（可选） */
  onBrowserFiles?: (files: File[]) => void;
  size?: "sm" | "md" | "lg";
  disabled?: boolean;
  invalid?: boolean;
  allowClear?: boolean;
  className?: string;
  style?: CSSProperties;
}

function filtersToHtmlAccept(filters?: NativeFileFilter[]): string | undefined {
  if (!filters || filters.length === 0) return undefined;
  const exts: string[] = [];
  for (const f of filters) {
    const raw = Array.isArray(f.extensions) ? f.extensions.join(",") : String(f.extensions || "");
    for (const part of raw.split(/[;,\s]+/)) {
      const t = part.trim();
      if (!t || t === "*" || t === "*.*") continue;
      const clean = t.replace(/^\*/, "");
      const dotted = clean.startsWith(".") ? clean : `.${clean}`;
      if (!exts.includes(dotted)) exts.push(dotted);
    }
  }
  return exts.length ? exts.join(",") : undefined;
}

function shortPathName(fullPath: string): string {
  const clean = fullPath.replace(/[\\/]+$/, "");
  const parts = clean.split(/[\\/]/);
  return parts[parts.length - 1] || fullPath;
}

function mergeUniquePaths(existing: string[], incoming: string[]): string[] {
  const seen = new Set(existing.map((p) => p.toLowerCase()));
  const next = [...existing];
  for (const raw of incoming) {
    const p = raw.trim();
    if (!p) continue;
    const key = p.toLowerCase();
    if (!seen.has(key)) {
      seen.add(key);
      next.push(p);
    }
  }
  return next;
}

/**
 * 全局统一本地路径选择器：
 * - 桌面客户端（HuahuaToolbox.exe）直连 Windows 现代资源管理器 COM IFileOpenDialog / OpenFileDialog / SaveFileDialog；
 * - 浏览器 / 云端模式自动优雅降级为手动输入粘贴 + HTML 文件选择兜底。
 */
export function PathPicker({
  mode = "folder",
  value = "",
  onChange,
  values,
  onChangeValues,
  filters,
  title,
  initialDir,
  defaultFileName,
  placeholder,
  buttonLabel,
  showOpenButton = true,
  onBrowserFiles,
  size = "md",
  disabled = false,
  invalid = false,
  allowClear = true,
  className,
  style,
}: PathPickerProps) {
  const inShell = isInDesktopShell();
  const isMulti = mode === "files" || mode === "folders";
  const list = values || [];
  const [busy, setBusy] = useState(false);
  const [draftPath, setDraftPath] = useState("");
  const fileInputRef = useRef<HTMLInputElement>(null);

  const btnSize = size === "lg" ? "md" : size;
  const accept = filtersToHtmlAccept(filters);

  const defaultPlaceholder =
    placeholder ||
    (mode === "folder"
      ? "选择或粘贴本地文件夹绝对路径，例如 D:\\素材库"
      : mode === "folders"
        ? "点击多选文件夹，或粘贴路径后按 Enter 添加"
        : mode === "files"
          ? "点击多选文件，或粘贴路径后按 Enter 添加"
          : mode === "save"
            ? "选择或输入保存目标文件路径…"
            : mode === "file-or-folder"
              ? "选择或粘贴文件 / 文件夹路径…"
              : "选择或粘贴本地文件绝对路径…");

  const resolvedInitialDir = initialDir || (!isMulti ? value : list[list.length - 1]) || "";

  const handleNativePick = async (kind: "file" | "files" | "folder" | "folders" | "save") => {
    if (disabled || busy) return;

    if (!inShell) {
      if (kind === "file" || kind === "files") {
        fileInputRef.current?.click();
      } else {
        toast.info("当前为浏览器模式，受安全沙箱限制无法直接读取本机绝对路径，请在输入框粘贴路径或在花花桌面客户端中使用。");
      }
      return;
    }

    setBusy(true);
    try {
      const res =
        kind === "folder"
          ? await pickFolder({ title, initialDir: resolvedInitialDir })
          : kind === "folders"
            ? await pickFolders({ title, initialDir: resolvedInitialDir })
            : kind === "file"
              ? await pickFile({ title, initialDir: resolvedInitialDir, filters })
              : kind === "files"
                ? await pickFiles({ title, initialDir: resolvedInitialDir, filters })
                : await saveFile({ title, initialDir: resolvedInitialDir, defaultFileName, filters });

      if (res.cancelled) return;
      if (!res.ok) {
        if (res.error) toast.error(res.error);
        return;
      }

      if (isMulti) {
        const pickedList = res.paths.length ? res.paths : res.path ? [res.path] : [];
        if (pickedList.length) {
          onChangeValues?.(mergeUniquePaths(list, pickedList));
        }
      } else if (res.path) {
        onChange?.(res.path);
      }
    } finally {
      setBusy(false);
    }
  };

  const handleOpenInExplorer = async (targetPath: string, selectFile: boolean) => {
    const clean = targetPath.trim();
    if (!clean) return;
    if (!inShell) {
      toast.info("请在花花桌面客户端中使用「在资源管理器中打开」功能。");
      return;
    }
    const res = await openInExplorer(clean, selectFile);
    if (!res.ok && res.error) {
      toast.warning(res.error);
    }
  };

  const handleAddDraft = () => {
    const cleaned = draftPath
      .split(/[\r\n]+/)
      .map((line) => line.trim().replace(/^"(.*)"$/, "$1"))
      .filter(Boolean);
    if (!cleaned.length) return;
    onChangeValues?.(mergeUniquePaths(list, cleaned));
    setDraftPath("");
  };

  const handleRemoveIndex = (idx: number) => {
    onChangeValues?.(list.filter((_, i) => i !== idx));
  };

  const primaryLabel =
    buttonLabel ||
    (mode === "folder"
      ? "浏览目录"
      : mode === "folders"
        ? "多选目录"
        : mode === "files"
          ? "多选文件"
          : mode === "save"
            ? "另存为"
            : "选择文件");

  const primaryIcon =
    mode === "folder" ? (
      <FolderOpen size={14} />
    ) : mode === "folders" ? (
      <FolderPlus size={14} />
    ) : mode === "save" ? (
      <Save size={14} />
    ) : (
      <FileText size={14} />
    );

  return (
    <div className={clsx("hh-path-picker", className)} style={style}>
      <div className="hh-path-picker__row">
        {isMulti ? (
          <Input
            size={size}
            mono
            disabled={disabled}
            invalid={invalid}
            value={draftPath}
            placeholder={defaultPlaceholder}
            onChange={(e) => setDraftPath(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                handleAddDraft();
              }
            }}
            suffix={
              draftPath.trim() ? (
                <IconButton size="sm" label="添加到路径列表" onClick={handleAddDraft}>
                  <Plus />
                </IconButton>
              ) : undefined
            }
          />
        ) : (
          <Input
            size={size}
            mono
            disabled={disabled}
            invalid={invalid}
            value={value}
            placeholder={defaultPlaceholder}
            onChange={(e) => onChange?.(e.target.value)}
            suffix={
              allowClear && value && !disabled ? (
                <IconButton size="sm" label="清空路径" onClick={() => onChange?.("")}>
                  <X />
                </IconButton>
              ) : undefined
            }
          />
        )}

        <div className="hh-path-picker__btns">
          {mode === "file-or-folder" ? (
            <>
              <Button
                size={btnSize}
                disabled={disabled}
                loading={busy}
                icon={<FileText size={14} />}
                onClick={() => handleNativePick("file")}
              >
                选文件
              </Button>
              <Button
                size={btnSize}
                disabled={disabled}
                loading={busy}
                icon={<FolderOpen size={14} />}
                onClick={() => handleNativePick("folder")}
              >
                选目录
              </Button>
            </>
          ) : (
            <Button
              size={btnSize}
              disabled={disabled}
              loading={busy}
              icon={primaryIcon}
              onClick={() => handleNativePick(mode)}
            >
              {primaryLabel}
            </Button>
          )}

          {showOpenButton && !isMulti && value.trim() && (
            <IconButton
              size={btnSize === "sm" ? "sm" : "md"}
              variant="outline"
              label="在 Windows 资源管理器中打开"
              disabled={disabled}
              onClick={() => handleOpenInExplorer(value, mode !== "folder")}
            >
              <FolderSearch />
            </IconButton>
          )}
        </div>
      </div>

      {isMulti && list.length > 0 && (
        <div className="hh-path-picker__tags">
          {list.map((item, idx) => (
            <Tag
              key={`${item}_${idx}`}
              className="hh-path-picker__tag"
              onClick={showOpenButton && inShell ? () => handleOpenInExplorer(item, mode === "files") : undefined}
              onRemove={disabled ? undefined : () => handleRemoveIndex(idx)}
            >
              <span className="hh-path-picker__tag-text" title={item}>
                {shortPathName(item)}
              </span>
            </Tag>
          ))}
          {allowClear && !disabled && list.length > 1 && (
            <button
              type="button"
              className="hh-path-picker__clear-all"
              onClick={() => onChangeValues?.([])}
              title="清空全部路径"
            >
              <Trash2 size={12} />
              清空 ({list.length})
            </button>
          )}
        </div>
      )}

      {/* 浏览器/云端模式降级隐藏 file input */}
      <input
        ref={fileInputRef}
        type="file"
        hidden
        accept={accept}
        multiple={mode === "files"}
        onChange={(e) => {
          const picked = Array.from(e.target.files || []);
          e.target.value = "";
          if (!picked.length) return;
          onBrowserFiles?.(picked);
          const names = picked.map((f) => f.name);
          if (isMulti) {
            onChangeValues?.(mergeUniquePaths(list, names));
          } else {
            onChange?.(names[0]);
          }
          if (!onBrowserFiles) {
            toast.info("浏览器模式仅能获取文件名，如需本地绝对路径请使用花花桌面客户端或直接粘贴路径。");
          }
        }}
      />
    </div>
  );
}
