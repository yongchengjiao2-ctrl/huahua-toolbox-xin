import { LicenseDialog } from "./LicenseCard";
import { LoginDialog } from "./LoginDialog";
import { PayDialog } from "./PayDialog";

export { LicenseCard, LicenseDialog, type LicenseCardProps } from "./LicenseCard";
export { LoginDialog } from "./LoginDialog";
export { PayDialog } from "./PayDialog";

/**
 * 账户全局对话框宿主：根据 useUi() 中的 login / license / payOrder 渲染三个全局弹窗。
 * - LoginDialog：本机/云端模式切换 + 账号密码登录注册 + 微信扫码轮询 + 短信验证码登录 + 网页门户入口
 * - LicenseDialog：一机一码硬件机器码、每机免费额度进度与激活绑定
 * - PayDialog：订单收银台二维码、跳转链接、3 秒轮询自动入账与沙盒回调
 */
export function AccountDialogs() {
  return (
    <>
      <LoginDialog />
      <LicenseDialog />
      <PayDialog />
    </>
  );
}
