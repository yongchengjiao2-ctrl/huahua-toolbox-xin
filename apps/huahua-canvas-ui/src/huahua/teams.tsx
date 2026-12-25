// HC-09：花花画布的团队来自花花工具箱的团队（小组），由引擎自动同步（见 services/yingce-engine/internal/huahua/teams.go）。
// - 角色：所有者 / 管理员 / 成员（花花团队角色，接口里的 huahuaRole）。
// - 建团队、邀请、移除成员、退出、转让、解散、积分划转：一律请宿主打开工具箱的团队管理（postMessage huahua:open-team）。
// - 团队钱包：显示花花团队积分池（core-engine 直接读花花积分账本回答 /teams/:id/wallet）。
import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Table, Tag } from "antd";
import { Coins, Lock, Users, Vault } from "lucide-react";
import { useOutletContext } from "react-router";
import { PageHeader, TableSurface, WorkspacePage } from "@/components/layout/workspace-page";
import { teamCredits, teamKeys } from "@/lib/team-query-keys";
import { getTeamWallet, listTeamMembers, type TeamMember, type TeamSummary, type TeamWallet } from "@/services/api/teams";
import { useUserStore } from "@/stores/use-user-store";
import { HUAHUA_BRAND } from "./brand";
import { postToHost } from "./host-bridge";

export type HuahuaTeamRole = "owner" | "admin" | "member";
export type HuahuaTeamFields = { huahuaRole?: HuahuaTeamRole; huahuaManaged?: boolean; huahuaTeamId?: string };

export const HUAHUA_TEAM_ROLE_LABELS: Record<HuahuaTeamRole, string> = { owner: "所有者", admin: "管理员", member: "成员" };

/** 团队上的花花角色（没有时按上游 owner / member）。 */
export function huahuaTeamRole(team: Partial<TeamSummary & HuahuaTeamFields> | Partial<TeamMember & HuahuaTeamFields>): HuahuaTeamRole {
    return team.huahuaRole ?? (team.role === "owner" ? "owner" : "member");
}

export function huahuaTeamRoleLabel(team: Partial<TeamSummary & HuahuaTeamFields> | Partial<TeamMember & HuahuaTeamFields>) {
    return HUAHUA_TEAM_ROLE_LABELS[huahuaTeamRole(team)];
}

export const HUAHUA_TEAM_MANAGED_HINT = `团队的创建、邀请、成员与积分在${HUAHUA_BRAND.hostName}「会员中心 → 团队」中管理，画布里的团队会自动同步。`;

/** 请宿主打开工具箱的团队管理；不在工具箱里时给出提示。 */
export function openHuahuaTeamManager(teamId?: string) {
    if (postToHost({ type: "huahua:open-team", teamId: teamId || "" })) return;
    void import("antd").then(({ message }) => message.info(HUAHUA_TEAM_MANAGED_HINT)).catch(() => undefined);
}

export function HuahuaTeamManageButton({ team, type = "default", label = "在工具箱管理团队" }: { team?: Partial<TeamSummary & HuahuaTeamFields>; type?: "default" | "primary"; label?: string }) {
    return (
        <Button type={type} icon={<Users className="size-4" />} onClick={() => openHuahuaTeamManager(team?.huahuaTeamId || team?.id)}>
            {label}
        </Button>
    );
}

