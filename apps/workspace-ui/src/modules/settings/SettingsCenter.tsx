import { Component, Suspense, lazy, useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
  AlertTriangle,
  BookMarked,
  Bug,
  Camera,
  Check,
  ChevronDown,
  ChevronRight,
  Clock,
  Cloud,
  Copy,
  Cpu,
  CreditCard,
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
import { ACCENTS, usePrefs, type Appearance, type StageSize } from "@/core/prefs";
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
  Segmented,
  Switch,
  Textarea,
  toast,
  useFilePicker,
} from "@/ui";
import { SalaryCard } from "@/modules/workspace/home/SalaryCard";
import { useHomeStudio } from "@/modules/workspace/home/useHomeStudio";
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

export type SettingsTab = "profile" | "general" | "account" | "team" | "runtime" | "lounge" | "help" | "admin" | "about";

const NAV_ITEMS: Array<{
  id: SettingsTab;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  sepBefore?: boolean;
  adminOnly?: boolean;
}> = [
  { id: "profile", label: "个人资料", icon: User },
  { id: "general", label: "通用与外观", icon: Palette },
  { id: "account", label: "账号与授权", icon: ShieldCheck },
  { id: "team", label: "团队模式与费用", icon: Users },
  { id: "runtime", label: "运行库与外置软件", icon: Cpu },
  { id: "lounge", label: "桌宠与休闲", icon: PawPrint },
  { id: "help", label: "客服、反馈与教程", icon: BookMarked },
  { id: "admin", label: "管理后台", icon: SlidersHorizontal, sepBefore: true, adminOnly: true },
  { id: "about", label: "关于花花", icon: Heart },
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

  const handleChangePassword = async (e?: FormEvent) => {
    e?.preventDefault();
    if (!oldPassword || !newPassword) {
      toast.warning("请填写当前旧密码与新密码");
      return;
    }
    if (newPassword.length < 6) {
      toast.warning("新密码长度不能少于 6 位");
      return;
    }
    if (newPassword !== confirmPassword) {
      toast.warning("两次输入的新密码不一致");
      return;
    }
    setSavingPw(true);
    try {
      const res = await api<{ ok?: boolean; user?: AuthUser; token?: string }>("/api/v1/auth/password", {
        method: "POST",
        body: {
          oldPassword,
          newPassword,
        },
      });
      // 修改密码后后端签发了新版本 token，自动写回连接会话保持在线
      if (res?.token) {
        useConn.getState().setConn({
          token: res.token,
          user: res.user || useConn.getState().user,
        });
      } else if (res?.user) {
        useConn.getState().setConn({ user: res.user });
      }
      setOldPassword("");
      setNewPassword("");
      setConfirmPassword("");
      setPwOpen(false);
      toast.success("登录密码已更新，当前会话已自动续签");
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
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
              {isRemote ? "云端服务" : "本机微内核"}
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

      {/* 账号安全：修改密码折叠卡 */}
      <div className={s.group}>
        <div className={s.groupLabel}>账号安全</div>
        <div className={s.groupBox}>
          <button type="button" className={s.pwToggle} onClick={() => setPwOpen((v) => !v)}>
            <div className="hh-row hh-gap-2">
              <KeyRound size={16} className="hh-accent" />
              <div>
                <div className={s.rowTitle}>修改登录密码</div>
                <div className={s.rowDesc}>定期更换密码可提升账号安全性，修改后自动签发新令牌</div>
              </div>
            </div>
            {pwOpen ? <ChevronDown size={16} className="hh-subtle" /> : <ChevronRight size={16} className="hh-subtle" />}
          </button>

          {pwOpen && (
            <form className={s.pwBody} onSubmit={handleChangePassword}>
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
              <div className="hh-row" style={{ justifyContent: "flex-end" }}>
                <Button type="button" variant="ghost" onClick={() => setPwOpen(false)}>
                  收起
                </Button>
                <Button type="submit" variant="primary" icon={<KeyRound />} loading={savingPw}>
                  确认修改密码
                </Button>
              </div>
            </form>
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

  useEffect(() => {
    if (tab === "admin" && !isStrictAdmin) {
      setTab("general");
    }
  }, [tab, isStrictAdmin]);

  const modes: Array<{ id: Appearance; label: string; icon: React.ReactNode; previewCls: string }> = [
    { id: "dark", label: "深色模式", icon: <Moon size={14} />, previewCls: s.modePreviewDark },
    { id: "light", label: "奶油浅色", icon: <Sun size={14} />, previewCls: s.modePreviewLight },
    { id: "system", label: "跟随系统", icon: <Monitor size={14} />, previewCls: s.modePreviewAuto },
  ];

  return (
    <div className={s.shell}>
      <aside className={s.nav} aria-label="设置选项">
        <div className={s.navHead}>
          <div className={s.navTitle}>设置</div>
          <div className={s.navSub}>个人资料、外观、运行库与系统偏好</div>
        </div>
        {visibleNavItems.map((item) => {
          const Icon = item.icon;
          const active = tab === item.id;
          return (
            <div key={item.id}>
              {item.sepBefore && <div className={s.navSep} />}
              <button className={clsx(s.navItem, active && s.navItemActive)} onClick={() => setTab(item.id)}>
                <Icon />
                <span style={{ flex: 1 }}>{item.label}</span>
                {item.adminOnly && isStrictAdmin && <Badge tone="accent">管理</Badge>}
                {item.id === "about" && hasNewUpdate && <Badge tone="accent">新版本</Badge>}
              </button>
            </div>
          );
        })}
      </aside>

      <div className={s.content}>
        <div className={clsx(s.inner, (tab === "admin" || tab === "runtime" || tab === "team") && s.innerWide)}>
          {/* ===================== 0. 个人资料 ===================== */}
          {tab === "profile" && <ProfileSettingsPanel />}

          {/* ===================== 1. 通用与外观 ===================== */}
          {tab === "general" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>通用与外观</h2>
                <p className={s.secDesc}>统一管理外观模式、主题强调色、侧栏布局与工作台偏好。</p>
              </div>

              <div className={s.group}>
                <div className={s.groupLabel}>外观模式</div>
                <div className={s.groupBox}>
                  <div className={s.modeGrid}>
                    {modes.map((m) => (
                      <button
                        key={m.id}
                        type="button"
                        className={clsx(s.modeCard, appearance === m.id && s.modeCardActive)}
                        onClick={() => setAppearance(m.id)}
                      >
                        <div className={clsx(s.modePreview, m.previewCls)}>
                          <div className={s.mpSide}>
                            <div className={s.mpDot} />
                            <div className={s.mpBar} />
                            <div className={s.mpBar} style={{ width: "55%" }} />
                          </div>
                          <div className={s.mpBody}>
                            <div className={s.mpBar} style={{ width: "50%" }} />
                            <div className={s.mpBar} style={{ height: 22, width: "100%" }} />
                            <div className={s.mpDot} style={{ width: "36%" }} />
                          </div>
                        </div>
                        <div className={s.modeFoot}>
                          <span className="hh-row hh-gap-1">
                            {m.icon}
                            {m.label}
                          </span>
                          {appearance === m.id && <Check size={15} style={{ color: "var(--accent)" }} />}
                        </div>
                      </button>
                    ))}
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
                      <div className={s.rowDesc}>中屏保留板块子工具快切条，全屏 100% 沉浸铺满（快捷键 Alt+F，切换零重载）</div>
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
                      <div className={s.rowTitle}>下班提醒与薪资配置</div>
                      <div className={s.rowDesc}>配置秒薪计费、下班前暖焦 TopMost 离屏倒计时浮窗与提醒开关</div>
                    </div>
                    <div className={s.rowControl}>
                      <Button size="sm" variant="soft" icon={<Clock size={13} />} onClick={() => setSalaryOpen(true)}>
                        打开配置
                      </Button>
                      <Switch checked={offWork} onChange={setOffWork} />
                    </div>
                  </div>
                  <div className={s.row}>
                    <div className={s.rowMain}>
                      <div className={s.rowTitle}>花花星点开屏动画</div>
                      <div className={s.rowDesc}>启动时播放星尘汇聚花花与身份确认开屏动画（支持按 Esc 随时跳过，亦可立即重播或查看分镜台）</div>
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

          {/* ===================== 2. 账号与授权 ===================== */}
          {tab === "account" && (
            <>
              <div className={s.secHead}>
                <h2 className={s.secTitle}>账号与授权</h2>
                <p className={s.secDesc}>管理当前身份、会员积分钱包与一机一码设备绑定状态。</p>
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
                        <Badge tone="accent">{membership?.plan?.name || "免费体验版"}</Badge>
                      </div>
                      <div className={s.rowDesc}>当前可用积分：{points} · 机器码：{mid}</div>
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
                    <div className={s.quickTitle}>会员与积分中心</div>
                    <div className={s.quickDesc}>查看套餐权益、双账本流水与离线租约</div>
                  </span>
                  <ChevronRight size={16} className="hh-subtle" />
                </button>
                <button type="button" className={s.quickCard} onClick={() => navigate("recharge-center")}>
                  <span className={s.quickIcon}>
                    <CreditCard />
                  </span>
                  <span className={s.quickMain}>
                    <div className={s.quickTitle}>充值与卡密兑换</div>
                    <div className={s.quickDesc}>五渠道扫码支付充值积分与兑换卡密</div>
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
              <Suspense fallback={<LoadingBlock rows={6} label="正在加载运行库与外置软件中心" />}>
                <RuntimeHubPanelLazy key={`runtime:${lazyRetrySeq}`} />
              </Suspense>
            </SettingsSectionBoundary>
          )}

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
                      <div className={s.quickDesc}>本地成片倍速播放器与独立 LibVLC 影院客户端</div>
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
                <p className={s.secDesc}>与站长实时在线沟通、查询官方联系方式与商务留言、提交 Bug 接收修复回执，或查阅离线使用手册。</p>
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
                    <div className={s.quickTitle}>新电脑使用教程</div>
                    <div className={s.quickDesc}>离线完整图文手册：一机一码、831、剪映与自检清单</div>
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
                  <div className="hh-mono hh-muted">{health?.mode === "server" ? "云端服务" : "本机微内核"}</div>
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
