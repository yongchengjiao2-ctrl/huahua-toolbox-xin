import { useEffect, useState } from "react";
import { HardDrive, Monitor, ShieldCheck, Sprout, Upload, Cpu } from "lucide-react";
import { api } from "@/core/api";
import { clsx } from "@/core/format";
import { Badge, Button, Tooltip, toast, useFilePicker } from "@/ui";
import { useEditStore } from "./editStore";
import { SANDBOX_ACCEPT, sandboxSubdirOf } from "./editTypes";
import { notifyError } from "./useEditTask";
import s from "./editing.module.css";

/**
 * 沙箱工作目录条（等价旧版 renderEditingSandboxBanner）：
 * 运行模式、工作目录、FFmpeg 状态 + 上传素材入沙箱 / 一键初始化测试样片。
 * 所有路径类参数都是相对于这个工作目录的。
 */
export function SandboxBar({ onChanged, variant = "card" }: { onChanged?: () => void; variant?: "card" | "strip" }) {
  const runtime = useEditStore((st) => st.runtime);
  const loadRuntime = useEditStore((st) => st.loadRuntime);
  const [uploading, setUploading] = useState(false);
  const [seeding, setSeeding] = useState(false);

  useEffect(() => {
    loadRuntime().catch(() => undefined);
  }, [loadRuntime]);

  const [pick, inputNode] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      setUploading(true);
      try {
        const fd = new FormData();
        fd.append("subdir", sandboxSubdirOf(f.name));
        fd.append("file", f, f.name);
        const d = await api<any>("/api/v1/editing/sandbox/upload", { method: "POST", body: fd });
        const store = useEditStore.getState();
        store.addRecentPath(d.displayPath);
        toast.success(`已上传至沙箱：${d.displayPath}`);
        const proj = store.activeProject;
        if (d.media && d.media.kind === "video" && proj) {
          const res = await api<any>("/api/v1/editing/projects/import-media", {
            method: "POST",
            body: { projectId: proj.id, paths: [d.displayPath], appendToTimeline: true },
          });
          if (res && res.project) store.setActiveProject(res.project);
        }
        onChanged?.();
      } catch (e) {
        notifyError(e, "上传失败");
      } finally {
        setUploading(false);
      }
    },
    { accept: SANDBOX_ACCEPT }
  );

  const seed = async () => {
    setSeeding(true);
    try {
      toast.info("正在合成测试样片、封面、双语剧本与剪映合集母稿…");
      const res = await api<any>("/api/v1/editing/sandbox/seed", { method: "POST", body: {} });
      const store = useEditStore.getState();
      if (res.activeProject) store.setActiveProject(res.activeProject);
      store.addRecentPath(res.mediaPath);
      store.addRecentPath(res.draftsPath);
      // 母稿相关缓存失效，下次进入各工具时重新扫描
      store.patch({ batchDrafts: null, libraryOverview: null, firstFramePairs: null });
      toast.success(`样片包已就绪（媒体：${res.mediaPath} · 母稿：${res.draftsPath}）`);
      onChanged?.();
    } catch (e) {
      notifyError(e, "初始化样片失败");
    } finally {
      setSeeding(false);
    }
  };

  const rt = runtime || {};
  const isSrv = Boolean(rt.sandboxEnforced);
  const root = rt.workspaceRoot || "workspaces/local-admin";

  return (
    <div className={clsx(s.sandbox, variant === "strip" && s.sandboxStrip)}>
      <div className={s.sandboxInfo}>
        {isSrv ? (
          <Badge tone="warning" icon={<ShieldCheck />}>云端沙箱隔离</Badge>
        ) : (
          <Badge tone="success" icon={<Monitor />}>本机直连</Badge>
        )}
        <Tooltip content="所有路径参数都相对于这个工作目录">
          <span className={s.sandboxRoot}>
            <HardDrive />
            <span className="hh-ellipsis hh-mono">{root}</span>
          </span>
        </Tooltip>
        {runtime && (
          <Badge tone={rt.ffmpegAvailable ? "info" : "neutral"} icon={<Cpu />} title={rt.ffmpegAvailable ? "FFmpeg 引擎已就绪" : "未检测到 FFmpeg，使用内置元数据降级模式"}>
            {rt.ffmpegAvailable ? "FFmpeg 就绪" : "元数据降级"}
          </Badge>
        )}
      </div>
      <div className="hh-row hh-gap-1">
        {inputNode}
        <Button size="sm" variant="ghost" icon={<Upload />} loading={uploading} onClick={pick}>
          上传素材
        </Button>
        <Button size="sm" variant="ghost" icon={<Sprout />} loading={seeding} onClick={seed}>
          初始化测试样片
        </Button>
      </div>
    </div>
  );
}
