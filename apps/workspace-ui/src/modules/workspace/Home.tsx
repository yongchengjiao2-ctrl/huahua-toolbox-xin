import { useEffect, useMemo, useState } from "react";
import {
  BarChart3,
  BookOpen,
  Boxes,
  CheckSquare,
  Clock,
  Coins,
  Film,
  FolderKanban,
  Gem,
  Layers,
  NotebookPen,
  Palette,
  Plus,
  RefreshCw,
  TrendingUp,
  UserPlus,
  Users,
  Zap,
} from "lucide-react";
import { api, errMsg, qs } from "@/core/api";
import { useConn } from "@/core/conn";
import { navigate } from "@/core/router";
import { useSession } from "@/core/session";
import type { ToolPageProps } from "@/registry/tools";
import {
  Avatar,
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Page,
  PageHeader,
  Panel,
  Select,
  StatCard,
  toast,
} from "@/ui";
import { useCollabProjectStore, type DramaProject } from "@/modules/canvas/projectStore";
import { SalaryCard } from "./home/SalaryCard";
import { useHomeStudio } from "./home/useHomeStudio";
import { todayStr } from "./shared";

interface DailyTaskSummary {
  id: string;
  approved?: boolean;
  checkedAt?: string | null;
}

const QUICK_TOOLS = [
  { id: "overseas-ranking", label: "榜单选品", icon: <TrendingUp size={14} /> },
  { id: "drama-metrics", label: "热度日报", icon: <BarChart3 size={14} /> },
  { id: "cost-ledger", label: "费用核算", icon: <Coins size={14} /> },
  { id: "drama-registry", label: "剧集台账", icon: <BookOpen size={14} /> },
  { id: "daily-work", label: "今日任务", icon: <CheckSquare size={14} /> },
  { id: "personal-memo", label: "备忘录", icon: <NotebookPen size={14} /> },
  { id: "831-add-script", label: "831 助手", icon: <Zap size={14} /> },
  { id: "skill-hub", label: "资产库", icon: <Boxes size={14} /> },
  { id: "recharge-center", label: "充值中心", icon: <Gem size={14} /> },
] as const;

