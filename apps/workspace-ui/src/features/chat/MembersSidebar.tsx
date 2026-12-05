import { useMemo } from "react";
import { Plus, Search, Settings, X } from "lucide-react";
import { authMediaUrl, effectiveUserId } from "@/core/conn";
import { Avatar, IconButton } from "@/ui";
import { useChatStore } from "./store";
import type { ChatProfile } from "./types";
import { contactName, disambiguatedName, isDirectChannel } from "./utils";

/** 微信 PC 端风格右侧聊天信息抽屉：4 列方角头像网格 + 添加/管理 + 群名称 */
export function MembersSidebar() {
  const open = useChatStore((s) => s.membersOpen);
  const setOpen = useChatStore((s) => s.setMembersOpen);
  const channels = useChatStore((s) => s.channels);
  const activeChannelId = useChatStore((s) => s.activeChannelId);
  const contacts = useChatStore((s) => s.contacts);
  const selfProfile = useChatStore((s) => s.selfProfile);
  const openDirectChat = useChatStore((s) => s.openDirectChat);
  const openDialog = useChatStore((s) => s.openDialog);

  const ch = channels.find((c) => c.id === activeChannelId);
  const isDM = isDirectChannel(activeChannelId, channels);
  const myId = effectiveUserId();

  const members = useMemo(() => {
    let list: ChatProfile[] = [...contacts];
    if (selfProfile && !list.some((m) => m.userId === selfProfile.userId)) {
      list.unshift(selfProfile);
    }
    if (ch && ch.kind === "custom" && Array.isArray(ch.memberIds)) {
      const set = new Set(ch.memberIds);
      list = list.filter((m) => set.has(m.userId));
    }
    return list.sort((a, b) => Number(Boolean(b.online)) - Number(Boolean(a.online)));
  }, [contacts, selfProfile, ch]);

  if (!open || isDM) return null;

  return (
    <aside className="wx-info-drawer" aria-label="聊天信息">
      <div className="wx-info-drawer__head">
        <span>聊天信息 ({members.length})</span>
        <IconButton size="sm" label="关闭" onClick={() => setOpen(false)}>
          <X size={15} />
        </IconButton>
      </div>

      <div className="wx-info-drawer__scroll">
        {/* 经典微信 4 列方角头像网格 */}
        <div className="wx-member-grid">
          {members.map((c) => {
            const isMe = c.userId === myId;
            const label = disambiguatedName(c, members);
            const avSrc = c.avatarUrl ? authMediaUrl(c.avatarUrl) : undefined;
            return (
              <button
                key={c.userId}
                type="button"
                className="wx-member-tile"
                title={isMe ? "编辑我的资料" : "点击查看资料，双击私聊"}
                onClick={() =>
                  isMe
                    ? openDialog({ kind: "editProfile" })
                    : openDialog({ kind: "memberProfile", userId: c.userId, fallbackName: contactName(c) })
                }
                onDoubleClick={() => {
                  if (!isMe) void openDirectChat(c.userId);
                }}
              >
                <span className="wx-member-tile__av">
                  <Avatar name={contactName(c)} src={avSrc} size={40} square />
                  {(isMe || c.online) && <span className="wx-av-online" />}
                </span>
                <span className="wx-member-tile__name hh-ellipsis">{label}</span>
              </button>
            );
          })}

          {ch && ch.kind === "custom" && (
            <button
              type="button"
              className="wx-member-tile wx-member-tile--add"
              onClick={() => openDialog({ kind: "manageGroup", channelId: ch.id })}
            >
              <span className="wx-member-add-box">
                <Plus size={18} />
              </span>
              <span className="wx-member-tile__name">管理</span>
            </button>
          )}
        </div>

        <div className="wx-info-sec">
          <div className="wx-info-row">
            <div className="wx-info-row__label">群聊名称</div>
            <div className="wx-info-row__val">{ch?.name || "群聊"}</div>
          </div>
          <button
            type="button"
            className="wx-info-action"
            onClick={() => openDialog({ kind: "globalSearch" })}
          >
            <Search size={14} />
            <span>查找聊天记录</span>
          </button>
          {ch && ch.kind === "custom" && (
            <button
              type="button"
              className="wx-info-action"
              onClick={() => openDialog({ kind: "manageGroup", channelId: ch.id })}
            >
              <Settings size={14} />
              <span>管理群聊 / 邀请好友</span>
            </button>
          )}
        </div>
      </div>
    </aside>
  );
}
