import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AudioLines,
  BookmarkPlus,
  Bot,
  Coins,
  Download,
  FileText,
  Film,
  Image as ImageIcon,
  Layers,
  Plus,
  Send,
  Sparkles,
  Trash2,
  Wand2,
} from "lucide-react";
import { api, errMsg, saveBlob } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import { clsx, fmtDateTime } from "@/core/format";
import type { SkillItem } from "@/modules/skills/types";
import { Badge, Button, Dialog, EmptyState, Field, Input, LoadingBlock, Select, Segmented, toast } from "@/ui";
import { estimateLocalQuote, type CanvasNodesMatrix, type PricingConfig } from "../pricingEngine";
import { studioApi } from "./studioApi";
import type { CreationConversation, CreationMessage, DramaChapter, DramaProjectView } from "./studioTypes";
import w from "./workbench.module.css";

interface CreationHomeViewProps {
  pricingConfig: PricingConfig | null;
  nodesMatrix: CanvasNodesMatrix | null;
  discountBps: number;
  accountScope: "personal" | "team";
  activeConversationId?: string;
  onOpenProjectChapter: (projectId: string, chapterId?: string) => void;
  onSendToFreeCanvas: (title: string, prompt: string, modality: string, mediaUrl?: string) => void;
  onRefreshWallet: () => void;
}

