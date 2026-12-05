import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
  FlaskConical,
  LogIn,
  MessageSquareText,
  QrCode,
  RefreshCw,
  ScanLine,
  Smartphone,
  Sparkles,
  User,
  UserPlus,
} from "lucide-react";
import { ApiError, errMsg } from "@/core/api";
import { resolveClientMachineId } from "@/core/conn";
import { Alert, Button, Field, FormGrid, Input, PasswordInput, Spinner, toast } from "@/ui";
import { completeAuthLogin, extractAuthToken, normalizeUrl, remoteJson } from "./portal";
import { useCooldown } from "./hooks";
import s from "./account.module.css";

export interface AuthFormProps {
  /** 连接模式：本机微内核（同源空串）或远程云端服务器 */
  mode: "local" | "remote";
  /** 远程服务器地址（仅 mode === "remote" 时使用） */
  remoteUrl: string;
  /** 便捷切换至免费注册页签 */
  onSwitchToRegister?: () => void;
}

type MsgTone = "info" | "success" | "danger";
interface Msg {
  tone: MsgTone;
  text: string;
}

function resolveTargetBase(mode: "local" | "remote", rawRemoteUrl: string): string | null {
  if (mode === "local") return "";
  const url = normalizeUrl(rawRemoteUrl);
  if (!url) {
    toast.warning("请先填写云端服务器地址");
    return null;
  }
  return url;
}

/* ================================================================== 1. 账号密码登录 */
export function PasswordForm({ mode, remoteUrl, onSwitchToRegister }: AuthFormProps) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    const base = resolveTargetBase(mode, remoteUrl);
    if (base === null) return;
    if (!username.trim() || !password) {
      setError("请填写账号用户名和密码");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const data = await remoteJson(base, "/api/v1/auth/login", {
        body: {
          username: username.trim(),
          password,
          machineId: resolveClientMachineId(),
        },
        machine: true,
        fallbackError: "登录失败，请检查账号或密码",
      });
      await completeAuthLogin(mode, base, data);
    } catch (err) {
      const code = err instanceof ApiError ? err.errorCode : "";
      if (code === "ACCOUNT_MACHINE_BOUND" || code === "MACHINE_FROZEN") {
        toast.error(`${errMsg(err)}（${code}）`, { title: "设备受限" });
      }
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={s.stackSm} onSubmit={submit}>
      <Field label="账号 / 用户名" required>
        <Input
          autoFocus
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="请输入用户名"
          icon={<User />}
          autoComplete="username"
        />
      </Field>
      <Field label="登录密码" required error={error || undefined}>
        <PasswordInput
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="请输入密码"
          autoComplete="current-password"
        />
      </Field>
      <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
        <div className="hh-row hh-gap-2">
          <span className="hh-xs hh-subtle">还没有花花个人账号？</span>
          {onSwitchToRegister && (
            <Button type="button" variant="ghost" size="sm" onClick={onSwitchToRegister}>
              去免费注册
            </Button>
          )}
        </div>
        <Button type="submit" variant="primary" loading={busy} icon={<LogIn />}>
          立即登录
        </Button>
      </div>
    </form>
  );
}

