/**
 * 剪辑台的全部快捷键，只有这一份。编辑器、菜单提示、按钮 title、「?」列表和设置页都从这里读。
 *
 * 加一个快捷键：
 *   1. 在 KEYS 里加一行（编号定了就不要改，用户的修改按编号保存）；
 *   2. 在 Editor.tsx 的 run 表里写它做什么（漏写会编译不过）。
 * 只在某个区域里有效的键（例如素材卡上的 Delete）写上 scope，它可以和剪辑台的键相同；
 * 由那个区域自己用 keyAction(e, "区域名") 判断，处理后 stopPropagation，不要写进 run 表。
 *
 * key 写空字符串 = 默认不设，用户可以自己加。
 *
 * 保存格式：只存和默认不同的，{ 编号: 按键 }，空字符串 = 不设快捷键。按键写成 Mod+Alt+Shift+键，Mod 在 Windows 是 Ctrl，在 Mac 是 Cmd。
 */
export interface KeyDef { id: string; name: string; group: string; key: string; /** 按住时连续触发 */ repeat?: boolean; scope?: string }

const PLAY = "播放与定位", STAGE = "画面", TOOL = "时间线工具", EDIT = "剪辑", RANGE = "选定区域", VIEW = "撤销与视图", PANE = "移动版块";
export const KEYS = [
  { id: "play", name: "播放 / 暂停", group: PLAY, key: "Space" },
  { id: "frame.prev", name: "上一帧", group: PLAY, key: "ArrowLeft", repeat: true },
  { id: "frame.next", name: "下一帧", group: PLAY, key: "ArrowRight", repeat: true },
  { id: "second.prev", name: "后退 1 秒", group: PLAY, key: "Shift+ArrowLeft", repeat: true },
  { id: "second.next", name: "前进 1 秒", group: PLAY, key: "Shift+ArrowRight", repeat: true },
  { id: "go.start", name: "跳到开头", group: PLAY, key: "Home" },
  { id: "go.end", name: "跳到结尾", group: PLAY, key: "End" },

  { id: "tool.select", name: "选择工具", group: TOOL, key: "a" },
  { id: "tool.blade", name: "切割工具", group: TOOL, key: "b" },
  { id: "tool.left", name: "向左全选工具", group: TOOL, key: "[" },
  { id: "tool.right", name: "向右全选工具", group: TOOL, key: "]" },
  { id: "select.left", name: "选中播放头左侧全部", group: TOOL, key: "Shift+[" },
  { id: "select.right", name: "选中播放头右侧全部", group: TOOL, key: "Shift+]" },

  { id: "preview.big", name: "放大 / 还原预览", group: STAGE, key: "f" },
  { id: "stage.left", name: "点选画面后，向左移 1 像素", group: STAGE, key: "ArrowLeft", repeat: true, scope: "stage" },
  { id: "stage.right", name: "点选画面后，向右移 1 像素", group: STAGE, key: "ArrowRight", repeat: true, scope: "stage" },
  { id: "stage.up", name: "点选画面后，向上移 1 像素", group: STAGE, key: "ArrowUp", repeat: true, scope: "stage" },
  { id: "stage.down", name: "点选画面后，向下移 1 像素", group: STAGE, key: "ArrowDown", repeat: true, scope: "stage" },
  { id: "stage.left.far", name: "点选画面后，向左移 10 像素", group: STAGE, key: "Shift+ArrowLeft", repeat: true, scope: "stage" },
  { id: "stage.right.far", name: "点选画面后，向右移 10 像素", group: STAGE, key: "Shift+ArrowRight", repeat: true, scope: "stage" },
  { id: "stage.up.far", name: "点选画面后，向上移 10 像素", group: STAGE, key: "Shift+ArrowUp", repeat: true, scope: "stage" },
  { id: "stage.down.far", name: "点选画面后，向下移 10 像素", group: STAGE, key: "Shift+ArrowDown", repeat: true, scope: "stage" },

  { id: "split", name: "在播放头分割", group: EDIT, key: "Mod+b" },
  { id: "trim.left", name: "裁掉播放头左边", group: EDIT, key: "q" },
  { id: "trim.right", name: "裁掉播放头右边", group: EDIT, key: "w" },
  { id: "delete", name: "删除选中片段", group: EDIT, key: "Delete" },
  { id: "delete.alt", name: "删除选中片段（备用键）", group: EDIT, key: "Backspace" },
  { id: "media.delete", name: "移除选中的素材", group: EDIT, key: "Delete", scope: "media" },
  { id: "media.delete.alt", name: "移除选中的素材（备用键）", group: EDIT, key: "Backspace", scope: "media" },
  { id: "media.all", name: "全选当前文件夹（鼠标或焦点在素材栏）", group: EDIT, key: "Mod+a", scope: "media" },
  { id: "ripple", name: "删除并让后面的片段前移", group: EDIT, key: "Shift+Delete" },
  { id: "ripple.alt", name: "删除并让后面的片段前移（备用键）", group: EDIT, key: "Shift+Backspace" },
  { id: "duplicate", name: "复制一份放在后面", group: EDIT, key: "Mod+d" },
  { id: "copy", name: "复制", group: EDIT, key: "Mod+c" },
  { id: "paste", name: "粘贴到播放头", group: EDIT, key: "Mod+v" },
  { id: "compound.new", name: "新建复合片段", group: EDIT, key: "Alt+g" },
  { id: "compound.dissolve", name: "解除复合片段", group: EDIT, key: "Alt+Shift+g" },
  { id: "compound.enter", name: "打开选中的复合片段", group: EDIT, key: "Alt+]" },
  { id: "compound.leave", name: "从复合片段返回上一层", group: EDIT, key: "Alt+[" },
  { id: "select.all", name: "全选所有片段", group: EDIT, key: "Mod+a" },
  { id: "select.none", name: "取消选择", group: EDIT, key: "Escape" },
  { id: "track.up", name: "选中轨道头后上移轨道", group: EDIT, key: "Alt+ArrowUp", repeat: true },
  { id: "track.down", name: "选中轨道头后下移轨道", group: EDIT, key: "Alt+ArrowDown", repeat: true },

  { id: "region.in", name: "播放头处设为入点，再按一次取消", group: RANGE, key: "i" },
  { id: "region.out", name: "播放头处设为出点，再按一次取消", group: RANGE, key: "o" },
  { id: "region.clip", name: "把选中的片段设为区域", group: RANGE, key: "x" },
  { id: "region.clip.alt", name: "把选中的片段设为区域（备用键）", group: RANGE, key: "Shift+x" },
  { id: "region.clear", name: "取消选定区域", group: RANGE, key: "Alt+x" },

  { id: "undo", name: "撤销", group: VIEW, key: "Mod+z", repeat: true },
  { id: "redo", name: "重做", group: VIEW, key: "Mod+Shift+z", repeat: true },
  { id: "redo.alt", name: "重做（备用键）", group: VIEW, key: "Mod+y", repeat: true },
  { id: "zoom.in", name: "放大时间线", group: VIEW, key: "Mod+=", repeat: true },
  { id: "zoom.out", name: "缩小时间线", group: VIEW, key: "Mod+-", repeat: true },
  { id: "export", name: "导出", group: VIEW, key: "Mod+e" },
  { id: "help", name: "打开 / 关闭快捷键列表", group: VIEW, key: "Shift+/" },

  { id: "pane.left", name: "把刚点过的版块向左移", group: PANE, key: "" },
  { id: "pane.right", name: "把刚点过的版块向右移", group: PANE, key: "" },
  { id: "pane.up", name: "把刚点过的版块向上移", group: PANE, key: "" },
  { id: "pane.down", name: "把刚点过的版块向下移", group: PANE, key: "" },
] as const satisfies readonly KeyDef[];

