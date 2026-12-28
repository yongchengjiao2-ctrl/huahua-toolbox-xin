import { ExportIcon } from "@/fx/icons";
import { CircleAlert, Clapperboard, Film, FolderOpen, Headphones, Music2 } from "lucide-react";
import { Button, Chip, Dialog, Field, Input, Seg, Switch } from "@hh/ui";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { useKeys } from "./Shortcuts";
import { burst } from "@/fx/fx";
import { api } from "@/lib/api";
import { native } from "@/lib/native";
import { timelineEnd, useCut } from "@/lib/store";
import type { ExportFrame, ExportOptions } from "@/lib/types";
import { shortDur, US } from "@/lib/util";
import { ratioLabel } from "@/home/NewWizard";
import { ExportPreview } from "./ExportPreview";
import { exportDims, RATIO_DIMS, reshapes, trimOf } from "./exportFrame";
import { regionOf, stamp } from "./region";
import { openAll, soundNames, soloTracks } from "./sound/solo";

const RES: { id: ExportOptions["resolution"]; name: string }[] = [
  { id: "720", name: "720P" },
  { id: "1080", name: "1080P" },
  { id: "1440", name: "2K" },
  { id: "2160", name: "4K" },
  { id: "source", name: "原画" },
];
const FPS = [24, 25, 30, 50, 60];
const QUALITY: { id: ExportOptions["quality"]; name: string; bpp: number }[] = [
  { id: "low", name: "流畅", bpp: 0.05 },
  { id: "standard", name: "标准", bpp: 0.08 },
  { id: "high", name: "高清", bpp: 0.12 },
  { id: "max", name: "超清", bpp: 0.18 },
];
const KEY = "cut-export-opts";
const FOLLOW = "follow";
const pct = (v: number) => `${Math.max(1, Math.round(v * 100))}%`;

export function fmtBytes(b: number) {
  if (b >= 1 << 30) return `${(b / (1 << 30)).toFixed(2)} GB`;
  if (b >= 1 << 20) return `${(b / (1 << 20)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(b / 1024))} KB`;
}

export const OPEN_EXPORT = "cut:open-export";
export const openExport = () => window.dispatchEvent(new Event(OPEN_EXPORT));

/** 导出前要让用户知道的事，统一显示在左侧画面下面。要加新的提醒，在 ExportModal 的 notices 里添一条 */
export interface ExportNotice { key: string; text: string; icon?: ReactNode; action?: { label: string; run: () => void } }

function Notices({ list }: { list: ExportNotice[] }) {
  if (!list.length) return null;
  return (
    <ul className="ex-notices" aria-live="polite">
      {list.map((n) => (
        <li key={n.key} className={`ex-${n.key}`}>
          {n.icon || <CircleAlert />}
          <span>{n.text}{n.action && <button type="button" onClick={n.action.run}>{n.action.label}</button>}</span>
        </li>
      ))}
    </ul>
  );
}

