import { create } from "zustand";
import { api } from "./api";
import { effectiveUserId } from "./conn";

export type Appearance = "light" | "dark" | "system";
export type Accent = "warm" | "green" | "slate" | "purple";
export type StageSize = "medium" | "full";

export const DEFAULT_PINNED_TOOLS: string[] = [
  "tiktok-drama-downloader",
  "cover-generator",
  "drama-roughcut",
  "series-workflow",
  "831-episode-download",
  "tts-studio",
];

export const ACCENTS: { id: Accent; name: string; swatch: string }[] = [
  { id: "warm", name: "花花金（默认）", swatch: "#FA9A1F" },
  { id: "green", name: "薄荷绿", swatch: "#2AD092" },
  { id: "slate", name: "雾蓝", swatch: "#8FB0E0" },
  { id: "purple", name: "藤紫", swatch: "#A48BFF" },
];

interface PrefsState {
  appearance: Appearance;
  accent: Accent;
  compactSidebar: boolean;
  stageSize: StageSize;
  offWorkReminderEnabled: boolean;
  pinned: string[];
  pinnedTouched: boolean;
  recent: string[];
  collapsedSpaces: string[];
  lastReadAnnouncementVersion: number;
}

interface PrefsStore extends PrefsState {
  resolvedAppearance: "light" | "dark";
  setAppearance: (a: Appearance) => void;
  setAccent: (a: Accent) => void;
  setCompactSidebar: (v: boolean) => void;
  setStageSize: (size: StageSize) => void;
  toggleStageSize: () => void;
  setOffWorkReminder: (v: boolean) => void;
  togglePinned: (toolId: string) => void;
  resetDefaultPinned: () => void;
  pushRecent: (toolId: string) => void;
  toggleSpaceCollapsed: (spaceId: string) => void;
  loadRemote: () => Promise<void>;
  /** 旧版五主题 ID（供桌面壳 Toast 配色使用） */
  legacyThemeId: () => string;
}

const DEFAULTS: PrefsState = {
  appearance: "light",
  accent: "warm",
  compactSidebar: false,
  stageSize: "full",
  offWorkReminderEnabled: true,
  pinned: [...DEFAULT_PINNED_TOOLS],
  pinnedTouched: false,
  recent: [],
  collapsedSpaces: [],
  lastReadAnnouncementVersion: 0,
};

function notifyStageResize() {
  if (typeof window === "undefined") return;
  window.requestAnimationFrame(() => {
    window.dispatchEvent(new Event("resize"));
    window.requestAnimationFrame(() => {
      window.dispatchEvent(new Event("resize"));
    });
  });
}

function storageKey() {
  return `huahua_v7_prefs_${effectiveUserId()}`;
}

function normalizePrefs(raw: Partial<PrefsState> | null | undefined): PrefsState {
  const merged: PrefsState = { ...DEFAULTS, ...(raw || {}) };
  merged.stageSize = raw?.stageSize === "medium" ? "medium" : "full";
  const rawPinned = Array.isArray(raw?.pinned) ? raw!.pinned.filter((x) => typeof x === "string" && x && x !== "home") : null;
  const touched = Boolean(raw?.pinnedTouched);
  if (rawPinned === null) {
    merged.pinned = [...DEFAULT_PINNED_TOOLS];
    merged.pinnedTouched = false;
  } else if (rawPinned.length === 0 && !touched) {
    merged.pinned = [...DEFAULT_PINNED_TOOLS];
    merged.pinnedTouched = false;
  } else {
    merged.pinned = Array.from(new Set(rawPinned));
    merged.pinnedTouched = touched || rawPinned.length > 0;
  }
  merged.recent = Array.isArray(raw?.recent) ? raw!.recent.filter((x) => typeof x === "string" && x && x !== "home") : [];
  merged.collapsedSpaces = Array.isArray(raw?.collapsedSpaces) ? raw!.collapsedSpaces : [];
  return merged;
}

function loadLocal(): PrefsState {
  try {
    const raw = localStorage.getItem(storageKey());
    if (raw) return normalizePrefs(JSON.parse(raw));
    // 迁移旧版主题
    const legacy = localStorage.getItem(`huahua_v6_theme_${effectiveUserId()}`);
    if (legacy) return normalizePrefs(fromLegacyTheme(legacy));
  } catch {
    /* ignore */
  }
  return normalizePrefs(null);
}

function fromLegacyTheme(id: string): Partial<PrefsState> {
  // v7 默认深色外观；旧版主题只迁移强调色
  if (id === "dark") return { appearance: "dark" };
  if (id === "green" || id === "slate" || id === "purple" || id === "warm") return { accent: id };
  return {};
}

const mql = typeof window !== "undefined" && window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;

function resolve(a: Appearance): "light" | "dark" {
  if (a === "system") return mql && mql.matches ? "dark" : "light";
  return a;
}

