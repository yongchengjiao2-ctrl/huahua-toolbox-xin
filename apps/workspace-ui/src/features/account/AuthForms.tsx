import { useEffect, useState, type FormEvent } from "react";
import {
  KeyRound,
  LogIn,
  ShieldCheck,
  User,
} from "lucide-react";
import { ApiError, errMsg } from "@/core/api";
import { apiBase, DEFAULT_OFFICIAL_CLOUD_URL, resolveClientMachineId, STORAGE_CLOUD_LEASE_KEY, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { Alert, Button, Checkbox, Field, Input, PasswordInput, toast } from "@/ui";
import { loadSavedLogin, saveLogin } from "@/core/desktop";
import { completeAuthLogin, extractAuthToken, remoteJson } from "./portal";
import { saveCloudSession } from "./singleDevice";
import s from "./account.module.css";

export interface AuthFormProps {
  /** 便捷切换至注册绑定页签 */
  onSwitchToRegister?: () => void;
  /** 登录成功回调（如用于关闭弹窗） */
  onSuccess?: () => void;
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
export function PasswordForm({ onSuccess }: AuthFormProps) {
  const canSetupAdmin = false;

  const [setupAdminMode, setSetupAdminMode] = useState(false);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [rememberPassword, setRememberPassword] = useState(false);

  useEffect(() => {
    let alive = true;
    void loadSavedLogin().then((saved) => {
      if (!alive) return;
      if (saved.account) setUsername((cur) => cur || saved.account);
      if (saved.rememberPassword && saved.password) {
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

  const submitLogin = async (e?: FormEvent) => {
    e?.preventDefault();
    const { mode, base } = resolveCurrentTarget();
    const account = username.trim();
    if (!account || !password) {
      setError("请填写用户名或邮箱以及密码");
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
      await completeAuthLogin(finalMode, finalBase, data);
      if (!cloudClaimed && finalMode === "local" && isLoopbackOrigin() && DEFAULT_OFFICIAL_CLOUD_URL) {
        // 本机账号登录后同步在官网登记本机为在线主机（一次只允许一台主机在线）；官网不可达时不影响本机使用
        void loginAgainstBase(DEFAULT_OFFICIAL_CLOUD_URL, account, password, machineId)
          .then((cd) => saveCloudSession(DEFAULT_OFFICIAL_CLOUD_URL, extractAuthToken(cd), cd?.user))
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
      <Field label="用户名 / 邮箱" required>
        <Input
          autoFocus
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="用户名或邮箱"
          icon={<User />}
          autoComplete="username"
        />
      </Field>
      <Field label="登录密码" required error={error || undefined}>
        <PasswordInput
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="登录密码"
          autoComplete="current-password"
        />
      </Field>
      <Checkbox label="记住密码" checked={rememberPassword} onChange={setRememberPassword} />

      <Button type="submit" variant="primary" loading={busy} icon={<LogIn />} style={{ width: "100%", marginTop: 2 }}>
        立即登录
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
