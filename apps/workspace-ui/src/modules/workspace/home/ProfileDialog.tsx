import { useEffect, useState } from "react";
import { Camera, Copy, Settings, UserRoundPen } from "lucide-react";
import { api, errMsg } from "@/core/api";
import { authMediaUrl, useConn, type AuthUser } from "@/core/conn";
import { copyText } from "@/core/format";
import { useSession } from "@/core/session";
import { showSettings } from "@/shell/deskStore";
import { Avatar, Button, Dialog, Field, Input, Tag, Textarea, toast, useFilePicker } from "@/ui";
import s from "../Home.module.css";

export interface SelfProfile {
  userId?: string;
  displayName: string;
  role?: string;
  statusText: string;
  signature: string;
  avatarUrl?: string;
  friendCode?: string;
}

const STATUS_PRESETS = ["在线", "专注工作", "忙碌", "审片中", "暂时离开", "休息中"];

interface Props {
  open: boolean;
  onClose: () => void;
  profile: SelfProfile;
  onSaved: (next: SelfProfile) => void;
}

export function ProfileDialog({ open, onClose, profile, onSaved }: Props) {
  const connUser = useConn((st) => st.user);
  const [displayName, setDisplayName] = useState(profile.displayName || "");
  const [statusText, setStatusText] = useState(profile.statusText || "在线");
  const [signature, setSignature] = useState(profile.signature || "");
  const [avatarUrl, setAvatarUrl] = useState(profile.avatarUrl || "");
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);

  const friendCode = connUser?.friendCode || profile.friendCode || "";

  useEffect(() => {
    if (!open) return;
    setDisplayName(profile.displayName || connUser?.displayName || "");
    setStatusText(profile.statusText || "在线");
    setSignature(profile.signature || connUser?.signature || "");
    setAvatarUrl(profile.avatarUrl || connUser?.avatarUrl || "");
  }, [open, profile, connUser]);

  const [pickAvatar, avatarInput] = useFilePicker(
    async (files) => {
      const f = files[0];
      if (!f) return;
      setUploading(true);
      try {
        const fd = new FormData();
        fd.append("avatar", f, f.name || "avatar.png");
        const res = await api<{ avatarUrl?: string; user?: AuthUser }>("/api/v1/auth/avatar", {
          method: "POST",
          body: fd,
        });
        const nextUrl = res?.avatarUrl || res?.user?.avatarUrl || "";
        if (nextUrl) setAvatarUrl(nextUrl);
        if (res?.user) useConn.getState().setConn({ user: res.user });
        toast.success("新头像上传成功");
      } catch (e) {
        toast.error(errMsg(e));
      } finally {
        setUploading(false);
      }
    },
    { accept: ".png,.jpg,.jpeg,.gif,.webp" }
  );

  async function handleSave() {
    setSaving(true);
    try {
      const authRes = await api<{ user?: AuthUser }>("/api/v1/auth/profile", {
        method: "POST",
        body: {
          displayName: displayName.trim(),
          signature: signature.trim(),
          statusText: statusText.trim(),
        },
      }).catch(() => null);
      if (authRes?.user) {
        useConn.getState().setConn({ user: authRes.user });
      } else {
        await useSession.getState().refreshMe().catch(() => null);
      }

      const res = await api<{ profile?: SelfProfile }>("/api/v1/chat/profile", {
        method: "POST",
        body: {
          displayName: displayName.trim(),
          statusText: statusText.trim(),
          signature: signature.trim(),
          avatarUrl,
        },
      });
      onSaved(
        res?.profile || {
          ...profile,
          displayName: displayName.trim(),
          statusText: statusText.trim(),
          signature: signature.trim(),
          avatarUrl,
          friendCode,
        }
      );
      toast.success("个人资料已更新");
      onClose();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="编辑个人资料与在线状态"
      description="头像、昵称与个性签名将实时同步至首页名片与好友聊天"
      icon={<UserRoundPen />}
      size="md"
      footerBetween
      footer={
        <>
          <Button
            variant="ghost"
            size="sm"
            icon={<Settings />}
            onClick={() => {
              onClose();
              showSettings("profile");
            }}
          >
            完整个人设置（改密 / 手机号）
          </Button>
          <div className="hh-row hh-gap-2">
            <Button onClick={onClose}>取消</Button>
            <Button variant="primary" loading={saving} onClick={handleSave}>
              保存资料
            </Button>
          </div>
        </>
      }
    >
      {avatarInput}
      <div className={s.avatarEdit}>
        <Avatar name={displayName || "我"} src={avatarUrl ? authMediaUrl(avatarUrl) : undefined} size={58} />
        <div className="hh-col hh-gap-1">
          <Button size="sm" icon={<Camera />} loading={uploading} onClick={pickAvatar}>
            上传新头像
          </Button>
          <span className="hh-xs hh-subtle">支持 PNG / JPG / WebP / GIF，同步至好友列表与聊天</span>
        </div>
      </div>

      <div className="hh-col hh-gap-3">
        {friendCode && (
          <div
            className="hh-between"
            style={{
              padding: "8px 10px",
              borderRadius: 8,
              border: "1px solid var(--border)",
              background: "var(--surface-2)",
            }}
          >
            <span className="hh-small">
              我的个人好友号：<code className="hh-strong">{friendCode}</code>
            </span>
            <Button
              size="sm"
              variant="ghost"
              icon={<Copy />}
              onClick={async () => {
                await copyText(friendCode);
                toast.success(`已复制好友号 ${friendCode}`);
              }}
            >
              复制
            </Button>
          </div>
        )}

        <Field label="显示昵称">
          <Input maxLength={24} value={displayName} onChange={(e) => setDisplayName(e.target.value)} placeholder="输入你的显示昵称" />
        </Field>

        <Field label="在线状态">
          <Input maxLength={24} value={statusText} onChange={(e) => setStatusText(e.target.value)} placeholder="例如：专注工作、审片中" />
          <div className={s.presetChips}>
            {STATUS_PRESETS.map((st) => (
              <Tag key={st} active={statusText === st} onClick={() => setStatusText(st)}>
                {st}
              </Tag>
            ))}
          </div>
        </Field>

        <Field label="个性签名" hint={`${signature.length} / 120`}>
          <Textarea
            rows={2}
            maxLength={120}
            value={signature}
            onChange={(e) => setSignature(e.target.value)}
            placeholder="写一句今日创作状态或个人简介…"
          />
        </Field>
      </div>
    </Dialog>
  );
}
