import { useEffect, useMemo, useState } from "react";
import { Download, FileCode2, FileText, FileType, RefreshCw } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { downloadFile, errMsg, qs } from "@/core/api";
import {
  Badge,
  Button,
  EmptyState,
  ErrorState,
  Field,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  Tag,
  toast,
} from "@/ui";
import { useScriptStore } from "./scriptStore";
import s from "./script.module.css";

type ExportFmt = "txt" | "md" | "json";

export default function ScriptDownload({ tool }: ToolPageProps) {
  const meta = useScriptStore((st) => st.meta);
  const metaLoading = useScriptStore((st) => st.metaLoading);
  const metaError = useScriptStore((st) => st.metaError);
  const loadMeta = useScriptStore((st) => st.loadMeta);
  const selectedProjectId = useScriptStore((st) => st.selectedProjectId);
  const setSelectedProjectId = useScriptStore((st) => st.setSelectedProjectId);

  const [startChapter, setStartChapter] = useState("");
  const [endChapter, setEndChapter] = useState("");
  const [downloading, setDownloading] = useState<"" | ExportFmt>("");

  useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  const projects = meta?.projects || [];
  const activeProj = useMemo(
    () => projects.find((p) => p.id === selectedProjectId) || projects[0] || null,
    [projects, selectedProjectId]
  );

  const chapters = activeProj?.chapters || [];
  const firstCode = chapters[0]?.code || "";
  const lastCode = chapters[chapters.length - 1]?.code || "";

  const triggerDownload = async (format: ExportFmt) => {
    if (!activeProj) {
      toast.warning("当前没有可导出的剧本作品");
      return;
    }
    setDownloading(format);
    try {
      const safeTitle = activeProj.title.replace(/[\\/:*?"<>|\r\n]+/g, "_").trim() || "831剧本";
      const path = `/api/v1/831/scripts/export${qs({
        projectId: activeProj.id,
        startChapter: startChapter.trim(),
        endChapter: endChapter.trim(),
        format,
      })}`;
      await downloadFile(path, `${safeTitle}_831归档.${format}`);
      toast.success(`已导出 ${format.toUpperCase()} 剧本归档`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setDownloading("");
    }
  };

  return (
    <Page width="medium" className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="按章节区间一键打包导出 831 剧本归档，支持纯文本、Markdown 排版稿与结构化分镜包"
        actions={
          <Button icon={<RefreshCw />} onClick={() => loadMeta({ force: true })}>
            刷新文库
          </Button>
        }
      />

      {metaLoading && !meta ? (
        <Panel>
          <LoadingBlock rows={4} />
        </Panel>
      ) : metaError && !meta ? (
        <ErrorState error={metaError} onRetry={() => loadMeta({ force: true })} />
      ) : projects.length === 0 ? (
        <Panel>
          <EmptyState
            cat
            title="剧本文库还是空的"
            description="先在「添加剧本」中导入一部作品，再来这里一键打包导出"
          />
        </Panel>
      ) : (
        <div className="hh-col hh-gap-4">
          <Panel
            title="选择剧本与章节范围"
            subtitle={
              activeProj
                ? `共 ${chapters.length} 章 · ${(activeProj.characters || []).length} 位角色${firstCode ? ` · 章节号 ${firstCode} ~ ${lastCode}` : ""}`
                : undefined
            }
          >
            <div className="hh-col hh-gap-3">
              <div className={s.formGrid}>
                <Field label="选择剧本文库" required>
                  <Select
                    value={activeProj?.id || ""}
                    onChange={(e) => {
                      setSelectedProjectId(e.target.value);
                      setStartChapter("");
                      setEndChapter("");
                    }}
                    options={projects.map((p) => ({
                      value: p.id,
                      label: `${p.title} (${(p.chapters || []).length}章)`,
                    }))}
                  />
                </Field>
                <Field label="起始章节" hint="留空表示从首章导出">
                  <Input
                    value={startChapter}
                    onChange={(e) => setStartChapter(e.target.value)}
                    placeholder={firstCode ? `例如 ${firstCode}` : "例如 30 或 40-1"}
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

          <Panel title="选择导出格式">
            <div className={s.exportGrid}>
              <div className={s.exportCard}>
                <div className={s.exportTitle}>
                  <FileText size={16} />
                  <span>纯文本归档</span>
                  <Badge tone="accent">.txt</Badge>
                </div>
                <p className="hh-small hh-muted hh-grow">
                  标准分章纯文本，兼容任意文本编辑器、剪映字幕导入与离线备份。
                </p>
                <Button
                  variant="primary"
                  icon={<Download />}
                  loading={downloading === "txt"}
                  onClick={() => triggerDownload("txt")}
                  block
                >
                  导出纯文本归档
                </Button>
              </div>

              <div className={s.exportCard}>
                <div className={s.exportTitle}>
                  <FileType size={16} />
                  <span>Markdown 排版稿</span>
                  <Badge>.md</Badge>
                </div>
                <p className="hh-small hh-muted hh-grow">
                  保留标题层级与分章分隔线，适合飞书文档、Notion 与团队协作审阅。
                </p>
                <Button
                  icon={<Download />}
                  loading={downloading === "md"}
                  onClick={() => triggerDownload("md")}
                  block
                >
                  导出 Markdown 排版稿
                </Button>
              </div>

              <div className={s.exportCard}>
                <div className={s.exportTitle}>
                  <FileCode2 size={16} />
                  <span>分镜结构化包</span>
                  <Badge>.json</Badge>
                </div>
                <p className="hh-small hh-muted hh-grow">
                  包含章节元数据、角色台词行与 7.2 分镜提示词结构，适合脚本二次处理。
                </p>
                <Button
                  icon={<Download />}
                  loading={downloading === "json"}
                  onClick={() => triggerDownload("json")}
                  block
                >
                  导出结构化包
                </Button>
              </div>
            </div>
          </Panel>
        </div>
      )}
    </Page>
  );
}
