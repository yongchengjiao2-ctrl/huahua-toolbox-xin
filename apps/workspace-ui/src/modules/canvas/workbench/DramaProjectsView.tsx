import { useCallback, useEffect, useRef, useState } from "react";
import {
  Archive,
  BookOpen,
  Clapperboard,
  Download,
  FileArchive,
  Film,
  FolderPlus,
  Plus,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { fmtDateTime } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  SearchInput,
  Segmented,
  Select,
  Textarea,
  toast,
} from "@/ui";
import { studioApi } from "./studioApi";
import type { DramaProjectView, StudioTemplatesPayload } from "./studioTypes";
import w from "./workbench.module.css";

interface DramaProjectsViewProps {
  templates: StudioTemplatesPayload | null;
  onOpenProject: (projectId: string) => void;
}

export function DramaProjectsView({ templates, onOpenProject }: DramaProjectsViewProps) {
  const [projects, setProjects] = useState<DramaProjectView[]>([]);
  const [loading, setLoading] = useState(true);
  const [statusFilter, setStatusFilter] = useState<string>("active");
  const [search, setSearch] = useState<string>("");

  // 顶部「开始一部新短剧」快捷一句话故事
  const [quickIdea, setQuickIdea] = useState("");
  const [quickCreating, setQuickCreating] = useState(false);

  // 创建短剧项目完整弹窗
  const [createOpen, setCreateOpen] = useState(false);
  const [createMode, setCreateMode] = useState<"one_liner" | "blank" | "novel_text" | "video_teardown">("one_liner");
  const [projName, setProjName] = useState("");
  const [projDesc, setProjDesc] = useState("");
  const [aspectRatio, setAspectRatio] = useState("9:16");
  const [stylePresetId, setStylePresetId] = useState("style-xianxia-3d");
  const [episodeCount, setEpisodeCount] = useState("3");
  const [novelText, setNovelText] = useState("");
  const [teardownText, setTeardownText] = useState("");
  const [submitting, setSubmitting] = useState(false);

  // 一键上传项目 (.zip)
  const zipInputRef = useRef<HTMLInputElement | null>(null);
  const [importingZip, setImportingZip] = useState(false);

  const loadProjects = useCallback(async () => {
    setLoading(true);
    try {
      const res = await studioApi.listProjects({ status: statusFilter, q: search });
      setProjects(res.projects || []);
    } catch (e) {
      toast.error("加载短剧项目失败：" + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, [search, statusFilter]);

  useEffect(() => {
    void loadProjects();
  }, [loadProjects]);

  const handleQuickCreateOneLiner = async () => {
    const idea = quickIdea.trim();
    if (!idea) {
      openCreateModal("one_liner");
      return;
    }
    setQuickCreating(true);
    try {
      const res = await studioApi.createProject({
        mode: "one_liner",
        oneLiner: idea,
        aspectRatio: "9:16",
        stylePresetId: "style-xianxia-3d",
        episodeCount: 3,
      });
      setQuickIdea("");
      toast.success(`已创建短剧项目《${res.project.name}》并自动生成总纲与分集剧本`);
      onOpenProject(res.project.id);
    } catch (e) {
      toast.error("创建失败：" + errMsg(e));
    } finally {
      setQuickCreating(false);
    }
  };

  const openCreateModal = (mode: "one_liner" | "blank" | "novel_text" | "video_teardown") => {
    setCreateMode(mode);
    setCreateOpen(true);
  };

  const handleSubmitCreate = async () => {
    setSubmitting(true);
    try {
      const res = await studioApi.createProject({
        mode: createMode,
        name: projName.trim() || undefined,
        description: projDesc.trim() || undefined,
        oneLiner: createMode === "one_liner" ? projDesc.trim() || projName.trim() : undefined,
        novelText: createMode === "novel_text" ? novelText : undefined,
        teardownText: createMode === "video_teardown" ? teardownText : undefined,
        episodeCount: Number(episodeCount) || 3,
        aspectRatio,
        stylePresetId,
      });
      setCreateOpen(false);
      setProjName("");
      setProjDesc("");
      setNovelText("");
      setTeardownText("");
      toast.success(`短剧项目《${res.project.name}》创建成功`);
      onOpenProject(res.project.id);
    } catch (e) {
      toast.error("创建短剧项目失败：" + errMsg(e));
    } finally {
      setSubmitting(false);
    }
  };

  const handleUploadZip = async (file: File | undefined) => {
    if (!file) return;
    setImportingZip(true);
    try {
      const imported = await studioApi.importProjectZip(file);
      toast.success(`已安全导入项目《${imported.name}》（全部资产与关联画布 ID 已独立重映射）`);
      await loadProjects();
      onOpenProject(imported.id);
    } catch (e) {
      toast.error("导入项目压缩包失败：" + errMsg(e));
    } finally {
      setImportingZip(false);
      if (zipInputRef.current) zipInputRef.current.value = "";
    }
  };

  const handleArchiveToggle = async (p: DramaProjectView) => {
    const next = p.status === "archived" ? "active" : "archived";
    try {
      await studioApi.updateProject(p.id, { status: next });
      toast.success(next === "archived" ? "项目已归档" : "项目已恢复激活");
      await loadProjects();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleDeleteProject = async (p: DramaProjectView) => {
    try {
      await studioApi.deleteProject(p.id);
      toast.success(`已删除项目 ${p.name}`);
      await loadProjects();
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const stylePresets = templates?.stylePresets || [];

  return (
    <div className={w.scrollPage}>
      <div className={w.pageInner}>
        {/* 顶部「开始一部新短剧」工作舱 */}
        <section className={w.quickStartCard}>
          <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
            <div>
              <h1 style={{ fontSize: 18, fontWeight: 700, margin: 0 }}>开始一部新短剧</h1>
              <div className="hh-xs hh-muted" style={{ marginTop: 3 }}>
                完整复刻影策短剧流水线：剧情章节 → 剧作工坊 → 三版式角色/场景/道具提取 → 电影连续分镜 → 三阶段生成与发送关联画布 → 剪辑成片
              </div>
            </div>
            <div className="hh-row-wrap hh-gap-2">
              <Button size="sm" variant="secondary" icon={<FolderPlus size={13} />} onClick={() => openCreateModal("blank")}>
                空白短剧项目
              </Button>
              <Button size="sm" variant="soft" icon={<BookOpen size={13} />} onClick={() => openCreateModal("novel_text")}>
                导入小说自动分章
              </Button>
              <Button size="sm" variant="soft" icon={<Film size={13} />} onClick={() => openCreateModal("video_teardown")}>
                导入视频拉片建剧
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={<Upload size={13} />}
                loading={importingZip}
                onClick={() => zipInputRef.current?.click()}
              >
                一键上传项目 (.zip)
              </Button>
            </div>
          </div>

          <div className={w.quickInputRow}>
            <div style={{ flex: 1, minWidth: 260 }}>
              <Input
                placeholder="输入一句话故事灵感，例如：玄衣女剑客护送霜华古剑夜宿荒山古庙，十步之内七道杀气合围…"
                value={quickIdea}
                onChange={(e) => setQuickIdea(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") void handleQuickCreateOneLiner();
                }}
              />
            </div>
            <Button
              variant="primary"
              loading={quickCreating}
              icon={<Sparkles size={14} />}
              onClick={() => void handleQuickCreateOneLiner()}
            >
              一句话 AI 开剧
            </Button>
          </div>
        </section>

        {/* 筛选与搜索栏 */}
        <div className="hh-row hh-between hh-gap-2" style={{ flexWrap: "wrap" }}>
          <div className="hh-row hh-gap-2">
            <Segmented
              value={statusFilter}
              onChange={setStatusFilter}
              items={[
                { value: "active", label: "制作中项目" },
                { value: "archived", label: "已归档" },
                { value: "all", label: "全部项目" },
              ]}
            />
            <Badge tone="neutral">{projects.length} 部短剧</Badge>
          </div>

          <div className="hh-row hh-gap-2">
            <SearchInput
              placeholder="搜索短剧名称或简介…"
              value={search}
              onChange={setSearch}
            />
            <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={() => openCreateModal("one_liner")}>
              创建短剧项目
            </Button>
          </div>
        </div>

        {/* 项目卡片网格 + 末尾「一键上传项目 (.zip)」卡片 */}
        {loading ? (
          <LoadingBlock rows={5} label="正在加载短剧制作项目库…" />
        ) : (
          <div className={w.projectsGrid}>
            {projects.map((p) => (
              <div key={p.id} className={w.projectCard} onClick={() => onOpenProject(p.id)}>
                <div className="hh-row hh-between hh-gap-2">
                  <strong className="hh-ellipsis" style={{ fontSize: 15 }}>
                    {p.name}
                  </strong>
                  <Badge tone="accent">{p.aspectRatio}</Badge>
                </div>

                <div className="hh-xs hh-muted" style={{ minHeight: 34, lineHeight: 1.5 }}>
                  {p.description || "暂无简介"}
                </div>

                <div className={w.statPillsRow}>
                  <span className={w.statPill}>章节 {p.stats.chapterCount}</span>
                  <span className={w.statPill}>资产 {p.stats.confirmedAssetCount}</span>
                  {p.stats.pendingCandidateCount > 0 && (
                    <span className={w.statPill} style={{ color: "#fbbf24" }}>
                      待确认 {p.stats.pendingCandidateCount}
                    </span>
                  )}
                  <span className={w.statPill}>分镜 {p.stats.shotCount}</span>
                  <span className={w.statPill}>关联画布 {p.stats.linkedCanvasCount}</span>
                </div>

                <div
                  className="hh-row hh-between hh-gap-2"
                  style={{ marginTop: "auto", paddingTop: 6 }}
                  onClick={(e) => e.stopPropagation()}
                >
                  <span className="hh-xs hh-subtle">{fmtDateTime(p.updatedAt)}</span>
                  <div className="hh-row hh-gap-1">
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Download size={12} />}
                      title="一键打包导出项目 (.yingce.zip)"
                      onClick={() =>
                        studioApi
                          .exportProjectZip(p.id, p.name)
                          .then(() => toast.success("已导出项目压缩包"))
                          .catch((err) => toast.error(errMsg(err)))
                      }
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Archive size={12} />}
                      title={p.status === "archived" ? "恢复项目" : "归档项目"}
                      onClick={() => void handleArchiveToggle(p)}
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Trash2 size={12} />}
                      title="删除项目"
                      onClick={() => void handleDeleteProject(p)}
                    />
                  </div>
                </div>
              </div>
            ))}

            {/* 影策标志性末尾卡片：一键上传项目 (.zip) */}
            <button
              type="button"
              className={w.projectUploadTile}
              onClick={() => zipInputRef.current?.click()}
            >
              <FileArchive size={24} style={{ color: "#f59e0b" }} />
              <strong style={{ fontSize: 13.5 }}>一键上传项目 (.zip)</strong>
              <span className="hh-xs hh-muted" style={{ textAlign: "center" }}>
                支持花花/影策标准项目包导入，自动重映射章节、角色资产与关联画布 ID，绝不覆盖现有工程
              </span>
            </button>
          </div>
        )}

        {!loading && projects.length === 0 && (
          <EmptyState
            icon={<Clapperboard size={24} />}
            title="当前筛选下暂无短剧项目"
            description="可在上方输入一句话灵感快速开剧，或导入小说正文/项目 ZIP 包。"
          />
        )}
      </div>

      <input
        ref={zipInputRef}
        type="file"
        accept=".zip,application/zip"
        style={{ display: "none" }}
        onChange={(e) => void handleUploadZip(e.target.files?.[0])}
      />

      {/* 创建短剧项目向导弹窗 */}
      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="创建短剧项目"
        description="选择画幅比例、项目全局画风规范与开剧方式，创建后自动分配项目主关联画布"
        size="lg"
        footer={
          <div className="hh-row hh-end hh-gap-2">
            <Button variant="ghost" onClick={() => setCreateOpen(false)}>
              取消
            </Button>
            <Button variant="primary" loading={submitting} onClick={() => void handleSubmitCreate()}>
              创建并进入制作台
            </Button>
          </div>
        }
      >
        <div className="hh-stack hh-gap-3">
          <Segmented
            value={createMode}
            onChange={(v) => setCreateMode(v as any)}
            items={[
              { value: "one_liner", label: "一句话 AI 扩写开剧" },
              { value: "blank", label: "空白项目" },
              { value: "novel_text", label: "导入小说自动分章" },
              { value: "video_teardown", label: "导入视频拉片稿" },
            ]}
          />

          <FormGrid cols={2}>
            <Field label="短剧项目名称">
              <Input
                placeholder="例如：《风雪剑歌》第一季"
                value={projName}
                onChange={(e) => setProjName(e.target.value)}
              />
            </Field>
            <Field label="剧集画幅比例">
              <Select
                value={aspectRatio}
                options={[
                  { value: "9:16", label: "9:16 竖屏短剧（抖音/红果/ReelShort）" },
                  { value: "16:9", label: "16:9 横屏漫剧/精品番剧" },
                  { value: "1:1", label: "1:1 方形动态漫" },
                ]}
                onChange={(e) => setAspectRatio(e.target.value)}
              />
            </Field>
          </FormGrid>

          <FormGrid cols={2}>
            <Field label="项目全局画风预设（资产提取与连续分镜自动继承）">
              <Select
                value={stylePresetId}
                options={
                  stylePresets.length > 0
                    ? stylePresets.map((sp) => ({ value: sp.id, label: `${sp.name} [${sp.badge}]` }))
                    : [{ value: "style-xianxia-3d", label: "国风仙侠 · 电影级3D" }]
                }
                onChange={(e) => setStylePresetId(e.target.value)}
              />
            </Field>
            {createMode === "one_liner" && (
              <Field label="初始生成集数">
                <Select
                  value={episodeCount}
                  options={[
                    { value: "3", label: "前 3 集（开篇黄金三集）" },
                    { value: "5", label: "前 5 集" },
                    { value: "8", label: "前 8 集" },
                  ]}
                  onChange={(e) => setEpisodeCount(e.target.value)}
                />
              </Field>
            )}
          </FormGrid>

          <Field label={createMode === "one_liner" ? "一句话核心故事设定 / 世界观" : "项目简介"}>
            <Textarea
              rows={3}
              placeholder="描述主角身份、核心冲突与看点钩子…"
              value={projDesc}
              onChange={(e) => setProjDesc(e.target.value)}
            />
          </Field>

          {createMode === "novel_text" && (
            <Field label="粘贴小说或剧本全文（自动识别「第X章/第X集/Chapter X」拆分为有序章节）">
              <Textarea
                rows={7}
                placeholder={"第1章 风雪破庙\n荒山夜雪，沈青璃按剑独立……\n\n第2章 霜华出鞘\n木门轰然炸裂……"}
                value={novelText}
                onChange={(e) => setNovelText(e.target.value)}
              />
            </Field>
          )}

          {createMode === "video_teardown" && (
            <Field label="粘贴拉片时间码或逐镜文案（每行一镜，自动生成 10 列逐镜拆解表）">
              <Textarea
                rows={6}
                placeholder={"黄金3秒特写：女主顶开剑鞘寒芒映亮冷眸\n中景反打：灰袍僧人拨动佛珠预警十步合围\n全景爆点：古庙木门炸碎群敌逼近"}
                value={teardownText}
                onChange={(e) => setTeardownText(e.target.value)}
              />
            </Field>
          )}
        </div>
      </Dialog>
    </div>
  );
}
