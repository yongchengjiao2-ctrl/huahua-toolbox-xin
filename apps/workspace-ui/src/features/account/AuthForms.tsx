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
import { Alert, Button, Checkbox, Field, FormGrid, Input, PasswordInput, Spinner, toast } from "@/ui";
import { loadSavedLogin, openExternalUrl, postDesktopShellMessage, saveLogin } from "@/core/desktop";
import { loginAgainstBase, completeAuthLogin, extractAuthToken, openRegisterPage, openResetPage, openWebPortalEntry, remoteJson } from "./portal";
import { clearCloudSession, saveCloudSession, connectDesktopChat } from "./singleDevice";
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

/** 把官网的会员租约导入本机，离线也能按会员权益使用。 */
async function syncCloudLease(cloudBase: string, cloudToken: string) {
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

  if (cloudToken) await syncCloudLease(cloudBase, cloudToken);

  return localData;
}

function handlePostLoginAdminHint(_forceOpenAdmin = false) {
  // 站长后台独立部署于单独的 /admin/ 管理地址，不在用户客户端内提示或暴露入口
}

/* ================================================================== 1. 账号登录 */
export function PasswordForm({ onSuccess }: AuthFormProps) {
  const canSetupAdmin = false;

  const [setupAdminMode, setSetupAdminMode] = useState(false);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [rememberPassword, setRememberPassword] = useState(false);
  const [forgotOpen, setForgotOpen] = useState(false);
  const [forgotBusy, setForgotBusy] = useState(false);
  const [forgotError, setForgotError] = useState("");
  /** 自动填入的旧密码；被拒一次后就不再留着反复试 */
  const savedPassword = useRef("");
  const passwordRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let alive = true;
    void loadSavedLogin().then((saved) => {
      if (!alive) return;
      if (saved.account) setUsername((cur) => cur || saved.account);
      if (saved.rememberPassword && saved.password) {
        savedPassword.current = saved.password;
        setPassword((cur) => cur || saved.password);
        setRememberPassword(true);
      }
    });
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    if (!canSetupAdmin && setupAdminMode) {
      setSetupAdminMode(false);
    }
  }, [canSetupAdmin, setupAdminMode]);

  // 本机内核上登录的可能是本机账号，也可能是云端账号，先说清楚再让用户去官网；直连云端时直接打开
  const desktopLocal = resolveCurrentTarget().mode === "local" && isLoopbackOrigin();
  const openReset = async () => {
    setForgotBusy(true);
    setForgotError("");
    setForgotError(await openResetPage());
    setForgotBusy(false);
  };

  const submitLogin = async (e?: FormEvent) => {
    e?.preventDefault();
    const { mode, base } = resolveCurrentTarget();
    const account = username.trim();
    if (!account || !password) {
      setError("请填写邮箱或用户名以及密码");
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
          saveCloudSession(base, extractAuthToken(data), data?.user);
          cloudClaimed = true;
        }
      } catch (localErr) {
        const status = localErr instanceof ApiError ? localErr.status : 0;
        if (mode === "local" && !base && isLoopbackOrigin() && DEFAULT_OFFICIAL_CLOUD_URL && (status === 401 || status === 404 || status === 400)) {
          const cloudData = await loginAgainstBase(DEFAULT_OFFICIAL_CLOUD_URL, account, password, machineId);
          saveCloudSession(DEFAULT_OFFICIAL_CLOUD_URL, extractAuthToken(cloudData), cloudData?.user);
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

      saveLogin(account, password, rememberPassword);
      if (!cloudClaimed && finalMode === "local") clearCloudSession();
      await completeAuthLogin(finalMode, finalBase, data);
      if (!cloudClaimed && finalMode === "local" && isLoopbackOrigin()) {
        void connectDesktopChat(account, password);
      }
      onSuccess?.();
      handlePostLoginAdminHint(false);
    } catch (err) {
      const code = err instanceof ApiError ? err.errorCode : "";
      if (code === "ACCOUNT_MACHINE_BOUND" || code === "MACHINE_FROZEN") {
        toast.error(`${errMsg(err)}（${code}）`, { title: "设备受限" });
      }
      const rejected = err instanceof ApiError && err.status === 401;
      if (rejected && password === savedPassword.current) {
        savedPassword.current = "";
        saveLogin(account, "", false);
        setPassword("");
        setError("记住的密码不对，可能已经修改过，请重新输入新密码。");
        passwordRef.current?.focus();
      } else if (rejected) {
        setError("账号或密码不对。如果刚改过或重置过密码，请输入新密码。");
      } else if (err instanceof TypeError) {
        setError("连接不上登录服务器，请检查网络后重试。");
      } else {
        setError(errMsg(err));
      }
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
      <Field label="邮箱或用户名" required>
        <Input
          autoFocus
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="请输入邮箱或用户名"
          aria-label="邮箱或用户名"
          icon={<User />}
          autoComplete="username"
        />
      </Field>
      <div className={s.passwordField}>
        <Field label="登录密码" required error={error ? <span role="alert">{error}</span> : undefined}>
          <PasswordInput
            ref={passwordRef}
            aria-label="登录密码"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="请输入密码"
            autoComplete="current-password"
          />
        </Field>
        <button
          type="button"
          className={s.forgotLink}
          aria-expanded={desktopLocal ? forgotOpen : undefined}
          disabled={forgotBusy}
          onClick={() => (desktopLocal ? setForgotOpen((v) => !v) : void openReset())}
        >
          忘记密码？
        </button>
      </div>
      {desktopLocal && forgotOpen && (
        <div className={s.forgotBox}>
          <p>
            <b>云端账号</b>（绑定过邮箱）：到官网用邮箱验证码重置，再回这里用新密码登录。
          </p>
          <Button type="button" size="sm" variant="secondary" icon={<ExternalLink />} loading={forgotBusy} onClick={() => void openReset()}>
            打开官网找回
          </Button>
          <p>
            <b>本机账号</b>：只保存在这台电脑上，没有邮箱，不能用邮件找回。
          </p>
        </div>
      )}
      {forgotError && <Alert tone="danger">{forgotError}</Alert>}
      <Checkbox label="记住密码" checked={rememberPassword} onChange={setRememberPassword} />

      <Button type="submit" variant="primary" loading={busy} style={{ width: "100%", marginTop: 2 }}>
        登录
      </Button>

      {canSetupAdmin && (
        <div className={s.formFooter}>
          <span />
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
        </div>
      )}
    </form>
  );
}

