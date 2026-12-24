import { Keyboard } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { IconButton, Popover } from "@hh/ui";

/** 剪辑台的全部快捷键（与 Editor.tsx 的 keydown 处理一一对应，改那边时同步改这里） */
export const SHORTCUTS: { group: string; keys: [string, string][] }[] = [
  {
    group: "播放与定位",
    keys: [
      ["Space", "播放 / 暂停"],
      ["← →", "逐帧移动"],
      ["Shift + ← →", "前后移动 1 秒"],
      ["Home / End", "跳到开头 / 结尾"],
    ],
  },
  {
    group: "选定区域",
    keys: [
      ["I / O", "把播放头处设为入点 / 出点"],
      ["Shift + 拖标尺", "直接拖出一段区域"],
      ["Alt + X", "清除选定区域"],
    ],
  },
  {
    group: "剪辑",
    keys: [
      ["Ctrl + B", "在播放头分割"],
      ["Q / W", "向左 / 向右裁到播放头"],
      ["Delete", "删除选中片段"],
      ["Shift + Delete", "删除并让后面的片段前移"],
      ["Ctrl + D", "复制一份放在后面"],
      ["Ctrl + C / V", "复制 / 粘贴到播放头"],
      ["Ctrl + A", "全选所有片段"],
      ["Alt + ↑ ↓", "选中轨道头后上移 / 下移轨道"],
      ["Esc", "取消选择"],
    ],
  },
  {
    group: "撤销与视图",
    keys: [
      ["Ctrl + Z", "撤销"],
      ["Ctrl + Shift + Z / Ctrl + Y", "重做"],
      ["Ctrl + = / −", "以播放头为中心放大 / 缩小时间线"],
      ["Ctrl + 滚轮", "缩放时间线"],
      ["Ctrl + E", "导出"],
      ["?", "打开 / 关闭本列表"],
    ],
  },
];

export const SHORTCUTS_EVENT = "cut:shortcuts";

/** 「?」按钮和快捷键弹层。按 ? 键也能打开（Editor 发 SHORTCUTS_EVENT）。 */
export function ShortcutsButton() {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const toggle = () => setOpen((v) => !v);
    window.addEventListener(SHORTCUTS_EVENT, toggle);
    return () => window.removeEventListener(SHORTCUTS_EVENT, toggle);
  }, []);
  return (
    <>
      <IconButton ref={anchor} size="sm" label="快捷键（?）" icon={<span className="kbd-q">?</span>} active={open} onClick={() => setOpen(!open)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" className="cut-keys" role="dialog">
        <div className="cut-keys__head"><Keyboard size={15} /> 快捷键 <small>在输入框里打字时不生效</small></div>
        {SHORTCUTS.map((g) => (
          <div key={g.group} className="cut-keys__group">
            <div className="cut-keys__title">{g.group}</div>
            {g.keys.map(([k, n]) => (
              <div key={k} className="cut-keys__row"><span>{n}</span><kbd>{k}</kbd></div>
            ))}
          </div>
        ))}
      </Popover>
    </>
  );
}