/** 成员页：只读名单 + 花花角色；管理操作跳工具箱。 */
export function HuahuaTeamMembersPane() {
    const team = useOutletContext<TeamSummary & HuahuaTeamFields>();
    const userId = useUserStore((state) => state.user?.id) || "";
    const members = useQuery({ queryKey: [...teamKeys.space(userId, team.id), "members"], queryFn: ({ signal }) => listTeamMembers(team.id, signal) });
    const order: Record<HuahuaTeamRole, number> = { owner: 0, admin: 1, member: 2 };
    const rows = [...((members.data as (TeamMember & HuahuaTeamFields)[] | undefined) || [])].sort((a, b) => order[huahuaTeamRole(a)] - order[huahuaTeamRole(b)]);
    return (
        <WorkspacePage>
            <div className="team-pane space-y-5">
                <div className="studio-band team-pane-band">
                    <PageHeader title="团队成员" description={HUAHUA_TEAM_MANAGED_HINT} meta={<span className="app-projects-header-meta">我的角色：{huahuaTeamRoleLabel(team)}</span>} actions={<HuahuaTeamManageButton team={team} type="primary" />} />
                </div>
                {members.isError ? <Alert type="error" showIcon title="成员读取失败" description={members.error.message} action={<Button onClick={() => void members.refetch()}>重试</Button>} /> : null}
                <TableSurface>
                    <Table
                        rowKey="id"
                        loading={members.isPending}
                        dataSource={rows}
                        pagination={false}
                        columns={[
                            { title: "成员", key: "name", render: (_, m) => <span data-huahua-member={m.username}>{m.displayName || m.username}</span> },
                            { title: "账号", dataIndex: "username" },
                            {
                                title: "角色",
                                key: "role",
                                render: (_, m) => {
                                    const role = huahuaTeamRole(m);
                                    return <Tag className={role === "member" ? "team-role-pill" : "team-role-pill is-owner"}>{HUAHUA_TEAM_ROLE_LABELS[role]}</Tag>;
                                },
                            },
                            { title: "权限", key: "perm", render: (_, m) => (huahuaTeamRole(m) === "member" ? "查看、新建和编辑团队画布与素材" : "全部画布与素材权限（含删除）") },
                        ]}
                    />
                </TableSurface>
            </div>
        </WorkspacePage>
    );
}

type HuahuaWalletExtra = {
    huahua?: {
        teamName: string;
        leaderName?: string;
        role: HuahuaTeamRole;
        poolAvailableMicros: number;
        poolReservedMicros: number;
        totalConsumedMicros: number;
        myUsableMicros: number;
        myQuota?: { enabled?: boolean; dailyLimitMicros?: number; monthlyLimitMicros?: number; monthlyUsedMicros?: number; totalLimitMicros?: number };
        members: { userId: string; displayName: string; role: HuahuaTeamRole; enabled: boolean; usableMicros: number; monthlyUsedMicros: number; monthlyLimitMicros: number }[];
        ledger: { id: string; typeLabel: string; actorName: string; deltaMicros: number; poolAfterMicros: number; note?: string; createdAt: string }[];
    };
};

function quotaText(limit?: number) {
    return limit && limit > 0 ? `${teamCredits(limit)} 积分` : "不限";
}