/* ================================================================== 短信验证码通用控件（支持本地 devCode 一键填入） */
function SmsCodeField({
  mode,
  remoteUrl,
  phone,
  purpose,
  code,
  onCode,
  onSent,
}: {
  mode: "local" | "remote";
  remoteUrl: string;
  phone: string;
  purpose: "login" | "register" | "wechat_bind";
  code: string;
  onCode: (v: string) => void;
  onSent?: (text: string) => void;
}) {
  const [left, start] = useCooldown();
  const [sending, setSending] = useState(false);
  const [devCode, setDevCode] = useState("");
  const [devHint, setDevHint] = useState("");

  const send = async () => {
    const base = resolveTargetBase(mode, remoteUrl);
    if (base === null) return;
    if (!phone.trim()) {
      toast.warning("请先输入手机号");
      return;
    }
    setSending(true);
    try {
      const scene = purpose === "wechat_bind" ? "bind_phone" : purpose;
      const data = await remoteJson(base, "/api/v1/portal/sms/send", {
        body: { phone: phone.trim(), purpose, scene },
        fallbackError: "短信发送失败",
      });
      const echoed = String(data.devCode || "").trim();
      setDevCode(echoed);
      setDevHint(data.devHint || "");
      const text = echoed
        ? `本地开发模式已生成验证码 ${echoed}，可点击下方「一键填入」`
        : data.devHint || `验证码已发送至 ${data.phoneMasked || phone}，5 分钟内有效`;
      toast.success(text);
      onSent?.(text);
      start(data.cooldownSec || 60);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSending(false);
    }
  };

  return (
    <div className={s.stackSm}>
      <Field label="短信验证码" required>
        <div className={s.activateRow}>
          <Input
            value={code}
            onChange={(e) => onCode(e.target.value)}
            placeholder="请输入 6 位短信验证码"
            inputMode="numeric"
            maxLength={8}
            mono
          />
          <Button type="button" onClick={send} loading={sending} disabled={left > 0} style={{ minWidth: 118 }}>
            {left > 0 ? `${left}s 后重发` : "获取验证码"}
          </Button>
        </div>
      </Field>
      {devCode && (
        <div className={s.devCodeBar}>
          <div className="hh-row hh-gap-2" style={{ minWidth: 0 }}>
            <Sparkles size={14} style={{ color: "var(--accent-text)", flexShrink: 0 }} />
            <span className="hh-small">
              本地测试验证码：<code className={s.devCodeText}>{devCode}</code>
              {devHint ? <span className="hh-xs hh-subtle"> · {devHint}</span> : null}
            </span>
          </div>
          <Button
            type="button"
            size="sm"
            variant="soft"
            onClick={() => {
              onCode(devCode);
              toast.success("已自动填入验证码");
            }}
          >
            一键填入
          </Button>
        </div>
      )}
    </div>
  );
}

