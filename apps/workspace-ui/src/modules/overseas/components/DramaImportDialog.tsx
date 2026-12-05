import { useEffect, useState } from "react";
import { CheckCircle2, FileCode2, FileSpreadsheet, Upload } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { Alert, Badge, Button, Dialog, Dropzone, Field, Input, Segmented, Textarea, toast } from "@/ui";
import {
  INTEL_API_PREFIX,
  SAMPLE_IMPORT_DRAMA_CSV,
  SAMPLE_IMPORT_DRAMA_JSON,
  SAMPLE_IMPORT_MUSIC_CSV,
  SAMPLE_IMPORT_MUSIC_JSON,
  type IntelImportResult,
} from "../intelLib";
import s from "../overseas.module.css";

interface Props {
  open: boolean;
  defaultKind?: "drama" | "music";
  onClose: () => void;
  onImported: (result: IntelImportResult) => void;
}

type ImportKind = "drama" | "music";
type ImportFormat = "json" | "csv";

const KIND_ITEMS: Array<{ value: ImportKind; label: string }> = [
  { value: "drama", label: "短剧榜单数据" },
  { value: "music", label: "爆款短剧音乐" },
];

const FORMAT_ITEMS: Array<{ value: ImportFormat; label: string }> = [
  { value: "json", label: "JSON 格式" },
  { value: "csv", label: "CSV 格式" },
];

