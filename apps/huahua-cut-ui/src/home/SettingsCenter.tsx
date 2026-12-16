import { Bot, Copy, Database, Download, FolderOpen, HardDrive, Info, Keyboard, LogIn, LogOut, Monitor, Plug, RefreshCw, Scissors, Settings, Trash2, UserRound, X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { SkillsCard } from "@/editor/AgentPanel";
import { api, type Receipt } from "@/lib/api";
import { isHost, native } from "@/lib/native";
import { fmtPts, useCut } from "@/lib/store";
import type { StorageInfo } from "@/lib/types";
import { US } from "@/lib/util";

const TABS: { id: string; name: string; icon: ReactNode }[] = [
  { id: "general", name: "通用", icon: <Monitor /> },
  { id: "edit", name: "剪辑与素材", icon: <Scissors /> },
  { id: "export", name: "导出", icon: <Download /> },
  { id: "account", name: "AI 与账号", icon: <UserRound /> },
  { id: "mcp", name: "MCP 连接", icon: <Plug /> },
  { id: "storage", name: "存储", icon: <Database /> },
  { id: "about", name: "关于", icon: <Info /> },
];

const SHORTCUTS: [string, string][] = [
  ["播放 / 暂停", "Space"], ["分割", "Ctrl B"], ["向左裁剪（删掉播放头左边）", "Q"], ["向右裁剪（删掉播放头右边）", "W"],
  ["删除", "Delete"], ["波纹删除", "Shift Delete"], ["复制一份", "Ctrl D"], ["复制 / 粘贴", "Ctrl C / Ctrl V"], ["全选", "Ctrl A"], ["框选", "空白处拖动"],
  ["撤销", "Ctrl Z"], ["重做", "Ctrl Shift Z / Ctrl Y"], ["逐帧移动", "← →"], ["移动 1 秒", "Shift ← →"],
  ["回到开头", "Home"], ["放大 / 缩小时间线", "Ctrl + / Ctrl -"], ["导出", "Ctrl E"], ["取消选择", "Esc"],
];

const fmtBytes = (n: number) => (n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(2)} GB`);

/** 设置中心：左侧分类，右侧内容。MCP 连接也在这里，不再占编辑器面板。 */
export function SettingsCenter() {
  const tab = useCut((s) => s.settingsTab) || "general";
  const openSettings = useCut((s) => s.openSettings);
  const close = () => useCut.setState({ settingsTab: null });
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && close();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, []);
  return (
    <div className="modal-mask" onClick={close}>
      <div className="setc" onClick={(e) => e.stopPropagation()}>
        <aside>
          <div className="setc-title"><Settings /> 设置</div>
          {TABS.map((t) => (
            <button key={t.id} className={tab === t.id ? "on" : ""} onClick={() => openSettings(t.id)}>{t.icon}{t.name}</button>
          ))}
        </aside>
        <div className="setc-main">
          <div className="setc-hd"><b>{TABS.find((t) => t.id === tab)?.name}</b><button className="btn ghost icon" onClick={close}><X /></button></div>
          <div className="setc-bd">
            {tab === "general" && <General />}
            {tab === "edit" && <EditPrefs />}
            {tab === "export" && <ExportPrefs />}
            {tab === "account" && <Account />}
            {tab === "mcp" && <Mcp />}
            {tab === "storage" && <Storage />}
            {tab === "about" && <About />}
          </div>
        </div>
      </div>
    </div>
  );
}

function Row({ name, desc, children }: { name: string; desc?: ReactNode; children?: ReactNode }) {
  return (
    <div className="srow">
      <div className="sl"><b>{name}</b>{desc && <span>{desc}</span>}</div>
      <div className="sr">{children}</div>
    </div>
  );
}

function Toggle({ on, onChange }: { on: boolean; onChange: (v: boolean) => void }) {
  return <button className={`tog ${on ? "on" : ""}`} onClick={() => onChange(!on)} aria-pressed={on}><i /></button>;
}

/** 图标大小：小 / 标准 / 大，写在 <html data-icons> 上，由 styles.css 统一缩放 */
export function setIconSize(k: string) {
  localStorage.setItem("cut-icons", k);
  document.documentElement.dataset.icons = k;
}

function General() {
  const { settings, saveSettings } = useCut();
  const [fx, setFx] = useState(localStorage.getItem("cut-fx") || "full");
  const [zoom, setZoom] = useState(Number(localStorage.getItem("cut-zoom")) || 1);
  const [ic, setIc] = useState(localStorage.getItem("cut-icons") || "m");
  return (
    <>
      <Row name="图标大小" desc="按钮、侧栏和菜单里图标的大小，只改图标不改文字">
        <div className="seg">{[["s", "小"], ["m", "标准"], ["l", "大"]].map(([k, n]) => (
          <button key={k} className={ic === k ? "on" : ""} onClick={() => { setIc(k); setIconSize(k); }}>{n}</button>
        ))}</div>
      </Row>
      <Row name="开机动画" desc="花花工具箱星点开屏。关掉后启动完成立即进入；开着时可按 ESC 或点「跳过」">
        <Toggle on={!settings.splashOff} onChange={(v) => saveSettings({ splashOff: !v })} />
      </Row>
      <Row name="界面动效" desc="精简模式关掉背景极光等装饰动画，老电脑更流畅">
        <div className="seg">{[["full", "全开"], ["low", "精简"]].map(([k, n]) => (
          <button key={k} className={fx === k ? "on" : ""} onClick={() => { setFx(k); localStorage.setItem("cut-fx", k); document.body.classList.toggle("fx-low", k === "low"); }}>{n}</button>
        ))}</div>
      </Row>
      <Row name="界面缩放" desc={isHost ? "高分屏或小屏幕时调整整体大小" : "在花花剪辑桌面版里可用"}>
        <div className="seg">{[0.9, 1, 1.1, 1.25].map((z) => (
          <button key={z} disabled={!isHost} className={zoom === z ? "on" : ""} onClick={() => { setZoom(z); localStorage.setItem("cut-zoom", String(z)); native.zoom(z); }}>{Math.round(z * 100)}%</button>
        ))}</div>
      </Row>
    </>
  );
}

function EditPrefs() {
  const { settings, saveSettings, info } = useCut();
  const img = (settings.imageDurUs || 3 * US) / US;
  const tr = (settings.transitionDurUs || US / 2) / US;
  return (
    <>
      <Row name="图片默认时长" desc="图片放进时间线时的长度">
        <div className="srange"><input type="range" min={1} max={10} step={0.5} value={img} onChange={(e) => saveSettings({ imageDurUs: Math.round(Number(e.target.value) * US) })} /><em>{img} 秒</em></div>
      </Row>
      <Row name="转场默认时长">
        <div className="srange"><input type="range" min={0.2} max={2} step={0.1} value={tr} onChange={(e) => saveSettings({ transitionDurUs: Math.round(Number(e.target.value) * US) })} /><em>{tr.toFixed(1)} 秒</em></div>
      </Row>
      <div className="sgroup"><HardDrive size={14} /> 素材保存位置</div>
      <Row name="导入素材时" desc={settings.mediaCopy
        ? "复制一份到下面的文件夹（按草稿名分开），以后原文件移动、删除都不影响草稿；会多占一份硬盘空间"
        : "直接用电脑上原来位置的文件，不复制、不移动，不多占空间；原文件被移动或删除后，草稿里会显示素材丢失"}>
        <div className="seg">
          <button className={!settings.mediaCopy ? "on" : ""} onClick={() => saveSettings({ mediaCopy: false })}>用原位置</button>
          <button className={settings.mediaCopy ? "on" : ""} onClick={() => saveSettings({ mediaCopy: true })}>复制一份</button>
        </div>
      </Row>
      {settings.mediaCopy && (
        <DirRow name="复制到" desc="每个草稿一个子文件夹；已经导入的素材不受影响" value={settings.mediaDir} fallback={info?.defaultMediaDir}
          onPick={async () => { const d = await native.pickFolder(settings.mediaDir || info?.defaultMediaDir || "", "素材保存位置"); if (d) saveSettings({ mediaDir: d }); }}
          onReset={() => saveSettings({ mediaDir: "" })} />
      )}
      <Row name="草稿和缓存" desc="草稿文件、缩略图、波形缓存放在数据目录（设置 → 存储 可清理缓存）"><span className="mono">{info?.dataDir || "—"}</span></Row>
      <div className="sgroup"><Scissors size={14} /> 时间线</div>
      <Row name="时间线吸附" desc="拖动、裁剪片段时自动对齐到片段边缘、播放头和标记">
        <Toggle on={!settings.snapOff} onChange={(v) => saveSettings({ snapOff: !v })} />
      </Row>
      <div className="sgroup"><Keyboard size={14} /> 快捷键</div>
      <div className="keys">
        {SHORTCUTS.map(([n, k]) => <div key={n}><span>{n}</span><kbd>{k}</kbd></div>)}
      </div>
    </>
  );
}

function DirRow({ name, desc, value, fallback, onPick, onReset }: { name: string; desc?: string; value?: string; fallback?: string; onPick: () => void; onReset: () => void }) {
  return (
    <Row name={name} desc={desc}>
      <div className="ex-dir" style={{ width: 380 }}>
        <span title={value || fallback}>{value || fallback || "自动"}</span>
        <button className="btn" onClick={onPick}><FolderOpen /> 更改</button>
        {value && <button className="btn" onClick={onReset}>默认</button>}
      </div>
    </Row>
  );
}

function ExportPrefs() {
  const { settings, saveSettings, exportInfo, loadExports } = useCut();
  useEffect(() => { if (!exportInfo) loadExports().catch(() => undefined); }, [exportInfo, loadExports]);
  return (
    <>
      <DirRow name="默认导出位置" value={settings.exportDir} fallback={exportInfo?.defaultDir}
        onPick={async () => { const d = await native.pickFolder(settings.exportDir || exportInfo?.defaultDir || "", "默认导出位置"); if (d) saveSettings({ exportDir: d }); }}
        onReset={() => saveSettings({ exportDir: "" })} />
      <DirRow name="剪映草稿目录" desc="导出为剪映草稿时放到这里，剪映里直接能看到" value={settings.jianyingDir} fallback={exportInfo?.jianyingDir || "自动发现"}
        onPick={async () => { const d = await native.pickFolder(settings.jianyingDir || exportInfo?.jianyingDir || "", "剪映草稿目录"); if (d) saveSettings({ jianyingDir: d }); }}
        onReset={() => saveSettings({ jianyingDir: "" })} />
      <Row name="硬件编码" desc="导出时自动用显卡加速；在导出窗口里可以单独关掉">
        <span className="chip">{exportInfo?.hwEncoders?.length ? exportInfo.hwEncoders.join(" · ") : "检测中 / 不可用"}</span>
      </Row>
    </>
  );
}

const pts = (micros: number) => (micros / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
function billingLabel(r: Receipt) {
  if (r.billingStatus === "charged") return `已扣 ${pts(r.micros)} 积分`;
  if (r.billingStatus === "refunded") return r.reservedMicros > 0 ? `已退回 ${pts(r.reservedMicros)} 积分` : "已退回";
  if (r.billingStatus === "uncharged") return "未扣费";
  return r.micros > 0 ? `已扣 ${pts(r.micros)} 积分，余款待核对` : "待核对";
}

function Receipts() {
  const catalog = useCut(s => s.catalog);
  const [rows, setRows] = useState<Receipt[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let closed = false;
    setLoading(true);
    setError("");
    api.receipts().then(({ items }) => {
      if (!closed) setRows(items);
    }).catch(e => { if (!closed) setError(e.message); })
      .finally(() => { if (!closed) setLoading(false); });
    return () => { closed = true; };
  }, [refresh]);
  const actual = rows.filter(r => !r.simulated);
  const paid = (payer: string) => pts(actual.reduce((sum, r) => sum + (r.payer === payer ? r.micros : 0), 0));
  return (
    <section className="receipt-list">
      <Row name="我的积分明细" desc={loading ? "正在核对…" : error || (rows.length
        ? `本次返回 ${rows.length} 笔，实扣个人 ${paid("personal")} 积分、团队 ${paid("team")} 积分${paid("unknown") === "0" ? "" : "、来源待核对 " + paid("unknown") + " 积分"}，已排除模拟`
        : "暂无云端调用回执")}>
        <button className="btn" disabled={loading} onClick={() => setRefresh(v => v + 1)}><RefreshCw /> 更新明细</button>
      </Row>
      {!loading && !error && <div className="receipt-scroll">{rows.map((r, i) => (
        <div key={r.receiptId || i}>
          <div>
            <b>{r.product === "cut" ? "花花剪辑" : r.product === "canvas" ? "花花画布" : r.product} · {catalog?.capabilities.find(c => c.id === r.capability)?.name || r.capability}</b>
            <small>{new Date(r.time).toLocaleString("zh-CN")} · {r.attempted ? r.success ? "成功" : "失败" : "未发起"}</small>
            <small>回执号 {r.receiptId}</small>
          </div>
          <strong>{r.simulated ? "模拟 · " : ""}{r.payer === "team" ? "团队 · " : r.payer === "personal" ? "个人 · " : r.payer === "none" ? "" : "来源待核对 · "}{billingLabel(r)}</strong>
        </div>
      ))}</div>}
    </section>
  );
}

function Account() {
  const { cloud, settings, saveSettings, loadCloud, catalog } = useCut();
  const cloudSvcs = (catalog?.capabilities || []).flatMap((c) => c.services.filter((s) => s.cloud && s.available).map((s) => ({ cap: c.name, s })));
  const tbName = cloud.toolboxUser?.displayName || cloud.toolboxUser?.username;
  return (
    <>
      <div className="acct-card">
        <div className="avatar">{(cloud.user?.displayName || cloud.user?.username || "花").slice(0, 1)}</div>
        <div className="who">
          <b>{cloud.loggedIn ? cloud.user?.displayName || cloud.user?.username : tbName || "未同步账号"}</b>
          <span>
            {cloud.loggedIn
              ? `花花工具箱账号 · 积分余额 ${cloud.balance === undefined ? "—" : fmtPts(cloud.balance)}`
              : tbName
                ? "花花工具箱现在连的是本机，没有云端账号：AI 配音、字幕、文案、封面等云端能力暂不可用"
                : "花花剪辑不单独登录。在花花工具箱里打开花花剪辑，账号和积分会自动同步过来；单独打开时暂不支持账号"}
          </span>
        </div>
        <button className="btn" onClick={() => loadCloud()}><RefreshCw /> 刷新</button>
      </div>
      {cloud.loggedIn && <Receipts key={cloud.url + (cloud.user?.id || cloud.toolboxUser?.username || "")} />}
      <Row name="生成前确认" desc="单次预计超过设定积分时先弹窗确认，扣费与退款以回执为准">
        <div className="seg">{[0, 1, 5, 10, 50].map((v) => (
          <button key={v} className={(settings.confirmCost || 0) === v ? "on" : ""} onClick={() => saveSettings({ confirmCost: v })}>{v === 0 ? "不确认" : `>${v}`}</button>
        ))}</div>
      </Row>
      <Row name="云端地址" desc="跟随花花工具箱"><span className="mono">{cloud.url || "—"}</span></Row>
      <Row name="已接入的 AI 服务" desc={cloud.loggedIn ? "云端网关开通的服务；带「测试」的是自己接的 API" : "登录云端后显示"}>
        <div className="svc-list">
          {cloudSvcs.length ? cloudSvcs.map(({ cap, s }) => (
            <span key={s.id} className={`chip ${s.tags?.includes("测试") ? "cy" : ""}`} title={s.id}>{cap} · {s.name}</span>
          )) : <span className="mono">—</span>}
        </div>
      </Row>
    </>
  );
}

function Mcp() {
  const { info, clients, settings, saveSettings, toast } = useCut();
  const [showTools, setShowTools] = useState(false);
  if (!info) return null;
  const { url, token } = info.mcp;
  const exe = (info as any).exe as string | undefined;
  const live = Object.entries(clients).filter(([, t]) => Date.now() - t < 10 * 60 * 1000);
  const json = JSON.stringify({ mcpServers: { "huahua-cut": { type: "http", url, headers: { Authorization: `Bearer ${token}` } } } }, null, 2);
  const cc = `claude mcp add --transport http huahua-cut ${url} --header "Authorization: Bearer ${token}"`;
  const stdio = exe ? `claude mcp add huahua-cut -- "${exe}" mcp-stdio` : "";
  const copy = (t: string) => { native.copy(t); toast("已复制", "ok"); };
  return (
    <>
      <p className="sdesc">MCP 让 Claude Code、Cursor、Codex 等 AI 编程工具直接操作花花剪辑：读时间线、导入素材、剪切、加字幕、导出。每一步都会在时间线上显示光标，可以随时撤销。</p>
      <div className="mcp-box">
        <div className="mcp-st"><i className={`dot ${live.length ? "" : "off"}`} />{live.length ? `${live.length} 个工具已连接` : "等待连接"}{live.map(([n]) => <span key={n} className="chip ok"><Bot size={11} /> {n}</span>)}</div>
        <label>地址</label>
        <code>{url}</code>
        <label>令牌</label>
        <code className="blur" title="点击复制" onClick={() => copy(token)}>{token}</code>
        <div className="mcp-btns">
          <button className="btn" onClick={() => copy(cc)}><Copy /> 复制 Claude Code 命令</button>
          <button className="btn" onClick={() => copy(json)}><Copy /> 复制 JSON 配置</button>
          {stdio && <button className="btn" onClick={() => copy(stdio)}><Copy /> 复制 stdio 命令</button>}
          <button className="btn ghost" onClick={() => setShowTools(!showTools)}>{showTools ? "收起" : `${info.mcp.tools.length} 个工具`}</button>
        </div>
        {showTools && <div className="mcp-tools">{info.mcp.tools.map((t) => <span key={t} className="chip">{t}</span>)}</div>}
      </div>
      <Row name="剪辑计划" desc="编程工具提交的多步剪辑计划，是否要你在界面上点「执行」">
        <div className="seg">
          <button className={settings.requirePlanApproval ? "on" : ""} onClick={() => saveSettings({ requirePlanApproval: true })}>确认后执行</button>
          <button className={!settings.requirePlanApproval ? "on" : ""} onClick={() => saveSettings({ requirePlanApproval: false })}>自动执行</button>
        </div>
      </Row>
      <Row name="并行光标" desc="执行计划时同时显示几个光标">
        <div className="srange"><input type="range" min={1} max={16} step={1} value={settings.cursors} onChange={(e) => saveSettings({ cursors: Number(e.target.value) })} /><em>{settings.cursors}</em></div>
      </Row>
      <Row name="执行节奏" desc="越快越省时间，越慢越容易看清每一步">
        <div className="seg">{[1, 1.5, 2, 5].map((p) => <button key={p} className={settings.pace === p ? "on" : ""} onClick={() => saveSettings({ pace: p })}>{p}x</button>)}</div>
      </Row>
      <div className="sgroup">Skill（剪辑方法）</div>
      <SkillsCard />
    </>
  );
}

function Storage() {
  const toast = useCut((s) => s.toast);
  const [st, setSt] = useState<StorageInfo | null>(null);
  const [busy, setBusy] = useState(false);
  const load = () => api.storage().then(setSt).catch((e) => toast(e.message, "err"));
  useEffect(() => { load(); }, []);
  return (
    <>
      <Row name="数据目录" desc="草稿、缓存和 AI 生成的文件都在这里">
        <div className="ex-dir" style={{ width: 380 }}><span title={st?.dataDir}>{st?.dataDir || "…"}</span>{isHost && st && <button className="btn" onClick={() => native.openPath(st.dataDir)}><FolderOpen /> 打开</button>}</div>
      </Row>
      <Row name="草稿"><span className="mono">{st ? `${st.projects} 个` : "…"}</span></Row>
      <Row name="AI 生成的素材" desc="配音、图片等，被草稿引用，不会被清理"><span className="mono">{st ? fmtBytes(st.aiBytes) : "…"}</span></Row>
      <Row name="缓存" desc="缩略图和音频波形，清理后用到时会自动重新生成">
        <span className="mono" style={{ marginRight: 10 }}>{st ? fmtBytes(st.cacheBytes) : "…"}</span>
        <button className="btn" disabled={busy || !st?.cacheBytes} onClick={async () => {
          setBusy(true);
          try { const r = await api.clearCache(); toast(`已清理 ${fmtBytes(r.freed)}`, "ok"); await load(); } catch (e: any) { toast(e.message, "err"); } finally { setBusy(false); }
        }}><Trash2 /> 清理缓存</button>
      </Row>
    </>
  );
}

function About() {
  const info = useCut((s) => s.info);
  return (
    <div className="about">
      <img src="./brand/huahua-logo-256.png" alt="" />
      <b>花花剪辑</b>
      <span>花花工具箱 · AI 智能剪辑</span>
      <div className="about-meta">
        <div><span>版本</span><em>{info?.version || "—"}</em></div>
        <div><span>FFmpeg</span><em>{info?.ffmpeg ? "就绪" : "未找到"}</em></div>
        <div><span>MCP 工具</span><em>{info?.mcp.tools.length ?? "—"}</em></div>
      </div>
    </div>
  );
}
