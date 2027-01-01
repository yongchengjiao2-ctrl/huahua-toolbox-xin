/* AI 运行模式按站长保存的范围生效。
 * 读取 GET cut/admin/runtime-mode；切换 PUT {mode, testerIds, rev}（正式运营加 confirmLive:true）；测试会员 GET runtime-users?q= */
import { useCallback, useEffect, useRef, useState } from "react";
import { Bot, FlaskConical, Lock, Power, RefreshCw, Rocket, Search, UserCheck, X } from "lucide-react";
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
  testerIds?: string[];
  testers?: Member[];
  managed: boolean;
  hardLocked: boolean;
  dialogOnly?: boolean;
}
interface Member {
  id: string;
  username?: string;
  displayName?: string;
  inactive?: boolean;
}
const PATH = "/api/v1/cut/admin/runtime-mode";
const LABELS: Record<Mode, string> = { off: "关闭", test: "管理员测试", live: "正式运营" };
const SHORT: Record<Mode, string> = { off: "禁止付费调用", test: "仅指定会员，不扣积分", live: "有权限的用户按价扣费" };
const WARNINGS: Record<Mode, string> = {
  off: "关闭后禁止付费调用。已保存的配置会保留。",
  test: "仅指定且有权限的会员可真实调用。用户不扣积分，供应商可能收费。",
  live: "有权限的用户将真实调用模型，按发布价扣除积分，供应商可能收费。",
};
const DIALOG_SHORT: Record<Mode, string> = { off: "暂停对话改片", test: "站长和指定测试账号", live: "所有有剪辑权限的用户" };
const DIALOG_WARNINGS: Record<Mode, string> = {
  off: "暂停对话改片，保留模型配置。本机 MCP 可继续使用。",
  test: "站长和指定账号可以测试改片。使用上游渠道额度，不扣用户积分。",
  live: "对话改片开启后，所有有剪辑权限的登录用户均可调用已绑定的模型。调用消耗渠道额度，不扣用户积分。",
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
      <PageHeader title="AI 运行模式" subtitle="关闭 · 管理员测试 · 正式运营" />
      <NoAccess page="runtime" label="运行模式" />
    </div>
  );
}

