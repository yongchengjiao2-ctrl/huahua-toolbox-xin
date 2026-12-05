import { useId, useMemo } from "react";
import { FolderOpen } from "lucide-react";
import { Input, type InputProps } from "@/ui";
import { useEditStore } from "./editStore";

const BASE_DIRS = ["media", "covers", "scripts", "drafts", "drafts_split_out", "workflow_out", "first_frame_out", "renamed_out"];

/** 沙箱媒体路径联想：常用目录 + 本次会话上传/生成过的路径 */
export function useSandboxMedia(extra: string[] = []) {
  const recent = useEditStore((st) => st.recentPaths);
  return useMemo(() => Array.from(new Set([...recent, ...extra, ...BASE_DIRS])), [recent, extra]);
}

/** 沙箱相对路径输入框（带目录联想） */
export function SandboxPathInput({ value, onChange, suggestions, ...rest }: Omit<InputProps, "value" | "onChange"> & { value: string; onChange: (v: string) => void; suggestions?: string[] }) {
  const listId = useId();
  const all = useSandboxMedia(suggestions);
  return (
    <>
      <Input {...rest} icon={<FolderOpen />} mono value={value} list={listId} onChange={(e) => onChange(e.target.value)} />
      <datalist id={listId}>
        {all.map((p) => (
          <option key={p} value={p} />
        ))}
      </datalist>
    </>
  );
}
