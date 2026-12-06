import { useCallback, useEffect, useMemo, useState } from "react";
import { Download, FileCode2, FileText, FileType, RefreshCw } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, downloadFile, errMsg, qs } from "@/core/api";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Table,
  Tag,
  toast,
} from "@/ui";
import { Remote831Bar } from "./Remote831Bar";
import { Assistant831Nav } from "./Assistant831Nav";
import { useScriptStore, type RemoteChapter } from "./scriptStore";
import s from "./script.module.css";

type ExportFmt = "docx" | "txt" | "md" | "json";

export default function ScriptDownload({ tool }: ToolPageProps) {
  const session = useScriptStore((st) => st.remoteSession);
  const works = useScriptStore((st) => st.remoteWorks);
  const creationId = useScriptStore((st) => st.selectedCreationId);
  const activeWork = useMemo(() => works.find((w) => w.id === creationId) || null, [works, creationId]);

  const [chapters, setChapters] = useState<RemoteChapter[]>([]);
  const [scanning, setScanning] = useState(false);
  const [startChapter, setStartChapter] = useState("");
  const [endChapter, setEndChapter] = useState("");
  const [downloading, setDownloading] = useState<"" | ExportFmt>("");

  const scanRemoteChapters = useCallback(async (cid: string) => {
    if (!cid) {
      setChapters([]);
      return;
    }
    setScanning(true);
    try {
      const res = await api.get<{ chapters: RemoteChapter[] }>(
        `/api/v1/831/remote/scripts/scan${qs({ creationId: cid })}`
      );
      setChapters(res.chapters || []);
      setStartChapter("");
      setEndChapter("");
    } catch (e) {
      toast.error(errMsg(e));
      setChapters([]);
    } finally {
      setScanning(false);
    }
  }, []);

  useEffect(() => {
    if (creationId && session?.connected) {
      void scanRemoteChapters(creationId);
    }
  }, [creationId, session?.connected, scanRemoteChapters]);

  const firstCode = chapters[0]?.name || "";
  const lastCode = chapters[chapters.length - 1]?.name || "";
  const totalWords = useMemo(() => chapters.reduce((acc, c) => acc + (c.wordCount || 0), 0), [chapters]);

  const triggerDownload = async (format: ExportFmt) => {
    if (!creationId) {
      toast.warning("请先在上方登录 w2.831xz.com 并选择作品");
      return;
    }
    setDownloading(format);
    try {
      const workTitle = activeWork?.name || `831作品_${creationId}`;
      const safeTitle = workTitle.replace(/[\\/:*?"<>|\r\n]+/g, "_").trim() || "831剧本";
      const path = `/api/v1/831/remote/scripts/export${qs({
        creationId,
        workTitle,
        startChapter: startChapter.trim(),
        endChapter: endChapter.trim(),
        format,
      })}`;
      await downloadFile(path, `${safeTitle}.${format}`);
      toast.success(
        format === "docx"
          ? `已 5 路并发抓取并核验导出标准排版 Word（${safeTitle}.docx）`
          : `已导出 ${format.toUpperCase()} 剧本文件`
      );
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDownloading("");
    }
  };

  return (
    <Page width="medium" className={s.cq}>
      <Assistant831Nav active="download" />
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按章范围并发抓取导出 Word / TXT / Markdown / JSON"
        actions={
          <Button icon={<RefreshCw />} loading={scanning} onClick={() => creationId && scanRemoteChapters(creationId)}>
            扫描章节
          </Button>
        }
      />

      <Remote831Bar onWorkChange={(cid) => void scanRemoteChapters(cid)} />

      <div className="hh-col hh-gap-4">
        <Panel
          title="选择导出章节范围"
          subtitle={
            chapters.length > 0
              ? `已扫描 ${chapters.length} 章 · 约 ${totalWords} 字 (${firstCode} ~ ${lastCode})`
              : "选择作品后自动扫描章节"
          }
        >
          <div className="hh-col hh-gap-3">
            <div className={s.formGrid}>
              <Field label="起始章节" hint="留空表示从首章导出">
                <Input
                  value={startChapter}
                  onChange={(e) => setStartChapter(e.target.value)}
                  placeholder={firstCode ? `例如 ${firstCode}` : "例如 1-1"}
                />
              </Field>
              <Field label="结束章节" hint="留空表示导出至末章">
                <Input
                  value={endChapter}
                  onChange={(e) => setEndChapter(e.target.value)}
                  placeholder={lastCode ? `例如 ${lastCode}` : "例如 40-3"}
                />
              </Field>
            </div>

            {chapters.length > 0 && (
              <div className="hh-row-wrap">
                <span className="hh-xs hh-subtle">快捷范围：</span>
                <Tag
                  active={!startChapter && !endChapter}
                  onClick={() => {
                    setStartChapter("");
                    setEndChapter("");
                  }}
                >
                  全部章节 ({chapters.length})
                </Tag>
                {firstCode && (
                  <Tag
                    onClick={() => {
                      setStartChapter(firstCode);
                      setEndChapter(firstCode);
                    }}
                  >
                    仅首章 ({firstCode})
                  </Tag>
                )}
                {lastCode && lastCode !== firstCode && (
                  <Tag
                    onClick={() => {
                      setStartChapter(lastCode);
                      setEndChapter(lastCode);
                    }}
                  >
                    仅末章 ({lastCode})
                  </Tag>
                )}
              </div>
            )}
          </div>
        </Panel>

        <Panel title="一键真抓导出格式（推荐标准排版 Word .docx）">
          <div className={s.exportGrid}>
            <div className={s.exportCard}>
              <div className={s.exportTitle}>
                <FileText size={16} />
                <span>标准排版 Word 文档</span>
                <Badge tone="success">默认 .docx</Badge>
              </div>
              <p className="hh-small hh-muted hh-grow">
                原生 OpenXML 打包：Heading1 黑体章题 + 12pt 黑体正文 + 标准 A4 页边距，Word / WPS / 飞书直开带目录大纲。
              </p>
              <Button
                variant="primary"
                icon={<Download />}
                loading={downloading === "docx"}
                onClick={() => triggerDownload("docx")}
                block
              >
                一键导出 Word (.docx)
              </Button>
            </div>

            <div className={s.exportCard}>
              <div className={s.exportTitle}>
                <FileText size={16} />
                <span>纯文本归档</span>
                <Badge>.txt</Badge>
              </div>
              <p className="hh-small hh-muted hh-grow">
                标准分章纯文本，兼容任意文本编辑器、二次上传与离线备份。
              </p>
              <Button icon={<Download />} loading={downloading === "txt"} onClick={() => triggerDownload("txt")} block>
                导出纯文本 (.txt)
              </Button>
            </div>

            <div className={s.exportCard}>
              <div className={s.exportTitle}>
                <FileType size={16} />
                <span>Markdown 排版稿</span>
                <Badge>.md</Badge>
              </div>
              <p className="hh-small hh-muted hh-grow">
                保留标题层级与分章分隔线，适合飞书文档与团队协作审阅。
              </p>
              <Button icon={<Download />} loading={downloading === "md"} onClick={() => triggerDownload("md")} block>
                导出 Markdown (.md)
              </Button>
            </div>

            <div className={s.exportCard}>
              <div className={s.exportTitle}>
                <FileCode2 size={16} />
                <span>结构化数据包</span>
                <Badge>.json</Badge>
              </div>
              <p className="hh-small hh-muted hh-grow">
                完整保留章节 ID、自然顺序与正文，适合脚本批处理归档。
              </p>
              <Button icon={<Download />} loading={downloading === "json"} onClick={() => triggerDownload("json")} block>
                导出 JSON (.json)
              </Button>
            </div>
          </div>
        </Panel>

        <Panel title={`已扫描 831 在线章节预览（${chapters.length} 章）`} flush>
          {scanning ? (
            <div style={{ padding: 16 }}>
              <LoadingBlock rows={4} label="正在从 w2.831xz.com 扫描自然排序章节…" />
            </div>
          ) : chapters.length > 0 ? (
            <Table<RemoteChapter>
              flush
              compact
              data={chapters}
              rowKey={(c) => c.id}
              columns={[
                { key: "name", title: "章节标题", render: (c) => <span className="hh-strong">{c.name}</span> },
                { key: "id", title: "章节 ID", width: 120, render: (c) => <span className={s.code}>{c.id}</span> },
                { key: "wordCount", title: "字数", width: 100, numeric: true, render: (c) => `${c.wordCount || 0} 字` },
              ]}
            />
          ) : (
            <EmptyState cat title="等待扫描 831 章节" description="在上方连接 w2.831xz.com 并选择作品后自动展示章节列表" />
          )}
        </Panel>
      </div>
    </Page>
  );
}
