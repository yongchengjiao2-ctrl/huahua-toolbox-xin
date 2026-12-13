import { setPasswordChangePending, cloudChatRoute, DEFAULT_OFFICIAL_CLOUD_URL } from "@/core/conn";
import { loadSavedLogin, saveLogin } from "@/core/desktop";
import { remoteJson } from "@/features/account/portal";
import { saveCloudSession } from "@/features/account/singleDevice";
import { RoughCutEnvCard } from "@/modules/editing/RoughCutEnvCard";
import { ChatArchivePanel } from "./ChatArchivePanel";
import { Component, Suspense, lazy, useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
  AlertTriangle,
  BookMarked,
  Bug,
  Camera,
  Check,
  ChevronRight,
  Clock,
  Cloud,
  Coins,
  Compass,
  Copy,
  Cpu,
  CreditCard,
  Eye,
  EyeOff,
  Gamepad2,
  Gem,
  HardDrive,
  Headset,
  Heart,
  KeyRound,
  LogIn,
  LogOut,
  Mail,
  Maximize2,
  Megaphone,
  MessagesSquare,
  Minimize2,
  Monitor,
  Moon,
  Palette,
  PawPrint,
  RefreshCw,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  Smartphone,
  Sparkles,
  Sun,
  User,
  Users,
  ExternalLink,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, resolveClientMachineId, useConn, type AuthUser } from "@/core/conn";
import { clsx, copyText, fmtPoints } from "@/core/format";
import { ACCENTS, usePrefs, type StageSize } from "@/core/prefs";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import { useUi } from "@/core/ui-store";
import { replaySplash, useSplashStore } from "@/shell/SplashIntro";
import { LicenseCard } from "@/features/account";
import { logoutRemote } from "@/features/account/portal";
import { usePetStore } from "@/features/pet/store";
import { useUpdaterStore } from "@/features/system";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Dialog,
  Field,
  FormGrid,
  HuahuaCat,
  Input,
  LoadingBlock,
  PasswordInput,
  Progress,
  Segmented,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { SalaryCard } from "@/modules/workspace/home/SalaryCard";
import { useHomeStudio } from "@/modules/workspace/home/useHomeStudio";
import {
  formatCountdownHms,
  formatCurrencyValue,
  useHourlyWageLive,
  type WageMode,
} from "./hourlyWage";
import s from "./SettingsCenter.module.css";

async function importWithRetry<T>(loader: () => Promise<T>, retries = 2): Promise<T> {
  let lastErr: unknown;
  for (let i = 0; i <= retries; i++) {
    try {
      return await loader();
    } catch (err) {
      lastErr = err;
      if (i < retries) {
        await new Promise((r) => setTimeout(r, 250 * (i + 1)));
      }
    }
  }
  throw lastErr;
}

const loadAdminSettings = () => import("@/modules/admin/AdminSettings");
const loadRuntimeHubPanel = () =>
  import("@/modules/admin/RuntimeHubPanel").then((m) => ({ default: m.RuntimeHubPanel }));
const loadTeamWorkspace = () =>
  import("@/modules/team/TeamWorkspace").then((m) => ({ default: m.TeamWorkspace }));

let AdminSettingsLazy = lazy(() => importWithRetry(loadAdminSettings, 2));
let RuntimeHubPanelLazy = lazy(() => importWithRetry(loadRuntimeHubPanel, 2));
let TeamWorkspaceLazy = lazy(() => importWithRetry(loadTeamWorkspace, 2));

class SettingsSectionBoundary extends Component<
  { sectionKey: string; onRetry: () => void; children: ReactNode },
  { error: Error | null }
> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidUpdate(prev: { sectionKey: string }) {
    if (prev.sectionKey !== this.props.sectionKey && this.state.error) {
      this.setState({ error: null });
    }
  }
  componentDidCatch(error: Error) {
    console.error("[huahua] settings section failed", this.props.sectionKey, error);
  }
  render() {
    if (this.state.error) {
      return (
        <Alert
          tone="danger"
          icon={<AlertTriangle />}
          title="当前设置面板加载失败"
          actions={
            <div className="hh-row hh-gap-2">
              <Button
                size="sm"
                icon={<RefreshCw />}
                onClick={() => {
                  if (this.props.sectionKey === "admin") {
                    AdminSettingsLazy = lazy(() => importWithRetry(loadAdminSettings, 2));
                  } else if (this.props.sectionKey === "runtime") {
                    RuntimeHubPanelLazy = lazy(() => importWithRetry(loadRuntimeHubPanel, 2));
                  } else if (this.props.sectionKey === "team") {
                    TeamWorkspaceLazy = lazy(() => importWithRetry(loadTeamWorkspace, 2));
                  }
                  this.setState({ error: null });
                  this.props.onRetry();
                }}
              >
                重试加载
              </Button>
              <Button size="sm" variant="primary" onClick={() => window.location.reload()}>
                刷新页面
              </Button>
            </div>
          }
        >
          <div className="hh-mono hh-xs hh-selectable">{this.state.error.message}</div>
        </Alert>
      );
    }
    return this.props.children;
  }
}

export type SettingsTab =
  | "profile"
  | "general"
  | "wage"
  | "account"
  | "team"
  | "runtime"
  | "chat"
  | "lounge"
  | "help"
  | "admin"
  | "about";

const NAV_ITEMS: Array<{
  id: SettingsTab;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  sepBefore?: boolean;
  adminOnly?: boolean;
  desc: string;
}> = [
  { id: "profile", label: "个人资料", icon: User, desc: "头像、昵称、签名与登录密码" },
  { id: "general", label: "通用与外观", icon: Palette, desc: "主题强调色与工作台布局偏好" },
  { id: "wage", label: "每日时薪", icon: Coins, desc: "薪资核算与下班提醒" },
  { id: "account", label: "账号与授权", icon: ShieldCheck, desc: "身份、首月限免权益与设备绑定" },
  { id: "team", label: "团队与费用", icon: Users, desc: "团队席位、成员与费用明细" },
  { id: "runtime", label: "运行库", icon: Cpu, desc: "运行库与外置软件的安装状态" },
  { id: "chat", label: "聊天记录", icon: MessagesSquare, desc: "聊天记录的保存位置与清除" },
  { id: "lounge", label: "桌宠与休闲", icon: PawPrint, desc: "桌宠陪伴与休息小游戏" },
  { id: "help", label: "客服与反馈", icon: BookMarked, desc: "在线客服、问题反馈与使用教程" },
  { id: "admin", label: "管理后台", icon: SlidersHorizontal, sepBefore: true, adminOnly: true, desc: "站长管理" },
  { id: "about", label: "关于花花", icon: Heart, desc: "版本信息与检查更新" },
];

