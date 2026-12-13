import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Bot,
  Check,
  CheckCircle2,
  Copy,
  FolderOpen,
  RefreshCw,
  Sparkles,
  Wand2,
  XCircle,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { copyText } from "@/core/format";
import { Alert, Badge, Button, Checkbox, Dialog, LoadingBlock, toast } from "@/ui";
import type { AIToolInstallResult, AIToolTarget, SkillItem } from "./types";
import s from "./SkillHub.module.css";

const FALLBACK_AI_TARGETS: AIToolTarget[] = [
  { id: "claude", name: "Claude Code", description: "~/.claude/skills", skillsDir: "~/.claude/skills", detected: false, kind: "disk" },
  { id: "codex", name: "Codex CLI", description: "~/.codex/skills", skillsDir: "~/.codex/skills", detected: false, kind: "disk" },
  { id: "cursor", name: "Cursor", description: "~/.cursor/skills", skillsDir: "~/.cursor/skills", detected: false, kind: "disk" },
  { id: "windsurf", name: "Windsurf", description: "~/.codeium/windsurf/skills", skillsDir: "~/.codeium/windsurf/skills", detected: false, kind: "disk" },
  { id: "antigravity", name: "Antigravity", description: "~/.gemini/config/skills", skillsDir: "~/.gemini/config/skills", detected: false, kind: "disk" },
  { id: "openclaw", name: "OpenClaw", description: "~/.openclaw/skills", skillsDir: "~/.openclaw/skills", detected: false, kind: "disk" },
  { id: "agents", name: "通用 Agent 目录", description: "~/.agents/skills", skillsDir: "~/.agents/skills", detected: false, kind: "disk" },
  { id: "yingce", name: "影策无限画布", description: "影策本地 Skill 目录", skillsDir: "", detected: false, kind: "yingce" },
];

const CORE_FOUR_IDS = new Set(["claude", "codex", "cursor"]);

function buildLocalPromptBundle(skill: SkillItem): string {
  const lines: string[] = [];
  lines.push(`# ${skill.name}`);
  lines.push("");
  if (skill.purpose) {
    lines.push("## 适用场景与目标");
    lines.push(skill.purpose);
    lines.push("");
  }
  if (skill.usageGuide) {
    lines.push("## 使用说明与执行规范");
    lines.push(skill.usageGuide);
    lines.push("");
  }
  if (skill.sopSteps && skill.sopSteps.length > 0) {
    lines.push("## 标准执行步骤 (SOP)");
    skill.sopSteps.forEach((st, idx) => {
      lines.push(`${st.stepNo || idx + 1}. **${st.title}**${st.role ? ` (${st.role})` : ""}`);
      if (st.inputSpec) lines.push(`   - 输入：${st.inputSpec}`);
      if (st.actionDetail) lines.push(`   - 动作：${st.actionDetail}`);
      if (st.outputSpec) lines.push(`   - 输出：${st.outputSpec}`);
      if (st.qualityGate) lines.push(`   - 验收：${st.qualityGate}`);
    });
    lines.push("");
  }
  if (skill.promptTemplate) {
    lines.push("## 核心系统提示词");
    lines.push(skill.promptTemplate);
  }
  return lines.join("\n").trim();
}

interface Props {
  skill: SkillItem | null;
  onClose: () => void;
  onInstalled?: () => void;
}

