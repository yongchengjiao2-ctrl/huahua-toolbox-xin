/**
 * 聊天核心（m8 chunk）—— 由聊天模块负责人实现。
 *
 * 外壳依赖的公共接口（不可改名）：
 *   - ChatDrawer          全局右侧聊天抽屉（读取 useUi().chatDrawerOpen）
 *   - StandaloneChatApp   独立聊天窗口（/?standaloneChat=1&channelId=...）
 *   - useChatUnread()     { unread, hasMention } 供侧栏 / Header 徽标
 *   - 导入本模块时通过 onWorkspaceReady() 注册实时连接启动
 */
export { ChatDrawer } from "./ChatDrawer";
export { StandaloneChatApp } from "./StandaloneChatApp";
export { useChatUnread } from "./store";
import "./bootstrap";
