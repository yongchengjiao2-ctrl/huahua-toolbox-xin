import { useEffect, useState } from "react";
import { CheckCircle2, FileCode2, FileSpreadsheet, Upload } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { Alert, Badge, Button, Dialog, Dropzone, Field, Segmented, Textarea, toast } from "@/ui";
import { API_PREFIX, CSV_TEMPLATE_SAMPLE, JSON_TEMPLATE_SAMPLE, numVal, type ImportResult } from "../lib";
import s from "../overseas.module.css";

interface Props {
  open: boolean;
  onClose: () => void;
  onImported: () => void;
}

type ImportFormat = "csv" | "json";

const FORMAT_ITEMS: Array<{ value: ImportFormat; label: string }> = [
  { value: "csv", label: "CSV 格式" },
  { value: "json", label: "JSON 格式" },
];

export function ImportDialog({ open, onClose, onImported }: Props) {
  const [format, setFormat] = useState<ImportFormat>("csv");
  const [content, setContent] = useState("");
  const [fileName, setFileName] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<ImportResult | null>(null);

  useEffect(() => {
    if (open) {
      setError("");
      setResult(null);
      setSubmitting(false);
    }
  }, [open]);

  const lineCount = content ? content.split(/\r?\n/).filter((l) => l.trim()).length : 0;

  function handleFiles(files: File[]) {
    const file = files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = String(reader.result || "");
      setContent(text);
      setFileName(file.name || "已上传文件");
      setResult(null);
      setError("");
      const lower = (file.name || "").toLowerCase();
      const trimmed = text.trim();
      if (lower.endsWith(".json") || trimmed.startsWith("[") || trimmed.startsWith("{")) {
        setFormat("json");
      } else {
        setFormat("csv");
      }
    };
    reader.onerror = () => {
      setError("读取本地文件失败，请确认文件为 UTF-8 编码的 CSV 或 JSON");
    };
    reader.readAsText(file, "utf-8");
  }

  function fillCsvTemplate() {
    setFormat("csv");
    setContent(CSV_TEMPLATE_SAMPLE);
    setFileName("内置海外短剧示例模板.csv");
    setResult(null);
    setError("");
  }

  function fillJsonTemplate() {
    setFormat("json");
    setContent(JSON_TEMPLATE_SAMPLE);
    setFileName("内置海外短剧示例模板.json");
    setResult(null);
    setError("");
  }

  async function handleImport() {
    if (submitting) return;
    const trimmed = content.trim();
    if (!trimmed) {
      setError("请先上传文件、粘贴数据，或点击上方「填入 CSV 模板」");
      return;
    }
    if (format === "json") {
      try {
        JSON.parse(trimmed);
      } catch (e: any) {
        setError("JSON 格式语法无效：" + (e?.message || "请检查括号与引号"));
        return;
      }
    }

    setSubmitting(true);
    setError("");
    try {
      const res = await api.post<ImportResult>(`${API_PREFIX}/import`, {
        format,
        content: trimmed,
      });
      const normalized: ImportResult = res || { imported: 0, updated: 0, skipped: 0, errors: [] };
      setResult(normalized);
      toast.success(`导入完成：新增 ${numVal(normalized.imported, 0)} 条，更新 ${numVal(normalized.updated, 0)} 条`);
      onImported();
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
      title="批量导入 CSV / JSON 榜单数据"
      description="支持拖拽或粘贴 UTF-8 格式的 CSV 表格与 JSON 数组，同平台同剧名自动去重更新"
      footer={
        <>
          <Button disabled={submitting} onClick={onClose}>
            关闭
          </Button>
          <Button variant="primary" loading={submitting} icon={<Upload />} onClick={handleImport}>
            立即执行导入
          </Button>
        </>
      }
    >
      <div className={s.formStack}>
        {error && <Alert tone="danger">{error}</Alert>}

        <div className={s.importToolbar}>
          <Segmented
            items={FORMAT_ITEMS}
            value={format}
            onChange={(v) => {
              setFormat(v);
              setError("");
            }}
          />
          <div className="hh-row-wrap">
            <Button size="sm" icon={<FileSpreadsheet />} onClick={fillCsvTemplate}>
              填入 CSV 模板
            </Button>
            <Button size="sm" icon={<FileCode2 />} onClick={fillJsonTemplate}>
              填入 JSON 模板
            </Button>
            {content && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setContent("");
                  setFileName("");
                  setResult(null);
                  setError("");
                }}
              >
                清空
              </Button>
            )}
          </div>
        </div>

        <Dropzone
          accept=".csv,.json,.txt"
          disabled={submitting}
          onFiles={handleFiles}
          title={fileName ? `已读取文件：${fileName}（点击重新选择或拖拽替换）` : "点击选择或将 .csv / .json 文件拖拽到此处"}
          hint="自动识别 UTF-8 文本与文件格式，导入前可在下方文本框预览与微调"
        />

        <Field
          label={
            <span className="hh-between" style={{ width: "100%" }}>
              <span>导入内容（{format.toUpperCase()}）</span>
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
              format === "csv"
                ? "请粘贴包含表头的 CSV 数据，或点击上方「填入 CSV 模板」…"
                : "请粘贴 DramaRankEntry JSON 数组，或点击上方「填入 JSON 模板」…"
            }
            onChange={(e) => setContent(e.target.value)}
          />
        </Field>

        {result && (
          <div className={s.importResult}>
            <div className="hh-small hh-strong">导入执行结果</div>
            <div className={s.importStats}>
              <Badge tone="success" className="hh-num">
                新增 {numVal(result.imported, 0)} 条
              </Badge>
              <Badge tone="info" className="hh-num">
                更新 {numVal(result.updated, 0)} 条
              </Badge>
              <Badge tone="neutral" className="hh-num">
                跳过 {numVal(result.skipped, 0)} 条
              </Badge>
              {errs.length > 0 && (
                <Badge tone="danger" className="hh-num">
                  报错 {errs.length} 条
                </Badge>
              )}
            </div>
            {errs.length > 0 ? (
              <ul className={s.importErrors}>
                {errs.map((e, i) => (
                  <li key={i}>{e}</li>
                ))}
              </ul>
            ) : (
              <div className="hh-row hh-small hh-success">
                <CheckCircle2 size={14} />
                全部记录已入库并同步刷新分析大屏
              </div>
            )}
          </div>
        )}
      </div>
    </Dialog>
  );
}
