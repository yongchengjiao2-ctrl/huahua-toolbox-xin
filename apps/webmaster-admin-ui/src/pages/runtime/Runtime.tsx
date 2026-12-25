/* 运行模式：逐条照搬旧版 runtime-mode.js（createRuntimeControls 的运行模式部分）。
 * 读取 GET cut/admin/runtime-mode；切换 PUT {mode, testerId, rev}（正式运营加 confirmLive:true）；测试会员 GET runtime-users?q= */
import { useCallback, useEffect, useRef, useState } from "react";
import { Bot, FlaskConical, Lock, Power, RefreshCw, Rocket, Search, UserCheck } from "lucide-react";
import { Button, Card, Chip, EmptyState, SearchInput } from "@hh/ui";
import { ApiError, request } from "@/api/client";
import { CutLockBanner, useCutLock } from "@/components/CutLock";
import { PageHeader } from "@/components/PageHeader";
import { NoAccess, useConfirm } from "@/components/kit";
import { useAuth } from "@/store/auth";
import { useApp } from "@/store/app";

type Mode = "off" | "test" | "live";
interface RuntimeState {
  mode: Mode;
  rev: number;
  testerId: string;
  managed: boolean;
  hardLocked: boolean;
}
interface Member {
  id: string;
  username?: string;
  displayName?: string;
}
const PATH = "/api/v1/cut/admin/runtime-mode";
const LABELS: Record<Mode, string> = { off: "关闭", test: "管理员测试", live: "正式运营" };
const SHORT: Record<Mode, string> = { off: "禁止付费调用", test: "仅指定会员，不扣积分", live: "有权限的用户按价扣费" };
const WARNINGS: Record<Mode, string> = {
  off: "关闭后禁止付费调用。已保存的配置会保留。",
  test: "仅指定且有权限的会员可真实调用。用户不扣积分，供应商可能收费。",
  live: "有权限的用户将真实调用模型，按发布价扣除积分，供应商可能收费。",
};
const ICONS: Record<Mode, typeof Power> = { off: Power, test: FlaskConical, live: Rocket };
const TONE: Record<Mode, "neutral" | "warning" | "success"> = { off: "neutral", test: "warning", live: "success" };

export async function runtimeUsers(q: string): Promise<Member[]> {
  const query = q.trim();
  if (!query) return [];
  const data = await request<{ items?: Member[] }>("/api/v1/cut/admin/runtime-users", { query: { q: query } });
  if (!Array.isArray(data.items)) throw new Error("无法读取会员");
  return data.items.filter((x) => typeof x.id === "string" && x.id);
}
const memberLabel = (m: Member) => [...new Set([m.displayName, m.username, m.id].filter(Boolean))].join(" · ");

export function RuntimePage() {
  const role = useAuth((s) => s.role);
  if (role !== "super") return <NoAccessPage />;
  return <Runtime />;
}
function NoAccessPage() {
  return (
    <div className="adm-page">
      <PageHeader title="运行模式" subtitle="关闭 · 管理员测试 · 正式运营" />
      <NoAccess page="runtime" label="运行模式" />
    </div>
  );
}

