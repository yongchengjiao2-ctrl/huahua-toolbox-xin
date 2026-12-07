import { Bot, Copy, Download, Edit3, Lock, Music2, Trash2, Waypoints, Zap } from "lucide-react";
import { effectiveUserId, isAdmin } from "@/core/conn";
import { copyText, fmtDateTime } from "@/core/format";
import { Badge, Button, Divider, KeyValue, SectionTitle, Sheet, Tag, toast } from "@/ui";
import type { SkillItem } from "./types";
import s from "./SkillHub.module.css";

interface Props {
  skill: SkillItem | null;
  importing: boolean;
  onClose: () => void;
  onImport: (skill: SkillItem) => void;
  onOpenAIInstall: (skill: SkillItem) => void;
  onDownload: (skill: SkillItem, fmt: "zip" | "md" | "json") => void;
  onEdit: (skill: SkillItem) => void;
  onDelete: (skill: SkillItem) => void;
}

export function SkillDetailSheet({
  skill,
  importing,
  onClose,
  onImport,
  onOpenAIInstall,
  onDownload,
  onEdit,
  onDelete,
}: Props) {
  if (!skill) return null;

  const isSop = skill.kind === "workflow_sop";
  const isBgmSkill = skill.id === "builtin_skill_bgm_recommender" || (skill.slug || "").includes("bgm");
  const canManage = !skill.builtIn && (isAdmin() || (skill.authorId && skill.authorId === effectiveUserId()));
  const steps = skill.sopSteps || [];
  const nodes = skill.canvasNodes || [];
  const edges = skill.canvasEdges || [];

  const handleCopyPrompt = async () => {
    if (!skill.promptTemplate) return;
    const ok = await copyText(skill.promptTemplate);
    if (ok) toast.success("已复制核心提示词模板");
    else toast.error("复制失败");
  };

  return (
    <Sheet
      open={Boolean(skill)}
      onClose={onClose}
      title={skill.name}
      width={560}
      actions={
        canManage ? (
          <div className="hh-row hh-gap-1">
            <Button size="sm" variant="ghost" icon={<Edit3 />} onClick={() => onEdit(skill)}>
              编辑
            </Button>
            <Button size="sm" variant="danger-ghost" icon={<Trash2 />} onClick={() => onDelete(skill)}>
              删除
            </Button>
          </div>
        ) : undefined
      }
      footer={
        <div className="hh-row-wrap hh-between hh-gap-2" style={{ width: "100%" }}>
          <div className="hh-row hh-gap-1">
            <Button size="sm" icon={<Download />} onClick={() => onDownload(skill, "zip")}>
              .zip
            </Button>
            <Button size="sm" icon={<Download />} onClick={() => onDownload(skill, "md")}>
              .md
            </Button>
            <Button size="sm" icon={<Download />} onClick={() => onDownload(skill, "json")}>
              .json
            </Button>
          </div>
          <div className="hh-row-wrap hh-gap-2">
            <Button size="sm" variant="soft" icon={<Zap />} loading={importing} onClick={() => onImport(skill)}>
              入影策画布
            </Button>
            <Button variant="primary" size="sm" icon={<Bot />} onClick={() => onOpenAIInstall(skill)}>
              一键导入 AI 工具
            </Button>
          </div>
        </div>
      }
    >
      <div className="hh-col hh-gap-4">
        <div className="hh-row-wrap hh-gap-2">
          <Badge tone={isSop ? "info" : "accent"}>{isSop ? "流程规范 SOP" : "Agent Skill"}</Badge>
          <Badge tone="neutral">{skill.category || "通用工具"}</Badge>
          {isBgmSkill && (
            <Badge tone="success" icon={<Music2 size={11} />}>
              原 BGM 推荐库已融合 · 配合 AI Agent 使用
            </Badge>
          )}
          {skill.visibility === "paid_cloud_only" && (
            <Badge tone="warning" icon={<Lock size={11} />}>
              云端核心规范
            </Badge>
          )}
          {skill.visibility === "team" && <Badge tone="neutral">团队共享</Badge>}
          {skill.visibility === "local" && (
            <Badge tone="success" icon={<Lock size={11} />}>
              本地私存
            </Badge>
          )}
          {skill.builtIn && <Badge tone="success">官方内置</Badge>}
        </div>

        <KeyValue
          items={[
            ["版本", `v${skill.version || "1.0.0"}`],
            ["作者", skill.authorName || "团队"],
            ["数据统计", `导入 ${skill.importsCount || 0} · 下载 ${skill.downloads || 0} · 点赞 ${skill.likes || 0}`],
            ["更新时间", fmtDateTime(skill.updatedAt || skill.createdAt)],
          ]}
        />

        {(skill.tags || []).length > 0 && (
          <div className={s.tagRow}>
            {skill.tags!.map((t) => (
              <Tag key={t}>#{t}</Tag>
            ))}
          </div>
        )}

        <div>
          <SectionTitle>用途与核心说明</SectionTitle>
          <div className={s.guideBox}>{skill.purpose || "暂无说明"}</div>
        </div>

        {skill.usageGuide && (
          <div>
            <SectionTitle>使用指南与制作规范</SectionTitle>
            <div className={s.guideBox}>{skill.usageGuide}</div>
          </div>
        )}

        {skill.promptTemplate && (
          <div>
            <SectionTitle
              actions={
                <Button size="sm" variant="ghost" icon={<Copy />} onClick={handleCopyPrompt}>
                  复制模板
                </Button>
              }
            >
              核心提示词模板
            </SectionTitle>
            <div className={s.promptBox}>{skill.promptTemplate}</div>
          </div>
        )}

        {steps.length > 0 && (
          <div>
            <Divider label={`SOP 标准步骤（${steps.length} 步）`} />
            <div className="hh-col hh-gap-2" style={{ marginTop: 10 }}>
              {steps.map((st, i) => (
                <div key={st.stepNo || i} className={s.stepCard}>
                  <div className="hh-row-wrap hh-between hh-gap-2">
                    <strong>
                      Step {st.stepNo || i + 1} · {st.title}
                    </strong>
                    <div className="hh-row hh-gap-1">
                      {st.role && <Badge tone="neutral">{st.role}</Badge>}
                      {st.recommendedModel && <Badge tone="accent">{st.recommendedModel}</Badge>}
                    </div>
                  </div>
                  {st.actionDetail && <div className="hh-small hh-muted">{st.actionDetail}</div>}
                  {(st.inputSpec || st.outputSpec || st.qualityGate) && (
                    <div className="hh-xs hh-subtle hh-col hh-gap-1">
                      {st.inputSpec && <span>输入：{st.inputSpec}</span>}
                      {st.outputSpec && <span>产出：{st.outputSpec}</span>}
                      {st.qualityGate && <span>验收标准：{st.qualityGate}</span>}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}

        {nodes.length > 0 && (
          <div>
            <Divider label={`画布节点模板（${nodes.length} 节点 · ${edges.length} 连线）`} />
            <div className="hh-col hh-gap-2" style={{ marginTop: 10 }}>
              {nodes.map((nd) => (
                <div key={nd.id} className={s.nodeItem}>
                  <div className="hh-row hh-between hh-gap-2">
                    <span className="hh-row hh-gap-1 hh-strong hh-small">
                      <Waypoints size={13} />
                      {nd.title || nd.id}
                    </span>
                    <div className="hh-row hh-gap-1">
                      <Badge tone="info">{nd.kind}</Badge>
                      {nd.selectedModel && <Badge tone="accent">{nd.selectedModel}</Badge>}
                    </div>
                  </div>
                  {nd.prompt && <div className="hh-xs hh-muted">{nd.prompt}</div>}
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </Sheet>
  );
}
