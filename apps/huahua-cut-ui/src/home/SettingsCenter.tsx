import { FORCE_MOTION, systemStill } from "@/editor/crew/state";
import { ask } from "@/fx/confirm";
import { ExportIcon } from "@/fx/icons";
import { CircleDollarSign, HardDrive, Info, LayoutDashboard, ListChecks, Monitor, Plug, Scissors, X } from "lucide-react";
import { Button, IconButton, Logo, Seg, Switch, useEscape, useFocusTrap, Portal } from "@hh/ui";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { SkillsCard, soundSources } from "@/editor/AgentPanel";
import { planPrice, testPlan } from "@/editor/releasePrice";
import { liveClients } from "@/editor/TopBar";
import { agentPlans, skillName } from "@/lib/agentSkill";
import { api } from "@/lib/api";
import { isHost, native } from "@/lib/native";
import { useCut } from "@/lib/store";
import { resetLayout, setRestoreTabs, useLayout } from "@/lib/workspace";
import type { StorageInfo } from "@/lib/types";
import { US } from "@/lib/util";
import { CreditsPage } from "./CreditsPage";
import { ShortcutPrefs } from "./ShortcutPrefs";
import { PlayPrefs } from "./PlayPrefs";
import { SpeechPrefs } from "./SpeechPrefs";

const TABS: { id: string; name: string; icon: ReactNode }[] = [
  { id: "general", name: "通用", icon: <Monitor /> },
  { id: "edit", name: "剪辑与素材", icon: <Scissors /> },
  { id: "export", name: "导出", icon: <ExportIcon /> },
  { id: "agent", name: "执行设置", icon: <ListChecks /> },
  { id: "credits", name: "账号", icon: <CircleDollarSign /> },
  { id: "mcp", name: "MCP 连接", icon: <Plug /> },
  { id: "storage", name: "存储", icon: <HardDrive /> },
  { id: "about", name: "关于", icon: <Info /> },
];

