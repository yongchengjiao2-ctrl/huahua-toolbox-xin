import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Bold,
  Check,
  CheckSquare,
  ChevronDown,
  Clock,
  Code,
  Download,
  ExternalLink,
  Eye,
  FileText,
  Globe,
  Hash,
  Heading2,
  Italic,
  List,
  Lock,
  NotebookPen,
  Paperclip,
  PenLine,
  Pin,
  PinOff,
  Plus,
  Quote,
  RefreshCw,
  RotateCcw,
  Trash2,
  Upload,
} from "lucide-react";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import { authMediaUrl, effectiveUserId } from "@/core/conn";
import { clsx, fmtBytes, fmtRelative } from "@/core/format";
import { useAsync, useDebounced } from "@/core/hooks";
import { useSession } from "@/core/session";
import { useIsActiveWindow } from "@/core/window";
import type { ToolPageProps } from "@/registry/tools";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  IconButton,
  LoadingBlock,
  Menu,
  Page,
  SearchInput,
  Segmented,
  Select,
  Sheet,
  Tag,
  confirm,
  toast,
  useFilePicker,
} from "@/ui";
import { uploadForm } from "./shared";
import s from "./PersonalMemo.module.css";

interface MemoAttachment {
  fileId: string;
  memoId: string;
  originalName: string;
  contentType: string;
  kind: "image" | "pdf" | "file" | "audio" | "video" | string;
  sizeBytes: number;
  url: string;
  createdAt: string;
}

interface MemoItem {
  id: string;
  ownerUserId: string;
  ownerName: string;
  title: string;
  content: string;
  contentHtml?: string;
  format?: "markdown" | "richtext" | string;
  tags?: string[];
  pinned: boolean;
  shared: boolean;
  shareNote?: string;
  rev?: number;
  deletedAt?: string | null;
  attachments?: MemoAttachment[];
  createdAt: string;
  updatedAt: string;
}

type MemoScope = "all" | "mine" | "team" | "trash";
type EditorMode = "edit" | "preview";
type SaveState = "saved" | "dirty" | "saving" | "error";

const IMAGE_LINE_RE = /^!\[([^\]]*)\]\(([^)]+)\)$/;
const LINK_LINE_RE = /^\[([^\]]+)\]\(([^)]+)\)$/;