function Runtime() {
  const me = useAuth((s) => s.user);
  const loadBadges = useApp((s) => s.loadBadges);
  const [dialogRevision, setDialogRevision] = useState(0);
  const [active, setActive] = useState<RuntimeState | null>(null);
  const [draft, setDraft] = useState<Mode | null>(null);
  const [members, setMembers] = useState<Member[]>([]);
  const [saved, setSaved] = useState<Member[]>([]);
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
      const ids = data.testerIds ?? (data.mode === "test" ? [data.testerId] : []);
      if (!Array.isArray(ids) || ids.some(id => !id || typeof id !== "string") ||
          new Set(ids).size !== ids.length || (data.mode === "test" ? ids[0] !== data.testerId : !!ids.length))
        throw new Error("测试名单数据无效");
      const selected = ids.map(id => data.testers?.find(u => u.id === id) ?? { id });
      setSaved(selected);
      setMembers(selected);
      if (!data.testerIds && data.testerId) {
        // Older gateways can only save one account. Keep that limitation
        // visible until both sides of the deployment have been upgraded.
        runtimeUsers(data.testerId).then(rows => {
          const found = rows.find(u => u.id === data.testerId);
          if (ticket !== seq.current || !found) return;
          setSaved([found]);
          setMembers(ms => ms.map(m => m.id === found.id ? found : m));
        }).catch(() => undefined);
      }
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
  const warnings = active?.dialogOnly ? DIALOG_WARNINGS : WARNINGS;
  const editable = !!active && !locked && !waiting;
  const multi = Array.isArray(active?.testerIds);
  const editingList = draft === "test" && active?.mode === "test";
  const added = members.filter(m => !saved.some(x => x.id === m.id));
  const removed = saved.filter(m => !members.some(x => x.id === m.id));
  const changed = !!active && !!draft && (active.mode !== draft || (editingList && !!(added.length || removed.length)));
  const canApply = editable && changed && !(draft === "test" && (!members.length || members.some(m => m.inactive)));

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
    if (m === "test" && !members.length) setMembers(saved.length ? saved : active.dialogOnly && me ? [me] : []);
  };

  const apply = async () => {
    if (!canApply || !active || !draft) return;
    const mode = draft;
    const testerIds = mode === "test" ? members.map(m => m.id) : [];
    const ok = await ask({
      title: editingList ? "保存测试名单？" : `切换到「${LABELS[mode]}」？`,
      body: (
        <>
          {mode === "test" && <div className="u6-audience-confirm">
            {added.length > 0 && <p>新增 {added.length} 人<br />{added.map(memberLabel).join("、")}</p>}
            {removed.length > 0 && <p>移除 {removed.length} 人<br />{removed.map(memberLabel).join("、")}</p>}
            <p>保存后名单共 {members.length} 人。{active.dialogOnly && "站长始终可用，名单外的普通账号无法调用对话改片。"}</p>
          </div>}
          <p>{warnings[mode]}</p>
        </>
      ),
      confirm: mode === "live" ? "确认正式运营" : editingList ? "确认保存" : "确认切换",
      tone: mode === "live" ? "danger" : "primary",
      consent: mode === "live" ? (active.dialogOnly ? "我确认向有剪辑权限的用户开放真实模型调用" : "我确认开启真实调用和积分扣费") : undefined,
    });
    if (!ok) return;
    setWaiting(true);
    setNote("正在保存…");
    try {
      const json: Record<string, unknown> = { mode, rev: active.rev };
      if (multi) json.testerIds = testerIds;
      else json.testerId = testerIds[0] || "";
      if (mode === "live") json.confirmLive = true;
      await request(PATH, { method: "PUT", json });
      await read(editingList ? `已保存 ${members.length} 名测试会员。` : `已切换到「${LABELS[mode]}」。`);
      setDialogRevision(v => v + 1);
      loadBadges();
    } catch (e) {
      const err = e as ApiError;
      if (err.status === 400) {
        setWaiting(false);
        setNote("名单未生效。" + err.message);
        return;
      }
      await read(err.status === 409 ? "配置已变化，已重新读取，请再次确认。" : "切换未确认。" + err.message);
    }
  };

  const current = active ? `当前 · ${LABELS[active.mode]}${active.mode === "test" ? ` · 已保存 ${saved.length} 人` : ""}` : waiting ? "正在读取…" : "状态未知";

  return (
    <div className="adm-page">
      <PageHeader
        title="AI 运行模式"
        subtitle="选择谁能使用花花剪辑的对话改片，保存后立即生效"
        actions={
          <Button variant="secondary" icon={<RefreshCw />} onClick={() => { setDialogRevision(v => v + 1); void read(); }} disabled={waiting}>
            刷新运行模式
          </Button>
        }
      />
      {locked && <CutLockBanner>旧版云端剪辑通道已关闭，历史配置仅供查看。</CutLockBanner>}
      <Card
        padding="md"
        title={active?.dialogOnly ? "对话改片的开放范围" : "运行模式"}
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
                    <small>{active?.dialogOnly ? DIALOG_SHORT[m] : SHORT[m]}</small>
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
              <div className="u6-picker u6-audience">
                <div className="u6-picker__sel">
                  <UserCheck /><b>指定测试会员</b><span>已选 {members.length} 人</span>
                  {me && active?.dialogOnly && <button type="button" className="adm-linkbtn" disabled={!editable || (members.length === 1 && members[0].id === me.id)}
                    onClick={() => { setMembers([me]); setQuery(""); }}>仅站长</button>}
                  {editingList && changed && <button type="button" className="adm-linkbtn" disabled={!editable} onClick={() => { setMembers(saved); setQuery(""); }}>还原名单</button>}
                </div>
                <p className="hh-muted">
                  {multi ? "搜索后点击账号即可追加，点击已选账号旁的 × 可移除。保存后生效。" : "当前服务器仅支持一名测试会员，更新服务器后可添加多人。"}
                  {active?.dialogOnly && "站长无需添加。"}
                </p>
                {!!members.length && <ul className="u6-selected" aria-label="已选测试会员">
                  {members.map(u => <li key={u.id}>
                    <span title={memberLabel(u)}>{memberLabel(u)}{u.inactive && "（已停用或没有剪辑权限）"}</span>
                    <button type="button" aria-label={`移除 ${memberLabel(u)}`} disabled={!editable}
                      onClick={() => setMembers(ms => ms.filter(x => x.id !== u.id))}><X /></button>
                  </li>)}
                </ul>}
                {members.some(m => m.inactive) && <p role="alert">请移除标出的账号，再保存名单。</p>}
                {!members.length && <p className="hh-muted">请选择测试会员{active?.dialogOnly ? "，或点击「仅站长」" : ""}。</p>}
                <SearchInput value={query} onChange={setQuery} placeholder="搜索账号、昵称或会员 ID" disabled={!editable} aria-label="指定测试会员" />
                <div aria-live="polite" className="u6-picker__list">
                  {typeof results === "string" ? <p className="hh-muted">{results}</p> : results?.map(u => {
                    const chosen = members.some(m => m.id === u.id);
                    return <button key={u.id} type="button" className="u6-member" disabled={!editable || chosen}
                      onClick={() => {
                        setMembers(ms => !multi ? [u] : ms.some(m => m.id === u.id) ? ms : [...ms, u]);
                        setNote("");
                      }}>
                      {chosen ? <UserCheck /> : <Search />}<span>{memberLabel(u)}</span><b>{chosen ? "已添加" : multi ? "添加" : "选用"}</b>
                    </button>;
                  })}
                </div>
              </div>
            )}
            <div className="u6-mode-foot">
              <span role="status" className="u6-mode-foot__note">
                {[note, draft ? warnings[draft] : ""].filter(Boolean).join(" ")}
              </span>
              <Button variant="primary" disabled={!canApply} onClick={apply}>
                {editingList ? "保存测试名单" : "应用模式"}
              </Button>
            </div>
          </>
        )}
      </Card>
      <DialogControl refresh={dialogRevision} />
      <Card padding="md" title="三种模式的区别">
        <ul className="u6-modes-help">
          {(Object.keys(LABELS) as Mode[]).map((m) => (
            <li key={m}>
              <Chip tone={TONE[m]} size="sm">
                {LABELS[m]}
              </Chip>
              <span>{warnings[m]}</span>
            </li>
          ))}
        </ul>
        <p className="hh-muted">{active?.dialogOnly ? "本机 MCP、声音设计和画布的服务设置保持不变。" : "旧配置可在「功能与剪辑方案 → 功能管理」中查看。"}</p>
      </Card>
      {confirmNode}
    </div>
  );
}