export function AIToolInstallDialog({ skill, onClose, onInstalled }: Props) {
  const [targets, setTargets] = useState<AIToolTarget[]>([]);
  const [loadingTargets, setLoadingTargets] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  const [installingMode, setInstallingMode] = useState<"" | "all" | "selected">("");
  const [result, setResult] = useState<AIToolInstallResult | null>(null);
  const [installError, setInstallError] = useState("");
  const [copiedPrompt, setCopiedPrompt] = useState(false);

  const loadTargets = useCallback(async () => {
    setLoadingTargets(true);
    try {
      const res = await api.get<{ targets?: AIToolTarget[] }>("/api/v1/skills/ai-targets", {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      });
      const list = Array.isArray(res?.targets) && res.targets.length > 0 ? res.targets : FALLBACK_AI_TARGETS;
      setTargets(list);
      // 只默认勾选本机已安装的 AI 工具；未安装的不导入
      setSelectedIds(new Set(list.filter((t) => t.detected).map((t) => t.id)));
    } catch {
      setTargets(FALLBACK_AI_TARGETS);
      setSelectedIds(new Set());
    } finally {
      setLoadingTargets(false);
    }
  }, []);

  useEffect(() => {
    if (!skill) return;
    setResult(null);
    setInstallError("");
    setCopiedPrompt(false);
    void loadTargets();
  }, [skill?.id, loadTargets]);

  const detectedCount = useMemo(() => targets.filter((t) => t.detected).length, [targets]);

  const toggleTarget = (id: string, checked: boolean) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const handleInstall = async (mode: "all" | "selected") => {
    if (!skill) return;
    const chosen = mode === "all" ? targets.filter((t) => t.detected).map((t) => t.id) : Array.from(selectedIds);
    if (chosen.length === 0) {
      toast.warning(detectedCount === 0 ? "这台电脑上没有检测到可导入的 AI 工具" : "请至少勾选一个 AI 工具");
      return;
    }
    setInstallingMode(mode);
    setInstallError("");
    try {
      const res = await api.post<{ result?: AIToolInstallResult }>("/api/v1/skills/install-ai", {
        skillId: skill.id,
        targets: chosen,
      });
      const out = res?.result || null;
      setResult(out);
      if (out) {
        if (out.succeededCount === out.totalTargets) {
          toast.success(`已成功导入「${skill.name}」到全部 ${out.succeededCount} 个 AI 工具！`);
        } else if (out.succeededCount > 0) {
          toast.success(`已完成导入：${out.succeededCount} / ${out.totalTargets} 个 AI 工具成功写入`);
        } else {
          toast.error("未能写入任何 AI 工具目录，请查看下方详细结果");
        }
      }
      onInstalled?.();
    } catch (e) {
      const msg = errMsg(e);
      setInstallError(msg);
      toast.error("导入 AI 工具失败：" + msg);
    } finally {
      setInstallingMode("");
    }
  };

  const handleCopyWebPrompt = async () => {
    if (!skill) return;
    const text = result?.promptBundle || buildLocalPromptBundle(skill);
    const ok = await copyText(text);
    if (ok) {
      setCopiedPrompt(true);
      toast.success("已复制，可粘贴到网页版 AI（如 DeepSeek、ChatGPT）中使用");
      window.setTimeout(() => setCopiedPrompt(false), 2600);
    } else {
      toast.error("复制失败，请手动复制");
    }
  };

  if (!skill) return null;

  return (
    <Dialog
      open={Boolean(skill)}
      onClose={onClose}
      size="lg"
      icon={<Bot size={18} style={{ color: "var(--accent-text)" }} />}
      title={`一键导入 AI 工具 · ${skill.name}`}
      description="自动写入标准 SKILL.md（含附属脚本与规范资源）到主流 AI 编程/创作工具技能目录，支持网页端一键复制提示词"
      footerBetween
      footer={
        <>
          <Button
            size="sm"
            variant="soft"
            icon={copiedPrompt ? <Check size={14} /> : <Copy size={14} />}
            onClick={() => void handleCopyWebPrompt()}
          >
            {copiedPrompt ? "已复制提示词" : "复制提示词（网页版 AI 用）"}
          </Button>
          <div className="hh-row-wrap hh-gap-2">
            <Button size="sm" variant="ghost" onClick={onClose}>
              关闭
            </Button>
            <Button
              size="sm"
              variant="secondary"
              icon={<Wand2 size={14} />}
              loading={installingMode === "selected"}
              disabled={Boolean(installingMode) || selectedIds.size === 0}
              onClick={() => void handleInstall("selected")}
            >
              导入已选工具 ({selectedIds.size})
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={<Sparkles size={14} />}
              loading={installingMode === "all"}
              disabled={Boolean(installingMode) || detectedCount === 0}
              onClick={() => void handleInstall("all")}
            >
              导入全部已安装 ({detectedCount})
            </Button>
          </div>
        </>
      }
    >
      <div className="hh-col hh-gap-3">
        {/* 快捷选择与状态栏 */}
        <div className={s.aiToolbar}>
          <div className="hh-row-wrap hh-gap-2">
            <Badge tone={detectedCount > 0 ? "success" : "neutral"} dot>
              {detectedCount > 0 ? `本机已安装 ${detectedCount} 个` : "本机未检测到可导入的 AI 工具"}
            </Badge>
            {skill.id === "builtin_skill_bgm_recommender" && (
              <Badge tone="info">将同步打包 BGM 推荐规则资源</Badge>
            )}
          </div>
          <div className="hh-row hh-gap-1">
            <Button
              size="sm"
              variant="ghost"
              icon={<RefreshCw size={12} />}
              loading={loadingTargets}
              onClick={() => void loadTargets()}
            >
              重检
            </Button>
          </div>
        </div>

        {loadingTargets && targets.length === 0 ? (
          <LoadingBlock rows={4} label="正在检测本机 AI 工具…" />
        ) : (
          <div className={s.aiTargetGrid}>
            {targets.map((t) => {
              const checked = selectedIds.has(t.id);
              const isCore = CORE_FOUR_IDS.has(t.id);
              const outcome = result?.outcomes?.find((o) => o.targetId === t.id);

              return (
                <div
                  key={t.id}
                  className={`${s.aiTargetCard} ${checked ? s.aiTargetCardChecked : ""} ${
                    outcome ? (outcome.ok ? s.aiTargetCardOk : s.aiTargetCardErr) : ""
                  }`}
                  style={t.detected ? undefined : { opacity: 0.5, cursor: "not-allowed" }}
                  onClick={() => t.detected && toggleTarget(t.id, !checked)}
                >
                  <div className="hh-row hh-between hh-gap-2" style={{ alignItems: "flex-start" }}>
                    <div
                      className="hh-row hh-gap-2"
                      style={{ minWidth: 0 }}
                      onClick={(e) => e.stopPropagation()}
                    >
                      <Checkbox checked={checked} disabled={!t.detected} onChange={(v) => toggleTarget(t.id, v)} />
                      <div className="hh-col" style={{ minWidth: 0, gap: 2 }}>
                        <div className="hh-row-wrap hh-gap-1">
                          <strong className="hh-small">{t.name}</strong>
                          {isCore && <Badge tone="accent">推荐</Badge>}
                        </div>
                      </div>
                    </div>
                    <Badge tone={t.detected ? "success" : "neutral"} dot={t.detected}>
                      {t.detected ? "已安装" : "未安装"}
                    </Badge>
                  </div>

                  <div className="hh-xs hh-muted" style={{ lineHeight: 1.45 }}>
                    {t.description}
                  </div>

                  {t.skillsDir && (
                    <div className={s.aiTargetPath} title={t.skillsDir}>
                      <FolderOpen size={11} style={{ flexShrink: 0 }} />
                      <span className="hh-ellipsis hh-mono">{t.skillsDir}</span>
                    </div>
                  )}

                  {outcome && (
                    <div className={s.aiOutcomeRow}>
                      {outcome.ok ? (
                        <span className="hh-row hh-gap-1 hh-xs" style={{ color: "var(--success)" }}>
                          <CheckCircle2 size={13} />
                          已写入 {outcome.filesWritten || 1} 文件
                        </span>
                      ) : (
                        <span className="hh-row hh-gap-1 hh-xs hh-danger">
                          <XCircle size={13} />
                          {outcome.error || "写入失败"}
                        </span>
                      )}
                      {outcome.ok && outcome.installedDir && (
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<Copy size={11} />}
                          onClick={(e) => {
                            e.stopPropagation();
                            void copyText(outcome.installedDir || "").then(() =>
                              toast.success(`已复制 ${t.name} 安装路径`)
                            );
                          }}
                        >
                          复制路径
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}

        {installError && (
          <Alert tone="danger" title="导入异常">
            {installError}
          </Alert>
        )}

        {result && (
          <Alert
            tone={result.succeededCount === result.totalTargets ? "success" : result.succeededCount > 0 ? "info" : "warning"}
            title={`导入结果：${result.succeededCount} / ${result.totalTargets} 个 AI 工具已成功落盘`}
          >
            <div className="hh-col hh-gap-2">
              <span className="hh-xs">
                已写入 <code>{result.slug}/SKILL.md</code>，重启对应 AI 工具后即可使用。
              </span>
              <div className={s.aiResultList}>
                {result.outcomes.map((o) => (
                  <div key={o.targetId} className={s.aiResultLine}>
                    <Badge tone={o.ok ? "success" : "danger"}>{o.targetName}</Badge>
                    <span className="hh-xs hh-mono hh-ellipsis" title={o.installedDir || o.error || ""}>
                      {o.ok ? o.installedDir || "已同步完成" : o.error || "安装失败"}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          </Alert>
        )}
      </div>
    </Dialog>
  );
}
