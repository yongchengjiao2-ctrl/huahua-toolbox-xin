import { useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Download,
  Edit3,
  Eye,
  FileText,
  FolderOpen,
  Sparkles,
} from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg } from "@/core/api";
import { isInDesktopShell, openInExplorer } from "@/core/desktop";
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
  PathPicker,
  Segmented,
  Textarea,
  toast,
} from "@/ui";
import { copyWithToast, downloadText, safeName, useGeneration, useSessionState } from "./shared";
import s from "./create.module.css";

interface CopywritingLink {
  index: number;
  chapter: string;
  episodeIndex: number;
  speaker: string;
  segment: string;
  charCount: number;
  within18Limit: boolean;
  sourceLine: number;
  lineOffset: number;
  sourceStart: number;
  sourceEnd: number;
  docUtf16Start: number;
  docUtf16End: number;
  sourceExcerpt: string;
  verified: boolean;
  missingChars?: string;
  extraChars?: string;
  verificationNote: string;
}

interface CopywritingItem {
  chapter: string;
  episodeIndex: number;
  sourceLine: number;
  speaker: string;
  original: string;
  segments: string[];
  isDialogue: boolean;
  isComplete: boolean;
  note: string;
}

interface CopywritingExtractResult {
  title: string;
  normalizedSource: string;
  sourceLineCount: number;
  chapterCount: number;
  dialogueCount: number;
  segmentCount: number;
  totalChars: number;
  verifiedCount: number;
  failedCount: number;
  allVerified: boolean;
  maxSegmentLen: number;
  plainText: string;
  blockText: string;
  items: CopywritingItem[];
  links: CopywritingLink[];
  declaredSpeakers: string[];
  detectedEncoding?: string;
}

const SAMPLE_SCRIPT = `剧名：风雪断魂刀
第1集
场次：1-1
时间：夜
地点：破庙庭院
人物：林风（22岁，冷峻刀客）、沈青衣（20岁，剑仙）、玄冥长老
人物状态：
林风：22岁，身穿玄色劲装，眼神冰冷
---
正文：
画面：暴风雪呼啸，木门被震碎。
林风（冷冷按刀）：你以为凭你们这几个空架子就能吓唬人但是我告诉你现在走还来得及！
玄冥长老[怒斥]：“交出断魂残卷！”说完抬手挥出幽冥掌。沈青衣：“凭你也配染指师门信物！”
系统音：【叮，检测到敌方杀气暴涨，宿主修为突破！】
△ 林风猛地转身拔刀迎战。
第2集
场次：2-1
旁白（画外音）：风雪未歇，真正的死战才刚刚开始。`;