/* ============================================================================
   独立「个人资料」设置面板（头像上传 / 昵称 / 签名 / 手机号 / 好友号 / 改密）
   ============================================================================ */
function ProfileSettingsPanel() {
  const conn = useConn();
  const health = useSession((st) => st.health);
  const openLogin = useUi((st) => st.openLogin);
  const isRemote = conn.mode === "remote" || health?.mode === "server";
  const isLoggedIn = Boolean(conn.token && conn.user);

  const [displayName, setDisplayName] = useState(conn.user?.displayName || "");
  const [signature, setSignature] = useState(conn.user?.signature || "");
  const [phone, setPhone] = useState(conn.user?.phone || "");
  const [avatarUrl, setAvatarUrl] = useState(conn.user?.avatarUrl || "");
  const [uploadingAvatar, setUploadingAvatar] = useState(false);
  const [savingProfile, setSavingProfile] = useState(false);

  const [pwError, setPwError] = useState("");
  const [pwOpen, setPwOpen] = useState(false);
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [savingPw, setSavingPw] = useState(false);

  useEffect(() => {
    void useSession
      .getState()
      .refreshMe()
      .catch(() => null);
  }, [conn.token]);

  useEffect(() => {
    setDisplayName(conn.user?.displayName || conn.user?.username || "");
    setSignature(conn.user?.signature || "");
    setPhone(conn.user?.phone || "");
    setAvatarUrl(conn.user?.avatarUrl || "");
  }, [conn.user?.id, conn.user?.displayName, conn.user?.signature, conn.user?.phone, conn.user?.avatarUrl, conn.user?.username]);

  const [pickAvatar, avatarInput] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      setUploadingAvatar(true);
      try {
        const fd = new FormData();
        fd.append("avatar", f, f.name || "avatar.png");
        const res = await api<{ ok?: boolean; avatarUrl?: string; user?: AuthUser }>("/api/v1/auth/avatar", {
          method: "POST",
          body: fd,
        });
        const nextAvatar = res?.avatarUrl || res?.user?.avatarUrl || "";
        if (nextAvatar) setAvatarUrl(nextAvatar);
        if (res?.user) {
          useConn.getState().setConn({ user: res.user });
        } else {
          await useSession.getState().refreshMe().catch(() => null);
        }
        toast.success("新头像上传成功，已同步至全工作台与好友聊天");
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploadingAvatar(false);
      }
    },
    { accept: ".png,.jpg,.jpeg,.webp,.gif" }
  );

  const handleSaveProfile = async (e?: FormEvent) => {
    e?.preventDefault();
    const cleanName = displayName.trim();
    if (!cleanName) {
      toast.warning("昵称不能为空");
      return;
    }
    setSavingProfile(true);
    try {
      const res = await api<{ ok?: boolean; user?: AuthUser }>("/api/v1/auth/profile", {
        method: "POST",
        body: {
          displayName: cleanName,
          signature: signature.trim(),
          phone: phone.trim(),
        },
      });
      if (res?.user) {
        useConn.getState().setConn({ user: res.user });
      } else {
        await useSession.getState().refreshMe().catch(() => null);
      }
      toast.success("个人资料已保存");
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSavingProfile(false);
    }
  };

  const closePassword = () => {
    if (savingPw) return;
    setOldPassword("");
    setNewPassword("");
    setConfirmPassword("");
    setPwError("");
    setPwOpen(false);
  };

  const handleChangePassword = async (e?: FormEvent) => {
    e?.preventDefault();
    if (savingPw) return;
    setPwError("");
    if (!oldPassword || !newPassword) {
      setPwError("请填写当前旧密码与新密码");
      return;
    }
    if (newPassword.length < 6) {
      setPwError("新密码长度不能少于 6 位");
      return;
    }
    if (newPassword !== confirmPassword) {
      setPwError("两次输入的新密码不一致");
      return;
    }
    setSavingPw(true);
    setPasswordChangePending(true);
    try {
      if (!conn.token || !conn.user) throw new Error("请先登录工具箱");
      if (oldPassword === newPassword) throw new Error("新密码不能与旧密码相同");
      const path = "/api/v1/auth/password";
      const body = { oldPassword, newPassword };
      const cloud = cloudChatRoute();
      const username = conn.user.username;
      const savedLogin = loadSavedLogin();
      const stillCurrent = () => useConn.getState().token === conn.token;
      if (!stillCurrent()) throw new Error("账号已切换，请重新操作");
      let partial = "";
      if (cloud) {
        if (cloud.base !== DEFAULT_OFFICIAL_CLOUD_URL ||
            (cloud.user?.username && cloud.user.username.toLowerCase() !== username.toLowerCase())) {
          throw new Error("云端与本机账号不一致，请重新登录后再修改密码");
        }
        const result = await remoteJson(cloud.base, path, {
          body, machine: true, token: cloud.token, signal: AbortSignal.timeout(20000),
          fallbackError: "云端密码修改失败",
        });
        if (!result.ok || !result.token) throw new Error("云端未确认密码更新，请重新登录核实");
        if (!stillCurrent() || cloudChatRoute()?.token !== cloud.token) throw new Error("云端密码已修改，当前会话已切换");
        saveCloudSession(cloud.base, result.token, result.user || cloud.user);
      }
      try {
        const res = await api.post<{ok?: boolean; token?: string; user?: AuthUser}>(path, body,
          {skipAuthPrompt:true, signal:AbortSignal.timeout(20000)});
        if (!res.ok || !res.token) throw new Error("未收到密码更新确认");
        if (!stillCurrent()) throw new Error("账号已切换");
        useConn.getState().setConn({token:res.token, user:res.user || conn.user});
        if (conn.mode === "remote") saveCloudSession(conn.remoteUrl, res.token, res.user || conn.user);
      } catch (error) {
        if (!cloud) throw error;
        partial = "云端密码已修改，本机密码未确认同步：" + errMsg(error);
      }
      const saved = await savedLogin;
      if (saved.account && [username, conn.user.email].some(v => v && v.toLowerCase() === saved.account.toLowerCase())) {
        saveLogin(saved.account, newPassword, saved.rememberPassword && !partial);
      }
      setOldPassword("");
      setNewPassword("");
      setConfirmPassword("");
      setPwOpen(false);
      if (partial) toast.warning(partial);
      else toast.success(cloud ? "云端和本机登录密码已更新" : isRemote ? "登录密码已更新" : "本机登录密码已更新");
    } catch (err) {
      setPwError(errMsg(err));
    } finally {
      setPasswordChangePending(false);
      setSavingPw(false);
    }
  };

  const currentUser = conn.user;
  const shownName = displayName || currentUser?.displayName || currentUser?.username || "花花创作者";
  const username = currentUser?.username || "local-admin";
  const friendCode = currentUser?.friendCode || "";

  return (
    <>
      {avatarInput}
      <div className={s.secHead}>
        <h2 className={s.secTitle}>个人资料</h2>
        <p className={s.secDesc}>管理头像、昵称、个性签名、个人好友号与登录密码，实时同步至好友列表与聊天名片。</p>
      </div>

      {!isLoggedIn && (
        <Alert
          tone="accent"
          title="当前以本机访客模式运行"
          actions={
            <Button size="sm" variant="primary" icon={<LogIn />} onClick={() => openLogin()}>
              登录 / 免费注册
            </Button>
          }
        >
          登录后可拥有专属个人好友号、自定义云端资料同步、局域网与搜索加好友，以及自由拉好友建群。
        </Alert>
      )}

      {/* 个人头像与身份信息头卡 */}
      <div className={s.profileHero}>
        <div className={s.avatarCol}>
          <Avatar
            name={shownName}
            src={avatarUrl ? authMediaUrl(avatarUrl) : undefined}
            size={76}
          />
          <Button size="sm" variant="secondary" icon={<Camera />} loading={uploadingAvatar} onClick={pickAvatar}>
            上传新头像
          </Button>
        </div>

        <div className={s.profileMeta}>
          <div className={s.profileName}>
            <span>{shownName}</span>
            <Badge tone={currentUser?.role === "admin" ? "accent" : "neutral"}>
              {currentUser?.role === "admin" ? "管理员" : isLoggedIn ? "个人账号" : "本机访客"}
            </Badge>
            <Badge tone={isRemote ? "info" : "success"} icon={isRemote ? <Cloud /> : <HardDrive />}>
              {isRemote ? "云端服务" : "本机"}
            </Badge>
          </div>

          <div className="hh-small hh-muted">
            账号用户名：<code className="hh-selectable">@{username}</code>
            {currentUser?.phoneMasked || phone ? (
              <span> · 手机号：{currentUser?.phoneMasked || phone}</span>
            ) : null}
          </div>

          <div className={s.friendCodeBox}>
            <span className="hh-xs hh-subtle">个人好友号</span>
            <span className={s.friendCodeVal}>{friendCode || "登录后自动分配"}</span>
            {friendCode && (
              <Button
                size="sm"
                variant="ghost"
                icon={<Copy />}
                onClick={async () => {
                  await copyText(friendCode);
                  toast.success(`已复制个人好友号 ${friendCode}`);
                }}
              >
                复制
              </Button>
            )}
          </div>

          <div className="hh-row-wrap hh-gap-2" style={{ marginTop: 4 }}>
            <Button size="sm" variant="primary" icon={<LogIn />} onClick={() => openLogin()}>
              {isLoggedIn ? "切换账号" : "登录 / 注册"}
            </Button>
            {isLoggedIn && (
              <Button
                size="sm"
                variant="danger-ghost"
                icon={<LogOut />}
                onClick={() => {
                  logoutRemote();
                  void useSession.getState().bootstrap();
                }}
              >
                退出登录
              </Button>
            )}
          </div>
        </div>
      </div>

      {/* 基本资料编辑表单 */}
      <div className={s.group}>
        <div className={s.groupLabel}>基本资料</div>
        <form className={s.groupBox} onSubmit={handleSaveProfile}>
          <div className={s.formBody}>
            <FormGrid cols={2}>
              <Field label="昵称" required hint="展示给好友和工作台欢迎语的名字">
                <Input
                  maxLength={24}
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  placeholder="请输入你的昵称"
                />
              </Field>
              <Field label="绑定手机号" hint="支持 11 位大陆手机号或 +国际区号">
                <Input
                  value={phone}
                  onChange={(e) => setPhone(e.target.value)}
                  placeholder="例如：13800138000"
                  icon={<Smartphone />}
                  inputMode="tel"
                />
              </Field>
            </FormGrid>

            <Field label="个人签名" hint={`${signature.length} / 120 字`}>
              <Textarea
                rows={3}
                maxLength={120}
                value={signature}
                onChange={(e) => setSignature(e.target.value)}
                placeholder="写一句个人简介或今天的创作心情…"
              />
            </Field>

            <div className="hh-between hh-row-wrap">
              <span className="hh-xs hh-subtle">头像支持 PNG / JPG / WebP / GIF（≤2MB），保存后立即同步</span>
              <Button type="submit" variant="primary" icon={<Save />} loading={savingProfile}>
                保存个人资料
              </Button>
            </div>
          </div>
        </form>
      </div>

      {/* 账号安全：修改密码 */}
      <div className={s.group}>
        <div className={s.groupLabel}>账号安全</div>
        <div className={s.groupBox}>
          <button type="button" className={s.pwToggle} aria-expanded={pwOpen} onClick={() => {
            if (!isLoggedIn) { openLogin("请先登录再修改密码"); return; }
            setPwOpen(true);
          }}>
            <div className="hh-row hh-gap-2">
              <KeyRound size={16} className="hh-accent" />
              <div>
                <div className={s.rowTitle}>修改登录密码</div>
                <div className={s.rowDesc}>{cloudChatRoute() ? "同步修改云端和本机登录密码" : isRemote ? "修改当前服务器的登录密码" : "当前只连接本机，仅修改本机密码"}</div>
              </div>
            </div>
            <span className="hh-accent">修改密码 ›</span>
          </button>

          {pwOpen && (
            <Dialog open title="修改登录密码" icon={<KeyRound size={16}/>} onClose={closePassword}>
            <form className={s.pwBody} onSubmit={handleChangePassword}>
              <div className="hh-muted">{conn.user?.username} · {cloudChatRoute() ? "云端与本机" : isRemote ? "当前服务器" : "仅本机"}</div>
              <Field label="当前旧密码" required>
                <PasswordInput
                  value={oldPassword}
                  onChange={(e) => setOldPassword(e.target.value)}
                  placeholder="请输入当前正在使用的密码"
                  autoComplete="current-password"
                />
              </Field>
              <FormGrid cols={2}>
                <Field label="新密码" required hint="至少 6 位字符">
                  <PasswordInput
                    value={newPassword}
                    onChange={(e) => setNewPassword(e.target.value)}
                    placeholder="请输入新密码"
                    autoComplete="new-password"
                  />
                </Field>
                <Field label="确认新密码" required>
                  <PasswordInput
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    placeholder="请再次输入新密码"
                    autoComplete="new-password"
                  />
                </Field>
              </FormGrid>
              {pwError && <div role="alert" style={{color:"var(--danger)"}}>{pwError}</div>}
              <div className="hh-row" style={{ justifyContent: "flex-end" }}>
                <Button type="button" variant="ghost" disabled={savingPw} onClick={closePassword}>
                  取消
                </Button>
                <Button type="submit" variant="primary" icon={<KeyRound />} loading={savingPw}>
                  确认修改密码
                </Button>
              </div>
            </form>
            </Dialog>
          )}
        </div>
      </div>
    </>
  );
}