function applyToDom(s: { resolvedAppearance: "light" | "dark"; accent: Accent }) {
  const el = document.documentElement;
  el.setAttribute("data-appearance", s.resolvedAppearance);
  el.setAttribute("data-accent", s.accent);
  // 旧版兼容属性：少量遗留样式仍以 data-theme 判断深色
  el.setAttribute("data-theme", s.resolvedAppearance === "dark" ? "dark" : s.accent);
}

function saveRemote(patch: Record<string, any>) {
  api("/api/v1/studio/user-preferences", {
    method: "POST",
    skipAuthPrompt: true,
    skipLicensePrompt: true,
    body: patch,
  }).catch(() => undefined);
}

export const usePrefs = create<PrefsStore>((set, get) => {
  const initial = loadLocal();
  const persist = () => {
    const s = get();
    const out: PrefsState = {
      appearance: s.appearance,
      accent: s.accent,
      compactSidebar: s.compactSidebar,
      stageSize: s.stageSize,
      offWorkReminderEnabled: s.offWorkReminderEnabled,
      pinned: s.pinned,
      pinnedTouched: s.pinnedTouched,
      recent: s.recent,
      collapsedSpaces: s.collapsedSpaces,
      lastReadAnnouncementVersion: s.lastReadAnnouncementVersion,
    };
    try {
      localStorage.setItem(storageKey(), JSON.stringify(out));
    } catch {
      /* ignore */
    }
  };
  const remoteTheme = () => {
    const s = get();
    return s.resolvedAppearance === "dark" ? "dark" : s.accent;
  };

  return {
    ...initial,
    resolvedAppearance: resolve(initial.appearance),

    setAppearance: (a) => {
      set({ appearance: a, resolvedAppearance: resolve(a) });
      applyToDom(get());
      persist();
      saveRemote({ theme: remoteTheme() });
    },
    setAccent: (a) => {
      set({ accent: a });
      applyToDom(get());
      persist();
      saveRemote({ theme: remoteTheme() });
    },
    setCompactSidebar: (v) => {
      set({ compactSidebar: v });
      persist();
      saveRemote({ compactSidebar: v });
      notifyStageResize();
    },
    setStageSize: (size) => {
      const next: StageSize = size === "full" ? "full" : "medium";
      if (get().stageSize === next) return;
      set({ stageSize: next });
      persist();
      notifyStageResize();
    },
    toggleStageSize: () => {
      const next: StageSize = get().stageSize === "full" ? "medium" : "full";
      set({ stageSize: next });
      persist();
      notifyStageResize();
    },
    setOffWorkReminder: (v) => {
      set({ offWorkReminderEnabled: v });
      persist();
      saveRemote({ offWorkReminderEnabled: v });
    },
    togglePinned: (id) => {
      if (!id || id === "home") return;
      const cur = get().pinned;
      set({
        pinned: cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id],
        pinnedTouched: true,
      });
      persist();
    },
    resetDefaultPinned: () => {
      set({
        pinned: [...DEFAULT_PINNED_TOOLS],
        pinnedTouched: true,
      });
      persist();
    },
    pushRecent: (id) => {
      if (!id || id === "home") return;
      const cur = get().recent.filter((x) => x !== id);
      set({ recent: [id, ...cur].slice(0, 12) });
      persist();
    },
    toggleSpaceCollapsed: (sid) => {
      const cur = get().collapsedSpaces;
      set({ collapsedSpaces: cur.includes(sid) ? cur.filter((x) => x !== sid) : [...cur, sid] });
      persist();
    },
    loadRemote: async () => {
      // 账号切换后重新读取本机偏好
      const local = loadLocal();
      set({ ...local, resolvedAppearance: resolve(local.appearance) });
      applyToDom(get());
      try {
        const res = await api("/api/v1/studio/user-preferences", { skipAuthPrompt: true, skipLicensePrompt: true });
        const p = res && res.preferences;
        if (!p) return;
        const patch: Partial<PrefsState> = {
          compactSidebar: Boolean(p.compactSidebar),
          offWorkReminderEnabled: p.offWorkReminderEnabled !== false,
          lastReadAnnouncementVersion: Number(p.lastReadAnnouncementVersion || 0),
        };
        const hasLocal = (() => {
          try {
            return Boolean(localStorage.getItem(storageKey()));
          } catch {
            return false;
          }
        })();
        // 本机无 v7 偏好时，以云端旧版主题初始化
        if (!hasLocal && p.themeId) Object.assign(patch, fromLegacyTheme(p.themeId));
        const next = { ...get(), ...patch } as PrefsStore;
        set({ ...patch, resolvedAppearance: resolve(next.appearance) });
        applyToDom(get());
        persist();
      } catch {
        /* ignore */
      }
    },
    legacyThemeId: () => remoteTheme(),
  };
});

// 首屏立即应用主题，避免闪烁
applyToDom(usePrefs.getState());
if (mql) {
  mql.addEventListener("change", () => {
    const s = usePrefs.getState();
    if (s.appearance !== "system") return;
    usePrefs.setState({ resolvedAppearance: resolve("system") });
    applyToDom(usePrefs.getState());
  });
}
