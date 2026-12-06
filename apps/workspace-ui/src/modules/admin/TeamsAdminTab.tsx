import { useCallback, useEffect, useState } from "react";
import {
  ArrowRightLeft,
  Coins,
  Copy,
  Crown,
  Gift,
  Plus,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Users,
} from "lucide-react";
import { api, errMsg } from "@/core/api";
import { copyText, fmtDateTime, fmtPoints } from "@/core/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Field,
  FormGrid,
  Input,
  LoadingBlock,
  Panel,
  Select,
  Table,
  toast,
  type Column,
} from "@/ui";
import { discountLabel, fen, type TeamSummaryView } from "@/features/account/commerce";
import type { AdminUserItem } from "./types";
import s from "./admin.module.css";

interface TeamsAdminTabProps {
  users: AdminUserItem[];
}

export function TeamsAdminTab({ users }: TeamsAdminTabProps) {
  const [teams, setTeams] = useState<TeamSummaryView[]>([]);
  const [scale, setScale] = useState(1000000);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  // 新建小组并指派统一负责人
  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [leaderUserId, setLeaderUserId] = useState("");
  const [leaderUsername, setLeaderUsername] = useState("");
  const [grantPoints, setGrantPoints] = useState("1000");
  const [grantBonusYuan, setGrantBonusYuan] = useState("0");
  const [discountBps, setDiscountBps] = useState("8500");
  const [creating, setCreating] = useState(false);

  // 管理员向小组资金池下发积分/赠金
  const [grantTarget, setGrantTarget] = useState<TeamSummaryView | null>(null);
  const [topupPoints, setTopupPoints] = useState("500");
  const [topupBonusYuan, setTopupBonusYuan] = useState("0");
  const [topupNote, setTopupNote] = useState("官方后台团队算力下发");
  const [granting, setGranting] = useState(false);

  // 变更统一负责人
  const [transferTarget, setTransferTarget] = useState<TeamSummaryView | null>(null);
  const [newLeaderUsername, setNewLeaderUsername] = useState("");
  const [transferring, setTransferring] = useState(false);

  const [busyTeamId, setBusyTeamId] = useState("");

  const loadTeams = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await api.get<{ teams?: TeamSummaryView[]; scale?: number }>("/api/v1/admin/teams");
      setTeams(res?.teams || []);
      if (res?.scale) setScale(res.scale);
    } catch (e) {
      setError(e instanceof Error ? e : new Error(errMsg(e)));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadTeams();
  }, [loadTeams]);

  const handleCreateTeam = async () => {
    if (!name.trim()) {
      toast.warning("请输入小组名称");
      return;
    }
    if (!leaderUserId && !leaderUsername.trim()) {
      toast.warning("请选择或输入小组统一负责人账号");
      return;
    }
    setCreating(true);
    try {
      const pts = Math.max(0, parseInt(grantPoints || "0", 10) || 0);
      const bonusFen = Math.max(0, Math.round((parseFloat(grantBonusYuan || "0") || 0) * 100));
      const disc = Math.min(10000, Math.max(1000, parseInt(discountBps || "10000", 10) || 10000));
      await api.post("/api/v1/admin/teams/create", {
        name: name.trim(),
        description: desc.trim(),
        leaderUserId,
        leaderUsername: leaderUsername.trim(),
        adminGrantPoints: pts,
        adminGrantBonusFen: bonusFen,
        discountBps: disc,
      });
      toast.success(`已开设小组「${name.trim()}」并指派统一负责人`);
      setShowCreate(false);
      setName("");
      setDesc("");
      await loadTeams();
    } catch (e) {
      toast.error(errMsg(e), { title: "创建小组失败" });
    } finally {
      setCreating(false);
    }
  };

  const handleAdminGrant = async () => {
    if (!grantTarget) return;
    const pts = Math.max(0, parseInt(topupPoints || "0", 10) || 0);
    const bonusFen = Math.max(0, Math.round((parseFloat(topupBonusYuan || "0") || 0) * 100));
    if (pts <= 0 && bonusFen <= 0) {
      toast.warning("请至少填写大于 0 的发放积分或赠金金额");
      return;
    }
    setGranting(true);
    try {
      await api.post("/api/v1/admin/teams/grant", {
        teamId: grantTarget.id,
        points: pts,
        bonusFen,
        note: topupNote.trim() || "平台管理员发放团队算力",
      });
      toast.success(`已向小组「${grantTarget.name}」共享池发放算力`);
      setGrantTarget(null);
      await loadTeams();
    } catch (e) {
      toast.error(errMsg(e), { title: "发放失败" });
    } finally {
      setGranting(false);
    }
  };

  const handleToggleStatus = async (t: TeamSummaryView) => {
    const nextStatus = t.status === "active" ? "suspended" : "active";
    setBusyTeamId(t.id);
    try {
      await api.post("/api/v1/admin/teams/status", {
        teamId: t.id,
        name: t.name,
        description: t.description || "",
        status: nextStatus,
        discountBps: t.discountBps,
      });
      toast.success(nextStatus === "active" ? `已恢复启用小组「${t.name}」` : `已冻结停用小组「${t.name}」`);
      await loadTeams();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyTeamId("");
    }
  };

  const handleTransferLeader = async () => {
    if (!transferTarget || !newLeaderUsername.trim()) {
      toast.warning("请填写新统一负责人的用户名或用户 ID");
      return;
    }
    setTransferring(true);
    try {
      const acc = newLeaderUsername.trim();
      await api.post("/api/v1/teams/leader/transfer", {
        teamId: transferTarget.id,
        newLeaderUsername: acc,
        newLeaderUserId: acc.startsWith("usr_") ? acc : "",
      });
      toast.success(`已将小组「${transferTarget.name}」统一负责人变更为 ${acc}`);
      setTransferTarget(null);
      setNewLeaderUsername("");
      await loadTeams();
    } catch (e) {
      toast.error(errMsg(e), { title: "变更负责人失败" });
    } finally {
      setTransferring(false);
    }
  };

  const columns: Column<TeamSummaryView>[] = [
    {
      key: "name",
      title: "小组名称 / 邀请码",
      render: (t) => (
        <div className="hh-col hh-gap-1">
          <span className="hh-row hh-gap-1">
            <strong>{t.name}</strong>
            <Badge tone={t.status === "active" ? "success" : "danger"} dot>
              {t.status === "active" ? "运行中" : "已停用"}
            </Badge>
          </span>
          <span className="hh-row hh-gap-1 hh-xs hh-subtle">
            <code>{t.inviteCode}</code>
            {t.inviteCode && (
              <Button
                size="sm"
                variant="ghost"
                icon={<Copy size={11} />}
                onClick={async () => {
                  await copyText(t.inviteCode || "");
                  toast.success("已复制小组邀请码");
                }}
              >
                复制
              </Button>
            )}
          </span>
        </div>
      ),
    },
    {
      key: "leader",
      title: "统一负责人",
      render: (t) => (
        <div className="hh-col hh-gap-1">
          <span className="hh-row hh-gap-1">
            <Crown size={13} style={{ color: "var(--accent-text)" }} />
            <strong>{t.leaderName}</strong>
          </span>
          <code className="hh-xs hh-subtle">{t.leaderUserId}</code>
        </div>
      ),
    },
    {
      key: "members",
      title: "规模 / 折扣",
      width: 130,
      render: (t) => (
        <div className="hh-col hh-gap-1">
          <span>{t.memberCount} 名成员</span>
          <Badge tone="info">{discountLabel(t.discountBps)}</Badge>
        </div>
      ),
    },
    {
      key: "pool",
      title: "共享池可用 / 累计消耗",
      numeric: true,
      render: (t) => (
        <div className="hh-col hh-gap-1">
          <strong className="hh-accent">{fmtPoints(t.poolAvailableMicros, scale)} 积分</strong>
          <span className="hh-xs hh-subtle">
            已消耗 {fmtPoints(t.totalConsumedMicros, scale)}
            {t.giftBalanceFen ? ` · 赠金 ¥${fen(t.giftBalanceFen)}` : ""}
          </span>
        </div>
      ),
    },
    {
      key: "createdAt",
      title: "创建时间",
      width: 145,
      render: (t) => <span className="hh-xs hh-muted">{fmtDateTime(t.createdAt)}</span>,
    },
    {
      key: "actions",
      title: "后台管控",
      width: 245,
      render: (t) => (
        <div className={s.inlineActions}>
          <Button size="sm" variant="soft" icon={<Gift size={13} />} onClick={() => setGrantTarget(t)}>
            发算力
          </Button>
          <Button size="sm" icon={<ArrowRightLeft size={13} />} onClick={() => setTransferTarget(t)}>
            换负责人
          </Button>
          <Button
            size="sm"
            variant={t.status === "active" ? "danger-ghost" : "primary"}
            icon={t.status === "active" ? <ShieldAlert size={13} /> : <ShieldCheck size={13} />}
            loading={busyTeamId === t.id}
            onClick={() => handleToggleStatus(t)}
          >
            {t.status === "active" ? "冻结" : "启用"}
          </Button>
        </div>
      ),
    },
  ];

  if (loading) {
    return (
      <Panel title="小组与统一负责人管理">
        <LoadingBlock rows={5} />
      </Panel>
    );
  }
  if (error) return <ErrorState error={error} onRetry={loadTeams} />;

  return (
    <div className={s.stack}>
      <Panel
        title={`全平台团队小组与统一负责人总控 (${teams.length})`}
        subtitle="支持平台直接开设小组、指派或更换统一负责人、向小组共享资金池发放算力积分与赠金"
        icon={<Users />}
        actions={
          <div className="hh-row hh-gap-1">
            <Button size="sm" icon={<RefreshCw />} onClick={loadTeams}>
              刷新列表
            </Button>
            <Button size="sm" variant="primary" icon={<Plus />} onClick={() => setShowCreate(true)}>
              后台开设小组并指派负责人
            </Button>
          </div>
        }
        flush
      >
        {teams.length === 0 ? (
          <EmptyState
            icon={<Users />}
            title="当前暂无团队小组"
            description="管理员可点击右上角直接创建团队小组并指派统一负责人，用户也可在会员中心自助建组"
            action={
              <Button variant="primary" icon={<Plus />} onClick={() => setShowCreate(true)}>
                开设首个团队小组
              </Button>
            }
          />
        ) : (
          <Table flush compact columns={columns} data={teams} rowKey={(t) => t.id} />
        )}
      </Panel>

      {/* 弹窗 1：管理员开设小组 */}
      {showCreate && (
        <Dialog
          open
          size="md"
          icon={<Users size={18} />}
          title="后台开设团队小组并指派统一负责人"
          onClose={() => setShowCreate(false)}
          footer={
            <>
              <Button onClick={() => setShowCreate(false)}>取消</Button>
              <Button variant="primary" loading={creating} onClick={handleCreateTeam}>
                立即创建并发放算力
              </Button>
            </>
          }
        >
          <div className="hh-col hh-gap-3">
            <Field label="小组名称" required>
              <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="例如：A级短剧核心导演组" />
            </Field>
            <Field label="小组说明（选填）">
              <Input value={desc} onChange={(e) => setDesc(e.target.value)} placeholder="备注团队业务归属" />
            </Field>
            <FormGrid cols={2}>
              <Field label="从已有账号选择统一负责人">
                <Select
                  value={leaderUserId}
                  onChange={(e) => setLeaderUserId(e.target.value)}
                  options={[
                    { value: "", label: "— 手动输入下方用户名 —" },
                    ...users.map((u) => ({
                      value: u.id,
                      label: `${u.displayName || u.username} (@${u.username})`,
                    })),
                  ]}
                />
              </Field>
              <Field label="或直接输入负责人用户名">
                <Input
                  value={leaderUsername}
                  onChange={(e) => setLeaderUsername(e.target.value)}
                  placeholder="username / usr_xxx"
                />
              </Field>
            </FormGrid>
            <FormGrid cols={3}>
              <Field label="初始下发池积分">
                <Input type="number" min={0} value={grantPoints} onChange={(e) => setGrantPoints(e.target.value)} />
              </Field>
              <Field label="初始团队赠金 (元)">
                <Input type="number" min={0} value={grantBonusYuan} onChange={(e) => setGrantBonusYuan(e.target.value)} />
              </Field>
              <Field label="团队算力折扣">
                <Select
                  value={discountBps}
                  onChange={(e) => setDiscountBps(e.target.value)}
                  options={[
                    { value: "10000", label: "原价 (10000 bps)" },
                    { value: "9000", label: "9.0 折 (9000 bps)" },
                    { value: "8500", label: "8.5 折 (8500 bps)" },
                    { value: "8000", label: "8.0 折 (8000 bps)" },
                    { value: "7500", label: "7.5 折 (7500 bps)" },
                  ]}
                />
              </Field>
            </FormGrid>
          </div>
        </Dialog>
      )}

      {/* 弹窗 2：发放团队算力与赠金 */}
      {grantTarget && (
        <Dialog
          open
          size="md"
          icon={<Coins size={18} />}
          title={`向「${grantTarget.name}」共享资金池发放算力`}
          onClose={() => setGrantTarget(null)}
          footer={
            <>
              <Button onClick={() => setGrantTarget(null)}>取消</Button>
              <Button variant="primary" loading={granting} onClick={handleAdminGrant}>
                确认入池
              </Button>
            </>
          }
        >
          <div className="hh-col hh-gap-3">
            <FormGrid cols={2}>
              <Field label="发放共享永久积分">
                <Input type="number" min={0} value={topupPoints} onChange={(e) => setTopupPoints(e.target.value)} />
              </Field>
              <Field label="发放团队赠金 (元)">
                <Input type="number" min={0} value={topupBonusYuan} onChange={(e) => setTopupBonusYuan(e.target.value)} />
              </Field>
            </FormGrid>
            <Field label="后台审计备注">
              <Input value={topupNote} onChange={(e) => setTopupNote(e.target.value)} />
            </Field>
          </div>
        </Dialog>
      )}

      {/* 弹窗 3：指派/更换统一负责人 */}
      {transferTarget && (
        <Dialog
          open
          size="sm"
          icon={<ArrowRightLeft size={18} />}
          title={`变更「${transferTarget.name}」统一负责人`}
          description={`当前负责人：${transferTarget.leaderName}`}
          onClose={() => setTransferTarget(null)}
          footer={
            <>
              <Button onClick={() => setTransferTarget(null)}>取消</Button>
              <Button variant="primary" loading={transferring} onClick={handleTransferLeader}>
                确认变更负责人
              </Button>
            </>
          }
        >
          <Field label="新统一负责人用户名或用户 ID" required>
            <Input
              autoFocus
              value={newLeaderUsername}
              onChange={(e) => setNewLeaderUsername(e.target.value)}
              placeholder="请输入目标用户的登录用户名"
            />
          </Field>
        </Dialog>
      )}
    </div>
  );
}
