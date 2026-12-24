import { RotateCcw, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button, IconButton, SearchInput, Select, Seg } from "@hh/ui";
import { KEYS_ANCHOR } from "@/editor/Shortcuts";
import { ask } from "@/fx/confirm";
import { assign, bindings, clash, comboOf, comboText, heldText, isMac, isModifier, keyDef, KEYS, type KeyId, type Overrides, PRESETS, presetOf, refuse, WHEEL, type WheelMod, wheelMod, wheelText } from "@/lib/keys";
import { useCut } from "@/lib/store";

/** 正在改哪一行：held 是已经按住的修饰键，error 是不能用的原因，clash 是和别的操作重复 */
type Rec = { id: KeyId; held?: string; error?: string; clash?: { combo: string; by: KeyId } };
const NONE: Overrides = {};
const ALIAS: Record<string, string> = { Space: "空格", Delete: "del 删除键", Backspace: "退格", Escape: "esc 退出", ArrowLeft: "左", ArrowRight: "右", ArrowUp: "上", ArrowDown: "下" };

export function ShortcutPrefs() {
  const o = useCut((s) => s.settings.shortcuts) || NONE;
  const save = useCut((s) => s.saveShortcuts);
  const [find, setFind] = useState("");
  const [rec, setRec] = useState<Rec | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const map = bindings(o);
  const preset = presetOf(o) || "custom";
  const changed = KEYS.filter((k) => map.get(k.id)!.changed).length + (wheelMod(o) === "Mod" ? 0 : 1);

  /** 有重复就先问，没有就直接改 */
  const put = (id: KeyId, combo: string) => {
    const by = clash(o, id, combo);
    if (by) return setRec({ id, clash: { combo, by } });
    setRec(null);
    if (combo !== map.get(id)!.combo || combo === keyDef(id).key) save(assign(o, id, combo));
  };
  const act = useRef({ put, rec });
  act.current = { put, rec };

  // 录入时键盘全归这里：先于弹窗的 Esc、按钮的空格和回车
  const on = rec?.id;
  useEffect(() => {
    if (!on) return;
    const down = (e: KeyboardEvent) => {
      const { rec: r, put: set } = act.current;
      if (!r) return;
      if (r.clash && e.key !== "Escape") { if (e.repeat) { e.preventDefault(); e.stopImmediatePropagation(); } return; } // 在等「替换 / 取消」
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.repeat) return;
      if (e.key === "Escape" && !(e.ctrlKey || e.altKey || e.shiftKey || e.metaKey)) return setRec(null);
      if (isModifier(e)) return setRec({ id: on, held: heldText(e) });
      const combo = comboOf(e), error = refuse(combo);
      if (error) setRec({ id: on, error });
      else set(on, combo);
    };
    const up = (e: KeyboardEvent) => {
      const r = act.current.rec;
      if (!r || r.clash || r.error) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (!isModifier(e)) return;
      const held = heldText(e);
      setRec(held ? { id: on, held } : { id: on, error: "只按 Ctrl、Alt、Shift 这类键不行，还要再按一个键" });
    };
    const out = (e: PointerEvent) => { if (!(e.target as HTMLElement).closest(`[data-key="${on}"]`)) setRec(null); };
    const blur = () => setRec((r) => (r && !r.clash ? { id: r.id } : r));
    window.addEventListener("keydown", down, true);
    window.addEventListener("keyup", up, true);
    window.addEventListener("pointerdown", out, true);
    window.addEventListener("blur", blur);
    return () => {
      window.removeEventListener("keydown", down, true);
      window.removeEventListener("keyup", up, true);
      window.removeEventListener("pointerdown", out, true);
      window.removeEventListener("blur", blur);
    };
  }, [on]);

  const pickPreset = async (id: string) => {
    const p = PRESETS.find((x) => x.id === id);
    if (!p || id === preset) return;
    const mine = preset === "custom" ? "你自己改过的键会被换掉。" : "";
    if (await ask({ title: `换成「${p.name}」？`, body: `${mine}${isMac ? p.note.replaceAll("Ctrl", "Cmd").replaceAll("Alt", "Option") : p.note}${p.id === "huahua" ? "全部快捷键回到默认。" : "其余保持花花默认。"}`, ok: "换成它" })) save({ ...p.keys });
  };
  const resetAll = async () => {
    if (await ask({ title: "全部恢复默认？", body: `改过的 ${changed} 项都会回到花花默认。`, ok: "恢复默认" })) save({});
  };

  const terms = find.toLowerCase().replace(/\s*\+\s*/g, "+").split(/\s+/).filter(Boolean);
  const match = (...text: string[]) => { const t = text.join(" ").toLowerCase(); return terms.every((x) => t.includes(x)); };
  const rows = KEYS.filter((k) => { const c = map.get(k.id)!.combo; return match(k.name, k.group, c ? comboText(c) : "未设置", ALIAS[c.split("+").at(-1)!] || ""); });
  const wheel = match("缩放时间线 鼠标操作", wheelText(o)), drag = match("框选多个片段 鼠标操作 时间线空白处拖动"), zone = match("选出一段区域 选定区域 鼠标操作 Shift 标尺");

  return (
    <div className="sk" id={KEYS_ANCHOR} ref={box}>
      <h3 className="sgroup">快捷键</h3>
      <div className="sk-bar">
        <SearchInput size="sm" aria-label="搜索快捷键" placeholder={`搜操作或按键，如 分割、${comboText("Mod+b")}`} value={find} onChange={setFind} />
        <Select size="sm" aria-label="快捷键预设" value={preset} onChange={(v) => void pickPreset(v)}
          options={[...PRESETS.map((p) => ({ value: p.id, label: p.name })), ...(preset === "custom" ? [{ value: "custom", label: "自己改的" }] : [])]} />
        <Button disabled={!changed} onClick={() => void resetAll()}>全部恢复默认</Button>
      </div>
      <p className="sk-note">点右边的按键，再按新的组合就改好了，按 Esc 取消。</p>
      {[...new Set(rows.map((k) => k.group))].map((g) => (
        <section key={g} aria-label={g}>
          <h4>{g}</h4>
          {rows.filter((k) => k.group === g).map((k) => {
            const b = map.get(k.id)!, r = rec?.id === k.id ? rec : null, text = b.combo ? comboText(b.combo) : "";
            return (
              <div key={k.id} className={`sk-row${r ? " on" : ""}`} data-key={k.id}>
                <span className="sk-name">{k.name}{b.changed && <i>已改</i>}</span>
                <button type="button" className={`sk-key${text || r ? "" : " none"}`} aria-label={r ? `正在录入 ${k.name}` : `${k.name}，${text || "未设置"}，点开修改`}
                  onClick={() => setRec(r ? null : { id: k.id })}>
                  {r ? (r.clash ? comboText(r.clash.combo) : r.held ? `${r.held}+…` : "请按新的键…") : text || "未设置"}
                </button>
                <IconButton size="sm" className="sk-i" label={`恢复默认 ${k.name}`} icon={<RotateCcw />} disabled={!b.changed} onClick={() => put(k.id, k.key)} />
                <IconButton size="sm" className="sk-i" label={`清除 ${k.name}`} icon={<X />} disabled={!b.combo} onClick={() => { setRec(null); save(assign(o, k.id, "")); }} />
                {r?.error && <p className="sk-msg err" role="alert">{r.error}</p>}
                {r?.clash && (
                  <div className="sk-msg" role="alertdialog" aria-label="快捷键重复">
                    <span><b>{comboText(r.clash.combo)}</b> 已经用于「{keyDef(r.clash.by).name}」。替换后，那个操作就没有快捷键了。</span>
                    <Button size="sm" autoFocus onClick={() => { setRec(null); save(assign(o, k.id, r.clash!.combo)); }}>替换</Button>
                    <Button size="sm" onClick={() => setRec(null)}>取消</Button>
                  </div>
                )}
                {!r && b.takenBy && <p className="sk-msg">默认的 {comboText(k.key)} 已经给了「{keyDef(b.takenBy).name}」</p>}
              </div>
            );
          })}
        </section>
      ))}
      {(wheel || drag || zone) && (
        <section aria-label="鼠标操作">
          <h4>鼠标操作</h4>
          {wheel && (
            <div className="sk-row" data-key={WHEEL}>
              <span className="sk-name">滚轮缩放时间线，按住{wheelMod(o) !== "Mod" && <i>已改</i>}</span>
              <Seg<WheelMod> size="sm" aria-label="滚轮缩放时按住的键" value={wheelMod(o)} options={(["Mod", "Alt", "Shift"] as const).map((v) => ({ value: v, label: comboText(v) }))}
                onChange={(v) => { const next = { ...o }; if (v === "Mod") delete next[WHEEL]; else next[WHEEL] = v; save(next); }} />
            </div>
          )}
          {drag && <div className="sk-row"><span className="sk-name">框选多个片段</span><span className="sk-fixed">时间线空白处拖动</span></div>}
          {zone && <div className="sk-row"><span className="sk-name">选出一段区域</span><span className="sk-fixed">按住 Shift 在标尺上拖动</span></div>}
        </section>
      )}
      {!rows.length && !wheel && !drag && !zone && <p className="sk-none">没有找到「{find}」，换个词试试。</p>}
    </div>
  );
}
