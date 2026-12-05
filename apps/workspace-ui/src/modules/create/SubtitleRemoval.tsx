import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent } from "react";
import { Download, Eraser, Film, RefreshCw, Sparkles, Sprout } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { authMediaUrl } from "@/core/conn";
import {
  Badge,
  Button,
  Checkbox,
  ErrorState,
  Field,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  Tag,
  toast,
} from "@/ui";
import {
  Advanced,
  CreditHint,
  RunBar,
  Workbench,
  chargeNote,
  refreshCredits,
  useGeneration,
  useSessionState,
} from "./shared";
import s from "./create.module.css";

interface SandboxFile {
  name: string;
  displayPath: string;
  kind: string;
  streamUrl: string;
}

interface CropBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

interface SubtitleRemovalResult {
  inputDisplayPath: string;
  outputDisplayPath: string;
  outputStreamUrl: string;
  delogoFilter: string;
  frameWidth: number;
  frameHeight: number;
  chargedPoints?: number;
  billingMode?: string;
}

function clampBox(next: CropBox): CropBox {
  const x = Math.max(1, Math.min(90, Math.round(next.x)));
  const y = Math.max(1, Math.min(92, Math.round(next.y)));
  const width = Math.max(5, Math.min(96, Math.min(98 - x, Math.round(next.width))));
  const height = Math.max(4, Math.min(45, Math.min(98 - y, Math.round(next.height))));
  return { x, y, width, height };
}

const BOX_PRESETS: Array<{ label: string; box: CropBox }> = [
  { label: "底部双行字幕", box: { x: 10, y: 76, width: 80, height: 14 } },
  { label: "底部单行字幕", box: { x: 12, y: 82, width: 76, height: 9 } },
  { label: "顶部水印 / 标题", box: { x: 10, y: 5, width: 80, height: 11 } },
];