function Runtime() {
  const loadBadges = useApp((s) => s.loadBadges);
  const [active, setActive] = useState<RuntimeState | null>(null);
  const [draft, setDraft] = useState<Mode | null>(null);
  const [member, setMember] = useState<Member | null>(null);
  /** 已保存的测试会员（反查到的名字），与正在选择的 member 分开 */
  const [tester, setTester] = useState<Member | null>(null);
  const [waiting, setWaiting] = useState(true);
  const [note, setNote] = useState("");
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<Member[] | string | null>(null);
  const [confirmNode, ask] = useConfirm();
  const cloudOff = useCutLock();
  const seq = useRef(0);
  const searchSeq = useRef(0);

  const read = useCallback(async (msg = "") => {
    const ticket = ++seq.current;
    setWaiting(true);
    setQuery("");
    setResults(null);
    try {
      const data = await request<RuntimeState>(PATH);
      if (ticket !== seq.current) return;
      // 与旧版 read() 的校验相同
      if (!Object.hasOwn(LABELS, data.mode) || !Number.isSafeInteger(data.rev) || data.rev < 0 || (data.mode === "test" && !data.testerId)) throw new Error("运行模式数据无效");
      setActive(data);
      setDraft(data.mode);
      const saved = data.mode === "test" ? { id: data.testerId } : null;
      setMember(saved);
      setTester(saved);
      // 只有 ID 时反查补全名字，不阻塞切换
      if (saved)
        runtimeUsers(data.testerId)
          .then((rows) => {
            if (ticket !== seq.current) return;
            const found = rows.find((u) => u.id === saved.id);
            if (!found) return;
            setTester(found);
            setMember((m) => (m?.id === saved.id ? found : m));
          })
          .catch(() => undefined);
      setNote(msg);
    } catch (e) {
      if (ticket !== seq.current) return;
      setActive(null);
      setDraft(null);
      setNote("读取失败，请刷新核对。" + (e as Error).message);
    } finally {
      if (ticket === seq.current) setWaiting(false);
    }
  }, []);
  useEffect(() => {
    read();
  }, [read]);

  const locked = !!active && (!active.managed || active.hardLocked);
  const editable = !!active && !locked && !waiting;
  const changed = !!active && !!draft && (active.mode !== draft || (draft === "test" && member?.id !== active.testerId));
  const canApply = editable && changed && !(draft === "test" && !member);

  // 测试会员搜索：250 ms 防抖
  useEffect(() => {
    const q = query.trim();
    const s = ++searchSeq.current;
    if (!q || !editable || draft !== "test") {
      setResults(null);
      return;
    }
    setResults("正在查找…");
    const t = setTimeout(async () => {
      try {
        const rows = await runtimeUsers(q);
        if (s === searchSeq.current) setResults(rows.length ? rows : "未找到可选会员");
      } catch (e) {
        if (s === searchSeq.current) setResults("搜索失败，请重试。" + (e as Error).message);
      }
    }, 250);
    return () => clearTimeout(t);
  }, [query, editable, draft]);

  const pick = (m: Mode) => {
    if (!editable || draft === m || !active) return;
    setQuery("");
    setDraft(m);
    setMember(m === "test" && active.mode === "test" ? tester || { id: active.testerId } : null);
  };

  const apply = async () => {
    if (!canApply || !active || !draft) return;
    const mode = draft;
    const testerId = mode === "test" ? member!.id : "";
    const ok = await ask({
      title: `切换到「${LABELS[mode]}」？`,
      body: (
        <>
          {testerId && <p>指定会员：{memberLabel(member!)}。</p>}
          <p>{WARNINGS[mode]}</p>
        </>
      ),
      confirm: mode === "live" ? "确认正式运营" : "确认切换",
      tone: mode === "live" ? "danger" : "primary",
      consent: mode === "live" ? "我确认开启真实调用和积分扣费" : undefined,
    });
    if (!ok) return;
    setWaiting(true);
    setNote("正在保存…");
    try {
      const json: Record<string, unknown> = { mode, testerId, rev: active.rev };
      if (mode === "live") json.confirmLive = true;
      await request(PATH, { method: "PUT", json });
      await read();
      loadBadges();
    } catch (e) {
      const err = e as ApiError;
      await read(err.status === 409 ? "配置已变化，已重新读取，请再次确认。" : "切换未确认。" + err.message);
    }
  };

  const current = active ? `当前 · ${LABELS[active.mode]}${active.mode === "test" ? " · " + (tester?.id === active.testerId ? memberLabel(tester) : active.testerId) : ""}` : waiting ? "正在读取…" : "状态未知";

  return (
    <div className="adm-page">
      <PageHeader
        title="运行模式"
        subtitle="AI 调用是否真实发生、是否扣积分，由这里决定"
        actions={
          <Button variant="secondary" icon={<RefreshCw />} onClick={() => read()} disabled={waiting}>
            刷新运行模式
          </Button>
        }
      />
      <CutLockBanner>现在只开放本机 MCP 剪辑，云端 AI 已关闭，运行模式固定为「关闭」，不能在后台切换。</CutLockBanner>
      <Card
        padding="md"
        title="AI 运行模式"
        icon={<Bot />}
        actions={
          <Chip tone={active ? TONE[active.mode] : "neutral"} dot role="status">
            {current}
          </Chip>
        }
      >
        {!active && !waiting ? (
          <EmptyState
            icon={<Bot />}
            tone="danger"
            title="运行模式读取失败"
            reason={`${note || "服务端没有返回有效的运行模式"}。切换前必须先读到当前状态，请重试；仍失败时检查剪辑网关是否已启动。`}
            actions={
              <Button variant="secondary" icon={<RefreshCw />} onClick={() => read()}>
                重新读取
              </Button>
            }
          />
        ) : (
          <>
            <div className="u6-modes" role="group" aria-label="选择运行模式">
              {(Object.keys(LABELS) as Mode[]).map((m) => {
                const Icon = ICONS[m];
                return (
                  <button key={m} type="button" className={"u6-mode is-" + m} aria-pressed={draft === m} disabled={!editable} onClick={() => pick(m)}>
                    <Icon />
                    <b>{LABELS[m]}</b>
                    <small>{SHORT[m]}</small>
                    {active?.mode === m && <span className="u6-mode__now">当前</span>}
                  </button>
                );
              })}
            </div>
            {locked && !cloudOff && (
              <p className="u6-callout is-warning">
                <Lock /> 部署策略固定，后台不可切换。这台服务器的运行模式由启动参数或环境配置决定；要改动，请调整部署配置后重启服务。
              </p>
            )}
            {draft === "test" && !locked && (
              <div className="u6-picker">
                <label className="u6-field">
                  <span>指定测试会员</span>
                  <SearchInput value={query} onChange={setQuery} placeholder="搜索账号、昵称或会员 ID" disabled={!editable} aria-label="指定测试会员" />
                </label>
                <p className="u6-picker__sel">
                  <UserCheck /> {member ? "已选 " + ([...new Set([member.displayName, member.username].filter(Boolean))].join(" · ") || member.id) : "请选择一名会员"}
                </p>
                <div aria-live="polite" className="u6-picker__list">
                  {typeof results === "string" ? (
                    <p className="hh-muted">{results}</p>
                  ) : (
                    results?.map((u) => (
                      <button
                        key={u.id}
                        type="button"
                        className="u6-member"
                        onClick={() => {
                          setMember(u);
                          setQuery("");
                        }}
                      >
                        <Search /> {memberLabel(u)}
                      </button>
                    ))
                  )}
                </div>
              </div>
            )}
            <div className="u6-mode-foot">
              <span role="status" className="u6-mode-foot__note">
                {[note, draft ? WARNINGS[draft] : ""].filter(Boolean).join(" ")}
              </span>
              <Button variant="primary" disabled={!canApply} onClick={apply}>
                应用模式
              </Button>
            </div>
          </>
        )}
      </Card>
      <Card padding="md" title="三种模式的区别">
        <ul className="u6-modes-help">
          {(Object.keys(LABELS) as Mode[]).map((m) => (
            <li key={m}>
              <Chip tone={TONE[m]} size="sm">
                {LABELS[m]}
              </Chip>
              <span>{WARNINGS[m]}</span>
            </li>
          ))}
        </ul>
        <p className="hh-muted">旧配置的查看、换绑与删除在「功能与剪辑方案 → 功能管理」的「旧配置」里。</p>
      </Card>
      {confirmNode}
    </div>
  );
}