type Def = (typeof KEYS)[number];
export type KeyId = Def["id"];
/** 没有写 scope 的，由 Editor.tsx 处理 */
export type EditorKeyId = Exclude<Def, { scope: string }>["id"];
const DEFS: readonly (KeyDef & { id: KeyId })[] = KEYS;
const BY_ID = new Map(DEFS.map((d) => [d.id as string, d]));
export const keyDef = (id: KeyId) => BY_ID.get(id)!;

/** 用户改过的键，存在剪辑引擎的设置里 */
export type Overrides = Record<string, string>;

/** 滚轮缩放时要按住的键，和快捷键存在一起 */
export const WHEEL = "wheel.zoom";
export type WheelMod = "Mod" | "Alt" | "Shift";
const WHEEL_MODS: WheelMod[] = ["Mod", "Alt", "Shift"];
export const wheelMod = (o?: Overrides): WheelMod => WHEEL_MODS.find((m) => m === o?.[WHEEL]) || "Mod";
export function wheelHeld(e: { ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean }, o?: Overrides) {
  const m = wheelMod(o);
  return m === "Mod" ? e.ctrlKey || e.metaKey : m === "Alt" ? e.altKey : e.shiftKey;
}

export const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || "");

// ---------- 识别按键 ----------
type Press = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">;
const NAMED = new Set(["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End", "PageUp", "PageDown", "Insert", "Delete", "Backspace", "Enter", "Tab", "Escape",
  ...Array.from({ length: 24 }, (_, i) => `F${i + 1}`)]);
