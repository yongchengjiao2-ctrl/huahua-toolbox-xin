import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Bold,
  Check,
  CheckSquare,
  Clock,
  Code,
  ExternalLink,
  Eye,
  FileText,
  Globe,
  Heading2,
  Italic,
  List,
  Lock,
  Paperclip,
  PenLine,
  Pin,
  PinOff,
  Plus,
  Quote,
  RefreshCw,
  Trash2,
  Undo2,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { authMediaUrl, effectiveUserId } from "@/core/conn";
import { clsx, fmtBytes } from "@/core/format";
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
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  SearchInput,
  Segmented,
  Select,
  Textarea,
  Toolbar,
  confirm,
  toast,
  useFilePicker,
} from "@/ui";
import { fmtLocal, uploadForm } from "./shared";
import ws from "./ws.module.css";
import s from "./PersonalMemo.module.css";

interface MemoAttachment {
  fileId: string;
  memoId: string;
  originalName: string;
  contentType: string;
  kind: "image" | "pdf" | string;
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
  tags?: string[];
  pinned: boolean;
  shared: boolean;
  shareNote?: string;
  attachments?: MemoAttachment[];
  createdAt: string;
  updatedAt: string;
}

type MemoScope = "all" | "mine" | "team";
type SaveState = "saved" | "dirty" | "saving" | "error";

/** 安全渲染轻量 Markdown 行内样式（无 innerHTML） */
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

