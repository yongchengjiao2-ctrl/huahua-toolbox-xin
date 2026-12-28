// 素材预览：盖在播放器上面，单独放一个素材。不动时间线、不写草稿；成片的播放逻辑在 Player.tsx，这里不碰它。
import { AudioLines, FolderOpen, Pause, Play, Undo2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, mediaUrl, thumbUrl } from "@/lib/api";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import type { Media } from "@/lib/types";
import { tc, US } from "@/lib/util";
import { PaneGrip } from "../Panes";
import { keyAction, useKeys } from "../Shortcuts";
import { useMaster } from "../sound/solo";
import { closeSource, leaveByTimeline, type Source, useSource } from "./source";
import "./media.css";

/** 开着这些时，Esc 先归它们 */
const ABOVE = ".modal-mask, .hh-layer, .hh-pop, .menu";
const CODECS: Record<string, string> = { hevc: "H.265（HEVC）", h264: "H.264", prores: "ProRes", dnxhd: "DNxHD", mpeg4: "MPEG-4", mpeg2video: "MPEG-2", wmv3: "WMV", vc1: "VC-1", av1: "AV1", flv1: "FLV" };

/** 放不了的原因，说人话 */
async function reason(pid: string, m: Media): Promise<string> {
  const info = await Promise.race([api.mediaInfo(pid, m.id).catch(() => undefined), new Promise<"slow">((r) => setTimeout(() => r("slow"), 6000))]);
  const shared = /^(\\\\|\/\/)/.test(m.path);
  if (info === "slow") return shared ? "网络位置读不动，可能断开了。先在资源管理器里确认能打开" : "读取太久没有反应，移动硬盘或网络盘可能断开了";
  if (!info?.exists) return shared ? "网络位置连不上，或文件已经移走。先在资源管理器里确认能打开" : "找不到这个文件，可能已经移动、改名，或所在的磁盘没有连接";
  const codec = m.kind === "audio" ? info.acodec : info.vcodec;
  return `预览放不了这种${m.kind === "audio" ? "声音" : m.kind === "image" ? "图片" : "视频"}${codec ? `：编码是 ${CODECS[codec] || codec.toUpperCase()}` : ""}。文件还在，导出不受影响`;
}

export function SourcePreview() {
  const open = useSource((s) => s.open), pid = useCut((s) => s.project?.id);
  const media = useCut((s) => (open ? s.project?.media.find((m) => m.id === open.id) : undefined));
  useEffect(() => { if (open && !media) closeSource(); }, [open, media]); // 素材删掉了
  useEffect(() => () => closeSource(), []);
  if (!open || !media || !pid) return null;
  return <Stage key={`${media.id}:${media.edition || 0}`} open={open} m={media} pid={pid} />;
}

