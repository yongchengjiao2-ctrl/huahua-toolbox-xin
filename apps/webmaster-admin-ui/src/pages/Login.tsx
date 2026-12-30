import { useState, type FormEvent } from "react";
import { LogIn, ShieldAlert } from "lucide-react";
import { Button, Card, EmptyState, Field, Input, Logo } from "@hh/ui";
import { session } from "@/api/client";
import { useAuth } from "@/store/auth";

/** 登录：与旧版 doGateLogin 相同的接口和存储；登录后旧版也直接可用 */
export function Login() {
  const { status, message, login, logout, user } = useAuth();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [apiBase, setApiBase] = useState(session.apiBase);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) return setError("请输入管理员账号与密码");
    setBusy(true);
    setError("");
    try {
      await login(username.trim(), password, apiBase.trim());
    } catch (err) {
      setError((err as Error).message || "登录失败，请确认管理员账号与密码");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="adm-login">
      <Card className="adm-login__card" padding="md">
        <Logo size={40} name="花花站长后台" subtitle="使用已授权的后台账号登录" />
        {status === "checking" ? (
          <p className="adm-login__hint">正在核对登录状态…</p>
        ) : status === "scoped" ? (
          <EmptyState
            icon={<ShieldAlert />}
            tone="warning"
            title={`${user?.displayName || user?.username || "此账号"} 是后台岗位账号`}
            reason="该账号没有当前页面的权限，请联系站长分配权限或切换账号。"
            actions={
              <>
                <Button variant="ghost" onClick={() => logout()}>
                  换个账号
                </Button>
              </>
            }
          />
        ) : (
          <form className="adm-login__form" onSubmit={submit}>
            <Field label="管理员账号" required>
              <Input value={username} onChange={(e) => setUsername(e.target.value)} placeholder="admin" autoComplete="username" autoFocus />
            </Field>
            <Field label="密码" required>
              <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
            </Field>
            <details className="adm-login__more">
              <summary>服务器地址（默认当前站点）</summary>
              <Field label="服务器地址" extra="选填" hint="留空即连接当前站点">
                <Input value={apiBase} onChange={(e) => setApiBase(e.target.value)} placeholder="https://…" type="url" />
              </Field>
            </details>
            {(error || message) && (
              <p className="adm-login__error" role="alert">
                {error || message}
              </p>
            )}
            <Button type="submit" variant="primary" size="lg" block loading={busy} icon={<LogIn />}>
              登录
            </Button>
          </form>
        )}
      </Card>
    </div>
  );
}