export function CreationHomeView({
  pricingConfig,
  nodesMatrix,
  discountBps,
  accountScope,
  activeConversationId,
  onOpenProjectChapter,
  onSendToFreeCanvas,
  onRefreshWallet,
}: CreationHomeViewProps) {
  const [conversations, setConversations] = useState<CreationConversation[]>([]);
  const [currentId, setCurrentId] = useState<string>(activeConversationId || "");
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);

  const [modality, setModality] = useState<"text" | "image" | "video" | "audio">("text");
  const [selectedModel, setSelectedModel] = useState<string>("deepseek-chat");
  const [aspectRatio, setAspectRatio] = useState<string>("9:16");
  const [prompt, setPrompt] = useState<string>("");

  const [allSkills, setAllSkills] = useState<SkillItem[]>([]);
  const [selectedSkillIds, setSelectedSkillIds] = useState<string[]>([]);
  const [skillModalOpen, setSkillModalOpen] = useState(false);

  // 保存到章节弹窗
  const [saveModalMsg, setSaveModalMsg] = useState<CreationMessage | null>(null);
  const [projects, setProjects] = useState<DramaProjectView[]>([]);
  const [targetProjectId, setTargetProjectId] = useState<string>("");
  const [projectChapters, setProjectChapters] = useState<DramaChapter[]>([]);
  const [saveMode, setSaveMode] = useState<"create_single" | "append_existing" | "split_headings">("create_single");
  const [targetChapterId, setTargetChapterId] = useState<string>("");
  const [newChapterTitle, setNewChapterTitle] = useState<string>("");
  const [savingToChapter, setSavingToChapter] = useState(false);

  const loadData = useCallback(async () => {
    setLoading(true);
    try {
      const [convRes, skillRes, activeSkRes, projRes] = await Promise.all([
        studioApi.listConversations(),
        api.get<{ items?: SkillItem[] }>("/api/v1/skills").catch(() => ({ items: [] as SkillItem[] })),
        studioApi.getActiveSkills().catch(() => ({ skillIds: [] as string[] })),
        studioApi.listProjects({ status: "active" }).catch(() => ({ projects: [] as DramaProjectView[] })),
      ]);
      const list = convRes.conversations || [];
      setConversations(list);
      if (activeConversationId && list.some((c) => c.id === activeConversationId)) {
        setCurrentId(activeConversationId);
      } else if (!currentId && list[0]) {
        setCurrentId(list[0].id);
      }
      setAllSkills(Array.isArray(skillRes.items) ? skillRes.items : []);
      if (Array.isArray(activeSkRes.skillIds)) {
        setSelectedSkillIds(activeSkRes.skillIds.slice(0, 4));
      }
      const pList = projRes.projects || [];
      setProjects(pList);
      if (pList[0]) setTargetProjectId(pList[0].id);
    } finally {
      setLoading(false);
    }
  }, [activeConversationId, currentId]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  // 随模态自动切换推荐模型
  useEffect(() => {
    if (modality === "text") setSelectedModel("deepseek-chat");
    else if (modality === "image") setSelectedModel("jimeng-image-3.0");
    else if (modality === "video") setSelectedModel("doubao-seedance-2.0");
    else setSelectedModel("gpt-4o-mini-tts");
  }, [modality]);

  useEffect(() => {
    if (!saveModalMsg || !targetProjectId) return;
    studioApi
      .getProjectDetail(targetProjectId)
      .then((res) => {
        const chs = res.chapters || [];
        setProjectChapters(chs);
        if (chs[0]) setTargetChapterId(chs[0].id);
      })
      .catch(() => setProjectChapters([]));
  }, [saveModalMsg, targetProjectId]);

  const currentConv = useMemo(
    () => conversations.find((c) => c.id === currentId) || null,
    [conversations, currentId]
  );

  const modelOptions = useMemo(() => {
    const capMap: Record<string, string> = { text: "text", image: "image", video: "video", audio: "audio" };
    const cap = capMap[modality];
    const fromMatrix = (nodesMatrix?.models || [])
      .filter((m) => m.capability === cap)
      .map((m) => ({
        value: m.modelId,
        label: `${m.label || m.modelId}${m.apiConnected ? " (API在线)" : " (沙盒预演)"}`,
      }));
    if (fromMatrix.length > 0) return fromMatrix;
    return [{ value: selectedModel, label: selectedModel }];
  }, [modality, nodesMatrix?.models, selectedModel]);

  const quote = useMemo(() => {
    const kindMap = { text: "script", image: "image", video: "video", audio: "audio" } as const;
    return estimateLocalQuote(pricingConfig, nodesMatrix, {
      nodeKind: kindMap[modality],
      selectedModel,
      durationSec: modality === "video" ? 5 : 0,
      promptChars: prompt.length,
      discountBps,
      accountScope,
    });
  }, [accountScope, discountBps, modality, nodesMatrix, pricingConfig, prompt.length, selectedModel]);

  const handleNewConversation = () => {
    setCurrentId("");
    setPrompt("");
  };

  const handleSend = async () => {
    const text = prompt.trim();
    if (!text) {
      toast.warning("请输入短剧策划、剧本改写或多模态生成提示词");
      return;
    }
    setSending(true);
    try {
      const res = await studioApi.sendConversationMessage({
        conversationId: currentId || undefined,
        prompt: text,
        modality,
        selectedModel,
        aspectRatio,
        durationSec: modality === "video" ? 5 : undefined,
        skillIds: selectedSkillIds,
      });
      setPrompt("");
      const updatedConv = res.conversation;
      setConversations((prev) => {
        const rest = prev.filter((c) => c.id !== updatedConv.id);
        return [updatedConv, ...rest];
      });
      setCurrentId(updatedConv.id);
      onRefreshWallet();
    } catch (e) {
      toast.error("生成失败：" + errMsg(e));
    } finally {
      setSending(false);
    }
  };

  const handleDeleteConv = async (convId: string) => {
    try {
      await studioApi.deleteConversation(convId);
      setConversations((prev) => {
        const next = prev.filter((c) => c.id !== convId);
        if (currentId === convId) setCurrentId(next[0]?.id || "");
        return next;
      });
      toast.success("已删除对话");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleExportConv = (conv: CreationConversation) => {
    const md = [
      `# ${conv.title}`,
      "",
      ...conv.messages.map(
        (m) =>
          `### ${m.role === "user" ? "创作者" : `花花创作助手 (${m.producedModel || m.selectedModel || "AI"})`}\n${m.content}\n`
      ),
    ].join("\n");
    saveBlob(new Blob([md], { type: "text/markdown;charset=utf-8" }), `${conv.title || conv.id}.md`);
  };

  const toggleSkill = async (skillId: string) => {
    let next: string[];
    if (selectedSkillIds.includes(skillId)) {
      next = selectedSkillIds.filter((id) => id !== skillId);
    } else {
      if (selectedSkillIds.length >= 4) {
        toast.warning("影策技能注入规范：单次对话最多同时挂载 4 个 Skill（32,000 字上下文预算）");
        return;
      }
      next = [...selectedSkillIds, skillId];
    }
    setSelectedSkillIds(next);
    await studioApi.setActiveSkills(next).catch(() => null);
  };

  const handleConfirmSaveToChapter = async () => {
    if (!saveModalMsg || !targetProjectId) {
      toast.warning("请先选择要写入的短剧项目");
      return;
    }
    setSavingToChapter(true);
    try {
      const res = await studioApi.saveMessageToChapter({
        projectId: targetProjectId,
        mode: saveMode,
        targetChapterId: saveMode === "append_existing" ? targetChapterId : undefined,
        chapterTitle: newChapterTitle.trim() || undefined,
        content: saveModalMsg.content,
      });
      const firstChap = res.chapters?.[0];
      toast.success(`已成功写入 ${res.chapters?.length || 1} 个章节`);
      setSaveModalMsg(null);
      onOpenProjectChapter(targetProjectId, firstChap?.id);
    } catch (e) {
      toast.error("保存到章节失败：" + errMsg(e));
    } finally {
      setSavingToChapter(false);
    }
  };

  return (
    <div className={w.creationSplit}>
      {/* 左侧会话列表 */}
      <aside className={w.convSidebar}>
        <div className={w.convHeader}>
          <strong style={{ fontSize: 13 }}>多模态创作对话</strong>
          <Button size="sm" variant="primary" icon={<Plus size={13} />} onClick={handleNewConversation}>
            新对话
          </Button>
        </div>

        <div className={w.convList}>
          {loading ? (
            <LoadingBlock rows={4} label="读取会话记录…" />
          ) : conversations.length === 0 ? (
            <div style={{ padding: 16 }} className="hh-xs hh-muted">
              暂无历史会话，输入灵感即可开启创作。
            </div>
          ) : (
            conversations.map((c) => (
              <div
                key={c.id}
                className={clsx(w.convItem, c.id === currentId && w.convItemActive)}
                onClick={() => setCurrentId(c.id)}
              >
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div className="hh-ellipsis" style={{ fontSize: 12.5, fontWeight: 600 }}>
                    {c.title}
                  </div>
                  <div className="hh-xs hh-muted">{c.messages?.length || 0} 条消息</div>
                </div>
                <div className="hh-row hh-gap-1" onClick={(e) => e.stopPropagation()}>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Download size={12} />}
                    onClick={() => handleExportConv(c)}
                    title="导出 Markdown"
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Trash2 size={12} />}
                    onClick={() => void handleDeleteConv(c.id)}
                    title="删除对话"
                  />
                </div>
              </div>
            ))
          )}
        </div>
      </aside>

      {/* 右侧对话流与底部多模态输入台 */}
      <section className={w.chatMain}>
        <div className={w.chatStream}>
          {!currentConv || currentConv.messages.length === 0 ? (
            <EmptyState
              icon={<Sparkles size={26} />}
              title="花花画布 · 多模态短剧与影视创作台"
              description="支持策划黄金 3 秒钩子、扩写分集大纲、生成概念图/视频样片/配音，并可挂载最多 4 个漫剧 Skill，产出结果一键「保存到短剧章节」或「送入自由画布节点」。"
              action={
                <div className="hh-row-wrap hh-gap-2">
                  <Button
                    size="sm"
                    variant="soft"
                    onClick={() =>
                      setPrompt("帮我策划一部9:16古风女频复仇短剧前3集分集大纲，每集包含黄金3秒强冲突开场与集末反转钩子。")
                    }
                  >
                    填入短剧三集大纲模板
                  </Button>
                  <Button
                    size="sm"
                    variant="soft"
                    onClick={() => setPrompt("设计一位玄衣银甲女剑客在暴风雪破庙拔剑对峙的高张力场面调度与台词。")}
                  >
                    填入武侠夜战剧本模板
                  </Button>
                </div>
              }
            />
          ) : (
            currentConv.messages.map((msg) => (
              <div
                key={msg.id}
                className={clsx(w.msgBubble, msg.role === "user" ? w.msgUser : w.msgAssistant)}
              >
                <div className="hh-row hh-between hh-gap-2" style={{ marginBottom: 6 }}>
                  <div className="hh-row-wrap hh-gap-2">
                    <Badge tone={msg.role === "user" ? "accent" : "info"}>
                      {msg.role === "user" ? "创作者" : "创作引擎"}
                    </Badge>
                    {msg.producedModel && <Badge tone="neutral">{msg.producedModel}</Badge>}
                    {(msg.skillNames || []).map((sk) => (
                      <Badge key={sk} tone="success">
                        Skill: {sk}
                      </Badge>
                    ))}
                  </div>
                  <span className="hh-xs hh-muted">{fmtDateTime(msg.createdAt)}</span>
                </div>

                <div>{msg.content}</div>

                {msg.mediaUrl && (
                  <div className={w.msgMediaPreview}>
                    {msg.modality === "video" && /\.(mp4|webm|mov)(\?|$)/i.test(msg.mediaUrl) ? (
                      <video src={authMediaUrl(msg.mediaUrl) || ""} controls />
                    ) : msg.modality === "audio" ? (
                      <audio
                        src={authMediaUrl(msg.mediaUrl) || ""}
                        controls
                        style={{ width: "100%", padding: 8 }}
                      />
                    ) : (
                      <img src={authMediaUrl(msg.mediaUrl) || ""} alt="生成预览" />
                    )}
                  </div>
                )}

                {msg.role === "assistant" && (
                  <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 10 }}>
                    {msg.modality === "text" && (
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<BookmarkPlus size={13} />}
                        onClick={() => {
                          setNewChapterTitle(currentConv.title || "创作导入新章节");
                          setSaveModalMsg(msg);
                        }}
                      >
                        保存到短剧章节
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Layers size={13} />}
                      onClick={() =>
                        onSendToFreeCanvas(
                          currentConv.title || "创作产物节点",
                          msg.content,
                          msg.modality,
                          msg.mediaUrl
                        )
                      }
                    >
                      送入自由画布节点
                    </Button>
                  </div>
                )}
              </div>
            ))
          )}
        </div>

        {/* 底部多模态 + Skill 注入 + 实时积分预估输入栏 */}
        <div className={w.chatComposer}>
          <div className={w.composerRow}>
            <div className="hh-row-wrap hh-gap-2">
              <Segmented
                value={modality}
                onChange={(v) => setModality(v as any)}
                items={[
                  { value: "text", label: "剧本/策划", icon: <FileText size={12} /> },
                  { value: "image", label: "概念生图", icon: <ImageIcon size={12} /> },
                  { value: "video", label: "样片视频", icon: <Film size={12} /> },
                  { value: "audio", label: "配音合成", icon: <AudioLines size={12} /> },
                ]}
              />

              <Select
                size="sm"
                value={selectedModel}
                options={modelOptions}
                onChange={(e) => setSelectedModel(e.target.value)}
                style={{ minWidth: 196 }}
              />

              {(modality === "image" || modality === "video") && (
                <Select
                  size="sm"
                  value={aspectRatio}
                  options={[
                    { value: "9:16", label: "9:16 竖屏短剧" },
                    { value: "16:9", label: "16:9 横屏影视" },
                    { value: "1:1", label: "1:1 方形资产" },
                  ]}
                  onChange={(e) => setAspectRatio(e.target.value)}
                />
              )}

              <Button
                size="sm"
                variant={selectedSkillIds.length > 0 ? "primary" : "soft"}
                icon={<Wand2 size={13} />}
                onClick={() => setSkillModalOpen(true)}
              >
                挂载技能 ({selectedSkillIds.length}/4)
              </Button>
            </div>

            <Badge tone={quote.waived ? "success" : "accent"} icon={<Coins size={11} />}>
              {quote.waived ? `沙盒免扣 (正式价 ${quote.formalPoints} 积分)` : `预估 ${quote.payablePoints} 积分`}
            </Badge>
          </div>

          <div className="hh-row hh-gap-2">
            <Input
              placeholder="输入短剧创意、分场台词或画面生成描述（Ctrl/Cmd + Enter 发送）…"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                  e.preventDefault();
                  void handleSend();
                }
              }}
            />
            <Button
              variant="primary"
              loading={sending}
              icon={<Send size={14} />}
              onClick={() => void handleSend()}
            >
              立即创作
            </Button>
          </div>
        </div>
      </section>

      {/* Skill 选择器弹窗（最多 4 个，32,000 字预算） */}
      <Dialog
        open={skillModalOpen}
        onClose={() => setSkillModalOpen(false)}
        title="选择创作挂载技能 (CreationSkillPicker · 最多 4 项)"
        description="启用后的漫剧 Skill 规范与提示词模板将自动注入创作与章节 Agent 上下文（总预算 32,000 字）"
        size="lg"
        footer={
          <Button variant="primary" onClick={() => setSkillModalOpen(false)}>
            完成挂载 ({selectedSkillIds.length}/4)
          </Button>
        }
      >
        <div className={w.cardsGrid} style={{ maxHeight: "56vh", overflowY: "auto" }}>
          {allSkills.map((sk) => {
            const active = selectedSkillIds.includes(sk.id);
            return (
              <div
                key={sk.id}
                className={w.surfaceCard}
                style={{
                  cursor: "pointer",
                  borderColor: active ? "#f59e0b" : undefined,
                  background: active ? "rgba(217,119,6,0.12)" : undefined,
                }}
                onClick={() => void toggleSkill(sk.id)}
              >
                <div className="hh-row hh-between">
                  <strong style={{ fontSize: 13.5 }}>{sk.name}</strong>
                  <Badge tone={active ? "accent" : "neutral"}>{active ? "已挂载" : sk.category}</Badge>
                </div>
                <div className="hh-xs hh-muted">{sk.purpose}</div>
              </div>
            );
          })}
        </div>
      </Dialog>

      {/* 保存到短剧项目章节弹窗（3 种模式） */}
      <Dialog
        open={Boolean(saveModalMsg)}
        onClose={() => setSaveModalMsg(null)}
        title="保存创作内容到短剧项目章节"
        size="md"
        footer={
          <div className="hh-row hh-end hh-gap-2">
            <Button variant="ghost" onClick={() => setSaveModalMsg(null)}>
              取消
            </Button>
            <Button
              variant="primary"
              loading={savingToChapter}
              icon={<Bot size={14} />}
              onClick={() => void handleConfirmSaveToChapter()}
            >
              写入并跳转到剧情章节
            </Button>
          </div>
        }
      >
        <div className="hh-stack hh-gap-3">
          <Field label="目标短剧项目">
            <Select
              value={targetProjectId}
              options={projects.map((p) => ({ value: p.id, label: p.name }))}
              onChange={(e) => setTargetProjectId(e.target.value)}
            />
          </Field>

          <Field label="保存方式">
            <Segmented
              value={saveMode}
              onChange={(v) => setSaveMode(v as any)}
              items={[
                { value: "create_single", label: "新建单个章节" },
                { value: "append_existing", label: "追加到已有章节" },
                { value: "split_headings", label: "按标题拆分多章" },
              ]}
            />
          </Field>

          {saveMode === "create_single" && (
            <Field label="新章节标题">
              <Input value={newChapterTitle} onChange={(e) => setNewChapterTitle(e.target.value)} />
            </Field>
          )}

          {saveMode === "append_existing" && (
            <Field label="选择已有章节">
              <Select
                value={targetChapterId}
                options={projectChapters.map((c) => ({ value: c.id, label: c.title }))}
                onChange={(e) => setTargetChapterId(e.target.value)}
              />
            </Field>
          )}
        </div>
      </Dialog>
    </div>
  );
}
