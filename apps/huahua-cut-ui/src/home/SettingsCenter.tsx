import { Bot, Copy, Database, Download, FolderOpen, HardDrive, Info, Keyboard, LogIn, LogOut, Monitor, Plug, RefreshCw, Scissors, Trash2, UserRound } from "lucide-react";
import { Avatar, Button, Chip, Dialog, Logo, Seg, Switch } from "@hh/ui";
import { SHORTCUTS as EDITOR_KEYS } from "@/editor/Shortcuts";
import { useEffect, useState, type ReactNode } from "react";
import { SkillsCard, soundSources } from "@/editor/AgentPanel";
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

// 快捷键只有一份来源：editor/Shortcuts.tsx（剪辑台「?」弹层用的同一张表），这里补上鼠标操作
const SHORTCUTS: [string, string][] = [
  ...EDITOR_KEYS.flatMap((g) => g.keys.map(([k, n]) => [n, k] as [string, string])),
  ["框选多个片段", "时间线空白处拖动"],
];

const fmtBytes = (n: number) => (n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(2)} GB`);

/** 设置中心：左侧分类，右侧内容。MCP 连接也在这里，不再占编辑器面板。 */
export function SettingsCenter() {
  const tab = useCut((s) => s.settingsTab) || "general";
  const openSettings = useCut((s) => s.openSettings);
  const close = () => useCut.setState({ settingsTab: null });
  const cur = TABS.find((t) => t.id === tab);
  return (
    <Dialog open width={920} className="setc-dialog" onClose={close} eyebrow="设置" title={cur?.name}>
      <div className="setc">
        <aside aria-label="设置分类">
          {TABS.map((t) => (
            <button key={t.id} className={tab === t.id ? "on" : ""} aria-current={tab === t.id ? "page" : undefined} onClick={() => openSettings(t.id)}>{t.icon}{t.name}</button>
          ))}
        </aside>
        <div className="setc-main">
          <div className="setc-bd" key={tab}>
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
    </Dialog>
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
  return <Switch checked={on} onChange={onChange} />;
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
        <Seg size="sm" aria-label="图标大小" value={ic} onChange={(k) => { setIc(k); setIconSize(k); }} options={[{ value: "s", label: "小" }, { value: "m", label: "标准" }, { value: "l", label: "大" }]} />
      </Row>
      <Row name="开机动画" desc="花花工具箱星点开屏。关掉后启动完成立即进入；开着时可按 ESC 或点「跳过」">
        <Toggle on={!settings.splashOff} onChange={(v) => saveSettings({ splashOff: !v })} />
      </Row>
      <Row name="界面动效" desc="精简模式关掉背景极光等装饰动画，老电脑更流畅">
        <Seg size="sm" aria-label="界面动效" value={fx} onChange={(k) => { setFx(k); localStorage.setItem("cut-fx", k); document.body.classList.toggle("fx-low", k === "low"); }} options={[{ value: "full", label: "全开" }, { value: "low", label: "精简" }]} />
      </Row>
      <Row name="界面缩放" desc={isHost ? "高分屏或小屏幕时调整整体大小" : "在花花剪辑桌面版里可用"}>
        <Seg size="sm" aria-label="界面缩放" value={String(zoom)} onChange={(v) => { const z = Number(v); setZoom(z); localStorage.setItem("cut-zoom", String(z)); native.zoom(z); }}
          options={[0.9, 1, 1.1, 1.25].map((z) => ({ value: String(z), label: `${Math.round(z * 100)}%`, disabled: !isHost }))} />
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
        <Seg size="sm" aria-label="导入素材时" value={settings.mediaCopy ? "copy" : "keep"} onChange={(v) => saveSettings({ mediaCopy: v === "copy" })}
          options={[{ value: "keep", label: "用原位置" }, { value: "copy", label: "复制一份" }]} />
      </Row>
      {settings.mediaCopy && (
        <DirRow name="复制到" desc="每个草稿一个子文件夹；已经导入的素材不受影响" value={settings.mediaDir} fallback={info?.defaultMediaDir}
          onPick={async () => { const d = await native.pickFolder(settings.mediaDir || info?.defaultMediaDir || "", "素材保存位置"); if (d) saveSettings({ mediaDir: d }); }}
          onReset={() => saveSettings({ mediaDir: "" })} />
      )}
      <Row name="草稿和缓存" desc="草稿文件、缩略图、波形缓存放在数据目录（设置 → 存储 可清理缓存）"><span className="mono">{info?.dataDir || "正在读取"}</span></Row>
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
      <div className="ex-dir">
        <span title={value || fallback}>{value || fallback || "自动"}</span>
        <Button icon={<FolderOpen />} onClick={onPick}>更改</Button>
        {value && <Button onClick={onReset}>默认</Button>}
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
        <Chip tone={exportInfo?.hwEncoders?.length ? "success" : "neutral"}>{exportInfo?.hwEncoders?.length ? exportInfo.hwEncoders.join(" · ") : "检测中 / 不可用"}</Chip>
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
        : "还没有云端调用记录 · 使用云端 AI 后会在这里列出每一笔扣费和退回")}>
        <Button disabled={loading} icon={<RefreshCw />} onClick={() => setRefresh(v => v + 1)}>更新明细</Button>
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
        <Avatar name={cloud.user?.displayName || cloud.user?.username || tbName || "花"} size={44} tone="accent" />
        <div className="who">
          <b>{cloud.loggedIn ? cloud.user?.displayName || cloud.user?.username : tbName || "未同步账号"}</b>
          <span>
            {cloud.loggedIn
              ? (cloud.balance === undefined ? "花花工具箱账号 · 正在读取积分余额" : `花花工具箱账号 · 积分余额 ${fmtPts(cloud.balance)}`)
              : cloud.error || (tbName
                ? "已同步工具箱账号 · 本机模式，云端积分暂不可用"
                : "花花剪辑不单独登录。在花花工具箱里打开花花剪辑，账号和积分会自动同步过来；单独打开时暂不支持账号")}
          </span>
        </div>
        <Button icon={<RefreshCw />} onClick={() => loadCloud()}>刷新</Button>
      </div>
      {cloud.loggedIn && <Receipts key={cloud.url + (cloud.user?.id || cloud.toolboxUser?.username || "")} />}
      <Row name="生成前确认" desc="单次预计超过设定积分时先弹窗确认，扣费与退款以回执为准">
        <Seg size="sm" aria-label="生成前确认" value={String(settings.confirmCost || 0)} onChange={(v) => saveSettings({ confirmCost: Number(v) })}
          options={[0, 1, 5, 10, 50].map((v) => ({ value: String(v), label: v === 0 ? "不确认" : `>${v}` }))} />
      </Row>
      <Row name="云端地址" desc="跟随花花工具箱"><span className="mono">{cloud.url || "未连接 · 在花花工具箱里打开花花剪辑后自动填入"}</span></Row>
      <Row name="已接入的 AI 服务" desc={cloud.loggedIn ? "云端网关开通的服务；带「测试」的是自己接的 API" : "登录云端后显示"}>
        <div className="svc-list">
          {cloudSvcs.length ? cloudSvcs.map(({ cap, s }) => (
            <Chip key={s.id} size="sm" tone={s.tags?.includes("测试") ? "info" : "neutral"} title={s.id}>{cap} · {s.name}</Chip>
          )) : <span className="sdesc">{cloud.loggedIn ? "云端网关还没有开通服务，请联系站长在后台发布" : "登录花花工具箱后显示"}</span>}
        </div>
      </Row>
    </>
  );
}

function Mcp() {
  const { info, clients, settings, saveSettings, toast } = useCut();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 5000);
    return () => window.clearInterval(timer);
  }, []);
  if (!info) return null;
  const exe = info.exe;
  const live = Object.entries(clients).filter(([, t]) => now - t < 10 * 60 * 1000);
  async function copyAgent() {
    const config = { command: exe, args: ["mcp-stdio"], env: { HUAHUA_CUT_DATA: info!.dataDir } };
    const prompt = [
      "请为当前 Agent 连接本机花花剪辑。使用你支持的 MCP 注册方式，服务名 huahua-cut，传输 stdio，配置如下。",
      JSON.stringify(config),
      "无需读取、复制或显示令牌。若已连接，直接调用 get_editor_info 验证可用性。仅验证连接，等待我指定草稿和任务。",
      "先用 list_skills 检查 choicePending。待确认时先问声音来源（画面分析收费、本机音效库免费、洛雪音乐免费），再问字幕或本地 Skill。确认后遵循 soundMode 和 selectedSkill，调用 get_skill 读取全文。上传或扣费须另行确认。多步任务请一次提交 submit_edit_plan，独立步骤不设依赖，剪辑完成后由我手动导出。",
    ].join("\n");
    try {
      await navigator.clipboard.writeText(prompt);
      toast("连接说明已复制，请粘贴到本机 Agent", "ok");
    } catch { toast("无法写入剪贴板，请允许剪贴板访问后重试", "err"); }
  }
  return (
    <>
      <p className="sdesc">保持花花剪辑打开，将连接说明粘贴到本机 Agent。连接后可读取草稿、剪辑和添加字幕。成片由你手动导出。</p>
      <div className="mcp-box">
        <div role="status" className="mcp-st"><Chip dot tone={live.length ? "success" : "neutral"}>{live.length ? "连接成功 · 近 10 分钟有活动" : "等待连接或调用"}</Chip>{live.map(([n]) => <Chip key={n} size="sm" tone="success" icon={<Bot />}>{n}</Chip>)}</div>
        <div className="mcp-btns">
          <Button disabled={!exe} icon={<Copy />} onClick={copyAgent}>复制到你的 Agent</Button>
        </div>
      </div>
      <Row name="声音与字幕" desc={settings.soundMode ? "上次选择 · "+soundSources[settings.soundMode] : "先选择声音来源，再选择字幕或本地 Skill"}>
        <Button onClick={() => window.dispatchEvent(new CustomEvent("cut-method",{detail:"MCP"}))}>选择方案</Button>
      </Row>
      <Row name="剪辑计划" desc="编程工具提交的多步剪辑计划，是否要你在界面上点「执行」">
        <Seg size="sm" aria-label="MCP 修改方式" value={settings.requirePlanApproval ? "confirm" : "auto"} onChange={(v) => saveSettings({ requirePlanApproval: v === "confirm" })}
          options={[{ value: "confirm", label: "确认后执行" }, { value: "auto", label: "自动执行" }]} />
      </Row>
      <Row name="并行光标" desc="独立步骤分批处理，有依赖的步骤依次执行">
        <div className="srange"><input type="range" min={1} max={16} step={1} value={settings.cursors} onChange={(e) => saveSettings({ cursors: Number(e.target.value) })} /><em>{settings.cursors}</em></div>
      </Row>
      <Row name="执行节奏" desc="控制计划步骤的间隔。单次工具调用的等待时间由 Agent 决定">
        <Seg size="sm" aria-label="演示速度" value={String(settings.pace)} onChange={(v) => saveSettings({ pace: Number(v) })} options={[1, 1.5, 2, 5].map((p) => ({ value: String(p), label: `${p}x` }))} />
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
        <div className="ex-dir"><span title={st?.dataDir}>{st?.dataDir || "…"}</span>{isHost && st && <Button icon={<FolderOpen />} onClick={() => native.openPath(st.dataDir)}>打开</Button>}</div>
      </Row>
      <Row name="草稿"><span className="mono">{st ? `${st.projects} 个` : "…"}</span></Row>
      <Row name="AI 生成的素材" desc="配音、图片等，被草稿引用，不会被清理"><span className="mono">{st ? fmtBytes(st.aiBytes) : "…"}</span></Row>
      <Row name="缓存" desc="缩略图和音频波形，清理后用到时会自动重新生成">
        <span className="mono" style={{ marginRight: 10 }}>{st ? fmtBytes(st.cacheBytes) : "…"}</span>
        <Button icon={<Trash2 />} loading={busy} disabled={!st?.cacheBytes} onClick={async () => {
          setBusy(true);
          try { const r = await api.clearCache(); toast(`已清理 ${fmtBytes(r.freed)}`, "ok"); await load(); } catch (e: any) { toast(e.message, "err"); } finally { setBusy(false); }
        }}>清理缓存</Button>
      </Row>
    </>
  );
}

function About() {
  const info = useCut((s) => s.info);
  return (
    <div className="about">
      <Logo size={72} />
      <b>花花剪辑</b>
      <span>花花工具箱 · AI 智能剪辑</span>
      <div className="about-meta">
        <div><span>版本</span><em>{info?.version || "正在读取"} · 随花花工具箱更新</em></div>
        <div><span>FFmpeg</span><em>{info?.ffmpeg ? "就绪" : "未找到"}</em></div>
        <div><span>MCP 工具</span><em>{info?.mcp.tools.length ?? "正在读取"}</em></div>
      </div>
    </div>
  );
}