const PUNCT = "`-=[]\\;',./*";
/** 按住 Shift 打出来的符号，换回没按 Shift 的那个 */
const UNSHIFT: Record<string, string> = { "~": "`", _: "-", "+": "=", "{": "[", "}": "]", "|": "\\", ":": ";", '"': "'", "<": ",", ">": ".", "?": "/" };
const CODES: Record<string, string> = { Minus: "-", Equal: "=", BracketLeft: "[", BracketRight: "]", Backslash: "\\", Semicolon: ";", Quote: "'", Backquote: "`", Comma: ",", Period: ".", Slash: "/" };
const MODIFIERS = new Set(["Control", "Shift", "Alt", "Meta", "AltGraph", "OS"]);
export const isModifier = (e: { key: string }) => MODIFIERS.has(e.key);

/**
 * 这一下按的是哪个键。字母看打出来的字（Dvorak、AZERTY 按键帽算），大小写锁定不影响；
 * 俄文等没有拉丁字母的布局、Mac 上按着 Option、输入法接管时，看键的位置。小键盘和主键盘算同一个键。
 */
export function keyOf(e: Pick<Press, "key" | "code">): string {
  const { key, code } = e;
  if (key === " " || code === "Space") return "Space";
  if (NAMED.has(key)) return key;
  if (code === "NumpadAdd") return "=";
  if (/^(Digit|Numpad)\d$/.test(code)) return key === "-" ? "-" : code.slice(-1); // 法文键盘的 - 在数字 6 上
  if (/^[a-z]$/i.test(key)) return key.toLowerCase();
  if (key.length === 1 && PUNCT.includes(key)) return key;
  if (UNSHIFT[key]) return UNSHIFT[key];
  return /^Key[A-Z]$/.test(code) ? code[3].toLowerCase() : CODES[code] || "";
}

const ORDER = ["Win", "Mod", "Ctrl", "Alt", "Shift"];
function heldMods(e: Press, mac: boolean) {
  const on: Record<string, boolean> = { Win: !mac && e.metaKey, Mod: mac ? e.metaKey : e.ctrlKey, Ctrl: mac && e.ctrlKey, Alt: e.altKey, Shift: e.shiftKey };
  return ORDER.filter((m) => on[m]);
}
/** 按键组合；认不出的键返回空字符串 */
export function comboOf(e: Press, mac = isMac): string {
  const key = keyOf(e);
  return key && [...heldMods(e, mac), key].join("+");
}
/** 录入时先显示已经按住的键 */
export const heldText = (e: Press, mac = isMac) => heldMods(e, mac).map((m) => modText(m, mac)).join("+");

const KEY_TEXT: Record<string, string> = { ArrowLeft: "←", ArrowRight: "→", ArrowUp: "↑", ArrowDown: "↓", Escape: "Esc", PageUp: "Page Up", PageDown: "Page Down" };
const modText = (m: string, mac: boolean) => (m === "Mod" ? (mac ? "Cmd" : "Ctrl") : m === "Alt" && mac ? "Option" : m);
/** 给人看的写法 */
export function comboText(combo: string, mac = isMac): string {
  if (combo === "Shift+/") return "?";
  return combo.split("+").map((p) => (ORDER.includes(p) ? modText(p, mac) : KEY_TEXT[p] || (p.length === 1 ? p.toUpperCase() : p))).join("+");
}
export const wheelText = (o?: Overrides, mac = isMac) => `${modText(wheelMod(o), mac)}+滚轮`;

