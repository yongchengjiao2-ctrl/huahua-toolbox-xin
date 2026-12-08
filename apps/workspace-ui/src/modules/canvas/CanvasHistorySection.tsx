import { useEffect, useMemo, useState } from "react";
import {
  AudioLines,
  Clock,
  Copy,
  Download,
  FileText,
  Film,
  Image as ImageIcon,
  Maximize2,
  Trash2,
  Waypoints,
} from "lucide-react";
import { api, downloadFile, errMsg, saveBlob } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { copyText, fmtDateTime } from "@/core/format";
import {
  Badge,
  Button,
  EmptyState,
  SearchInput,
  Segmented,
  toast,
} from "@/ui";
import type {
  CanvasNode,
  CreationHistoryItem,
  MediaPreviewState,
  NodeKind,
  RoomState,
} from "./types";
import s from "./canvas.module.css";

type HistoryFilter = "all" | "image" | "video" | "text" | "audio";

interface CanvasHistorySectionProps {
  historyItems: CreationHistoryItem[];
  personalCanvases: RoomState[];
  onReuseToCanvas: (kind: NodeKind, overrides: Partial<CanvasNode>) => void;
  onPreviewMedia: (media: MediaPreviewState) => void;
  onRemoveHistoryItem: (id: string) => void;
}