export default function Home(_props: ToolPageProps) {
  const user = useConn((s) => s.user);
  const membership = useSession((s) => s.membership);
  const studio = useHomeStudio();

  const {
    projects,
    loading: projectsLoading,
    loadProjects,
    selectProjectEpisode,
    createProject,
    upsertMember,
  } = useCollabProjectStore();

  const [pendingTasks, setPendingTasks] = useState(0);
  const [totalTasks, setTotalTasks] = useState(0);

  // 新建项目弹窗
  const [createOpen, setCreateOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newTotalEps, setNewTotalEps] = useState("20");
  const [newRatio, setNewRatio] = useState("9:16");
  const [newMembers, setNewMembers] = useState("");
  const [creating, setCreating] = useState(false);

  // 成员管理弹窗
  const [memberProject, setMemberProject] = useState<DramaProject | null>(null);
  const [memberUsername, setMemberUsername] = useState("");
  const [memberRole, setMemberRole] = useState<"editor" | "commenter" | "viewer">("editor");
  const [savingMember, setSavingMember] = useState(false);

  // 下班秒薪弹窗
  const [salaryOpen, setSalaryOpen] = useState(false);

  const loadDashboard = async () => {
    await Promise.all([
      loadProjects(),
      api<{ tasks?: DailyTaskSummary[] }>(`/api/v1/studio/daily-work${qs({ date: todayStr() })}`, {
        skipAuthPrompt: true,
        skipLicensePrompt: true,
      })
        .then((res) => {
          const list = Array.isArray(res?.tasks) ? res.tasks : [];
          setTotalTasks(list.length);
          setPendingTasks(list.filter((t) => !t.approved).length);
        })
        .catch(() => {
          setTotalTasks(0);
          setPendingTasks(0);
        }),
    ]);
  };

  useEffect(() => {
    loadDashboard();
  }, []);

  // 同步当前正在查看成员的项目引用
  const activeMemberProject = useMemo(() => {
    if (!memberProject) return null;
    return projects.find((p) => p.id === memberProject.id) || memberProject;
  }, [memberProject, projects]);

  const totalEpisodeCanvasCount = useMemo(() => {
    return projects.reduce((acc, p) => {
      const opened = Object.keys(p.episodes || {}).length;
      return acc + Math.max(opened, p.totalEpisodes || 0);
    }, 0);
  }, [projects]);

  const credits = Number(membership?.credits ?? membership?.balance ?? 0);

  const handleOpenEpisode = (projectId: string, epNo: number) => {
    selectProjectEpisode(projectId, epNo);
    navigate("yingce-collab-canvas");
  };

  const handleCreateProject = async () => {
    const title = newTitle.trim();
    if (!title) {
      toast.warning("请填写剧名");
      return;
    }
    setCreating(true);
    try {
      const members = newMembers
        .split(/[\s,，、]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const created = await createProject({
        title,
        totalEpisodes: Math.max(1, Math.min(200, Number(newTotalEps) || 20)),
        aspectRatio: newRatio,
        memberUsernames: members,
      });
      toast.success(`已创建《${created.title}》`);
      setCreateOpen(false);
      setNewTitle("");
      setNewMembers("");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const handleAddMember = async () => {
    if (!activeMemberProject) return;
    const uname = memberUsername.trim();
    if (!uname) {
      toast.warning("请输入成员账号用户名");
      return;
    }
    setSavingMember(true);
    try {
      await upsertMember({
        projectId: activeMemberProject.id,
        username: uname,
        role: memberRole,
      });
      setMemberUsername("");
      toast.success(`已添加 ${uname}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMember(false);
    }
  };

  const handleRemoveMember = async (username: string) => {
    if (!activeMemberProject) return;
    setSavingMember(true);
    try {
      await upsertMember({
        projectId: activeMemberProject.id,
        username,
        role: "viewer",
        remove: true,
      });
      toast.success(`已移除 ${username}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMember(false);
    }
  };

  return (
    <Page width="full">
      <PageHeader
        title="数据汇总"
        description="漫剧项目进度、分集协作入口与今日待办总览"
        icon={<FolderKanban size={18} />}
        badge={user?.displayName || user?.username ? <Badge tone="accent">{user?.displayName || user?.username}</Badge> : null}
        actions={
          <>
            <Button size="sm" icon={<Clock size={14} />} onClick={() => setSalaryOpen(true)}>
              下班计时
            </Button>
            <Button size="sm" icon={<RefreshCw size={14} />} onClick={() => loadDashboard()}>
              刷新
            </Button>
            <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={() => setCreateOpen(true)}>
              新建项目
            </Button>
          </>
        }
      />

      {/* 顶部 4 项核心指标 */}
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))",
          gap: 12,
          marginBottom: 16,
        }}
      >
        <StatCard
          label="在制项目"
          value={projects.length}
          unit="部"
          icon={<Film size={14} />}
          onClick={() => navigate("drama-registry")}
        />
        <StatCard
          label="分集画布"
          value={totalEpisodeCanvasCount}
          unit="集"
          icon={<Layers size={14} />}
          onClick={() => navigate("yingce-collab-canvas")}
        />
        <StatCard
          label="今日待办"
          value={pendingTasks}
          unit={totalTasks > 0 ? `/ ${totalTasks}` : "项"}
          icon={<CheckSquare size={14} />}
          onClick={() => navigate("daily-work")}
        />
        <StatCard
          label="可用积分"
          value={credits}
          unit="点"
          icon={<Gem size={14} />}
          onClick={() => navigate("recharge-center")}
        />
      </div>

      {/* 主体两栏：左漫剧项目与分集 / 右快捷面板 */}
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "minmax(0, 1.65fr) minmax(260px, 1fr)",
          gap: 14,
          alignItems: "start",
        }}
      >
        <Panel
          title="漫剧项目与分集"
          icon={<Palette size={15} />}
          actions={
            <Button size="sm" variant="secondary" icon={<Plus size={13} />} onClick={() => setCreateOpen(true)}>
              新建项目
            </Button>
          }
        >
          {projectsLoading && projects.length === 0 ? (
            <LoadingBlock rows={4} label="加载项目列表" />
          ) : projects.length === 0 ? (
            <EmptyState
              icon={<Film size={24} />}
              title="暂无漫剧项目"
              description="创建漫剧项目后，可按集数与账号成员共享同一块协作画布与剧本。"
              action={
                <Button size="sm" variant="primary" icon={<Plus size={14} />} onClick={() => setCreateOpen(true)}>
                  新建首部项目
                </Button>
              }
            />
          ) : (
            <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
              {projects.map((p) => {
                const memberList = Object.values(p.members || {});
                const openedNos = Object.keys(p.episodes || {})
                  .map((n) => Number(n))
                  .filter((n) => n > 0)
                  .sort((a, b) => a - b);
                const displayEpCount = Math.min(Math.max(openedNos[openedNos.length - 1] || 0, Math.min(p.totalEpisodes || 6, 8)), 12);
                const epNos = Array.from(new Set([...openedNos, ...Array.from({ length: displayEpCount }, (_, i) => i + 1)]))
                  .sort((a, b) => a - b)
                  .slice(0, 12);

                return (
                  <div
                    key={p.id}
                    style={{
                      border: "1px solid var(--border)",
                      borderRadius: "var(--r-md)",
                      padding: 12,
                      background: "var(--surface-2)",
                      display: "flex",
                      flexDirection: "column",
                      gap: 10,
                    }}
                  >
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
                      <div style={{ display: "flex", alignItems: "center", gap: 8, minWidth: 0 }}>
                        <strong style={{ fontSize: 14, color: "var(--text)" }}>《{p.title}》</strong>
                        <Badge tone="neutral">{p.aspectRatio || "9:16"}</Badge>
                        <Badge tone="accent">{p.totalEpisodes || epNos.length} 集</Badge>
                      </div>

                      <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
                        <div style={{ display: "flex", alignItems: "center", gap: 4 }}>
                          {memberList.slice(0, 4).map((m) => (
                            <Avatar key={m.userId || m.username} name={m.displayName || m.username} size={22} />
                          ))}
                          {memberList.length > 4 && <Badge tone="neutral">+{memberList.length - 4}</Badge>}
                        </div>
                        <Button size="sm" variant="ghost" icon={<Users size={13} />} onClick={() => setMemberProject(p)}>
                          成员 ({memberList.length})
                        </Button>
                        <Button
                          size="sm"
                          variant="primary"
                          onClick={() => handleOpenEpisode(p.id, epNos[0] || 1)}
                        >
                          进画布
                        </Button>
                      </div>
                    </div>

                    {/* 分集直达胶囊 */}
                    <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
                      {epNos.map((epNo) => {
                        const ep = p.episodes?.[String(epNo)];
                        const isDone = ep?.status === "done";
                        const isWorking = ep?.status === "working" || Boolean(ep?.roomId);
                        return (
                          <Button
                            key={epNo}
                            size="sm"
                            variant={isDone ? "secondary" : isWorking ? "soft" : "ghost"}
                            onClick={() => handleOpenEpisode(p.id, epNo)}
                          >
                            第{String(epNo).padStart(2, "0")}集
                          </Button>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </Panel>

        <Panel title="快捷面板" icon={<Zap size={15} />}>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "repeat(3, minmax(0, 1fr))",
              gap: 8,
            }}
          >
            {QUICK_TOOLS.map((qt) => (
              <Button
                key={qt.id}
                size="sm"
                variant="secondary"
                icon={qt.icon}
                style={{ justifyContent: "flex-start" }}
                onClick={() => navigate(qt.id)}
              >
                {qt.label}
              </Button>
            ))}
          </div>
        </Panel>
      </div>

      {/* 新建漫剧项目弹窗 */}
      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新建漫剧项目"
        size="sm"
        footer={
          <>
            <Button variant="ghost" onClick={() => setCreateOpen(false)}>
              取消
            </Button>
            <Button variant="primary" loading={creating} onClick={handleCreateProject}>
              创建并入库
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="剧集名称" required style={{ gridColumn: "1 / -1" }}>
            <Input
              value={newTitle}
              onChange={(e) => setNewTitle(e.target.value)}
              placeholder="例如：风雪断魂刀"
              autoFocus
            />
          </Field>
          <Field label="计划总集数">
            <Input
              type="number"
              min={1}
              max={200}
              value={newTotalEps}
              onChange={(e) => setNewTotalEps(e.target.value)}
            />
          </Field>
          <Field label="画面比例">
            <Select
              value={newRatio}
              onChange={(e) => setNewRatio(e.target.value)}
              options={[
                { value: "9:16", label: "9:16 竖屏" },
                { value: "16:9", label: "16:9 横屏" },
                { value: "3:4", label: "3:4" },
                { value: "1:1", label: "1:1" },
              ]}
            />
          </Field>
          <Field label="初始协作账号（可选，空格或逗号分隔）" style={{ gridColumn: "1 / -1" }}>
            <Input
              value={newMembers}
              onChange={(e) => setNewMembers(e.target.value)}
              placeholder="例如：zhangsan, lisi"
            />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 项目成员管理弹窗 */}
      <Dialog
        open={Boolean(activeMemberProject)}
        onClose={() => setMemberProject(null)}
        title={activeMemberProject ? `成员权限 · 《${activeMemberProject.title}》` : "成员权限"}
        size="md"
        footer={
          <Button variant="primary" onClick={() => setMemberProject(null)}>
            完成
          </Button>
        }
      >
        {activeMemberProject && (
          <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
            <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <Input
                value={memberUsername}
                onChange={(e) => setMemberUsername(e.target.value)}
                placeholder="输入团队成员账号用户名"
                style={{ flex: 1 }}
              />
              <Select
                value={memberRole}
                onChange={(e) => setMemberRole(e.target.value as any)}
                style={{ width: 110 }}
                options={[
                  { value: "editor", label: "可编辑" },
                  { value: "commenter", label: "可评论" },
                  { value: "viewer", label: "仅查看" },
                ]}
              />
              <Button size="sm" variant="primary" icon={<UserPlus size={13} />} loading={savingMember} onClick={handleAddMember}>
                添加
              </Button>
            </div>

            <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
              {Object.values(activeMemberProject.members || {}).map((m) => (
                <div
                  key={m.userId || m.username}
                  style={{
                    display: "flex",
                    alignItems: "center",
                    justifyContent: "space-between",
                    padding: "8px 10px",
                    borderRadius: "var(--r-sm)",
                    border: "1px solid var(--border)",
                    background: "var(--surface-2)",
                  }}
                >
                  <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    <Avatar name={m.displayName || m.username} size={24} />
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 600 }}>{m.displayName || m.username}</div>
                      <div style={{ fontSize: 11, color: "var(--text-3)" }}>@{m.username}</div>
                    </div>
                  </div>
                  <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    <Badge tone={m.role === "owner" ? "accent" : "neutral"}>
                      {m.role === "owner" ? "项目负责人" : m.role === "editor" ? "可编辑" : m.role === "commenter" ? "可评论" : "仅查看"}
                    </Badge>
                    {m.role !== "owner" && (
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={savingMember}
                        onClick={() => handleRemoveMember(m.username)}
                      >
                        移除
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </Dialog>

      {/* 下班秒薪计时弹窗 */}
      <Dialog open={salaryOpen} onClose={() => setSalaryOpen(false)} title="下班秒薪计时" size="md">
        <SalaryCard
          salary={studio.salary}
          fetchedAt={studio.fetchedAt}
          loading={studio.loading}
          error={studio.error}
          onReload={() => studio.reload()}
          onUpdated={studio.setSalary}
        />
      </Dialog>
    </Page>
  );
}