/** 剥离 Markdown 符号（# / * / > / 链接图片语法），生成干净的单行卡片摘要 */
function stripMarkdownToPreview(raw: string | undefined): string {
  if (!raw) return "暂无正文内容…";
  const cleaned = raw
    .replace(/!\[[^\]]*\]\([^)]+\)/g, "[图片附件] ")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/^[#>*\-\s]+/gm, "")
    .replace(/\[[ xX]\]\s*/g, "")
    .replace(/[*_`~]+/g, "")
    .replace(/\s+/g, " ")
    .trim();
  return cleaned || "暂无正文内容…";
}

/** 安全渲染轻量 Markdown 行内样式（无 innerHTML XSS 风险） */
function renderInline(line: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  const regex = /(\*\*[^*]+\*\*|\*[^*]+\*|`[^`]+`)/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let k = 0;
  while ((m = regex.exec(line)) !== null) {
    if (m.index > last) nodes.push(line.slice(last, m.index));
    const tok = m[0];
    if (tok.startsWith("**")) nodes.push(<strong key={k++}>{tok.slice(2, -2)}</strong>);
    else if (tok.startsWith("*")) nodes.push(<em key={k++}>{tok.slice(1, -1)}</em>);
    else if (tok.startsWith("`")) nodes.push(<code key={k++}>{tok.slice(1, -1)}</code>);
    last = m.index + tok.length;
  }
  if (last < line.length) nodes.push(line.slice(last));
  return nodes;
}

function MemoMarkdownPreview({
  content,
  attachments,
  onOpenAttachment,
}: {
  content: string;
  attachments?: MemoAttachment[];
  onOpenAttachment?: (att: MemoAttachment) => void;
}) {
  const lines = content.split("\n");
  if (!content.trim()) {
    return (
      <div className={s.preview}>
        <span className="hh-subtle">暂无正文内容，切回「编辑」即可开始书写…</span>
      </div>
    );
  }
  return (
    <div className={s.preview}>
      {lines.map((raw, idx) => {
        const line = raw.trimEnd();
        const trimmed = line.trim();
        if (!trimmed) return <div key={idx} style={{ height: 4 }} />;
        const imgM = IMAGE_LINE_RE.exec(trimmed);
        if (imgM) {
          const alt = imgM[1] || "图片附件";
          const url = imgM[2];
          const matchedAtt = (attachments || []).find((a) => a.url === url);
          return (
            <div key={idx} style={{ margin: "8px 0" }}>
              <img
                src={authMediaUrl(url)}
                alt={alt}
                style={{
                  maxWidth: "100%",
                  maxHeight: 360,
                  borderRadius: 10,
                  cursor: matchedAtt ? "pointer" : "default",
                  border: "1px solid var(--border)",
                }}
                onClick={() => matchedAtt && onOpenAttachment?.(matchedAtt)}
              />
            </div>
          );
        }
        const linkM = LINK_LINE_RE.exec(trimmed);
        if (linkM && linkM[2].startsWith("/api/v1/studio/memos/media/")) {
          const matchedAtt = (attachments || []).find((a) => a.url === linkM[2]);
          return (
            <div key={idx} style={{ margin: "6px 0" }}>
              <Button
                size="sm"
                variant="soft"
                icon={<FileText size={13} />}
                onClick={() => {
                  if (matchedAtt) onOpenAttachment?.(matchedAtt);
                  else window.open(authMediaUrl(linkM[2]), "_blank", "noopener");
                }}
              >
                {linkM[1]}
              </Button>
            </div>
          );
        }
        if (/^---+$/.test(trimmed)) return <hr key={idx} />;
        if (line.startsWith("### ")) return <h3 key={idx}>{renderInline(line.slice(4))}</h3>;
        if (line.startsWith("## ")) return <h2 key={idx}>{renderInline(line.slice(3))}</h2>;
        if (line.startsWith("# ")) return <h1 key={idx}>{renderInline(line.slice(2))}</h1>;
        if (line.startsWith("> ")) return <blockquote key={idx}>{renderInline(line.slice(2))}</blockquote>;
        if (/^- \[x\] /i.test(line)) {
          return (
            <div key={idx} className="hh-row hh-gap-2 hh-muted" style={{ textDecoration: "line-through" }}>
              <CheckSquare size={14} />
              <span>{renderInline(line.slice(6))}</span>
            </div>
          );
        }
        if (line.startsWith("- [ ] ")) {
          return (
            <div key={idx} className="hh-row hh-gap-2">
              <CheckSquare size={14} className="hh-subtle" />
              <span>{renderInline(line.slice(6))}</span>
            </div>
          );
        }
        if (line.startsWith("- ") || line.startsWith("* ")) {
          return (
            <div key={idx} style={{ paddingLeft: 12 }}>
              • {renderInline(line.slice(2))}
            </div>
          );
        }
        return <div key={idx}>{renderInline(line)}</div>;
      })}
    </div>
  );
}

const SCOPE_TABS: Array<{ value: MemoScope; label: string }> = [
  { value: "all", label: "全部" },
  { value: "mine", label: "私有" },
  { value: "team", label: "团队" },
  { value: "trash", label: "回收站" },
];

export default function PersonalMemo(_props: ToolPageProps) {
  const activeWin = useIsActiveWindow();
  const isServer = useSession((st) => st.health?.mode === "server");
  const myUid = effectiveUserId();

  const [scope, setScope] = useState<MemoScope>("all");
  const [tagFilter, setTagFilter] = useState("");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 240);

  const [activeId, setActiveId] = useState("");
  const [mode, setMode] = useState<EditorMode>("edit");
  const [creating, setCreating] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [exportingFmt, setExportingFmt] = useState("");
  const [dragOver, setDragOver] = useState(false);
  const [attDrawerOpen, setAttDrawerOpen] = useState(false);
  const [previewAtt, setPreviewAtt] = useState<MemoAttachment | null>(null);

  // 编辑草稿状态（带原子修订号 rev，彻底根治防抖抹图）
  const [draftTitle, setDraftTitle] = useState("");
  const [draftTagsList, setDraftTagsList] = useState<string[]>([]);
  const [tagInputDraft, setTagInputDraft] = useState("");
  const [draftContent, setDraftContent] = useState("");
  const [saveState, setSaveState] = useState<SaveState>("saved");

  const saveTimerRef = useRef<number | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const uploadingRef = useRef(false);
  const draftRef = useRef({
    id: "",
    title: "",
    tags: [] as string[],
    content: "",
    rev: 0,
    dirty: false,
  });

  const isTrashView = scope === "trash";

  const memosReq = useAsync(async () => {
    if (scope === "trash") {
      const res = await api<{ memos: MemoItem[] }>("/api/v1/studio/memos/v2/trash");
      return res.memos || [];
    }
    const res = await api<{ memos: MemoItem[] }>(
      `/api/v1/studio/memos${qs({ scope, tag: tagFilter, q: debouncedQuery })}`
    );
    return res.memos || [];
  }, [scope, tagFilter, debouncedQuery]);

  const memos = memosReq.data || [];

  useEffect(() => {
    if (!memos.length) {
      setActiveId("");
      return;
    }
    if (!activeId || !memos.some((m) => m.id === activeId)) {
      setActiveId(memos[0].id);
    }
  }, [memos, activeId]);

  const activeMemo = useMemo(() => memos.find((m) => m.id === activeId) || null, [memos, activeId]);
  const isOwner = Boolean(activeMemo && !isTrashView && (!isServer || activeMemo.ownerUserId === myUid));

  const allTags = useMemo(() => {
    const set = new Set<string>();
    for (const m of memos) for (const t of m.tags || []) if (t) set.add(t);
    if (tagFilter) set.add(tagFilter);
    return Array.from(set);
  }, [memos, tagFilter]);

  const cancelPendingSave = useCallback(() => {
    if (saveTimerRef.current) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
  }, []);

  const syncDraftFromServerMemo = useCallback(
    (m: MemoItem | null) => {
      if (!m) {
        setDraftTitle("");
        setDraftTagsList([]);
        setTagInputDraft("");
        setDraftContent("");
        setSaveState("saved");
        draftRef.current = { id: "", title: "", tags: [], content: "", rev: 0, dirty: false };
        return;
      }
      const t = m.title || "";
      const tg = (m.tags || []).filter(Boolean);
      const c = m.content || "";
      const rev = Number(m.rev || 0);
      setDraftTitle(t);
      setDraftTagsList(tg);
      setTagInputDraft("");
      setDraftContent(c);
      setSaveState("saved");
      draftRef.current = { id: m.id, title: t, tags: tg, content: c, rev, dirty: false };
      // 若为只读或以标题符号开头的结构化报告，默认进入清爽阅读预览，否则保持顺滑编辑态
      const readOnly = isTrashView || (isServer && m.ownerUserId !== myUid);
      if (readOnly) {
        setMode("preview");
      } else if (/^\s*#{1,3}\s+/m.test(c) && c.length > 80) {
        setMode("preview");
      } else {
        setMode("edit");
      }
    },
    [isServer, isTrashView, myUid]
  );

  const flushSave = useCallback(
    async (opts?: { silentToast?: boolean }) => {
      cancelPendingSave();
      if (uploadingRef.current) return;
      const cur = draftRef.current;
      if (!cur.id || !cur.dirty) return;
      setSaveState("saving");
      const snapshotId = cur.id;
      const snapshotRev = cur.rev;
      const payload = {
        id: cur.id,
        title: cur.title,
        content: cur.content,
        tags: cur.tags,
        expectedRev: snapshotRev,
      };
      try {
        let res: { memo?: MemoItem };
        try {
          res = await api<{ memo: MemoItem }>("/api/v1/studio/memos/v2/save", { method: "POST", body: payload });
        } catch {
          res = await api<{ memo: MemoItem }>("/api/v1/studio/memos", { method: "POST", body: payload });
        }
        if (draftRef.current.id === snapshotId) {
          draftRef.current.dirty = false;
          if (res.memo) {
            draftRef.current.rev = Number(res.memo.rev || snapshotRev + 1);
            if (res.memo.content && res.memo.content !== draftRef.current.content) {
              draftRef.current.content = res.memo.content;
              setDraftContent(res.memo.content);
            }
          }
        }
        setSaveState("saved");
        if (res.memo) {
          memosReq.setData((prev) =>
            (prev || []).map((m) => (m.id === res.memo!.id ? { ...m, ...res.memo! } : m))
          );
        }
        if (opts?.silentToast === false) toast.success("备忘录已保存");
      } catch (e) {
        setSaveState("error");
        toast.error(errMsg(e));
      }
    },
    [cancelPendingSave, memosReq]
  );

  const prevMemoIdRef = useRef("");
  useEffect(() => {
    const nextId = activeMemo?.id || "";
    if (prevMemoIdRef.current && prevMemoIdRef.current !== nextId && draftRef.current.dirty) {
      void flushSave();
    }
    prevMemoIdRef.current = nextId;
    syncDraftFromServerMemo(activeMemo);
  }, [activeMemo?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    return () => {
      cancelPendingSave();
      if (draftRef.current.dirty && draftRef.current.id && !uploadingRef.current) {
        api("/api/v1/studio/memos/v2/save", {
          method: "POST",
          body: {
            id: draftRef.current.id,
            title: draftRef.current.title,
            content: draftRef.current.content,
            tags: draftRef.current.tags,
            expectedRev: draftRef.current.rev,
          },
          skipAuthPrompt: true,
        }).catch(() => undefined);
      }
    };
  }, [cancelPendingSave]);

  useEffect(() => {
    if (!activeWin) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
        if (!isOwner || !draftRef.current.id) return;
        e.preventDefault();
        if (draftRef.current.dirty) void flushSave({ silentToast: false });
        else toast.info("当前已是最新保存状态");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [activeWin, isOwner, flushSave]);

  const scheduleAutoSave = useCallback(
    (nextTitle: string, nextTags: string[], nextContent: string) => {
      if (!activeMemo || !isOwner) return;
      draftRef.current = {
        ...draftRef.current,
        id: activeMemo.id,
        title: nextTitle,
        tags: nextTags,
        content: nextContent,
        dirty: true,
      };
      setSaveState("dirty");
      cancelPendingSave();
      saveTimerRef.current = window.setTimeout(() => {
        void flushSave();
      }, 650);
    },
    [activeMemo, isOwner, cancelPendingSave, flushSave]
  );

  const handleAddInlineTag = (rawVal: string) => {
    if (!isOwner) return;
    const parts = rawVal
      .split(/[,，\s#]+/)
      .map((x) => x.trim())
      .filter(Boolean);
    if (!parts.length) {
      setTagInputDraft("");
      return;
    }
    const next = Array.from(new Set([...draftTagsList, ...parts]));
    setDraftTagsList(next);
    setTagInputDraft("");
    scheduleAutoSave(draftTitle, next, draftContent);
  };

  const handleRemoveInlineTag = (target: string) => {
    if (!isOwner) return;
    const next = draftTagsList.filter((t) => t !== target);
    setDraftTagsList(next);
    scheduleAutoSave(draftTitle, next, draftContent);
  };

  async function handleCreateMemo() {
    if (draftRef.current.dirty) await flushSave();
    setCreating(true);
    try {
      const res = await api<{ memo: MemoItem }>("/api/v1/studio/memos", {
        method: "POST",
        body: { title: "新建备忘笔记", content: "", tags: ["随手记"] },
      });
      if (scope === "trash") setScope("all");
      await memosReq.reload({ silent: true });
      if (res.memo?.id) {
        setActiveId(res.memo.id);
        setMode("edit");
      }
      toast.success("已新建备忘录");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  }

  async function handleTogglePin() {
    if (!activeMemo || !isOwner) return;
    if (draftRef.current.dirty) await flushSave();
    try {
      await api("/api/v1/studio/memos/v2/save", {
        method: "POST",
        body: {
          id: activeMemo.id,
          title: draftTitle,
          content: draftContent,
          tags: draftTagsList,
          pinned: !activeMemo.pinned,
          expectedRev: draftRef.current.rev,
        },
      });
      await memosReq.reload({ silent: true });
      toast.success(activeMemo.pinned ? "已取消置顶" : "已置顶该备忘录");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleToggleShare(shared: boolean) {
    if (!activeMemo || !isOwner) return;
    if (draftRef.current.dirty) await flushSave();
    try {
      await api("/api/v1/studio/memos/share", {
        method: "POST",
        body: {
          memoId: activeMemo.id,
          shared,
          shareNote: shared ? "团队协作共享" : "",
        },
      });
      await memosReq.reload({ silent: true });
      toast.success(shared ? "已开启团队共享可见" : "已切换为仅自己私有可见");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleSoftDelete() {
    if (!activeMemo || !isOwner) return;
    const ok = await confirm({
      title: "移入回收站？",
      message: `「${activeMemo.title || "未命名笔记"}」及其附件将移入回收站，可随时还原。`,
      confirmText: "移入回收站",
      danger: true,
    });
    if (!ok) return;
    try {
      cancelPendingSave();
      draftRef.current.dirty = false;
      await api("/api/v1/studio/memos/v2/trash", {
        method: "POST",
        body: { memoId: activeMemo.id },
      });
      setActiveId("");
      await memosReq.reload({ silent: true });
      toast.success("已移入回收站");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleRestoreFromTrash(memoId: string) {
    try {
      await api("/api/v1/studio/memos/v2/restore", { method: "POST", body: { memoId } });
      toast.success("备忘录已从回收站还原");
      await memosReq.reload({ silent: true });
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleEmptyTrash() {
    const ok = await confirm({
      title: "彻底清空回收站？",
      message: "回收站内所有已删除备忘录及其附件将被永久清除，无法找回。",
      confirmText: "彻底清空",
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await api<{ purged: number }>("/api/v1/studio/memos/v2/empty-trash", { method: "POST", body: {} });
      setActiveId("");
      await memosReq.reload({ silent: true });
      toast.success(`已彻底清空回收站（共 ${res.purged || 0} 条）`);
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleExportMemo(format: "txt" | "docx" | "pdf") {
    if (!activeMemo) return;
    if (draftRef.current.dirty) await flushSave();
    setExportingFmt(format);
    try {
      await downloadFile(
        `/api/v1/studio/memos/v2/export${qs({ id: activeMemo.id, format })}`,
        `${activeMemo.title || "备忘录"}.${format}`
      );
      toast.success(`备忘录已导出为 .${format.toUpperCase()}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingFmt("");
    }
  }

  const handleUploadFile = useCallback(
    async (file: File | Blob, fallbackName?: string) => {
      if (!activeMemo || !isOwner) return;
      cancelPendingSave();
      if (draftRef.current.dirty) {
        await flushSave();
      }
      const name = ("name" in file && file.name) || fallbackName || `paste_${Date.now()}.png`;
      uploadingRef.current = true;
      setUploading(true);
      try {
        const res = await uploadForm<{ attachment?: MemoAttachment; memo?: MemoItem }>(
          "/api/v1/studio/memos/v2/upload",
          { memoId: activeMemo.id },
          file,
          name
        );
        if (res.memo) {
          cancelPendingSave();
          const latest = res.memo;
          const t = latest.title || "";
          const tg = (latest.tags || []).filter(Boolean);
          const c = latest.content || "";
          const rev = Number(latest.rev || 0);
          setDraftTitle(t);
          setDraftTagsList(tg);
          setDraftContent(c);
          setSaveState("saved");
          draftRef.current = { id: latest.id, title: t, tags: tg, content: c, rev, dirty: false };
          memosReq.setData((prev) => (prev || []).map((m) => (m.id === latest.id ? latest : m)));
        } else {
          await memosReq.reload({ silent: true });
        }
        toast.success(`附件「${name}」已上传入库`);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        uploadingRef.current = false;
        setUploading(false);
      }
    },
    [activeMemo, isOwner, cancelPendingSave, flushSave, memosReq]
  );

  const [pickFile, fileInputNode] = useFilePicker(
    (files) => {
      if (files[0]) void handleUploadFile(files[0]);
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp,.bmp,.pdf,.docx,.xlsx,.pptx,.zip,.txt,.md,.csv,.mp3,.wav,.mp4" }
  );

  function insertFormat(prefix: string, suffix = "", placeholder = "") {
    if (!isOwner) return;
    if (mode === "preview") setMode("edit");
    const el = textareaRef.current;
    const cur = draftContent;
    if (!el) {
      const next = cur + (cur.endsWith("\n") || !cur ? "" : "\n") + prefix + placeholder + suffix;
      setDraftContent(next);
      scheduleAutoSave(draftTitle, draftTagsList, next);
      return;
    }
    const start = el.selectionStart;
    const end = el.selectionEnd;
    const selected = cur.slice(start, end) || placeholder;
    const next = cur.slice(0, start) + prefix + selected + suffix + cur.slice(end);
    setDraftContent(next);
    scheduleAutoSave(draftTitle, draftTagsList, next);
    requestAnimationFrame(() => {
      el.focus();
      const posStart = start + prefix.length;
      el.setSelectionRange(posStart, posStart + selected.length);
    });
  }

  const attCount = activeMemo?.attachments?.length || 0;

  return (
    <Page width="full" className={s.memoPage}>
      {fileInputNode}

      <div className={s.studioShell}>
        {/* ================================================================
            左侧紧凑笔记栏 (304px)
           ================================================================ */}
        <aside className={s.sidebar}>
          <div className={s.sidebarHead}>
            <div className={s.sidebarBrand}>
              <NotebookPen size={16} style={{ color: "var(--accent-text)" }} />
              <span>备忘录</span>
              <span className={s.sidebarCount}>{memos.length}</span>
            </div>
            <div className="hh-row hh-gap-1">
              <IconButton size="sm" label="刷新列表" onClick={() => memosReq.reload()}>
                <RefreshCw size={13} />
              </IconButton>
              {isTrashView && memos.length > 0 ? (
                <Button size="sm" variant="danger-ghost" icon={<Trash2 size={13} />} onClick={handleEmptyTrash}>
                  清空
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Plus size={14} />}
                  loading={creating}
                  onClick={handleCreateMemo}
                >
                  新建备忘
                </Button>
              )}
            </div>
          </div>

          <div className={s.sidebarControls}>
            <SearchInput
              size="sm"
              value={query}
              onChange={setQuery}
              placeholder="搜索笔记标题或正文…"
            />

            <div className={s.scopeTabs} role="tablist" aria-label="笔记范围切换">
              {SCOPE_TABS.map((tab) => (
                <button
                  key={tab.value}
                  type="button"
                  role="tab"
                  aria-selected={scope === tab.value}
                  className={clsx(s.scopeTab, scope === tab.value && s.scopeTabActive)}
                  onClick={() => setScope(tab.value)}
                >
                  {tab.label}
                </button>
              ))}
            </div>

            {!isTrashView && allTags.length > 0 && (
              <div className={s.filterRow}>
                <Select
                  size="sm"
                  value={tagFilter}
                  onChange={(e) => setTagFilter(e.target.value)}
                  placeholder="全部标签筛选"
                  options={allTags.map((t) => ({ value: t, label: `# ${t}` }))}
                />
              </div>
            )}
          </div>

          <div className={s.noteList}>
            {memosReq.loading && !memosReq.data ? (
              <div style={{ padding: 12 }}>
                <LoadingBlock rows={5} />
              </div>
            ) : memosReq.error ? (
              <div style={{ padding: 12 }}>
                <ErrorState error={memosReq.error} onRetry={() => memosReq.reload()} />
              </div>
            ) : memos.length === 0 ? (
              <EmptyState
                cat
                compact
                title={isTrashView ? "回收站为空" : "暂无备忘笔记"}
                description={isTrashView ? "删除的笔记会暂存于此" : "点击右上角「+ 新建备忘」开始记录"}
              />
            ) : (
              memos.map((m) => {
                const selected = m.id === activeId;
                const mAtts = m.attachments?.length || 0;
                const previewLine = stripMarkdownToPreview(m.content);
                return (
                  <div
                    key={m.id}
                    className={clsx(s.noteCard, selected && s.noteCardActive)}
                    onClick={() => setActiveId(m.id)}
                  >
                    <div className={s.noteCardTop}>
                      <div className={s.noteCardTitle}>
                        {m.pinned && !isTrashView && <Pin className={s.pinIcon} />}
                        <span className="hh-ellipsis">{m.title || "未命名笔记"}</span>
                      </div>
                      {isTrashView ? (
                        <Button
                          size="sm"
                          variant="soft"
                          icon={<RotateCcw size={11} />}
                          onClick={(e) => {
                            e.stopPropagation();
                            void handleRestoreFromTrash(m.id);
                          }}
                        >
                          还原
                        </Button>
                      ) : (
                        <Badge tone={m.shared ? "success" : "neutral"}>
                          {m.shared ? "团队" : "私有"}
                        </Badge>
                      )}
                    </div>

                    <div className={s.notePreviewLine}>{previewLine}</div>

                    <div className={s.noteCardFoot}>
                      <div className={s.noteCardTags}>
                        {(m.tags || []).slice(0, 2).map((t) => (
                          <span key={t} className={s.miniTagPill}>
                            #{t}
                          </span>
                        ))}
                        {mAtts > 0 && (
                          <span className="hh-row hh-gap-1">
                            <Paperclip size={10} />
                            {mAtts}
                          </span>
                        )}
                      </div>
                      <span>{fmtRelative(isTrashView ? m.deletedAt || m.updatedAt : m.updatedAt)}</span>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </aside>

        {/* ================================================================
            右侧无干扰暖白纸面编辑器
           ================================================================ */}
        <section
          className={clsx(s.paperPane, dragOver && isOwner && s.dropActive)}
          onDragOver={(e) => {
            if (!isOwner) return;
            e.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragOver(false);
            if (!isOwner) return;
            const f = e.dataTransfer.files?.[0];
            if (f) void handleUploadFile(f);
          }}
        >
          {!activeMemo ? (
            <div className={s.emptyPane}>
              <EmptyState
                cat
                title={isTrashView ? "选择左侧笔记预览或一键还原" : "选择或新建一篇备忘笔记"}
                description="支持 Ctrl+V 直接粘贴截图、拖拽挂载附件与导出 TXT / DOCX / PDF"
                action={
                  !isTrashView ? (
                    <Button variant="primary" icon={<Plus size={14} />} onClick={handleCreateMemo}>
                      新建备忘
                    </Button>
                  ) : undefined
                }
              />
            </div>
          ) : (
            <>
              {/* 单行精简排版与导出工具栏 */}
              <header className={s.topBar}>
                <div className={s.topBarLeft}>
                  <Segmented<EditorMode>
                    value={mode}
                    onChange={setMode}
                    items={[
                      { value: "edit", label: "编辑", icon: <PenLine size={12} /> },
                      { value: "preview", label: "阅读预览", icon: <Eye size={12} /> },
                    ]}
                  />

                  {mode === "edit" && isOwner && (
                    <>
                      <span className={s.barDivider} />
                      <div className={s.formatIcons}>
                        <IconButton size="sm" label="小节标题" onClick={() => insertFormat("## ", "", "小节标题")}>
                          <Heading2 size={14} />
                        </IconButton>
                        <IconButton size="sm" label="加粗" onClick={() => insertFormat("**", "**", "重点文字")}>
                          <Bold size={14} />
                        </IconButton>
                        <IconButton size="sm" label="斜体" onClick={() => insertFormat("*", "*", "强调")}>
                          <Italic size={14} />
                        </IconButton>
                        <IconButton size="sm" label="列表" onClick={() => insertFormat("- ", "", "列表项")}>
                          <List size={14} />
                        </IconButton>
                        <IconButton size="sm" label="待办清单" onClick={() => insertFormat("- [ ] ", "", "待办事项")}>
                          <CheckSquare size={14} />
                        </IconButton>
                        <IconButton size="sm" label="引用" onClick={() => insertFormat("> ", "", "引用内容")}>
                          <Quote size={14} />
                        </IconButton>
                        <IconButton size="sm" label="代码" onClick={() => insertFormat("`", "`", "code")}>
                          <Code size={14} />
                        </IconButton>
                      </div>
                    </>
                  )}

                  {!isOwner && !isTrashView && (
                    <Badge tone="info" icon={<Globe size={11} />}>
                      团队共享 · {activeMemo.ownerName}
                    </Badge>
                  )}
                </div>

                <div className={s.topBarRight}>
                  {isOwner && (
                    <span className={s.autoSaveIndicator}>
                      {saveState === "saving" ? (
                        <>
                          <Clock size={11} /> 保存中…
                        </>
                      ) : saveState === "dirty" ? (
                        <>
                          <Clock size={11} /> 待自动保存
                        </>
                      ) : saveState === "error" ? (
                        <span className="hh-danger">保存失败</span>
                      ) : (
                        <>
                          <Check size={11} /> 已自动保存
                        </>
                      )}
                    </span>
                  )}

                  {isTrashView ? (
                    <Button
                      size="sm"
                      variant="primary"
                      icon={<RotateCcw size={13} />}
                      onClick={() => void handleRestoreFromTrash(activeMemo.id)}
                    >
                      还原笔记
                    </Button>
                  ) : (
                    <>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Paperclip size={13} />}
                        loading={uploading}
                        onClick={() => setAttDrawerOpen(true)}
                      >
                        附件{attCount > 0 ? ` (${attCount})` : ""}
                      </Button>

                      {isOwner && (
                        <>
                          <Button
                            size="sm"
                            variant={activeMemo.shared ? "soft" : "ghost"}
                            icon={activeMemo.shared ? <Globe size={13} /> : <Lock size={13} />}
                            onClick={() => void handleToggleShare(!activeMemo.shared)}
                          >
                            {activeMemo.shared ? "团队可见" : "仅自己"}
                          </Button>
                          <IconButton
                            size="sm"
                            label={activeMemo.pinned ? "取消置顶" : "置顶笔记"}
                            active={activeMemo.pinned}
                            onClick={handleTogglePin}
                          >
                            {activeMemo.pinned ? <PinOff size={14} /> : <Pin size={14} />}
                          </IconButton>
                        </>
                      )}

                      <Menu
                        width={168}
                        trigger={
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Download size={13} />}
                            iconRight={<ChevronDown size={12} />}
                            loading={Boolean(exportingFmt)}
                          >
                            导出
                          </Button>
                        }
                        items={[
                          {
                            key: "txt",
                            label: "导出为纯文本 (.TXT)",
                            onSelect: () => void handleExportMemo("txt"),
                          },
                          {
                            key: "docx",
                            label: "导出为 Word (.DOCX)",
                            onSelect: () => void handleExportMemo("docx"),
                          },
                          {
                            key: "pdf",
                            label: "导出为排版文档 (.PDF)",
                            onSelect: () => void handleExportMemo("pdf"),
                          },
                        ]}
                      />

                      {isOwner && (
                        <IconButton size="sm" label="移入回收站" onClick={handleSoftDelete}>
                          <Trash2 size={14} />
                        </IconButton>
                      )}
                    </>
                  )}
                </div>
              </header>

              {/* 纸面主体书写与阅读区 */}
              <div className={s.paperScroll}>
                <input
                  className={s.paperTitleInput}
                  value={draftTitle}
                  readOnly={!isOwner}
                  placeholder="无标题备忘…"
                  onChange={(e) => {
                    const v = e.target.value;
                    setDraftTitle(v);
                    scheduleAutoSave(v, draftTagsList, draftContent);
                  }}
                />

                {/* 行内胶囊标签栏 */}
                <div className={s.inlineTagBar}>
                  <Hash size={13} style={{ color: "var(--text-3)" }} />
                  {draftTagsList.map((tag) => (
                    <Tag key={tag} onRemove={isOwner ? () => handleRemoveInlineTag(tag) : undefined}>
                      {tag}
                    </Tag>
                  ))}
                  {isOwner && (
                    <input
                      className={s.inlineTagInput}
                      value={tagInputDraft}
                      placeholder={draftTagsList.length ? "+ 添加标签…" : "输入标签按回车添加…"}
                      onChange={(e) => setTagInputDraft(e.target.value)}
                      onBlur={() => {
                        if (tagInputDraft.trim()) handleAddInlineTag(tagInputDraft);
                      }}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === "," || e.key === "，") {
                          e.preventDefault();
                          handleAddInlineTag(tagInputDraft);
                        } else if (e.key === "Backspace" && !tagInputDraft && draftTagsList.length > 0) {
                          handleRemoveInlineTag(draftTagsList[draftTagsList.length - 1]);
                        }
                      }}
                    />
                  )}
                </div>

                {/* 正文编辑或阅读预览 */}
                {mode === "edit" ? (
                  <textarea
                    ref={textareaRef}
                    className={s.paperTextarea}
                    value={draftContent}
                    readOnly={!isOwner}
                    placeholder="开始记录灵感、审片要点或拆解笔记…（支持 Ctrl+V 直接粘贴截图，或拖入附件）"
                    onChange={(e) => {
                      const v = e.target.value;
                      setDraftContent(v);
                      scheduleAutoSave(draftTitle, draftTagsList, v);
                    }}
                    onPaste={(ev) => {
                      if (!isOwner) return;
                      const items = ev.clipboardData?.items;
                      if (!items) return;
                      for (const it of Array.from(items)) {
                        if (it.type && it.type.startsWith("image/")) {
                          const blob = it.getAsFile();
                          if (blob) {
                            ev.preventDefault();
                            void handleUploadFile(blob, `paste_${Date.now()}.png`);
                            return;
                          }
                        }
                      }
                    }}
                  />
                ) : (
                  <MemoMarkdownPreview
                    content={draftContent}
                    attachments={activeMemo.attachments}
                    onOpenAttachment={setPreviewAtt}
                  />
                )}

                {/* 底部轻量附件缩略条（有附件时直观展示） */}
                {attCount > 0 && (
                  <div className={s.attStrip}>
                    <div className="hh-between hh-row">
                      <span className="hh-xs hh-muted">已附带 {attCount} 个文件（点击即可放大或在线预览 PDF）</span>
                      {isOwner && (
                        <Button size="sm" variant="ghost" icon={<Upload size={12} />} loading={uploading} onClick={pickFile}>
                          继续添加
                        </Button>
                      )}
                    </div>
                    <div className={s.attGrid}>
                      {activeMemo.attachments!.map((att) =>
                        att.kind === "image" ? (
                          <button
                            key={att.fileId}
                            type="button"
                            className={s.imgCard}
                            onClick={() => setPreviewAtt(att)}
                          >
                            <img
                              className={s.imgThumb}
                              src={authMediaUrl(att.url)}
                              alt={att.originalName}
                              loading="lazy"
                            />
                            <span className="hh-xs hh-ellipsis" title={att.originalName}>
                              {att.originalName}
                            </span>
                          </button>
                        ) : (
                          <button
                            key={att.fileId}
                            type="button"
                            className={s.pdfCard}
                            onClick={() => {
                              if (att.kind === "pdf") setPreviewAtt(att);
                              else window.open(authMediaUrl(att.url), "_blank", "noopener");
                            }}
                          >
                            <FileText />
                            <div style={{ minWidth: 0, textAlign: "left" }}>
                              <div className="hh-small hh-strong hh-ellipsis">{att.originalName}</div>
                              <div className="hh-xs hh-subtle">
                                {att.kind === "pdf" ? "PDF 在线预览" : "附件"} · {fmtBytes(att.sizeBytes)}
                              </div>
                            </div>
                          </button>
                        )
                      )}
                    </div>
                  </div>
                )}
              </div>
            </>
          )}
        </section>
      </div>

      {/* 附件管理侧拉抽屉 */}
      <Sheet
        open={attDrawerOpen}
        onClose={() => setAttDrawerOpen(false)}
        title={`笔记附件 (${attCount})`}
        width={380}
        actions={
          isOwner ? (
            <Button size="sm" variant="primary" icon={<Upload size={13} />} loading={uploading} onClick={pickFile}>
              上传附件
            </Button>
          ) : undefined
        }
      >
        <div className="hh-col hh-gap-3">
          <div className="hh-xs hh-muted">
            支持图片、PDF、Office 文档与音视频附件（单文件最高 100MB），在编辑区按 Ctrl+V 也可直接粘贴剪贴板截图。
          </div>
          {attCount === 0 ? (
            <EmptyState
              compact
              icon={<Paperclip />}
              title="暂无挂载附件"
              description={isOwner ? "点击右上角「上传附件」或把文件拖入纸面编辑区" : "该共享笔记未包含附件"}
              action={
                isOwner ? (
                  <Button size="sm" variant="soft" icon={<Upload size={13} />} loading={uploading} onClick={pickFile}>
                    选择文件上传
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <div className="hh-col hh-gap-2">
              {activeMemo?.attachments?.map((att) => (
                <button
                  key={att.fileId}
                  type="button"
                  className={s.pdfCard}
                  style={{ maxWidth: "100%", width: "100%" }}
                  onClick={() => {
                    if (att.kind === "image" || att.kind === "pdf") setPreviewAtt(att);
                    else window.open(authMediaUrl(att.url), "_blank", "noopener");
                  }}
                >
                  <FileText />
                  <div style={{ minWidth: 0, flex: 1, textAlign: "left" }}>
                    <div className="hh-small hh-strong hh-ellipsis">{att.originalName}</div>
                    <div className="hh-xs hh-subtle">
                      {att.kind.toUpperCase()} · {fmtBytes(att.sizeBytes)}
                    </div>
                  </div>
                </button>
              ))}
            </div>
          )}
        </div>
      </Sheet>

      {/* 图片大图 / PDF 在线预览弹窗 */}
      <Dialog
        open={Boolean(previewAtt)}
        onClose={() => setPreviewAtt(null)}
        title={previewAtt?.originalName || "附件预览"}
        description={
          previewAtt
            ? `${previewAtt.kind === "pdf" ? "PDF 在线预览" : "图片附件"} · ${fmtBytes(previewAtt.sizeBytes)}`
            : undefined
        }
        size={previewAtt?.kind === "pdf" ? "xl" : "lg"}
        footer={
          previewAtt ? (
            <>
              <Button
                icon={<ExternalLink />}
                onClick={() => window.open(authMediaUrl(previewAtt.url), "_blank", "noopener")}
              >
                新窗口打开
              </Button>
              <Button variant="primary" onClick={() => setPreviewAtt(null)}>
                关闭
              </Button>
            </>
          ) : undefined
        }
      >
        {previewAtt?.kind === "image" ? (
          <img className={s.lightboxImg} src={authMediaUrl(previewAtt.url)} alt={previewAtt.originalName} />
        ) : previewAtt ? (
          <iframe className={s.pdfFrame} src={authMediaUrl(previewAtt.url)} title={previewAtt.originalName} />
        ) : null}
      </Dialog>
    </Page>
  );
}