/* ================================================================== 2. 注册 */
export function MachineRegisterForm({ onSuccess }: AuthFormProps) {
  const health = useSession((st) => st.health);
  const [machineId, setMachineId] = useState(() => health?.machineId || resolveClientMachineId());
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

    if (!cleanCode) {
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
      const data = await remoteJson(targetCloud, "/api/v1/portal/auth/register-machine", {
        body: {
          username: cleanUser,
          password,
          displayName: displayName.trim(),
          phone: phone.trim(),
          machineId: mid,
          verifyCode: cleanCode,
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
      if (targetCloud) saveCloudSession(targetCloud, extractAuthToken(data), data?.user);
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

      {/* 本机码展示与一键跳转官网获取绑定码 */}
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
        <Field label="手机号（可选）">
          <Input
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
            placeholder="选填，便于找回"
            icon={<Smartphone />}
            inputMode="tel"
          />
        </Field>
      </FormGrid>

      <Button type="submit" variant="primary" loading={busy} icon={<UserPlus />} style={{ width: "100%", marginTop: 2 }}>
        绑定本机并注册登录
      </Button>

      <div className={s.mutedNotice}>
        <Info size={13} />
        <span>短信验证码业务暂未开通，请使用官网注册</span>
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
        <Alert tone="accent" title={`微信「${wx.nickname || "微信用户"}」还没有注册花花账号`}>
          先用这个微信注册一下（会绑定手机号），注册完回来扫码就能登录。
        </Alert>
        <div className={s.formFooter}>
          <Button type="button" variant="ghost" size="sm" icon={<QrCode />} onClick={() => void generate()}>
            重新扫码
          </Button>
          <Button type="button" variant="primary" size="sm" icon={<ExternalLink />} onClick={openRegisterPage}>
            去注册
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
            <Spinner /> 打开手机微信扫一扫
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
    </div>
  );
}

/* ================================================================== Google 登录 */

function randomHex(bytes: number): string {
  const a = new Uint8Array(bytes);
  crypto.getRandomValues(a);
  return Array.from(a, (b) => b.toString(16).padStart(2, "0")).join("");
}

const GOOGLE_POLL_MS = 1500;
const GOOGLE_TIMEOUT_MS = 10 * 60 * 1000;

/** Google 登录在系统浏览器里完成（Google 不允许内嵌窗口登录），客户端轮询官网取回结果。 */
export function GoogleLoginButton({ onSuccess, onError }: AuthFormProps & { onError?: (msg: string) => void }) {
  const [waiting, setWaiting] = useState(false);
  const cancelled = useRef(false);

  useEffect(
    () => () => {
      cancelled.current = true;
    },
    []
  );

  const start = async () => {
    const { mode, base } = resolveCurrentTarget();
    const desktopLocal = mode === "local" && isLoopbackOrigin();
    const cloud = (desktopLocal ? DEFAULT_OFFICIAL_CLOUD_URL : base || location.origin).replace(/\/+$/, "");
    const key = randomHex(24);
    const mid = resolveClientMachineId();
    const url =
      `${cloud}/api/v1/portal/auth/google/start?mode=desktop&pollKey=${key}&returnTo=${encodeURIComponent("/website/")}` +
      (mid ? `&machineId=${encodeURIComponent(mid)}` : "");
    cancelled.current = false;
    setWaiting(true);
    onError?.("");
    // 先确认官网服务器支持桌面端 Google 登录，旧版服务器会把登录留在网页里，桌面端永远等不到
    const support = await probeDesktopGoogle(cloud);
    if (support !== "ok") {
      setWaiting(false);
      onError?.(support === "offline" ? "连接不上官网服务器，请检查网络后重试" : DESKTOP_GOOGLE_UNSUPPORTED);
      return;
    }
    openExternalUrl(url);

    const deadline = Date.now() + GOOGLE_TIMEOUT_MS;
    try {
      while (!cancelled.current && Date.now() < deadline) {
        await new Promise((r) => setTimeout(r, GOOGLE_POLL_MS));
        if (cancelled.current) return;
        let poll: any;
        try {
          const res = await fetch(`${cloud}/api/v1/portal/auth/oauth/poll?key=${key}`, { cache: "no-store" });
          if (res.status === 404) throw new Error(DESKTOP_GOOGLE_UNSUPPORTED);
          poll = await res.json();
        } catch (e) {
          if (e instanceof Error && e.message === DESKTOP_GOOGLE_UNSUPPORTED) throw e;
          continue; // 网络抖动时继续等
        }
        if (!poll || typeof poll.status !== "string") throw new Error(DESKTOP_GOOGLE_UNSUPPORTED);
        if (poll.status === "pending") continue;
        // 浏览器里登录完了：把花花工具箱窗口带回最前
        postDesktopShellMessage({ type: "activate_main_window" });
        if (poll.status !== "ok" || !poll.code) throw new Error(poll.error || "Google 登录未完成");
        const cloudData = await remoteJson(cloud, "/api/v1/portal/auth/oauth/exchange", {
          body: { code: poll.code },
          fallbackError: "Google 登录票据已过期，请重新点击登录",
        });
        const cloudToken = extractAuthToken(cloudData);
        if (desktopLocal) {
          saveCloudSession(cloud, cloudToken, cloudData?.user);
          const localData = await remoteJson("", "/api/v1/auth/cloud-bridge", {
            body: { cloudBase: cloud, cloudToken },
            machine: true,
            fallbackError: "本机登录失败",
          });
          if (cloudToken) await syncCloudLease(cloud, cloudToken);
          await completeAuthLogin("local", "", localData);
        } else {
          if (mode === "remote" && base) saveCloudSession(base, cloudToken, cloudData?.user);
          await completeAuthLogin(mode, base, cloudData);
        }
        onSuccess?.();
        return;
      }
      if (!cancelled.current) throw new Error("等待超时，请重新点击「使用 Google 登录」");
    } catch (e) {
      onError?.(errMsg(e));
    } finally {
      if (!cancelled.current) setWaiting(false);
    }
  };

  return (
    <div className={s.googleBlock}>
      <button type="button" className={s.googleBtn} onClick={() => void start()} disabled={waiting}>
        {waiting ? <Spinner /> : <GoogleG />}
        <span>{waiting ? "请在浏览器中完成 Google 登录…" : "使用 Google 登录"}</span>
      </button>
      {waiting ? (
        <button
          type="button"
          className={s.googleNoteBtn}
          onClick={() => {
            cancelled.current = true;
            setWaiting(false);
          }}
        >
          取消
        </button>
      ) : (
        <div className={s.googleNote}>首次登录自动创建账号，无需单独注册</div>
      )}
    </div>
  );
}

const DESKTOP_GOOGLE_UNSUPPORTED = "官网服务器还不支持桌面端 Google 登录（需要更新到 6.9.9），请先用账号密码登录";

/** 用一个随机键问一次登录结果：新版服务器回 pending，旧版服务器没有这个接口。 */
async function probeDesktopGoogle(cloud: string): Promise<"ok" | "unsupported" | "offline"> {
  try {
    const res = await fetch(`${cloud}/api/v1/portal/auth/oauth/poll?key=${randomHex(24)}`, { cache: "no-store" });
    if (!res.ok) return "unsupported";
    const data = await res.json().catch(() => null);
    return data && data.status === "pending" ? "ok" : "unsupported";
  } catch {
    return "offline";
  }
}

function GoogleG() {
  return (
    <svg width="18" height="18" viewBox="0 0 48 48" aria-hidden="true">
      <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z" />
      <path fill="#FF3D00" d="m6.3 14.7 6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
      <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-8l-6.5 5C9.5 39.6 16.2 44 24 44z" />
      <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z" />
    </svg>
  );
}
