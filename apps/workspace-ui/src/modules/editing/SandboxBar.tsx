import { useEffect, useState } from "react";
import { Upload } from "lucide-react";
import { api } from "@/core/api";
import { Button, toast, useFilePicker } from "@/ui";
import { useEditStore } from "./editStore";
import { SANDBOX_ACCEPT, sandboxSubdirOf } from "./editTypes";
import { notifyError } from "./useEditTask";

/**
 * 静默初始化剪辑运行时（FFmpeg 探测与工作区路径解析），不在页面渲染多余的状态横幅。
 */
export function useEditingRuntime() {
  const loadRuntime = useEditStore((st) => st.loadRuntime);
  useEffect(() => {
    loadRuntime().catch(() => undefined);
  }, [loadRuntime]);
}

export interface InlineMediaUploadButtonProps {
  label?: string;
  accept?: string;
  subdir?: "media" | "covers" | "scripts";
  multiple?: boolean;
  size?: "sm" | "md" | "lg";
  variant?: "primary" | "secondary" | "soft" | "ghost";
  block?: boolean;
  onUploaded?: (firstPath: string, allPaths: string[]) => void;
}

/**
 * 轻量内联素材上传按钮：直接嵌在文件选择器或页头操作栏旁，上传到工作区并自动写入最近路径。
 */
export function InlineMediaUploadButton({
  label = "上传素材",
  accept = SANDBOX_ACCEPT,
  subdir,
  multiple = true,
  size = "sm",
  variant = "soft",
  block = false,
  onUploaded,
}: InlineMediaUploadButtonProps) {
  const [uploading, setUploading] = useState(false);

  const [pick, inputNode] = useFilePicker(
    async (files) => {
      if (!files.length) return;
      setUploading(true);
      const uploadedPaths: string[] = [];
      try {
        const store = useEditStore.getState();
        for (const f of files) {
          const fd = new FormData();
          fd.append("subdir", subdir || sandboxSubdirOf(f.name));
          fd.append("file", f, f.name);
          const d = await api<any>("/api/v1/editing/sandbox/upload", { method: "POST", body: fd });
          if (d?.displayPath) {
            store.addRecentPath(d.displayPath);
            uploadedPaths.push(d.displayPath);
          }
          const proj = store.activeProject;
          if (d?.media && d.media.kind === "video" && proj && uploadedPaths.length === 1) {
            try {
              const res = await api<any>("/api/v1/editing/projects/import-media", {
                method: "POST",
                body: { projectId: proj.id, paths: [d.displayPath], appendToTimeline: true },
              });
              if (res?.project) store.setActiveProject(res.project);
            } catch {
              /* 不影响上传本身 */
            }
          }
        }
        if (uploadedPaths.length > 0) {
          toast.success(
            uploadedPaths.length === 1
              ? `已上传素材：${uploadedPaths[0]}`
              : `已批量上传 ${uploadedPaths.length} 个素材至工作区`
          );
          onUploaded?.(uploadedPaths[0], uploadedPaths);
        }
      } catch (e) {
        notifyError(e, "上传素材失败");
      } finally {
        setUploading(false);
      }
    },
    { accept, multiple }
  );

  return (
    <>
      {inputNode}
      <Button size={size} variant={variant} block={block} icon={<Upload />} loading={uploading} onClick={pick}>
        {label}
      </Button>
    </>
  );
}

/**
 * 保留空壳导出仅做向后兼容：页面内不再渲染绿框沙箱状态横幅，但挂载时仍静默初始化 runtime。
 */
export function SandboxBar(_props: { onChanged?: () => void; variant?: "card" | "strip" }) {
  useEditingRuntime();
  return null;
}
