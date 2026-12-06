import { useEffect, useState } from "react";
import { CheckCircle2, Globe, KeyRound, LogOut, RefreshCw, Unplug } from "lucide-react";
import { errMsg } from "@/core/api";
import { isInDesktopShell, onDesktopMessage, open831Browser } from "@/core/desktop";
import { navigate } from "@/core/router";
import { Badge, Button, Dialog, Field, Input, Select, Textarea, toast } from "@/ui";
import {
  DEFAULT_831_BASE_URL,
  DEFAULT_831_HOME_URL,
  FALLBACK_831_BASE_URL,
  useScriptStore,
} from "./scriptStore";
import s from "./script.module.css";

export interface Remote831BarProps {
  /** 可选自定义操作按钮（如跳转到原版分屏插件） */
  extraActions?: React.ReactNode;
  /** 选中作品切换回调 */
  onWorkChange?: (creationId: string) => void;
  /** 可选：点击登录 831 时的自定义回调（例如直接切入内置 831 网页标签） */
  onOpenEmbeddedLogin?: () => void;
}

export function Remote831Bar({ extraActions, onWorkChange, onOpenEmbeddedLogin }: Remote831BarProps) {
  const inShell = isInDesktopShell();
  const session = useScriptStore((st) => st.remoteSession);
  const works = useScriptStore((st) => st.remoteWorks);
  const selectedCreationId = useScriptStore((st) => st.selectedCreationId);
  const loading = useScriptStore((st) => st.remoteLoading);
  const loadRemoteSession = useScriptStore((st) => st.loadRemoteSession);
  const syncRemoteSession = useScriptStore((st) => st.syncRemoteSession);
  const clearRemoteSession = useScriptStore((st) => st.clearRemoteSession);
  const setSelectedCreationId = useScriptStore((st) => st.setSelectedCreationId);

  const [tokenOpen, setTokenOpen] = useState(false);
  const [manualBaseUrl, setManualBaseUrl] = useState(DEFAULT_831_BASE_URL);
  const [manualToken, setManualToken] = useState("");
  const [manualCookie, setManualCookie] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void loadRemoteSession();
  }, [loadRemoteSession]);

  // 监听桌面壳内置 831 浏览器登录态自动同步广播
  useEffect(() => {
    if (!inShell) return;
    return onDesktopMessage("831_session_synced", () => {
      void loadRemoteSession({ verify: true });
    });
  }, [inShell, loadRemoteSession]);

  const handleOpen831Login = () => {
    if (onOpenEmbeddedLogin) {
      onOpenEmbeddedLogin();
      return;
    }
    if (inShell) {
      open831Browser("window", DEFAULT_831_HOME_URL);
      toast.info("已打开 831 网页浏览器，登录完成后会自动同步账号与作品列表");
    } else {
      navigate("831-episode-download");
      window.open(DEFAULT_831_HOME_URL, "_blank", "noopener,noreferrer");
      toast.info("已在新标签页打开 831 官网；网页模式下可点「手贴 Token」同步登录");
    }
  };

  const handleManualSync = async () => {
    if (!manualToken.trim() && !manualCookie.trim()) {
      toast.warning("请至少粘贴 831 的登录 Token 或 Cookie");
      return;
    }
    setSaving(true);
    try {
      const sess = await syncRemoteSession({
        baseUrl: manualBaseUrl.trim() || DEFAULT_831_BASE_URL,
        token: manualToken.trim(),
        cookie: manualCookie.trim(),
      });
      if (sess.verified) {
        toast.success(`831 账号已连通：${sess.accountName || sess.accountId || "登录成功"}`);
        setTokenOpen(false);
        setManualToken("");
        setManualCookie("");
      } else {
        toast.warning(sess.lastError || "已保存凭据，但登录核验未通过，请确认 Token 未过期或切换备用线路重试");
      }
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const handleClear = async () => {
    await clearRemoteSession();
    toast.info("已退出当前 831 账号连接");
  };

  const connected = Boolean(session?.connected);
  const verified = Boolean(session?.verified);

  return (
    <>
      <div className={s.remoteBar}>
        <div className={s.remoteBarLeft}>
          {verified ? (
            <Badge tone="success" dot icon={<CheckCircle2 size={12} />}>
              831 已登录 · {session?.accountName || session?.accountId || "已连通"}
              {session?.balance ? `（余额 ¥${session.balance}）` : ""}
            </Badge>
          ) : connected ? (
            <Badge tone="warning" dot>
              831 登录态待核验{session?.lastError ? ` · ${session.lastError}` : ""}
            </Badge>
          ) : (
            <Badge tone="neutral" dot icon={<Unplug size={12} />}>
              尚未登录 831 官网（点右侧打开网页登录或手贴 Token）
            </Badge>
          )}

          {works.length > 0 ? (
            <Select
              size="sm"
              value={selectedCreationId}
              onChange={(e) => {
                setSelectedCreationId(e.target.value);
                onWorkChange?.(e.target.value);
              }}
              options={works.map((w) => ({
                value: w.id,
                label: `${w.name || `作品 ${w.id}`}${w.chapterCount ? `（共 ${w.chapterCount} 集）` : ""}`,
              }))}
              style={{ minWidth: 230, maxWidth: 340 }}
            />
          ) : connected ? (
            <span className="hh-xs hh-subtle">暂未获取到作品，点击右侧「刷新同步」重试</span>
          ) : null}
        </div>

        <div className={s.remoteBarActions}>
          {extraActions}
          <Button size="sm" variant={verified ? "ghost" : "primary"} icon={<Globe size={13} />} onClick={handleOpen831Login}>
            {verified ? "打开 831 网页" : "打开 831 网页登录"}
          </Button>
          <Button size="sm" variant="ghost" icon={<KeyRound size={13} />} onClick={() => setTokenOpen(true)}>
            手贴 Token
          </Button>
          <Button
            size="sm"
            variant="ghost"
            icon={<RefreshCw size={13} />}
            loading={loading}
            onClick={() => loadRemoteSession({ verify: true })}
          >
            刷新同步
          </Button>
          {connected && (
            <Button size="sm" variant="ghost" icon={<LogOut size={13} />} onClick={handleClear}>
              退出
            </Button>
          )}
        </div>
      </div>

      <Dialog
        open={tokenOpen}
        onClose={() => setTokenOpen(false)}
        title="手动粘贴 831 登录 Token（进阶备用）"
        description="通常直接在「831 网页与原版插件」登录即可自动同步；如果外部浏览器已登录，可在 831 网页控制台执行 localStorage.getItem('token') 复制后贴到下方"
        icon={<KeyRound />}
        size="md"
        footer={
          <>
            <Button onClick={() => setTokenOpen(false)}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleManualSync}>
              验证并读取作品列表
            </Button>
          </>
        }
      >
        <div className="hh-col hh-gap-3">
          <Field label="选择 831 官网线路" hint="主站打不开时可一键切换备用线路，后台也会自动容灾重试">
            <div className="hh-col hh-gap-2">
              <div className={s.actionGroup}>
                <Button
                  size="sm"
                  variant={manualBaseUrl.includes("w2.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setManualBaseUrl(DEFAULT_831_BASE_URL)}
                >
                  主站 w2.831xz.com
                </Button>
                <Button
                  size="sm"
                  variant={manualBaseUrl.includes("www.831xz.com") ? "primary" : "secondary"}
                  onClick={() => setManualBaseUrl(FALLBACK_831_BASE_URL)}
                >
                  备用 www.831xz.com
                </Button>
              </div>
              <Input
                value={manualBaseUrl}
                onChange={(e) => setManualBaseUrl(e.target.value)}
                placeholder={DEFAULT_831_BASE_URL}
              />
            </div>
          </Field>
          <Field label="登录 Token（localStorage.token）" required>
            <Textarea
              rows={3}
              value={manualToken}
              onChange={(e) => setManualToken(e.target.value)}
              placeholder="粘贴 Token（带或不带引号、Bearer 前缀都可以）"
            />
          </Field>
          <Field label="可选 Cookie（留空也可以）">
            <Input
              value={manualCookie}
              onChange={(e) => setManualCookie(e.target.value)}
              placeholder="可选：document.cookie 字符串"
            />
          </Field>
        </div>
      </Dialog>
    </>
  );
}
