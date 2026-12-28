import { Button, Seg, Switch } from "@hh/ui";
import { useEffect, useState } from "react";
import { fmtBytes } from "@/editor/ExportModal";
import { askSources } from "@/editor/play/source";
import { api } from "@/lib/api";
import { recorder } from "@/editor/play/record";
import { native } from "@/lib/native";
import { useCut } from "@/lib/store";
import { Row } from "./SettingsCenter";

const MODES = [
  { value: "auto", label: "自动", desc: "4K、H.265、码率很高和网络盘上的视频，后台做一份 720P 的小文件给预览用。导出仍用原片" },
  { value: "all", label: "全部视频", desc: "每个用到的视频都做，电脑较慢时更流畅，多占一些硬盘空间。导出仍用原片" },
  { value: "off", label: "不做", desc: "直接播原片，不多占空间。只有这台电脑放不了的格式才会做" },
] as const;

/** 设置 → 剪辑：播放 */
export function PlayPrefs() {
  const { settings, saveSettings, toast } = useCut();
  const [on, setOn] = useState(recorder.on);
  const mode = MODES.find((m) => m.value === (settings.previewFiles || "auto"))!;
  const [used, setUsed] = useState<number>();
  const [busy, setBusy] = useState(false);
  const load = () => void api.storage().then((s) => setUsed(s.playBytes)).catch(() => undefined);
  useEffect(load, []);
  const clear = async () => {
    setBusy(true);
    try {
      const { freed } = await api.clearPreviews(), id = useCut.getState().project?.id;
      toast(`已清理 ${fmtBytes(freed)}`, "ok");
      if (id) askSources(id);
      load();
    } catch (e: any) { toast(e.message, "err"); } finally { setBusy(false); }
  };
  const save = () => {
    if (!recorder.size) return toast("还没有记录，先播放一遍卡顿的地方", "info");
    const url = URL.createObjectURL(new Blob([recorder.report()], { type: "application/json" })), a = document.createElement("a");
    a.href = url;
    a.download = `花花剪辑播放诊断-${new Date().toISOString().slice(0, 16).replace(/[T:]/g, "-")}.json`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 10000);
  };
  return (
    <>
      <h3 className="sgroup">播放</h3>
      <Row name="预览文件" desc={<>{mode.desc}。放在本机，不改动原素材</>}><Seg size="sm" aria-label="预览文件" value={mode.value} onChange={(v) => void saveSettings({ previewFiles: v === "auto" ? "" : v })} options={MODES.map(({ value, label }) => ({ value, label }))} /></Row>
      <Row name="预览文件最多占" desc={<>超过时自动删掉最久没用的，用到会重新做{used !== undefined && `。现在占 ${used ? fmtBytes(used) : "0"}`}</>}>
        <Seg size="sm" aria-label="预览文件最多占" value={String(settings.previewLimitGB || 10)} onChange={(v) => void saveSettings({ previewLimitGB: Number(v) })} options={[5, 10, 20, 50].map((v) => ({ value: String(v), label: `${v} GB` }))} />
        <Button size="sm" loading={busy} disabled={!used} onClick={() => void clear()}>清理</Button>
      </Row>
      <Row name="播放诊断" desc={<>播放还卡时打开它，把卡的地方播一遍，再导出发给我们。只记时间和播放器状态，没有文件名、画面和账号</>}>
          {on && <><Button size="sm" onClick={save}>导出记录</Button><Button size="sm" onClick={() => { if (!recorder.size) return toast("还没有记录，先播放一遍卡顿的地方", "info"); void native.copy(recorder.report()); toast("已复制，可以直接粘贴发送", "ok"); }}>复制</Button></>}
          <Switch label="播放诊断" checked={on} onChange={(v) => { recorder.turn(v); setOn(v); }} />
        </Row>
    </>
  );
}
