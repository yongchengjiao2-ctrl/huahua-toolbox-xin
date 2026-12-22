import { useState } from "react";
import {
  AlertTriangle,
  AudioLines,
  Bell,
  Bug,
  ChartLine,
  ChartNoAxesCombined,
  Coins,
  Copy,
  Cpu,
  Download,
  ExternalLink,
  Footprints,
  Globe,
  LayoutGrid,
  Layers,
  Link2,
  MessageSquare,
  Music,
  MoreHorizontal,
  Play,
  Plus,
  Printer,
  Receipt,
  RefreshCcw,
  Scissors,
  Settings,
  Shield,
  ShieldCheck,
  Sparkles,
  Trash2,
  Type,
  Undo2,
  User,
  Users,
  Wallet,
  Wand2,
  Zap,
} from "lucide-react";
import {
  Avatar,
  Badge,
  Button,
  Card,
  Checkbox,
  Chip,
  CommandPalette,
  CostBar,
  DateRange,
  DateRangeCalendar,
  Dialog,
  Dot,
  Drawer,
  EmptyState,
  Field,
  IconButton,
  Input,
  Logo,
  Menu,
  NavGroup,
  NavItem,
  PriceTag,
  Progress,
  SearchInput,
  Seg,
  Select,
  Sidebar,
  Stat,
  Steps,
  Switch,
  Table,
  Tabs,
  Textarea,
  Theme,
  Timeline,
  ToastProvider,
  ToastView,
  Tooltip,
  useToast,
  type Appearance,
  type Column,
  type CommandItem,
  type DateRangeValue,
} from "@hh/ui";

/* ------------------------------------------------------------------ 演示数据（与效果图一致） */

interface Order {
  no: string;
  user: string;
  uid: string;
  goods: string;
  amount: string;
  channel: string;
  status: "ok" | "pending" | "refund" | "fail";
  time: string;
}

const ORDERS: Order[] = [
  { no: "HH2612220931", user: "林小满", uid: "ID 10482", goods: "年度会员", amount: "¥328.00", channel: "微信支付", status: "ok", time: "09:31" },
  { no: "HH2612220912", user: "周屿", uid: "ID 10477", goods: "积分 1000 + 赠 100", amount: "¥99.00", channel: "人工转账", status: "pending", time: "09:12" },
  { no: "HH2612220847", user: "阿七工作室", uid: "团队 · 8 人", goods: "团队旗舰", amount: "¥999.00", channel: "支付宝", status: "ok", time: "08:47" },
  { no: "HH2612212210", user: "苏打", uid: "ID 10391", goods: "月度会员", amount: "¥39.00", channel: "支付宝", status: "refund", time: "昨天" },
  { no: "HH2612211830", user: "Mia", uid: "ID 10388", goods: "积分 500", amount: "¥49.00", channel: "易支付", status: "fail", time: "昨天" },
];

const STATUS: Record<Order["status"], { tone: "success" | "warning" | "danger"; text: string }> = {
  ok: { tone: "success", text: "已到账" },
  pending: { tone: "warning", text: "待核实" },
  refund: { tone: "danger", text: "已退款" },
  fail: { tone: "danger", text: "支付失败" },
};

const COLUMNS: Column<Order>[] = [
  { key: "no", title: "订单号", mono: true, width: 150 },
  {
    key: "user",
    title: "用户",
    render: (r) => (
      <span className="pv-user">
        <Avatar name={r.user} size={28} />
        <span>
          {r.user}
          <small>{r.uid}</small>
        </span>
      </span>
    ),
  },
  { key: "goods", title: "商品" },
  { key: "amount", title: "金额", mono: true, align: "right" },
  { key: "channel", title: "渠道" },
  { key: "status", title: "状态", render: (r) => <Chip tone={STATUS[r.status].tone}>{STATUS[r.status].text}</Chip> },
  { key: "time", title: "时间", muted: true },
];

const SPARK = {
  income: [8, 9, 8.5, 10, 9.6, 11, 12.4, 12.8],
  vip: [300, 302, 305, 304, 310, 316, 320, 326],
  spend: [40, 46, 42, 47, 44, 49, 46, 48],
  margin: [3.0, 3.0, 3.1, 3.05, 3.2, 3.25, 3.3, 3.42],
};

const TOKENS_SW: Array<[string, string]> = [
  ["--hh-bg", "背景"],
  ["--hh-surface", "表面"],
  ["--hh-surface-3", "表面 3"],
  ["--hh-accent", "花花金"],
  ["--hh-accent-soft", "金 · soft"],
  ["--hh-text", "文字"],
  ["--hh-success", "成功"],
  ["--hh-warning", "待处理"],
  ["--hh-danger", "失败"],
  ["--hh-info", "信息"],
  ["--hh-success-soft", "成功 · soft"],
  ["--hh-danger-soft", "失败 · soft"],
];

/* ------------------------------------------------------------------ 一套外观下的全部组件 */

