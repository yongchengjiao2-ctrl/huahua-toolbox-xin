import { FolderOpen, RotateCcw, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { errMsg } from "@/core/api";
import { isInDesktopShell, pickFolder } from "@/core/desktop";
import { archiveClear, archiveInfo, archiveOnDisk, archiveSetDir, type ArchiveInfo } from "@/features/chat/chatArchive";
import { useChatStore } from "@/features/chat/store";
import { Button, confirm, toast } from "@/ui";
import s from "./SettingsCenter.module.css";

function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

/** 聊天记录只保存在本机：保存位置、占用与清除。 */
export function ChatArchivePanel() {
  const onDisk = archiveOnDisk();
  const [info, setInfo] = useState<ArchiveInfo | null>(null);
  const [busy, setBusy] = useState("");

  const load = async () => {
    if (!onDisk) return;
    try {
      setInfo(await archiveInfo());
    } catch (e) {
      toast.error(errMsg(e));
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const changeDir = async (dir?: string) => {
    let target = dir;
    if (target === undefined) {
      const picked = await pickFolder({ title: "选择聊天记录保存位置", initialDir: info?.dir || "" });
      if (!picked?.ok || !picked.path) return;
      target = picked.path;
    }
    setBusy("dir");
    try {
      setInfo(await archiveSetDir(target));
      toast.success("聊天记录已搬到新位置");
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy("");
    }
  };

  const clearAll = async () => {
    const ok = await confirm({
      title: "清除全部聊天记录？",
      message: "这台电脑上你的聊天文字、图片、语音会被永久删除。服务器不保存聊天记录，清除后无法找回。",
      confirmText: "永久清除",
      danger: true,
    });
    if (!ok) return;
    setBusy("clear");
    try {
      await archiveClear();
      useChatStore.setState({ messagesByChannel: {}, hasMoreByChannel: {} });
      const active = useChatStore.getState().activeChannelId;
      if (active) void useChatStore.getState().loadChannelMessages(active, { silent: true });
      toast.success("聊天记录已清除");
      await load();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy("");
    }
  };

  return (
    <>
      <div className={s.secHead}>
        <h2 className={s.secTitle}>聊天记录</h2>
        <p className={s.secDesc}>聊天记录只保存在你自己的电脑上，服务器只负责转发，不保存聊天内容。</p>
      </div>

      <div className={s.group}>
        <div className={s.groupLabel}>保存位置</div>
        <div className={s.groupBox}>
          {onDisk ? (
            <>
              <div className={s.row}>
                <div className={s.rowMain}>
                  <div className={s.rowTitle}>当前文件夹</div>
                  <div className={s.rowDesc} style={{ wordBreak: "break-all", userSelect: "text" }}>
                    {info ? info.dir : "读取中…"}
                  </div>
                </div>
                <div className={s.rowControl} style={{ display: "flex", gap: 8 }}>
                  {info && !info.isDefault && (
                    <Button size="sm" variant="ghost" icon={<RotateCcw />} disabled={!!busy} onClick={() => void changeDir("")}>
                      恢复默认
                    </Button>
                  )}
                  <Button
                    size="sm"
                    icon={<FolderOpen />}
                    loading={busy === "dir"}
                    disabled={!!busy || !isInDesktopShell()}
                    onClick={() => void changeDir()}
                  >
                    更改位置
                  </Button>
                </div>
              </div>
              <div className={s.row}>
                <div className={s.rowMain}>
                  <div className={s.rowTitle}>已占用</div>
                  <div className={s.rowDesc}>
                    {info ? `${info.messageCount} 条消息 · ${info.mediaCount} 个图片/语音/视频 · ${fmtSize(info.sizeBytes)}` : "—"}
                  </div>
                </div>
              </div>
            </>
          ) : (
            <div className={s.row}>
              <div className={s.rowMain}>
                <div className={s.rowTitle}>当前浏览器</div>
                <div className={s.rowDesc}>网页版把聊天记录保存在这个浏览器里；用桌面版可以自选保存文件夹。</div>
              </div>
            </div>
          )}
        </div>
      </div>

      <div className={s.group}>
        <div className={s.groupLabel}>清除</div>
        <div className={s.groupBox}>
          <div className={s.row}>
            <div className={s.rowMain}>
              <div className={s.rowTitle}>清除全部聊天记录</div>
              <div className={s.rowDesc}>永久删除，无法找回。好友和群聊不受影响。</div>
            </div>
            <div className={s.rowControl}>
              <Button size="sm" variant="danger" icon={<Trash2 />} loading={busy === "clear"} disabled={!!busy} onClick={() => void clearAll()}>
                清除
              </Button>
            </div>
          </div>
        </div>
      </div>
    </>
  );
}
