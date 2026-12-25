/* 迁入引擎的宿主：在 React 里放好旧版编辑器需要的 DOM（同样的 id），并把新版的接口客户端、岗位交给它。
 * 编辑器的读取、校验、绑定、保存、发布逻辑都在 feature-editor.js / pricing.js 里，逐字未改，所以请求体与旧版一致。 */
import { useEffect, useRef } from "react";
import { request } from "@/api/client";
import { CutLockBanner } from "@/components/CutLock";
import "./engine-base.css";
import "./feature-editor.css";
import "./ai-preferences.css";
import "./skill-data.js";
import "./pricing.js";
import "./feature-editor.js";
import "./ai-preferences.js";

/* 引擎通过 window 暴露的函数（与旧版相同） */
type EngineApi = (path: string, opts?: { method?: string; json?: unknown; body?: BodyInit; headers?: Record<string, string> }) => Promise<any>; // eslint-disable-line @typescript-eslint/no-explicit-any
declare global {
  interface Window {
    hhProbed: (data: { items?: unknown[]; probes?: Record<string, unknown> } | undefined) => unknown[];
    hhModelChoices: (feature: string, channels: unknown[] | undefined, services: unknown[]) => ModelChoice[];
    createFeatureEditor: (deps: Record<string, unknown>) => (item: FeatureItem) => void;
    featurePricing: (box: HTMLElement, item: { appId: string; featureId: string }, api: EngineApi, esc: (v: unknown) => string) => Promise<void>;
    cutSkillText?: Record<string, string>;
    hhAI?: { api: EngineApi; esc: (v: unknown) => string; state: EngineState };
    hhRuntimeUsers?: (api: EngineApi, q: string) => Promise<unknown[]>;
  }
}
export interface ModelChoice {
  id: string;
  model: string;
  voice?: string;
  source: string;
  reason?: string;
  catalog?: boolean;
  channelId?: string;
  binding?: { routeId?: string } | null;
}
export interface FeatureEntry {
  entryId: string;
  area: string;
  label: string;
  source: string;
}
export interface FeatureItem {
  appId: string;
  featureId: string;
  name: string;
  category: string;
  capability?: string;
  mode?: string;
  billing?: string;
  sort: number;
  revision: number;
  hidden: boolean;
  entries: FeatureEntry[];
  /** AE-02：不能发布的原因（封面、人声分离）；空表示可以发布 */
  publishIssue?: string;
}
export interface EngineState {
  readonly token: string;
  readonly role: string;
  allowed: string[];
  tab: string;
}

/** 与旧版 app.js 的 esc 相同 */
export const esc = (val: unknown) =>
  String(val == null ? "" : val)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");

/** 旧版 api(path, opts)：同样的鉴权头、X-Admin-Reason、错误带 status。新版 request 的参数与之相同 */
export const engineApi: EngineApi = (path, opts = {}) => request(path, opts);

/** 只读时仍可使用的控件：关闭、重新读取、切换要看的方案或标签、按账号试算（只算价，不保存） */
const READ_CONTROLS = "#featureClose,#featureReload,#featureJump,#closeCanvasPrice,[data-plan-picker],[data-plan-picker] select,.r17-order,[data-skill],#quoteForm *,[data-el=back],[data-el=feature],[data-el=skill],[data-tab]";

/** 云端锁定时把迁入引擎里的改动类控件禁用。引擎随时会重画或重新启用控件，所以持续看着；服务端另行拒绝所有写入 */
export function keepReadOnly(root: HTMLElement, reason: string) {
  const apply = () => {
    for (const el of root.querySelectorAll<HTMLButtonElement>("button,input,select,textarea")) {
      if (el.disabled || el.matches(READ_CONTROLS)) continue;
      el.disabled = true;
      el.title = reason;
    }
  };
  apply();
  const watch = new MutationObserver(apply);
  watch.observe(root, { subtree: true, childList: true, attributes: true, attributeFilter: ["disabled"] });
  return () => watch.disconnect();
}

