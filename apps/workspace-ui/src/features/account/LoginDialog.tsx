import { useEffect, useState } from "react";
import { Copy, LogOut } from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { copyText } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Alert, Avatar, Badge, Button, Dialog, HuahuaLogo, toast } from "@/ui";
import { GoogleLoginButton, PasswordForm } from "./AuthForms";
import { openExternalUrl } from "@/core/desktop";
import { logoutRemote, registerPageUrl } from "./portal";
import s from "./account.module.css";

export interface AuthCardProps {
  notice?: string;
  onSuccess?: () => void;
  showCurrentUser?: boolean;
  /** 显示 Logo、标题与副标题（外层已有品牌头时不需要） */
  brand?: boolean;
}

/** 与官网登录框一致的品牌头 */
export function AuthBrand() {
  return (
    <div className={s.authBrand}>
      <HuahuaLogo size={56} />
      <div className={s.authBrandTitle}>花花工具箱</div>
      <div className={s.authBrandSub}>短剧与 AI 漫剧创作工作台</div>
    </div>
  );
}

/** 紧凑统一登录 / 注册卡片（最大宽度 420px，可供 BootScreen 与 LoginDialog 复用） */
export function AuthCard({ notice, onSuccess, showCurrentUser = false, brand = false }: AuthCardProps) {
  const conn = useConn();
  const storeNotice = useUi((st) => st.login.notice);
  const closeLogin = useUi((st) => st.closeLogin);
  const [googleError, setGoogleError] = useState("");

  const isLoggedIn = Boolean(conn.token && conn.user);

  const handleLogout = () => {
    logoutRemote();
    closeLogin();
    void useSession.getState().bootstrap();
  };

  return (
    <div className={s.compactCardBody}>
      {brand && <AuthBrand />}
      {(notice || storeNotice) && <Alert tone="accent">{notice || storeNotice}</Alert>}

      {showCurrentUser && isLoggedIn && conn.user && (
        <div className={s.userCard}>
          <Avatar
            name={conn.user.displayName || conn.user.username}
            src={conn.user.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined}
            size={36}
          />
          <div className="hh-grow" style={{ minWidth: 0 }}>
            <div className="hh-row hh-row-wrap hh-gap-1">
              <span className="hh-strong hh-ellipsis">{conn.user.displayName || conn.user.username}</span>
              <Badge tone="neutral">创作者</Badge>
            </div>
            <div className="hh-row hh-gap-1" style={{ marginTop: 2 }}>
              <span className="hh-xs hh-subtle">@{conn.user.username}</span>
              {conn.user.friendCode && (
                <button
                  type="button"
                  className={s.friendChipBtn}
                  title="复制好友号"
                  onClick={async () => {
                    await copyText(conn.user?.friendCode || "");
                    toast.success("已复制个人好友号");
                  }}
                >
                  <span>{conn.user.friendCode}</span>
                  <Copy size={10} />
                </button>
              )}
            </div>
          </div>
          <div className="hh-row hh-gap-1">
            <Button variant="danger-ghost" size="sm" icon={<LogOut size={13} />} onClick={handleLogout}>
              退出
            </Button>
          </div>
        </div>
      )}

      {googleError && <Alert tone="danger">{googleError}</Alert>}
      <GoogleLoginButton onSuccess={onSuccess} onError={setGoogleError} />
      <div className={s.authDivider}>
        <span>或使用账号密码</span>
      </div>
      <PasswordForm onSuccess={onSuccess} />

      <div className={s.authLinks}>
        <button type="button" className={s.authLink} onClick={() => openExternalUrl(registerPageUrl() + "&bind=1")}>
          老账号绑定邮箱
        </button>
        <button type="button" className={s.authLink} onClick={() => openExternalUrl(registerPageUrl())}>
          注册新账号
        </button>
      </div>
    </div>
  );
}

/** 登录后按需弹出的账号切换弹窗（needs-login 阶段由 BootScreen 直接居中承载，不叠双层弹窗） */
export function LoginDialog() {
  const login = useUi((st) => st.login);
  const closeLogin = useUi((st) => st.closeLogin);
  const phase = useSession((st) => st.phase);

  if (!login.open || phase === "needs-login") return null;

  return (
    <Dialog open={login.open} onClose={closeLogin} size="sm" className={s.compactDialog}>
      <AuthCard notice={login.notice} onSuccess={closeLogin} showCurrentUser brand />
    </Dialog>
  );
}
