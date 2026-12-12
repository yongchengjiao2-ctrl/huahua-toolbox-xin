import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
  Copy,
  ExternalLink,
  Info,
  KeyRound,
  LogIn,
  QrCode,
  RefreshCw,
  ScanLine,
  ShieldCheck,
  Smartphone,
  User,
  UserPlus,
} from "lucide-react";
import { ApiError, errMsg } from "@/core/api";
import { apiBase, DEFAULT_OFFICIAL_CLOUD_URL, resolveClientMachineId, STORAGE_CLOUD_LEASE_KEY, useConn } from "@/core/conn";
import { copyText } from "@/core/format";
import { useSession } from "@/core/session";
import { Alert, Button, Field, FormGrid, Input, PasswordInput, Spinner, toast } from "@/ui";
import { completeAuthLogin, extractAuthToken, openWebPortalEntry, remoteJson } from "./portal";
import { saveCloudSession } from "./singleDevice";
import { useCooldown } from "./hooks";
import s from "./account.module.css";

export interface AuthFormProps {
  /** 便捷切换至注册绑定页签 */
  onSwitchToRegister?: () => void;
  /** 登录成功回调（如用于关闭弹窗） */
  onSuccess?: () => void;
}

type MsgTone = "info" | "success" | "danger";
interface Msg {
  tone: MsgTone;
  text: string;
}

function isLoopbackOrigin(): boolean {
  if (typeof location === "undefined") return false;
  const h = location.hostname.toLowerCase();
  return h === "127.0.0.1" || h === "localhost" || h === "::1";
}

function resolveCurrentTarget(): { mode: "local" | "remote"; base: string } {
  const conn = useConn.getState();
  const base = apiBase();
  const mode: "local" | "remote" = base ? "remote" : conn.mode === "remote" && conn.remoteUrl ? "remote" : "local";
  return { mode, base: mode === "remote" ? base || conn.remoteUrl : "" };
}

async function loginAgainstBase(base: string, account: string, password: string, machineId: string): Promise<any> {
  try {
    return await remoteJson(base, "/api/v1/auth/login", {
      body: { username: account, password, machineId },
      machine: true,
      fallbackError: "登录失败，请检查账号或密码",
    });
  } catch (primaryErr) {
    const status = primaryErr instanceof ApiError ? primaryErr.status : 0;
    const code = primaryErr instanceof ApiError ? primaryErr.errorCode : "";
    if (code === "ACCOUNT_MACHINE_BOUND" || code === "MACHINE_FROZEN") {
      throw primaryErr;
    }
    if (status === 401 || status === 404 || status === 400) {
      return await remoteJson(base, "/api/v1/portal/auth/login", {
        body: {
          loginType: "password",
          account,
          username: account,
          password,
          machineId,
        },
        machine: true,
        fallbackError: errMsg(primaryErr) || "登录失败，请检查账号或密码",
      });
    }
    throw primaryErr;
  }
}

/**
 * 本机桌面客户端通过官网云端认证成功后，自动在本机微内核同步创建/登录同名账号并导入 Ed25519 离线会员租约，
 * 既让官网注册账号零配置直登桌面端，又保持本机微内核（FFmpeg/运行库/831/TTS）100% 本地高速运行。
 */
async function provisionLocalFromCloudAuth(
  cloudBase: string,
  account: string,
  password: string,
  machineId: string,
  cloudData: any
): Promise<any> {
  const cloudToken = extractAuthToken(cloudData);
  const cloudUsername = String(cloudData?.user?.username || account).trim();
  const displayName = String(cloudData?.user?.displayName || cloudUsername).trim();

  let localData: any = null;
  try {
    localData = await remoteJson("", "/api/v1/auth/login", {
      body: { username: cloudUsername, password, machineId },
      machine: true,
    });
  } catch {
    try {
      localData = await remoteJson("", "/api/v1/auth/register", {
        body: { username: cloudUsername, password, displayName, machineId },
        machine: true,
      });
    } catch {
      // 若本机旧密码不同或无法写入本机，平滑回退为直连云端模式
      return null;
    }
  }

  if (cloudToken) {
    try {
      const leaseRes = await fetch(`${cloudBase.replace(/\/+$/, "")}/api/v1/membership/lease`, {
        headers: { Authorization: `Bearer ${cloudToken}` },
      });
      if (leaseRes.ok) {
        const leaseData = await leaseRes.json();
        if (leaseData?.lease) {
          try {
            localStorage.setItem(
              STORAGE_CLOUD_LEASE_KEY,
              JSON.stringify({
                lease: leaseData.lease,
                publicKey: leaseData.publicKey || "",
                remoteUrl: cloudBase,
                savedAt: new Date().toISOString(),
              })
            );
          } catch {
            /* ignore */
          }
          await fetch("/api/v1/membership/lease/import", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              lease: leaseData.lease,
              publicKey: leaseData.publicKey || "",
            }),
          }).catch(() => null);
        }
      }
    } catch {
      /* ignore lease sync error */
    }
  }

  return localData;
}

