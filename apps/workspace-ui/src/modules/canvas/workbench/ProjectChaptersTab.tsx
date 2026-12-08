import { useEffect, useMemo, useState } from "react";
import {
  BookCheck,
  Bot,
  Clapperboard,
  FileSpreadsheet,
  Layers,
  Plus,
  RotateCcw,
  Save,
  Send,
  Sparkles,
  Table2,
  Trash2,
  UserCheck,
  Wand2,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { clsx } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  Field,
  FormGrid,
  Input,
  Segmented,
  Select,
  Textarea,
  toast,
} from "@/ui";
import { studioApi } from "./studioApi";
import type {
  ConfirmedMaterial,
  CreationConversation,
  DramaChapter,
  DramaProjectView,
  ProjectDetailTab,
  StudioTemplatesPayload,
  WorkshopJobResult,
} from "./studioTypes";
import w from "./workbench.module.css";

interface ProjectChaptersTabProps {
  project: DramaProjectView;
  chapters: DramaChapter[];
  materials: ConfirmedMaterial[];
  templates: StudioTemplatesPayload | null;
  activeChapterId: string;
  onSelectChapter: (chapterId: string) => void;
  onReloadProject: () => Promise<void>;
  onSwitchProjectTab: (tab: ProjectDetailTab) => void;
  onOpenCanvas: (roomId: string) => void;
  onRefreshWallet: () => void;
}

const DEFAULT_SHOT_FIELDS = [
  "镜号",
  "时间",
  "时长（秒）",
  "原片截图",
  "景别",
  "场景",
  "画面描述",
  "对白／文案（中英）",
  "花字／字幕",
  "声音／音效",
];