// ---------- 不能用的键 ----------
const WINDOW = "用来开关窗口和标签页，改不了";
const RELOAD = "会刷新或切换整个界面";
const BROWSER = "是界面内核自带的功能（查找、打印、调试）";
const RESERVED: Record<string, string> = {
  "Alt+F4": "是关闭窗口", "Alt+Space": "是 Windows 的窗口菜单", "Mod+Alt+Delete": "是 Windows 安全界面", "Shift+F10": "是打开右键菜单", F10: "是窗口菜单",
  "Mod+Space": "会切换中文输入法", "Shift+Space": "会切换输入法的全角半角",
  "Mod+w": WINDOW, "Mod+Shift+w": WINDOW, "Mod+t": WINDOW, "Mod+Shift+t": WINDOW, "Mod+n": WINDOW, "Mod+Shift+n": WINDOW, "Mod+F4": WINDOW,
  "Mod+PageUp": WINDOW, "Mod+PageDown": WINDOW,
  F5: RELOAD, "Mod+F5": RELOAD, "Shift+F5": RELOAD, "Mod+r": RELOAD, "Mod+Shift+r": RELOAD, F11: RELOAD,
  "Mod+f": BROWSER, "Mod+p": BROWSER, F3: BROWSER, "Shift+F3": BROWSER, F7: BROWSER, F12: BROWSER, "Mod+Shift+i": BROWSER, "Mod+Shift+j": BROWSER, "Mod+Shift+c": BROWSER,
};
const RESERVED_MAC: Record<string, string> = { "Mod+q": "是退出程序", "Mod+h": "是隐藏窗口", "Mod+`": "是切换窗口" };

/** 不能设成快捷键的原因；可以用时返回空字符串 */
export function refuse(combo: string, mac = isMac): string {
  const parts = combo.split("+"), key = parts.at(-1)!, mods = parts.slice(0, -1);
  if (!key) return "认不出这个键，换一个试试";
  const say = (why: string) => `${comboText(combo, mac)} ${why}，换一个试试`;
  if (mods.includes("Win")) return "带 Win 键的组合归 Windows 用，换一个试试";
  if (key === "Escape") return say("用来关闭窗口和停止执行");
  if (key === "Tab") return say("用来在按钮和窗口之间切换");
  if (key === "Enter" && mods.every((m) => m === "Shift")) return say("用来按下当前按钮");
  const why = RESERVED[combo] || (mac ? RESERVED_MAC[combo] : "");
  return why ? say(why) : "";
}

const wellFormed = (combo: string) => {
  const parts = combo.split("+"), key = parts.pop()!;
  return parts.every((m, i) => ORDER.indexOf(m) > (i ? ORDER.indexOf(parts[i - 1]) : -1)) &&
    (key === "Space" || NAMED.has(key) || (key.length === 1 && (/[a-z0-9]/.test(key) || PUNCT.includes(key))));
};

// ---------- 用户的修改 ----------
export interface Bound {
  combo: string;
  /** 和花花默认不同 */
  changed: boolean;
  /** 默认键被用户给了别的操作，所以这里空着 */
  takenBy?: KeyId;
}
const scopeOf = (id: KeyId) => keyDef(id).scope || "";

/**
 * 现在每个操作用什么键。认不出的编号、写错的键、保留键一律当没改过。
 * 用户改过的先占位；没改过的用默认键，被占了就空着——升级后新加的快捷键也按这个来，不会抢用户的键。
 */
export function resolve(o?: Overrides, mac = isMac): Map<KeyId, Bound> {
  const out = new Map<KeyId, Bound>(), used = new Map<string, KeyId>();
  const mine = (d: KeyDef) => {
    const v = o && Object.hasOwn(o, d.id) ? o[d.id] : undefined;
    return typeof v === "string" && v !== d.key && (v === "" || (wellFormed(v) && !refuse(v, mac))) ? v : undefined;
  };
  for (const pass of [true, false]) for (const d of DEFS) {
    const v = mine(d);
    if ((v !== undefined) !== pass) continue;
    const combo = v ?? d.key, slot = `${d.scope || ""}|${combo}`, by = combo ? used.get(slot) : undefined;
    if (combo && !by) used.set(slot, d.id);
    out.set(d.id, { combo: by ? "" : combo, changed: pass || !!by, takenBy: by });
  }
  return out;
}