export function ExportModal({ onClose }: { onClose: () => void }) {
  const p = useCut((s) => s.project)!;
  const info = useCut((s) => s.exportInfo);
  const outer = useCut((s) => s.whole);
  const keys = useKeys();
  const settings = useCut((s) => s.settings);
  const { startExport, loadExports, saveSettings } = useCut.getState();
  const saved = useMemo<Partial<ExportOptions> & { v?: number }>(() => {
    try {
      return JSON.parse(localStorage.getItem(KEY) || "{}");
    } catch {
      return {};
    }
  }, []);
  const [o, setO] = useState<ExportOptions>({
    resolution: saved.resolution || "1080",
    // 老记录里的帧率只是当时工程的帧率，不是用户选的，不沿用
    fps: (saved.v === 2 && saved.fps) || 0,
    fit: saved.fit || "crop",
    fill: saved.fill || "black",
    quality: saved.quality || "high",
    format: saved.format || "mp4",
    codec: saved.codec || "h264",
    hw: saved.hw ?? true,
    copyMedia: saved.copyMedia ?? false,
    draftRoot: saved.draftRoot || "",
  });
  const region = regionOf(p, useCut((s) => s.regions[p.id]));
  const [part, setPart] = useState(!!region); // 选了区域就默认导出区域，和时间线上高亮的一致
  const picked = part ? region : undefined;
  const [name, setName] = useState(p.name);
  const [probing, setProbing] = useState(true);
  const [sending, setSending] = useState(false);
  const set = (patch: Partial<ExportOptions>) => setO((x) => ({ ...x, ...patch }));

  // 比例不记：每次打开都跟随工程，免得上次的选择误导出
  const [ratio, setRatio] = useState(FOLLOW);
  const [srcFps, setSrcFps] = useState(0);
  const [frame, setFrame] = useState<ExportFrame>();

  useEffect(() => {
    useCut.getState().setPlaying(false); // 预览停在播放头这一帧
    loadExports(true).finally(() => setProbing(false));
    api.sourceFps(p.id).then((r) => setSrcFps(r.fps)).catch(() => undefined);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const draft = o.format === "jianying";
  const dir = draft ? settings.jianyingDir || info?.jianyingDir || "" : settings.exportDir || info?.defaultDir || "";
  // 完整路径：D:\\… 、\\\\服务器\\共享 或 /Users/…
  const root = o.draftRoot?.trim().replace(/^["“]|["”]$/g, "") || "";
  const rootBad = draft && !!o.copyMedia && !!root && !/^([a-z]:([\\/]|$)|\\\\[^\\]+\\[^\\]|\/)/i.test(root);
  const audioOnly = o.format === "mp3" || o.format === "wav";
  const hwList = info?.hwEncoders || [];
  const hwOk = hwList.some((e) => e.startsWith(o.codec === "hevc" ? "hevc" : "h264"));
  const whole = timelineEnd(p);
  const dur = picked ? picked.endUs - picked.startUs : whole;
  const own = p.fps || 30, fps = o.fps || own;
  const shape = audioOnly || ratio === FOLLOW ? undefined : ratio;
  const reshape = reshapes(p, shape);
  const [w, h] = exportDims(p, draft ? "source" : o.resolution, reshape ? shape : undefined);
  const trim = reshape ? trimOf(p, shape!, o.fit !== "contain") : undefined;
  const fpsHint = o.fps && srcFps && o.fps > srcFps + 0.5 ? `素材最高 ${Math.round(srcFps * 100) / 100} 帧，选 ${o.fps} 不会更流畅，${draft ? "只会让剪映导出的文件变大" : "只会变大"}` : undefined;
  const notices: ExportNotice[] = [];
  const film = outer ?? p, solo = soloTracks(film); // 导出的是整条时间线，所以看最外层
  if (solo.length) notices.push({ key: "solo", icon: <Headphones />, text: `现在只听 ${soundNames(film, solo)}，其他轨道不会导出声音。`, action: { label: "全部打开", run: () => { useCut.getState().leave(0); void openAll(); } } });
  if (reshape && frame) {
    const whole = { label: "改成完整显示", run: () => set({ fit: "contain" }) };
    const text = frame.notes?.length ? `${frame.notes.join("。")}。` : "";
    if (o.fit !== "contain" && frame.cutPictures) notices.push({ key: "cut", text: `有 ${frame.cutPictures} 段画中画会被裁到${text ? "，里面的字也可能被裁" : ""}。`, action: whole });
    else if (o.fit !== "contain" && text) notices.push({ key: "cut", text, action: whole });
    if (frame.longText) notices.push({ key: "long", text: `有 ${frame.longText} 条文字偏长，折成两行仍放不下，建议拆短。` });
  }
  const est = useMemo(() => {
    const sec = dur / US;
    if (o.format === "wav") return sec * 48000 * 4;
    if (o.format === "mp3") return sec * 24000;
    const bpp = QUALITY.find((q) => q.id === o.quality)!.bpp * (o.codec === "hevc" ? 0.6 : 1);
    return (w * h * fps * bpp * sec) / 8 + sec * 24000;
  }, [dur, w, h, fps, o]);

  const go = async (e: React.MouseEvent) => {
    setSending(true);
    localStorage.setItem(KEY, JSON.stringify({ ...o, v: 2 }));
    const ok = await startExport({ ...o, ratio: shape, fit: reshape ? o.fit : undefined, fill: reshape && o.fit === "contain" ? o.fill : undefined, name, dir, hw: o.hw && hwOk, ...picked });
    setSending(false);
    if (ok) {
      burst(e.clientX, e.clientY, 24);
      onClose();
    }
  };

  type Fmt = ExportOptions["format"];
  return (
    <Dialog
      open
      width={880}
      className="export-dialog"
      onClose={onClose}
      title={<><ExportIcon className="ex-title-ic" /> 导出</>}
      description={picked ? `${p.name} · 选定区域 ${stamp(picked.startUs)}–${stamp(picked.endUs)}` : `${p.name} · ${shortDur(dur)}`}
      footer={<>
        {keys.of("export") ? <Chip size="sm" mono style={{ marginRight: "auto" }}>{keys.of("export")}</Chip> : <span style={{ marginRight: "auto" }} />}
        <Button onClick={onClose}>取消</Button>
        {/* 这里是当前窗口唯一的提交操作，用白色主按钮 */}
        <Button variant="primary" icon={<ExportIcon />} loading={sending} disabled={dur <= 0 || rootBad} onClick={go}>{dur <= 0 ? "时间线是空的" : "导出"}</Button>
      </>}
    >
      <div className="ex-body">
        <div className="ex-cover">
          {audioOnly ? <div className="ex-stage ex-stage--sound"><Music2 size={34} /></div> : <ExportPreview ratio={shape} fit={o.fit} fill={o.fill} onFrame={setFrame} />}
          <div className="ex-meta">
            <b>{picked ? stamp(dur) : shortDur(dur)}</b>
            <span>{audioOnly ? o.format.toUpperCase() : `${w}×${h} · ${fps} 帧`}</span>
            <span>{draft ? "剪映草稿" : `约 ${fmtBytes(est)}`}</span>
            {trim && <span>{o.fit === "contain" ? `${trim.horizontal ? "左右" : "上下"}各留${o.fill === "blur" ? "模糊背景" : "黑边"} ${pct(trim.part)}` : `${trim.horizontal ? "左右" : "上下"}各裁掉 ${pct(trim.part)}`}</span>}
          </div>
          <Notices list={notices} />
        </div>
        <div className="ex-form">
          <Field label="标题"><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
          <Field label="范围" hint={picked ? "只导出选定的这一段。要导出全部，点「整条」" : region ? undefined : [`想只导出一段：按住 Shift 在时间线的标尺上拖`, keys.of("region.in") && keys.of("region.out") && `或按 ${keys.of("region.in")}、${keys.of("region.out")} 设入点和出点`].filter(Boolean).join("，")}>
            <Seg aria-label="导出范围" value={picked ? "part" : "whole"} onChange={(v) => setPart(v === "part")}
              options={[{ value: "whole", label: `整条 ${shortDur(whole)}` }, { value: "part", label: region ? `选定区域 ${stamp(region.endUs - region.startUs)}` : "选定区域", disabled: !region }]} />
          </Field>
          <Field label="导出至">
            <div className="ex-dir">
              <span title={dir}>{dir || "请选择目录"}</span>
              <Button
                icon={<FolderOpen />}
                onClick={async () => {
                  const d = await native.pickFolder(dir, draft ? "选择剪映草稿根目录" : "选择导出目录");
                  if (d) saveSettings(draft ? { jianyingDir: d } : { exportDir: d });
                }}
              >
                更改
              </Button>
            </div>
          </Field>
          <Field label="格式" hint={info?.mp3 === false ? "MP3：本机 FFmpeg 不带 MP3 编码器，可以改用 WAV" : undefined}>
            <Seg<Fmt>
              aria-label="格式"
              value={o.format}
              onChange={(f) => set({ format: f })}
              options={[
                { value: "mp4", label: "MP4", icon: <Film /> },
                { value: "mov", label: "MOV", icon: <Film /> },
                { value: "mp3", label: "MP3", icon: <Music2 />, disabled: info?.mp3 === false },
                { value: "wav", label: "WAV", icon: <Music2 /> },
                { value: "jianying", label: "剪映草稿", icon: <Clapperboard /> },
              ]}
            />
          </Field>
          {!audioOnly && (
            <>
              <Field label="画面比例" hint={shape && !reshape ? "和工程的比例一样，画面不用处理" : reshape ? "只影响这次导出，不改工程" : undefined}>
                <Seg aria-label="画面比例" value={ratio} onChange={setRatio}
                  options={[{ value: FOLLOW, label: `跟随工程（${ratioLabel(p.ratio)}）` }, ...Object.keys(RATIO_DIMS).map((r) => ({ value: r, label: r }))]} />
              </Field>
              {reshape && (
                <Field label="画面处理">
                  <div className="ex-row">
                    <Seg aria-label="画面处理" value={o.fit!} onChange={(v) => set({ fit: v })} options={[{ value: "crop", label: "裁切填满" }, { value: "contain", label: "完整显示" }]} />
                    {o.fit === "contain" && <span className="ex-pair">空白处<Seg aria-label="空白处" value={o.fill!} onChange={(v) => set({ fill: v })} options={[{ value: "black", label: "黑色" }, { value: "blur", label: "模糊背景" }]} /></span>}
                  </div>
                </Field>
              )}
              {!draft && (
                <Field label="分辨率">
                  <div className="ex-row">
                    <Seg aria-label="分辨率" value={o.resolution} onChange={(r) => set({ resolution: r })} options={RES.map((r) => ({ value: r.id, label: r.name }))} />
                    <span className="ex-dims">{w}×{h}</span>
                  </div>
                </Field>
              )}
              <Field label="帧率" hint={fpsHint}>
                <Seg aria-label="帧率" value={String(o.fps)} onChange={(f) => set({ fps: Number(f) })} options={[{ value: "0", label: `跟随工程（${own}）` }, ...FPS.map((f) => ({ value: String(f), label: String(f) }))]} />
              </Field>
            </>
          )}
          {draft && (
            <>
              <Field label="素材">
                <Seg aria-label="素材" value={o.copyMedia ? "copy" : "ref"} onChange={(v) => set({ copyMedia: v === "copy" })}
                  options={[{ value: "ref", label: "引用原文件" }, { value: "copy", label: "复制进草稿" }]} />
              </Field>
              {o.copyMedia && (
                <Field label="草稿目录" error={rootBad ? "要填完整路径，例如 D:\\JianyingPro Drafts" : undefined}
                  hint={root ? "素材路径会按这个目录写。导出后把整个草稿文件夹拷到那个目录下，不要改文件夹名字" : "草稿就在本机打开时不用填。不填又拷到别的电脑，要在剪映里重新链接素材，素材在草稿的 Resources 文件夹里"}>
                  <Input value={o.draftRoot} placeholder="剪映电脑上的草稿目录，可不填，例如 D:\JianyingPro Drafts" onChange={(e) => set({ draftRoot: e.target.value })} />
                </Field>
              )}
              <div className="ex-note">
                时间线、标记、变速与曲线变速、倒放、关键帧、转场、文字与字幕、音量与淡入淡出都会写入草稿；滤镜换成剪映里风格相近的免费滤镜。
                剪映没有对应的特效和文字动画会在导出记录里列出。{info?.jianyingApp === false && "本机没有检测到剪映专业版，要拷到装了剪映的电脑上打开，请选「复制进草稿」。"}
              </div>
            </>
          )}
          {!audioOnly && !draft && (
            <>
              <Field label="画质">
                <Seg aria-label="画质" value={o.quality} onChange={(q) => set({ quality: q })} options={QUALITY.map((q) => ({ value: q.id, label: q.name }))} />
              </Field>
              <Field label="编码" hint={hwOk ? `显卡编码：${hwList.join(" · ")}` : probing ? "正在检测显卡编码…" : "未检测到可用的显卡编码，会用 CPU 编码"}>
                <div className="ex-row">
                  <Seg aria-label="编码" value={o.codec} onChange={(c) => set({ codec: c })}
                    options={[{ value: "h264", label: "H.264" }, { value: "hevc", label: "H.265", disabled: info?.hevc === false }]} />
                  <span className="ex-hw"><Switch size="sm" label={probing ? "检测中…" : "显卡加速"} checked={!!o.hw && hwOk} disabled={!hwOk} onChange={(v) => set({ hw: v })} /></span>
                </div>
              </Field>
            </>
          )}
        </div>
      </div>
    </Dialog>
  );
}
