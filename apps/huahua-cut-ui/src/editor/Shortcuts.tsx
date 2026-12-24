import { Keyboard } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button, IconButton, Popover } from "@hh/ui";
import { actionFor, bindings, comboText, KEYS, type KeyId, keyText, wheelText } from "@/lib/keys";
import { useCut } from "@/lib/store";

export const SHORTCUTS_EVENT = "cut:shortcuts";
/** 打开设置后滚到快捷键那一段 */
export const KEYS_ANCHOR = "set-keys";

/** 界面上写按键的地方都用它，改键后跟着变。of 只要按键，tip 是「说明  按键」 */
export function useKeys() {
  const o = useCut((s) => s.settings.shortcuts);
  const of = (id: KeyId) => keyText(o, id);
  return { of, tip: (text: string, id: KeyId) => [text, of(id)].filter(Boolean).join("  ") };
}

/** 菜单项右边的按键；没设快捷键时不显示 */
export function Key({ id }: { id: KeyId }) {
  const text = useKeys().of(id);
  return text ? <kbd>{text}</kbd> : null;
}

/** 在打字、输入法正在组字、别处已经处理过：都不算快捷键 */
export function keyAction(e: KeyboardEvent, scope?: string): KeyId | undefined {
  const el = e.target as HTMLElement | null;
  if (e.defaultPrevented || e.isComposing || e.keyCode === 229) return;
  if (el && (/^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName) || el.isContentEditable)) return;
  return actionFor(e, useCut.getState().settings.shortcuts, scope);
}

/** 「?」按钮和快捷键弹层。按快捷键也能打开（Editor 发 SHORTCUTS_EVENT）。 */
export function ShortcutsButton() {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLButtonElement>(null);
  const o = useCut((s) => s.settings.shortcuts);
  const map = bindings(o), help = useKeys().of("help");
  useEffect(() => {
    const toggle = () => setOpen((v) => !v);
    window.addEventListener(SHORTCUTS_EVENT, toggle);
    return () => window.removeEventListener(SHORTCUTS_EVENT, toggle);
  }, []);
  const edit = () => {
    setOpen(false);
    useCut.getState().openSettings("edit");
    requestAnimationFrame(() => requestAnimationFrame(() => document.getElementById(KEYS_ANCHOR)?.scrollIntoView({ block: "start" })));
  };
  const bound = KEYS.filter((k) => map.get(k.id)?.combo);
  return (
    <>
      <IconButton ref={anchor} size="sm" label={help ? `快捷键（${help}）` : "快捷键"} icon={<span className="kbd-q">?</span>} active={open} onClick={() => setOpen(!open)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" className="cut-keys" role="dialog">
        <div className="cut-keys__head"><Keyboard size={15} /> 快捷键 <Button size="sm" onClick={edit}>修改</Button></div>
        <small className="cut-keys__note">在输入框里打字时不生效</small>
        {[...new Set(bound.map((k) => k.group))].map((g) => (
          <div key={g} className="cut-keys__group">
            <div className="cut-keys__title">{g}</div>
            {bound.filter((k) => k.group === g).map((k) => (
              <div key={k.id} className="cut-keys__row"><span>{k.name}</span><kbd>{comboText(map.get(k.id)!.combo)}</kbd></div>
            ))}
          </div>
        ))}
        <div className="cut-keys__group">
          <div className="cut-keys__title">鼠标操作</div>
          <div className="cut-keys__row"><span>选中画面、文字，再点换下一层</span><kbd>单击画面</kbd></div>
          <div className="cut-keys__row"><span>直接改字</span><kbd>双击文字</kbd></div>
          <div className="cut-keys__row"><span>拖动时不吸附</span><kbd>按住 Ctrl</kbd></div>
          <div className="cut-keys__row"><span>缩放时间线</span><kbd>{wheelText(o)}</kbd></div>
          <div className="cut-keys__row"><span>框选多个片段</span><kbd>空白处拖动</kbd></div>
          <div className="cut-keys__row"><span>选出一段区域</span><kbd>Shift+拖标尺</kbd></div>
          <div className="cut-keys__row"><span>多选素材</span><kbd>Ctrl / Shift+点击</kbd></div>
        </div>
      </Popover>
    </>
  );
}
