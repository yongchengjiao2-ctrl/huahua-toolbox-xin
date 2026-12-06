import { useMemo, type CSSProperties } from "react";
import { PathPicker, type PathPickerMode, type PathPickerProps } from "@/ui";
import type { NativeFileFilter } from "@/core/desktop";
import { useEditStore } from "./editStore";

const BASE_DIRS = ["media", "covers", "scripts", "drafts", "drafts_split_out", "workflow_out", "first_frame_out", "renamed_out"];

export const VIDEO_FILE_FILTERS: NativeFileFilter[] = [
  { name: "视频文件", extensions: ["mp4", "mov", "mkv", "avi", "m4v", "webm", "ts"] },
  { name: "所有文件", extensions: ["*"] },
];

export const AUDIO_FILE_FILTERS: NativeFileFilter[] = [
  { name: "音频文件", extensions: ["mp3", "wav", "m4a", "aac", "flac", "ogg"] },
  { name: "所有文件", extensions: ["*"] },
];

export const SCRIPT_FILE_FILTERS: NativeFileFilter[] = [
  { name: "剧本文稿 / 字幕", extensions: ["txt", "docx", "srt", "md", "csv", "vtt"] },
  { name: "所有文件", extensions: ["*"] },
];

export const PSD_FILE_FILTERS: NativeFileFilter[] = [
  { name: "Photoshop 模板 (*.psd)", extensions: ["psd", "psb"] },
  { name: "所有文件", extensions: ["*"] },
];

export const EXE_FILE_FILTERS: NativeFileFilter[] = [
  { name: "可执行程序 (*.exe)", extensions: ["exe"] },
  { name: "所有文件", extensions: ["*"] },
];

/** 沙箱与本地常用路径列表 */
export function useSandboxMedia(extra: string[] = []) {
  const recent = useEditStore((st) => st.recentPaths);
  return useMemo(() => Array.from(new Set([...recent, ...extra, ...BASE_DIRS])), [recent, extra]);
}

export interface SandboxPathInputProps {
  mode?: PathPickerMode;
  value?: string;
  onChange?: (v: string) => void;
  values?: string[];
  onChangeValues?: (paths: string[]) => void;
  filters?: NativeFileFilter[];
  title?: string;
  initialDir?: string;
  defaultFileName?: string;
  placeholder?: string;
  buttonLabel?: string;
  showOpenButton?: boolean;
  size?: "sm" | "md" | "lg";
  disabled?: boolean;
  invalid?: boolean;
  allowClear?: boolean;
  className?: string;
  style?: CSSProperties;
  /** 向后兼容的推荐路径提示 */
  suggestions?: string[];
}

/**
 * 剪辑模块统一原生 Windows 文件管理器路径选择器：
 * 底层封装 `@/ui` 的 `<PathPicker>`，桌面客户端直连 COM IFileOpenDialog / SaveFileDialog，
 * 浏览器或云端模式自动保留手动输入粘贴兜底。
 */
export function SandboxPathInput({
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
  size = "md",
  disabled = false,
  invalid = false,
  allowClear = true,
  className,
  style,
  suggestions,
}: SandboxPathInputProps) {
  const fallbackPlaceholder =
    placeholder ||
    (suggestions && suggestions.length > 0
      ? `点击浏览或粘贴路径，例如 ${suggestions[0]}`
      : undefined);

  const pickerProps: PathPickerProps = {
    mode,
    value,
    onChange,
    values,
    onChangeValues,
    filters,
    title,
    initialDir,
    defaultFileName,
    placeholder: fallbackPlaceholder,
    buttonLabel,
    showOpenButton,
    size,
    disabled,
    invalid,
    allowClear,
    className,
    style,
  };

  return <PathPicker {...pickerProps} />;
}