function SettingsSalaryDialogBody() {
  const studio = useHomeStudio();
  return (
    <SalaryCard
      salary={studio.salary}
      fetchedAt={studio.fetchedAt}
      loading={studio.loading}
      error={studio.error}
      onReload={() => studio.reload()}
      onUpdated={studio.setSalary}
    />
  );
}

/* ============================================================================
   独立「每日时薪计算器」面板（Item 19）
   ============================================================================ */
function HourlyWageSettingsPanel({ onOpenNativeOffWork }: { onOpenNativeOffWork: () => void }) {
  const { config, snapshot, updateConfig, togglePrivacyMask } = useHourlyWageLive(1000);
  const masked = config.privacyMask;

  const amountLabel =
    config.mode === "monthly" ? "税前/到手月薪（元/月）" : config.mode === "daily" ? "固定日薪（元/天）" : "固定时薪（元/小时）";
  const amountPlaceholder = config.mode === "monthly" ? "12000" : config.mode === "daily" ? "550" : "68";

  const countdownText =
    snapshot.phase === "working"
      ? formatCountdownHms(snapshot.remainSeconds)
      : snapshot.phase === "before"
        ? `距上班 ${formatCountdownHms(snapshot.untilStartSeconds)}`
        : "今日已圆满收工";

  return (
    <>
      <div className={s.secHead}>
        <h2 className={s.secTitle}>每日时薪计算器</h2>
        <p className={s.secDesc}>
          实时折算你的创作时薪与今日累计收入，支持顶栏暖金胶囊陪伴与一键隐藏数字防窥，所有数据仅保存在本机。
        </p>
      </div>

      {/* 实时跳动仪表卡 */}
      <div className={s.wageHero}>
        <div className={s.wageHeroTop}>
          <div>
            <div className={s.wageEyebrow}>
              <Coins size={14} />
              <span>今日已赚实时跳动</span>
              <Badge tone={snapshot.phase === "working" ? "success" : snapshot.phase === "after" ? "accent" : "neutral"}>
                {snapshot.phase === "working" ? "计薪进行中" : snapshot.phase === "after" ? "今日已满额" : "等待开工"}
              </Badge>
            </div>
            <div className={s.wageEarnedRow}>
              <span className={s.wageCurrency}>¥</span>
              <strong className={s.wageBigNum}>{formatCurrencyValue(snapshot.earnedToday, masked)}</strong>
              <button
                type="button"
                className={s.wageEyeBtn}
                onClick={togglePrivacyMask}
                title={masked ? "显示具体金额" : "一键隐藏金额防窥"}
                aria-label={masked ? "显示具体金额" : "隐藏金额防窥"}
              >
                {masked ? <EyeOff size={15} /> : <Eye size={15} />}
                <span>{masked ? "已防窥隐藏" : "防窥隐藏"}</span>
              </button>
            </div>
          </div>

          <div className={s.wageCountdownBox}>
            <span className={s.wageCountdownLabel}>
              {snapshot.phase === "working" ? "距离下班倒计时" : "当前作息状态"}
            </span>
            <strong className={s.wageCountdownVal}>{countdownText}</strong>
            <span className={s.wageShiftHint}>
              每日班次 {config.startTime} – {config.endTime}（共 {snapshot.shiftHours.toFixed(1)} 小时）
            </span>
          </div>
        </div>

        <div className={s.wageProgressWrap}>
          <div className="hh-between hh-xs hh-muted">
            <span>今日工作进度</span>
            <span className="hh-mono">{snapshot.progressPct.toFixed(1)}%</span>
          </div>
          <Progress value={snapshot.progressPct} tone="success" />
        </div>

        <div className={s.wageStatGrid}>
          <div className={s.wageStatCell}>
            <span className={s.wageStatLabel}>折算时薪</span>
            <strong className={s.wageStatVal}>
              ¥ {formatCurrencyValue(snapshot.hourlyRate, masked)}
              <small> / 小时</small>
            </strong>
          </div>
          <div className={s.wageStatCell}>
            <span className={s.wageStatLabel}>折算日薪</span>
            <strong className={s.wageStatVal}>
              ¥ {formatCurrencyValue(snapshot.dailyRate, masked)}
              <small> / 天</small>
            </strong>
          </div>
          <div className={s.wageStatCell}>
            <span className={s.wageStatLabel}>每秒进账</span>
            <strong className={s.wageStatVal}>
              {masked ? "¥ ****" : `¥ ${snapshot.perSecondRate.toFixed(4)}`}
              <small> / 秒</small>
            </strong>
          </div>
        </div>
      </div>

      {/* 薪资参数配置 */}
      <div className={s.group}>
        <div className={s.groupLabel}>薪资核算参数</div>
        <div className={s.groupBox}>
          <div className={s.formBody}>
            <Field label="薪资计算模式">
              <Segmented<WageMode>
                value={config.mode}
                onChange={(mode) => {
                  const defaultAmt = mode === "monthly" ? 12000 : mode === "daily" ? 550 : 68;
                  updateConfig({
                    mode,
                    amount:
                      (config.mode === "monthly" && mode !== "monthly" && config.amount > 3000) ||
                      (config.mode !== "monthly" && mode === "monthly" && config.amount < 1000)
                        ? defaultAmt
                        : config.amount,
                  });
                }}
                items={[
                  { value: "monthly", label: "月薪自动折算" },
                  { value: "daily", label: "固定日薪" },
                  { value: "hourly", label: "固定时薪" },
                ]}
              />
            </Field>

            <FormGrid cols={2}>
              <Field label={amountLabel} hint="修改后立即生效，仅存于本机浏览器存储">
                <Input
                  type="number"
                  min={0}
                  step={config.mode === "hourly" ? 1 : 100}
                  value={String(config.amount)}
                  placeholder={amountPlaceholder}
                  onChange={(e) => {
                    const v = Number(e.target.value);
                    updateConfig({ amount: Number.isFinite(v) && v >= 0 ? v : 0 });
                  }}
                />
              </Field>

              {config.mode === "monthly" && (
                <Field
                  label="每月计薪天数"
                  hint="国家法定月均计薪天数为 21.75 天，亦可切换 22 / 26 天"
                >
                  <div className="hh-row hh-gap-2">
                    <Input
                      type="number"
                      min={1}
                      max={31}
                      step={0.25}
                      value={String(config.workDaysPerMonth)}
                      onChange={(e) => {
                        const v = Number(e.target.value);
                        if (Number.isFinite(v) && v >= 1 && v <= 31) {
                          updateConfig({ workDaysPerMonth: v });
                        }
                      }}
                    />
                    {[21.75, 22, 26].map((d) => (
                      <Button
                        key={d}
                        size="sm"
                        variant={config.workDaysPerMonth === d ? "primary" : "secondary"}
                        onClick={() => updateConfig({ workDaysPerMonth: d })}
                      >
                        {d}天
                      </Button>
                    ))}
                  </div>
                </Field>
              )}
            </FormGrid>

            <FormGrid cols={2}>
              <Field label="每日上班时间">
                <Input
                  type="time"
                  value={config.startTime}
                  onChange={(e) => updateConfig({ startTime: e.target.value || "09:00" })}
                />
              </Field>
              <Field label="每日下班时间">
                <Input
                  type="time"
                  value={config.endTime}
                  onChange={(e) => updateConfig({ endTime: e.target.value || "18:00" })}
                />
              </Field>
            </FormGrid>
          </div>
        </div>
      </div>

      {/* 顶栏胶囊与隐私开关 */}
      <div className={s.group}>
        <div className={s.groupLabel}>顶栏展示与防窥保护</div>
        <div className={s.groupBox}>
          <div className={s.row}>
            <div className={s.rowMain}>
              <div className={s.rowTitle}>在顶栏实时显示今日已赚金额胶囊</div>
              <div className={s.rowDesc}>开启后在工作台右上角与首页展示暖金「今日已赚」胶囊，点击胶囊可随时隐藏数字或回到此页</div>
            </div>
            <div className={s.rowControl}>
              <Switch
                checked={config.showInHeader}
                onChange={(v) => updateConfig({ showInHeader: v })}
              />
            </div>
          </div>

          <div className={s.row}>
            <div className={s.rowMain}>
              <div className={s.rowTitle}>防窥模糊隐藏具体数字</div>
              <div className={s.rowDesc}>开启后将所有金额替换为星号掩码（¥ ****），共享屏幕或同事在旁时保护隐私</div>
            </div>
            <div className={s.rowControl}>
              <Switch
                checked={config.privacyMask}
                onChange={(v) => updateConfig({ privacyMask: v })}
              />
            </div>
          </div>

          <div className={s.row}>
            <div className={s.rowMain}>
              <div className={s.rowTitle}>桌面端下班倒计时浮窗提醒</div>
              <div className={s.rowDesc}>配置下班前桌面置顶温馨提醒弹窗与午休时段精细化提醒</div>
            </div>
            <div className={s.rowControl}>
              <Button size="sm" variant="soft" icon={<Clock size={13} />} onClick={onOpenNativeOffWork}>
                下班提醒设置
              </Button>
            </div>
          </div>
        </div>
      </div>
    </>
  );
}

