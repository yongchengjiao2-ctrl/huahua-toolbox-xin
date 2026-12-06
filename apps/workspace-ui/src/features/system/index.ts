/**
 * 系统级功能（公告、Bug 回执提醒、检查更新、洛雪音乐快捷面板、下班提醒）—— 由系统模块负责人实现。
 *
 * 外壳依赖接口（不可改名）：
 *   - SystemDialogs   根据 useUi().sheet.key 渲染：
 *                       "announcement" 系统公告 / "check-update" 版本与更新 / "lx-music" 洛雪音乐 / "film" 花花影视快捷入口
 *   - useNotices()    通知中心数据 { items: NoticeItem[], unreadCount, markAllRead() }
 *   - 导入本模块时通过 onWorkspaceReady() 注册公告/回执轮询
 */
export { SystemDialogs } from "./SystemDialogs";
export { useNotices, type NoticeItem } from "./notices";
export { useUpdaterStore, type UpdateStatus, type LatestReleaseInfo, type UpdaterConfig } from "./updaterStore";
import "./bootstrap";
