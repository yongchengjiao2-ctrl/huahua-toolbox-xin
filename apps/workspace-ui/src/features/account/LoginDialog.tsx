import { useEffect, useState } from "react";
import {
  CheckCircle2,
  Cloud,
  Copy,
  ExternalLink,
  KeyRound,
  Laptop,
  LogOut,
  MessageSquareText,
  QrCode,
  Radio,
  Server,
  ShieldCheck,
  UserPlus,
} from "lucide-react";
import { errMsg } from "@/core/api";
import { authMediaUrl, STORAGE_CLOUD_LEASE_KEY, useConn } from "@/core/conn";
import { clsx, copyText } from "@/core/format";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { Alert, Avatar, Badge, Button, Dialog, Field, Input, Tabs, toast } from "@/ui";
import { FreeRegisterForm, PasswordForm, SmsLoginForm, WechatLoginPanel } from "./AuthForms";
import { logoutRemote, normalizeUrl, openWebPortalEntry, switchToLocalMode } from "./portal";
import s from "./account.module.css";

type AuthTab = "password" | "register" | "sms" | "wechat";

interface ProbeResult {
  ok: boolean;
  text: string;
}

export function LoginDialog() {
  const login = useUi((st) => st.login);
  const closeLogin = useUi((st) => st.closeLogin);
  const conn = useConn();
  const health = useSession((st) => st.health);

  const [modeTab, setModeTab] = useState<"local" | "remote">("local");
  const [authTab, setAuthTab] = useState<AuthTab>("password");
  const [remoteUrl, setRemoteUrl] = useState("");
  const [probing, setProbing] = useState(false);
  const [probe, setProbe] = useState<ProbeResult | null>(null);
  const [switchingLocal, setSwitchingLocal] = useState(false);

  const hasCachedLease = (() => {
    try {
      const raw = localStorage.getItem(STORAGE_CLOUD_LEASE_KEY);
      if (!raw) return false;
      const p = JSON.parse(raw);
      return Boolean(p && p.lease);
    } catch {
      return false;
    }
  })();

  // 每次打开对话框时同步当前连接配置与默认服务器地址
  useEffect(() => {
    if (!login.open) return;
    const cur = useConn.getState();
    const h = useSession.getState().health;
    const isServer = h?.mode === "server";
    setModeTab(cur.mode === "remote" || isServer ? "remote" : "local");
    setRemoteUrl(cur.remoteUrl || (isServer ? location.origin : "http://127.0.0.1:8080"));
    setProbe(null);
  }, [login.open]);

  const probeServer = async () => {
    const url = normalizeUrl(remoteUrl);
    if (!url) {
      toast.warning("请先填写云端服务器地址");
      return;
    }
    setProbing(true);
    setProbe(null);
    try {
      const r = await fetch(url + "/api/v1/health");
      const h = await r.json();
      if (!r.ok) throw new Error(h?.error || `HTTP ${r.status}`);
      setProbe({
        ok: true,
        text: `连通成功 · ${h.mode === "server" ? "云端服务" : "本机内核"} · ${h.authRequired ? "JWT 鉴权" : "开放连接"}`,
      });
    } catch (e) {
      setProbe({ ok: false, text: "无法连接该服务器：" + errMsg(e) });
    } finally {
      setProbing(false);
    }
  };

  const handleApplyLocal = async () => {
    setSwitchingLocal(true);
    try {
      await switchToLocalMode();
    } catch (e) {
      toast.error(errMsg(e), { title: "切换本机模式失败" });
    } finally {
      setSwitchingLocal(false);
    }
  };

  const handleLogout = () => {
    logoutRemote();
  };

  const roleLabel = (role?: string) => {
    if (role === "admin") return "管理员";
    return "个人账号";
  };

  const effectiveRemoteUrl = modeTab === "remote" ? remoteUrl : "";

  return (
    <Dialog
      open={login.open}
      onClose={closeLogin}
      title="登录 / 免费注册 · 花花工具箱"
      description="支持账号密码、免费注册、短信验证码与微信扫码登录，畅享好友聊天、局域网发现与云端权益"
      icon={modeTab === "remote" ? <Cloud /> : <Laptop />}
      size="lg"
    >
      <div className={s.stack}>
        {login.notice && <Alert tone="accent">{login.notice}</Alert>}

        {/* 当前已登录账号卡片 */}
        {conn.token && conn.user && (
          <div className={s.userCard}>
            <Avatar
              name={conn.user.displayName || conn.user.username}
              src={conn.user.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined}
              size={38}
            />
            <div className="hh-grow" style={{ minWidth: 0 }}>
              <div className="hh-row hh-row-wrap hh-gap-1">
                <span className="hh-strong">{conn.user.displayName || conn.user.username}</span>
                <span className="hh-small hh-subtle">@{conn.user.username}</span>
                <Badge tone={conn.user.role === "admin" ? "accent" : "neutral"}>{roleLabel(conn.user.role)}</Badge>
                {conn.user.friendCode && (
                  <button
                    type="button"
                    className={s.friendChipBtn}
                    title="点击复制个人好友号"
                    onClick={async () => {
                      await copyText(conn.user?.friendCode || "");
                      toast.success("已复制个人好友号");
                    }}
                  >
                    <span>好友号 {conn.user.friendCode}</span>
                    <Copy size={11} />
                  </button>
                )}
              </div>
              <div className="hh-xs hh-subtle">
                当前登录会话有效 · {conn.mode === "remote" || health?.mode === "server" ? "云端服务" : "本机微内核"}
              </div>
            </div>
            <Button variant="danger-ghost" size="sm" icon={<LogOut />} onClick={handleLogout}>
              退出登录
            </Button>
          </div>
        )}

        {/* 显式 4 页签登录/注册/短信/微信（无论本机或云端模式均直接平铺展示） */}
        <div className={s.stackSm}>
          <Tabs<AuthTab>
            value={authTab}
            onChange={setAuthTab}
            items={[
              { value: "password", label: "账号密码登录", icon: <KeyRound /> },
              { value: "register", label: "免费注册", icon: <UserPlus /> },
              { value: "sms", label: "短信验证码登录", icon: <MessageSquareText /> },
              { value: "wechat", label: "微信扫码登录", icon: <QrCode /> },
            ]}
          />
          {login.open && authTab === "password" && (
            <PasswordForm
              mode={modeTab}
              remoteUrl={effectiveRemoteUrl}
              onSwitchToRegister={() => setAuthTab("register")}
            />
          )}
          {login.open && authTab === "register" && (
            <FreeRegisterForm mode={modeTab} remoteUrl={effectiveRemoteUrl} />
          )}
          {login.open && authTab === "sms" && (
            <SmsLoginForm mode={modeTab} remoteUrl={effectiveRemoteUrl} />
          )}
          {login.open && authTab === "wechat" && (
            <WechatLoginPanel mode={modeTab} remoteUrl={effectiveRemoteUrl} />
          )}
        </div>

        {/* 连接目标切换：本机微内核 / 云端服务器 */}
        <div className={s.stackSm}>
          <div className={s.sectionLabel}>服务连接模式</div>
          <div className={s.modeGrid} role="radiogroup" aria-label="连接模式">
            <button
              type="button"
              role="radio"
              aria-checked={modeTab === "local"}
              className={clsx(s.modeCard, modeTab === "local" && s.modeCardActive)}
              onClick={() => setModeTab("local")}
            >
              <span className={s.modeIcon}>
                <Laptop />
              </span>
              <div style={{ minWidth: 0, paddingRight: 18 }}>
                <div className={s.modeTitle}>
                  本机微内核
                  <Badge tone="success">默认</Badge>
                </div>
                <div className={s.modeDesc}>本机直接注册登录，离线可用，支持同局域网自动发现加好友</div>
              </div>
              {modeTab === "local" && (
                <span className={s.modeCheck}>
                  <CheckCircle2 />
                </span>
              )}
            </button>

            <button
              type="button"
              role="radio"
              aria-checked={modeTab === "remote"}
              className={clsx(s.modeCard, modeTab === "remote" && s.modeCardActive)}
              onClick={() => setModeTab("remote")}
            >
              <span className={s.modeIcon}>
                <Cloud />
              </span>
              <div style={{ minWidth: 0, paddingRight: 18 }}>
                <div className={s.modeTitle}>
                  云端服务器
                  {conn.mode === "remote" && conn.user && <Badge tone="accent">已连接</Badge>}
                </div>
                <div className={s.modeDesc}>连接公网或局域网花花服务器，支持跨端好友聊天与权益同步</div>
              </div>
              {modeTab === "remote" && (
                <span className={s.modeCheck}>
                  <CheckCircle2 />
                </span>
              )}
            </button>
          </div>

          {modeTab === "remote" ? (
            <Field
              label="云端服务器地址"
              hint={
                probe ? (
                  <span className={probe.ok ? "hh-success" : "hh-danger"}>{probe.text}</span>
                ) : (
                  "支持局域网 IP 或公网 HTTPS 域名，例如 https://studio.example.com"
                )
              }
            >
              <div className={s.activateRow}>
                <Input
                  value={remoteUrl}
                  onChange={(e) => {
                    setRemoteUrl(e.target.value);
                    setProbe(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      void probeServer();
                    }
                  }}
                  placeholder="https://studio.example.com 或 http://192.168.1.100:8080"
                  icon={<Server />}
                  mono
                />
                <Button type="button" icon={<Radio />} loading={probing} onClick={() => void probeServer()}>
                  探测连通性
                </Button>
              </div>
            </Field>
          ) : (
            <div className={s.localBar}>
              <div className="hh-row hh-gap-2 hh-grow" style={{ minWidth: 0 }}>
                <ShieldCheck size={16} className="hh-accent" style={{ flexShrink: 0 }} />
                <span className="hh-xs hh-muted">
                  本机创作工具支持免登录直接离线使用
                  {hasCachedLease ? "（已检测到本地离线会员租约）" : ""}
                </span>
              </div>
              {conn.mode === "remote" && (
                <Button type="button" size="sm" variant="secondary" icon={<Laptop />} loading={switchingLocal} onClick={handleApplyLocal}>
                  切回本机离线模式
                </Button>
              )}
            </div>
          )}
        </div>

        {/* 网页门户快捷入口 */}
        <div className={s.portalBar}>
          <div className="hh-grow">
            <div className="hh-strong" style={{ color: "var(--text)" }}>
              网页门户与统一收银台 <code>/portal</code>
            </div>
            <div>支持浏览器端注册登录、微信扫码绑定手机号，网页与桌面端积分订单实时同步。</div>
          </div>
          <Button
            type="button"
            size="sm"
            icon={<ExternalLink />}
            onClick={() => openWebPortalEntry("/portal", effectiveRemoteUrl)}
          >
            打开网页门户
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