/* ============================================================================
   设置中心主组件
   ============================================================================ */
export function SettingsCenter({ initialTab = "profile" }: { initialTab?: SettingsTab }) {
  const [tab, setTab] = useState<SettingsTab>(initialTab);
  const [salaryOpen, setSalaryOpen] = useState(false);
  const [lazyRetrySeq, setLazyRetrySeq] = useState(0);
  const appearance = usePrefs((p) => p.appearance);
  const accent = usePrefs((p) => p.accent);
  const compactSidebar = usePrefs((p) => p.compactSidebar);
  const stageSize = usePrefs((p) => p.stageSize);
  const offWork = usePrefs((p) => p.offWorkReminderEnabled);
  const setAppearance = usePrefs((p) => p.setAppearance);
  const setAccent = usePrefs((p) => p.setAccent);
  const setCompactSidebar = usePrefs((p) => p.setCompactSidebar);
  const setStageSize = usePrefs((p) => p.setStageSize);
  const setOffWork = usePrefs((p) => p.setOffWorkReminder);
  const splashAutoPlay = useSplashStore((st) => st.autoPlayEnabled);
  const setSplashAutoPlay = useSplashStore((st) => st.setAutoPlayEnabled);

  const conn = useConn();
  const health = useSession((st) => st.health);
  const membership = useSession((st) => st.membership);
  const license = useSession((st) => st.license);
  const openLogin = useUi((st) => st.openLogin);
  const openSheet = useUi((st) => st.openSheet);
  const petCfg = usePetStore((st) => st.config);
  const updatePet = usePetStore((st) => st.update);
  const hasNewUpdate = useUpdaterStore((st) => Boolean(st.hasUpdate && !st.status?.isIgnored));
  const latestUpdateVersion = useUpdaterStore((st) => st.latestVersion);
  const updaterCurrentVersion = useUpdaterStore((st) => st.status?.currentVersion || "");

  const userName = conn.user ? conn.user.displayName || conn.user.username : "创作者";
  const totalMicros = membership?.user ? (membership.user.subAvailableMicros || 0) + (membership.user.topupAvailableMicros || 0) : 0;
  const points = membership ? fmtPoints(totalMicros, membership.scale) : "--";
  const mid = (license && license.machineId) || resolveClientMachineId();
  const isStrictAdmin = false; // 站长后台独立部署于单独的 /admin/ 管理地址，不在前端或用户客户端展示
  const visibleNavItems = NAV_ITEMS.filter((item) => !item.adminOnly || isStrictAdmin);
  const currentItem = NAV_ITEMS.find((item) => item.id === tab);

  useEffect(() => {
    setAppearance("light");
  }, [setAppearance]);

  useEffect(() => {
    if (tab === "admin" && !isStrictAdmin) {
      setTab("general");
    }
  }, [tab, isStrictAdmin]);

  return (
    <div className={s.shell}>
      <div className={s.top}>
        <nav className={s.crumbs} aria-label="位置">
          <span>设置</span>
          <span className={s.crumbSep}>/</span>
          <span>后台设置</span>
          <span className={s.crumbSep}>/</span>
          <strong>{currentItem?.label}</strong>
        </nav>
        <h1 className={s.pageTitle}>后台设置</h1>
        <p className={s.pageDesc}>管理个人资料、时薪、账号授权、运行库与界面偏好，修改即时生效。</p>
      </div>

      <section className={s.tileCard} aria-label="设置选项">
        <div className={s.tileCardHead}>
          <span className={s.tileCardTitle}>设置分类</span>
          <span className={s.tileCardSub}>{currentItem?.desc}</span>
        </div>
        <div className={s.tiles}>
          {visibleNavItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                className={clsx(s.tile, active && s.tileActive)}
                onClick={() => setTab(item.id)}
                aria-current={active ? "page" : undefined}
              >
                <span className={s.tileIcon}>
                  <Icon />
                </span>
                <span className={s.tileLabel}>{item.label}</span>
                {item.id === "wage" && <i className={s.tileDot} title="实时" />}
                {item.id === "about" && hasNewUpdate && <i className={s.tileDot} title="新版本" />}
              </button>
            );
          })}
        </div>
      </section>

      <div className={s.content}>
        <div className={clsx(s.inner, (tab === "admin" || tab === "runtime" || tab === "team") && s.innerWide)}>
          {/* ===================== 0. 个人资料 ===================== */}
          {tab === "profile" && <ProfileSettingsPanel />}

          {/* ===================== 1. 通用与外观 ===================== */}
          {tab === "general" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>通用与外观</h2>
                <p className={s.secDesc}>支持「花花金浅色」与「曜石黑深色」双视觉基调，可自由搭配主题强调色与工作台布局偏好。</p>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>工作台视觉基调</div>
                <div className={s.groupBox}>
                  <div className={s.modeGrid}>
                    <button
                      type="button"
                      className={clsx(s.modeCard, appearance === "light" && s.modeCardActive)}
                      onClick={() => setAppearance("light")}
                    >
                      <div className={clsx(s.modePreview, s.modePreviewLight)}>
                        <div className={s.mpSide}>
                          <div className={s.mpDot} />
                          <div className={s.mpBar} />
                          <div className={s.mpBar} style={{ width: "55%" }} />
                        </div>
                        <div className={s.mpBody}>
                          <div className={s.mpBar} style={{ width: "52%" }} />
                          <div className={s.mpBar} style={{ height: 22, width: "100%" }} />
                          <div className={s.mpDot} style={{ width: "36%" }} />
                        </div>
                      </div>
                      <div className={s.modeFoot}>
                        <span className="hh-row hh-gap-2">
                          <Sun size={14} style={{ color: "var(--accent)" }} />
                          <span>花花金浅色</span>
                        </span>
                        {appearance === "light" && <Check size={14} style={{ color: "var(--accent)" }} />}
                      </div>
                      <div className={s.rowDesc}>奶油暖金柔光 + 磨砂白玻璃，清新通透护眼</div>
                    </button>

                    <button
                      type="button"
                      className={clsx(s.modeCard, appearance === "dark" && s.modeCardActive)}
                      onClick={() => setAppearance("dark")}
                    >
                      <div className={clsx(s.modePreview, s.modePreviewDark)}>
                        <div className={s.mpSide}>
                          <div className={s.mpDot} />
                          <div className={s.mpBar} />
                          <div className={s.mpBar} style={{ width: "55%" }} />
                        </div>
                        <div className={s.mpBody}>
                          <div className={s.mpBar} style={{ width: "52%" }} />
                          <div className={s.mpBar} style={{ height: 22, width: "100%" }} />
                          <div className={s.mpDot} style={{ width: "36%" }} />
                        </div>
                      </div>
                      <div className={s.modeFoot}>
                        <span className="hh-row hh-gap-2">
                          <Moon size={14} style={{ color: "var(--accent)" }} />
                          <span>曜石黑深色</span>
                        </span>
                        {appearance === "dark" && <Check size={14} style={{ color: "var(--accent)" }} />}
                      </div>
                      <div className={s.rowDesc}>专业暗夜工作室 + 黑曜磨砂玻璃，沉浸盯片剪辑</div>
                    </button>

                    <button
                      type="button"
                      className={clsx(s.modeCard, appearance === "system" && s.modeCardActive)}
                      onClick={() => setAppearance("system")}
                    >
                      <div className={clsx(s.modePreview, s.modePreviewAuto)}>
                        <div className={s.mpSide}>
                          <div className={s.mpDot} />
                          <div className={s.mpBar} />
                          <div className={s.mpBar} style={{ width: "55%" }} />
                        </div>
                        <div className={s.mpBody}>
                          <div className={s.mpBar} style={{ width: "52%" }} />
                          <div className={s.mpBar} style={{ height: 22, width: "100%" }} />
                          <div className={s.mpDot} style={{ width: "36%" }} />
                        </div>
                      </div>
                      <div className={s.modeFoot}>
                        <span className="hh-row hh-gap-2">
                          <Monitor size={14} style={{ color: "var(--accent)" }} />
                          <span>跟随系统</span>
                        </span>
                        {appearance === "system" && <Check size={14} style={{ color: "var(--accent)" }} />}
                      </div>
                      <div className={s.rowDesc}>根据操作系统日夜深浅色设置自动无缝切换</div>
                    </button>
                  </div>
                </div>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>主题强调色</div>
                <div className={s.groupBox}>
                  <div className={s.accentGrid}>
                    {ACCENTS.map((a) => (
                      <button
                        key={a.id}
                        type="button"
                        className={clsx(s.accentCard, accent === a.id && s.accentCardActive)}
                        onClick={() => setAccent(a.id)}
                      >
                        <span className={s.accentDot} style={{ background: a.swatch }} />
                        <span style={{ flex: 1, textAlign: "left" }}>{a.name}</span>
                        {accent === a.id && <Check size={14} style={{ color: "var(--accent)" }} />}
                      </button>
                    ))}
                  </div>
                </div>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>工作台偏好</div>
                <div className={s.groupBox}>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>紧凑侧栏模式</div>
                      <div className={s.rowDesc}>将左侧分类栏收起为图标列，留出更大创作桌面空间（快捷键 Ctrl+B）</div>
                    </div>
                    <div className={s.rowControl}>
                      <Switch checked={compactSidebar} onChange={setCompactSidebar} />
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>工具默认显示尺寸</div>
                      <div className={s.rowDesc}>中屏或全屏 100% 沉浸铺满（快捷键 Alt+F，切换零重载）</div>
                    </div>
                    <div className={s.rowControl}>
                      <Segmented<StageSize>
                        value={stageSize}
                        onChange={setStageSize}
                        items={[
                          { value: "medium", label: "中等屏幕", icon: <Minimize2 size={13} /> },
                          { value: "full", label: "全屏放大", icon: <Maximize2 size={13} /> },
                        ]}
                      />
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>每日时薪计算器与下班提醒</div>
                      <div className={s.rowDesc}>配置月薪/日薪/时薪实时跳动顶栏胶囊，以及下班前倒计时提醒</div>
                    </div>
                    <div className={s.rowControl}>
                      <Button size="sm" variant="primary" icon={<Coins size={13} />} onClick={() => setTab("wage")}>
                        每日时薪计算器
                      </Button>
                      <Button size="sm" variant="soft" icon={<Clock size={13} />} onClick={() => setSalaryOpen(true)}>
                        下班提醒
                      </Button>
                      <Switch checked={offWork} onChange={setOffWork} />
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>新手五步功能导览</div>
                      <div className={s.rowDesc}>随时重新打开花花工具箱核心工作流五步快速引导</div>
                    </div>
                    <div className={s.rowControl}>
                      <Button
                        size="sm"
                        variant="soft"
                        icon={<Compass size={13} />}
                        onClick={() => window.dispatchEvent(new CustomEvent("huahua:open-onboarding"))}
                      >
                        打开新手引导
                      </Button>
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>花花星点艺术开屏（按需欣赏）</div>
                      <div className={s.rowDesc}>默认关闭以保证秒进工作台；需要欣赏时可点击重播开屏或打开分镜台</div>
                    </div>
                    <div className={s.rowControl}>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<ExternalLink size={13} />}
                        onClick={() => window.open("/splash/dots.html", "_blank", "noopener")}
                      >
                        分镜审片台
                      </Button>
                      <Button size="sm" variant="soft" icon={<Sparkles size={13} />} onClick={() => replaySplash()}>
                        重播开屏
                      </Button>
                      <Switch checked={splashAutoPlay} onChange={setSplashAutoPlay} />
                    </div>
                  </div>
                </div>
              </div>
            </>
          )}

          {/* ===================== 1.5 每日时薪计算器 ===================== */}
          {tab === "wage" && <HourlyWageSettingsPanel onOpenNativeOffWork={() => setSalaryOpen(true)} />}

          {/* ===================== 2. 账号与授权 ===================== */}
          {tab === "account" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>账号与授权</h2>
                <p className={s.secDesc}>管理当前身份、首月全功能免费开放权益状态。</p>
              </div>

              <div className={s.groupBox}>
                <div className={s.row}>
                  <div className="hh-row hh-gap-3" style={{ minWidth: 0, flex: 1 }}>
                    <Avatar
                      name={userName}
                      size={42}
                      src={conn.user?.avatarUrl ? authMediaUrl(conn.user.avatarUrl) : undefined}
                    />
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>
                        {userName}
                        <Badge tone="success">🎁 首月全功能免费开放</Badge>
                      </div>
                      <div className={s.rowDesc}>当前无积分制 · 畅享全部已上线功能 · 机器码：{mid}</div>
                    </div>
                  </div>
                  <div className={s.rowControl}>
                    <Button
                      size="sm"
                      icon={<Copy />}
                      onClick={async () => {
                        await copyText(mid);
                        toast.success("已复制本机机器码");
                      }}
                    >
                      复制机器码
                    </Button>
                    <Button size="sm" variant="primary" onClick={() => openLogin()}>
                      {conn.token ? "切换账号" : "登录 / 注册"}
                    </Button>
                  </div>
                </div>
              </div>

              <div className={s.quickGrid}>
                <button type="button" className={s.quickCard} onClick={() => navigate("membership-center")}>
                  <span className={s.quickIcon}>
                    <Gem />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>首月免费权益与授权中心</div>
                    <div className={s.quickDesc}>首月优惠中</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => navigate("recharge-center")}>
                  <span className={s.quickIcon}>
                    <CreditCard />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>授权卡密激活</div>
                    <div className={s.quickDesc}>支持工作室激活卡密兑换与后续会员权益核验</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
              </div>

              <LicenseCard />
            </>
          )}

          {/* ===================== 2.5 团队模式与费用 ===================== */}
          {tab === "team" && (
            <SettingsSectionBoundary sectionKey="team" onRetry={() => setLazyRetrySeq((n) => n + 1)}>
              <Suspense fallback={<LoadingBlock rows={6} label="正在加载团队模式与 SQLite 账本" />}>
                <TeamWorkspaceLazy key={`team:${lazyRetrySeq}`} />
              </Suspense>
            </SettingsSectionBoundary>
          )}

          {/* ===================== 3. 运行库与外置软件 ===================== */}
          {tab === "runtime" && (
            <SettingsSectionBoundary sectionKey="runtime" onRetry={() => setLazyRetrySeq((n) => n + 1)}>
              <div style={{ marginBottom: 12 }}>
                <RoughCutEnvCard bilingual title="必备组件" downloadAll />
              </div>
              <Suspense fallback={<LoadingBlock rows={6} label="正在加载运行库与外置软件中心" />}>
                <RuntimeHubPanelLazy key={`runtime:${lazyRetrySeq}`} />
              </Suspense>
            </SettingsSectionBoundary>
          )}

          {tab === "chat" && <ChatArchivePanel />}

          {/* ===================== 4. 桌宠与休闲 ===================== */}
          {tab === "lounge" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>花花桌宠与休闲娱乐</h2>
                <p className={s.secDesc}>召唤金渐层小猫「花花」陪你剪辑，休息时也可以玩局小游戏或看会儿影片。</p>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>桌面宠物快捷开关</div>
                <div className={s.groupBox}>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>启用花花桌宠伴侣</div>
                      <div className={s.rowDesc}>在右下角或桌面顶层召唤金渐层小猫花花，支持拖拽与双击互动</div>
                    </div>
                    <div className={s.rowControl}>
                      <Switch
                        checked={Boolean(petCfg?.enabled)}
                        onChange={(v) => {
                          void updatePet({ enabled: v });
                        }}
                      />
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>更多角色、动作与缩放设置</div>
                      <div className={s.rowDesc}>切换 478 项角色形象、调整 120–360px 体型与互动动作</div>
                    </div>
                    <div className={s.rowControl}>
                      <Button size="sm" icon={<PawPrint />} onClick={() => navigate("desktop-pet")}>
                        打开桌宠工坊
                      </Button>
                    </div>
                  </div>
                </div>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>休闲娱乐快捷入口</div>
                <div className={s.quickGrid}>
                  <button type="button" className={s.quickCard} onClick={() => navigate("entertainment-suite", { sub: { tab: "games" } })}>
                    <span className={s.quickIcon}>
                      <Gamepad2 />
                    </span>
                    <span className={s.quickMain}>
                      <div className={s.quickTitle}>单机游戏大厅</div>
                      <div className={s.quickDesc}>斗地主、大富翁、坦克大战、FC 517卡带与红警2</div>
                    </span>
                    <ChevronRight size={16} className="hh-subtle" />
                  </button>
                  <button type="button" className={s.quickCard} onClick={() => navigate("entertainment-suite", { sub: { tab: "film" } })}>
                    <span className={s.quickIcon}>
                      <Monitor />
                    </span>
                    <span className={s.quickMain}>
                      <div className={s.quickTitle}>花花影视全屏影院</div>
                      <div className={s.quickDesc}>看片与本地视频播放</div>
                    </span>
                    <ChevronRight size={16} className="hh-subtle" />
                  </button>
                </div>
              </div>
            </>
          )}

          {/* ===================== 5. 客服、反馈与教程 ===================== */}
          {tab === "help" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>在线客服、联系我们与问题反馈</h2>
                <p className={s.secDesc}>与站长实时在线沟通、查询官方联系方式与商务留言、提交 Bug 接收修复回执。</p>
              </div>
              <div className={s.quickGrid}>
                <button type="button" className={s.quickCard} onClick={() => openSheet("live-support")}>
                  <span className={s.quickIcon}>
                    <Headset />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>实时联系站长（在线客服）</div>
                    <div className={s.quickDesc}>打开双向 WebSocket 实时客服会话，支持发送文字与现场截图</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => openSheet("contact-us")}>
                  <span className={s.quickIcon}>
                    <Mail />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>联系我们与商务合作</div>
                    <div className={s.quickDesc}>查看官方客服微信、QQ 群、邮箱与服务时间，或提交合作咨询工单</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => navigate("bug-feedback")}>
                  <span className={s.quickIcon}>
                    <Bug />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>Bug 反馈与修复回执</div>
                    <div className={s.quickDesc}>带环境诊断与截图提交问题，实时接收站长处理进度与回执</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => openSheet("announcement")}>
                  <span className={s.quickIcon}>
                    <Megaphone />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>系统公告与跑马灯</div>
                    <div className={s.quickDesc}>查看最新全站公告通知；站长亦可在此或站长后台直接撰写发布公告</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => navigate("usage-guide")}>
                  <span className={s.quickIcon}>
                    <BookMarked />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>使用教程</div>
                    <div className={s.quickDesc}>各功能操作步骤</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
              </div>
            </>
          )}

          {/* ===================== 6. 管理后台（仅管理员角色可见） ===================== */}
          {tab === "admin" && isStrictAdmin && (
            <SettingsSectionBoundary sectionKey="admin" onRetry={() => setLazyRetrySeq((n) => n + 1)}>
              <Suspense fallback={<LoadingBlock rows={6} />}>
                <AdminSettingsLazy
                  key={`admin:${lazyRetrySeq}`}
                  tool={{
                    id: "admin-settings",
                    group: "生态与管理",
                    name: "管理后台",
                    icon: "",
                    def: null,
                    space: "eco",
                    Icon: SlidersHorizontal,
                    short: "管理后台",
                    featured: false,
                  }}
                />
              </Suspense>
            </SettingsSectionBoundary>
          )}

          {/* ===================== 7. 关于花花 ===================== */}
          {tab === "about" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>关于花花工具箱</h2>
                <p className={s.secDesc}>以作者的金渐层小猫「花花」命名，愿每次创作都有温暖陪伴。</p>
              </div>

              <div className={s.aboutHero}>
                <HuahuaCat mood="curious" className={s.aboutPic} />
                <div>
                  <div className={s.aboutTitle}>
                    <span>花花工具箱</span>
                    {(updaterCurrentVersion || health?.version) && (
                      <Badge tone="neutral">v{updaterCurrentVersion || health?.version}</Badge>
                    )}
                    {hasNewUpdate && (
                      <Badge tone="accent" dot>
                        {latestUpdateVersion ? `发现新版本 v${latestUpdateVersion}` : "发现新版本"}
                      </Badge>
                    )}
                  </div>
                  <p className={s.aboutStory}>
                    「花花」是一只圆脸、绿眼睛、毛茸茸的金渐层小猫。这套工具箱因花花而生，把短剧与漫剧创作者每天要用到的剪辑、剧本、AI 创作、无限画布和好友即时通讯装进一个清爽专注、自由切换中屏与全屏的创作工作台里，希望每一位使用它的人，都能记住这只可爱的金渐层小猫。
                  </p>
                  <div className="hh-row-wrap" style={{ marginTop: 14 }}>
                    <Button variant="primary" size="sm" icon={<RefreshCw />} onClick={() => openSheet("check-update")}>
                      {hasNewUpdate ? "立即查看并更新" : "检查更新"}
                    </Button>
                    <Button size="sm" onClick={() => openSheet("announcement")}>
                      查看系统公告
                    </Button>
                  </div>
                </div>
              </div>

              <div className={s.groupBox}>
                <div className={s.row}>
                  <div className={s.rowMain}>
                    <div className={s.rowTitle}>运行内核</div>
                  </div>
                  <div className="hh-mono hh-muted">{health?.mode === "server" ? "云端服务" : "本机"}</div>
                </div>
                {health?.dataDir && (
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>本地数据目录</div>
                      <div className="hh-mono hh-xs hh-subtle hh-selectable">{health.dataDir}</div>
                    </div>
                    <Button
                      size="sm"
                      icon={<Copy />}
                      onClick={async () => {
                        await copyText(health.dataDir || "");
                        toast.success("已复制数据目录路径");
                      }}
                    >
                      复制路径
                    </Button>
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </div>

      <Dialog
        open={salaryOpen}
        onClose={() => setSalaryOpen(false)}
        title="下班提醒与薪资配置"
        description="支持午休自动防双扣核算、下班前暖焦 TopMost 离屏倒计时小窗与定时提醒"
        icon={<Clock />}
        size="lg"
      >
        {salaryOpen && <SettingsSalaryDialogBody />}
      </Dialog>
    </div>
  );
}