export function ProjectChaptersTab({
  project,
  chapters,
  materials,
  templates,
  activeChapterId,
  onSelectChapter,
  onReloadProject,
  onSwitchProjectTab,
  onOpenCanvas,
  onRefreshWallet,
}: ProjectChaptersTabProps) {
  const currentChapter = useMemo(
    () => chapters.find((c) => c.id === activeChapterId) || chapters[0] || null,
    [activeChapterId, chapters]
  );

  const [title, setTitle] = useState("");
  const [sourceText, setSourceText] = useState("");
  const [screenplayText, setScreenplayText] = useState("");
  const [saving, setSaving] = useState(false);
  const [converting, setConverting] = useState(false);
  const [generatingSb, setGeneratingSb] = useState(false);

  // 右侧 Agent 助手 & 已确认资料库
  const [agentOpen, setAgentOpen] = useState(true);
  const [agentConvs, setAgentConvs] = useState<CreationConversation[]>([]);
  const [agentInput, setAgentInput] = useState("");
  const [agentSending, setAgentSending] = useState(false);

  const [materialsOpen, setMaterialsOpen] = useState(false);
  const [matId, setMatId] = useState("");
  const [matType, setMatType] = useState("outline");
  const [matTitle, setMatTitle] = useState("");
  const [matContent, setMatContent] = useState("");
  const [savingMat, setSavingMat] = useState(false);

  // 提取角色、场景与道具弹窗（三套模板）
  const [extractOpen, setExtractOpen] = useState(false);
  const [extractTpl, setExtractTpl] = useState<string>("four-panel");
  const [extracting, setExtracting] = useState(false);

  // 剧作工坊弹窗
  const [workshopOpen, setWorkshopOpen] = useState(false);
  const [wsMode, setWsMode] = useState("visual");
  const [wsAdaptation, setWsAdaptation] = useState("mixed");
  const [wsLanguage, setWsLanguage] = useState("zh");
  const [wsFormat, setWsFormat] = useState("screenplay");
  const [wsTotalChapters, setWsTotalChapters] = useState("3");
  const [wsRunning, setWsRunning] = useState(false);
  const [wsResults, setWsResults] = useState<WorkshopJobResult[]>([]);
  const [wsViewMode, setWsViewMode] = useState<"diff" | "side">("diff");
  const [wsTargetField, setWsTargetField] = useState<"screenplayText" | "sourceText">("screenplayText");

  // 10列逐镜拆解表弹窗
  const [shotTableOpen, setShotTableOpen] = useState(false);
  const [tableRows, setTableRows] = useState<string[][]>([]);
  const [savingTable, setSavingTable] = useState(false);

  useEffect(() => {
    if (!currentChapter) return;
    setTitle(currentChapter.title);
    setSourceText(currentChapter.sourceText || "");
    setScreenplayText(currentChapter.screenplayText || "");
    setTableRows(
      Array.isArray(currentChapter.shotTableRows)
        ? currentChapter.shotTableRows.map((r) => [...r])
        : []
    );
  }, [currentChapter]);

  useEffect(() => {
    studioApi
      .listConversations(project.id)
      .then((res) => setAgentConvs(res.conversations || []))
      .catch(() => setAgentConvs([]));
  }, [project.id]);

  const handleSaveChapter = async (silent = false) => {
    if (!currentChapter) return;
    setSaving(true);
    try {
      await studioApi.upsertChapter(project.id, {
        id: currentChapter.id,
        title: title.trim() || currentChapter.title,
        sourceText,
        screenplayText,
      });
      await onReloadProject();
      if (!silent) toast.success("已保存章节正文与画面剧本");
    } catch (e) {
      toast.error("保存失败：" + errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleAddChapter = async () => {
    try {
      const res = await studioApi.upsertChapter(project.id, {
        title: `第 ${chapters.length + 1} 集：新章节`,
        sourceText: "",
      });
      await onReloadProject();
      onSelectChapter(res.chapter.id);
      toast.success("已新增章节");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleDeleteChapter = async (chapId: string) => {
    if (chapters.length <= 1) {
      toast.warning("项目至少保留一个章节");
      return;
    }
    try {
      await studioApi.deleteChapter(project.id, chapId);
      await onReloadProject();
      toast.success("章节已删除");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleConvertScreenplay = async () => {
    if (!currentChapter) return;
    await handleSaveChapter(true);
    setConverting(true);
    try {
      const res = await studioApi.convertToScreenplay(project.id, currentChapter.id);
      setScreenplayText(res.chapter.screenplayText || "");
      await onReloadProject();
      onRefreshWallet();
      toast.success("已完成「文案转画面剧本」（原文对白与旁白已逐字保留）");
    } catch (e) {
      toast.error("文案转画面剧本失败：" + errMsg(e));
    } finally {
      setConverting(false);
    }
  };

  const handleRestoreBackup = async () => {
    if (!currentChapter) return;
    try {
      const res = await studioApi.restoreChapterBackup(project.id, currentChapter.id);
      setSourceText(res.chapter.sourceText || "");
      setScreenplayText(res.chapter.screenplayText || "");
      await onReloadProject();
      toast.success("已一键恢复至改写前文本备份");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleRunExtraction = async () => {
    if (!currentChapter) return;
    await handleSaveChapter(true);
    setExtracting(true);
    try {
      const res = await studioApi.extractChapterAssets(project.id, currentChapter.id, extractTpl);
      setExtractOpen(false);
      await onReloadProject();
      onRefreshWallet();
      toast.success(`已按「${extractTpl}」版式提取 ${res.candidates?.length || 0} 项待确认候选资产`);
      onSwitchProjectTab("assets");
    } catch (e) {
      toast.error("提取资产失败：" + errMsg(e));
    } finally {
      setExtracting(false);
    }
  };

  const handleGenerateStoryboard = async () => {
    if (!currentChapter) return;
    await handleSaveChapter(true);
    setGeneratingSb(true);
    try {
      const res = await studioApi.generateStoryboard(project.id, currentChapter.id, true);
      await onReloadProject();
      onRefreshWallet();
      toast.success(`已按「电影叙事·连续分镜标准」生成 ${res.shots?.length || 0} 个连续镜头`);
      onSwitchProjectTab("storyboard");
    } catch (e) {
      toast.error("生成分镜失败：" + errMsg(e));
    } finally {
      setGeneratingSb(false);
    }
  };

  const handleCreateChapterCanvas = async () => {
    if (!currentChapter) return;
    try {
      const res = await studioApi.createCanvas({
        name: `${project.name} · ${currentChapter.title}`,
        projectId: project.id,
        chapterId: currentChapter.id,
      });
      await onReloadProject();
      toast.success("已创建并关联当前章节专属画布");
      onOpenCanvas(res.canvas.roomId);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleRunWorkshop = async () => {
    if (!currentChapter) return;
    await handleSaveChapter(true);
    setWsRunning(true);
    try {
      const res = await studioApi.runWorkshop(project.id, {
        chapterIds: wsMode === "continue" ? chapters.map((c) => c.id) : [currentChapter.id],
        mode: wsMode,
        adaptation: wsAdaptation,
        intensity: 3,
        language: wsLanguage,
        format: wsFormat,
        totalChapters: Number(wsTotalChapters) || chapters.length + 1,
      });
      setWsResults(res.results || []);
      onRefreshWallet();
      toast.success(`剧作工坊已完成 ${res.results?.length || 0} 章推演，核对 Diff 后可安全写回`);
    } catch (e) {
      toast.error("剧作工坊运行失败：" + errMsg(e));
    } finally {
      setWsRunning(false);
    }
  };

  const handleApplyWorkshop = async () => {
    if (wsResults.length === 0) return;
    try {
      await studioApi.applyWorkshopWriteback(project.id, wsTargetField, wsResults);
      setWorkshopOpen(false);
      setWsResults([]);
      await onReloadProject();
      toast.success("已安全写回章节（原稿已自动保留备份，可随时一键恢复）");
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSaveShotTable = async () => {
    if (!currentChapter) return;
    setSavingTable(true);
    try {
      await studioApi.upsertChapter(project.id, {
        id: currentChapter.id,
        title: currentChapter.title,
        shotTableRows: tableRows,
      });
      await onReloadProject();
      setShotTableOpen(false);
      toast.success("已保存本章 10 列逐镜拆解表");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingTable(false);
    }
  };

  const handleSendAgent = async () => {
    const text = agentInput.trim();
    if (!text) return;
    setAgentSending(true);
    try {
      const activeConv = agentConvs[0];
      const res = await studioApi.sendConversationMessage({
        conversationId: activeConv?.id,
        projectId: project.id,
        chapterId: currentChapter?.id,
        prompt: text,
        modality: "text",
        referenceChapterIds: currentChapter ? [currentChapter.id] : [],
      });
      setAgentInput("");
      setAgentConvs([res.conversation]);
      onRefreshWallet();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setAgentSending(false);
    }
  };

  const handlePromoteReplyToMaterial = (replyContent: string) => {
    setMatId("");
    setMatType("episode");
    setMatTitle(`${currentChapter?.title || "章节"} · 确认设定稿`);
    setMatContent(replyContent);
    setMaterialsOpen(true);
  };

  const handleSaveMaterial = async () => {
    if (!matTitle.trim() || !matContent.trim()) {
      toast.warning("请填写资料标题与正文");
      return;
    }
    setSavingMat(true);
    try {
      await studioApi.saveConfirmedMaterial(project.id, {
        id: matId || undefined,
        type: matType,
        title: matTitle.trim(),
        content: matContent.trim(),
        enabled: true,
      });
      setMatId("");
      setMatTitle("");
      setMatContent("");
      await onReloadProject();
      toast.success("已存入项目已确认资料库（自动生成版本记录并注入后续创作）");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMat(false);
    }
  };

  const extractionSpecs = templates?.extractionTemplates || [];
  const shotFields = templates?.shotTableFields || DEFAULT_SHOT_FIELDS;
  const activeAgentMessages = agentConvs[0]?.messages || [];
  const hasBackup = Boolean(currentChapter?.previousSourceText || currentChapter?.previousScreenplayText);

  return (
    <div className={w.chaptersWorkbench}>
      {/* 左栏：章节目录 */}
      <aside className={w.chapterListCol}>
        <div className={w.convHeader}>
          <strong style={{ fontSize: 12.5 }}>剧情章节 ({chapters.length})</strong>
          <Button size="sm" variant="soft" icon={<Plus size={12} />} onClick={() => void handleAddChapter()}>
            新增
          </Button>
        </div>
        <div className={w.convList}>
          {chapters.map((ch) => (
            <div
              key={ch.id}
              className={clsx(w.convItem, currentChapter?.id === ch.id && w.convItemActive)}
              onClick={() => onSelectChapter(ch.id)}
            >
              <div style={{ minWidth: 0, flex: 1 }}>
                <div className="hh-ellipsis" style={{ fontSize: 12.5, fontWeight: 600 }}>
                  {ch.title}
                </div>
                <div className="hh-xs hh-muted">
                  {ch.screenplayText ? "已转画面剧本" : ch.sourceText ? `${ch.sourceText.length} 字` : "空白章节"}
                </div>
              </div>
              <Button
                size="sm"
                variant="ghost"
                icon={<Trash2 size={11} />}
                onClick={(e) => {
                  e.stopPropagation();
                  void handleDeleteChapter(ch.id);
                }}
              />
            </div>
          ))}
        </div>
      </aside>

      {/* 中栏：顶部影策工具带 + 原文/画面剧本双栏编辑器 */}
      <section className={w.chapterEditorCenter}>
        <div className={w.chapterActionRibbon}>
          <div className="hh-row-wrap hh-gap-2">
            <Button
              size="sm"
              variant="secondary"
              icon={<Wand2 size={13} />}
              onClick={() => setWorkshopOpen(true)}
            >
              剧作工坊
            </Button>

            <Button
              size="sm"
              variant="soft"
              loading={converting}
              icon={<FileSpreadsheet size={13} />}
              onClick={() => void handleConvertScreenplay()}
            >
              文案转画面剧本
            </Button>

            <Button
              size="sm"
              variant="soft"
              icon={<UserCheck size={13} />}
              onClick={() => setExtractOpen(true)}
            >
              提取角色、场景与道具
            </Button>

            <Button
              size="sm"
              variant="primary"
              loading={generatingSb}
              icon={<Clapperboard size={13} />}
              onClick={() => void handleGenerateStoryboard()}
            >
              生成到分镜制作
            </Button>

            <Button
              size="sm"
              variant="ghost"
              icon={<Table2 size={13} />}
              onClick={() => setShotTableOpen(true)}
            >
              逐镜拆解表 ({tableRows.length})
            </Button>

            <Button
              size="sm"
              variant="ghost"
              icon={<Layers size={13} />}
              onClick={() => void handleCreateChapterCanvas()}
            >
              新建当前章节画布
            </Button>
          </div>

          <div className="hh-row hh-gap-2">
            {hasBackup && (
              <Button
                size="sm"
                variant="ghost"
                icon={<RotateCcw size={12} />}
                onClick={() => void handleRestoreBackup()}
                title="恢复剧作工坊或画面剧本改写前的上一版文本"
              >
                恢复备份
              </Button>
            )}
            <Button
              size="sm"
              variant="soft"
              icon={<BookCheck size={13} />}
              onClick={() => setMaterialsOpen(true)}
            >
              已确认资料库 ({materials.length})
            </Button>
            <Button
              size="sm"
              variant={agentOpen ? "primary" : "ghost"}
              icon={<Bot size={13} />}
              onClick={() => setAgentOpen((v) => !v)}
            >
              Agent 助手
            </Button>
          </div>
        </div>

        {currentChapter && (
          <div style={{ padding: "10px 14px 0", display: "flex", gap: 10, alignItems: "center" }}>
            <Input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="章节标题"
              style={{ maxWidth: 420, fontWeight: 600 }}
            />
            <Button
              size="sm"
              variant="secondary"
              loading={saving}
              icon={<Save size={13} />}
              onClick={() => void handleSaveChapter()}
            >
              保存本章
            </Button>
            {currentChapter.rhythmPlan && (
              <span className="hh-xs hh-muted hh-ellipsis" title={currentChapter.rhythmPlan}>
                {currentChapter.rhythmPlan}
              </span>
            )}
          </div>
        )}

        <div className={w.dualEditorGrid}>
          <div className={w.editorPane}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>原文案 / 小说正文 (sourceText)</strong>
              <Badge tone="neutral">{sourceText.length} 字</Badge>
            </div>
            <textarea
              className={w.fullTextarea}
              value={sourceText}
              onChange={(e) => setSourceText(e.target.value)}
              placeholder="在此输入或粘贴本章小说正文、分集创意或口播文案…"
            />
          </div>

          <div className={w.editorPane}>
            <div className="hh-row hh-between">
              <strong style={{ fontSize: 13 }}>画面剧本 · 可拍摄详稿 (screenplayText)</strong>
              <Badge tone={screenplayText ? "success" : "neutral"}>
                {screenplayText ? `${screenplayText.length} 字 · 可直接生成连续分镜` : "点击上方「文案转画面剧本」自动生成"}
              </Badge>
            </div>
            <textarea
              className={w.fullTextarea}
              value={screenplayText}
              onChange={(e) => setScreenplayText(e.target.value)}
              placeholder="包含场次、场景、人物、道具与 ▲ 画面动作调度段落，原文对白逐字保留…"
            />
          </div>
        </div>
      </section>

      {/* 右栏：项目级 Agent 助手（自动关联本章与已确认资料库） */}
      {agentOpen && (
        <aside className={w.agentRightDock}>
          <div className={w.convHeader}>
            <div>
              <strong style={{ fontSize: 12.5 }}>章节 Agent 编剧助手</strong>
              <div className="hh-xs hh-muted">已自动注入 {materials.filter((m) => m.enabled).length} 份正式资料与当前章节</div>
            </div>
          </div>

          <div className={w.convList} style={{ gap: 8 }}>
            {activeAgentMessages.length === 0 ? (
              <div className="hh-xs hh-muted" style={{ padding: 10, lineHeight: 1.6 }}>
                可向 Agent 提问对本章进行冲突诊断、台词润色或设定核对；满意的回复可一键「确认为正式资料」。
              </div>
            ) : (
              activeAgentMessages.map((m) => (
                <div
                  key={m.id}
                  className={w.surfaceCard}
                  style={{
                    padding: 10,
                    background: m.role === "user" ? "rgba(217,119,6,0.12)" : "rgba(255,255,255,0.03)",
                  }}
                >
                  <div className="hh-row hh-between">
                    <Badge tone={m.role === "user" ? "accent" : "info"}>
                      {m.role === "user" ? "你" : "编剧 Agent"}
                    </Badge>
                    {m.role === "assistant" && (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => handlePromoteReplyToMaterial(m.content)}
                      >
                        确认为资料
                      </Button>
                    )}
                  </div>
                  <div style={{ fontSize: 12.5, whiteSpace: "pre-wrap", lineHeight: 1.55 }}>{m.content}</div>
                </div>
              ))
            )}
          </div>

          <div style={{ padding: 10, borderTop: "1px solid rgba(255,255,255,0.08)" }} className="hh-row hh-gap-2">
            <Input
              placeholder="针对本章向 Agent 提问…"
              value={agentInput}
              onChange={(e) => setAgentInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void handleSendAgent();
              }}
            />
            <Button
              size="sm"
              variant="primary"
              loading={agentSending}
              icon={<Send size={13} />}
              onClick={() => void handleSendAgent()}
            />
          </div>
        </aside>
      )}

      {/* ==================== 弹窗 1：提取角色、场景与道具（三套用户精调版式） ==================== */}
      <Dialog
        open={extractOpen}
        onClose={() => setExtractOpen(false)}
        title="提取角色、场景与道具"
        description="自动继承当前项目画风，区分「原文明确事实」与「造型建议」，生成待确认资产候选（保留“无尘/无忌”等姓名与群像角色卡）"
        size="lg"
        footer={
          <div className="hh-row hh-end hh-gap-2">
            <Button variant="ghost" onClick={() => setExtractOpen(false)}>
              取消
            </Button>
            <Button
              variant="primary"
              loading={extracting}
              icon={<Sparkles size={14} />}
              onClick={() => void handleRunExtraction()}
            >
              开始提取并前往审核
            </Button>
          </div>
        }
      >
        <div className="hh-stack hh-gap-3">
          {(extractionSpecs.length > 0
            ? extractionSpecs
            : [
                {
                  id: "original",
                  name: "典藏五维 · 完整角色设定",
                  layoutBadge: "左三竖栏躯干背面 + 右上下双面部特写",
                  description: "纯白底细冷灰分隔线五格完整设定卡",
                },
                {
                  id: "four-panel",
                  name: "臻像四联 · 全身与肖像",
                  layoutBadge: "横向四栏 · [0]~[24]全结构",
                  description: "第一栏正面无头服饰、第二栏90度左侧全身、第三栏背面全身、第四栏40%画宽正面特写",
                },
                {
                  id: "side-portrait",
                  name: "凝像双联 · 侧身与肖像",
                  layoutBadge: "双视图 · 左90度全身 + 右50%正面大头照",
                  description: "高聚焦左侧90度全身与右侧50%严格正面头肩肖像双联卡",
                },
              ]
          ).map((tpl) => {
            const active = extractTpl === tpl.id;
            return (
              <div
                key={tpl.id}
                className={w.surfaceCard}
                style={{
                  cursor: "pointer",
                  borderColor: active ? "#f59e0b" : undefined,
                  background: active ? "rgba(217,119,6,0.12)" : undefined,
                }}
                onClick={() => setExtractTpl(tpl.id)}
              >
                <div className="hh-row hh-between">
                  <strong>{tpl.name}</strong>
                  <Badge tone={active ? "accent" : "neutral"}>{tpl.layoutBadge}</Badge>
                </div>
                <div className="hh-xs hh-muted">{tpl.description}</div>
              </div>
            );
          })}
        </div>
      </Dialog>

      {/* ==================== 弹窗 2：剧作工坊 (drama-workshop-core.js 完整复刻) ==================== */}
      <Dialog
        open={workshopOpen}
        onClose={() => setWorkshopOpen(false)}
        title="剧作工坊 (Drama Workshop)"
        description="支持文案转画面、文字转剧本、批量仿写与续写扩展；提供逐行 Diff 对比与带备份安全写回"
        size="xl"
        footer={
          <div className="hh-row hh-between" style={{ width: "100%" }}>
            <div className="hh-row hh-gap-2">
              <Select
                size="sm"
                value={wsTargetField}
                options={[
                  { value: "screenplayText", label: "写回到：画面剧本 (screenplayText)" },
                  { value: "sourceText", label: "写回到：原文案 (sourceText)" },
                ]}
                onChange={(e) => setWsTargetField(e.target.value as any)}
              />
            </div>
            <div className="hh-row hh-gap-2">
              <Button variant="ghost" onClick={() => setWorkshopOpen(false)}>
                关闭
              </Button>
              <Button variant="secondary" loading={wsRunning} onClick={() => void handleRunWorkshop()}>
                运行工坊推演
              </Button>
              {wsResults.length > 0 && (
                <Button variant="primary" onClick={() => void handleApplyWorkshop()}>
                  确认安全写回 ({wsResults.length} 章)
                </Button>
              )}
            </div>
          </div>
        }
      >
        <div className="hh-stack hh-gap-3">
          <FormGrid cols={3}>
            <Field label="工坊模式">
              <Select
                value={wsMode}
                options={[
                  { value: "visual", label: "文案转画面" },
                  { value: "script", label: "文字转剧本" },
                  { value: "rewrite", label: "批量仿写" },
                  { value: "continue", label: "续写扩展（向后新增集数）" },
                ]}
                onChange={(e) => setWsMode(e.target.value)}
              />
            </Field>
            <Field label="改编倾向">
              <Select
                value={wsAdaptation}
                options={[
                  { value: "mixed", label: "复合节奏（推进+情绪）" },
                  { value: "mood", label: "情绪氛围强化" },
                  { value: "narration", label: "旁白画面化" },
                  { value: "faithful", label: "忠实原剧情" },
                  { value: "concise", label: "节奏紧凑" },
                  { value: "rich", label: "画面层次丰富" },
                ]}
                onChange={(e) => setWsAdaptation(e.target.value)}
              />
            </Field>
            <Field label="输出语言与剧本格式">
              <div className="hh-row hh-gap-2">
                <Select
                  value={wsLanguage}
                  options={[
                    { value: "zh", label: "中文" },
                    { value: "enDialogue", label: "英文对白+中文画面" },
                    { value: "bilingual", label: "中英双语对照" },
                    { value: "en", label: "全英文" },
                  ]}
                  onChange={(e) => setWsLanguage(e.target.value)}
                />
                <Select
                  value={wsFormat}
                  options={[
                    { value: "screenplay", label: "标准剧本" },
                    { value: "visual", label: "画面剧本" },
                    { value: "production", label: "制作详稿（样本）" },
                    { value: "dialogue", label: "对白剧本" },
                  ]}
                  onChange={(e) => setWsFormat(e.target.value)}
                />
              </div>
            </Field>
          </FormGrid>

          {wsMode === "continue" && (
            <Field label={`续写后最终总章数（当前已有 ${chapters.length} 章）`}>
              <Input
                type="number"
                value={wsTotalChapters}
                onChange={(e) => setWsTotalChapters(e.target.value)}
                style={{ maxWidth: 180 }}
              />
            </Field>
          )}

          {wsResults.length > 0 && (
            <div className="hh-stack hh-gap-2">
              <div className="hh-row hh-between">
                <strong>推演对比预览 ({wsResults.length} 章)</strong>
                <Segmented
                  value={wsViewMode}
                  onChange={(v) => setWsViewMode(v as any)}
                  items={[
                    { value: "diff", label: "逐行 Diff 高亮" },
                    { value: "side", label: "左右双栏对照" },
                  ]}
                />
              </div>

              {wsResults.map((job) => (
                <div key={job.number} className={w.surfaceCard}>
                  <div className="hh-row hh-between">
                    <strong>
                      {job.chapterTitle} {job.isNewChapter ? "（新增续写章节）" : ""}
                    </strong>
                    <span className="hh-xs hh-muted">{job.continuity}</span>
                  </div>

                  {wsViewMode === "diff" ? (
                    <div className={w.diffBox}>
                      {job.diff.map((ln, idx) => (
                        <div
                          key={idx}
                          className={
                            ln.kind === "added"
                              ? w.diffAdded
                              : ln.kind === "removed"
                                ? w.diffRemoved
                                : undefined
                          }
                        >
                          {ln.kind === "added" ? "+ " : ln.kind === "removed" ? "- " : "  "}
                          {ln.text}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <FormGrid cols={2}>
                      <Textarea rows={8} readOnly value={job.beforeText || "（新增续写无原稿）"} />
                      <Textarea
                        rows={8}
                        value={job.afterText}
                        onChange={(e) => {
                          const val = e.target.value;
                          setWsResults((prev) =>
                            prev.map((x) => (x.number === job.number ? { ...x, afterText: val } : x))
                          );
                        }}
                      />
                    </FormGrid>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </Dialog>

      {/* ==================== 弹窗 3：10 列逐镜拆解表 (shot-table.js) ==================== */}
      <Dialog
        open={shotTableOpen}
        onClose={() => setShotTableOpen(false)}
        title={`逐镜拆解表 · ${currentChapter?.title || ""}`}
        description="完整对齐影策 10 列拉片/拆解结构，生成连续分镜时自动同步，支持随时手工增删编辑"
        size="xl"
        footer={
          <div className="hh-row hh-between" style={{ width: "100%" }}>
            <Button
              variant="soft"
              icon={<Plus size={13} />}
              onClick={() =>
                setTableRows((prev) => [
                  ...prev,
                  [String(prev.length + 1), "", "4.0", "", "中景", "", "", "", "", ""],
                ])
              }
            >
              新增一镜
            </Button>
            <div className="hh-row hh-gap-2">
              <Button variant="ghost" onClick={() => setShotTableOpen(false)}>
                关闭
              </Button>
              <Button variant="primary" loading={savingTable} onClick={() => void handleSaveShotTable()}>
                保存表格
              </Button>
            </div>
          </div>
        }
      >
        <div className={w.shotTableWrap}>
          <table className={w.shotTable}>
            <thead>
              <tr>
                {shotFields.map((f) => (
                  <th key={f}>{f}</th>
                ))}
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {tableRows.map((row, rIdx) => (
                <tr key={rIdx}>
                  {shotFields.map((_, cIdx) => (
                    <td key={cIdx}>
                      {cIdx === 3 && row[3]?.startsWith("data:image") ? (
                        <img src={row[3]} alt="原片截图" style={{ width: 96, borderRadius: 4 }} />
                      ) : (
                        <textarea
                          className={w.shotCellInput}
                          value={row[cIdx] || ""}
                          onChange={(e) => {
                            const val = e.target.value;
                            setTableRows((prev) =>
                              prev.map((r, i) => {
                                if (i !== rIdx) return r;
                                const cp = [...r];
                                while (cp.length < 10) cp.push("");
                                cp[cIdx] = val;
                                return cp;
                              })
                            );
                          }}
                        />
                      )}
                    </td>
                  ))}
                  <td>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Trash2 size={12} />}
                      onClick={() => setTableRows((prev) => prev.filter((_, i) => i !== rIdx))}
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Dialog>

      {/* ==================== 弹窗 4：项目已确认资料库 (confirmed-materials.js 5 类型多版本) ==================== */}
      <Dialog
        open={materialsOpen}
        onClose={() => setMaterialsOpen(false)}
        title="项目已确认资料库 (Confirmed Materials)"
        description="正式确认的人物、世界观与设定、总纲、集纲、创作规则将带版本号自动注入 Agent、剧作工坊与画面剧本生成"
        size="lg"
      >
        <div className="hh-stack hh-gap-3">
          <div className={w.surfaceCard}>
            <FormGrid cols={2}>
              <Field label="资料分类">
                <Select
                  value={matType}
                  options={[
                    { value: "character", label: "人物" },
                    { value: "setting", label: "世界观与设定" },
                    { value: "outline", label: "总纲" },
                    { value: "episode", label: "集纲" },
                    { value: "rule", label: "创作规则" },
                  ]}
                  onChange={(e) => setMatType(e.target.value)}
                />
              </Field>
              <Field label="资料标题">
                <Input
                  placeholder="例如：第一季核心人物小传与音色锁定"
                  value={matTitle}
                  onChange={(e) => setMatTitle(e.target.value)}
                />
              </Field>
            </FormGrid>
            <Field label="正式设定正文">
              <Textarea
                rows={4}
                placeholder="输入正式确认的设定内容；修改已有资料会自动递增至「第 N 版」并保留历史版本…"
                value={matContent}
                onChange={(e) => setMatContent(e.target.value)}
              />
            </Field>
            <div className="hh-row hh-end hh-gap-2">
              {matId && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setMatId("");
                    setMatTitle("");
                    setMatContent("");
                  }}
                >
                  取消编辑
                </Button>
              )}
              <Button size="sm" variant="primary" loading={savingMat} onClick={() => void handleSaveMaterial()}>
                {matId ? "保存修订新版本" : "新增确认资料"}
              </Button>
            </div>
          </div>

          <div className="hh-stack hh-gap-2" style={{ maxHeight: "38vh", overflowY: "auto" }}>
            {materials.map((m) => (
              <div key={m.id} className={w.surfaceCard}>
                <div className="hh-row hh-between">
                  <div className="hh-row hh-gap-2">
                    <Badge tone="accent">{templates?.materialTypes?.[m.type] || m.type}</Badge>
                    <strong>{m.title}</strong>
                    <Badge tone="info">第 {m.revision} 版</Badge>
                  </div>
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setMatId(m.id);
                        setMatType(m.type);
                        setMatTitle(m.title);
                        setMatContent(m.content);
                      }}
                    >
                      修订
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Trash2 size={12} />}
                      onClick={() =>
                        studioApi.deleteConfirmedMaterial(project.id, m.id).then(() => onReloadProject())
                      }
                    />
                  </div>
                </div>
                <div className="hh-xs hh-muted" style={{ whiteSpace: "pre-wrap" }}>
                  {m.content}
                </div>
              </div>
            ))}
          </div>
        </div>
      </Dialog>
    </div>
  );
}
