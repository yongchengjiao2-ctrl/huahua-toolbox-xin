import { useMemo, useState } from "react";
import { KeyRound, RotateCcw, ShieldOff, UserCheck, UserPlus, Users } from "lucide-react";
import { api, errMsg } from "@/core/api";
import {
  Badge,
  Button,
  Field,
  FormGrid,
  Input,
  Panel,
  PasswordInput,
  SearchInput,
  Select,
  Table,
  confirm,
  toast,
  type Column,
} from "@/ui";
import type { AdminUserItem } from "./types";
import s from "./admin.module.css";

interface Props {
  users: AdminUserItem[];
  onRefresh: () => Promise<void>;
}

const ROLE_OPTIONS = [
  { value: "member", label: "普通成员 (member)" },
  { value: "admin", label: "管理员 (admin)" },
];

export function UsersTab({ users, onRefresh }: Props) {
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("member");
  const [creating, setCreating] = useState(false);

  const [search, setSearch] = useState("");
  const [busyUserId, setBusyUserId] = useState("");

  const handleCreate = async () => {
    const u = username.trim();
    if (!u) {
      toast.warning("请填写新账号用户名");
      return;
    }
    if (password.length < 6) {
      toast.warning("初始登录密码长度需不少于 6 位");
      return;
    }
    setCreating(true);
    try {
      await api.post("/api/v1/admin/users/create", {
        username: u,
        displayName: displayName.trim(),
        password,
        role,
      });
      toast.success(`已创建团队账号 ${u}`);
      setUsername("");
      setDisplayName("");
      setPassword("");
      setRole("member");
      await onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setCreating(false);
    }
  };

  const handleUserAction = async (user: AdminUserItem, action: "revoke" | "rotate_token" | "restore") => {
    if (action === "revoke") {
      const ok = await confirm({
        title: `秒级撤销账号「${user.username}」？`,
        message: "撤销后该账号的现有 HTTP 访问令牌与所有活跃 WebSocket 连接会立即失效。",
        confirmText: "立即撤销",
        danger: true,
      });
      if (!ok) return;
    } else if (action === "rotate_token") {
      const ok = await confirm({
        title: `轮换账号「${user.username}」令牌版本？`,
        message: "轮换后该成员当前已登录设备需要重新登录，但账号保持启用状态。",
        confirmText: "确认轮换",
      });
      if (!ok) return;
    }

    setBusyUserId(user.id);
    try {
      const res = await api.post<{ user: AdminUserItem }>("/api/v1/admin/users/revoke", {
        userId: user.id,
        action,
        reason: action === "revoke" ? "管理员后台一键秒级撤销" : "",
      });
      const updated = res?.user || user;
      if (action === "restore") {
        toast.success(`账号 ${updated.username} 已恢复启用 (令牌版本 v${updated.tokenVersion})`);
      } else {
        toast.success(
          `已${action === "revoke" ? "秒级撤销" : "轮换令牌"} ${updated.username}，旧 Token 与活跃 WebSocket 已即刻失效 (v${updated.tokenVersion})`
        );
      }
      await onRefresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusyUserId("");
    }
  };

  const filteredUsers = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return users;
    return users.filter((u) =>
      `${u.username} ${u.displayName || ""} ${u.role} ${u.status} ${u.revokeReason || ""}`
        .toLowerCase()
        .includes(q)
    );
  }, [users, search]);

  const cols: Column<AdminUserItem>[] = [
    {
      key: "username",
      title: "用户名",
      sortValue: (u) => u.username,
      render: (u) => <strong>{u.username}</strong>,
    },
    {
      key: "displayName",
      title: "成员昵称",
      render: (u) => u.displayName || "—",
    },
    {
      key: "role",
      title: "角色",
      width: 110,
      render: (u) => (
        <Badge tone={u.role === "admin" ? "accent" : "neutral"}>
          {u.role === "admin" ? "管理员" : u.role === "member" ? "普通成员" : u.role}
        </Badge>
      ),
    },
    {
      key: "status",
      title: "状态",
      width: 100,
      render: (u) => (
        <Badge tone={u.status === "active" ? "success" : "danger"} dot>
          {u.status === "active" ? "正常" : u.status === "revoked" ? "已撤销" : u.status}
        </Badge>
      ),
    },
    {
      key: "tokenVersion",
      title: "令牌版本",
      width: 90,
      numeric: true,
      render: (u) => <code>v{u.tokenVersion}</code>,
    },
    {
      key: "revokeReason",
      title: "撤销说明",
      render: (u) => <span className="hh-small hh-muted">{u.revokeReason || "—"}</span>,
    },
    {
      key: "actions",
      title: "秒级权限管控",
      width: 230,
      render: (u) => {
        if (u.id === "local-admin") {
          return <span className="hh-small hh-subtle">本机默认</span>;
        }
        const busy = busyUserId === u.id;
        return u.status === "active" ? (
          <div className={s.inlineActions}>
            <Button
              size="sm"
              variant="danger-ghost"
              icon={<ShieldOff />}
              loading={busy}
              onClick={() => handleUserAction(u, "revoke")}
            >
              秒级撤销
            </Button>
            <Button
              size="sm"
              icon={<RotateCcw />}
              disabled={busy}
              onClick={() => handleUserAction(u, "rotate_token")}
            >
              轮换令牌
            </Button>
          </div>
        ) : (
          <Button
            size="sm"
            variant="soft"
            icon={<UserCheck />}
            loading={busy}
            onClick={() => handleUserAction(u, "restore")}
          >
            恢复启用
          </Button>
        );
      },
    },
  ];

  return (
    <div className={s.stack}>
      <Panel
        title="新建团队成员账号"
        subtitle="创建后自动初始化积分钱包，可用于云端协作登录"
        icon={<UserPlus />}
      >
        <FormGrid cols={2}>
          <Field label="用户名" required>
            <Input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="例如：editor_wang"
            />
          </Field>
          <Field label="成员昵称">
            <Input
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              placeholder="例如：特效师小王"
            />
          </Field>
          <Field label="初始登录密码（至少 6 位）" required>
            <PasswordInput
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="输入初始密码"
            />
          </Field>
          <Field label="权限角色">
            <Select options={ROLE_OPTIONS} value={role} onChange={(e) => setRole(e.target.value)} />
          </Field>
        </FormGrid>

        <div className="hh-row" style={{ justifyContent: "flex-end", marginTop: 14 }}>
          <Button variant="primary" icon={<UserPlus />} loading={creating} onClick={handleCreate}>
            创建账号
          </Button>
        </div>
      </Panel>

      <Panel
        title={`团队账号权限台账（${filteredUsers.length}）`}
        subtitle="撤销或轮换令牌时，HTTP 接口与 WebSocket 长连接即刻失效"
        icon={<Users />}
        flush
        actions={
          <SearchInput
            size="sm"
            value={search}
            onChange={setSearch}
            placeholder="搜索用户名 / 昵称 / 状态…"
            style={{ width: 220 }}
          />
        }
      >
        <Table
          flush
          compact
          columns={cols}
          data={filteredUsers}
          rowKey={(r) => r.id}
          maxHeight={440}
          empty={
            <span className="hh-row" style={{ justifyContent: "center" }}>
              <KeyRound size={15} /> 暂无团队账号
            </span>
          }
        />
      </Panel>
    </div>
  );
}
