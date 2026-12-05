/**
 * 账户相关全局对话框与复用组件 —— 由账户模块负责人实现。
 * 外壳依赖接口（不可改名）：AccountDialogs —— 根据 useUi() 中 login / license / payOrder 状态渲染对应对话框。
 */
export { AccountDialogs } from "./AccountDialogs";
export { LicenseCard, type LicenseCardProps } from "./LicenseCard";