export function DramaImportDialog({ open, defaultKind = "drama", onClose, onImported }: Props) {
  const [kind, setKind] = useState<ImportKind>(defaultKind);
  const [format, setFormat] = useState<ImportFormat>("json");
  const [targetDate, setTargetDate] = useState("");
  const [content, setContent] = useState("");
  const [fileName, setFileName] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<IntelImportResult | null>(null);

  useEffect(() => {
    if (open) {
      setKind(defaultKind);
      setError("");
      setResult(null);
      setSubmitting(false);
    }
  }, [open, defaultKind]);

  const lineCount = content ? content.split(/\r?\n/).filter((l) => l.trim()).length : 0;

  function handleFiles(files: File[]) {
    const file = files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = String(reader.result || "");
      setContent(text);
      setFileName(file.name || "已读取文件");
      setError("");
      setResult(null);
      const lower = (file.name || "").toLowerCase();
      const trimmed = text.trim();
      if (lower.endsWith(".json") || trimmed.startsWith("[") || trimmed.startsWith("{")) {
        setFormat("json");
      } else {
        setFormat("csv");
      }
    };
    reader.onerror = () => {
      setError("读取本地文件失败，请确认文件为 UTF-8 编码的 JSON 或 CSV");
    };
    reader.readAsText(file, "utf-8");
  }

  function fillTemplate(fmt: ImportFormat) {
    setFormat(fmt);
    setError("");
    setResult(null);
    if (kind === "music") {
      setContent(fmt === "json" ? SAMPLE_IMPORT_MUSIC_JSON : SAMPLE_IMPORT_MUSIC_CSV);
      setFileName(`示例爆款音乐.${fmt}`);
    } else {
      setContent(fmt === "json" ? SAMPLE_IMPORT_DRAMA_JSON : SAMPLE_IMPORT_DRAMA_CSV);
      setFileName(`示例短剧榜单.${fmt}`);
    }
  }

  async function handleSubmit() {
    if (submitting) return;
    const trimmed = content.trim();
    if (!trimmed) {
      setError("请先拖拽/选择文件、粘贴数据，或点击上方「填入示例模板」");
      return;
    }
    if (targetDate && !/^\d{4}-\d{2}-\d{2}$/.test(targetDate.trim())) {
      setError("目标快照日期格式必须为 YYYY-MM-DD（留空则自动合并到最新快照）");
      return;
    }
    if (format === "json") {
      try {
        JSON.parse(trimmed);
      } catch (e: any) {
        setError(`JSON 语法无效：${e?.message || "请检查引号与括号"}`);
        return;
      }
    }

    setSubmitting(true);
    setError("");
    try {
      const res = await api.post<IntelImportResult>(`${INTEL_API_PREFIX}/import`, {
        kind,
        format,
        date: targetDate.trim() || undefined,
        content: trimmed,
      });
      setResult(res);
      toast.success(
        `导入完成（${res.snapshotDate}）：新增 ${res.imported} 条，更新 ${res.updated} 条，快照共 ${res.totalInSnapshot} 条`
      );
      onImported(res);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setSubmitting(false);
    }
  }

  const errs = Array.isArray(result?.errors) ? result.errors : [];

  return (
    <Dialog
      open={open}
      onClose={onClose}
      dismissible={!submitting}
      size="lg"
      icon={<Upload />}
      title="导入短剧 / 爆款音乐数据（JSON / CSV）"
      description="支持导入剧查查外部榜单与爆款配乐数据，自动识别中英文列名、按 ID/剧名去重并重算日/周/月汇总"
      footer={
        <>
          <Button disabled={submitting} onClick={onClose}>
            关闭
          </Button>
          <Button variant="primary" loading={submitting} icon={<Upload />} onClick={handleSubmit}>
            立即执行导入
          </Button>
        </>
      }
    >
      <div className={s.formStack}>
        {error && <Alert tone="danger">{error}</Alert>}

        <div className={s.importToolbar}>
          <div className="hh-row-wrap">
            <Segmented
              items={KIND_ITEMS}
              value={kind}
              onChange={(v) => {
                setKind(v);
                setError("");
                setResult(null);
              }}
            />
            <Segmented
              items={FORMAT_ITEMS}
              value={format}
              onChange={(v) => {
                setFormat(v);
                setError("");
              }}
            />
          </div>
          <div className="hh-row-wrap">
            <Button size="sm" icon={<FileCode2 />} onClick={() => fillTemplate("json")}>
              填入 JSON 模板
            </Button>
            <Button size="sm" icon={<FileSpreadsheet />} onClick={() => fillTemplate("csv")}>
              填入 CSV 模板
            </Button>
            {content && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setContent("");
                  setFileName("");
                  setError("");
                  setResult(null);
                }}
              >
                清空
              </Button>
            )}
          </div>
        </div>

        <Field label="目标快照日期（可选）" hint="留空则默认写入最新一日快照；填写格式如 2026-12-05">
          <Input
            size="sm"
            mono
            value={targetDate}
            placeholder="YYYY-MM-DD（留空默认最新快照）"
            onChange={(e) => setTargetDate(e.target.value)}
            style={{ maxWidth: 260 }}
          />
        </Field>

        <Dropzone
          accept=".json,.csv,.txt"
          disabled={submitting}
          onFiles={handleFiles}
          title={fileName ? `已加载：${fileName}（点击重新选择或拖拽替换）` : "点击选择或将 .json / .csv 文件拖拽至此"}
          hint="支持 UTF-8 编码，导入前可在下方预览与微调"
        />

        <Field
          label={
            <span className="hh-between" style={{ width: "100%" }}>
              <span>
                导入内容（{kind === "drama" ? "短剧" : "爆款音乐"} · {format.toUpperCase()}）
              </span>
              <span className="hh-subtle hh-small hh-num" style={{ fontWeight: 500 }}>
                有效行数：{lineCount} 行
              </span>
            </span>
          }
        >
          <Textarea
            mono
            className={s.importTextarea}
            value={content}
            placeholder={
              format === "json"
                ? "请粘贴 JSON 数组或对象（支持 items / dramas / music 包装），或点击上方模板按钮…"
                : "请粘贴含中英文表头的 CSV 文本，或点击上方模板按钮…"
            }
            onChange={(e) => setContent(e.target.value)}
          />
        </Field>

        {result && (
          <div className={s.importResult}>
            <div className="hh-small hh-strong">导入执行结果（快照日期：{result.snapshotDate}）</div>
            <div className={s.importStats}>
              <Badge tone="success" className="hh-num">
                新增 {result.imported} 条
              </Badge>
              <Badge tone="info" className="hh-num">
                更新 {result.updated} 条
              </Badge>
              <Badge tone="neutral" className="hh-num">
                跳过 {result.skipped} 条
              </Badge>
              <Badge tone="accent" className="hh-num">
                快照总计 {result.totalInSnapshot} 条
              </Badge>
            </div>
            {errs.length > 0 ? (
              <ul className={s.importErrors}>
                {errs.map((msg, i) => (
                  <li key={i}>{msg}</li>
                ))}
              </ul>
            ) : (
              <div className="hh-row hh-small hh-success">
                <CheckCircle2 size={14} />
                数据已持久化并自动刷新各周期榜单与分析大盘
              </div>
            )}
          </div>
        )}
      </div>
    </Dialog>
  );
}
