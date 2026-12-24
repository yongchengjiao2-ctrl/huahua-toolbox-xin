import assert from "node:assert/strict";
import { actionFor, assign, clash, comboOf, comboText, KEYS, keyText, PRESETS, presetOf, refuse, resolve, WHEEL, wheelHeld, wheelMod, wheelText } from "../src/lib/keys.ts";
const ev = (key, code, mods = "") => ({ key, code, ctrlKey: mods.includes("c"), metaKey: mods.includes("m"), altKey: mods.includes("a"), shiftKey: mods.includes("s") });
const win = (...a) => comboOf(ev(...a), false), mac = (...a) => comboOf(ev(...a), true);

// 注册表：编号不重复、默认键不打架
assert.equal(new Set(KEYS.map((k) => k.id)).size, KEYS.length);
const bare = (id) => id.startsWith("pane."); // 默认不设，由用户自己加
const keyed = KEYS.filter((k) => !bare(k.id));
assert.equal(new Set(keyed.map((k) => `${k.scope || ""}|${k.key}`)).size, keyed.length);
for (const [id, b] of resolve()) assert.ok(!!b.combo !== bare(id) && !b.changed, id);
assert.deepEqual(assign({ "pane.up": "Mod+ArrowUp" }, "pane.up", ""), {}); assert.equal(resolve({ "pane.up": "Mod+ArrowUp" }).get("pane.up").combo, "Mod+ArrowUp");

// 认键：大小写锁定、小键盘、键盘布局、输入法、Mac
assert.equal(win("B", "KeyB", "c"), "Mod+b"); // 大小写锁定
assert.equal(win("z", "KeyZ", "cs"), "Mod+Shift+z"); // 锁定时按 Shift 出小写
assert.equal(win("4", "Numpad4"), "4"); assert.equal(win("Home", "Numpad7"), "Home");
assert.equal(win("+", "NumpadAdd", "c"), "Mod+="); assert.equal(win("-", "NumpadSubtract", "c"), "Mod+-");
assert.equal(win("a", "KeyQ"), "a"); // AZERTY 按键帽
assert.equal(win("и", "KeyB", "c"), "Mod+b"); // 俄文看位置
assert.equal(win("Process", "KeyQ"), "q"); assert.equal(win("？", "Slash", "s"), "Shift+/");
assert.equal(win("?", "Minus", "s"), "Shift+/"); // 德文的问号
assert.equal(win("-", "Digit6", "c"), "Mod+-"); assert.equal(win("!", "Digit1", "s"), "Shift+1");
assert.equal(mac("∫", "KeyB", "a"), "Alt+b"); assert.equal(mac("b", "KeyB", "m"), "Mod+b"); assert.equal(mac("b", "KeyB", "c"), "Ctrl+b");
assert.equal(win("AudioVolumeUp", "AudioVolumeUp"), "");
assert.equal(comboText("Mod+Shift+z", false), "Ctrl+Shift+Z"); assert.equal(comboText("Mod+Shift+z", true), "Cmd+Shift+Z"); assert.equal(comboText("Alt+ArrowUp", true), "Option+↑"); assert.equal(comboText("Shift+/", false), "?");
assert.equal(actionFor(ev("+", "Equal", "cs"), undefined, "", false), "zoom.in"); assert.equal(actionFor(ev("b", "KeyB", "cs"), undefined, "", false), undefined);

// 保留键
for (const c of ["Alt+F4", "Mod+w", "F5", "Win+d", "Mod+Tab", "Enter", "Escape", "Mod+Space", "F12", ""]) assert.ok(refuse(c, false), c);
for (const c of ["Mod+k", "=", "F2", "Mod+Shift+a", "Alt+ArrowUp", "Mod+Enter", "i"]) assert.equal(refuse(c, false), "", c);
assert.ok(refuse("Mod+q", true)); assert.equal(refuse("Mod+q", false), "");

// 冲突、替换、恢复默认
let o = {};
assert.equal(clash(o, "split", "q"), "trim.left");
o = assign(o, "split", "q");
assert.deepEqual(o, { split: "q", "trim.left": "" });
assert.equal(resolve(o).get("trim.left").combo, "");
assert.equal(clash(o, "trim.left", "q"), "split"); // 恢复默认也要先问
o = assign(o, "trim.left", "q");
assert.deepEqual(o, { split: "" });
assert.deepEqual(assign(o, "split", "Mod+b"), {});

// 坏数据：不认识的编号、写错的键、保留键、重复
for (const bad of ["hello", "Shift+Mod+k", "Mod+Mod+k", "Mod+", "+", "F5", "Escape", "Mod+w", "K"]) assert.equal(resolve({ split: bad }).get("split").combo, "Mod+b", bad);
assert.equal(resolve({ 没有这个: "q", toString: "q" }).get("trim.left").combo, "q");
const twice = resolve({ split: "k", play: "k" }); assert.deepEqual([twice.get("play").combo, twice.get("split").combo], ["k", ""]);
// 升级后新加的默认键和用户的键相同：以用户的为准
const taken = resolve({ play: "Mod+e" }); assert.equal(taken.get("export").combo, ""); assert.equal(taken.get("export").takenBy, "play");

// 预设
assert.equal(presetOf(undefined), "huahua"); assert.equal(presetOf({ split: "k" }), undefined);
for (const p of PRESETS) {
  assert.equal(presetOf(p.keys), p.id);
  for (const [id, v] of Object.entries(p.keys)) if (id !== WHEEL) assert.equal(resolve(p.keys).get(id).combo, v, `${p.name} ${id}`);
  for (const [id, b] of resolve(p.keys)) assert.ok(b.combo || bare(id), `${p.name} 少了 ${id}`);
}
assert.equal(keyText({ redo: "" }, "redo", false), "Ctrl+Y"); assert.equal(keyText({ redo: "", "redo.alt": "" }, "redo", false), "");
assert.equal(wheelMod({ [WHEEL]: "x" }), "Mod"); assert.equal(wheelText({ [WHEEL]: "Alt" }, false), "Alt+滚轮");
assert.ok(wheelHeld(ev("", "", "a"), { [WHEEL]: "Alt" }) && !wheelHeld(ev("", "", "c"), { [WHEEL]: "Alt" }));
console.log("快捷键注册表通过");
