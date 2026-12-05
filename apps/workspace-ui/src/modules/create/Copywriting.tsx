import { useEffect, useState } from "react";
import { Copy, Download, FileText, FileUp, PenLine, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg } from "@/core/api";
import {
  Button,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  Select,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import {
  Advanced,
  GenerationPanel,
  RunBar,
  Workbench,
  copyWithToast,
  downloadText,
  safeName,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface CopywritingResult {
  mode: string;
  title: string;
  lineCount: number;
  charCount: number;
  lines: string[];
  processedText: string;
}

interface CopyDraft {
  mode: string;
  title: string;
  inputText: string;
  maxLineLen: string;
}

const SAMPLE_COPY = `0-3秒：[音效：暴风雪破门声] 林风：“是谁在门外装神弄鬼？”
3-6.5秒：（特写镜头推进）玄冥长老冷笑：“交出断魂残卷，饶你不死！”
6.5-10秒：[屏幕道具：寒冰古卷发光] 沈青衣：“凭你也配染指师门信物！”`;

export default function Copywriting({ tool }: ToolPageProps) {
  const [draft, setDraft] = useSessionState<CopyDraft>("copy:draft", {
    mode: "extract_72_dialogue",
    title: "《风雪断魂刀》第30集台词整理稿",
    inputText: SAMPLE_COPY,
    maxLineLen: "",
  });

  const gen = useGeneration<CopywritingResult>("copy");
  const [editedOutput, setEditedOutput] = useState<string>(() => gen.result?.processedText || "");
  const [exportingDocx, setExportingDocx] = useState(false);

  useEffect(() => {
    if (gen.result?.processedText !== undefined) {
      setEditedOutput(gen.result.processedText);
    }
  }, [gen.result]);

  const patch = (p: Partial<CopyDraft>) => setDraft((prev) => ({ ...prev, ...p }));

  const [pickFile, fileInputNode] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      try {
        const txt = await f.text();
        patch({
          title: f.name.replace(/\.[^.]+$/, ""),
          inputText: txt,
        });
        toast.success(`已导入本地文案《${f.name}》（${txt.length} 字）`);
      } catch (e) {
        toast.error(errMsg(e));
      }
    },
    { accept: ".txt,.srt,.md" }
  );

  const handleProcess = async () => {
    if (!draft.inputText.trim()) {
      toast.warning("请先输入需要处理的文案或脚本内容");
      return;
    }
    const maxLen = Number(draft.maxLineLen || 0);
    const res = await gen.run(() =>
      api.post<CopywritingResult>("/api/v1/creation/copywriting/process", {
        mode: draft.mode,
        title: draft.title.trim(),
        inputText: draft.inputText,
        maxLineLen: maxLen > 0 ? maxLen : undefined,
      })
    );
    if (res) {
      setEditedOutput(res.processedText || "");
      toast.success(`文案处理完成：共 ${res.lineCount} 行 · ${res.charCount} 字`);
    }
  };

  const handleExportDocx = async () => {
    const text = editedOutput.trim();
    if (!text) {
      toast.warning("没有可导出的正文内容");
      return;
    }
    setExportingDocx(true);
    try {
      const docTitle = draft.title.trim() || "花花文案导出";
      await downloadFile("/api/v1/creation/copywriting/export.docx", `${safeName(docTitle, "huahua_copywriting")}.docx`, {
        method: "POST",
        body: {
          title: docTitle,
          subtitle: "由花花工具箱纯正 OpenXML 引擎生成",
          text,
        },
      });
      toast.success("Word (.docx) 文档已开始下载，可直接用 Office / WPS 打开");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExportingDocx(false);
    }
  };

  const r = gen.result;
  const liveLines = editedOutput ? editedOutput.split(/\r?\n/).filter((l) => l.trim()).length : 0;
  const liveChars = editedOutput.replace(/\s+/g, "").length;

  return (
    <Page className={s.cq}>
      {fileInputNode}
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="支持 7.2 分镜纯净台词提取、SRT 字幕去时间轴断句与推剧解说润色，一键导出原生 Word (.docx)"
        actions={
          <Button icon={<FileUp />} onClick={pickFile}>
            导入本地文本 / SRT
          </Button>
        }
      />

      <Workbench
        wide
        input={
          <Panel
            title="原始文案输入"
            icon={<PenLine />}
            footer={
              <RunBar>
                <Button variant="primary" icon={<Sparkles />} loading={gen.running} onClick={handleProcess}>
                  执行文案处理
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <Field label="处理模式">
                <Select
                  value={draft.mode}
                  onChange={(e) => patch({ mode: e.target.value })}
                  options={[
                    { value: "extract_72_dialogue", label: "7.2 分镜提取纯净角色对白" },
                    { value: "clean_subtitles", label: "SRT 字幕去时间轴与智能断句" },
                    { value: "polish_promo", label: "爆款短剧解说推文润色" },
                  ]}
                />
              </Field>

              <Field label="导出 Word 文档标题">
                <Input
                  value={draft.title}
                  onChange={(e) => patch({ title: e.target.value })}
                  placeholder="例如：《风雪断魂刀》第30集台词整理稿"
                />
              </Field>

              <Field label="待处理文本" required>
                <Textarea
                  rows={10}
                  value={draft.inputText}
                  onChange={(e) => patch({ inputText: e.target.value })}
                  placeholder="粘贴 7.2 分镜文本、SRT 字幕或待润色推文…"
                  style={{ lineHeight: 1.65 }}
                />
              </Field>

              <Advanced>
                <Field label="单行最大字数（可选）" hint="用于字幕智能断句，留空采用默认规则">
                  <Input
                    type="number"
                    min={8}
                    max={120}
                    value={draft.maxLineLen}
                    onChange={(e) => patch({ maxLineLen: e.target.value })}
                    placeholder="留空自动"
                  />
                </Field>
              </Advanced>
            </div>
          </Panel>
        }
        output={
          <GenerationPanel
            title="处理结果与导出"
            icon={<FileText />}
            subtitle={r ? `共 ${liveLines} 行 · ${liveChars} 字（支持二次微调后导出）` : undefined}
            status={gen.status}
            hasResult={Boolean(r)}
            error={gen.error}
            startedAt={gen.startedAt}
            runningLabel="正在清洗提取并整理文案…"
            emptyTitle="处理结果会显示在这里"
            emptyDescription="在左侧选择处理模式并粘贴文本后点击「执行文案处理」"
            onRegenerate={handleProcess}
            actions={
              r && (
                <>
                  <Button size="sm" icon={<Copy />} onClick={() => copyWithToast(editedOutput)}>
                    复制结果
                  </Button>
                  <Button
                    size="sm"
                    icon={<Download />}
                    onClick={() => downloadText(editedOutput, `${safeName(draft.title, "copywriting")}.txt`)}
                  >
                    导出 .txt
                  </Button>
                  <Button
                    size="sm"
                    variant="primary"
                    icon={<FileText />}
                    loading={exportingDocx}
                    onClick={handleExportDocx}
                  >
                    导出 Word (.docx)
                  </Button>
                </>
              )
            }
          >
            {r && (
              <div className={s.formCol}>
                <Textarea
                  rows={14}
                  value={editedOutput}
                  onChange={(e) => setEditedOutput(e.target.value)}
                  style={{ lineHeight: 1.7 }}
                />
              </div>
            )}
          </GenerationPanel>
        }
      />
    </Page>
  );
}
