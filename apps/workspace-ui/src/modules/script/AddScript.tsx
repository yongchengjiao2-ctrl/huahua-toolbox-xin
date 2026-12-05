import { useEffect, useState } from "react";
import { BookOpenText, ChartPie, Eye, FileUp, Save, Sparkles, Users } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { navigate } from "@/core/router";
import {
  Alert,
  Badge,
  Button,
  EmptyState,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  Table,
  Tag,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { DEFAULT_SAMPLE_SCRIPT, useScriptStore, type ScriptChapter, type ScriptProject } from "./scriptStore";
import s from "./script.module.css";

export default function AddScript({ tool }: ToolPageProps) {
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const title = useScriptStore((st) => st.addDraftTitle);
  const body = useScriptStore((st) => st.addDraftBody);
  const preview = useScriptStore((st) => st.addPreview);
  const setAddDraft = useScriptStore((st) => st.setAddDraft);
  const setAddPreview = useScriptStore((st) => st.setAddPreview);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);

  const [busyMode, setBusyMode] = useState<"" | "preview" | "save">("");
  const [savedProjectId, setSavedProjectId] = useState("");
  const [dragOver, setDragOver] = useState(false);

  useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  const importLocalFile = async (file: File) => {
    try {
      const txt = await file.text();
      const nextTitle = file.name.replace(/\.[^.]+$/, "");
      setAddDraft({ title: nextTitle, body: txt });
      toast.success(`已导入本地剧本《${nextTitle}》（${txt.length} 字）`);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const [pickFile, fileInputNode] = useFilePicker(
    (files) => {
      if (files[0]) importLocalFile(files[0]);
    },
    { accept: ".txt,.md" }
  );

  const runAddScript = async (previewOnly: boolean) => {
    const cleanTitle = title.trim();
    if (!body.trim()) {
      toast.warning("请先输入或导入剧本文稿正文");
      return;
    }
    setBusyMode(previewOnly ? "preview" : "save");
    try {
      const res = await api.post<{ project: ScriptProject }>("/api/v1/831/scripts/add", {
        title: cleanTitle,
        manuscript: body,
        previewOnly,
      });
      setAddPreview(res.project);
      const chapCount = res.project?.chapters?.length || 0;
      if (!previewOnly) {
        setSelectedProjectId(res.project.id);
        setSavedProjectId(res.project.id);
        await loadMeta({ force: true });
        toast.success(`已入库《${res.project.title}》（共 ${chapCount} 章），可在「批量分析」和「剧本查看器」中直接使用`);
      } else {
        toast.success(`拆章预览完成：共 ${chapCount} 章，剧本正文已完整保留`);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyMode("");
    }
  };

  return (
    <Page className={s.cq}>
      {fileInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持粘贴文稿或导入 .txt / .md 文件，自动识别章节、角色对白与 7.2 场次分镜并入库"
        actions={
          <>
            <Button icon={<FileUp />} onClick={pickFile}>
              导入本地文稿
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                setAddDraft({ title: "《断魂刀外传·新上传剧本》", body: DEFAULT_SAMPLE_SCRIPT });
                toast.info("已恢复示例剧本文稿");
              }}
            >
              填入示例
            </Button>
          </>
        }
      />

      <div className="hh-col hh-gap-4">
        <Panel
          title="剧本文稿编辑"
          subtitle={`当前 ${body.length} 字 · 支持拖入 .txt / .md 文件`}
          footer={
            <div className={s.actionRow} style={{ width: "100%" }}>
              <span className="hh-small hh-subtle">
                自动识别「第 X 章」「场次 X-Y」与【镜头 N】时间轴，避免将 0-6 秒时间轴误判为章节号
              </span>
              <div className={s.actionGroup}>
                <Button icon={<Eye />} loading={busyMode === "preview"} onClick={() => runAddScript(true)}>
                  结构化拆章预览
                </Button>
                <Button variant="primary" icon={<Save />} loading={busyMode === "save"} onClick={() => runAddScript(false)}>
                  保存至共享剧本文库
                </Button>
              </div>
            </div>
          }
        >
          <div
            className="hh-col hh-gap-3"
            onDragOver={(e) => {
              e.preventDefault();
              setDragOver(true);
            }}
            onDragLeave={() => setDragOver(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragOver(false);
              const f = e.dataTransfer.files?.[0];
              if (f) importLocalFile(f);
            }}
            style={
              dragOver
                ? { outline: "2px dashed var(--accent)", outlineOffset: 6, borderRadius: "var(--r-sm)" }
                : undefined
            }
          >
            <Field label="剧本名称" required>
              <Input
                value={title}
                onChange={(e) => setAddDraft({ title: e.target.value })}
                placeholder="例如：《断魂刀外传·新上传剧本》"
              />
            </Field>
            <Field label="剧本正文（含章节标题、对白与分镜提示）" required>
              <Textarea
                rows={11}
                value={body}
                onChange={(e) => setAddDraft({ body: e.target.value })}
                placeholder="粘贴完整剧本文稿，或直接将本地 .txt / .md 文件拖拽到此区域…"
                style={{ lineHeight: 1.65 }}
              />
            </Field>
          </div>
        </Panel>

        {savedProjectId && (
          <Alert
            tone="success"
            title="剧本已入库至 831 共享文库"
            actions={
              <div className={s.actionGroup}>
                <Button size="sm" icon={<ChartPie />} onClick={() => navigate("831-batch-analysis")}>
                  前往批量分析
                </Button>
                <Button size="sm" icon={<BookOpenText />} onClick={() => navigate("script-viewer")}>
                  在剧本查看器打开
                </Button>
              </div>
            }
          >
            已自动设为当前选中项目，所有 831 窗口可直接使用该剧本。
          </Alert>
        )}

        <Panel
          title="结构化拆章解析结果"
          icon={<Sparkles />}
          subtitle={
            preview
              ? `共拆出 ${(preview.chapters || []).length} 章 · 识别 ${(preview.characters || []).length} 位角色`
              : undefined
          }
          flush={Boolean(preview)}
        >
          {preview ? (
            <>
              <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                <div className="hh-row-wrap">
                  <span className="hh-small hh-muted hh-row" style={{ gap: 4 }}>
                    <Users size={14} /> 识别角色：
                  </span>
                  {(preview.characters || []).length > 0 ? (
                    preview.characters.map((ch) => <Tag key={ch}>{ch}</Tag>)
                  ) : (
                    <span className="hh-small hh-subtle">暂未识别到角色对白</span>
                  )}
                </div>
              </div>
              <Table<ScriptChapter>
                flush
                compact
                data={preview.chapters || []}
                rowKey={(c, i) => c.id || `${c.code}-${i}`}
                empty="未解析到章节"
                columns={[
                  {
                    key: "code",
                    title: "章节号",
                    width: 110,
                    render: (c) => <span className={s.code}>{c.code}</span>,
                  },
                  {
                    key: "name",
                    title: "章节标题",
                    render: (c) => <span className="hh-strong">{c.name}</span>,
                  },
                  {
                    key: "lines",
                    title: "对白 / 动作行数",
                    width: 140,
                    numeric: true,
                    sortValue: (c) => (c.lines || []).length,
                    render: (c) => `${(c.lines || []).length} 行`,
                  },
                  {
                    key: "shots",
                    title: "结构化分镜数",
                    width: 140,
                    numeric: true,
                    sortValue: (c) => (c.shots || []).length,
                    render: (c) => (
                      <Badge tone={(c.shots || []).length > 0 ? "success" : "warning"}>
                        {(c.shots || []).length} 镜
                      </Badge>
                    ),
                  },
                ]}
              />
            </>
          ) : (
            <EmptyState
              cat
              title="尚未解析剧本"
              description="点击「结构化拆章预览」可先核对章节与角色，再正式保存至剧本文库"
            />
          )}
        </Panel>
      </div>
    </Page>
  );
}
