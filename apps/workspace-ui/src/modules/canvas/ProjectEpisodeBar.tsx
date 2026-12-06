import { useEffect, useMemo, useRef, useState } from "react";
import { Plus, UserPlus, Users } from "lucide-react";
import { errMsg } from "@/core/api";
import {
  Avatar,
  Badge,
  Button,
  Dialog,
  Field,
  FormGrid,
  Input,
  Segmented,
  Select,
  toast,
} from "@/ui";
import { useCollabProjectStore } from "./projectStore";
import type { Peer } from "./types";

export type CanvasStudioMode = "collab" | "script" | "native";

interface ProjectEpisodeBarProps {
  mode: CanvasStudioMode;
  onChangeMode: (next: CanvasStudioMode) => void;
  activeRoomId: string;
  onSwitchRoom: (roomId: string) => void;
  peers: Peer[];
  inShell: boolean;
}

export function ProjectEpisodeBar({
  mode,
  onChangeMode,
  activeRoomId,
  onSwitchRoom,
  peers,
  inShell,
}: ProjectEpisodeBarProps) {
  const {
    projects,
    selectedProjectId,
    selectedEpisodeNo,
    opening,
    loadProjects,
    selectProjectEpisode,
    createProject,
    upsertMember,
    openEpisode,
  } = useCollabProjectStore();

  const [createOpen, setCreateOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newTotalEps, setNewTotalEps] = useState("20");
  const [newRatio, setNewRatio] = useState("9:16");
  const [newMembers, setNewMembers] = useState("");
  const [creating, setCreating] = useState(false);

  const [memberOpen, setMemberOpen] = useState(false);
  const [memberUsername, setMemberUsername] = useState("");
  const [memberRole, setMemberRole] = useState<"editor" | "commenter" | "viewer">("editor");
  const [savingMember, setSavingMember] = useState(false);

  const syncedKeyRef = useRef("");

  useEffect(() => {
    if (projects.length === 0) {
      loadProjects();
    }
  }, [projects.length, loadProjects]);

  const currentProject = useMemo(
    () => projects.find((p) => p.id === selectedProjectId) || projects[0] || null,
    [projects, selectedProjectId]
  );

  // 自动将当前激活的 (projectId, episodeNo) 打开并切换至对应协作房间 ep_<projectId>_<epNo>
  useEffect(() => {
    if (!currentProject) return;
    const epNo = selectedEpisodeNo > 0 ? selectedEpisodeNo : 1;
    const expectedRoomId = `ep_${currentProject.id}_${epNo}`;
    const key = `${currentProject.id}:${epNo}`;
    if (activeRoomId === expectedRoomId && syncedKeyRef.current === key) return;
    if (syncedKeyRef.current === key) return;
    syncedKeyRef.current = key;
    openEpisode(currentProject.id, epNo)
      .then((res) => {
        if (res?.roomId && res.roomId !== activeRoomId) {
          onSwitchRoom(res.roomId);
        }
      })
      .catch(() => {
        // 静默忽略未授权或离线状态
      });
  }, [currentProject, selectedEpisodeNo, activeRoomId, openEpisode, onSwitchRoom]);

  const episodeNumbers = useMemo(() => {
    if (!currentProject) return [1];
    const opened = Object.keys(currentProject.episodes || {})
      .map((n) => Number(n))
      .filter((n) => n > 0);
    const maxOpened = opened.length > 0 ? Math.max(...opened) : 1;
    const count = Math.min(Math.max(maxOpened, Math.min(currentProject.totalEpisodes || 6, 12), selectedEpisodeNo), 40);
    const set = new Set<number>(opened);
    for (let i = 1; i <= count; i++) set.add(i);
    if (selectedEpisodeNo > 0) set.add(selectedEpisodeNo);
    return Array.from(set).sort((a, b) => a - b);
  }, [currentProject, selectedEpisodeNo]);

  const handleSelectProject = async (pid: string) => {
    if (!pid) return;
    selectProjectEpisode(pid, 1);
    syncedKeyRef.current = `${pid}:1`;
    try {
      const res = await openEpisode(pid, 1);
      if (res?.roomId) onSwitchRoom(res.roomId);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleSelectEpisode = async (epNo: number) => {
    if (!currentProject) return;
    selectProjectEpisode(currentProject.id, epNo);
    syncedKeyRef.current = `${currentProject.id}:${epNo}`;
    try {
      const res = await openEpisode(currentProject.id, epNo);
      if (res?.roomId) onSwitchRoom(res.roomId);
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  const handleCreateProject = async () => {
    const title = newTitle.trim();
    if (!title) {
      toast.warning("请填写剧集名称");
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
      syncedKeyRef.current = `${created.id}:1`;
      const opened = await openEpisode(created.id, 1);
      if (opened?.roomId) onSwitchRoom(opened.roomId);
      toast.success(`已立项《${created.title}》`);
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
    if (!currentProject) return;
    const uname = memberUsername.trim();
    if (!uname) {
      toast.warning("请输入协作账号用户名");
      return;
    }
    setSavingMember(true);
    try {
      await upsertMember({
        projectId: currentProject.id,
        username: uname,
        role: memberRole,
      });
      setMemberUsername("");
      toast.success(`已同步协作权限：${uname}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMember(false);
    }
  };

  const handleRemoveMember = async (username: string) => {
    if (!currentProject) return;
    setSavingMember(true);
    try {
      await upsertMember({
        projectId: currentProject.id,
        username,
        role: "viewer",
        remove: true,
      });
      toast.success(`已移除成员：${username}`);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSavingMember(false);
    }
  };

  const memberCount = Object.keys(currentProject?.members || {}).length;
  const viewOptions = inShell
    ? [
        { value: "collab" as const, label: "分集画布" },
        { value: "script" as const, label: "小说剧本" },
        { value: "native" as const, label: "原版影策" },
      ]
    : [
        { value: "collab" as const, label: "分集画布" },
        { value: "script" as const, label: "小说剧本" },
      ];

  return (
    <>
      <div
        style={{
          display: "flex",
          alignItems: "center",
          gap: 8,
          padding: "8px 14px",
          borderBottom: "1px solid var(--border)",
          background: "var(--surface)",
          flexWrap: "wrap",
        }}
      >
        {/* 项目切换 + 立项 + 账号成员 */}
        <Select
          size="sm"
          value={currentProject?.id || ""}
          onChange={(e) => handleSelectProject(e.target.value)}
          style={{ width: 175 }}
          aria-label="选择漫剧项目"
          options={
            projects.length > 0
              ? projects.map((p) => ({ value: p.id, label: `《${p.title}》(${p.totalEpisodes || 1}集)` }))
              : [{ value: "", label: "暂无项目" }]
          }
        />
        <Button size="sm" variant="secondary" icon={<Plus size={12} />} onClick={() => setCreateOpen(true)}>
          立项
        </Button>
        {currentProject && (
          <Button size="sm" variant="ghost" icon={<Users size={12} />} onClick={() => setMemberOpen(true)}>
            成员 {memberCount > 0 ? `(${memberCount})` : ""}
          </Button>
        )}

        {/* 分集快速切换 */}
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 4,
            flex: 1,
            minWidth: 180,
            overflowX: "auto",
            padding: "2px 0",
          }}
        >
          {episodeNumbers.map((epNo) => {
            const active = epNo === selectedEpisodeNo;
            return (
              <Button
                key={epNo}
                size="sm"
                variant={active ? "primary" : "ghost"}
                disabled={opening && active}
                onClick={() => handleSelectEpisode(epNo)}
                style={{ flexShrink: 0 }}
              >
                第{String(epNo).padStart(2, "0")}集
              </Button>
            );
          })}
          {currentProject && (
            <Button
              size="sm"
              variant="secondary"
              icon={<Plus size={12} />}
              onClick={() => handleSelectEpisode((episodeNumbers[episodeNumbers.length - 1] || 0) + 1)}
              style={{ flexShrink: 0 }}
            >
              新集
            </Button>
          )}
        </div>

        {/* 右侧在线协作者与视角切换 */}
        <div style={{ display: "flex", alignItems: "center", gap: 8, flexShrink: 0 }}>
          {peers.length > 0 && (
            <div style={{ display: "flex", alignItems: "center", gap: 4 }} title="同集画布在线协作成员">
              {peers.slice(0, 4).map((p) => (
                <Avatar key={p.clientId || p.userId || p.userName} name={p.displayName || p.userName || p.userId} size={22} />
              ))}
              <Badge tone="success">{peers.length} 人在线</Badge>
            </div>
          )}
          <Segmented value={mode} onChange={onChangeMode} items={viewOptions} />
        </div>
      </div>

      {/* 立项弹窗 */}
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
              创建并进入第01集
            </Button>
          </>
        }
      >
        <FormGrid cols={2}>
          <Field label="剧集名称" required style={{ gridColumn: "1 / -1" }}>
            <Input value={newTitle} onChange={(e) => setNewTitle(e.target.value)} placeholder="如：风雪断魂刀" autoFocus />
          </Field>
          <Field label="计划集数">
            <Input type="number" min={1} max={200} value={newTotalEps} onChange={(e) => setNewTotalEps(e.target.value)} />
          </Field>
          <Field label="画幅比例">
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
          <Field label="协作账号（可选，空格或逗号分隔）" style={{ gridColumn: "1 / -1" }}>
            <Input value={newMembers} onChange={(e) => setNewMembers(e.target.value)} placeholder="输入协作者账号名" />
          </Field>
        </FormGrid>
      </Dialog>

      {/* 账号成员协作授权弹窗（无邀请码） */}
      <Dialog
        open={memberOpen && Boolean(currentProject)}
        onClose={() => setMemberOpen(false)}
        title={currentProject ? `账号协作 · 《${currentProject.title}》` : "账号协作"}
        size="md"
        footer={
          <Button variant="primary" onClick={() => setMemberOpen(false)}>
            完成
          </Button>
        }
      >
        {currentProject && (
          <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
            <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <Input
                value={memberUsername}
                onChange={(e) => setMemberUsername(e.target.value)}
                placeholder="输入团队成员登录账号用户名"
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
                授权加入
              </Button>
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
              {Object.values(currentProject.members || {}).map((m) => (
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
                      <Button size="sm" variant="ghost" disabled={savingMember} onClick={() => handleRemoveMember(m.username)}>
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
    </>
  );
}
