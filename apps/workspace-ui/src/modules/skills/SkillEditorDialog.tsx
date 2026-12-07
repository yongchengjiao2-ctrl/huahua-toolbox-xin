import { useEffect, useId, useState } from "react";
import { Plus, Save } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { Button, Dialog, Field, FormGrid, Input, Select, Textarea, toast } from "@/ui";
import { DEFAULT_SKILL_CATEGORIES, type SkillCategorySummary, type SkillItem } from "./types";

interface Props {
  open: boolean;
  editing: SkillItem | null;
  categories: SkillCategorySummary[];
  onClose: () => void;
  onSaved: (skill: SkillItem | null) => void;
}

const KIND_OPTIONS = [
  { value: "skill", label: "Skill 技能包" },
  { value: "workflow_sop", label: "流程制作规范 SOP" },
];

const VISIBILITY_OPTIONS = [
  { value: "public", label: "公开共享（支持浏览、下载与导入）" },
  { value: "team", label: "团队共享（仅登录成员可见）" },
  { value: "local", label: "仅自己本地私存（不对外公开，私用连画布）" },
];

export function SkillEditorDialog({ open, editing, categories, onClose, onSaved }: Props) {
  const catListId = useId();
  const [name, setName] = useState("");
  const [kind, setKind] = useState("skill");
  const [category, setCategory] = useState("视频生图工作流");
  const [tagsRaw, setTagsRaw] = useState("");
  const [visibility, setVisibility] = useState("public");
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
      setVisibility("public");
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
        toast.success(`已更新「${cleanName}」`);
      } else {
        res = await api<{ skill?: SkillItem }>("/api/v1/skills", {
          method: "POST",
          body: payload,
        });
        toast.success(`已发布「${cleanName}」到 Skill 技能库`);
      }
      onSaved(res?.skill || null);
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={editing ? `编辑：${editing.name}` : "发布新 Skill / 制作流程规范 SOP"}
      description="发布后支持团队成员打包下载（.zip / .md / .json）并自动合成节点图导入无限画布"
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
            {editing ? "保存修改" : "立即发布入库"}
          </Button>
        </>
      }
    >
      <div className="hh-col hh-gap-3">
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
          <Field label="可见范围">
            <Select value={visibility} options={VISIBILITY_OPTIONS} onChange={(e) => setVisibility(e.target.value)} />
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