function Stage({ open, m, pid }: { open: Source; m: Media; pid: string }) {
  const fps = useCut((s) => s.project?.fps || 30), keys = useKeys();
  const film = useRef<HTMLVideoElement>(null), bar = useRef<HTMLInputElement>(null), clock = useRef<HTMLSpanElement>(null);
  const [playing, setPlaying] = useState(false);
  const [state, setState] = useState<"wait" | "slow" | "ready">("wait");
  const [bad, setBad] = useState("");
  const still = m.kind === "image", total = m.durationUs / US;
  const length = () => { const d = film.current?.duration; return d && Number.isFinite(d) ? d : total; };
  /** 拖得快时只追最后一个位置，不排一长串 */
  const want = useRef<number>(undefined);
  const go = (t: number) => {
    const el = film.current;
    if (!el) return;
    want.current = Math.max(0, Math.min(length() - 0.01, t));
    if (!el.seeking) { el.currentTime = want.current; want.current = undefined; }
    show(Math.max(0, t));
  };
  const show = (t: number) => {
    if (bar.current) { bar.current.value = String(Math.min(length(), t)); bar.current.style.setProperty("--fill", `${Math.min(100, (t / Math.max(0.01, length())) * 100)}%`); }
    if (clock.current) clock.current.textContent = tc(Math.min(length(), t) * US, fps);
  };
  const toggle = () => { const el = film.current; if (!el || bad) return; if (el.paused) void el.play().catch(() => undefined); else el.pause(); };
  const fail = () => { film.current?.pause(); setBad("正在查原因…"); void reason(pid, m).then(setBad); };
  const mute = useMaster((s) => s.off); // 声音总开关关着，素材也不出声
  useEffect(() => { if (film.current) film.current.muted = mute; }, [mute]);
  const act = useRef({ go, toggle, fail });
  act.current = { go, toggle, fail };

  // 装上文件、从头放；离开时一定停住并放掉文件
  useEffect(() => {
    const slow = window.setTimeout(() => setState((s) => (s === "wait" ? "slow" : s)), 900);
    const el = film.current;
    if (!el) return () => clearTimeout(slow);
    let raf = 0;
    el.src = mediaUrl(pid, m.id);
    const tick = () => { raf = requestAnimationFrame(tick); if (!el.seeking && want.current === undefined) show(el.currentTime); };
    tick();
    return () => { clearTimeout(slow); cancelAnimationFrame(raf); el.pause(); el.removeAttribute("src"); el.load(); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const el = film.current;
    if (!el) return;
    if (el.readyState && el.currentTime) el.currentTime = 0;
    void el.play().catch(() => undefined);
  }, [open.run]);

  // 时间线那边有动静就让位：开始播放、选了片段、换了分页或草稿
  useEffect(() => useCut.subscribe((n, old) => {
    if (n.playing || n.trial || n.view !== "editor" || n.leftTab !== "media" || n.project?.id !== pid || n.inside !== old.inside || (n.selection !== old.selection && n.selection.length)) closeSource();
  }), [pid]);
  useEffect(() => {
    const down = (e: PointerEvent) => { if ((e.target as Element).closest?.(".timeline")) leaveByTimeline(); };
    // 预览开着时，播放、逐帧、跳转这些键管的是素材，不动时间线的播放头
    const key = (e: KeyboardEvent) => {
      const el = film.current, busy = document.querySelector(ABOVE), id = keyAction(e);
      const run: Record<string, () => void> = {
        play: () => { if (!e.repeat) act.current.toggle(); },
        "frame.prev": () => { el?.pause(); if (el) act.current.go(el.currentTime - 1 / fps); }, "frame.next": () => { el?.pause(); if (el) act.current.go(el.currentTime + 1 / fps); },
        "second.prev": () => { if (el) act.current.go(el.currentTime - 1); }, "second.next": () => { if (el) act.current.go(el.currentTime + 1); },
        "go.start": () => act.current.go(0), "go.end": () => { el?.pause(); act.current.go(Infinity); },
      };
      const todo = busy ? undefined : e.key === "Escape" && !e.isComposing ? closeSource : id ? run[id] : undefined;
      if (!todo) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      todo();
    };
    window.addEventListener("pointerdown", down, true);
    window.addEventListener("keydown", key, true);
    return () => { window.removeEventListener("pointerdown", down, true); window.removeEventListener("keydown", key, true); };
  }, [fps]);

  const ready = () => setState("ready");
  return (
    <section className="panel player srcv" role="region" aria-label={`素材预览 ${m.name}`} data-source={m.id}>
      <header className="srcv__top"><em>素材预览</em><b title={m.name}>{m.name}</b>
        <button type="button" className="pill" title="回到成片（Esc）" onClick={closeSource}><Undo2 /> 回到成片</button></header>
      <div className="stagebox srcv__stage" onClick={toggle}>
        {m.kind !== "audio" && (state !== "ready" || bad) && <img className="srcv__poster" src={thumbUrl(pid, m.id, 0, 360)} alt="" onError={(e) => { e.currentTarget.hidden = true; }} />}
        {still
          ? <img className="srcv__pic" src={mediaUrl(pid, m.id)} alt={m.name} onLoad={ready} onError={fail} />
          : <video ref={film} className="srcv__pic" hidden={m.kind === "audio" || !!bad} playsInline preload="auto" onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} onEnded={() => setPlaying(false)}
              onLoadedData={(e) => { if (m.kind === "video" && !e.currentTarget.videoWidth) fail(); /* 只解得出声音 */ else ready(); }}
              onSeeked={(e) => { if (want.current !== undefined) { e.currentTarget.currentTime = want.current; want.current = undefined; } }} onError={fail} />}
        {m.kind === "audio" && !bad && <div className={`srcv__wave${playing ? " on" : ""}`}><AudioLines /></div>}
        {bad ? (
          <div className="srcv__say" role="alert" onClick={(e) => e.stopPropagation()}><b>放不了「{m.name}」</b><span>{bad}</span>
            <button type="button" className="btn" onClick={() => native.revealPath(m.path)}><FolderOpen /> 打开所在位置</button></div>
        ) : state === "slow" && <div className="srcv__say" role="status"><span>正在读取这个素材…</span></div>}
      </div>
      {!still && <input ref={bar} className="srcv__seek" type="range" aria-label="素材播放位置" min={0} max={total || 1} step={0.01} defaultValue={0} disabled={!!bad} onInput={(e) => go(Number(e.currentTarget.value))} />}
      <div className="pbar">
        <div className="left"><PaneGrip id="player" /><div className="tc">{still ? `${m.width || "?"}×${m.height || "?"}` : <><span ref={clock}>{tc(0, fps)}</span><small>/ {tc(m.durationUs, fps)}</small></>}</div></div>
        <div className="mid">{!still && <button type="button" className="playbtn" disabled={!!bad} title={keys.tip("播放 / 暂停素材", "play")} aria-label={playing ? "暂停素材" : "播放素材"} onClick={toggle}>{playing ? <Pause /> : <Play />}</button>}</div>
        <div className="right"><small className="srcv__kind">{{ video: "视频", image: "图片", audio: "音频" }[m.kind]}</small></div>
      </div>
    </section>
  );
}