/** 旧版 duties：岗位能打开的旧版 tab（编辑器用来判断「发布中心」「跳到应用页」等） */
const DUTY_TABS: Record<string, string[]> = {
  support: ["support", "users", "bugs", "contact"],
  finance: ["plans", "users", "features", "cutBilling", "businessReport"],
  content: ["announcements", "media", "contact"],
  release: ["website", "applications", "configRelease"],
  ai: ["features", "cutProgress"],
};
const ALL_TABS = ["overview", "users", "plans", "entitlements", "support", "bugs", "contact", "announcements", "features", "businessReport", "cutBilling", "cutProgress", "applications", "configRelease", "website", "media", "payments", "login"];
export function engineState(role: string, tab: string, token: () => string): EngineState {
  return {
    get token() {
      return token();
    },
    get role() {
      return role;
    },
    allowed: role === "super" ? ALL_TABS : [...(DUTY_TABS[role] || []), "overview"],
    tab,
  };
}

/** 功能编辑器与画布试算弹窗的 DOM：id、类名与旧版 index.html 相同 */
export function EditorDialogs() {
  return (
    <>
      <dialog className="admin-drawer eng" id="featureDialog" aria-labelledby="featureTitle">
        <div className="modal-card">
          <div className="modal-head">
            <h3 id="featureTitle"></h3>
            <button type="button" className="icon-btn" id="featureClose" aria-label="关闭功能编辑器">
              ✕
            </button>
          </div>
          <div id="featureTabs" className="modal-head"></div>
          <div className="modal-body">
            <CutLockBanner />
            <p className="muted" id="featureIdentity"></p>
            <div id="featureBasic">
              <label className="field">
                功能名称
                <input className="input" id="draftName" maxLength={80} required />
              </label>
              <label className="field">
                显示顺序（数值越小越靠前）
                <input className="input" type="number" min={0} max={999999} step={1} id="draftSort" required />
              </label>
              <label>
                <input type="checkbox" id="draftHidden" /> 停用此功能
              </label>
              <p className="muted">保存草稿后，发布才生效。</p>
            </div>
            <div id="featureDetail"></div>
            <button type="button" className="btn btn-ghost btn-sm" id="featureJump"></button>
          </div>
          <div className="modal-foot">
            <span className="muted" role="status" id="featureMessage"></span>
            <button type="button" className="btn btn-ghost btn-sm" id="featureReload">
              重新读取
            </button>
            <button type="button" className="btn btn-primary btn-sm" id="featureSave">
              保存草稿
            </button>
          </div>
        </div>
      </dialog>
      <dialog className="admin-drawer eng" id="canvasPriceDialog" aria-labelledby="canvasPriceTitle">
        <div className="modal-card">
          <div className="modal-head">
            <h3 id="canvasPriceTitle"></h3>
            <button type="button" className="icon-btn" id="closeCanvasPrice" aria-label="关闭画布试算">
              ✕
            </button>
          </div>
          <div id="canvasPricing" className="modal-body"></div>
        </div>
      </dialog>
    </>
  );
}

/** 只创建一次编辑器（旧版也是页面载入时创建一次） */
export function useFeatureEditor(deps: { state: EngineState; lock?: string; saved: (items: FeatureItem[]) => void; jump: (tab: string, id: string) => void; onClose: () => void }) {
  const editor = useRef<((item: FeatureItem) => void) | null>(null);
  const latest = useRef(deps);
  latest.current = deps;
  useEffect(() => {
    const dialog = document.getElementById("featureDialog") as HTMLDialogElement | null;
    if (!dialog) return;
    editor.current = window.createFeatureEditor({
      api: engineApi,
      esc,
      state: deps.state,
      saved: (items: FeatureItem[]) => latest.current.saved(items),
      jump: (tab: string, id: string) => latest.current.jump(tab, id),
      switchTab: (tab: string) => latest.current.jump(tab, ""),
      openModelConnections: () => undefined,
    });
    const onClose = () => latest.current.onClose();
    dialog.addEventListener("close", onClose);
    const unlock = deps.lock ? keepReadOnly(dialog, deps.lock) : undefined;
    return () => {
      unlock?.();
      dialog.removeEventListener("close", onClose);
      if (dialog.open) dialog.close();
      editor.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  /** 旧版 editFeature(id, detail)：把带入的模型 / Skill 写到 dialog.dataset，再打开 */
  return (item: FeatureItem, detail: { routeId?: string; channelId?: string; modelId?: string; skillId?: string } = {}) => {
    const dialog = document.getElementById("featureDialog") as HTMLDialogElement | null;
    if (!dialog || !editor.current) return;
    dialog.dataset.routeId = detail.routeId || "";
    dialog.dataset.channelId = detail.channelId || "";
    dialog.dataset.modelId = detail.modelId || "";
    dialog.dataset.skillId = detail.skillId || "";
    editor.current(item);
  };
}
