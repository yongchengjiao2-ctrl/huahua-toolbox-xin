/* 登录与注册：旧版「邮箱验证码」「Google 登录」两张卡（openCfgModal / saveCfgModal）+ 防刷设置（saveAntiBotConfig）。
 * 密钥字段只写不回显，留空不修改（与旧版相同） */
import { useCallback, useEffect, useState } from "react";
import { Bot, KeyRound, Mail, Save, ShieldCheck } from "lucide-react";
import { Button, Card, Checkbox, Chip, Dialog, Input, Select, Textarea, useToast } from "@hh/ui";
import { request } from "@/api/client";
import { useApp } from "@/store/app";

interface MailCfg {
  configured: boolean;
  host: string;
  sender: string;
}
interface Google {
  clientId: string;
  configured: boolean;
  enabled: boolean;
  hasSecret: boolean;
  redirectUri: string;
  effectiveRedirectUri?: string;
}

export function LoginSettings() {
  const toast = useToast();
  const loadBadges = useApp((s) => s.loadBadges);
  const [mail, setMail] = useState<MailCfg | null>(null);
  const [google, setGoogle] = useState<Google | null>(null);
  const [err, setErr] = useState("");
  const [modal, setModal] = useState<"" | "mail" | "google">("");
  const load = useCallback(async () => {
    try {
      const [oauth, m] = await Promise.all([request<{ google?: Google }>("/api/v1/portal/admin/oauth-config").catch(() => ({}) as { google?: Google }), request<MailCfg>("/api/v1/portal/admin/email-config")]);
      setMail(m);
      setGoogle(oauth.google || null);
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  const state = (s: "on" | "off" | "none") =>
    ({ on: <Chip tone="success" dot>已启用</Chip>, off: <Chip tone="warning" dot>已配置 · 未启用</Chip>, none: <Chip dot>未配置</Chip> })[s];
  const gs: "on" | "off" | "none" = google?.configured ? (google.enabled ? "on" : "off") : "none";
  const saved = () => {
    toast.show({ tone: "success", title: "已保存" });
    setModal("");
    load();
    loadBadges();
  };
  return (
    <>
      <div className="u6-cfgcards">
        <Card padding="md" title="邮箱验证码" icon={<Mail />} subtitle={mail?.configured ? `发件邮箱 ${mail.sender}` : "注册与找回密码需要邮箱验证码，未配置时用户无法注册"} actions={mail && state(mail.configured ? "on" : "none")}>
          {err && <p className="adm-error">读取失败：{err}</p>}
          <Button variant="secondary" onClick={() => setModal("mail")} disabled={!mail}>
            {mail?.configured ? "修改" : "去配置"}
          </Button>
        </Card>
        <Card padding="md" title="Google 登录" icon={<KeyRound />} subtitle={google?.clientId ? `Client ID ${google.clientId}` : "需要启用 OAuth，且用户必须有已验证的邮箱"} actions={state(gs)}>
          <Button variant="secondary" onClick={() => setModal("google")}>
            {gs === "none" ? "去配置" : "修改"}
          </Button>
        </Card>
      </div>
      {modal === "mail" && mail && <MailDialog mail={mail} onClose={() => setModal("")} onSaved={saved} />}
      {modal === "google" && <GoogleDialog g={google} onClose={() => setModal("")} onSaved={saved} />}
      <AntiBot />
    </>
  );
}

function MailDialog({ mail, onClose, onSaved }: { mail: MailCfg; onClose: () => void; onSaved: () => void }) {
  const [host, setHost] = useState(mail.host || "smtp.qq.com");
  const [sender, setSender] = useState(mail.sender || "");
  const [password, setPassword] = useState("");
  const [hint, setHint] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await request("/api/v1/portal/admin/email-config", { method: "PUT", json: { host, sender: sender.trim(), password } });
      onSaved();
    } catch (e) {
      setHint((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={onClose}
      title="邮箱验证码"
      description="请先在发件邮箱开通 SMTP。连接使用 SSL 465 端口，保存前会验证发件账号。"
      footer={
        <>
          {hint && <span className="adm-error u6-grow">{hint}</span>}
          <Button variant="ghost" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={busy} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      <label className="u6-field">
        <span>发件服务</span>
        <Select
          value={host}
          onChange={setHost}
          options={[
            { value: "smtp.qq.com", label: "QQ 邮箱" },
            { value: "smtp.exmail.qq.com", label: "腾讯企业邮箱" },
          ]}
        />
      </label>
      <label className="u6-field">
        <span>发件邮箱</span>
        <Input value={sender} placeholder="name@qq.com" onChange={(e) => setSender(e.target.value)} />
      </label>
      <label className="u6-field">
        <span>SMTP 授权码</span>
        <Input type="password" autoComplete="new-password" value={password} placeholder={mail.configured ? "同一邮箱留空保留原授权码" : "请勿填写邮箱登录密码"} onChange={(e) => setPassword(e.target.value)} />
      </label>
    </Dialog>
  );
}

function GoogleDialog({ g, onClose, onSaved }: { g: Google | null; onClose: () => void; onSaved: () => void }) {
  // 与旧版相同：已启用或尚未配置时默认勾选
  const [enabled, setEnabled] = useState(!!g?.enabled || !g?.configured);
  const [clientId, setClientId] = useState(g?.clientId || "");
  const [secret, setSecret] = useState("");
  const [redirect, setRedirect] = useState(g?.redirectUri || "");
  const [hint, setHint] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    const google: Record<string, unknown> = { enabled, clientId: clientId.trim(), redirectUri: redirect.trim() };
    if (secret.trim()) google.clientSecret = secret.trim();
    try {
      await request("/api/v1/portal/admin/oauth-config", { method: "PUT", json: { google } });
      onSaved();
    } catch (e) {
      setHint((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onClose={onClose}
      title="Google 登录"
      footer={
        <>
          {hint && <span className="adm-error u6-grow">{hint}</span>}
          <Button variant="ghost" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={busy} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      <Checkbox checked={enabled} onChange={setEnabled} label="启用" />
      <label className="u6-field u6-mt">
        <span>Client ID</span>
        <Input value={clientId} placeholder="xxx.apps.googleusercontent.com" onChange={(e) => setClientId(e.target.value)} />
      </label>
      <label className="u6-field">
        <span>Client Secret</span>
        <Input type="password" autoComplete="new-password" value={secret} placeholder={g?.hasSecret ? "已保存，留空不修改" : ""} onChange={(e) => setSecret(e.target.value)} />
      </label>
      <label className="u6-field">
        <span>回调地址（可空）</span>
        <Input value={redirect} placeholder={g?.effectiveRedirectUri || ""} onChange={(e) => setRedirect(e.target.value)} />
      </label>
    </Dialog>
  );
}

interface AB {
  enabled: boolean;
  provider: string;
  siteKey: string;
  autoFlagBotThreshold: number;
  requireOnRegister: boolean;
  requireOnLogin: boolean;
  requireOnDownload: boolean;
  blockFlaggedBots: boolean;
  ipWhitelist: string[];
  ipBlacklist: string[];
}
function AntiBot() {
  const toast = useToast();
  const [ab, setAb] = useState<(Omit<AB, "ipWhitelist" | "ipBlacklist" | "autoFlagBotThreshold"> & { white: string; black: string; threshold: string }) | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    request<{ config?: AB }>("/api/v1/site-admin/antibot/config")
      .then(({ config: c }) => {
        if (!c) return setErr("服务端没有返回防刷配置");
        setAb({
          enabled: !!c.enabled,
          provider: c.provider || "builtin_challenge",
          siteKey: c.siteKey || "",
          threshold: String(c.autoFlagBotThreshold || 5),
          requireOnRegister: !!c.requireOnRegister,
          requireOnLogin: !!c.requireOnLogin,
          requireOnDownload: !!c.requireOnDownload,
          blockFlaggedBots: !!c.blockFlaggedBots,
          white: (c.ipWhitelist || []).join("\n"),
          black: (c.ipBlacklist || []).join("\n"),
        });
      })
      .catch((e) => setErr((e as Error).message));
  }, []);
  const save = async () => {
    if (!ab) return;
    const split = (raw: string) => raw.split(/[\n,]+/).map((s) => s.trim()).filter(Boolean);
    setBusy(true);
    try {
      // 请求体字段与顺序与旧版 saveAntiBotConfig 相同
      await request("/api/v1/site-admin/antibot/config", {
        method: "PUT",
        json: {
          enabled: ab.enabled,
          provider: ab.provider,
          siteKey: ab.siteKey.trim(),
          autoFlagBotThreshold: Math.max(2, Number(ab.threshold || 5)),
          requireOnRegister: ab.requireOnRegister,
          requireOnLogin: ab.requireOnLogin,
          requireOnDownload: ab.requireOnDownload,
          blockFlaggedBots: ab.blockFlaggedBots,
          ipWhitelist: split(ab.white),
          ipBlacklist: split(ab.black),
        },
      });
      toast.show({ tone: "success", title: "已保存" });
    } catch (e) {
      toast.show({ tone: "danger", title: "保存失败", description: (e as Error).message });
    } finally {
      setBusy(false);
    }
  };
  const flag = (k: "enabled" | "requireOnRegister" | "requireOnLogin" | "requireOnDownload" | "blockFlaggedBots", label: string) => <Checkbox checked={ab![k]} onChange={(v) => setAb({ ...ab!, [k]: v })} label={label} />;
  return (
    <Card
      padding="md"
      title="防刷设置"
      icon={<ShieldCheck />}
      subtitle="注册、登录、下载时的人机验证与 IP 黑白名单"
      actions={
        <Button variant="primary" icon={<Save />} onClick={save} loading={busy} disabled={!ab}>
          保存
        </Button>
      }
    >
      {err ? (
        <p className="adm-error">读取失败：{err}</p>
      ) : !ab ? (
        <p className="hh-muted">正在读取…</p>
      ) : (
        <>
          <div className="u6-form3">
            <label className="u6-field">
              <span>验证方式</span>
              <Select
                value={ab.provider}
                onChange={(v) => setAb({ ...ab, provider: v })}
                options={[
                  { value: "builtin_challenge", label: "内置验证（推荐）" },
                  { value: "cloudflare_turnstile", label: "Cloudflare Turnstile" },
                  { value: "recaptcha_v3", label: "Google reCAPTCHA v3" },
                ]}
              />
            </label>
            <label className="u6-field">
              <span>连续失败几次标记</span>
              <Input type="number" min={2} max={50} value={ab.threshold} onChange={(e) => setAb({ ...ab, threshold: e.target.value })} />
            </label>
            <label className="u6-field">
              <span>SiteKey（内置不用填）</span>
              <Input value={ab.siteKey} onChange={(e) => setAb({ ...ab, siteKey: e.target.value })} />
            </label>
          </div>
          <div className="u6-row">
            {flag("enabled", "启用")}
            {flag("requireOnRegister", "注册")}
            {flag("requireOnLogin", "登录")}
            {flag("requireOnDownload", "下载")}
            {flag("blockFlaggedBots", "拦截可疑账号")}
          </div>
          <div className="u6-form2 u6-mt">
            <label className="u6-field">
              <span>IP 白名单（换行或逗号分隔）</span>
              <Textarea rows={2} value={ab.white} onChange={(e) => setAb({ ...ab, white: e.target.value })} />
            </label>
            <label className="u6-field">
              <span>IP 黑名单（换行或逗号分隔）</span>
              <Textarea rows={2} value={ab.black} onChange={(e) => setAb({ ...ab, black: e.target.value })} />
            </label>
          </div>
          <p className="hh-muted">
            <Bot className="u6-ico" /> 内置验证不需要第三方账号；换成 Turnstile 或 reCAPTCHA 时请同时在服务端配置对应密钥。
          </p>
        </>
      )}
    </Card>
  );
}
