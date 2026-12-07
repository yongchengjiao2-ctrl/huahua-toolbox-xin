import { useEffect, useId, useState } from "react";
import { Globe2, HardDrive, Lock, Plus, Save, Users } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { Badge, Button, Dialog, Field, FormGrid, Input, Select, Textarea, toast } from "@/ui";
import { DEFAULT_SKILL_CATEGORIES, type SkillCategorySummary, type SkillItem } from "./types";

interface Props {
  open: boolean;
  editing: SkillItem | null;
  categories: SkillCategorySummary[];
  onClose: () => void;
  onSaved: (skill: SkillItem | null) => void;
}

type SkillVisibilityChoice = "public" | "local" | "team";

const KIND_OPTIONS = [
  { value: "skill", label: "Skill 技能包" },
  { value: "workflow_sop", label: "流程制作规范 SOP" },
];

const VISIBILITY_CARDS: Array<{
  value: SkillVisibilityChoice;
  title: string;
  desc: string;
  badge: string;
  icon: React.ReactNode;
}> = [
  {
    value: "public",
    title: "🌐 共享给所有人",
    desc: "全员共享技能库可见，支持所有人浏览、打包下载与一键连入画布",
    badge: "public",
    icon: <Globe2 size={15} />,
  },
  {
    value: "local",
    title: "🔒 仅自己私密保存",
    desc: "仅保存在本机/个人技能库，不对外公开，仅自己可见与连入画布",
    badge: "local",
    icon: <Lock size={15} />,
  },
  {
    value: "team",
    title: "👥 仅团队共享",
    desc: "仅当前登录团队成员可见与协作复用",
    badge: "team",
    icon: <Users size={15} />,
  },
];

