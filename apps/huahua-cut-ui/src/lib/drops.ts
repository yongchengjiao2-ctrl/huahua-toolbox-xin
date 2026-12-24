import { mediaDir } from "./mediaDir";
import { queueImport } from "./imports";
import { useCut } from "./store";

/** 从系统拖进来的文件和文件夹统一从这里进：剪辑台任何分页、首页、新建向导、还没启动完，都不会丢 */

let ready = false;
const waiting: string[][] = [];

export function filesReady() {
  ready = true;
  for (const paths of waiting.splice(0)) receiveFiles(paths);
}

export function receiveFiles(paths: string[]) {
  const st = useCut.getState();
  if (!paths.length) return st.toast("没有读到文件位置。请点「导入」选择文件或文件夹", "err");
  if (!ready) {
    waiting.push(paths);
    return st.toast("正在启动，打开后接着导入", "info");
  }
  if (st.wizard) { // 新建向导开着，文件归向导
    window.dispatchEvent(new CustomEvent("cut-files", { detail: paths }));
    return;
  }
  if (st.view === "editor" && st.project) {
    const folder = st.leftTab === "media" ? mediaDir.current : "";
    st.setLeftTab("media");
    void st.importPaths(paths, folder);
    return;
  }
  sessionStorage.setItem("cut-wizard-paths", JSON.stringify(paths));
  sessionStorage.setItem("cut-wizard-step", "1"); // 直接到素材那一步，看得见拖进来的东西
  st.setWizard("create");
}

export interface TimelineDrop { projectId: string; trackId?: string; at: number; paths: string[] }

/** 拖到时间线上的：时间线接手；读文件时已经切到别的草稿，就只导进原来那个草稿的素材栏 */
export function receiveTimeline(d: TimelineDrop) {
  if (!d.paths.length) return receiveFiles([]);
  const ev = new CustomEvent("cut-timeline-files", { cancelable: true, detail: d });
  if (window.dispatchEvent(ev)) void queueImport({ projectId: d.projectId, paths: d.paths });
}