export default function SubtitleRemoval({ tool }: ToolPageProps) {
  const [videos, setVideos] = useState<SandboxFile[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [seeding, setSeeding] = useState(false);

  const [selectedVideo, setSelectedVideo] = useSessionState<string>("sub:video", "");
  const [box, setBox] = useSessionState<CropBox>("sub:box", { x: 10, y: 76, width: 80, height: 14 });
  const [byok, setByok] = useSessionState<boolean>("sub:byok", false);

  const gen = useGeneration<SubtitleRemovalResult>("sub");

  const stageRef = useRef<HTMLDivElement | null>(null);
  const previewVideoRef = useRef<HTMLVideoElement | null>(null);
  const resultVideoRef = useRef<HTMLVideoElement | null>(null);
  const dragRef = useRef<{
    mode: "move" | "resize";
    startX: number;
    startY: number;
    orig: CropBox;
  } | null>(null);

  const loadFiles = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await api.get<{ files: SandboxFile[] }>("/api/v1/sandbox/files");
      const vids = (res.files || []).filter((f) => f.kind === "video");
      setVideos(vids);
      setSelectedVideo((prev) => (prev && vids.some((v) => v.displayPath === prev) ? prev : vids[0]?.displayPath || ""));
    } catch (e) {
      setError(e);
    } finally {
      setLoading(false);
    }
  }, [setSelectedVideo]);

  useEffect(() => {
    loadFiles();
  }, [loadFiles]);

  // 卸载时清理视频播放资源
  useEffect(() => {
    return () => {
      [previewVideoRef.current, resultVideoRef.current].forEach((v) => {
        if (!v) return;
        v.pause();
        v.removeAttribute("src");
        v.load();
      });
    };
  }, []);

  const handleSeed = async () => {
    setSeeding(true);
    try {
      await api.post("/api/v1/editing/sandbox/seed", {});
      toast.success("已在专属沙箱生成标准测试成片与封面素材");
      await loadFiles();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSeeding(false);
    }
  };

  const updateBoxKey = (key: keyof CropBox, val: number) => {
    setBox((prev) => clampBox({ ...prev, [key]: val }));
  };

  const onBoxPointerDown = (mode: "move" | "resize") => (e: PointerEvent<HTMLDivElement>) => {
    e.stopPropagation();
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = { mode, startX: e.clientX, startY: e.clientY, orig: { ...box } };
  };

  const onBoxPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const d = dragRef.current;
    const stage = stageRef.current;
    if (!d || !stage) return;
    const rect = stage.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const dxPct = ((e.clientX - d.startX) / rect.width) * 100;
    const dyPct = ((e.clientY - d.startY) / rect.height) * 100;
    if (d.mode === "move") {
      const nx = Math.max(1, Math.min(98 - d.orig.width, d.orig.x + dxPct));
      const ny = Math.max(1, Math.min(98 - d.orig.height, d.orig.y + dyPct));
      setBox(clampBox({ ...d.orig, x: nx, y: ny }));
    } else {
      setBox(clampBox({ ...d.orig, width: d.orig.width + dxPct, height: d.orig.height + dyPct }));
    }
  };

  const onBoxPointerUp = () => {
    dragRef.current = null;
  };

  const handleRun = async () => {
    if (!selectedVideo) {
      toast.warning("请先选择沙箱内的源视频文件，或点击右上角生成沙箱测试视频");
      return;
    }
    const res = await gen.run(() =>
      api.post<SubtitleRemovalResult>("/api/v1/creation/subtitle-removal", {
        inputVideoPath: selectedVideo,
        unit: "percent",
        x: box.x,
        y: box.y,
        width: box.width,
        height: box.height,
        byok,
      })
    );
    if (res) {
      refreshCredits();
      const note = chargeNote(res);
      toast.success(`视频硬字幕区域已擦除并导出 MP4${note ? ` · ${note}` : ""}`);
    }
  };

  const activeVid = useMemo(() => videos.find((v) => v.displayPath === selectedVideo) || null, [videos, selectedVideo]);
  const r = gen.result;

  return (
    <Page className={s.cq}>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="可视化拖拽框选视频硬字幕区域，使用 FFmpeg delogo 滤镜重绘并导出干净成片"
        actions={
          <>
            <Button icon={<Sprout />} loading={seeding} onClick={handleSeed}>
              生成沙箱测试视频
            </Button>
            <Button icon={<RefreshCw />} onClick={loadFiles}>
              刷新列表
            </Button>
          </>
        }
      />

      {loading && videos.length === 0 ? (
        <Panel>
          <LoadingBlock rows={5} />
        </Panel>
      ) : error && videos.length === 0 ? (
        <ErrorState error={error} onRetry={loadFiles} />
      ) : (
        <Workbench
          input={
            <Panel title="可视化字幕框选" subtitle="可直接拖动选框或拖右下角缩放">
              <div ref={stageRef} className={s.cropStage}>
                {activeVid ? (
                  <video
                    ref={previewVideoRef}
                    src={authMediaUrl(activeVid.streamUrl)}
                    muted
                    loop
                    autoPlay
                    playsInline
                    className={s.cropVideo}
                  />
                ) : (
                  <div className={s.cropEmpty}>
                    <Film size={28} />
                    <span>请点击右上角「生成沙箱测试视频」加载源片</span>
                  </div>
                )}
                <div
                  className={s.cropBox}
                  style={{
                    left: `${box.x}%`,
                    top: `${box.y}%`,
                    width: `${box.width}%`,
                    height: `${box.height}%`,
                  }}
                  onPointerDown={onBoxPointerDown("move")}
                  onPointerMove={onBoxPointerMove}
                  onPointerUp={onBoxPointerUp}
                  onPointerCancel={onBoxPointerUp}
                >
                  <span className={s.cropLabel}>硬字幕擦除框</span>
                  <div
                    className={s.cropHandle}
                    onPointerDown={onBoxPointerDown("resize")}
                    onPointerMove={onBoxPointerMove}
                    onPointerUp={onBoxPointerUp}
                    onPointerCancel={onBoxPointerUp}
                  />
                </div>
              </div>
              <div className="hh-xs hh-subtle" style={{ textAlign: "center", marginTop: 8 }}>
                当前坐标：X {box.x}% · Y {box.y}% · 宽 {box.width}% · 高 {box.height}%
              </div>
            </Panel>
          }
          output={
            <div className={s.benchOutput}>
              <Panel
                title="擦除区域与源视频配置"
                icon={<Eraser />}
                footer={
                  <RunBar hint={<CreditHint scene={tool.creditScene || "video_inpaint"} />}>
                    <Button variant="primary" icon={<Sparkles />} loading={gen.running} onClick={handleRun}>
                      执行硬字幕擦除导出
                    </Button>
                  </RunBar>
                }
              >
                <div className={s.formCol}>
                  <Field label="选择沙箱内源视频文件" required hint="严格经由沙箱路径防越界校验">
                    <Select
                      value={selectedVideo}
                      onChange={(e) => setSelectedVideo(e.target.value)}
                      placeholder="-- 请选择源视频 --"
                      options={videos.map((v) => ({ value: v.displayPath, label: v.displayPath }))}
                    />
                  </Field>

                  <div className={s.chips}>
                    <span className="hh-xs hh-subtle" style={{ alignSelf: "center" }}>
                      快捷框位：
                    </span>
                    {BOX_PRESETS.map((p) => (
                      <Tag key={p.label} onClick={() => setBox(clampBox(p.box))}>
                        {p.label}
                      </Tag>
                    ))}
                  </div>

                  <div className={s.formRow}>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>X 起点</span>
                        <span className="hh-mono">{box.x}%</span>
                      </div>
                      <input
                        type="range"
                        min={1}
                        max={90}
                        value={box.x}
                        className={s.rangeInput}
                        onChange={(e) => updateBoxKey("x", Number(e.target.value))}
                      />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>Y 起点</span>
                        <span className="hh-mono">{box.y}%</span>
                      </div>
                      <input
                        type="range"
                        min={1}
                        max={92}
                        value={box.y}
                        className={s.rangeInput}
                        onChange={(e) => updateBoxKey("y", Number(e.target.value))}
                      />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>擦除宽度</span>
                        <span className="hh-mono">{box.width}%</span>
                      </div>
                      <input
                        type="range"
                        min={5}
                        max={96}
                        value={box.width}
                        className={s.rangeInput}
                        onChange={(e) => updateBoxKey("width", Number(e.target.value))}
                      />
                    </div>
                    <div className={s.rangeField}>
                      <div className={s.rangeHead}>
                        <span>擦除高度</span>
                        <span className="hh-mono">{box.height}%</span>
                      </div>
                      <input
                        type="range"
                        min={4}
                        max={45}
                        value={box.height}
                        className={s.rangeInput}
                        onChange={(e) => updateBoxKey("height", Number(e.target.value))}
                      />
                    </div>
                  </div>

                  <Advanced>
                    <Checkbox label="本机自备凭据（BYOK 零扣分）" checked={byok} onChange={setByok} />
                  </Advanced>
                </div>
              </Panel>

              {r && (
                <Panel
                  title="擦除成片预览"
                  subtitle={
                    <>
                      <span className={s.code}>{r.outputDisplayPath}</span>
                      {chargeNote(r) ? ` · ${chargeNote(r)}` : ""}
                    </>
                  }
                  actions={
                    <a
                      href={authMediaUrl(r.outputStreamUrl)}
                      download={r.outputDisplayPath.split(/[\\/]/).pop() || "subtitle_removed.mp4"}
                      className="hh-btn hh-btn--sm"
                    >
                      <Download size={13} />
                      <span>下载成片</span>
                    </a>
                  }
                >
                  <div className={s.formCol}>
                    <div className="hh-row-wrap hh-small hh-muted">
                      <span>滤镜参数：</span>
                      <span className={s.code}>{r.delogoFilter}</span>
                      {r.frameWidth > 0 && r.frameHeight > 0 && (
                        <Badge>
                          {r.frameWidth}×{r.frameHeight}
                        </Badge>
                      )}
                    </div>
                    <video
                      ref={resultVideoRef}
                      controls
                      src={authMediaUrl(r.outputStreamUrl)}
                      style={{
                        width: "100%",
                        maxHeight: 300,
                        borderRadius: "var(--r-sm)",
                        background: "var(--surface-2)",
                      }}
                    />
                  </div>
                </Panel>
              )}
            </div>
          }
        />
      )}
    </Page>
  );
}
