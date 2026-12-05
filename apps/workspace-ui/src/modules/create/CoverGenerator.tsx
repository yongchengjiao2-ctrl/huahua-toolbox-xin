import { useState } from "react";
import { Brush, Code2, Download, Image as ImageIcon, Sparkles } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api } from "@/core/api";
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  Field,
  Input,
  Page,
  PageHeader,
  Panel,
  Select,
  Textarea,
  toast,
} from "@/ui";
import {
  Advanced,
  CreditHint,
  GenerationPanel,
  RunBar,
  Workbench,
  chargeNote,
  downloadText,
  refreshCredits,
  safeName,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface CoverPoster {
  episode: number;
  aspectRatio: string;
  width: number;
  height: number;
  svgMarkup: string;
  pngDataUri?: string;
  pngDataURI?: string;
}

interface CoverResult {
  dramaTitle: string;
  aspectRatio: string;
  posters: CoverPoster[];
  photoshopJsx: string;
  chargedPoints?: number;
  billingMode?: string;
  engineNotice?: string;
}

interface CoverDraft {
  title: string;
  sub: string;
  tagBadge: string;
  ratio: string;
  palette: string;
  start: string;
  end: string;
  prompt: string;
  byok: boolean;
}

function svgToDataUrl(svg: string): string {
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg || "");
}

