import { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, Copy, Lock, Settings2, Users } from "lucide-react";
import { errMsg } from "@/core/api";
import { useConn } from "@/core/conn";
import { clsx, copyText, fmtMoney } from "@/core/format";
import { useTeamStore, type TeamMember } from "@/core/team";
import { showSettings } from "@/shell/deskStore";
import { Avatar, Badge, Button, Input, Popover, Tooltip, toast } from "@/ui";
import s from "./team.module.css";

function roleLabel(role: string): string {
  if (role === "owner") return "管理员";
  if (role === "admin") return "协管";
  return "成员";
}

export function TeamSeatSwitcher() {
  const conn = useConn();
  const team = useTeamStore((st) => st.team);
  const enabled = useTeamStore((st) => st.enabled);
  const members = useTeamStore((st) => st.members);
  const activeSeat = useTeamStore((st) => st.activeSeat);
  const activeMemberId = useTeamStore((st) => st.activeMemberId);
  const sharedBalance = useTeamStore((st) => st.sharedBalance);
  const loadState = useTeamStore((st) => st.loadState);
  const selectSeat = useTeamStore((st) => st.selectSeat);

  const btnRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [pinTarget, setPinTarget] = useState<TeamMember | null>(null);
  const [pinInput, setPinInput] = useState("");
  const [switchingId, setSwitchingId] = useState("");

  useEffect(() => {
    void loadState({ silent: true });
  }, [conn.user?.id, conn.token, conn.mode, conn.remoteUrl, loadState]);

  const activeMembers = members.filter((m) => m.status === "active");
  const currentSeat =
    activeSeat ||
    activeMembers.find((m) => m.id === activeMemberId) ||
    activeMembers[0] ||
    null;

  const handleToggle = () => {
    const next = !open;
    setOpen(next);
    setPinTarget(null);
    setPinInput("");
    if (next) {
      void loadState({ silent: true });
    }
  };

  const handlePickSeat = async (m: TeamMember) => {
    if (m.id === currentSeat?.id && !m.hasPin) {
      setOpen(false);
      return;
    }
    if (m.hasPin && m.id !== currentSeat?.id) {
      setPinTarget(m);
      setPinInput("");
      return;
    }
    setSwitchingId(m.id);
    try {
      await selectSeat(m.id, "");
      toast.success(`已切换当前操作席位为「${m.displayName}」`);
      setOpen(false);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSwitchingId("");
    }
  };

  const handleConfirmPin = async () => {
    if (!pinTarget) return;
    if (!pinInput.trim()) {
      toast.warning("请输入该席位的 PIN 码");
      return;
    }
    setSwitchingId(pinTarget.id);
    try {
      await selectSeat(pinTarget.id, pinInput.trim());
      toast.success(`PIN 验证通过，已切换为「${pinTarget.displayName}」`);
      setPinTarget(null);
      setPinInput("");
      setOpen(false);
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setSwitchingId("");
    }
  };

  if (!enabled || !team) {
    return (
      <Tooltip content="开启多人共享花花账号 · 追踪团队每人消费明细" side="bottom">
        <button
          type="button"
          className={clsx(s.headerPill, s.headerPillSubtle)}
          onClick={() => showSettings("team")}
        >
          <Users size={14} />
          <span>团队模式</span>
        </button>
      </Tooltip>
    );
  }

  return (
    <>
      <Tooltip content={`${team.name} · 点击快速切换操作席位或查看每人花费`} side="bottom">
        <button
          ref={btnRef}
          type="button"
          className={s.headerPill}
          onClick={handleToggle}
          aria-expanded={open}
        >
          <span className={s.headerDot} />
          <span className={s.headerPillName}>
            团队 · {currentSeat?.displayName || "未选席位"}
          </span>
          <ChevronDown size={13} />
        </button>
      </Tooltip>

      <Popover open={open} anchorEl={btnRef.current} onClose={() => setOpen(false)} align="end">
        <div className={s.popRoot}>
          <div className={s.popHead}>
            <div style={{ minWidth: 0 }}>
              <div className={s.popTitle}>
                <Users size={14} />
                <span className="hh-ellipsis">{team.name}</span>
              </div>
              <div className={s.popMeta}>
                共享池余额：
                {sharedBalance
                  ? `${fmtMoney(sharedBalance.estimatedYuan)}（${sharedBalance.totalPoints.toFixed(0)} 积分）`
                  : "已联通"}
              </div>
            </div>
            {team.inviteCode && (
              <Tooltip content={`复制邀请码 ${team.inviteCode}`} side="left">
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Copy size={12} />}
                  onClick={async () => {
                    await copyText(team.inviteCode);
                    toast.success(`已复制团队邀请码 ${team.inviteCode}`);
                  }}
                >
                  邀请码
                </Button>
              </Tooltip>
            )}
          </div>

          <div className={s.popList}>
            {activeMembers.map((m) => {
              const isSelected = m.id === currentSeat?.id;
              return (
                <button
                  key={m.id}
                  type="button"
                  disabled={switchingId === m.id}
                  className={clsx(s.popSeatBtn, isSelected && s.popSeatActive)}
                  onClick={() => void handlePickSeat(m)}
                >
                  <Avatar name={m.displayName} size={26} />
                  <div className={s.popSeatMain}>
                    <div className={s.popSeatName}>
                      <span className="hh-ellipsis">{m.displayName}</span>
                      {m.hasPin && <Lock size={11} className="hh-subtle" />}
                      {isSelected && <Check size={13} style={{ color: "var(--accent)" }} />}
                    </div>
                    <div className={s.popSeatSub}>
                      {m.seatCode} · {roleLabel(m.role)}
                      {m.monthlyBudgetFen > 0 ? ` · 预算 ${fmtMoney(m.monthlyBudgetFen / 100)}` : ""}
                    </div>
                  </div>
                  <div className={s.popSeatSpend}>
                    <div>{fmtMoney(m.monthSpendYuan)}</div>
                    <div style={{ fontSize: 10, color: "var(--text-3)", fontWeight: 500 }}>本月</div>
                  </div>
                </button>
              );
            })}
          </div>

          {pinTarget && (
            <div className={s.popPinBox}>
              <div className="hh-xs" style={{ fontWeight: 600 }}>
                输入「{pinTarget.displayName}」席位 PIN 码
              </div>
              <div className="hh-row hh-gap-2">
                <Input
                  size="sm"
                  type="password"
                  autoFocus
                  maxLength={8}
                  placeholder="4-8位 PIN"
                  value={pinInput}
                  onChange={(e) => setPinInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void handleConfirmPin();
                  }}
                />
                <Button
                  size="sm"
                  variant="primary"
                  loading={switchingId === pinTarget.id}
                  onClick={() => void handleConfirmPin()}
                >
                  验证
                </Button>
              </div>
            </div>
          )}

          <div className={s.popFoot}>
            <Badge tone="neutral">{activeMembers.length} / {team.maxSeats} 席位</Badge>
            <Button
              size="sm"
              variant="soft"
              icon={<Settings2 size={13} />}
              onClick={() => {
                setOpen(false);
                showSettings("team");
              }}
            >
              打开团队费用与共享中心
            </Button>
          </div>
        </div>
      </Popover>
    </>
  );
}