const fmtBytes = (n: number) => (n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : n < 1024 ** 3 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(2)} GB`);

/** 设置：左边 8 页，右边内容 */
export function SettingsCenter() {
  const tab = useCut((s) => s.settingsTab) || "general";
  const user = useCut((s) => (s.cloud.loggedIn ? s.cloud.user?.displayName || s.cloud.user?.username : ""));
  const openSettings = useCut((s) => s.openSettings);
  const close = () => useCut.setState({ settingsTab: null });
  const cur = TABS.find((t) => t.id === tab) || TABS[0];
  const box = useRef<HTMLDivElement>(null);
  useEscape(true, close);
  useFocusTrap(box, true);
  return (
    <Portal>
      <div className="hh-layer hh-layer--dialog set-layer">
        <div className="hh-layer__mask" onClick={close} aria-hidden />
        <div className="set" role="dialog" aria-modal aria-label="设置" tabIndex={-1} ref={box}>
          <nav className="set-nav" aria-label="设置分类" ref={(n) => { if (n && n.scrollWidth > n.clientWidth) n.querySelector<HTMLElement>(".on")?.scrollIntoView({ block: "nearest", inline: "center" }); }}>
            <h2>设置</h2>
            {TABS.map((t) => (
              <button key={t.id} type="button" className={cur.id === t.id ? "on" : ""} data-autofocus={cur.id === t.id || undefined} aria-current={cur.id === t.id ? "page" : undefined} onClick={() => openSettings(t.id)}>{t.icon}{t.name}</button>
            ))}
          </nav>
          <div className="set-body" key={cur.id} data-page={cur.id}>
            <header><h2>{cur.name}</h2>{cur.id === "credits" && user && <span>花花工具箱账号 · {user}</span>}</header>
            {cur.id === "general" && <General />}
            {cur.id === "edit" && <EditPrefs />}
            {cur.id === "export" && <ExportPrefs />}
            {cur.id === "agent" && <AgentPrefs />}
            {cur.id === "credits" && <CreditsPage />}
            {cur.id === "mcp" && <Mcp />}
            {cur.id === "storage" && <Storage />}
            {cur.id === "about" && <About />}
          </div>
          <IconButton className="ic set-x" label="关闭设置" icon={<X />} onClick={close} />
        </div>
      </div>
    </Portal>
  );
}

export function Row({ name, desc, children }: { name: ReactNode; desc?: ReactNode; children?: ReactNode }) {
  return (
    <div className="srow">
      <div className="sl"><b>{name}</b>{desc && <span>{desc}</span>}</div>
      <div className="sr">{children}</div>
    </div>
  );
}

function Range({ label, min, max, step, value, text, onChange }: { label: string; min: number; max: number; step: number; value: number; text: string; onChange: (v: number) => void }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  const commit = () => v !== value && onChange(v);
  return (
    <div className="srange">
      <input type="range" aria-label={label} min={min} max={max} step={step} value={v} style={{ "--v": `${((v - min) / (max - min)) * 100}%` } as React.CSSProperties}
        onChange={(e) => setV(Number(e.target.value))} onPointerUp={commit} onKeyUp={commit} onBlur={commit} />
      <em className="num">{v === value ? text : text.replace(/[\d.]+/, String(v))}</em>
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
  const restoreTabs = useLayout((s) => s.restoreTabs);
  return (
    <>
      <Row name="重新打开软件时" desc="顶部的草稿标签。没恢复的草稿都还在项目列表里">
        <Seg size="sm" aria-label="重新打开软件时" value={restoreTabs ? "all" : "last"} onChange={(v) => setRestoreTabs(v === "all")}
          options={[{ value: "last", label: "只恢复上次在剪的" }, { value: "all", label: "恢复全部标签" }]} />
      </Row>
      <Row name="版块布局" desc="剪辑台里按住版块左边的把手可以拖到别处，拖分界线改大小，都会自动保存">
        <Button icon={<LayoutDashboard />} onClick={() => { resetLayout(); useCut.getState().toast("已恢复默认布局", "ok"); }}>恢复默认布局</Button>
      </Row>
      <Row name="图标大小" desc="按钮、侧栏和菜单里图标的大小，只改图标不改文字">
        <Seg size="sm" aria-label="图标大小" value={ic} onChange={(k) => { setIc(k); setIconSize(k); }} options={[{ value: "s", label: "小" }, { value: "m", label: "标准" }, { value: "l", label: "大" }]} />
      </Row>
      <Row name="开机动画" desc="花花工具箱星点开屏。关掉后启动完成立即进入；开着时可按 ESC 或点「跳过」">
        <Toggle on={!settings.splashOff} onChange={(v) => saveSettings({ splashOff: !v })} />
      </Row>
      <Row name="界面动效" desc="精简模式关掉点击时的小动画，老电脑更流畅">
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
        <Range label="图片默认时长" min={1} max={10} step={0.5} value={img} text={`${img} 秒`} onChange={(v) => saveSettings({ imageDurUs: Math.round(v * US) })} />
      </Row>
      <Row name="转场默认时长">
        <Range label="转场默认时长" min={0.2} max={2} step={0.1} value={tr} text={`${tr.toFixed(1)} 秒`} onChange={(v) => saveSettings({ transitionDurUs: Math.round(v * US) })} />
      </Row>
      <h3 className="sgroup">素材保存位置</h3>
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
      <PlayPrefs />
      <SpeechPrefs />
      <h3 className="sgroup">时间线</h3>
      <Row name="时间线吸附" desc="拖动、裁剪片段时自动对齐到片段边缘、播放头和标记">
        <Toggle on={!settings.snapOff} onChange={(v) => saveSettings({ snapOff: !v })} />
      </Row>
      <ShortcutPrefs />
    </>
  );
}

function DirRow({ name, desc, value, fallback, onPick, onReset }: { name: string; desc?: string; value?: string; fallback?: string; onPick: () => void; onReset: () => void }) {
  return (
    <Row name={name} desc={desc}>
      <div className="ex-dir">
        <span title={value || fallback}>{value || fallback || "自动"}</span>
        <Button onClick={onPick}>更改</Button>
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
        <span className="mono">{exportInfo?.hwEncoders?.length ? exportInfo.hwEncoders.join(" · ") : exportInfo ? "这台电脑没有可用的显卡编码，导出时用处理器" : "正在检测"}</span>
      </Row>
    </>
  );
}

/** 执行设置：内置对话和外接工具提交的计划都按这里执行 */
function AgentPrefs() {
  const {settings,saveSettings}=useCut();
  const [motion, setMotion] = useState(() => localStorage.getItem(FORCE_MOTION) === "1");
  return (
    <>
      <Row name="对话改片" desc="流式显示改片方案。直接应用会在校验通过后写入时间线，可整组撤销。导出成片需要单独确认。">
        <Seg aria-label="对话改片应用方式" value={settings.dialogAutoApply ? "direct" : "preview"} onChange={(v) => saveSettings({ dialogAutoApply: v === "direct" })}
          options={[{ value: "preview", label: "预览后应用" }, { value: "direct", label: "直接应用" }]} />
      </Row>
      <Row name="并行光标" desc="互不影响的步骤同时做，1 到 16 个">
        <Range label="并行光标" min={1} max={16} step={1} value={settings.cursors} text={String(settings.cursors)} onChange={(v) => saveSettings({ cursors: v })} />
      </Row>
      <Row name="执行速度" desc="只影响画面上的操作速度">
        <Seg aria-label="执行速度" value={String(settings.pace)} onChange={(v) => saveSettings({ pace: Number(v) })} options={[1, 1.5, 2, 5].map((p) => ({ value: String(p), label: `${p}×` }))} />
      </Row>
      <Row name="光标样式" desc="颜色按工种区分：素材、剪辑、声音、调色、标题、字幕、交付">
        <Seg aria-label="光标样式" value={settings.cursorStyle || "arrow"} onChange={(v) => saveSettings({ cursorStyle: v as "arrow" | "compact" | "crosshair" })}
          options={[{ value: "arrow", label: "彩色光标" }, { value: "compact", label: "精简" }, { value: "crosshair", label: "十字准星" }]} />
      </Row>
      <Row name="时间线跟随" desc="跟着正在执行的位置滚动，你手动滚动时会暂停">
        <Switch aria-label="时间线跟随" checked={!settings.followOff} onChange={(v) => saveSettings({ followOff: !v })} />
      </Row>
      {systemStill() && (
        <Row name="光标动画" desc="系统关闭了动画效果，执行时看不到光标移动。打开后仍然播放">
          <Switch aria-label="光标动画" checked={motion} onChange={(v) => { localStorage.setItem(FORCE_MOTION, v ? "1" : ""); setMotion(v); }} />
        </Row>
      )}
      <Row name="停止执行后" desc="时间线回到执行前的样子"><span className="sdim">固定</span></Row>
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
  const live = liveClients(clients, Math.max(now, ...Object.values(clients)));
  const config = { command: exe || "", args: ["mcp-stdio"], env: { HUAHUA_CUT_DATA: info.dataDir } };
  const manual = `{ "mcpServers": { "huahua-cut": {
    "command": ${JSON.stringify(config.command)},
    "args": ${JSON.stringify(config.args)},
    "env": { "HUAHUA_CUT_DATA": ${JSON.stringify(config.env.HUAHUA_CUT_DATA)} } } } }`;
  const minutes = live.length ? Math.floor((Math.max(now, live[0][1]) - live[0][1]) / 60000) : 0;
  async function copyManual() {
    try {
      await navigator.clipboard.writeText(manual);
      toast("配置已复制，粘贴到工具的 MCP 配置文件里", "ok");
    } catch { toast("无法写入剪贴板，请允许剪贴板访问后重试", "err"); }
  }
  async function copyAgent() {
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
      <p className="set-lead">让 Claude Code、Codex 等本机工具直接操作当前草稿。用的时候保持花花剪辑打开，成片由你手动导出。</p>
      <Row name={<><i className={live.length ? "gdot" : "gdot is-off"} aria-hidden /><span role="status">{live.length ? `已连接 · ${live.map(([n]) => n).join("、")}` : "等待连接"}</span></>}
        desc={live.length ? `${minutes < 1 ? "刚刚" : `${minutes} 分钟前`}调用过剪辑工具` : "把连接说明粘贴给你的工具，它会自己接好"}>
        <button type="button" className="pill w" disabled={!exe} onClick={copyAgent}>复制连接说明</button>
      </Row>
      <div className="mcp-man">
        <div><b>手动配置</b><button type="button" className="btn" disabled={!exe} onClick={copyManual}>复制配置</button></div>
        <pre aria-label="MCP 手动配置" tabIndex={0}>{exe ? manual : "没有找到剪辑引擎程序的位置，请从花花工具箱启动花花剪辑后再复制。"}</pre>
      </div>
      <Row name="收到剪辑计划时" desc="只管剪辑计划要不要你点「执行」。批量操作和单步修改直接执行，可以撤销">
        <Seg aria-label="收到剪辑计划时" value={settings.requirePlanApproval ? "confirm" : "auto"} onChange={(v) => saveSettings({ requirePlanApproval: v === "confirm" })}
          options={[{ value: "confirm", label: "确认后执行" }, { value: "auto", label: "自动执行" }]} />
      </Row>
      <Row name="声音与字幕" desc={settings.soundMode && settings.soundMode!=="cloud" ? "上次选择：" + soundSources[settings.soundMode] : "先选声音来源，再选字幕或本地 Skill"}>
        <Button onClick={() => window.dispatchEvent(new CustomEvent("cut-method",{detail:"MCP"}))}>选择方案</Button>
      </Row>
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
        <div className="ex-dir"><span title={st?.dataDir}>{st?.dataDir || "…"}</span>{isHost && st && <Button onClick={() => native.openPath(st.dataDir)}>打开</Button>}</div>
      </Row>
      <Row name="草稿"><span className="mono">{st ? `${st.projects} 个` : "…"}</span></Row>
      <Row name="AI 生成的素材" desc="配音、图片等，被草稿引用，不会被清理"><span className="mono">{st ? fmtBytes(st.aiBytes) : "…"}</span></Row>
      <Row name="缓存" desc="缩略图、音频波形和预览文件，清理后用到时会自动重新生成">
        <span className="mono" style={{ marginRight: 10 }}>{st ? fmtBytes(st.cacheBytes) : "…"}</span>
        <Button loading={busy} disabled={!st?.cacheBytes} onClick={async () => {
          setBusy(true);
          try { const r = await api.clearCache(); toast(`已清理 ${fmtBytes(r.freed)}`, "ok"); await load(); } catch (e: any) { toast(e.message, "err"); } finally { setBusy(false); }
        }}>清理缓存</Button>
      </Row>
      {!!st?.uploadBytes && <Row name="浏览器里选的素材" desc={`存在数据目录的 uploads 文件夹。${st.unusedBytes ? `${fmtBytes(st.unusedBytes)} 没有草稿在用，已删除的草稿用过的也算` : "现在都有草稿在用"}`}>
        <span className="mono" style={{ marginRight: 10 }}>{fmtBytes(st.uploadBytes)}</span>
        <Button loading={busy} disabled={!st.unusedBytes} onClick={async () => {
          if (!(await ask({ title: `清理 ${fmtBytes(st.unusedBytes)} 没在用的素材？`, body: "只删读入时复制的那一份，你电脑里的原文件不动。清理后不能撤销。", ok: "清理" }))) return;
          setBusy(true);
          try { const r = await api.cleanUploads(); toast(`已清理 ${fmtBytes(r.freed)}`, "ok"); await load(); } catch (e: any) { toast(e.message, "err"); } finally { setBusy(false); }
        }}>清理没在用的</Button>
      </Row>}
    </>
  );
}

function About() {
  const info = useCut((s) => s.info);
  return (
    <div className="about">
      <Logo size={76} />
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
