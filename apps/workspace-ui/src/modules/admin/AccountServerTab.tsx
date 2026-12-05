import { useEffect, useState } from "react";
import { Cloud, Globe, HardDrive, Lock, PlugZap, RefreshCw, ShieldCheck } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { apiBase, useConn } from "@/core/conn";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import {
  Alert,
  Badge,
  Button,
  Field,
  FormGrid,
  Input,
  KeyValue,
  Panel,
  PasswordInput,
  Select,
  Switch,
  toast,
} from "@/ui";
import type { AccountServerConfig } from "./types";
import s from "./admin.module.css";

interface Props {
  config: AccountServerConfig;
  runtimeMode: string;
  notifyBaseUrl: string;
  onRefresh: () => Promise<void>;
}

const MODE_OPTIONS = [
  { value: "builtin", label: "内置服务 (builtin · 默认)" },
  { value: "remote", label: "远程自研账号服务器 (remote)" },
  { value: "hybrid_fallback", label: "混合容灾 (hybrid_fallback · 断网租约)" },
];

export function AccountServerTab({ config, runtimeMode, notifyBaseUrl, onRefresh }: Props) {
  const conn = useConn();
  const health = useSession((st) => st.health);
  const openLogin = useUi((st) => st.openLogin);

  const [mode, setMode] = useState(config.mode || "builtin");
  const [serverUrl, setServerUrl] = useState(config.serverUrl || "");
  const [appId, setAppId] = useState(config.appId || "");
  const [appSecret, setAppSecret] = useState("");
  const [timeoutMs, setTimeoutMs] = useState(String(config.timeoutMs || 5000));
  const [acceptInbound, setAcceptInbound] = useState(config.acceptIncomingSignedRequests !== false);

  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [syncingLease, setSyncingLease] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    setMode(config.mode || "builtin");
    setServerUrl(config.serverUrl || "");
    setAppId(config.appId || "");
    setAppSecret("");
    setTimeoutMs(String(config.timeoutMs || 5000));
    setAcceptInbound(config.acceptIncomingSignedRequests !== false);
  }, [config]);

  const handleSave = async () => {
    setSaving(true);
    try {
      await api.post("/api/v1/admin/account-server/config", {
        mode,
        serverUrl: serverUrl.trim(),
        appId: appId.trim(),
        appSecret: appSecret.trim(),
        timeoutMs: parseInt(timeoutMs, 10) || 5000,
        acceptIncomingSignedRequests: acceptInbound,
      });
      toast.success("外部账号管理服务器配置已加密保存");
      setAppSecret("");
      await useSession.getState().refreshLicense({ silent: true });
      await onRefresh();
    } catch (e) {
      toast.error(`保存失败：${errMsg(e)}`);
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await api.post<{ latencyMs?: number; handshake?: { freeRemaining?: number } }>(
        "/api/v1/admin/account-server/test",
        {
          serverUrl: serverUrl.trim(),
          appId: appId.trim(),
          appSecret: appSecret.trim(),
          timeoutMs: parseInt(timeoutMs, 10) || 5000,
        },
        { skipLicensePrompt: true }
      );
      const msg = `双向 HMAC-SHA256 验签握手成功，往返延迟 ${res?.latencyMs ?? "-"} ms，远端返回免费余量 ${res?.handshake?.freeRemaining ?? "-"}`;
      setTestResult({ ok: true, text: msg });
      toast.success(msg);
      await onRefresh();
    } catch (e) {
      const msg = `联调失败：${errMsg(e)}`;
      setTestResult({ ok: false, text: msg });
      toast.error(msg);
    } finally {
      setTesting(false);
    }
  };

  const handleSyncLease = async () => {
    setSyncingLease(true);
    try {
      const res = await useSession.getState().syncCloudLease({ silent: false });
      if (res?.lease) {
        toast.success("已从云端签发并缓存本机离线租约");
      } else {
        toast.info("当前模式未签发新的离线租约");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSyncingLease(false);
    }
  };

  const isServer = runtimeMode === "server" || health?.mode === "server";
  const isRemoteConn = conn.mode === "remote" || isServer;

  return (
    <div className={s.stack}>
      <Panel
        title="云端双模与本机运行状态"
        subtitle="本机微内核支持离线运行；连接云端服务器后自动启用多租户协作与离线租约同步"
        icon={isRemoteConn ? <Cloud /> : <HardDrive />}
        actions={
          <div className="hh-row-wrap">
            {isRemoteConn && (
              <Button size="sm" icon={<RefreshCw />} loading={syncingLease} onClick={handleSyncLease}>
                同步离线租约
              </Button>
            )}
            <Button size="sm" onClick={() => openLogin()}>
              切换连接模式 / 账号
            </Button>
          </div>
        }
      >
        <KeyValue
          items={[
            [
              "当前引擎形态",
              <Badge key="m" tone={isServer ? "info" : "success"} dot>
                {isServer ? "云端多租户服务器 (server)" : "本机微内核 (local · 离线可用)"}
              </Badge>,
            ],
            ["客户端连接目标", <code key="u" className="hh-selectable">{apiBase() || location.origin}</code>],
            ["支付回调根地址", <code key="n" className="hh-selectable">{notifyBaseUrl || "—"}</code>],
            ["运行内核", <code key="v">{isServer ? "云端服务内核" : "本机微内核"}</code>],
            [
              "账号核验模式",
              <Badge key="am" tone={config.mode === "builtin" ? "neutral" : "accent"}>
                {config.mode || "builtin"}
              </Badge>,
            ],
          ]}
        />
      </Panel>

      <Panel
        title="外部账号管理服务器对接设置"
        subtitle="标准双向 HMAC-SHA256 协议 · App Secret 采用 AES-256-GCM 加密持久化，绝不明文回显"
        icon={<Globe />}
      >
        <FormGrid cols={3}>
          <Field label="核验运行模式">
            <Select options={MODE_OPTIONS} value={mode} onChange={(e) => setMode(e.target.value)} />
          </Field>
          <Field label="外部账号服务器地址 (Server URL)">
            <Input
              value={serverUrl}
              onChange={(e) => setServerUrl(e.target.value)}
              placeholder="例如 https://auth.example.com"
            />
          </Field>
          <Field label="请求超时 (ms)">
            <Input
              type="number"
              min={500}
              max={30000}
              value={timeoutMs}
              onChange={(e) => setTimeoutMs(e.target.value)}
            />
          </Field>
        </FormGrid>

        <div style={{ marginTop: 14 }}>
          <FormGrid cols={2}>
            <Field label="App ID (X-Huahua-App-Id)">
              <Input
                value={appId}
                onChange={(e) => setAppId(e.target.value)}
                placeholder="例如 hh_studio_app_01"
              />
            </Field>
            <Field
              label={
                <span className="hh-row-wrap hh-gap-1">
                  <span>App Secret</span>
                  {config.hasAppSecret && (
                    <Badge tone="success" icon={<Lock />}>
                      已加密保存 ({config.appSecretMasked || "******"})
                    </Badge>
                  )}
                </span>
              }
              hint={config.hasAppSecret ? "留空保持原密钥不变，输入新值则轮换密钥" : "输入与外部账号服约定的 HMAC-SHA256 密钥"}
            >
              <PasswordInput
                mono
                value={appSecret}
                onChange={(e) => setAppSecret(e.target.value)}
                placeholder={config.hasAppSecret ? "留空保持原密钥不变" : "请输入 HMAC-SHA256 App Secret"}
              />
            </Field>
          </FormGrid>
        </div>

        <div className="hh-between hh-row-wrap" style={{ marginTop: 14 }}>
          <Switch
            checked={acceptInbound}
            onChange={setAcceptInbound}
            label="允许本节点接收外部签名请求 (acceptIncomingSignedRequests)"
          />
          <div className="hh-row-wrap">
            <Button icon={<PlugZap />} loading={testing} onClick={handleTest}>
              一键握手联调测试
            </Button>
            <Button variant="primary" icon={<ShieldCheck />} loading={saving} onClick={handleSave}>
              加密保存外部账号服配置
            </Button>
          </div>
        </div>

        {testResult ? (
          <Alert
            tone={testResult.ok ? "success" : "danger"}
            title={testResult.ok ? "握手联调通过" : "握手联调失败"}
            style={{ marginTop: 14 }}
          >
            {testResult.text}
          </Alert>
        ) : config.lastSyncAt ? (
          <Alert
            tone={config.lastSyncOk ? "success" : "warning"}
            title="最近同步状态"
            style={{ marginTop: 14 }}
          >
            最近同步：{config.lastSyncAt}（{config.lastSyncOk ? "成功" : config.lastSyncError || "异常"}）
          </Alert>
        ) : null}
      </Panel>
    </div>
  );
}