export default function CoverGenerator({ tool }: ToolPageProps) {
  const [draft, setDraft] = useSessionState<CoverDraft>("cover:draft", {
    title: "风雪断魂刀",
    sub: "一刀斩尽天下敌 · 逆袭高燃",
    tagBadge: "",
    ratio: "9:16",
    palette: "jade_wuxia",
    start: "1",
    end: "3",
    prompt: "冷冽风雪古刹，主角仗刀逆光剪影，电影级体积光",
    byok: false,
  });

  const gen = useGeneration<CoverResult>("cover");
  const [previewPoster, setPreviewPoster] = useState<CoverPoster | null>(null);

  const patch = (p: Partial<CoverDraft>) => setDraft((prev) => ({ ...prev, ...p }));

  const handleGenerate = async () => {
    if (!draft.title.trim()) {
      toast.warning("请先填写剧名大字");
      return;
    }
    const epStart = Math.max(1, Number(draft.start || 1));
    const epEnd = Math.max(epStart, Number(draft.end || epStart));
    const res = await gen.run(() =>
      api.post<CoverResult>("/api/v1/creation/covers/generate", {
        dramaTitle: draft.title.trim(),
        subtitle: draft.sub.trim(),
        tagBadge: draft.tagBadge.trim() || undefined,
        aspectRatio: draft.ratio,
        palette: draft.palette,
        episodeStart: epStart,
        episodeEnd: epEnd,
        visualPrompt: draft.prompt.trim(),
        byok: draft.byok,
      })
    );
    if (res) {
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`已生成 ${res.posters?.length || 0} 张封面海报及 Photoshop .jsx 脚本${note ? ` · ${note}` : ""}`);
    }
  };

  const r = gen.result;

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="批量生成 9:16 / 16:9 / 4:5 剧集封面海报（PNG 底图 + SVG 矢量稿）及 Photoshop 自动化脚本"
      />

      <Workbench
        input={
          <Panel
            title="封面参数配置"
            icon={<Brush />}
            footer={
              <RunBar hint={<CreditHint scene={tool.creditScene || "image_gen"} />}>
                <Button variant="primary" icon={<Sparkles />} loading={gen.running} onClick={handleGenerate}>
                  批量生成剧集封面
                </Button>
              </RunBar>
            }
          >
            <div className={s.formCol}>
              <Field label="剧名大字" required>
                <Input
                  value={draft.title}
                  onChange={(e) => patch({ title: e.target.value })}
                  placeholder="例如：风雪断魂刀"
                />
              </Field>
              <Field label="爆款副标题">
                <Input
                  value={draft.sub}
                  onChange={(e) => patch({ sub: e.target.value })}
                  placeholder="例如：一刀斩尽天下敌 · 逆袭高燃"
                />
              </Field>

              <div className={s.formRow}>
                <Field label="画幅比例">
                  <Select
                    value={draft.ratio}
                    onChange={(e) => patch({ ratio: e.target.value })}
                    options={[
                      { value: "9:16", label: "9:16 竖屏短剧" },
                      { value: "16:9", label: "16:9 横屏 2K" },
                      { value: "4:5", label: "4:5 社媒海报" },
                    ]}
                  />
                </Field>
                <Field label="视觉配色方案">
                  <Select
                    value={draft.palette}
                    onChange={(e) => patch({ palette: e.target.value })}
                    options={[
                      { value: "jade_wuxia", label: "青玉武侠金" },
                      { value: "crimson_gold", label: "赤焰黑金爽剧" },
                      { value: "night_neon", label: "赛博深海霓虹" },
                      { value: "royal_purple", label: "紫金古言权谋" },
                    ]}
                  />
                </Field>
              </div>

              <div className={s.formRow}>
                <Field label="起始集">
                  <Input
                    type="number"
                    min={1}
                    value={draft.start}
                    onChange={(e) => patch({ start: e.target.value })}
                  />
                </Field>
                <Field label="结束集">
                  <Input
                    type="number"
                    min={1}
                    value={draft.end}
                    onChange={(e) => patch({ end: e.target.value })}
                  />
                </Field>
              </div>

              <Field label="画面构图描述">
                <Textarea
                  rows={3}
                  value={draft.prompt}
                  onChange={(e) => patch({ prompt: e.target.value })}
                  placeholder="描述主体人物姿态、光影氛围与背景元素…"
                />
              </Field>

              <Advanced>
                <Field label="角标文案（可选）">
                  <Input
                    value={draft.tagBadge}
                    onChange={(e) => patch({ tagBadge: e.target.value })}
                    placeholder="如：独播热剧 / 全网首播"
                  />
                </Field>
                <Checkbox
                  label="本机自备凭据（BYOK 零扣分）"
                  checked={draft.byok}
                  onChange={(v) => patch({ byok: v })}
                />
              </Advanced>
            </div>
          </Panel>
        }
        output={
          <GenerationPanel
            title="生成海报预览"
            icon={<ImageIcon />}
            subtitle={
              r
                ? `${r.posters?.length || 0} 张 · ${r.aspectRatio}${chargeNote(r) ? ` · ${chargeNote(r)}` : ""}`
                : undefined
            }
            status={gen.status}
            hasResult={Boolean(r?.posters?.length)}
            error={gen.error}
            startedAt={gen.startedAt}
            runningLabel="正在排版生成剧集封面与 Photoshop 脚本…"
            emptyTitle="封面海报会显示在这里"
            emptyDescription="配置剧名、配色与集数范围后点击「批量生成剧集封面」"
            onRegenerate={handleGenerate}
            actions={
              r?.photoshopJsx ? (
                <Button
                  size="sm"
                  variant="soft"
                  icon={<Code2 />}
                  onClick={() => {
                    downloadText(r.photoshopJsx, "huahua_batch_cover.jsx", "text/javascript;charset=utf-8");
                    toast.success("已导出 Photoshop 批量脚本 (.jsx)");
                  }}
                >
                  导出 Photoshop 脚本 (.jsx)
                </Button>
              ) : undefined
            }
          >
            {r && (
              <div className={s.posterGrid}>
                {r.posters.map((p) => {
                  const pngHref = p.pngDataUri || p.pngDataURI || "";
                  const baseFile = `${safeName(r.dramaTitle, "cover")}_第${p.episode}集`;
                  return (
                    <div key={p.episode} className={s.posterCard}>
                      <div className="hh-between" style={{ width: "100%" }}>
                        <Badge tone="accent">第 {p.episode} 集</Badge>
                        <span className="hh-xs hh-subtle hh-mono">
                          {p.width}×{p.height}
                        </span>
                      </div>

                      <div
                        className={s.posterFrame}
                        onClick={() => setPreviewPoster(p)}
                        title="点击查看大图"
                      >
                        <img src={svgToDataUrl(p.svgMarkup)} alt={`${r.dramaTitle} 第${p.episode}集`} />
                      </div>

                      <div className={s.posterActions}>
                        {pngHref && (
                          <a href={pngHref} download={`${baseFile}.png`} className="hh-btn hh-btn--sm">
                            <Download size={13} />
                            <span>PNG 底图</span>
                          </a>
                        )}
                        <Button
                          size="sm"
                          icon={<Download />}
                          onClick={() =>
                            downloadText(p.svgMarkup, `${baseFile}.svg`, "image/svg+xml;charset=utf-8")
                          }
                        >
                          矢量 (.svg)
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </GenerationPanel>
        }
      />

      <Dialog
        open={Boolean(previewPoster)}
        onClose={() => setPreviewPoster(null)}
        title={previewPoster ? `${r?.dramaTitle || ""} · 第 ${previewPoster.episode} 集` : "封面大图"}
        size="lg"
      >
        {previewPoster && (
          <div style={{ textAlign: "center" }}>
            <img
              src={svgToDataUrl(previewPoster.svgMarkup)}
              alt="封面大图"
              style={{ maxWidth: "100%", maxHeight: 540, borderRadius: "var(--r-sm)" }}
            />
          </div>
        )}
      </Dialog>
    </Page>
  );
}