let last: { o?: Overrides; map: Map<KeyId, Bound> } | undefined;
/** resolve 带缓存：设置没变就不重算 */
export function bindings(o?: Overrides) {
  if (!last || last.o !== o) last = { o, map: resolve(o) };
  return last.map;
}

/** 这一下按键对应哪个操作 */
export function actionFor(e: Press, o?: Overrides, scope = "", mac = isMac): KeyId | undefined {
  const map = mac === isMac ? bindings(o) : resolve(o, mac);
  const find = (combo: string) => { if (combo) for (const [id, b] of map) if (b.combo === combo && scopeOf(id) === scope) return id; };
  const combo = comboOf(e, mac);
  // 主键盘上的 + 要按 Shift 才打得出，按 Ctrl 和 + 也算 Ctrl+=
  return find(combo) || (e.key === "+" ? find(combo.replace("Shift+", "")) : undefined);
}

/** 这个组合现在归谁（不算自己） */
export function clash(o: Overrides, id: KeyId, combo: string): KeyId | undefined {
  if (combo) for (const [other, b] of resolve(o)) if (other !== id && b.combo === combo && scopeOf(other) === scopeOf(id)) return other;
}
/** 改一个键；原来用着这个组合的操作变成不设快捷键 */
export function assign(o: Overrides, id: KeyId, combo: string): Overrides {
  const next = { ...o }, loser = clash(o, id, combo);
  if (loser) next[loser] = "";
  if (combo === keyDef(id).key) delete next[id];
  else next[id] = combo;
  return next;
}

// ---------- 预设 ----------
/** 只写查到出处的键（见 docs/agent-edit/reports/AE-12.md、AE-14.md），没写的保持花花默认 */
export const PRESETS: { id: string; name: string; note: string; keys: Overrides }[] = [
  { id: "huahua", name: "花花默认", note: "", keys: {} },
  { id: "jianying", name: "剪映习惯", note: "常用键、工具键和选定区域的键与花花默认相同，删除改用 Backspace 为主。", keys: { delete: "Backspace", "delete.alt": "Delete" } },
  {
    id: "premiere", name: "Premiere 习惯", note: "工具 V / C / A / Shift+A、分割 Ctrl+K、缩放 = 和 -、导出 Ctrl+M、取消选择 Ctrl+Shift+A、复制一份 Ctrl+Shift+/、Alt+滚轮缩放。",
    keys: { "tool.select": "v", "tool.blade": "c", "tool.right": "a", "tool.left": "Shift+a", split: "Mod+k", "zoom.in": "=", "zoom.out": "-", export: "Mod+m", "select.none": "Mod+Shift+a", duplicate: "Mod+Shift+/", [WHEEL]: "Alt" },
  },
];
const print = (o?: Overrides) => [...resolve(o)].map(([id, b]) => `${id}=${b.combo}`).sort().join() + wheelMod(o);
/** 预设后来补的键：以前就选了这个预设、没有这几项的，仍然认得出来 */
const ADDED = ["tool.select", "tool.blade", "tool.right", "tool.left"];
const older = (keys: Overrides) => Object.fromEntries(Object.entries(keys).filter(([k]) => !ADDED.includes(k)));
/** 现在正好是哪个预设；改过就是空 */
export const presetOf = (o?: Overrides) => PRESETS.find((p) => print(p.keys) === print(o) || print(older(p.keys)) === print(o))?.id;

/** 某个操作的按键文字，主键没设时用备用键；都没有就是空字符串 */
export function keyText(o: Overrides | undefined, id: KeyId, mac = isMac): string {
  const map = bindings(o), combo = map.get(id)?.combo || map.get(`${id}.alt` as KeyId)?.combo;
  return combo ? comboText(combo, mac) : "";
}
