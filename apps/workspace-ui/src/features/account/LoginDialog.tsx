import { useEffect, useState } from "react";
import { Copy, ExternalLink, KeyRound, LogOut, QrCode } from "lucide-react";
import { authMediaUrl, useConn } from "@/core/conn";
import { copyText } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Alert, Avatar, Badge, Button, Dialog, Tabs, toast } from "@/ui";
import { PasswordForm, WechatLoginPanel } from "./AuthForms";
import { loadSavedLogin } from "@/core/desktop";
import { logoutRemote, openRegisterPage } from "./portal";
import s from "./account.module.css";

type AuthTab = "wechat" | "password";

export interface AuthCardProps {
  notice?: string;
  onSuccess?: () => void;
  showCurrentUser?: boolean;
}

/** 紧凑统一登录 / 注册卡片（最大宽度 420px，可供 BootScreen 与 LoginDialog 复用） */
export function AuthCard({ notice, onSuccess, showCurrentUser = false }: AuthCardProps) {
  const conn = useConn();
  const closeLogin = useUi((st) => st.closeLogin);
  // 第一次打开默认微信扫码；记住过账号的直接显示账号登录
  const [authTab, setAuthTab] = useState<AuthTab>("wechat");
  useEffect(() => {
    let alive = true;
    void loadSavedLogin().then((saved) => {
      if (alive && saved.account) setAuthTab("password");
    });
    return () => {
      alive = false;
    };
  }, []);

  const isLoggedIn = Boolean(conn.token && conn.user);

  const handleLogout = () => {
    logoutRemote();
    closeLogin();
    void useSession.getState().bootstrap();
  };

  return (
    <div className={s.compactCardBody}>
      {notice && <Alert tone="accent">{notice}</Alert>}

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

      <Tabs<AuthTab>
        value={authTab}
        onChange={setAuthTab}
        className={s.compactTabs}
        items={[
          { value: "wechat", label: "微信扫码", icon: <QrCode /> },
          { value: "password", label: "账号登录", icon: <KeyRound /> },
        ]}
      />

      {authTab === "password" && <PasswordForm onSuccess={onSuccess} />}
      {authTab === "wechat" && <WechatLoginPanel onSuccess={onSuccess} />}

      <div className={s.registerRow}>
        <span>还没有账号？</span>
        <button type="button" className={s.registerLink} onClick={openRegisterPage}>
          去注册
          <ExternalLink size={12} />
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
    <Dialog
      open={login.open}
      onClose={closeLogin}
      title="账号与登录"
      description="微信扫码或账号密码登录"
      icon={<KeyRound />}
      size="sm"
      className={s.compactDialog}
    >
      <AuthCard notice={login.notice} onSuccess={closeLogin} showCurrentUser />
    </Dialog>
  );
}
