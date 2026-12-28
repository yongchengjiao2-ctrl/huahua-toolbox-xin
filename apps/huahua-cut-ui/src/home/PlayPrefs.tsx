import { Button, Seg, Switch } from "@hh/ui";
import { useState } from "react";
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
      <Row name="预览文件" desc={<>{mode.desc}。在「存储」里清理缓存会一起清掉</>}><Seg size="sm" aria-label="预览文件" value={mode.value} onChange={(v) => void saveSettings({ previewFiles: v === "auto" ? "" : v })} options={MODES.map(({ value, label }) => ({ value, label }))} /></Row>
      <Row name="播放诊断" desc={<>播放还卡时打开它，把卡的地方播一遍，再导出发给我们。只记时间和播放器状态，没有文件名、画面和账号</>}>
          {on && <><Button size="sm" onClick={save}>导出记录</Button><Button size="sm" onClick={() => { if (!recorder.size) return toast("还没有记录，先播放一遍卡顿的地方", "info"); void native.copy(recorder.report()); toast("已复制，可以直接粘贴发送", "ok"); }}>复制</Button></>}
          <Switch label="播放诊断" checked={on} onChange={(v) => { recorder.turn(v); setOn(v); }} />
        </Row>
    </>
  );
}