function handlePostLoginAdminHint(_forceOpenAdmin = false) {
  // 站长后台独立部署于单独的 /admin/ 管理地址，不在用户客户端内提示或暴露入口
}

/* ================================================================== 1. 账号登录 */
export function PasswordForm({ onSwitchToRegister, onSuccess }: AuthFormProps) {
  const canSetupAdmin = false;

  const [setupAdminMode, setSetupAdminMode] = useState(false);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!canSetupAdmin && setupAdminMode) {
      setSetupAdminMode(false);
    }
  }, [canSetupAdmin, setupAdminMode]);

  const submitLogin = async (e?: FormEvent) => {
    e?.preventDefault();
    const { mode, base } = resolveCurrentTarget();
    const account = username.trim();
    if (!account || !password) {
      setError("请填写用户名或手机号以及密码");
      return;
    }
    setBusy(true);
    setError("");
    const machineId = resolveClientMachineId();
    try {
      let finalMode = mode;
      let finalBase = base;
      let data: any;
      let cloudClaimed = false;
      try {
        data = await loginAgainstBase(base, account, password, machineId);
        if (mode === "remote" && base) {
          saveCloudSession(base, extractAuthToken(data));
          cloudClaimed = true;
        }
      } catch (localErr) {
        const status = localErr instanceof ApiError ? localErr.status : 0;
        if (mode === "local" && !base && isLoopbackOrigin() && DEFAULT_OFFICIAL_CLOUD_URL && (status === 401 || status === 404 || status === 400)) {
          const cloudData = await loginAgainstBase(DEFAULT_OFFICIAL_CLOUD_URL, account, password, machineId);
          saveCloudSession(DEFAULT_OFFICIAL_CLOUD_URL, extractAuthToken(cloudData));
          cloudClaimed = true;
          const provisioned = await provisionLocalFromCloudAuth(
            DEFAULT_OFFICIAL_CLOUD_URL,
            account,
            password,
            machineId,
            cloudData
          );
          if (provisioned) {
            data = provisioned;
            finalMode = "local";
            finalBase = "";
          } else {
            data = cloudData;
            finalMode = "remote";
            finalBase = DEFAULT_OFFICIAL_CLOUD_URL;
          }
        } else {
          throw localErr;
        }
      }

      await completeAuthLogin(finalMode, finalBase, data);
      if (!cloudClaimed && finalMode === "local" && isLoopbackOrigin() && DEFAULT_OFFICIAL_CLOUD_URL) {
        // 本机账号登录后同步在官网登记本机为在线主机（一次只允许一台主机在线）；官网不可达时不影响本机使用
        void loginAgainstBase(DEFAULT_OFFICIAL_CLOUD_URL, account, password, machineId)
          .then((cd) => saveCloudSession(DEFAULT_OFFICIAL_CLOUD_URL, extractAuthToken(cd)))
          .catch(() => null);
      }
      onSuccess?.();
      handlePostLoginAdminHint(false);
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

  const submitAdminSetup = async (e?: FormEvent) => {
    e?.preventDefault();
    const { mode, base } = resolveCurrentTarget();
    const cleanUser = username.trim();
    if (!cleanUser || !password) {
      setError("请填写管理员用户名和登录密码");
      return;
    }
    if (password.length < 6) {
      setError("管理员密码长度不能少于 6 位");
      return;
    }
    if (password !== confirmPassword) {
      setError("两次输入的密码不一致");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const data = await remoteJson(base, "/api/v1/auth/admin-setup", {
        body: {
          username: cleanUser,
          password,
        },
        machine: true,
        fallbackError: "初始化管理员账号失败",
      });
      await completeAuthLogin(mode, base, data);
      onSuccess?.();
      handlePostLoginAdminHint(true);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  if (setupAdminMode) {
    return (
      <form className={s.stackSm} onSubmit={submitAdminSetup}>
        <Alert tone="accent" title="首次配置管理员账号">
          当前实例尚未设置管理员密码，设置完成后将以管理员身份登录并进入管理后台。
        </Alert>
        <Field label="管理员用户名" required>
          <Input
            autoFocus
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="例如：admin"
            icon={<ShieldCheck />}
            autoComplete="username"
          />
        </Field>
        <Field label="设置管理员密码" required>
          <PasswordInput
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="至少 6 位字符"
            autoComplete="new-password"
          />
        </Field>
        <Field label="确认管理员密码" required error={error || undefined}>
          <PasswordInput
            value={confirmPassword}
            onChange={(e) => setConfirmPassword(e.target.value)}
            placeholder="请再次输入密码"
            autoComplete="new-password"
          />
        </Field>
        <div className={s.formFooter}>
          <button
            type="button"
            className={s.subtleLink}
            onClick={() => {
              setSetupAdminMode(false);
              setError("");
            }}
          >
            返回普通登录
          </button>
          <Button type="submit" variant="primary" loading={busy} icon={<ShieldCheck />}>
            设置并进入管理后台
          </Button>
        </div>
      </form>
    );
  }

  return (
    <form className={s.stackSm} onSubmit={submitLogin}>
      <Field label="用户名 / 手机号" required>
        <Input
          autoFocus
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="请输入用户名、手机号或管理员账号"
          icon={<User />}
          autoComplete="username"
        />
      </Field>
      <Field label="登录密码" required error={error || undefined}>
        <PasswordInput
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="请输入登录密码"
          autoComplete="current-password"
        />
      </Field>

      <Button type="submit" variant="primary" loading={busy} icon={<LogIn />} style={{ width: "100%", marginTop: 2 }}>
        立即登录
      </Button>

      <div className={s.formFooter}>
        {onSwitchToRegister ? (
          <button type="button" className={s.subtleLink} onClick={onSwitchToRegister}>
            还没有账号？去注册
          </button>
        ) : (
          <span />
        )}
        {canSetupAdmin && (
          <button
            type="button"
            className={s.subtleLinkAccent}
            onClick={() => {
              setSetupAdminMode(true);
              setError("");
            }}
          >
            <KeyRound size={12} />
            首次设置管理员账号密码
          </button>
        )}
      </div>
    </form>
  );
}

/* ================================================================== 2. 注册 */
export function MachineRegisterForm({ onSuccess }: AuthFormProps) {
  const health = useSession((st) => st.health);
  const [machineId, setMachineId] = useState(() => health?.machineId || resolveClientMachineId());
  const [smsMode, setSmsMode] = useState(false);
  const [smsCode, setSmsCode] = useState("");
  const [sending, setSending] = useState(false);
  const [remaining, startCooldown] = useCooldown();
  const [verifyCode, setVerifyCode] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [phone, setPhone] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<Msg | null>(null);

  useEffect(() => {
    let alive = true;
    const { base } = resolveCurrentTarget();
    remoteJson<{ machineId?: string }>(base, "/api/v1/portal/machine-code/local", { method: "GET" })
      .then((res) => {
        if (alive && res?.machineId) {
          setMachineId(String(res.machineId).trim().toUpperCase());
        }
      })
      .catch(() => {
        if (alive) {
          setMachineId((cur) => cur || health?.machineId || resolveClientMachineId());
        }
      });
    return () => {
      alive = false;
    };
  }, [health?.machineId]);

  const sendCode = async () => {
    if (sending || remaining || !phone.trim()) return;
    const { base } = resolveCurrentTarget();
    const cloud = base || (isLoopbackOrigin() ? DEFAULT_OFFICIAL_CLOUD_URL : "");
    setSending(true);
    setMsg(null);
    try {
      const result = await remoteJson<{cooldownSec?:number;devHint?:string}>(cloud, "/api/v1/portal/sms/send", {
        body: {phone:phone.trim(), scene:"register"}, fallbackError:"验证码发送失败"
      });
      startCooldown(result.cooldownSec || 60);
      toast.success(result.devHint || "验证码已发送，5 分钟内有效");
    } catch (err) {
      setMsg({tone:"danger", text:errMsg(err)});
    } finally { setSending(false); }
  };

  const handleCopyMachineId = async () => {
    const mid = machineId.trim() || resolveClientMachineId();
    await copyText(mid);
    toast.success("已复制本机码，请前往官网粘贴生成绑定码");
  };

  const handleOpenPortalVerify = () => {
    const mid = machineId.trim() || resolveClientMachineId();
    const { base } = resolveCurrentTarget();
    const portalBase = base || (isLoopbackOrigin() ? DEFAULT_OFFICIAL_CLOUD_URL : "");
    openWebPortalEntry(`/website/?machineId=${encodeURIComponent(mid)}#machine-verify`, portalBase);
  };

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    const { mode, base } = resolveCurrentTarget();
    const cleanCode = verifyCode.trim().toUpperCase();
    const cleanUser = username.trim();
    const mid = machineId.trim() || resolveClientMachineId();

    if (smsMode && (!phone.trim() || !/^[0-9]{6}$/.test(smsCode))) {
      setMsg({tone:"danger",text:"请输入手机号和六位短信验证码"});
      return;
    }
    if (!smsMode && !cleanCode) {
      setMsg({ tone: "danger", text: "请先前往官网匹配本机码并输入绑定验证码（HHV-...）" });
      return;
    }
    if (!cleanUser || !password) {
      setMsg({ tone: "danger", text: "请完整填写用户名与登录密码" });
      return;
    }
    if (password.length < 6) {
      setMsg({ tone: "danger", text: "登录密码长度不能少于 6 位" });
      return;
    }

    setBusy(true);
    setMsg(null);
    try {
      const targetCloud = base || (isLoopbackOrigin() ? DEFAULT_OFFICIAL_CLOUD_URL : "");
      const data = await remoteJson(targetCloud, smsMode ? "/api/v1/portal/auth/register" : "/api/v1/portal/auth/register-machine", {
        body: {
          username: cleanUser,
          password,
          displayName: displayName.trim(),
          phone: phone.trim(),
          ...(smsMode ? {smsCode} : {machineId: mid, verifyCode: cleanCode}),
        },
        machine: true,
        fallbackError: "注册失败",
      });
      let finalMode = mode;
      let finalBase = base;
      let finalData = data;
      if (mode === "local" && !base && targetCloud) {
        const provisioned = await provisionLocalFromCloudAuth(targetCloud, cleanUser, password, mid, data);
        if (provisioned) {
          finalData = provisioned;
          finalMode = "local";
          finalBase = "";
        } else {
          finalMode = "remote";
          finalBase = targetCloud;
        }
      }
      if (targetCloud) saveCloudSession(targetCloud, extractAuthToken(data));
      await completeAuthLogin(finalMode, finalBase, finalData);
      onSuccess?.();
      handlePostLoginAdminHint(false);
    } catch (err) {
      setMsg({ tone: "danger", text: errMsg(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className={s.stackSm} onSubmit={submit}>
      {msg && <Alert tone={msg.tone}>{msg.text}</Alert>}

      <Button type="button" variant="soft" disabled={busy || sending} onClick={() => {setSmsMode(!smsMode);setMsg(null);}}>
        {smsMode ? "改用官网绑定码注册" : "使用手机短信验证码注册"}
      </Button>
      {smsMode ? <>
        <Field label="手机号" required>
          <Input value={phone} onChange={e=>{setPhone(e.target.value);setSmsCode("");}} inputMode="tel" autoComplete="tel" disabled={sending} />
        </Field>
        <Field label="短信验证码" required>
          <Input value={smsCode} onChange={e=>setSmsCode(e.target.value.replace(/[^0-9]/g,"").slice(0,6))} autoComplete="one-time-code" inputMode="numeric" placeholder="6 位验证码" />
        </Field>
        <Button type="button" variant="soft" onClick={sendCode} loading={sending} disabled={!phone.trim() || !!remaining || busy}>
          {remaining ? remaining + " 秒后重发" : "获取验证码"}
        </Button>
      </> : <>
      <div className={s.machineBindCard}>
        <div className={s.machineBindHead}>
          <span className={s.machineBindLabel}>当前设备本机码</span>
          <div className={s.machineBindActions}>
            <Button type="button" size="sm" variant="ghost" icon={<Copy size={12} />} onClick={handleCopyMachineId}>
              复制本机码
            </Button>
            <Button type="button" size="sm" variant="soft" icon={<ExternalLink size={12} />} onClick={handleOpenPortalVerify}>
              去官网获取绑定码
            </Button>
          </div>
        </div>
        <div className={s.machineBindCode}>{machineId}</div>
      </div>

      <Field label="官网绑定验证码" required>
        <Input
          autoFocus
          value={verifyCode}
          onChange={(e) => setVerifyCode(e.target.value.toUpperCase())}
          placeholder="输入官网生成的 HHV-XXXX-XXXX"
          icon={<ShieldCheck />}
          mono
        />
      </Field>

      </>}
      <FormGrid cols={2}>
        <Field label="用户名" required>
          <Input
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="3~48 位字母/数字"
            icon={<User />}
            autoComplete="username"
          />
        </Field>
        <Field label="登录密码" required>
          <PasswordInput
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="至少 6 位"
            autoComplete="new-password"
          />
        </Field>
      </FormGrid>

      <FormGrid cols={2}>
        <Field label="昵称（可选）">
          <Input
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            placeholder="默认同用户名"
          />
        </Field>
        {!smsMode && <Field label="手机号（可选）">
          <Input
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
            placeholder="选填，便于找回"
            icon={<Smartphone />}
            inputMode="tel"
          />
        </Field>}
      </FormGrid>

      <Button type="submit" variant="primary" loading={busy} icon={<UserPlus />} style={{ width: "100%", marginTop: 2 }}>
        {smsMode ? "短信验证并注册登录" : "绑定本机并注册登录"}
      </Button>

      <div className={s.mutedNotice}>
        <Info size={13} />
        <span>官网与客户端使用同一账号</span>
      </div>
    </form>
  );
}

/* ================================================================== 3. 微信扫码登录（需同步绑定手机号） */
interface WxSession {
  modeTarget: "local" | "remote";
  base: string;
  state: string;
  mode: string;
  qrSvg: string;
  qrUrl: string;
  status: string;
  bindToken: string;
  nickname: string;
}
const WX_TERMINAL = new Set(["need_bind_phone", "expired", "authenticated", "error"]);

export function WechatLoginPanel({ onSuccess }: AuthFormProps) {
  const [wx, setWx] = useState<WxSession | null>(null);
  const [msg, setMsg] = useState<Msg | null>(null);
  const [generating, setGenerating] = useState(false);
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
          onSuccess?.();
          handlePostLoginAdminHint(false);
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
        setMsg({ tone: "info", text: "扫码成功，需同步绑定手机号完成登录" });
        return;
      }
      if (data.status === "expired") {
        setWx({ ...cur, status: "expired" });
        setMsg({ tone: "danger", text: "二维码已过期，请点击「刷新二维码」" });
        return;
      }
      if (data.status && data.status !== cur.status) setWx({ ...cur, status: data.status });
    } catch (e) {
      setWx((w) => (w ? { ...w, status: "error" } : w));
      setMsg({ tone: "danger", text: "扫码状态查询异常：" + errMsg(e) });
    }
  }, [onSuccess]);

  const polling = Boolean(wx && wx.state && !WX_TERMINAL.has(wx.status));
  useEffect(() => {
    if (!polling) return;
    const id = window.setInterval(() => {
      void pollOnce();
    }, 2000);
    return () => window.clearInterval(id);
  }, [polling, wx?.state, pollOnce]);

  const generate = useCallback(async () => {
    const { mode, base } = resolveCurrentTarget();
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
        status: data.status || "pending",
        bindToken: "",
        nickname: "",
      });
    } catch (e) {
      setMsg({ tone: "danger", text: errMsg(e) });
    } finally {
      setGenerating(false);
    }
  }, []);

  useEffect(() => {
    void generate();
  }, [generate]);

  if (wx && wx.status === "need_bind_phone") {
    return (
      <div className={s.stackSm}>
        <Alert tone="accent" title={`微信「${wx.nickname || "微信用户"}」已扫码`}>
          微信登录需绑定手机号，可先使用「注册绑定」完成注册。
        </Alert>
        <div className={s.formFooter}>
          <Button type="button" variant="ghost" size="sm" icon={<QrCode />} onClick={() => void generate()}>
            重新扫码
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className={s.stackSm}>
      {msg && <Alert tone={msg.tone}>{msg.text}</Alert>}
      <div className={s.qrWrap}>
        {wx && wx.qrSvg ? (
          <div className={s.qrBoxCompact}>
            <img alt="微信登录二维码" src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(wx.qrSvg)}`} />
          </div>
        ) : wx && wx.qrUrl ? (
          <div className={s.qrBoxCompact}>
            <img alt="微信登录二维码" src={wx.qrUrl} />
          </div>
        ) : (
          <div className={s.qrEmptyCompact}>
            {generating ? <Spinner size="lg" /> : <QrCode />}
            <span>{generating ? "正在生成微信二维码…" : "点击刷新微信登录码"}</span>
          </div>
        )}
        {polling && (
          <div className="hh-row hh-xs hh-muted">
            <Spinner /> 请使用手机微信扫一扫确认登录…
          </div>
        )}
        <Button
          type="button"
          size="sm"
          variant="secondary"
          icon={wx ? <RefreshCw /> : <ScanLine />}
          loading={generating}
          onClick={() => void generate()}
        >
          {wx ? "刷新二维码" : "生成微信登录码"}
        </Button>
      </div>
      <div className={s.mutedNotice}>
        <Info size={13} />
        <span>微信登录需同步绑定手机号（短信验证码核验待短信通道开通后自动生效）</span>
      </div>
    </div>
  );
}