function Showcase({ appearance, hotkey }: { appearance: Appearance; hotkey: boolean }) {
  const toast = useToast();
  const [scope, setScope] = useState("range");
  const [tab, setTab] = useState("ai");
  const [sel, setSel] = useState<string | null>("HH2612220912");
  const [range, setRange] = useState<DateRangeValue>({ start: "2026-12-16", end: "2026-12-22" });
  const [channel, setChannel] = useState("all");
  const [drawer, setDrawer] = useState(false);
  const [dialog, setDialog] = useState(false);
  const [palette, setPalette] = useState(false);
  const [tiles, setTiles] = useState({ foley: true, ambience: true, bgm: false, fx: false });
  const [prompt, setPrompt] = useState("雨夜宫墙外，脚步由远及近，情绪越来越紧张");
  const dark = appearance === "dark";

  const commands: CommandItem[] = [
    { key: "u1", group: "用户", label: "周屿", text: "zhouyu 10477", icon: <User />, hint: "ID 10477 · 月度会员" },
    { key: "o1", group: "订单", label: "HH2612220912", icon: <Receipt />, hint: "积分 1000 + 赠 100 · ¥99.00" },
    { key: "t1", group: "任务", label: "task_7f21 · AI 声音设计", icon: <AudioLines />, hint: "-8 积分" },
    { key: "p1", group: "页面", label: "收费上线检查", icon: <Shield />, shortcut: "G C" },
    { key: "p2", group: "页面", label: "价格中心", icon: <Coins /> },
  ];

  return (
    <section className="pv-section" data-appearance={appearance}>
      <div className="pv-head">
        <Logo size={34} name={dark ? "花花 UI · 深色（花花剪辑）" : "花花 UI · 浅色（站长后台）"} subtitle={dark ? ".hh-dark · 曜石黑 #0B0C10 / #15181F" : ".hh-light · 暖白 #FBF8F3 / #FFFFFF"} />
        <div style={{ flex: 1 }} />
        <Button icon={<Bell />} onClick={() => toast.show({ tone: "info", title: "这是一条信息提示", description: "Toast 在右下角出现，4 秒后消失" })}>
          弹出提示
        </Button>
        <Button onClick={() => setPalette(true)} iconRight={<kbd className="hh-kbd">Ctrl K</kbd>}>
          全局搜索
        </Button>
      </div>

      <div className="pv-grid">
        {/* ---------------- 按钮 */}
        <Card title="Button · IconButton" subtitle="四种变体 · 三种尺寸 · 加载 · 图标；一屏只放一个金色主按钮">
          <div className="pv-col">
            <div className="pv-label">变体</div>
            <div className="pv-row">
              <Button variant="primary" icon={<Download />}>
                导出
              </Button>
              <Button icon={<Plus />}>新建项目</Button>
              <Button variant="ghost">取消</Button>
              <Button variant="danger" icon={<RefreshCcw />}>
                退款…
              </Button>
              <Button disabled>不可用</Button>
            </div>
            <div className="pv-label">尺寸 sm / md / lg（中性色）</div>
            <div className="pv-row">
              <Button size="sm" icon={<Scissors />}>
                分割
              </Button>
              <Button size="md" icon={<Play />}>
                运行
              </Button>
              <Button size="lg" icon={<Wand2 />}>
                智能粗剪
              </Button>
              <Button loading>运行中</Button>
              <Button size="sm" variant="ghost" iconRight={<ExternalLink />}>
                用户详情
              </Button>
            </div>
            <div className="pv-label">图标按钮</div>
            <div className="pv-row">
              <IconButton label="撤销" icon={<Undo2 />} />
              <IconButton label="复制" icon={<Copy />} />
              <IconButton label="吸附" icon={<Link2 />} active />
              <IconButton label="更多" icon={<MoreHorizontal />} variant="secondary" />
              <IconButton label="删除" icon={<Trash2 />} size="sm" />
              <IconButton label="设置" icon={<Settings />} size="lg" variant="secondary" />
            </div>
          </div>
        </Card>

        {/* ---------------- 分段与标签 */}
        <Card title="Seg · Tabs" subtitle="方向键切换">
          <div className="pv-col">
            <div className="pv-label">分段控件</div>
            <Seg
              aria-label="作用范围"
              block
              value={scope}
              onChange={setScope}
              options={[
                { value: "clip", label: "选中片段" },
                { value: "range", label: "入出点" },
                { value: "all", label: "全片" },
              ]}
            />
            <div className="pv-row">
              <Seg
                aria-label="订单状态"
                defaultValue="all"
                options={[
                  { value: "all", label: "全部" },
                  { value: "ok", label: "已到账" },
                  { value: "pending", label: "待核实", count: 2 },
                  { value: "refund", label: "已退款" },
                  { value: "fail", label: "失败", disabled: true },
                ]}
              />
              <Seg
                aria-label="执行位置"
                size="sm"
                defaultValue="local"
                options={[
                  { value: "local", label: "本机 · 免费" },
                  { value: "cloud", label: "云端 · 按次" },
                ]}
              />
            </div>
            <div className="pv-label">标签页</div>
            <Tabs
              aria-label="右侧面板"
              value={tab}
              onChange={setTab}
              extra={<IconButton label="历史记录" icon={<RefreshCcw />} size="sm" />}
              items={[
                { value: "props", label: "属性", content: <span className="hh-faint">选中片段后在这里调整位置、速度和音量。</span> },
                { value: "ai", label: "AI 助手", icon: <Sparkles />, content: <span className="hh-muted">本次对话已用 0 积分 · 本机执行免费</span> },
                { value: "plan", label: "剪辑方案", count: 3, content: <span className="hh-muted">3 个可用方案，已发布 2 个</span> },
              ]}
            />
          </div>
        </Card>

        {/* ---------------- 状态 */}
        <Card title="Chip · Badge · 状态色" subtitle="绿＝成功 / 已到账 · 黄＝待处理 · 红＝失败 / 退款 · 蓝＝信息">
          <div className="pv-col">
            <div className="pv-row">
              <Chip tone="success">已到账</Chip>
              <Chip tone="warning">待核实</Chip>
              <Chip tone="danger">已退款</Chip>
              <Chip tone="info">信息</Chip>
              <Chip tone="accent">本机执行 · 0 积分</Chip>
              <Chip>测试</Chip>
              <Chip tone="success" dot>
                本机空闲
              </Chip>
              <Chip tone="accent" mono size="sm">
                task_7f21
              </Chip>
              <Chip tone="success" size="sm">
                62%
              </Chip>
            </div>
            <div className="pv-row">
              <Badge count={2} />
              <Badge count={7} />
              <Badge count={128} />
              <Badge count="测试" tone="neutral" />
              <Badge count={1} tone="danger" />
              <span className="pv-row" style={{ gap: 14 }}>
                <span className="pv-row" style={{ gap: 5 }}>
                  <Dot tone="success" /> 成功
                </span>
                <span className="pv-row" style={{ gap: 5 }}>
                  <Dot tone="warning" /> 待处理
                </span>
                <span className="pv-row" style={{ gap: 5 }}>
                  <Dot tone="danger" /> 失败
                </span>
                <span className="pv-row" style={{ gap: 5 }}>
                  <Dot tone="info" /> 信息
                </span>
              </span>
            </div>
            <div className="pv-label">时间线轨道色</div>
            <div className="pv-tracks">
              {[
                ["--hh-track-subtitle", "字幕", <Type key="t" />],
                ["--hh-track-main", "主轨", <LayoutGrid key="m" />],
                ["--hh-track-voice", "配音", <AudioLines key="v" />],
                ["--hh-track-music", "音乐", <Music key="mu" />],
                ["--hh-track-sfx", "音效 · AI", <Sparkles key="s" />],
              ].map(([v, n, ic]) => (
                <div key={v as string} className="pv-track">
                  <i style={{ background: `var(${v})` }} />
                  {ic}
                  {n}
                  <span className="hh-faint hh-mono" style={{ marginLeft: "auto", fontSize: 11 }}>
                    {v}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </Card>

        {/* ---------------- 令牌色板 */}
        <Card title="设计令牌" subtitle="tokens.css · 当前外观下的取值">
          <div className="pv-swatches">
            {TOKENS_SW.map(([v, n]) => (
              <div key={v} className="pv-sw">
                <div style={{ background: `var(${v})` }} />
                <span title={v}>{n}</span>
              </div>
            ))}
          </div>
          <div className="pv-row" style={{ marginTop: 14, gap: 16 }}>
            <span style={{ fontFamily: "var(--hh-font-display)", fontSize: 22 }}>得意黑 · 花花剪辑</span>
            <span style={{ fontSize: 15, fontWeight: 600 }}>Inter + 思源黑体 Noto Sans SC</span>
            <span className="hh-mono" style={{ fontSize: 14 }}>
              00:00:10:12 ¥1,286.00
            </span>
          </div>
          <div className="pv-row" style={{ marginTop: 12 }}>
            {(["--hh-r-xs", "--hh-r-sm", "--hh-r-md", "--hh-r-lg"] as const).map((r) => (
              <span key={r} style={{ width: 56, height: 40, borderRadius: `var(${r})`, border: "1px solid var(--hh-border-strong)", background: "var(--hh-surface-2)", display: "grid", placeItems: "center", fontSize: 10.5 }} className="hh-mono hh-faint">
                {r.slice(5)}
              </span>
            ))}
            {(["--hh-h-sm", "--hh-h-md", "--hh-h-lg"] as const).map((h) => (
              <span key={h} style={{ height: `var(${h})`, padding: "0 10px", borderRadius: "var(--hh-r-sm)", background: "var(--hh-surface-3)", display: "grid", placeItems: "center", fontSize: 10.5 }} className="hh-mono hh-muted">
                {h.slice(5)}
              </span>
            ))}
          </div>
        </Card>

        {/* ---------------- 数字卡 */}
        <div className="pv-wide">
          <div className="pv-kpis">
            <Stat label="实收金额" icon={<Wallet />} value="¥12,860" delta="18.2%" trend="up" hint="较上周 · 退款 ¥120" spark={SPARK.income} />
            <Stat label="付费会员" icon={<Users />} tone="info" value="326" hint="+24 新开 · 5 到期未续" spark={SPARK.vip} sparkColor="var(--hh-info)" />
            <Stat label="积分消耗" icon={<Zap />} tone="info" value="48,210" hint="AI 调用 3,912 次 · 失败退回 214" spark={SPARK.spend} sparkColor="var(--hh-info)" />
            <Stat label="AI 毛利" icon={<ChartLine />} tone="success" value="¥3,420" delta="41%" trend="up" hint="毛利率 · 模型成本 ¥4,910" spark={SPARK.margin} sparkColor="var(--hh-success)" />
          </div>
        </div>
        <div className="pv-wide">
          <div className="pv-sum">
            <Stat size="sm" label="今日实收" value="¥1,286.00" />
            <Stat size="sm" label="待核实" value="2 笔 · ¥198" valueTone="warning" />
            <Stat size="sm" label="本月退款" value="¥120.00" />
            <Stat size="sm" label="赠送积分（不计收入）" value="3,400" />
          </div>
        </div>

        {/* ---------------- 表格 */}
        <Card
          className="pv-wide"
          padding="none"
          title="Table · 最新订单"
          subtitle="表头固定 · 行选中（点击或回车） · 窄屏横向滚动"
          actions={
            <>
              <SearchInput size="sm" placeholder="用户、订单号、支付流水号" style={{ width: 240 }} />
              <DateRange size="sm" value={range} onChange={setRange} today="2026-12-22" aria-label="下单日期" />
              <Select
                size="sm"
                aria-label="渠道"
                value={channel}
                onChange={setChannel}
                options={[
                  { value: "all", label: "全部渠道" },
                  { value: "wx", label: "微信支付" },
                  { value: "ali", label: "支付宝" },
                  { value: "epay", label: "易支付" },
                  { value: "manual", label: "人工转账" },
                ]}
              />
              <Button size="sm" icon={<Download />}>
                导出对账单
              </Button>
            </>
          }
        >
          <Table aria-label="订单" columns={COLUMNS} rows={ORDERS} rowKey={(r) => r.no} selectedKey={sel} onRowClick={(r) => setSel(r.no)} maxHeight={300} />
        </Card>

        <Card title="Table · 空状态" padding="none" subtitle="没有数据时说明原因并给出下一步">
          <Table
            aria-label="待核实订单"
            columns={COLUMNS.slice(0, 4)}
            rows={[]}
            rowKey={(r) => r.no}
            minWidth={420}
            empty={
              <EmptyState
                size="sm"
                icon={<Receipt />}
                tone="success"
                title="12/16 – 12/22 没有待核实的订单"
                reason="人工转账提交后会出现在这里。可以放宽日期范围，或去收款渠道确认人工转账已开启。"
                actions={
                  <>
                    <Button size="sm" onClick={() => setRange({ start: "2026-11-23", end: "2026-12-22" })}>
                      看近 30 天
                    </Button>
                    <Button size="sm" variant="ghost" iconRight={<ExternalLink />}>
                      收款渠道
                    </Button>
                  </>
                }
              />
            }
          />
        </Card>

        <Card title="EmptyState · 无权限" subtitle="不显示「暂无」，写明原因与下一步">
          <EmptyState
            icon={<Wand2 />}
            tone="accent"
            title="当前账号还不能使用智能粗剪"
            reason="智能粗剪属于会员功能。开通任意会员档位即可使用；团队账号请联系站长开通。"
            actions={
              <>
                <Button icon={<Sparkles />}>开通会员</Button>
                <Button variant="ghost" icon={<MessageSquare />}>
                  联系站长
                </Button>
              </>
            }
          />
        </Card>

        {/* ---------------- 表单 */}
        <Card title="Field · Input · Textarea · Select · Switch · Checkbox" subtitle="标签、说明、错误态">
          <div className="pv-col">
            <div className="pv-grid" style={{ gap: 12 }}>
              <Field label="积分套餐名称" required hint="用户在充值面板看到的名称">
                <Input defaultValue="积分 1000 + 赠 100" />
              </Field>
              <Field label="售价" error="售价不能低于 ¥1.00，请改成 1 以上的金额">
                <Input mono defaultValue="0.50" prefix="¥" suffix="元" />
              </Field>
              <Field label="收款渠道">
                <Select
                  defaultValue="wx"
                  options={[
                    { value: "wx", label: "微信支付", description: "已验证 · 最近一笔 09:31" },
                    { value: "ali", label: "支付宝", description: "已验证" },
                    { value: "crypto", label: "加密货币", description: "未配置，去收款渠道填写", disabled: true },
                  ]}
                />
              </Field>
              <Field label="统计区间">
                <DateRange value={range} onChange={setRange} today="2026-12-22" />
              </Field>
            </div>
            <Field label="声音要求" extra="选填">
              <Textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} maxLength={200} showCount rows={2} />
            </Field>
            <div className="pv-row" style={{ gap: 22 }}>
              <Switch defaultChecked label="失败自动退回" description="任务失败时冻结的积分全额退回" />
              <Switch label="邮箱验证" description="注册时必须验证邮箱" />
              <Checkbox defaultChecked label="赠送积分优先消耗" />
              <Checkbox indeterminate label="全选" />
              <Checkbox disabled label="不可用" />
            </div>
          </div>
        </Card>

        <Card title="DateRange" subtitle="自绘日历 · 快捷范围 · 方向键选日期（不用浏览器原生 mm/dd/yyyy）">
          <div className="hh-card hh-card--inset" style={{ display: "inline-block", padding: 0, overflow: "hidden" }}>
            <DateRangeCalendar value={range} onChange={setRange} today="2026-12-22" initialMonth="2026-11" />
          </div>
          <div className="pv-row" style={{ marginTop: 12 }}>
            <SearchInput placeholder="搜索用户、订单…" shortcut="Ctrl K" style={{ width: 260 }} />
            <SearchInput defaultValue="HH2612220912" style={{ width: 220 }} />
          </div>
        </Card>

        {/* ---------------- 费用 */}
        <Card title="PriceTag · CostBar" subtitle="单价 · 预计消耗 · 余额 · 失败自动退回 · 唯一主按钮" className="pv-wide">
          <div className="pv-row" style={{ alignItems: "flex-start", gap: 24 }}>
            <div className="pv-sound">
              <div className="pv-sound__body">
                <Steps
                  current={1}
                  items={[
                    { key: "a", title: "作用范围" },
                    { key: "b", title: "声音类型" },
                    { key: "c", title: "声音要求" },
                  ]}
                />
                <div className="pv-tiles">
                  {(
                    [
                      ["foley", "拟音", <Footprints key="f" />, 4],
                      ["ambience", "环境声", <Globe key="g" />, 4],
                      ["bgm", "背景音乐", <Music key="m" />, 6],
                      ["fx", "特殊音效", <Zap key="z" />, 3],
                    ] as const
                  ).map(([k, n, ic, p]) => (
                    <Card key={k} inset padding="sm" selected={tiles[k]} onClick={() => setTiles((t) => ({ ...t, [k]: !t[k] }))} style={{ cursor: "pointer" }}>
                      <div className="pv-row" style={{ justifyContent: "space-between" }}>
                        <span className="pv-row" style={{ gap: 6, fontWeight: 700 }}>
                          {ic}
                          {n}
                        </span>
                        <Checkbox aria-label={n} checked={tiles[k]} onChange={(v) => setTiles((t) => ({ ...t, [k]: v }))} />
                      </div>
                      <div style={{ marginTop: 6 }}>
                        <PriceTag amount={p} unit="10 秒" size="sm" />
                      </div>
                    </Card>
                  ))}
                </div>
              </div>
              <CostBar
                lines={[
                  ...(tiles.foley ? [{ label: "拟音", amount: 4 }] : []),
                  ...(tiles.ambience ? [{ label: "环境声", amount: 4 }] : []),
                  ...(tiles.bgm ? [{ label: "背景音乐", amount: 6 }] : []),
                  ...(tiles.fx ? [{ label: "特殊音效", amount: 3 }] : []),
                ]}
                balance={100}
                actionLabel="生成声音"
                actionIcon={<Sparkles />}
                onAction={() => toast.show({ tone: "success", title: "已提交生成", description: "冻结 8 积分，完成后按实际结算" })}
              />
            </div>
            <div className="pv-col" style={{ flex: 1, minWidth: 0 }}>
              <div className="pv-label">单价标签</div>
              <div className="pv-row">
                <PriceTag amount={4} unit="10 秒 / 类" />
                <PriceTag amount={12} unit="分钟素材" />
                <PriceTag amount={0} free />
                <PriceTag amount={8} size="sm" />
              </div>
              <div className="pv-label">余额不足：主按钮换成就地充值（预览里用 primary=false，避免同屏多个主按钮）</div>
              <Card inset padding="none" style={{ maxWidth: 360 }}>
                <CostBar lines={[{ label: "云端粗剪", amount: 372 }]} balance={100} primary={false} actionLabel="开始粗剪" onResolve={() => toast.show({ tone: "info", title: "打开充值面板" })} resolveLabel="充值 272 积分后继续" />
              </Card>
              <div className="pv-label">功能未开放</div>
              <Card inset padding="none" style={{ maxWidth: 360 }}>
                <CostBar
                  lines={[{ label: "AI 配音", amount: 6 }]}
                  balance={100}
                  primary={false}
                  actionLabel="生成配音"
                  blockedReason="站长尚未发布「AI 配音」的价格，暂时不能在云端运行。"
                  onResolve={() => toast.show({ tone: "info", title: "已通知站长" })}
                  resolveLabel="联系站长开通"
                />
              </Card>
            </div>
          </div>
        </Card>

        {/* ---------------- 时间线 / 步骤 / 进度 */}
        <Card title="Timeline · 订单全链路">
          <Timeline
            events={[
              { key: "1", tone: "success", title: "用户下单", refs: ["HH2612220912"], meta: "09:12:04 · 工具箱 v6.9.21 · 人工转账" },
              { key: "2", tone: "success", title: "管理员核实到账", refs: ["银行流水 ****8821"], meta: "09:18:40 · siteadmin 核对 ¥99.00 · 仅入账一次（幂等）" },
              { key: "3", tone: "success", title: "入账 +1000 实付 · +100 赠送", refs: ["led_52c3c6…"], meta: "09:18:40 · 钱包余额 1,100 → 同步到剪辑与工具箱" },
              { key: "4", tone: "accent", icon: <Zap />, title: "花花剪辑 · AI 声音设计 -8", refs: ["task_7f21"], meta: "09:24 · 拟音 + 环境声 23 秒 · 冻结 8 → 成功结算 8" },
              { key: "5", tone: "danger", title: "任务超时自动退回 +12", refs: ["task_7f40"], meta: "09:40 · 云端字幕识别超时 · 冻结 12 全额退回" },
            ]}
          />
        </Card>

        <Card title="Steps · Progress">
          <div className="pv-col" style={{ gap: 18 }}>
            <Steps
              current={2}
              items={[
                { key: "1", title: "选素材", description: "4 段 · 2 分 18 秒" },
                { key: "2", title: "选方案", description: "短剧快节奏" },
                { key: "3", title: "生成粗剪", description: "约 1 分钟" },
                { key: "4", title: "检查并应用" },
              ]}
            />
            <Steps
              direction="vertical"
              current={1}
              items={[
                { key: "a", title: "收款渠道已验证", description: "微信、支付宝" },
                { key: "b", title: "剪辑方案待发布", description: "2 个方案还没发布" },
                { key: "c", title: "运行模式切到正式运营", error: true, description: "当前仍是「管理员测试」" },
              ]}
            />
            <Progress label="云端粗剪 · 3 / 5 步" value={62} showValue />
            <Progress label="响度统一" value={100} tone="success" showValue size="sm" />
            <Progress label="正在分析素材" />
          </div>
        </Card>

        {/* ---------------- 浮层 */}
        <Card title="Drawer · 订单详情" subtitle="就地渲染演示；按钮打开真实抽屉（Esc 关闭，焦点困在抽屉内）" padding="sm" actions={<Button size="sm" onClick={() => setDrawer(true)}>打开抽屉</Button>}>
          <div className="pv-stage">
            <div className="pv-fake">
              <i style={{ width: "40%" }} />
              <i style={{ width: "70%" }} />
              <i style={{ width: "55%" }} />
            </div>
            <Drawer
              open
              portal={false}
              onClose={() => undefined}
              width={440}
              eyebrow={
                <>
                  HH2612220912 <Copy size={12} />
                </>
              }
              title="¥99.00 · 积分 1000 + 赠 100"
              titleExtra={<Chip tone="success">已到账</Chip>}
              description={
                <span className="pv-row" style={{ gap: 8 }}>
                  <Avatar name="周屿" size={22} /> <b>周屿</b> <span className="hh-faint">ID 10477 · 月度会员 · 剩 18 天</span>
                </span>
              }
              footer={
                <>
                  <Button icon={<Printer />}>打印回执</Button>
                  <Button>调整积分</Button>
                  <div style={{ flex: 1 }} />
                  <Button variant="danger" icon={<RefreshCcw />} onClick={() => setDialog(true)}>
                    退款…
                  </Button>
                </>
              }
            >
              <div className="pv-buckets">
                <div className="pv-bucket" style={{ background: "var(--hh-accent-soft)" }}>
                  <small>实付积分</small>
                  <b>
                    732 <span>/ 1000 剩余</span>
                  </b>
                  <Progress value={73.2} size="sm" />
                </div>
                <div className="pv-bucket">
                  <small>赠送积分 · 优先消耗</small>
                  <b>
                    0 <span>/ 100 剩余</span>
                  </b>
                  <Progress value={0} size="sm" />
                </div>
              </div>
              <b>全链路</b>
              <Timeline
                events={[
                  { key: "1", tone: "success", title: "用户下单", refs: ["HH2612220912"], meta: "09:12:04 · 人工转账" },
                  { key: "2", tone: "success", title: "管理员核实到账", meta: "09:18:40 · siteadmin" },
                  { key: "3", tone: "accent", icon: <Zap />, title: "云端粗剪 -372", refs: ["task_7f35"], meta: "09:31 · 冻结 380 → 实际 372，退回 8" },
                ]}
              />
            </Drawer>
          </div>
        </Card>

        <div className="pv-col">
          <Card title="Dialog" subtitle="就地渲染演示" padding="sm" actions={<Button size="sm" onClick={() => setDialog(true)}>打开弹窗</Button>}>
            <div className="pv-stage pv-stage--sm">
              <Dialog
                open
                portal={false}
                onClose={() => undefined}
                width={400}
                title="确认退款 ¥99.00？"
                footer={
                  <>
                    <Button variant="ghost">取消</Button>
                    <Button variant="danger">确认退款</Button>
                  </>
                }
              >
                <span className="hh-muted">将退回 732 实付积分对应金额，已消耗的 268 积分不退。此操作会写入审计日志。</span>
              </Dialog>
            </div>
          </Card>
          <Card title="Toast · Tooltip · Menu" padding="sm">
            <div className="pv-col">
              <ToastView tone="success" title="已入账 +1000 实付 · +100 赠送" description="钱包余额 1,100，已同步到剪辑与工具箱" />
              <ToastView tone="danger" title="云端字幕识别超时" description="冻结的 12 积分已全额退回" action={{ label: "重试", onClick: () => undefined }} onClose={() => undefined} />
              <div className="pv-row pv-menurow">
                <Tooltip content="吸附到最近节拍（S）" open inline>
                  <IconButton label="吸附" icon={<Link2 />} variant="secondary" />
                </Tooltip>
                <Tooltip content="悬停或聚焦时显示">
                  <Button size="sm">悬停看提示</Button>
                </Tooltip>
                <Menu
                  open
                  inline
                  onOpenChange={() => undefined}
                  trigger={(p) => (
                    <Button size="sm" iconRight={<MoreHorizontal />} {...p}>
                      订单操作
                    </Button>
                  )}
                  items={[
                    { key: "h", heading: "订单 HH2612220912" },
                    { key: "copy", label: "复制订单号", icon: <Copy />, shortcut: "Ctrl C" },
                    { key: "print", label: "打印回执", icon: <Printer /> },
                    { key: "adj", label: "调整积分", icon: <Coins />, description: "写入审计" },
                    { key: "s", separator: true },
                    { key: "refund", label: "退款…", icon: <RefreshCcw />, danger: true },
                  ]}
                />
                <Menu
                  trigger={(p) => (
                    <Button size="sm" variant="ghost" {...p}>
                      点我打开菜单
                    </Button>
                  )}
                  items={[
                    { key: "a", label: "按时间排序", checked: true },
                    { key: "b", label: "按金额排序", checked: false },
                  ]}
                />
              </div>
            </div>
          </Card>
        </div>

        {/* ---------------- 导航 */}
        <Card title="Sidebar · NavItem · Logo · Avatar" subtitle="上下方向键在导航项间移动" padding="sm">
          <div className="pv-navdemo">
            <Sidebar
              brand={<Logo size={34} name="花花站长后台" subtitle="正式运营 · v6.9.21" />}
              search={<SearchInput size="md" placeholder="搜索用户、订单…" shortcut="Ctrl K" onFocus={() => setPalette(true)} />}
              footer={
                <div className="pv-me">
                  <Avatar name="系统管理员" tone="accent" />
                  <div style={{ lineHeight: 1.25, flex: 1 }}>
                    <b style={{ fontSize: 13 }}>系统管理员</b>
                    <small>siteadmin · 站长</small>
                  </div>
                  <IconButton label="打开工具箱" icon={<ExternalLink />} size="sm" />
                </div>
              }
            >
              <NavGroup title="经营">
                <NavItem icon={<LayoutGrid />} label="总览" />
                <NavItem icon={<Shield />} label="收费上线检查" badge={2} />
                <NavItem icon={<ChartNoAxesCombined />} label="经营报表" />
              </NavGroup>
              <NavGroup title="财务">
                <NavItem icon={<Receipt />} label="订单与充值" badge={2} active />
                <NavItem icon={<Wallet />} label="积分账本" />
                <NavItem icon={<Coins />} label="价格中心" />
              </NavGroup>
              <NavGroup title="AI 服务">
                <NavItem icon={<Zap />} label="运行模式" badge="测试" />
                <NavItem icon={<Layers />} label="功能与剪辑方案" />
                <NavItem icon={<Cpu />} label="渠道、模型与成本" />
              </NavGroup>
            </Sidebar>
            <div style={{ padding: 10, display: "flex", flexDirection: "column", gap: 4, borderRight: "1px solid var(--hh-border)" }}>
              <NavItem compact icon={<LayoutGrid />} label="素材" />
              <NavItem compact icon={<Music />} label="音乐音效" active />
              <NavItem compact icon={<Type />} label="文本" />
              <NavItem compact icon={<Bug />} label="反馈" badge={3} />
            </div>
            <div style={{ padding: 16, display: "flex", flexDirection: "column", gap: 12 }}>
              <Logo size={28} />
              <Logo size={40} />
              <div className="pv-row">
                <Avatar name="林小满" />
                <Avatar name="周屿" />
                <Avatar name="阿七工作室" />
                <Avatar name="Mia" size={24} />
              </div>
            </div>
          </div>
        </Card>

        <Card title="CommandPalette · Ctrl K" subtitle="就地渲染演示；在页面任意处按 Ctrl K 打开真实面板" padding="sm">
          <div className="pv-stage">
            <CommandPalette open portal={false} hotkey={false} items={commands} onOpenChange={() => undefined} />
          </div>
        </Card>

        {/* 小屏提示：使用 EmptyState 的轻量 Card */}
        <Card className="pv-wide" title="收费上线检查（组合示例）" subtitle="5 / 7 就绪" icon={<ShieldCheck />} actions={<Chip tone="warning">2 项待处理</Chip>}>
          <Progress value={71} size="sm" />
          <div className="pv-grid" style={{ marginTop: 12, gap: 8 }}>
            {[
              ["收款渠道 · 微信、支付宝已验证", true],
              ["会员档位与积分套餐已发布", true],
              ["功能价格 · 45 项全部定价", true],
              ["失败自动退回与幂等冻结", true],
              ["剪辑方案 · 2 个待发布", false, "去发布"],
              ["AI 运行模式仍为「管理员测试」", false, "切换"],
            ].map(([t, ok, go]) => (
              <div key={t as string} className="pv-row" style={{ padding: "8px 6px", gap: 10 }}>
                <Chip tone={ok ? "success" : "warning"} size="sm">
                  {ok ? "已就绪" : "待处理"}
                </Chip>
                <span>{t as string}</span>
                {go && (
                  <Button size="sm" variant="ghost" style={{ marginLeft: "auto", color: "var(--hh-accent-text)" }}>
                    {go as string} →
                  </Button>
                )}
              </div>
            ))}
          </div>
          <div className="pv-row" style={{ marginTop: 6 }}>
            <AlertTriangle size={14} className="hh-text--warning" />
            <span className="hh-faint" style={{ fontSize: 12 }}>
              全部就绪前，用户端收费入口会提示「站长尚未开放」并给出联系方式。
            </span>
          </div>
        </Card>
      </div>

      <Drawer
        open={drawer}
        onClose={() => setDrawer(false)}
        eyebrow="HH2612220912"
        title="¥99.00 · 积分 1000 + 赠 100"
        titleExtra={<Chip tone="success">已到账</Chip>}
        footer={
          <>
            <Button onClick={() => setDrawer(false)}>关闭</Button>
            <div style={{ flex: 1 }} />
            <Button variant="danger" icon={<RefreshCcw />}>
              退款…
            </Button>
          </>
        }
      >
        <Timeline
          events={[
            { key: "1", tone: "success", title: "用户下单", refs: ["HH2612220912"], meta: "09:12:04" },
            { key: "2", tone: "success", title: "管理员核实到账", meta: "09:18:40" },
          ]}
        />
      </Drawer>
      <Dialog
        open={dialog}
        onClose={() => setDialog(false)}
        title="确认退款 ¥99.00？"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(false)}>
              取消
            </Button>
            <Button variant="danger" onClick={() => (setDialog(false), toast.show({ tone: "danger", title: "已退款 ¥99.00", description: "已写入审计日志" }))}>
              确认退款
            </Button>
          </>
        }
      >
        <span className="hh-muted">将退回 732 实付积分对应金额，已消耗的 268 积分不退。</span>
      </Dialog>
      <CommandPalette open={palette} onOpenChange={setPalette} hotkey={hotkey} items={commands} />
    </section>
  );
}

export function App() {
  const q = new URLSearchParams(location.search).get("theme");
  const both = q !== "dark" && q !== "light";
  return (
    <>
      <Theme appearance="dark">
        <div className="pv-bar">
          <span>花花 UI · 组件预览 · packages/huahua-ui</span>
          <span>
            <a href="?">深色 + 浅色</a>
            <a href="?theme=dark">只看深色</a>
            <a href="?theme=light">只看浅色</a>
          </span>
        </div>
      </Theme>
      {(both || q === "dark") && (
        <Theme appearance="dark" id="dark">
          <ToastProvider>
            <Showcase appearance="dark" hotkey />
          </ToastProvider>
        </Theme>
      )}
      {(both || q === "light") && (
        <Theme appearance="light" id="light">
          <ToastProvider>
            <Showcase appearance="light" hotkey={q === "light"} />
          </ToastProvider>
        </Theme>
      )}
    </>
  );
}