/* ================================================================== 2. 免费注册 */
export function FreeRegisterForm({ mode, remoteUrl }: AuthFormProps) {
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [phone, setPhone] = useState("");
  const [smsCode, setSmsCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<Msg | null>(null);

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    const base = resolveTargetBase(mode, remoteUrl);
    if (base === null) return;
    if (!username.trim() || !phone.trim() || !smsCode.trim() || !password) {
      setMsg({ tone: "danger", text: "请完整填写用户名、手机号、短信验证码与登录密码" });
      return;
    }
    if (password.length < 6) {
      setMsg({ tone: "danger", text: "登录密码至少需要 6 位字符" });
      return;
    }
    setBusy(true);
    setMsg(null);
    try {
      const data = await remoteJson(base, "/api/v1/portal/auth/register", {
        body: {
          username: username.trim(),
          phone: phone.trim(),
          smsCode: smsCode.trim(),
          password,
          displayName: displayName.trim(),
          machineId: resolveClientMachineId(),
        },
        machine: true,
        fallbackError: "免费注册失败",
      });
      await completeAuthLogin(mode, base, data);
    } catch (err) {
      setMsg({ tone: "danger", text: errMsg(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={s.stackSm} onSubmit={submit}>
      {msg && <Alert tone={msg.tone}>{msg.text}</Alert>}
      <FormGrid cols={2}>
        <Field label="用户名" required hint="3~48 位字母、数字或 _ . -">
          <Input
            autoFocus
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="例如：huahua_creator"
            icon={<User />}
            autoComplete="username"
          />
        </Field>
        <Field label="昵称" hint="选填，默认使用用户名">
          <Input
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            placeholder="例如：剪辑师花花"
          />
        </Field>
      </FormGrid>

      <Field label="手机号" required hint="用于账号安全验证与好友找回">
        <Input
          value={phone}
          onChange={(e) => setPhone(e.target.value)}
          placeholder="11 位手机号或 +国家码"
          icon={<Smartphone />}
          inputMode="tel"
        />
      </Field>

      <SmsCodeField
        mode={mode}
        remoteUrl={remoteUrl}
        phone={phone}
        purpose="register"
        code={smsCode}
        onCode={setSmsCode}
        onSent={(t) => setMsg({ tone: "success", text: t })}
      />

      <Field label="设置登录密码" required hint="至少 6 位，注册后将自动为您生成专属个人好友号">
        <PasswordInput
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="请输入至少 6 位登录密码"
          autoComplete="new-password"
        />
      </Field>

      <div className="hh-between hh-row-wrap" style={{ marginTop: 4 }}>
        <span className="hh-xs hh-subtle">注册即自动分配专属个人好友号，支持局域网与搜索加好友</span>
        <Button type="submit" variant="primary" loading={busy} icon={<UserPlus />}>
          免费注册并登录
        </Button>
      </div>
    </form>
  );
}

/* ================================================================== 3. 短信验证码登录 */
export function SmsLoginForm({ mode, remoteUrl }: AuthFormProps) {
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<Msg | null>(null);

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    const base = resolveTargetBase(mode, remoteUrl);
    if (base === null) return;
    if (!phone.trim() || !code.trim()) {
      setMsg({ tone: "danger", text: "请填写手机号与短信验证码" });
      return;
    }
    setBusy(true);
    setMsg(null);
    try {
      const data = await remoteJson(base, "/api/v1/portal/auth/sms-login", {
        body: {
          phone: phone.trim(),
          smsCode: code.trim(),
          machineId: resolveClientMachineId(),
        },
        machine: true,
        fallbackError: "短信验证码登录失败",
      });
      await completeAuthLogin(mode, base, data);
    } catch (err) {
      setMsg({ tone: "danger", text: errMsg(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={s.stackSm} onSubmit={submit}>
      {msg && <Alert tone={msg.tone}>{msg.text}</Alert>}
      <Field label="手机号" required hint="未注册手机号验证通过后将自动为您创建花花个人账号">
        <Input
          autoFocus
          value={phone}
          onChange={(e) => setPhone(e.target.value)}
          placeholder="11 位手机号或 +国家码"
          icon={<Smartphone />}
          inputMode="tel"
        />
      </Field>
      <SmsCodeField
        mode={mode}
        remoteUrl={remoteUrl}
        phone={phone}
        purpose="login"
        code={code}
        onCode={setCode}
        onSent={(t) => setMsg({ tone: "success", text: t })}
      />
      <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 4 }}>
        <Button type="submit" variant="primary" loading={busy} icon={<LogIn />}>
          验证码登录
        </Button>
      </div>
    </form>
  );
}

/* ================================================================== 4. 微信扫码登录（自动拉取二维码 + 首次强制绑定手机号） */
interface WxSession {
  modeTarget: "local" | "remote";
  base: string;
  state: string;
  mode: string;
  qrSvg: string;
  qrUrl: string;
  mockAvailable: boolean;
  status: string;
  bindToken: string;
  nickname: string;
}
const WX_TERMINAL = new Set(["need_bind_phone", "expired", "authenticated", "error"]);

export function WechatLoginPanel({ mode, remoteUrl }: AuthFormProps) {
  const [wx, setWx] = useState<WxSession | null>(null);
  const [msg, setMsg] = useState<Msg | null>(null);
  const [generating, setGenerating] = useState(false);
  const [mockOpenId, setMockOpenId] = useState("wx_desktop_test_001");
  const [mocking, setMocking] = useState(false);
  const wxRef = useRef<WxSession | null>(null);
  wxRef.current = wx;
  const finishing = useRef(false);

  const pollOnce = useCallback(async () => {
    const cur = wxRef.current;
    if (!cur || !cur.state || finishing.current) return;
    try {
      const data = await remoteJson(
        cur.base,
        `/api/v1/portal/auth/wechat/poll?state=${encodeURIComponent(cur.state)}`,
        { fallbackError: "查询扫码状态失败" }
      );
      if (wxRef.current?.state !== cur.state) return;
      if (data.status === "authenticated" && extractAuthToken(data)) {
        finishing.current = true;
        setWx({ ...cur, status: "authenticated" });
        try {
          await completeAuthLogin(cur.modeTarget, cur.base, data);
        } catch (e) {
          finishing.current = false;
          setMsg({ tone: "danger", text: errMsg(e) });
          setWx({ ...cur, status: "error" });
        }
        return;
      }
      if (data.status === "need_bind_phone") {
        setWx({
          ...cur,
          status: "need_bind_phone",
          bindToken: data.bindToken || "",
          nickname: (data.wechatProfile && data.wechatProfile.nickname) || data.nickname || "微信用户",
        });
        setMsg({ tone: "info", text: "扫码成功，请绑定手机号完成登录" });
        return;
      }
      if (data.status === "expired") {
        setWx({ ...cur, status: "expired" });
        setMsg({ tone: "danger", text: "二维码已过期，请点击「刷新二维码」重新生成" });
        return;
      }
      if (data.status && data.status !== cur.status) setWx({ ...cur, status: data.status });
    } catch (e) {
      setWx((w) => (w ? { ...w, status: "error" } : w));
      setMsg({ tone: "danger", text: "扫码状态查询异常：" + errMsg(e) });
    }
  }, []);

  // 每 2 秒轮询扫码状态；进入终态或卸载时停止
  const polling = Boolean(wx && wx.state && !WX_TERMINAL.has(wx.status));
  useEffect(() => {
    if (!polling) return;
    const id = window.setInterval(() => {
      void pollOnce();
    }, 2000);
    return () => window.clearInterval(id);
  }, [polling, wx?.state, pollOnce]);

  const generate = useCallback(async () => {
    const base = resolveTargetBase(mode, remoteUrl);
    if (base === null) return;
    setGenerating(true);
    setWx(null);
    setMsg(null);
    finishing.current = false;
    try {
      const mid = resolveClientMachineId();
      const data = await remoteJson(base, "/api/v1/portal/auth/wechat/qr", {
        body: { clientChannel: "desktop_app", machineId: mid },
        machine: true,
        fallbackError: "生成微信二维码失败",
      });
      setWx({
        modeTarget: mode,
        base,
        state: data.state || "",
        mode: data.mode || "",
        qrSvg: data.qrSvg || "",
        qrUrl: data.qrUrl || "",
        mockAvailable: Boolean(data.mockAvailable),
        status: data.status || "pending",
        bindToken: "",
        nickname: "",
      });
      setMsg({ tone: "info", text: "请使用微信扫一扫，并在手机上确认登录" });
    } catch (e) {
      setMsg({ tone: "danger", text: errMsg(e) });
    } finally {
      setGenerating(false);
    }
  }, [mode, remoteUrl]);

  // 切换到微信扫码页签时自动拉取二维码
  useEffect(() => {
    if (mode === "remote" && !normalizeUrl(remoteUrl)) return;
    void generate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode]);

  const mockScan = async () => {
    if (!wx) return;
    setMocking(true);
    const oid = mockOpenId.trim() || "wx_desktop_test_001";
    try {
      await remoteJson(wx.base, "/api/v1/portal/auth/wechat/mock-scan", {
        body: {
          state: wx.state,
          action: "confirm",
          openId: oid,
          unionId: "u_" + oid,
          nickname: "桌面客户端微信用户",
        },
        fallbackError: "模拟扫码失败",
      });
      await pollOnce();
    } catch (e) {
      setMsg({ tone: "danger", text: errMsg(e) });
    } finally {
      setMocking(false);
    }
  };

  const reset = () => {
    setWx(null);
    setMsg(null);
    finishing.current = false;
    void generate();
  };

  if (wx && wx.status === "need_bind_phone" && wx.bindToken) {
    return <WechatBindPhone wx={wx} msg={msg} setMsg={setMsg} onReset={reset} />;
  }

  return (
    <div className={s.stackSm}>
      {msg && <Alert tone={msg.tone}>{msg.text}</Alert>}
      <div className={s.qrWrap}>
        {wx && wx.qrSvg ? (
          <div className={s.qrBox}>
            <img alt="微信登录二维码" src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(wx.qrSvg)}`} />
          </div>
        ) : wx && wx.qrUrl ? (
          <div className={s.qrBox}>
            <img alt="微信登录二维码" src={wx.qrUrl} />
          </div>
        ) : (
          <div className={s.qrEmpty}>
            {generating ? <Spinner size="lg" /> : <QrCode />}
            <span>{generating ? "正在生成微信二维码…" : "点击下方按钮生成微信扫码登录二维码"}</span>
          </div>
        )}
        {polling && (
          <div className="hh-row hh-small hh-muted">
            <Spinner /> 等待手机微信扫码确认…
          </div>
        )}
        <Button
          type="button"
          variant={wx ? "secondary" : "primary"}
          icon={wx ? <RefreshCw /> : <ScanLine />}
          loading={generating}
          onClick={() => void generate()}
        >
          {wx ? "刷新二维码" : "生成微信登录码"}
        </Button>
        <div className="hh-xs hh-subtle" style={{ textAlign: "center" }}>
          首次扫码需绑定手机号；登录后自动同步个人资料、好友列表与会员权益
          {wx?.mode ? ` · ${wx.mode}` : ""}
        </div>
      </div>
      {wx && wx.mockAvailable && wx.state && !WX_TERMINAL.has(wx.status) && (
        <details className={s.details}>
          <summary>本地联调工具：模拟扫码确认</summary>
          <div className={s.activateRow}>
            <Input
              size="sm"
              value={mockOpenId}
              onChange={(e) => setMockOpenId(e.target.value)}
              placeholder="测试 OpenID"
              mono
            />
            <Button type="button" size="sm" icon={<FlaskConical />} loading={mocking} onClick={mockScan}>
              模拟扫码确认
            </Button>
          </div>
        </details>
      )}
    </div>
  );
}

function WechatBindPhone({
  wx,
  msg,
  setMsg,
  onReset,
}: {
  wx: WxSession;
  msg: Msg | null;
  setMsg: (m: Msg | null) => void;
  onReset: () => void;
}) {
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    if (!phone.trim() || !code.trim()) {
      toast.warning("请填写手机号与短信验证码");
      return;
    }
    setBusy(true);
    try {
      const mid = resolveClientMachineId();
      const data = await remoteJson(wx.base, "/api/v1/portal/auth/wechat/bind-phone", {
        body: {
          bindToken: wx.bindToken,
          phone: phone.trim(),
          smsCode: code.trim(),
          password,
          machineId: mid,
        },
        machine: true,
        fallbackError: "手机号绑定失败",
      });
      await completeAuthLogin(wx.modeTarget, wx.base, data);
    } catch (err) {
      setMsg({ tone: "danger", text: errMsg(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={s.stackSm} onSubmit={submit}>
      <Alert tone="success" title={`微信「${wx.nickname || "微信用户"}」已授权`}>
        为保障账号安全，首次扫码需绑定手机号完成登录。
      </Alert>
      {msg && msg.tone !== "info" && <Alert tone={msg.tone}>{msg.text}</Alert>}
      <Field label="手机号" required>
        <Input
          autoFocus
          value={phone}
          onChange={(e) => setPhone(e.target.value)}
          placeholder="11 位手机号或 +国家码"
          icon={<Smartphone />}
          inputMode="tel"
        />
      </Field>
      <SmsCodeField
        mode={wx.modeTarget}
        remoteUrl={wx.base}
        phone={phone}
        purpose="wechat_bind"
        code={code}
        onCode={setCode}
        onSent={(t) => setMsg({ tone: "success", text: t })}
      />
      <Field label="设置登录密码" hint="选填。设置后也可以用账号密码登录客户端">
        <PasswordInput
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="留空则使用微信 / 短信快捷登录"
          autoComplete="new-password"
        />
      </Field>
      <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 4 }}>
        <Button type="button" variant="ghost" icon={<QrCode />} onClick={onReset}>
          重新扫码
        </Button>
        <Button type="submit" variant="primary" loading={busy} icon={<MessageSquareText />}>
          绑定并登录
        </Button>
      </div>
    </form>
  );
}