type DialogConfig = { enabled: boolean; rev: number; model: string; ready: boolean; message?: string };
const DIALOG = "/api/v1/cut/admin/dialog";

function DialogControl({ refresh }: { refresh: number }) {
  const [current, setCurrent] = useState<DialogConfig | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState("");
  const [confirmation, ask] = useConfirm();
  const version = useRef(0);
  const read = useCallback(async () => {
    const seq = ++version.current;
    setBusy("read");
    setNote("");
    try {
      const data = await request<DialogConfig>(DIALOG);
      if (seq === version.current) setCurrent(data);
    } catch (e) {
      if (seq === version.current) {
        setCurrent(null);
        setNote("读取改片开关失败。" + (e as Error).message);
      }
    } finally {
      if (seq === version.current) setBusy("");
    }
  }, []);
  useEffect(() => { void read(); }, [read, refresh]);

  const change = async () => {
    if (!current || busy) return;
    const enabled = !current.enabled;
    if (!(await ask({
      title: enabled ? "开启对话改片？" : "关闭对话改片？",
      body: enabled ? "开放范围由上方的 AI 运行模式决定。调用消耗上游渠道额度，不扣用户积分。" : "关闭后停止接受新的改片指令，已保存的草稿不受影响。",
      confirm: enabled ? "确认开启" : "确认关闭",
      tone: enabled ? "primary" : "danger",
    }))) return;
    setBusy("save");
    setNote("");
    try {
      const next = await request<DialogConfig>(DIALOG, { method: "PUT", json: { enabled, rev: current.rev } });
      setCurrent(next);
      setNote(next.enabled ? (next.ready ? "已开启，可以测试改片。" : "开关已保存。") : "已关闭。");
    } catch (e) {
      await read();
      setNote("没有保存。" + (e as Error).message);
    } finally { setBusy(""); }
  };

  const test = async () => {
    if (busy || !current?.ready) return;
    setBusy("test");
    setNote("正在用示例片段测试音量调整…");
    try {
      const data = await request<{ actions?: { kind: string; clipId: string; volume: number }[] }>("/api/v1/cut/dialog", {
        method: "POST",
        json: {
          instruction: "把选中片段的音量调到50%，只改音量。",
          selected: ["clip-a"], playheadUs: 1200000,
          clips: [
            { id: "clip-a", kind: "video", startUs: 0, durationUs: 5000000 },
            { id: "clip-b", kind: "video", startUs: 5000000, durationUs: 3000000 },
          ],
        },
      });
      const step = data.actions?.[0];
      setNote(data.actions?.length === 1 && step?.kind === "volume" && step.clipId === "clip-a" && step.volume === 0.5
        ? "测试成功。模型只调整了选中片段的音量，目标值为 50%。"
        : "测试未通过。返回的操作与示例指令不一致。");
    } catch (e) { setNote("测试失败。" + (e as Error).message); }
    finally { setBusy(""); }
  };
  return <Card padding="md" title="花花剪辑 · 对话改片" icon={<Bot />}
    actions={<Chip tone={current?.ready ? "success" : current?.enabled ? "warning" : "neutral"} dot>
      {!current ? busy ? "读取中" : "状态未知" : !current.enabled ? "已关闭" : current.ready ? "已开启" : current.model ? "已暂停" : "缺少模型"}
    </Chip>}>
    <p>使用共享文本模型 <b>{current?.model || "尚未绑定"}</b>。此服务不扣用户积分，真实调用可能产生上游费用。</p>
    {current?.enabled && !current.ready && <p role="status">{current.message || "请检查 AI 运行模式和模型绑定。"}</p>}
    <p>测试会提交两个示例片段的参数，检查模型能否只把选中片段的音量调到 50%。不会读取用户草稿。</p>
    <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap" }}>
      <Button variant={current?.enabled ? "secondary" : "primary"} disabled={!!busy || !current || (!current.enabled && !current.model)} onClick={change}>
        {current?.enabled ? "关闭对话改片" : "开启对话改片"}
      </Button>
      <Button variant="secondary" icon={<FlaskConical />} disabled={!!busy || !current?.ready} onClick={test}>
        {busy === "test" ? "测试中…" : "测试改片"}
      </Button>
      {note && <span role="status">{note}</span>}
    </div>
    {confirmation}
  </Card>;
}
