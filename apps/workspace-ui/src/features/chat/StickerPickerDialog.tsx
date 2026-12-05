import { useCallback, useEffect, useState } from "react";
import { FolderInput, Send, Smile, Sparkles, Trash2, Upload } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx } from "@/core/format";
import {
  Button,
  Dialog,
  EmptyState,
  LoadingBlock,
  Tabs,
  confirm,
  prompt,
  toast,
  useFilePicker,
} from "@/ui";
import { useChatStore } from "./store";
import type { StickerItem } from "./types";
import { COMMON_EMOJIS, MAX_STICKER_BYTES } from "./utils";

const STICKER_PAGE_LIMIT = 30;

export function StickerPickerDialog({
  initialTab,
  onClose,
}: {
  initialTab: "emoji" | "custom";
  onClose: () => void;
}) {
  const sendQuickText = useChatStore((s) => s.sendQuickText);
  const sendSticker = useChatStore((s) => s.sendSticker);

  const [tab, setTab] = useState<"emoji" | "custom">(initialTab);
  const [items, setItems] = useState<StickerItem[]>([]);
  const [total, setTotal] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [importing, setImporting] = useState(false);
  const [preview, setPreview] = useState<StickerItem | null>(null);

  const loadPage = useCallback(async (reset: boolean, offsetArg = 0) => {
    setLoading(true);
    try {
      const offset = reset ? 0 : offsetArg;
      const res = await api<{
        items?: any[];
        stickers?: any[];
        total?: number;
        hasMore?: boolean;
      }>(`/api/v1/chat/stickers?offset=${offset}&limit=${STICKER_PAGE_LIMIT}`);
      const mapped: StickerItem[] = (res.items || res.stickers || []).map((x) => ({
        ...x,
        label: x.name || x.label || "表情",
        builtin: Boolean(x.isBuiltin || x.builtin),
      }));
      setItems((prev) => {
        const next = reset ? mapped : [...prev, ...mapped];
        setPreview((cur) => cur || next[0] || null);
        return next;
      });
      setTotal(Number(res.total ?? mapped.length));
      setHasMore(Boolean(res.hasMore));
    } catch (e) {
      toast.error(`加载表情库失败：${errMsg(e)}`);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (tab === "custom" && items.length === 0) {
      void loadPage(true, 0);
    }
  }, [tab, items.length, loadPage]);

  const uploadStickerFile = useCallback(
    async (file: File) => {
      if (!file) return;
      if (file.size > MAX_STICKER_BYTES) {
        toast.warning("单个表情图片不能超过 20MB");
        return;
      }
      setUploading(true);
      try {
        const fd = new FormData();
        fd.append("file", file, file.name || "sticker.png");
        fd.append("label", (file.name || "自定义表情").replace(/\.[^.]+$/, "").slice(0, 20));
        const data = await api.post<{ existed?: boolean; deduplicated?: boolean }>(
          "/api/v1/chat/stickers/upload",
          fd
        );
        toast.success(
          data.existed || data.deduplicated
            ? "该表情已在您的表情库中（SHA-256 去重）"
            : "已成功添加至「我的表情」"
        );
        setPreview(null);
        await loadPage(true, 0);
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    [loadPage]
  );

  // 支持在此弹窗直接 Ctrl+V 粘贴剪贴板图片存为表情
  useEffect(() => {
    const onPaste = (ev: ClipboardEvent) => {
      const list = ev.clipboardData && ev.clipboardData.items;
      if (!list) return;
      for (const it of Array.from(list)) {
        if (it.kind === "file" && /^image\//i.test(it.type || "")) {
          const f = it.getAsFile();
          if (f) {
            ev.preventDefault();
            setTab("custom");
            void uploadStickerFile(f);
            return;
          }
        }
      }
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [uploadStickerFile]);

  const [pickSticker, stickerInputNode] = useFilePicker(
    (files) => {
      if (files[0]) void uploadStickerFile(files[0]);
    },
    { accept: ".gif,.png,.jpg,.jpeg,.bmp,.webp" }
  );

  const handleImportWechat = async () => {
    const dir = await prompt({
      title: "导入微信收藏表情",
      message: "输入本机微信表情缓存目录或本地表情包文件夹路径（留空将自动扫描默认 WeChat Files CustomEmotions 目录）：",
      placeholder: "例如 D:\\WeChat Files\\xxx\\FileStorage\\CustomEmotion（可留空）",
      confirmText: "开始扫描导入",
    });
    if (dir === null) return;
    setImporting(true);
    try {
      const res = await api.post<{ imported?: number; importedCount?: number; message?: string }>(
        "/api/v1/chat/stickers/import-wechat",
        { sourceDir: dir.trim() }
      );
      const cnt = Number(res.imported ?? res.importedCount ?? 0);
      toast.success(res.message || `扫描完成：新增导入 ${cnt} 张表情`);
      setPreview(null);
      await loadPage(true, 0);
    } catch (e) {
      toast.error(`导入提示：${errMsg(e)}`);
    } finally {
      setImporting(false);
    }
  };

  const handleDeleteSticker = async (st: StickerItem) => {
    const ok = await confirm({
      title: "删除该自定义表情？",
      message: `将从「我的表情」中移除「${st.label}」，已发送的历史消息不受影响。`,
      confirmText: "确认删除",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.post("/api/v1/chat/stickers/delete", { stickerId: st.id });
      setPreview(null);
      await loadPage(true, 0);
      toast.success("已从我的表情移除");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSendQuick = (item: string) => {
    onClose();
    void sendQuickText(item);
  };

  const handleSendSticker = (st: StickerItem) => {
    onClose();
    void sendSticker({
      code: st.code || st.id,
      url: st.url || "",
      label: st.label || "表情",
    });
  };

  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      icon={<Smile size={18} />}
      title="表情包与快捷语"
      description="单击任意表情立即独立发送，绝不清空输入框草稿或暂存附件"
      bodyClassName="hh-chat-sticker-dialog-body"
    >
      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { value: "emoji", label: "常用表情", icon: <Smile size={14} /> },
          {
            value: "custom",
            label: "我的表情",
            icon: <Sparkles size={14} />,
            count: total > 0 ? total : undefined,
          },
        ]}
      />

      {tab === "emoji" ? (
        <div className="hh-chat-emoji-grid">
          {COMMON_EMOJIS.map((item) => {
            const isPhrase = item.length >= 2 && /[\u4e00-\u9fa5]/.test(item);
            return (
              <button
                key={item}
                type="button"
                className={clsx("hh-chat-emoji-cell", isPhrase && "hh-chat-emoji-cell--phrase")}
                title="单击立即独立发送（保留输入框草稿）"
                onClick={() => handleSendQuick(item)}
              >
                {item}
              </button>
            );
          })}
        </div>
      ) : (
        <div className="hh-chat-sticker-custom">
          <div className="hh-chat-sticker-toolbar">
            <div className="hh-row hh-gap-1 hh-row-wrap">
              <Button
                size="sm"
                variant="primary"
                icon={<Upload size={13} />}
                loading={uploading}
                onClick={pickSticker}
              >
                上传表情 (≤20MB)
              </Button>
              <Button
                size="sm"
                variant="secondary"
                icon={<FolderInput size={13} />}
                loading={importing}
                onClick={() => void handleImportWechat()}
              >
                导入微信表情
              </Button>
            </div>
            <span className="hh-xs hh-subtle">
              支持在此窗口 Ctrl+V 粘贴图片存为表情 · 共 {total} 张
            </span>
          </div>

          <div className="hh-chat-sticker-split">
            <div className="hh-chat-sticker-list">
              {loading && items.length === 0 ? (
                <LoadingBlock rows={4} />
              ) : items.length === 0 ? (
                <EmptyState
                  compact
                  title="还没有表情"
                  description="上传图片或直接 Ctrl+V 粘贴剪贴板图片添加到我的表情"
                />
              ) : (
                <>
                  <div className="hh-chat-sticker-grid">
                    {items.map((st) => {
                      const active = preview && preview.id === st.id;
                      return (
                        <button
                          key={st.id}
                          type="button"
                          className={clsx("hh-chat-sticker-thumb", active && "hh-chat-sticker-thumb--active")}
                          onMouseEnter={() => setPreview(st)}
                          onFocus={() => setPreview(st)}
                          onClick={() => handleSendSticker(st)}
                          title={`单击发送「${st.label}」`}
                        >
                          {st.url ? (
                            <img loading="lazy" src={authMediaUrl(st.url)} alt={st.label} />
                          ) : (
                            <span className="hh-chat-sticker-thumb__emoji">{st.emoji || "❀"}</span>
                          )}
                          <span className="hh-chat-sticker-thumb__name hh-ellipsis">{st.label}</span>
                        </button>
                      );
                    })}
                  </div>
                  <div className="hh-chat-sticker-more">
                    {hasMore ? (
                      <Button
                        size="sm"
                        loading={loading}
                        onClick={() => void loadPage(false, items.length)}
                      >
                        加载更多（每次 {STICKER_PAGE_LIMIT} 张）
                      </Button>
                    ) : (
                      <span className="hh-xs hh-subtle">
                        已加载全部表情（{items.length}/{total}）
                      </span>
                    )}
                  </div>
                </>
              )}
            </div>

            <div className="hh-chat-sticker-preview">
              <div className="hh-xs hh-muted hh-strong">悬停预览 · 单击立即发送</div>
              <div className="hh-chat-sticker-preview__box">
                {preview ? (
                  preview.url ? (
                    <img src={authMediaUrl(preview.url)} alt={preview.label} />
                  ) : (
                    <div className="hh-col" style={{ alignItems: "center" }}>
                      <span style={{ fontSize: 54, lineHeight: 1.1 }}>{preview.emoji || "❀"}</span>
                      <span className="hh-strong">{preview.label}</span>
                    </div>
                  )
                ) : (
                  <span className="hh-xs hh-subtle">悬停左侧表情实时预览</span>
                )}
              </div>
              <div className="hh-small hh-muted hh-ellipsis" style={{ maxWidth: "100%" }}>
                {preview ? preview.label : ""}
              </div>
              <div className="hh-col" style={{ width: "100%" }}>
                <Button
                  variant="primary"
                  block
                  icon={<Send size={13} />}
                  disabled={!preview}
                  onClick={() => preview && handleSendSticker(preview)}
                >
                  发送这个表情
                </Button>
                {preview && !preview.builtin && (
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    block
                    icon={<Trash2 size={13} />}
                    onClick={() => void handleDeleteSticker(preview)}
                  >
                    删除该自定义表情
                  </Button>
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      {stickerInputNode}
    </Dialog>
  );
}