export function CanvasHistorySection({
  historyItems,
  personalCanvases,
  onReuseToCanvas,
  onPreviewMedia,
  onRemoveHistoryItem,
}: CanvasHistorySectionProps) {
  const [filter, setFilter] = useState<HistoryFilter>("all");
  const [query, setQuery] = useState("");
  const [ttsHistory, setTtsHistory] = useState<CreationHistoryItem[]>([]);

  // 同时同步花花 TTS 近期合成记录，汇入创作历史统一管理
  useEffect(() => {
    api
      .get<{
        history?: Array<{
          id: string;
          character?: string;
          text?: string;
          audioUrl?: string;
          durationSec?: number;
          engineUsed?: string;
          createdAt?: string;
        }>;
      }>("/api/v1/creation/tts/voices", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
      .then((res) => {
        if (!Array.isArray(res?.history)) return;
        const mapped: CreationHistoryItem[] = res.history
          .filter((h) => Boolean(h.audioUrl))
          .map((h) => ({
            id: `tts_hist_${h.id}`,
            kind: "audio",
            nodeKind: "audio",
            title: `配音 · ${h.character || "角色台词"}`,
            prompt: h.text || "",
            mediaUrl: h.audioUrl,
            durationSec: h.durationSec,
            model: h.engineUsed || "huahua-tts",
            canvasName: "花花配音历史",
            createdAt: h.createdAt || new Date().toISOString(),
          }));
        setTtsHistory(mapped);
      })
      .catch(() => {});
  }, []);

  // 合并持久化生成历史 + 所有画布内已有产物的节点 + TTS 历史（去重）
  const mergedItems = useMemo<CreationHistoryItem[]>(() => {
    const out: CreationHistoryItem[] = [...historyItems];
    const seenKeys = new Set<string>(
      out.map((x) => `${x.mediaUrl || ""}|${x.title}|${(x.textContent || "").slice(0, 40)}`)
    );

    for (const cvs of personalCanvases) {
      for (const n of Object.values(cvs.nodes || {})) {
        if (!n.mediaUrl && !n.textContent) continue;
        const key = `${n.mediaUrl || ""}|${n.title}|${(n.textContent || "").slice(0, 40)}`;
        if (seenKeys.has(key)) continue;
        seenKeys.add(key);

        const cap: CreationHistoryItem["kind"] =
          n.kind === "video" || /\.(mp4|webm)(\?|$)/i.test(n.mediaUrl || "")
            ? "video"
            : n.kind === "audio" || /\.(wav|mp3|ogg|m4a)(\?|$)/i.test(n.mediaUrl || "")
              ? "audio"
              : n.mediaUrl
                ? "image"
                : "text";

        out.push({
          id: `cvs_${cvs.id}_${n.id}`,
          kind: cap,
          nodeKind: (n.kind as NodeKind) || "image",
          title: n.title,
          prompt: n.prompt,
          mediaUrl: n.mediaUrl,
          textContent: n.textContent,
          model: n.producedModel || n.selectedModel,
          canvasId: cvs.id,
          canvasName: cvs.name,
          createdAt: cvs.updatedAt || new Date().toISOString(),
        });
      }
    }

    for (const th of ttsHistory) {
      const key = `${th.mediaUrl || ""}|${th.title}|`;
      if (!seenKeys.has(key)) {
        seenKeys.add(key);
        out.push(th);
      }
    }

    return out.sort((a, b) => (b.createdAt || "").localeCompare(a.createdAt || ""));
  }, [historyItems, personalCanvases, ttsHistory]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return mergedItems.filter((item) => {
      if (filter !== "all" && item.kind !== filter) return false;
      if (
        q &&
        !`${item.title} ${item.prompt} ${item.textContent || ""} ${item.model || ""} ${item.canvasName || ""}`
          .toLowerCase()
          .includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [mergedItems, filter, query]);

  const handleDownload = async (item: CreationHistoryItem) => {
    try {
      if (item.mediaUrl) {
        if (item.mediaUrl.startsWith("data:")) {
          const res = await fetch(item.mediaUrl);
          const blob = await res.blob();
          saveBlob(blob, `${item.title}.png`);
        } else {
          const ext =
            item.kind === "video" ? ".mp4" : item.kind === "audio" ? ".wav" : ".png";
          await downloadFile(item.mediaUrl, `${item.title}${ext}`);
        }
        toast.success("已触发文件下载");
        return;
      }
      const content = item.textContent || item.prompt || "";
      const blob = new Blob([content], { type: "text/markdown;charset=utf-8" });
      saveBlob(blob, `${item.title}.md`);
      toast.success("已导出文本内容");
    } catch (e) {
      toast.error("下载失败：" + errMsg(e));
    }
  };

  return (
    <div className={s.scrollPage}>
      <div className={s.pageInner}>
        <div className={s.sectionHead}>
          <div>
            <h2 className={s.sectionTitle}>
              <Clock size={19} style={{ color: "#D97706" }} />
              <span>创作历史 · 跨画布生成产物总览</span>
            </h2>
            <span className={s.sectionSub}>
              自动沉淀所有生成的图片、视频、强化分镜脚本与配音记录，随时一键再次放入任意画布复用
            </span>
          </div>

          <Badge tone="accent">共 {mergedItems.length} 条创作产物</Badge>
        </div>

        {/* 筛选与搜索条 */}
        <div className={s.studioCard} style={{ padding: "14px 16px" }}>
          <div className="hh-row-wrap hh-between hh-gap-3">
            <Segmented<HistoryFilter>
              value={filter}
              onChange={setFilter}
              items={[
                { value: "all", label: "全部" },
                { value: "image", label: "图片", icon: <ImageIcon size={13} /> },
                { value: "video", label: "视频", icon: <Film size={13} /> },
                { value: "text", label: "文本 / 脚本", icon: <FileText size={13} /> },
                { value: "audio", label: "音频 / 配音", icon: <AudioLines size={13} /> },
              ]}
            />

            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder="搜索历史产物标题、提示词、模型或来源画布…"
              style={{ width: 320, maxWidth: "100%" }}
            />
          </div>
        </div>

        {/* 历史卡片网格 */}
        {filtered.length === 0 ? (
          <EmptyState
            title="当前筛选下暂无创作历史记录"
            description="在「创作」首页或「自由画布」中运行任意图像、视频、打戏强化或配音节点后，生成结果都会自动保存在这里。"
          />
        ) : (
          <div className={s.cardsGrid}>
            {filtered.map((item) => {
              const resolvedUrl = authMediaUrl(item.mediaUrl);
              const canDeleteLocal = !item.id.startsWith("cvs_") && !item.id.startsWith("tts_hist_");

              return (
                <article key={item.id} className={s.assetCard}>
                  {item.kind === "video" && resolvedUrl ? (
                    <div className={s.assetThumbBox}>
                      <video controls muted preload="metadata" src={resolvedUrl} />
                    </div>
                  ) : item.kind === "image" && resolvedUrl ? (
                    <div className={s.assetThumbBox}>
                      <img src={resolvedUrl} alt={item.title} loading="lazy" />
                      <button
                        type="button"
                        className={s.nodeMediaExpand}
                        style={{ opacity: 1 }}
                        title="放大预览"
                        onClick={() =>
                          onPreviewMedia({
                            title: item.title,
                            url: resolvedUrl,
                            kind: "image",
                            prompt: item.prompt,
                          })
                        }
                      >
                        <Maximize2 size={13} />
                      </button>
                    </div>
                  ) : item.kind === "audio" && resolvedUrl ? (
                    <div
                      className={s.assetThumbBox}
                      style={{
                        height: 96,
                        padding: 14,
                        background: "linear-gradient(135deg, #ECFDF5 0%, #FEF3C7 100%)",
                      }}
                    >
                      <audio controls preload="metadata" src={resolvedUrl} style={{ width: "100%" }} />
                    </div>
                  ) : (
                    <div
                      className={s.assetThumbBox}
                      style={{
                        height: 124,
                        padding: 12,
                        alignItems: "flex-start",
                        background: "#FAF6EE",
                      }}
                    >
                      <div
                        style={{
                          fontSize: 11.5,
                          color: "var(--hc-text-2)",
                          lineHeight: 1.5,
                          overflow: "hidden",
                          display: "-webkit-box",
                          WebkitLineClamp: 4,
                          WebkitBoxOrient: "vertical",
                          whiteSpace: "pre-wrap",
                        }}
                      >
                        {item.textContent || item.prompt}
                      </div>
                    </div>
                  )}

                  <div className={s.assetCardBody}>
                    <div className="hh-row hh-between hh-gap-2">
                      <strong style={{ fontSize: 13.5 }} className="hh-ellipsis">
                        {item.title}
                      </strong>
                      <Badge
                        tone={
                          item.kind === "video"
                            ? "accent"
                            : item.kind === "audio"
                              ? "success"
                              : item.kind === "image"
                                ? "info"
                                : "neutral"
                        }
                      >
                        {item.kind === "video"
                          ? "视频"
                          : item.kind === "audio"
                            ? "音频"
                            : item.kind === "image"
                              ? "图片"
                              : "文本"}
                      </Badge>
                    </div>

                    {item.prompt && (
                      <span
                        style={{
                          fontSize: 11.5,
                          color: "var(--hc-text-2)",
                          display: "-webkit-box",
                          WebkitLineClamp: 2,
                          WebkitBoxOrient: "vertical",
                          overflow: "hidden",
                        }}
                      >
                        {item.prompt}
                      </span>
                    )}

                    <div className="hh-row hh-between" style={{ fontSize: 11, color: "var(--hc-text-3)" }}>
                      <span className="hh-ellipsis">{item.canvasName || item.model || "花花画布"}</span>
                      <span>{item.createdAt ? fmtDateTime(item.createdAt).slice(5, 16) : ""}</span>
                    </div>

                    <div className="hh-row hh-gap-1" style={{ marginTop: "auto", paddingTop: 6 }}>
                      <Button
                        size="sm"
                        variant="primary"
                        block
                        icon={<Waypoints size={12} />}
                        onClick={() => {
                          onReuseToCanvas(item.nodeKind || "image", {
                            title: item.title,
                            prompt: item.prompt,
                            mediaUrl: item.mediaUrl || "",
                            textContent: item.textContent || "",
                            selectedModel: item.model || "",
                            producedModel: item.model || "",
                            status: item.mediaUrl || item.textContent ? "ready" : "idle",
                          });
                          toast.success(`已将「${item.title}」再次放入当前画布`);
                        }}
                      >
                        再次放入画布
                      </Button>

                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Copy size={12} />}
                        title="复制提示词"
                        onClick={async () => {
                          await copyText(item.textContent || item.prompt || item.title);
                          toast.success("已复制提示词内容");
                        }}
                      />
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Download size={12} />}
                        title="下载产物"
                        onClick={() => void handleDownload(item)}
                      />
                      {canDeleteLocal && (
                        <Button
                          size="sm"
                          variant="danger-ghost"
                          icon={<Trash2 size={12} />}
                          title="移除此历史记录"
                          onClick={() => onRemoveHistoryItem(item.id)}
                        />
                      )}
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
