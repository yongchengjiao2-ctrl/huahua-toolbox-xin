import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Archive,
  CheckCircle2,
  Coins,
  Compass,
  FolderKanban,
  History,
  Image as ImageIcon,
  Layers,
  Mic,
  Pause,
  Play,
  RefreshCw,
  Wand2,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { fmtDateTime } from "@/core/format";
import type { MediaAsset } from "@/modules/skills/mediaTypes";
import type { SkillItem } from "@/modules/skills/types";
import { Badge, Button, EmptyState, LoadingBlock, SearchInput, Segmented, Select, toast } from "@/ui";
import { studioApi } from "./studioApi";
import type { HistoryJumpTarget, UnifiedHistoryItem } from "./studioTypes";
import w from "./workbench.module.css";

/* ==========================================================================
   1. 全局资产与声音库 (GlobalAssetsView — 直连花花工具箱 /api/v1/assets)
   ========================================================================== */
export function GlobalAssetsView({
  activeRoomId,
  onImportedToCanvas,
}: {
  activeRoomId: string;
  onImportedToCanvas: (roomId: string) => void;
}) {
  const [kindFilter, setKindFilter] = useState<"all" | "image" | "voice">("all");
  const [scope, setScope] = useState<"all" | "shared" | "local">("all");
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<MediaAsset[]>([]);
  const [loading, setLoading] = useState(true);
  const [playingId, setPlayingId] = useState("");
  const audioRef = useRef<HTMLAudioElement | null>(null);

  const loadAssets = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.get<{ items?: MediaAsset[] }>("/api/v1/assets");
      setItems(Array.isArray(res.items) ? res.items : []);
    } catch (e) {
      toast.error("加载全局资产库失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAssets();
    return () => {
      audioRef.current?.pause();
    };
  }, [loadAssets]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return items.filter((a) => {
      if (kindFilter !== "all" && a.kind !== kindFilter) return false;
      if (scope === "shared" && a.visibility === "local") return false;
      if (scope === "local" && a.visibility !== "local" && !a.localSaved) return false;
      if (q) {
        const hay = `${a.name} ${a.category} ${a.description || ""} ${a.prompt || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [items, kindFilter, query, scope]);

  const handleToggleAudio = (asset: MediaAsset) => {
    if (playingId === asset.id) {
      audioRef.current?.pause();
      setPlayingId("");
      return;
    }
    audioRef.current?.pause();
    const el = new Audio(authMediaUrl(asset.mediaUrl) || "");
    audioRef.current = el;
    setPlayingId(asset.id);
    el.onended = () => setPlayingId("");
    void el.play().catch(() => {
      setPlayingId("");
      toast.error("无法试听此声音样本");
    });
  };

  const handleImportToCanvas = async (asset: MediaAsset) => {
    try {
      await api.post(`/api/v1/assets/${encodeURIComponent(asset.id)}/import-to-canvas`, {
        roomId: activeRoomId || "room-main-studio",
      });
      toast.success(`已将「${asset.name}」连入画布`);
      onImportedToCanvas(activeRoomId || "room-main-studio");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  return (
    <div className={w.scrollPage}>
      <div className={w.pageInner}>
        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 18 }}>全局资产与花花音色库</h1>
            <div className="hh-xs hh-muted" style={{ marginTop: 3 }}>
              与花花工具箱 100% 共享角色三视图、场景原画、道具参考与配音克隆干声库；支持一键送入自由画布或绑定到短剧角色卡
            </div>
          </div>
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => void loadAssets()}>
            刷新资产库
          </Button>
        </div>

        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div className="hh-row-wrap hh-gap-2">
            <Segmented
              value={kindFilter}
              onChange={(v) => setKindFilter(v as any)}
              items={[
                { value: "all", label: `全部 (${items.length})` },
                { value: "image", label: "图像设定资产", icon: <ImageIcon size={12} /> },
                { value: "voice", label: "声音与角色音色", icon: <Mic size={12} /> },
              ]}
            />
            <Segmented
              value={scope}
              onChange={(v) => setScope(v as any)}
              items={[
                { value: "all", label: "全部来源" },
                { value: "shared", label: "社区与团队共享" },
                { value: "local", label: "本机私存" },
              ]}
            />
          </div>
          <SearchInput
            placeholder="搜索角色、场景、音色或情绪标签…"
            value={query}
            onChange={setQuery}
          />
        </div>

        {loading ? (
          <LoadingBlock rows={5} label="正在加载共享资产与声音库…" />
        ) : filtered.length === 0 ? (
          <EmptyState icon={<FolderKanban size={24} />} title="未找到匹配的资产" />
        ) : (
          <div className={w.cardsGrid}>
            {filtered.map((a) => (
              <div key={a.id} className={w.surfaceCard}>
                <div className="hh-row hh-between">
                  <strong className="hh-ellipsis" style={{ fontSize: 13.5 }}>
                    {a.name}
                  </strong>
                  <Badge tone={a.kind === "voice" ? "warning" : "info"}>{a.category}</Badge>
                </div>

                {a.kind === "image" && a.mediaUrl && (
                  <div className={w.historyMediaThumb}>
                    <img src={authMediaUrl(a.mediaUrl) || ""} alt={a.name} />
                  </div>
                )}

                {a.kind === "voice" && (
                  <div className="hh-row hh-between" style={{ padding: "8px 0" }}>
                    <span className="hh-xs hh-muted">
                      {a.voiceMeta?.gender || "音色"} · {a.voiceMeta?.style || "自然"} · {a.voiceMeta?.emotion || "标准"}
                    </span>
                    <Button
                      size="sm"
                      variant="soft"
                      icon={playingId === a.id ? <Pause size={12} /> : <Play size={12} />}
                      onClick={() => handleToggleAudio(a)}
                    >
                      {playingId === a.id ? "停止" : "试听"}
                    </Button>
                  </div>
                )}

                <div className="hh-xs hh-muted hh-ellipsis">{a.description || a.prompt}</div>

                <div className="hh-row hh-end" style={{ marginTop: "auto" }}>
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<Layers size={12} />}
                    onClick={() => void handleImportToCanvas(a)}
                  >
                    送入当前画布
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

/* ==========================================================================
   2. 技能与 SOP 广场 (CanvasSkillsView — 直连 /api/v1/skills + 创作 4-Skill 注入)
   ========================================================================== */
export function CanvasSkillsView({
  activeRoomId,
  onImportedToCanvas,
}: {
  activeRoomId: string;
  onImportedToCanvas: (roomId: string) => void;
}) {
  const [skills, setSkills] = useState<SkillItem[]>([]);
  const [activeIds, setActiveIds] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);

  const loadSkills = useCallback(async () => {
    setLoading(true);
    try {
      const [skRes, actRes] = await Promise.all([
        api.get<{ items?: SkillItem[] }>("/api/v1/skills"),
        studioApi.getActiveSkills().catch(() => ({ skillIds: [] as string[] })),
      ]);
      setSkills(Array.isArray(skRes.items) ? skRes.items : []);
      setActiveIds(Array.isArray(actRes.skillIds) ? actRes.skillIds : []);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadSkills();
  }, [loadSkills]);

  const usedBudgetChars = useMemo(() => {
    return skills
      .filter((s) => activeIds.includes(s.id))
      .reduce((sum, s) => sum + (s.promptTemplate?.length || 0) + Math.min(4000, s.usageGuide?.length || 0), 0);
  }, [activeIds, skills]);

  const toggleMountSkill = async (id: string) => {
    let next: string[];
    if (activeIds.includes(id)) {
      next = activeIds.filter((x) => x !== id);
    } else {
      if (activeIds.length >= 4) {
        toast.warning("最多同时挂载 4 个常驻创作 Skill");
        return;
      }
      next = [...activeIds, id];
    }
    setActiveIds(next);
    await studioApi.setActiveSkills(next);
    toast.success(next.includes(id) ? "已加入创作挂载技能" : "已移除挂载技能");
  };

  const handleImportSkillNodes = async (sk: SkillItem) => {
    try {
      await api.post(`/api/v1/skills/${encodeURIComponent(sk.id)}/import-to-canvas`, {
        roomId: activeRoomId || "room-main-studio",
      });
      toast.success(`已将技能《${sk.name}》节点工作流载入画布`);
      onImportedToCanvas(activeRoomId || "room-main-studio");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const filtered = skills.filter((s) => {
    if (!query.trim()) return true;
    const q = query.trim().toLowerCase();
    return `${s.name} ${s.category} ${s.purpose}`.toLowerCase().includes(q);
  });

  return (
    <div className={w.scrollPage}>
      <div className={w.pageInner}>
        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 18 }}>漫剧技能 (Skill) 与工作流 SOP 库</h1>
            <div className="hh-xs hh-muted" style={{ marginTop: 3 }}>
              已挂载创作技能：{activeIds.length} / 4 个 · 上下文预算占用：{usedBudgetChars.toLocaleString()} / 32,000 字
            </div>
          </div>
          <SearchInput
            placeholder="搜索分镜剧本、打戏提示词或角色一致性 Skill…"
            value={query}
            onChange={setQuery}
          />
        </div>

        {loading ? (
          <LoadingBlock rows={4} label="加载漫剧技能库…" />
        ) : (
          <div className={w.cardsGrid}>
            {filtered.map((sk) => {
              const mounted = activeIds.includes(sk.id);
              return (
                <div key={sk.id} className={w.surfaceCard}>
                  <div className="hh-row hh-between">
                    <strong style={{ fontSize: 14 }}>{sk.name}</strong>
                    <Badge tone={mounted ? "accent" : "neutral"}>{sk.category}</Badge>
                  </div>
                  <div className="hh-xs hh-muted" style={{ lineHeight: 1.55 }}>
                    {sk.purpose}
                  </div>
                  <div className="hh-row hh-between hh-gap-2" style={{ marginTop: "auto", paddingTop: 6 }}>
                    <Button
                      size="sm"
                      variant={mounted ? "primary" : "soft"}
                      icon={mounted ? <CheckCircle2 size={12} /> : <Wand2 size={12} />}
                      onClick={() => void toggleMountSkill(sk.id)}
                    >
                      {mounted ? "已挂载到创作" : "加入创作挂载"}
                    </Button>
                    {(sk.canvasNodes?.length || 0) > 0 && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Layers size={12} />}
                        onClick={() => void handleImportSkillNodes(sk)}
                      >
                        导入画布节点流
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

/* ==========================================================================
   3. 创作历史 & 关联画布资产历史 (CreationHistoryView — 5 维反向定位跳转)
   ========================================================================== */
export function CreationHistoryView({
  onJump,
}: {
  onJump: (target: HistoryJumpTarget) => void;
}) {
  const [modality, setModality] = useState("all");
  const [sourceType, setSourceType] = useState("all");
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<UnifiedHistoryItem[]>([]);
  const [loading, setLoading] = useState(true);

  const loadHistory = useCallback(async () => {
    setLoading(true);
    try {
      const res = await studioApi.listUnifiedHistory({
        modality: modality === "all" ? undefined : modality,
        sourceType: sourceType === "all" ? undefined : sourceType,
        q: query.trim() || undefined,
      });
      setItems(res.items || []);
    } catch (e) {
      toast.error("加载创作与关联画布资产历史失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [modality, query, sourceType]);

  useEffect(() => {
    void loadHistory();
  }, [loadHistory]);

  return (
    <div className={w.scrollPage}>
      <div className={w.pageInner}>
        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 18 }}>创作历史与关联画布资产历史</h1>
            <div className="hh-xs hh-muted" style={{ marginTop: 3 }}>
              全链路汇总自由画布、项目关联画布、短剧三阶段分镜制作、角色设定图与多模态对话记录；支持一键反向定位源画布节点与源分镜工序（已删除画布的产出资产亦自动归档保留）
            </div>
          </div>
          <Button size="sm" variant="ghost" icon={<RefreshCw size={13} />} onClick={() => void loadHistory()}>
            刷新流水
          </Button>
        </div>

        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div className="hh-row-wrap hh-gap-2">
            <Segmented
              value={modality}
              onChange={setModality}
              items={[
                { value: "all", label: "全部模态" },
                { value: "image", label: "图像资产" },
                { value: "video", label: "视频分镜" },
                { value: "text", label: "剧本/提取" },
                { value: "audio", label: "配音音频" },
              ]}
            />
            <Select
              size="sm"
              value={sourceType}
              options={[
                { value: "all", label: "全部来源工序" },
                { value: "free_canvas", label: "自由画布节点" },
                { value: "project_canvas", label: "项目关联画布" },
                { value: "shot_workbench", label: "短剧分镜制作（三阶段）" },
                { value: "character_sheet", label: "项目角色与资产设定图" },
                { value: "chapter_ai", label: "剧情章节 / 剧作工坊" },
                { value: "creation_chat", label: "多模态创作对话" },
              ]}
              onChange={(e) => setSourceType(e.target.value)}
            />
          </div>

          <SearchInput
            placeholder="搜索提示词、模型、项目或画布名称…"
            value={query}
            onChange={setQuery}
          />
        </div>

        {loading ? (
          <LoadingBlock rows={5} label="正在检索创作与关联画布资产历史…" />
        ) : items.length === 0 ? (
          <EmptyState
            icon={<History size={24} />}
            title="暂无创作历史记录"
            description="在自由画布、短剧章节、分镜制作或创作对话中发起任意生成后，将自动在此沉淀资产流水与积分账单。"
          />
        ) : (
          <div className={w.cardsGrid}>
            {items.map((item) => (
              <div key={item.id} className={w.surfaceCard}>
                <div className="hh-row hh-between hh-gap-1">
                  <Badge tone={item.jump.canvasDeleted ? "warning" : "accent"}>{item.sourceBadge}</Badge>
                  <Badge
                    tone={
                      item.status === "succeeded"
                        ? "success"
                        : item.status === "failed"
                          ? "danger"
                          : "neutral"
                    }
                  >
                    {item.status === "succeeded" ? "已完成" : item.status}
                  </Badge>
                </div>

                <strong className="hh-ellipsis" style={{ fontSize: 13.5 }}>
                  {item.title}
                </strong>

                {item.mediaUrl && (
                  <div className={w.historyMediaThumb}>
                    {item.modality === "video" && /\.(mp4|webm|mov)(\?|$)/i.test(item.mediaUrl) ? (
                      <video src={authMediaUrl(item.mediaUrl) || ""} controls />
                    ) : item.modality === "audio" ? (
                      <audio src={authMediaUrl(item.mediaUrl) || ""} controls style={{ width: "92%" }} />
                    ) : (
                      <img src={authMediaUrl(item.mediaUrl) || ""} alt={item.title} />
                    )}
                  </div>
                )}

                {!item.mediaUrl && item.textPreview && (
                  <div className="hh-xs hh-muted" style={{ maxHeight: 74, overflow: "hidden", lineHeight: 1.5 }}>
                    {item.textPreview}
                  </div>
                )}

                <div className="hh-row hh-between hh-xs hh-muted">
                  <span>模型：{item.producedModel || item.selectedModel}</span>
                  <span style={{ color: item.waived ? "#34d399" : "#fbbf24" }}>
                    <Coins size={11} style={{ verticalAlign: "middle", marginRight: 3 }} />
                    {item.billingLabel}
                  </span>
                </div>

                <div className="hh-row hh-between hh-gap-2" style={{ marginTop: "auto", paddingTop: 6 }}>
                  <span className="hh-xs hh-subtle">{fmtDateTime(item.createdAt)}</span>
                  {item.jump.canvasDeleted ? (
                    <Badge tone="neutral" icon={<Archive size={11} />}>
                      {item.jump.label}
                    </Badge>
                  ) : (
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={<Compass size={12} />}
                      onClick={() => onJump(item.jump)}
                    >
                      {item.jump.label}
                    </Button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