function MemoMarkdownPreview({ content }: { content: string }) {
  const lines = content.split("\n");
  if (!content.trim()) {
    return (
      <div className={s.preview}>
        <span className="hh-subtle">暂无正文内容，切回「编辑」模式开始记录…</span>
      </div>
    );
  }
  return (
    <div className={s.preview}>
      {lines.map((raw, idx) => {
        const line = raw.trimEnd();
        if (!line.trim()) return <div key={idx} style={{ height: 4 }} />;
        if (/^---+$/.test(line.trim())) return <hr key={idx} />;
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

export default function PersonalMemo({ tool }: ToolPageProps) {
  const activeWin = useIsActiveWindow();
  const isServer = useSession((st) => st.health?.mode === "server");
  const myUid = effectiveUserId();

  const [scope, setScope] = useState<MemoScope>("all");
  const [tagFilter, setTagFilter] = useState("");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebounced(query, 280);

  const [activeId, setActiveId] = useState("");
  const [mode, setMode] = useState<"edit" | "preview">("edit");
  const [creating, setCreating] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const [previewAtt, setPreviewAtt] = useState<MemoAttachment | null>(null);

  // 编辑草稿状态
  const [draftTitle, setDraftTitle] = useState("");
  const [draftTags, setDraftTags] = useState("");
  const [draftContent, setDraftContent] = useState("");
  const [saveState, setSaveState] = useState<SaveState>("saved");

  const saveTimerRef = useRef<number | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const draftRef = useRef({ id: "", title: "", tags: "", content: "", dirty: false });

  const memosReq = useAsync(async () => {
    const res = await api<{ memos: MemoItem[] }>(
      `/api/v1/studio/memos${qs({ scope, tag: tagFilter, q: debouncedQuery })}`
    );
    return res.memos || [];
  }, [scope, tagFilter, debouncedQuery]);

  const memos = memosReq.data || [];

  // 选中第一条或维持当前选中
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
  const isOwner = Boolean(activeMemo && (!isServer || activeMemo.ownerUserId === myUid));

  const allTags = useMemo(() => {
    const set = new Set<string>();
    for (const m of memos) for (const t of m.tags || []) if (t) set.add(t);
    if (tagFilter) set.add(tagFilter);
    return Array.from(set);
  }, [memos, tagFilter]);

  const parseTags = (raw: string) =>
    raw
      .split(/[,，]/)
      .map((x) => x.trim())
      .filter(Boolean);

  const flushSave = useCallback(
    async (opts?: { silentToast?: boolean }) => {
      if (saveTimerRef.current) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
      }
      const cur = draftRef.current;
      if (!cur.id || !cur.dirty) return;
      setSaveState("saving");
      try {
        const res = await api<{ memo: MemoItem }>("/api/v1/studio/memos", {
          method: "POST",
          body: {
            id: cur.id,
            title: cur.title,
            content: cur.content,
            tags: parseTags(cur.tags),
          },
        });
        cur.dirty = false;
        setSaveState("saved");
        if (res.memo) {
          memosReq.setData((prev) =>
            (prev || []).map((m) => (m.id === res.memo.id ? { ...m, ...res.memo } : m))
          );
        }
        if (opts?.silentToast === false) toast.success("备忘录已保存");
      } catch (e) {
        setSaveState("error");
        toast.error(errMsg(e));
      }
    },
    [memosReq]
  );

  // 切换选中备忘录时同步草稿（若上一条未保存则先落盘）
  const prevMemoIdRef = useRef("");
  useEffect(() => {
    const nextId = activeMemo?.id || "";
    if (prevMemoIdRef.current && prevMemoIdRef.current !== nextId && draftRef.current.dirty) {
      void flushSave();
    }
    prevMemoIdRef.current = nextId;
    if (activeMemo) {
      const t = activeMemo.title || "";
      const tg = (activeMemo.tags || []).join(", ");
      const c = activeMemo.content || "";
      setDraftTitle(t);
      setDraftTags(tg);
      setDraftContent(c);
      setSaveState("saved");
      draftRef.current = { id: activeMemo.id, title: t, tags: tg, content: c, dirty: false };
    } else {
      setDraftTitle("");
      setDraftTags("");
      setDraftContent("");
      setSaveState("saved");
      draftRef.current = { id: "", title: "", tags: "", content: "", dirty: false };
    }
  }, [activeMemo?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // 离开页面时清理定时器并保存未落盘内容
  useEffect(() => {
    return () => {
      if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
      if (draftRef.current.dirty && draftRef.current.id) {
        api("/api/v1/studio/memos", {
          method: "POST",
          body: {
            id: draftRef.current.id,
            title: draftRef.current.title,
            content: draftRef.current.content,
            tags: parseTags(draftRef.current.tags),
          },
          skipAuthPrompt: true,
        }).catch(() => undefined);
      }
    };
  }, []);

  // 激活窗口下支持 Ctrl+S 立即保存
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
    (nextTitle: string, nextTags: string, nextContent: string) => {
      if (!activeMemo || !isOwner) return;
      draftRef.current = {
        id: activeMemo.id,
        title: nextTitle,
        tags: nextTags,
        content: nextContent,
        dirty: true,
      };
      setSaveState("dirty");
      if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = window.setTimeout(() => {
        void flushSave();
      }, 650);
    },
    [activeMemo, isOwner, flushSave]
  );

  async function handleCreateMemo() {
    if (draftRef.current.dirty) await flushSave();
    setCreating(true);
    try {
      const res = await api<{ memo: MemoItem }>("/api/v1/studio/memos", {
        method: "POST",
        body: { title: "新建备忘笔记", content: "", tags: ["随手记"] },
      });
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
      await api("/api/v1/studio/memos", {
        method: "POST",
        body: {
          id: activeMemo.id,
          title: draftTitle,
          content: draftContent,
          tags: parseTags(draftTags),
          pinned: !activeMemo.pinned,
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
      toast.success(shared ? "已共享到团队备忘录" : "已撤回共享，恢复为仅本人可见");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  async function handleDelete() {
    if (!activeMemo || !isOwner) return;
    const ok = await confirm({
      title: "删除这条备忘录？",
      message: `将永久删除「${activeMemo.title}」及其挂载附件，不可恢复。`,
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    try {
      if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
      draftRef.current.dirty = false;
      await api("/api/v1/studio/memos/delete", {
        method: "POST",
        body: { memoId: activeMemo.id },
      });
      setActiveId("");
      await memosReq.reload({ silent: true });
      toast.success("备忘录已删除");
    } catch (e) {
      toast.error(errMsg(e));
    }
  }

  const handleUploadFile = useCallback(
    async (file: File | Blob, fallbackName?: string) => {
      if (!activeMemo || !isOwner) return;
      if (draftRef.current.dirty) await flushSave();
      const name = ("name" in file && file.name) || fallbackName || `paste_${Date.now()}.png`;
      setUploading(true);
      try {
        const res = await uploadForm<{ attachment?: MemoAttachment; memo?: MemoItem }>(
          "/api/v1/studio/memos/upload",
          { memoId: activeMemo.id },
          file,
          name
        );
        if (res.memo) {
          memosReq.setData((prev) => (prev || []).map((m) => (m.id === res.memo!.id ? res.memo! : m)));
        } else {
          await memosReq.reload({ silent: true });
        }
        toast.success("附件安全核验通过并已挂载");
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    [activeMemo, isOwner, flushSave, memosReq]
  );

  const [pickFile, fileInputNode] = useFilePicker(
    (files) => {
      if (files[0]) void handleUploadFile(files[0]);
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp,.bmp,.pdf" }
  );

  /** 在光标处插入富文本 Markdown 语法 */
  function insertFormat(prefix: string, suffix = "", placeholder = "") {
    if (!isOwner) return;
    const el = textareaRef.current;
    const cur = draftContent;
    if (!el) {
      const next = cur + (cur.endsWith("\n") || !cur ? "" : "\n") + prefix + placeholder + suffix;
      setDraftContent(next);
      scheduleAutoSave(draftTitle, draftTags, next);
      return;
    }
    const start = el.selectionStart;
    const end = el.selectionEnd;
    const selected = cur.slice(start, end) || placeholder;
    const next = cur.slice(0, start) + prefix + selected + suffix + cur.slice(end);
    setDraftContent(next);
    scheduleAutoSave(draftTitle, draftTags, next);
    requestAnimationFrame(() => {
      el.focus();
      const posStart = start + prefix.length;
      el.setSelectionRange(posStart, posStart + selected.length);
    });
  }

  return (
    <Page className={ws.cq}>
      {fileInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="私有笔记自动保存，支持 Markdown 富文本排版、剪贴板贴图、PDF 在线预览与一键团队共享"
        actions={
          <>
            <Button icon={<RefreshCw />} onClick={() => memosReq.reload()}>
              刷新
            </Button>
            <Button variant="primary" icon={<Plus />} loading={creating} onClick={handleCreateMemo}>
              新建备忘录
            </Button>
          </>
        }
      />

      <Toolbar style={{ marginBottom: 16 }}>
        <Segmented<MemoScope>
          value={scope}
          onChange={setScope}
          items={[
            { value: "all", label: "全部可见" },
            { value: "mine", label: "我的私有", icon: <Lock size={13} /> },
            { value: "team", label: "团队共享", icon: <Globe size={13} /> },
          ]}
        />
        <Select
          size="sm"
          style={{ width: 140 }}
          value={tagFilter}
          onChange={(e) => setTagFilter(e.target.value)}
          placeholder="全部标签"
          options={allTags.map((t) => ({ value: t, label: `#${t}` }))}
        />
        <SearchInput
          size="sm"
          style={{ width: 220 }}
          value={query}
          onChange={setQuery}
          placeholder="搜索标题或正文…"
        />
        <Toolbar.Spacer />
        <span className="hh-xs hh-subtle">共 {memos.length} 篇</span>
      </Toolbar>

      <div className={ws.split}>
        {/* 左侧列表 */}
        <Panel title="笔记列表" flush>
          {memosReq.loading && !memosReq.data ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={5} />
            </div>
          ) : memosReq.error ? (
            <div style={{ padding: 16 }}>
              <ErrorState error={memosReq.error} onRetry={() => memosReq.reload()} />
            </div>
          ) : memos.length === 0 ? (
            <EmptyState
              cat
              compact
              title="还没有匹配的备忘录"
              description="点击右上角「新建备忘录」开始随手记"
            />
          ) : (
            <div className={ws.list}>
              {memos.map((m) => {
                const selected = m.id === activeId;
                const attCount = m.attachments?.length || 0;
                return (
                  <div
                    key={m.id}
                    className={clsx(ws.item, selected && ws.itemActive)}
                    onClick={() => setActiveId(m.id)}
                  >
                    <div className="hh-between hh-row hh-gap-2">
                      <div className={ws.itemTitle}>
                        {m.pinned && <Pin className={ws.pinIcon} />}
                        <span className="hh-ellipsis">{m.title || "未命名笔记"}</span>
                      </div>
                      <Badge tone={m.shared ? "success" : "neutral"}>{m.shared ? "共享" : "私有"}</Badge>
                    </div>
                    <div className={ws.itemMeta}>
                      <span>{m.ownerName}</span>
                      <span>·</span>
                      <span>{fmtLocal(m.updatedAt)}</span>
                      {attCount > 0 && (
                        <>
                          <span>·</span>
                          <span className="hh-row hh-gap-1">
                            <Paperclip size={11} />
                            {attCount}
                          </span>
                        </>
                      )}
                    </div>
                    {Boolean(m.tags?.length) && (
                      <div className={ws.tagRow}>
                        {m.tags!.map((t) => (
                          <span key={t} className={ws.hashTag}>
                            #{t}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </Panel>

        {/* 右侧编辑器 */}
        <Panel>
          {!activeMemo ? (
            <EmptyState
              cat
              title="选择一篇备忘录开始阅读或编辑"
              description="支持直接 Ctrl+V 粘贴截图，所有改动自动防抖保存"
              action={
                <Button variant="primary" icon={<Plus />} onClick={handleCreateMemo}>
                  新建备忘录
                </Button>
              }
            />
          ) : (
            <div
              className={clsx(s.editorWrap, dragOver && isOwner && s.dropActive)}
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
              {/* 顶部标题与操作 */}
              <div className={ws.detailHead}>
                <input
                  className={ws.titleInput}
                  value={draftTitle}
                  readOnly={!isOwner}
                  placeholder="输入备忘录标题…"
                  onChange={(e) => {
                    const v = e.target.value;
                    setDraftTitle(v);
                    scheduleAutoSave(v, draftTags, draftContent);
                  }}
                />
                {isOwner && (
                  <span className={ws.saveState}>
                    {saveState === "saving" ? (
                      <>
                        <Clock />
                        保存中…
                      </>
                    ) : saveState === "dirty" ? (
                      <>
                        <Clock />
                        待保存…
                      </>
                    ) : saveState === "error" ? (
                      <span className="hh-danger">保存失败</span>
                    ) : (
                      <>
                        <Check />
                        已自动保存
                      </>
                    )}
                  </span>
                )}
              </div>

              {/* 工具操作栏 */}
              <div className="hh-row hh-row-wrap hh-gap-2 hh-between">
                <div className="hh-row hh-row-wrap hh-gap-2">
                  <Segmented<"edit" | "preview">
                    value={mode}
                    onChange={setMode}
                    items={[
                      { value: "edit", label: "编辑", icon: <PenLine size={13} /> },
                      { value: "preview", label: "预览", icon: <Eye size={13} /> },
                    ]}
                  />
                  {!isOwner && (
                    <Badge tone="info" icon={<Globe size={12} />}>
                      团队只读共享 · 由 {activeMemo.ownerName} 发布
                    </Badge>
                  )}
                </div>

                {isOwner && (
                  <div className="hh-row hh-row-wrap hh-gap-2">
                    <Button
                      size="sm"
                      icon={activeMemo.pinned ? <PinOff /> : <Pin />}
                      onClick={handleTogglePin}
                    >
                      {activeMemo.pinned ? "取消置顶" : "置顶"}
                    </Button>
                    {activeMemo.shared ? (
                      <Button size="sm" icon={<Undo2 />} onClick={() => handleToggleShare(false)}>
                        撤回共享
                      </Button>
                    ) : (
                      <Button size="sm" variant="soft" icon={<Globe />} onClick={() => handleToggleShare(true)}>
                        共享到团队
                      </Button>
                    )}
                    <Button size="sm" icon={<Paperclip />} loading={uploading} onClick={pickFile}>
                      贴图 / PDF
                    </Button>
                    <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={handleDelete}>
                      删除
                    </Button>
                  </div>
                )}
              </div>

              {/* 标签输入 */}
              <Input
                size="sm"
                value={draftTags}
                readOnly={!isOwner}
                placeholder="标签（用逗号分隔，如：团队规范, 分镜返修）"
                onChange={(e) => {
                  const v = e.target.value;
                  setDraftTags(v);
                  scheduleAutoSave(draftTitle, v, draftContent);
                }}
              />

              {/* 富文本快捷工具条（仅编辑模式 & 本人） */}
              {mode === "edit" && isOwner && (
                <div className={s.formatBar}>
                  <IconButton size="sm" label="二级标题" onClick={() => insertFormat("## ", "", "小节标题")}>
                    <Heading2 size={14} />
                  </IconButton>
                  <IconButton size="sm" label="加粗" onClick={() => insertFormat("**", "**", "重点文字")}>
                    <Bold size={14} />
                  </IconButton>
                  <IconButton size="sm" label="斜体" onClick={() => insertFormat("*", "*", "强调")}>
                    <Italic size={14} />
                  </IconButton>
                  <IconButton size="sm" label="无序列表" onClick={() => insertFormat("- ", "", "列表项")}>
                    <List size={14} />
                  </IconButton>
                  <IconButton size="sm" label="待办勾选框" onClick={() => insertFormat("- [ ] ", "", "待办事项")}>
                    <CheckSquare size={14} />
                  </IconButton>
                  <IconButton size="sm" label="引用块" onClick={() => insertFormat("> ", "", "引用内容")}>
                    <Quote size={14} />
                  </IconButton>
                  <IconButton size="sm" label="行内代码" onClick={() => insertFormat("`", "`", "code")}>
                    <Code size={14} />
                  </IconButton>
                  <span className="hh-grow" />
                  <span className="hh-xs hh-subtle">支持 Ctrl+V 粘贴截图 · 拖拽上传图片或 PDF · Ctrl+S 立即保存</span>
                </div>
              )}

              {/* 正文区 */}
              {mode === "edit" ? (
                <Textarea
                  ref={textareaRef}
                  className={s.textarea}
                  rows={13}
                  value={draftContent}
                  readOnly={!isOwner}
                  placeholder="支持 Markdown 语法，按 Ctrl+V 可直接粘贴剪贴板截图，或将图片/PDF 拖到此处…"
                  onChange={(e) => {
                    const v = e.target.value;
                    setDraftContent(v);
                    scheduleAutoSave(draftTitle, draftTags, v);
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
                <MemoMarkdownPreview content={draftContent} />
              )}

              {/* 附件区（贴图缩略图 + PDF 预览入口） */}
              {Boolean(activeMemo.attachments?.length) && (
                <div className={s.attSection}>
                  <div className="hh-row hh-gap-2">
                    <Paperclip size={14} className="hh-accent" />
                    <span className="hh-strong hh-small">已挂载附件（{activeMemo.attachments!.length}）</span>
                    <span className="hh-xs hh-subtle">点击图片放大查看，点击 PDF 在线预览</span>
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
                          onClick={() => setPreviewAtt(att)}
                        >
                          <FileText />
                          <div style={{ minWidth: 0, textAlign: "left" }}>
                            <div className="hh-small hh-strong hh-ellipsis">{att.originalName}</div>
                            <div className="hh-xs hh-subtle">PDF · {fmtBytes(att.sizeBytes)}</div>
                          </div>
                        </button>
                      )
                    )}
                  </div>
                </div>
              )}
            </div>
          )}
        </Panel>
      </div>

      {/* 图片大图 / PDF 在线预览弹窗 */}
      <Dialog
        open={Boolean(previewAtt)}
        onClose={() => setPreviewAtt(null)}
        title={previewAtt?.originalName || "附件预览"}
        description={previewAtt ? `${previewAtt.kind === "pdf" ? "PDF 文档" : "图片附件"} · ${fmtBytes(previewAtt.sizeBytes)}` : undefined}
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