export function SkillEditorDialog({ open, editing, categories, onClose, onSaved }: Props) {
  const catListId = useId();
  const [name, setName] = useState("");
  const [kind, setKind] = useState("skill");
  const [category, setCategory] = useState("视频生图工作流");
  const [tagsRaw, setTagsRaw] = useState("");
  const [visibility, setVisibility] = useState<SkillVisibilityChoice | "">("");
  const [version, setVersion] = useState("1.0.0");
  const [purpose, setPurpose] = useState("");
  const [usageGuide, setUsageGuide] = useState("");
  const [promptTemplate, setPromptTemplate] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    if (editing) {
      setName(editing.name || "");
      setKind(editing.kind || "skill");
      setCategory(editing.category || "通用工具");
      setTagsRaw((editing.tags || []).join(", "));
      setVisibility(
        editing.visibility === "local" ? "local" : editing.visibility === "team" ? "team" : "public"
      );
      setVersion(editing.version || "1.0.0");
      setPurpose(editing.purpose || "");
      setUsageGuide(editing.usageGuide || "");
      setPromptTemplate(editing.promptTemplate || "");
    } else {
      setName("");
      setKind("skill");
      setCategory("视频生图工作流");
      setTagsRaw("");
      setVisibility("");
      setVersion("1.0.0");
      setPurpose("");
      setUsageGuide("");
      setPromptTemplate("");
    }
  }, [open, editing]);

  const categorySuggestions = Array.from(
    new Set([...DEFAULT_SKILL_CATEGORIES, ...categories.map((c) => c.name).filter(Boolean)])
  );

  const handleSubmit = async () => {
    const cleanName = name.trim();
    const cleanPurpose = purpose.trim();
    if (!cleanName || !cleanPurpose) {
      toast.warning("请填写名称与用途简介");
      return;
    }
    if (!visibility) {
      toast.warning("请明确选择「是否将该技能共享给所有人」（共享给所有人 / 仅自己私密保存 / 仅团队共享）");
      return;
    }

    const tags = tagsRaw
      .split(/[,，]/)
      .map((t) => t.trim())
      .filter(Boolean);

    const payload = {
      name: cleanName,
      kind,
      category: category.trim() || "通用工具",
      purpose: cleanPurpose,
      usageGuide: usageGuide.trim() || cleanPurpose,
      promptTemplate: promptTemplate.trim(),
      tags,
      visibility,
      version: version.trim() || "1.0.0",
    };

    setSaving(true);
    try {
      let res: { skill?: SkillItem };
      if (editing) {
        res = await api<{ skill?: SkillItem }>(`/api/v1/skills/${encodeURIComponent(editing.id)}`, {
          method: "PUT",
          body: payload,
        });
        toast.success(
          `已更新「${cleanName}」（${
            visibility === "local" ? "仅自己私密保存" : visibility === "team" ? "仅团队共享" : "共享给所有人"
          }）`
        );
      } else {
        res = await api<{ skill?: SkillItem }>("/api/v1/skills", {
          method: "POST",
          body: payload,
        });
        toast.success(
          visibility === "local"
            ? `已私密保存「${cleanName}」（仅自己可见）`
            : visibility === "team"
              ? `已发布「${cleanName}」到团队共享技能库`
              : `已发布「${cleanName}」并共享给所有人`
        );
      }
      onSaved(res?.skill || null);
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const submitLabel = editing
    ? "保存修改"
    : visibility === "local"
      ? "仅自己私密保存"
      : visibility === "team"
        ? "发布至团队共享"
        : visibility === "public"
          ? "发布并共享给所有人"
          : "请选择是否共享后入库";

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={editing ? `编辑：${editing.name}` : "发布新 Skill / 制作流程规范 SOP"}
      description="入库前请明确选择「共享给所有人」或「仅自己私密保存」，支持打包下载（.zip / .md / .json）并一键连入无限画布"
      footer={
        <>
          <Button onClick={onClose} disabled={saving}>
            取消
          </Button>
          <Button
            variant="primary"
            icon={editing ? <Save /> : <Plus />}
            loading={saving}
            onClick={handleSubmit}
          >
            {submitLabel}
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-3">
        <Field label="是否将该技能共享给所有人？（必选）" required>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(auto-fit, minmax(190px, 1fr))",
              gap: 10,
            }}
          >
            {VISIBILITY_CARDS.map((card) => {
              const active = visibility === card.value;
              return (
                <button
                  key={card.value}
                  type="button"
                  onClick={() => setVisibility(card.value)}
                  style={{
                    textAlign: "left",
                    padding: "10px 12px",
                    borderRadius: "var(--r-md)",
                    border: active ? "2px solid var(--accent)" : "1px solid var(--border)",
                    background: active ? "var(--accent-soft)" : "var(--surface-2)",
                    color: "var(--text)",
                    cursor: "pointer",
                    display: "flex",
                    flexDirection: "column",
                    gap: 4,
                    transition: "all 0.15s ease",
                  }}
                >
                  <div className="hh-row hh-between hh-gap-1" style={{ width: "100%" }}>
                    <strong className="hh-small" style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                      {card.title}
                    </strong>
                    <Badge tone={active ? "accent" : "neutral"}>{card.badge}</Badge>
                  </div>
                  <span className="hh-xs hh-muted" style={{ lineHeight: 1.45 }}>
                    {card.desc}
                  </span>
                </button>
              );
            })}
          </div>
          <div
            className="hh-row hh-gap-1 hh-xs hh-subtle"
            style={{
              marginTop: 6,
              padding: "6px 10px",
              borderRadius: "var(--r-sm)",
              background: "var(--surface-2)",
              border: "1px dashed var(--border)",
            }}
          >
            <HardDrive size={12} style={{ flexShrink: 0 }} />
            <span>技能存储位置：本机 DataDir/skillhub/skills_store.json · 共享技能同步至服务器共享库</span>
          </div>
        </Field>

        <FormGrid cols={2}>
          <Field label="名称" required>
            <Input
              value={name}
              placeholder="例如：海外霸总漫剧开场三镜头 SOP"
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field label="类型">
            <Select value={kind} options={KIND_OPTIONS} onChange={(e) => setKind(e.target.value)} />
          </Field>
          <Field label="分类">
            <Input
              value={category}
              list={catListId}
              placeholder="分镜剧本 / 剪辑成片SOP…"
              onChange={(e) => setCategory(e.target.value)}
            />
            <datalist id={catListId}>
              {categorySuggestions.map((c) => (
                <option key={c} value={c} />
              ))}
            </datalist>
          </Field>
          <Field label="标签（逗号分隔）">
            <Input value={tagsRaw} placeholder="漫剧, 分镜, Seedance" onChange={(e) => setTagsRaw(e.target.value)} />
          </Field>
          <Field label="版本号">
            <Input value={version} placeholder="1.0.0" onChange={(e) => setVersion(e.target.value)} />
          </Field>
        </FormGrid>

        <Field label="用途与核心说明" required>
          <Input
            value={purpose}
            placeholder="简要说明该 Skill 或制作规范解决什么问题、何时使用"
            onChange={(e) => setPurpose(e.target.value)}
          />
        </Field>

        <Field label="使用指南 / 制作方法规范（Markdown）" required>
          <Textarea
            rows={4}
            value={usageGuide}
            placeholder={"1. 输入原剧本…\n2. 套用角色一致性锚点…\n3. 导出至剪映时间线…"}
            onChange={(e) => setUsageGuide(e.target.value)}
          />
        </Field>

        <Field label="核心提示词模板" hint="可选：一键导入无限画布时自动注入节点 Prompt">
          <Textarea
            rows={3}
            mono
            value={promptTemplate}
            placeholder="可选：输入标准分镜或视觉提示词模板…"
            onChange={(e) => setPromptTemplate(e.target.value)}
          />
        </Field>
      </div>
    </Dialog>
  );
}