/** 团队钱包：花花团队积分池（只读），充值与划转跳工具箱。 */
export function HuahuaTeamWalletPane() {
    const team = useOutletContext<TeamSummary & HuahuaTeamFields>();
    const userId = useUserStore((state) => state.user?.id) || "";
    const wallet = useQuery({ queryKey: [...teamKeys.space(userId, team.id), "huahua-wallet"], queryFn: ({ signal }) => getTeamWallet(team.id, signal) as Promise<TeamWallet & HuahuaWalletExtra>, refetchInterval: 15_000 });
    const hh = wallet.data?.huahua;
    const manager = (hh?.role ?? huahuaTeamRole(team)) !== "member";
    const stats = [
        { label: "团队积分池", value: hh?.poolAvailableMicros ?? wallet.data?.poolAvailableMicrocredits, icon: Vault, id: "pool" },
        { label: "我可使用", value: hh?.myUsableMicros ?? wallet.data?.myAccount?.availableMicrocredits, icon: Coins, id: "usable" },
        { label: "任务冻结中", value: hh?.poolReservedMicros, icon: Lock, id: "reserved" },
    ];
    return (
        <WorkspacePage>
            <div className="team-pane team-wallet-pane space-y-5" data-huahua-team-wallet>
                <div className="studio-band team-pane-band">
                    <PageHeader
                        title="团队钱包"
                        description={`显示花花团队积分池（花花积分账本，与${HUAHUA_BRAND.hostName}一致）。团队充值、成员额度与积分划转请在工具箱中操作。`}
                        meta={<span className="app-projects-header-meta">我的角色：{HUAHUA_TEAM_ROLE_LABELS[hh?.role ?? huahuaTeamRole(team)]}</span>}
                        actions={
                            <>
                                <Button onClick={() => void wallet.refetch()}>刷新</Button>
                                <HuahuaTeamManageButton team={team} type="primary" label={manager ? "充值与额度管理" : "在工具箱查看团队"} />
                            </>
                        }
                    />
                </div>
                {wallet.isError ? <Alert type="error" showIcon title="团队积分读取失败" description={wallet.error.message} action={<Button onClick={() => void wallet.refetch()}>重试</Button>} /> : null}
                <div className="team-wallet-stats">
                    {stats.map((stat) => {
                        const Icon = stat.icon;
                        return (
                            <div key={stat.label} className="team-stat-card" data-huahua-stat={stat.id}>
                                <div className="team-stat-label">
                                    <span>{stat.label}</span>
                                    <Icon aria-hidden />
                                </div>
                                <strong className="team-stat-value">
                                    {stat.value === undefined ? "—" : teamCredits(stat.value)}
                                    <span>积分</span>
                                </strong>
                            </div>
                        );
                    })}
                </div>
                {hh?.myQuota ? (
                    <p className="text-sm text-foreground/60">
                        我的额度：{hh.myQuota.enabled === false ? "已被负责人停用" : `日 ${quotaText(hh.myQuota.dailyLimitMicros)} · 月 ${quotaText(hh.myQuota.monthlyLimitMicros)}（本月已用 ${teamCredits(hh.myQuota.monthlyUsedMicros || 0)}）· 累计 ${quotaText(hh.myQuota.totalLimitMicros)}`}
                    </p>
                ) : null}
                {manager && hh?.members?.length ? (
                    <section className="space-y-3">
                        <h2 className="font-semibold">成员额度</h2>
                        <TableSurface>
                            <Table
                                rowKey="userId"
                                dataSource={hh.members}
                                pagination={false}
                                columns={[
                                    { title: "成员", dataIndex: "displayName" },
                                    { title: "角色", key: "role", render: (_, m) => HUAHUA_TEAM_ROLE_LABELS[m.role] },
                                    { title: "可使用", key: "usable", render: (_, m) => (m.enabled ? teamCredits(m.usableMicros) : "已停用") },
                                    { title: "本月已用", key: "month", render: (_, m) => teamCredits(m.monthlyUsedMicros) },
                                    { title: "月额度", key: "limit", render: (_, m) => quotaText(m.monthlyLimitMicros) },
                                ]}
                            />
                        </TableSurface>
                    </section>
                ) : null}
                <section className="space-y-3">
                    <h2 className="font-semibold">{manager ? "团队积分流水" : "我的团队流水"}</h2>
                    <TableSurface>
                        <Table
                            rowKey="id"
                            loading={wallet.isPending}
                            dataSource={hh?.ledger}
                            pagination={{ pageSize: 10 }}
                            columns={[
                                { title: "时间", dataIndex: "createdAt", render: (value: string) => new Date(value).toLocaleString() },
                                { title: "类型", dataIndex: "typeLabel" },
                                { title: "操作人", dataIndex: "actorName" },
                                { title: "变动", dataIndex: "deltaMicros", render: (value: number) => teamCredits(value) },
                                { title: "变动后积分池", dataIndex: "poolAfterMicros", render: (value: number) => teamCredits(value) },
                            ]}
                        />
                    </TableSurface>
                </section>
            </div>
        </WorkspacePage>
    );
}
