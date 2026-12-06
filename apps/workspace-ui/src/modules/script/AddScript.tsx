import { useEffect, useState } from "react";
import { CheckCircle2, CloudUpload, Eye, FileUp, Save, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg, readFileAsDataUrl } from "@/core/api";
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  EmptyState,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  Table,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { Remote831Bar } from "./Remote831Bar";
import {
  DEFAULT_SAMPLE_SCRIPT,
  useScriptStore,
  type ParsedUploadChapter,
  type ParsedUploadScript,
  type ScriptProject,
  type UploadRemoteScriptResult,
} from "./scriptStore";
import s from "./script.module.css";

export default function AddScript({ tool }: ToolPageProps) {
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const title = useScriptStore((st) => st.addDraftTitle);
  const body = useScriptStore((st) => st.addDraftBody);
  const setAddDraft = useScriptStore((st) => st.setAddDraft);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);

  const [fileName, setFileName] = useState("");
  const [preserveChapters, setPreserveChapters] = useState(false);
  const [continueMode, setContinueMode] = useState(false);

  const [parsed, setParsed] = useState<ParsedUploadScript | null>(null);
  const [uploadRes, setUploadRes] = useState<UploadRemoteScriptResult | null>(null);
  const [busyMode, setBusyMode] = useState<"" | "parse" | "upload" | "local">("");
  const [dragOver, setDragOver] = useState(false);

  useEffect(() => {
    void loadMeta();
  }, [loadMeta]);

  const parseWithBackend = async (payload: { fileName?: string; fileBase64?: string; rawText?: string; preserve?: boolean }) => {
    setBusyMode("parse");
    setUploadRes(null);
    try {
      const res = await api.post<{ parsed: ParsedUploadScript; decodedText: string }>("/api/v1/831/remote/scripts/parse", {
        fileName: payload.fileName || "",
        fileBase64: payload.fileBase64 || "",
        rawText: payload.rawText || "",
        preserveChapters: payload.preserve !== undefined ? payload.preserve : preserveChapters,
      });
      setParsed(res.parsed);
      if (res.decodedText) {
        setAddDraft({ body: res.decodedText });
      }
      toast.success(
        `解析通过：识别 ${res.parsed.stats.sourceUnits} 个场次 → 生成 ${res.parsed.stats.outputChapters} 章（合计 ${res.parsed.stats.totalWordCount} 字）`
      );
    } catch (e) {
      setParsed(null);
      toast.error(errMsg(e));
    } finally {
      setBusyMode("");
    }
  };

  const importLocalFile = async (file: File) => {
    try {
      const nextTitle = file.name.replace(/\.[^.]+$/, "");
      setFileName(file.name);
      if (!title.trim()) setAddDraft({ title: nextTitle });
      // Send raw bytes as base64 to Go backend so .docx (vanish/del/moveFrom skip), GB18030, RTF, HTML all decode identically!
      const dataUrl = await readFileAsDataUrl(file);
      await parseWithBackend({ fileName: file.name, fileBase64: dataUrl });
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const [pickFile, fileInputNode] = useFilePicker(
    (files) => {
      if (files[0]) void importLocalFile(files[0]);
    },
    { accept: ".docx,.txt,.md,.rtf,.html,.htm" }
  );

  const handleUploadRemote = async () => {
    if (!creationId) {
      toast.warning("请先在上方登录 w2.831xz.com 并选择要上传的目标作品");
      return;
    }
    if (!parsed?.chapters?.length && !body.trim()) {
      toast.warning("请先导入 .docx/.txt 剧本或粘贴正文并完成解析");
      return;
    }
    setBusyMode("upload");
    setUploadRes(null);
    try {
      const res = await api.post<{ result: UploadRemoteScriptResult }>("/api/v1/831/remote/scripts/upload", {
        creationId,
        rawText: parsed?.chapters?.length ? "" : body,
        chapters: parsed?.chapters || undefined,
        preserveChapters,
        continueMode,
      });
      setUploadRes(res.result);
      toast.success(res.result.message);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyMode("");
    }
  };

  const handleSaveLocalLibrary = async () => {
    if (!body.trim()) {
      toast.warning("请先输入或导入剧本正文");
      return;
    }
    setBusyMode("local");
    try {
      const res = await api.post<{ project: ScriptProject }>("/api/v1/831/scripts/add", {
        title: title.trim() || fileName.replace(/\.[^.]+$/, "") || "本地导入剧本",
        manuscript: body,
        previewOnly: false,
      });
      setSelectedProjectId(res.project.id);
      await loadMeta({ force: true });
      toast.success(`已同步保存至本地共享剧本文库（共 ${(res.project.chapters || []).length} 章）`);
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
        description="支持 .docx（自动跳过隐藏文字/修订删除防幽灵场次）与 .txt/.md/.rtf/.html（UTF-8/GB18030），按 831 精确字数 1500 字标点均衡拆章并真上传核验"
        actions={
          <>
            <Button variant="primary" icon={<FileUp />} onClick={pickFile}>
              导入 .docx / .txt 剧本
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                setAddDraft({ title: "风雪断魂刀·测试样稿", body: DEFAULT_SAMPLE_SCRIPT });
                void parseWithBackend({ rawText: DEFAULT_SAMPLE_SCRIPT });
              }}
            >
              填入场次样稿
            </Button>
          </>
        }
      />

      <Remote831Bar />

      <div className="hh-col hh-gap-4">
        <Panel
          title="剧本导入与 831 拆章配置"
          subtitle={fileName ? `已加载文件：${fileName}` : "支持直接拖拽 .docx / .txt / .md / .rtf / .html 文件到下方"}
          footer={
            <div className={s.actionRow} style={{ width: "100%" }}>
              <div className={s.checkRow}>
                <Checkbox
                  label="保留原章不拆分（仅标注 >2000 字）"
                  checked={preserveChapters}
                  onChange={(v) => {
                    setPreserveChapters(v);
                    if (body.trim()) void parseWithBackend({ rawText: body, preserve: v });
                  }}
                />
                <Checkbox
                  label="继续添加模式（自动跳过网页已有最大场次）"
                  checked={continueMode}
                  onChange={setContinueMode}
                />
              </div>
              <div className={s.actionGroup}>
                <Button icon={<Eye />} loading={busyMode === "parse"} onClick={() => parseWithBackend({ rawText: body })}>
                  精确解析与 1500 字拆章预览
                </Button>
                <Button icon={<Save />} loading={busyMode === "local"} onClick={handleSaveLocalLibrary}>
                  存本地库
                </Button>
                <Button variant="primary" icon={<CloudUpload />} loading={busyMode === "upload"} onClick={handleUploadRemote}>
                  {continueMode ? "继续真上传至 w2.831xz.com" : "真上传至空白作品并回读核验"}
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
              if (f) void importLocalFile(f);
            }}
            style={dragOver ? { outline: "2px dashed var(--accent)", outlineOffset: 6, borderRadius: "var(--r-sm)" } : undefined}
          >
            <Alert tone={continueMode ? "info" : "warning"}>
              {continueMode
                ? "继续添加模式：将自动扫描 831 网页已有最大场次，跳过之前已上传章节，仅追加后续新场次，每 10 章回读核验。"
                : "全新作品上传模式：上传前将严格审计 831 作品必须仅有“第1章”，防止误把剧本叠加到已有作品上！"}
            </Alert>
            <Field label="剧本备注名（可选）">
              <Input value={title} onChange={(e) => setAddDraft({ title: e.target.value })} placeholder="例如：风雪断魂刀" />
            </Field>
            <Field label="剧本正文（必须含 场次：1-01 格式）" required>
              <Textarea
                rows={10}
                value={body}
                onChange={(e) => setAddDraft({ body: e.target.value })}
                placeholder="拖入 .docx / .txt 文件，或粘贴包含「场次：1-01」标记的完整剧本正文…"
                style={{ lineHeight: 1.65 }}
              />
            </Field>
          </div>
        </Panel>

        {uploadRes && (
          <Panel
            title="w2.831xz.com 真实上传与回读核验结果"
            subtitle={uploadRes.message}
            icon={<CheckCircle2 />}
            flush
          >
            <Table
              flush
              compact
              data={uploadRes.outcomes || []}
              rowKey={(r, i) => `${r.title}-${i}`}
              columns={[
                { key: "title", title: "章节标题", width: 130, render: (r) => <span className={s.code}>{r.title}</span> },
                { key: "wordCount", title: "831 精确字数", width: 120, numeric: true, render: (r) => `${r.wordCount} 字` },
                {
                  key: "state",
                  title: "核验状态",
                  width: 150,
                  render: (r) => (
                    <Badge tone={r.state === "failed" ? "danger" : r.state === "skipped" ? "info" : "success"} dot>
                      {r.state === "uploaded"
                        ? "已上传并回读一致"
                        : r.state === "updated_fallback"
                          ? "update兜底修正通过"
                          : r.state === "skipped"
                            ? "续传已跳过"
                            : "失败"}
                    </Badge>
                  ),
                },
                { key: "message", title: "回读详情", render: (r) => <span className="hh-muted">{r.message || "—"}</span> },
              ]}
            />
          </Panel>
        )}

        <Panel
          title="831 拆章预览（精确字数公式 + 标点均衡分段）"
          icon={<Sparkles />}
          subtitle={
            parsed
              ? `原场次 ${parsed.stats.sourceUnits} → 输出 ${parsed.stats.outputChapters} 章 · 拆分 ${parsed.stats.splitUnits} 场 · 合计 ${parsed.stats.totalWordCount} 字`
              : undefined
          }
          flush={Boolean(parsed)}
        >
          {parsed ? (
            <>
              {(parsed.stats.oversizedUnits || []).length > 0 && (
                <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border)" }}>
                  <Alert tone="warning" title={`超过 ${parsed.stats.maximumCount} 字的原场次（${parsed.stats.oversizedUnits.length} 个）`}>
                    {parsed.stats.oversizedUnits.map((u) => `${u.title}(${u.wordCount}字→${u.parts}章)`).join("、")}
                  </Alert>
                </div>
              )}
              <Table<ParsedUploadChapter>
                flush
                compact
                data={parsed.chapters || []}
                rowKey={(c, i) => `${c.title}-${i}`}
                columns={[
                  { key: "title", title: "上传章节名", width: 130, render: (c) => <span className={s.code}>{c.title}</span> },
                  { key: "wordCount", title: "831 字数", width: 110, numeric: true, render: (c) => `${c.wordCount} 字` },
                  {
                    key: "parts",
                    title: "分段",
                    width: 110,
                    render: (c) => (c.parts > 1 ? <Badge tone="info">{c.part}/{c.parts}</Badge> : <Badge tone="success">整场</Badge>),
                  },
                  { key: "preview", title: "首行预览", render: (c) => <span className="hh-muted">{c.content.split("\n")[0]?.slice(0, 80)}</span> },
                ]}
              />
            </>
          ) : (
            <EmptyState
              cat
              title="尚未解析剧本"
              description="导入 .docx / .txt 文件或粘贴剧本后点击「精确解析与 1500 字拆章预览」检查场次编号与字数"
            />
          )}
        </Panel>
      </div>
    </Page>
  );
}