export default function Copywriting({ tool }: ToolPageProps) {
  const inShell = isInDesktopShell();
  const [scriptFilePath, setScriptFilePath] = useSessionState<string>("copy55:filePath", "");
  const [savePath, setSavePath] = useSessionState<string>("copy55:savePath", "");
  const [title, setTitle] = useSessionState<string>("copy55:title", "风雪断魂刀");
  const [sourceText, setSourceText] = useSessionState<string>("copy55:source", SAMPLE_SCRIPT);
  const [rightMode, setRightMode] = useState<"linked" | "edit">("linked");
  const [activeLinkIdx, setActiveLinkIdx] = useState<number>(-1);
  const [readingFile, setReadingFile] = useState(false);
  const [exporting, setExporting] = useState<string>("");

  const gen = useGeneration<CopywritingExtractResult>("copy55");
  const sourceRowRefs = useRef<Map<number, HTMLDivElement>>(new Map());
  const markRef = useRef<HTMLElement | null>(null);

  const handleLoadScriptFile = async (overridePath?: string) => {
    const target = (overridePath ?? scriptFilePath).trim();
    if (!target) {
      toast.warning("请先选择 .docx 或 .txt 剧本文件");
      return;
    }
    setReadingFile(true);
    try {
      const res = await api.post<{ title?: string; text?: string; encoding?: string }>(
        "/api/v1/creation/copywriting/read-file",
        { filePath: target }
      );
      if (res.text !== undefined) {
        setSourceText(res.text);
        if (res.title) setTitle(res.title);
        toast.success(`已读取剧本《${res.title || target}》（编码：${res.encoding || "UTF-8"}），正在自动提取…`);
        await runExtract(res.title || title, res.text);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setReadingFile(false);
    }
  };

  const handleBrowserUpload = async (files: File[]) => {
    const f = files[0];
    if (!f) return;
    setReadingFile(true);
    try {
      const fd = new FormData();
      fd.append("file", f);
      const res = await api.post<{ title?: string; text?: string; encoding?: string }>(
        "/api/v1/creation/copywriting/read-file",
        fd
      );
      if (res.text !== undefined) {
        setSourceText(res.text);
        if (res.title) setTitle(res.title);
        toast.success(`已解析上传剧本《${f.name}》（${res.encoding || "UTF-8"}）`);
        await runExtract(res.title || f.name.replace(/\.[^.]+$/, ""), res.text);
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setReadingFile(false);
    }
  };

  const runExtract = async (customTitle?: string, customText?: string) => {
    const textToRun = customText ?? sourceText;
    if (!textToRun.trim()) {
      toast.warning("请先选择剧本文件或粘贴完整剧本文本");
      return;
    }
    const res = await gen.run(() =>
      api.post<CopywritingExtractResult>("/api/v1/creation/copywriting/extract", {
        title: (customTitle ?? title).trim(),
        inputText: textToRun,
      })
    );
    if (res) {
      setActiveLinkIdx(res.links.length > 0 ? 0 : -1);
      setRightMode("linked");
      toast.success(
        `提取完成：${res.chapterCount} 章 · ${res.dialogueCount} 条对白 · ${res.segmentCount} 行（最长 ${res.maxSegmentLen} 字 · 字符核对${
          res.allVerified ? "100% 通过" : `发现 ${res.failedCount} 处差异`
        }）`
      );
    }
  };

  const r = gen.result;
  const activeLink: CopywritingLink | null = r && activeLinkIdx >= 0 && activeLinkIdx < r.links.length ? r.links[activeLinkIdx] : null;

  // Scroll highlighted source line/excerpt cleanly into center of the right pane!
  useEffect(() => {
    if (rightMode !== "linked" || !activeLink) return;
    window.requestAnimationFrame(() => {
      if (markRef.current) {
        markRef.current.scrollIntoView({ behavior: "smooth", block: "center" });
      } else {
        const rowEl = sourceRowRefs.current.get(activeLink.sourceLine);
        rowEl?.scrollIntoView({ behavior: "smooth", block: "center" });
      }
    });
  }, [activeLink, rightMode]);

  const handleExport = async (format: "docx" | "txt" | "srt") => {
    if (!r) {
      toast.warning("请先执行剧本台词提取");
      return;
    }
    setExporting(format);
    const docTitle = title.trim() || r.title || "花花纯对白稿";
    const lines = r.links.map((l) => l.segment);
    try {
      if (savePath.trim()) {
        const res = await api.post<{ savedPath?: string }>("/api/v1/creation/copywriting/export", {
          format,
          title: docTitle,
          lines,
          text: format === "txt" ? r.blockText : r.plainText,
          items: r.items,
          savePath: savePath.trim(),
        });
        toast.success(`已导出至：${res.savedPath || savePath}`);
        if (inShell && res.savedPath) {
          void openInExplorer(res.savedPath, true);
        }
        return;
      }

      if (format === "txt") {
        downloadText(r.plainText, `${safeName(docTitle)}_纯对白.txt`);
        toast.success("已下载 .txt 纯对白文件");
        return;
      }
      await downloadFile(
        "/api/v1/creation/copywriting/export",
        `${safeName(docTitle)}_纯对白.${format}`,
        {
          method: "POST",
          body: {
            format,
            title: docTitle,
            lines,
            text: r.plainText,
            items: r.items,
          },
        }
      );
      toast.success(`已导出 .${format} 文件`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setExporting("");
    }
  };

  // Precompute per-line rendering data for the right-hand source script pane
  const sourceLines = useMemo(() => {
    const txt = r?.normalizedSource ?? sourceText.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
    return txt.split("\n");
  }, [r?.normalizedSource, sourceText]);

  const renderSourceLineText = (lineText: string, oneBasedLine: number) => {
    if (!activeLink || activeLink.sourceLine !== oneBasedLine || !activeLink.sourceExcerpt) {
      return lineText || " ";
    }
    const idx = lineText.indexOf(activeLink.sourceExcerpt, Math.max(0, activeLink.lineOffset - 4));
    const hitIdx = idx >= 0 ? idx : lineText.indexOf(activeLink.sourceExcerpt);
    if (hitIdx < 0) return lineText || " ";
    const before = lineText.slice(0, hitIdx);
    const match = lineText.slice(hitIdx, hitIdx + activeLink.sourceExcerpt.length);
    const after = lineText.slice(hitIdx + activeLink.sourceExcerpt.length);
    return (
      <>
        {before}
        <mark ref={markRef} className={s.copySourceMark}>
          {match}
        </mark>
        {after}
      </>
    );
  };

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="原版 55KB 文案精准提取状态机 1:1 移植：自动解码 .docx/.txt (GBK/UTF-8/UTF-16)，剥离场次头与动作描写，18 字自然语义断行 + 字符级回溯校验 + 左右双栏高亮联动"
        badge={
          r ? (
            <Badge tone={r.allVerified ? "success" : "warning"} icon={r.allVerified ? <CheckCircle2 size={13} /> : <AlertTriangle size={13} />}>
              {r.segmentCount} 行 · 最长 {r.maxSegmentLen} 字 · {r.allVerified ? "字符回溯 100% 通过" : `${r.failedCount} 处核对差异`}
            </Badge>
          ) : (
            <Badge tone="accent">18 字自然语义断行 · 字符级回溯校验</Badge>
          )
        }
        actions={
          <Button variant="primary" icon={<Sparkles size={14} />} loading={gen.running} onClick={() => void runExtract()}>
            执行精准提取与核对
          </Button>
        }
      />

      <div className="hh-col hh-gap-4">
        {/* 文件导入与导出路径条（全部使用 PathPicker） */}
        <Panel title="剧本文件读取与多格式导出" icon={<FolderOpen />}>
          <div className={s.formRow}>
            <Field label="选择剧本文件 (.docx / .txt，自动识别 GBK / UTF-8 / UTF-16)">
              <div className="hh-row hh-gap-2">
                <div style={{ flex: 1, minWidth: 0 }}>
                  <PathPicker
                    mode="file"
                    value={scriptFilePath}
                    onChange={(p) => {
                      setScriptFilePath(p);
                      if (p && inShell) void handleLoadScriptFile(p);
                    }}
                    onBrowserFiles={(files) => void handleBrowserUpload(files)}
                    filters={[{ name: "剧本文件", extensions: ["docx", "txt", "srt", "md"] }]}
                    title="选择剧本文件 (.docx / .txt)"
                    placeholder="选择本地 .docx 或 .txt 剧本文件…"
                  />
                </div>
                <Button loading={readingFile} onClick={() => void handleLoadScriptFile()}>
                  读取并分析
                </Button>
              </div>
            </Field>

            <Field label="导出保存路径（可选，留空直接浏览器下载）">
              <PathPicker
                mode="save"
                value={savePath}
                onChange={setSavePath}
                defaultFileName={`${safeName(title || "纯对白稿")}_纯对白.docx`}
                filters={[
                  { name: "Word 文档", extensions: ["docx"] },
                  { name: "纯文本", extensions: ["txt"] },
                  { name: "SRT 字幕", extensions: ["srt"] },
                ]}
                title="选择文案导出保存位置"
                placeholder="留空点击下方导出即直接下载，或点「另存为」指定硬盘路径"
              />
            </Field>
          </div>

          <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 12, alignItems: "center" }}>
            <div style={{ width: 240 }}>
              <Input size="sm" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="导出文档主标题…" />
            </div>
            <Button size="sm" variant="primary" icon={<Sparkles size={13} />} loading={gen.running} onClick={() => void runExtract()}>
              开始提取
            </Button>
            <Button size="sm" icon={<Copy size={13} />} disabled={!r} onClick={() => r && void copyWithToast(r.plainText, "已复制全部纯对白")}>
              复制纯对白
            </Button>
            <Button size="sm" icon={<Download size={13} />} disabled={!r} loading={exporting === "txt"} onClick={() => void handleExport("txt")}>
              导出 .txt
            </Button>
            <Button size="sm" variant="soft" icon={<FileText size={13} />} disabled={!r} loading={exporting === "docx"} onClick={() => void handleExport("docx")}>
              导出 Word (.docx)
            </Button>
            <Button size="sm" icon={<Download size={13} />} disabled={!r} loading={exporting === "srt"} onClick={() => void handleExport("srt")}>
              导出字幕 (.srt)
            </Button>
          </div>
        </Panel>

        {activeLink && (
          <Alert
            tone={activeLink.verified ? "info" : "warning"}
            title={`当前联动定位：原文第 ${activeLink.sourceLine} 行 · ${activeLink.chapter} · ${activeLink.speaker}`}
          >
            <strong>{activeLink.segment}</strong>（{activeLink.charCount} 字 · 偏移 {activeLink.sourceStart}..{activeLink.sourceEnd} · {activeLink.verificationNote}）
          </Alert>
        )}

        {/* 左右双栏联动主舞台：左侧提取台词（点击高亮定位右侧原文），右侧原剧本视图/编辑 */}
        <div className={s.copySplit}>
          <Panel
            title="左侧 · 提取纯台词（点击任意行高亮定位右侧原文）"
            icon={<FileText />}
            subtitle={
              r
                ? `${r.chapterCount} 章 · ${r.dialogueCount} 条对白 · ${r.segmentCount} 行 · ${r.totalChars} 字`
                : "点击「执行精准提取与核对」生成纯对白列表"
            }
          >
            {!r || r.links.length === 0 ? (
              <EmptyState
                compact
                title="提取结果会显示在这里"
                description="右侧粘贴整集剧本或上方选择 .docx/.txt 文件后点击「开始提取」，点击左侧任意提取行即可自动高亮并居中滚动定位右侧原文"
              />
            ) : (
              <div className={s.copyScrollBox}>
                {r.links.map((lnk, idx) => {
                  const active = idx === activeLinkIdx;
                  return (
                    <button
                      key={`${lnk.index}_${lnk.sourceLine}_${lnk.sourceStart}`}
                      type="button"
                      className={`${s.copyLineBtn} ${active ? s.copyLineBtnActive : ""}`}
                      onClick={() => {
                        setActiveLinkIdx(idx);
                        setRightMode("linked");
                      }}
                    >
                      <div className={s.copyLineTop}>
                        <span className="hh-mono">#{lnk.index}</span>
                        <Badge tone="neutral">{lnk.chapter}</Badge>
                        <Badge tone="accent">{lnk.speaker}</Badge>
                        <span className="hh-mono">L{lnk.sourceLine}</span>
                        <span className="hh-mono">{lnk.charCount}/18字</span>
                        <span style={{ marginLeft: "auto" }}>
                          {lnk.verified ? (
                            <Badge tone="success">✓ 字符完整</Badge>
                          ) : (
                            <Badge tone="danger">⚠ 缺:{lnk.missingChars || "无"} 多:{lnk.extraChars || "无"}</Badge>
                          )}
                        </span>
                      </div>
                      <div className={s.copyLineText}>{lnk.segment}</div>
                    </button>
                  );
                })}
              </div>
            )}
          </Panel>

          <Panel
            title="右侧 · 原始完整剧本（联动高亮定位 / 自由粘贴编辑）"
            icon={rightMode === "linked" ? <Eye /> : <Edit3 />}
            subtitle={`共 ${sourceLines.length} 行${r?.declaredSpeakers?.length ? ` · 识别角色：${r.declaredSpeakers.join("、")}` : ""}`}
            actions={
              <Segmented
                size="md"
                value={rightMode}
                onChange={setRightMode}
                items={[
                  { value: "linked", label: "对照高亮", icon: <Eye size={13} /> },
                  { value: "edit", label: "编辑原文", icon: <Edit3 size={13} /> },
                ]}
              />
            }
          >
            {rightMode === "edit" ? (
              <Textarea
                rows={22}
                value={sourceText}
                onChange={(e) => setSourceText(e.target.value)}
                placeholder="直接粘贴完整剧本（支持分集头、场次头、人物状态卡、动作描写、括号旁白、多轮台词）…"
                style={{ lineHeight: 1.7, minHeight: 420 }}
              />
            ) : (
              <div className={s.copySourceView}>
                {sourceLines.map((ln, idx) => {
                  const lineNo = idx + 1;
                  const isHit = activeLink?.sourceLine === lineNo;
                  return (
                    <div
                      key={lineNo}
                      ref={(el) => {
                        if (el) sourceRowRefs.current.set(lineNo, el);
                        else sourceRowRefs.current.delete(lineNo);
                      }}
                      className={`${s.copySourceRow} ${isHit ? s.copySourceRowActive : ""}`}
                    >
                      <span className={s.copyLineNum}>{lineNo}</span>
                      <span>{renderSourceLineText(ln, lineNo)}</span>
                    </div>
                  );
                })}
              </div>
            )}
          </Panel>
        </div>
      </div>
    </Page>
  );
}
