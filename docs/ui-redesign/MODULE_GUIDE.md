# 新前端模块迁移指南（给每位模块负责人）

> 先读 [`DESIGN.md`](./DESIGN.md)（设计理念与视觉规范），再读本文。
> 目标：把旧版原生 JS 前端（`apps/workspace-web-legacy/`）中你负责的模块，**以新设计语言重写为 React + TypeScript 页面**，
> 功能 100% 对齐（所有接口、参数、轮询、WebSocket、下载、上传、校验逻辑都要保留），但交互和视觉全部按新规范重新设计。

---

## 0. 工程位置与规则

* 新前端源码：`apps/workspace-ui/`（Vite 8 + React 19 + TypeScript 7 + zustand + lucide-react）。路径别名 `@/` → `src/`。
* 旧版参考代码（只读）：`apps/workspace-web-legacy/app.js`、`m8.js`、`m10_overseas.js`、`*.css`、`index.html`。
* 后端（只读，用于核对接口）：`services/core-engine/cmd/core-engine/*_routes.go`、`main.go`、`internal/**`。

**硬性规则**

1. **只修改你负责的目录**（见任务说明）。不要修改 `src/core/`、`src/ui/`、`src/shell/`、`src/registry/`、`package.json`、`vite.config.ts`、
   其他人的模块目录、旧版目录与后端代码。如果确实需要公共能力，先在自己目录内实现；若是公共组件缺陷，在最终报告里说明。
2. **不要运行** `npm install`、`vite build`、`npm run build`（多人并行会互相覆盖构建产物）。
3. 自检命令（在 `apps/workspace-ui` 下）：`npx tsc --noEmit -p .`。只需保证**你目录下的文件**零错误（别人的进行中文件报错可忽略）。
4. 每个工具页文件 `default export` 一个组件，签名 `({ tool }: ToolPageProps) => JSX`，文件路径必须与 `src/registry/tools.ts` 中的懒加载路径一致（占位文件已生成，直接覆盖）。
   可以在同目录下新增任意子组件 / hooks / 样式文件。
5. 不要引入新的 npm 依赖。图表用 SVG 手写；富文本用 `contentEditable`；拖拽用原生事件。

---

## 1. 可用的公共能力

### 1.1 UI 组件 `import { ... } from "@/ui"`

| 组件 | 用法要点 |
|------|----------|
| `Page` | 页面根容器。`width="narrow" \| "medium" \| "default" \| "full" \| "flush"`。flush = 无内边距、不滚动（画布/剪辑/聊天自管滚动）。 |
| `PageHeader` | `icon={<tool.Icon />} title={tool.name} description="一句话说明" badge={<Badge/>} actions={<Button/>...}` |
| `PageActions` | 把按钮挂到外壳顶栏右侧（flush 页面用）。 |
| `Panel` | 带标题栏的区块：`title icon subtitle actions footer flush` |
| `Card` | 简单容器：`variant="default\|flat\|inset\|accent" padding="none\|default\|lg" interactive` |
| `Toolbar` | 工具条：`<Toolbar><Button/><Toolbar.Sep/><Toolbar.Spacer/>…</Toolbar>`，`plain` 去边框 |
| `Button` | `variant="primary\|secondary\|ghost\|soft\|danger\|danger-ghost\|link" size="sm\|md\|lg" icon={<Plus/>} loading block` |
| `IconButton` | 图标按钮，**必须**传 `label`（作为 tooltip）。`size active badge variant="outline"` |
| `Input` / `PasswordInput` / `SearchInput` / `Textarea` / `Select` | 表单控件。`Select options={[{value,label}]} placeholder`；`SearchInput value onChange`（已处理中文输入法组合） |
| `Checkbox` / `Radio` / `Switch` | `checked onChange={(v)=>…} label` |
| `Field` | `label hint error required inline` 包裹控件；`FormGrid cols={2\|3}` 做两/三列表单，子元素可加 `className="hh-span-2"` / `"hh-span-all"` |
| `Dropzone` / `useFilePicker` | 文件拖拽区 / 隐藏文件选择器 `const [pick, inputNode] = useFilePicker(files=>…, {accept, multiple})` |
| `Tabs` / `Segmented` | `items={[{value,label,icon,count}]} value onChange` |
| `Table` | `columns={[{key,title,render,width,numeric,sortValue}]} data rowKey onRowClick selectedKey empty compact flush maxHeight loading` |
| `Badge` | 状态标签 `tone="neutral\|accent\|success\|warning\|danger\|info" dot solid outline` |
| `Tag` | 可点击/可移除标签 `active onClick onRemove` |
| `Stat` / `StatCard` | 指标：`label value unit hint icon trend={{value,direction}}` |
| `Avatar` / `Kbd` / `Divider` / `KeyValue` / `SectionTitle` / `ListItem` | 杂项 |
| `EmptyState` | `title description icon cat action compact`（`cat` 显示花花猫插画） |
| `LoadingBlock` / `Skeleton` / `Spinner` / `Progress` | 加载与进度 |
| `Alert` / `ErrorState` | 提示条 `tone title actions`；`<ErrorState error={e} onRetry={reload}/>` |
| `Dialog` | `open onClose title description icon size="sm\|md\|lg\|xl\|full" footer footerBetween dismissible` |
| `Sheet` | 右侧抽屉：`open onClose title actions width footer flush modeless` |
| `Menu` / `MenuList` / `Popover` / `Tooltip` / `useContextMenu` | 下拉菜单 `<Menu trigger={<Button/>} items={[{label,icon,onSelect,danger,separator,section}]}/>` |
| `toast` | `toast("…")`、`toast.success()`、`toast.error()`、`toast.warning()`、`toast.info()`，可选 `{ title, action:{label,onClick} }` |
| `confirm` / `prompt` | `if (await confirm({ title:"删除这条记录？", message:"不可恢复", danger:true }))`；`const v = await prompt({ title, defaultValue })` |
| `HuahuaCat` / `HuahuaLogo` | 品牌插画（只用于欢迎/空状态等情绪时刻） |

全局工具类（`styles/base.css`）：`hh-row hh-row-wrap hh-col hh-between hh-grow hh-grid-2/3/4 hh-grid-auto hh-gap-1/3/4/6 hh-muted hh-subtle hh-small hh-xs hh-strong hh-mono hh-num hh-ellipsis hh-accent hh-success hh-warning hh-danger hh-selectable`。

### 1.2 核心服务

```ts
import { api, qs, downloadFile, saveBlob, readFileAsDataUrl, errMsg, ApiError } from "@/core/api";
// api(path, { method, body, skipAuthPrompt, skipLicensePrompt, raw })  —— body 传对象会自动 JSON 序列化；传 FormData 原样发送
// api.get(path) / api.post(path, body) / api.put / api.patch / api.del
// 401 自动弹登录框；402/403 授权类错误自动弹设备授权框（与旧版 api() 行为完全一致）
// qs({a:1,b:""}) → "?a=1"
// downloadFile(path, fallbackName, { method:"POST", body })  —— 带鉴权下载并保存

import { useConn, effectiveUserId, isAdmin, apiBase, buildWsUrl, authMediaUrl, resolveClientMachineId } from "@/core/conn";
// useConn(s => s.user / s.token / s.mode)；effectiveUserId() 等价旧版；isAdmin() 等价旧版 isCurrentUserAdmin()
// authMediaUrl(url) 等价旧版 authMediaUrl/buildAuthMediaUrl（补全 API 基址 + token），用于 <img>/<video>/<audio>

import { useSession, isServerMode, totalPoints, onWorkspaceReady } from "@/core/session";
// useSession(s => s.health / s.membership / s.license / s.tools)；refreshMembership()、refreshLicense({silent})

import { navigate, useRoute, onNavigate } from "@/core/router";     // navigate("recharge-center")
import { useUi } from "@/core/ui-store";   // openLogin(notice) / openLicense(alert) / openPay(order) / openSheet(key) / setChatDrawerOpen(v)
import { useAsync, useInterval, useDebounced, useHotkey, useLocalState, useEventListener, createSocket } from "@/core/hooks";
// const { data, error, loading, reload, setData } = useAsync(() => api.get("/api/v1/x"), [deps]);
// createSocket("/api/v1/xxx/ws?room=1", { onMessage, onOpen, onClose, pingMs, reconnect }) → { send, close }
import { fmtPoints, fmtBytes, fmtNumber, fmtCompact, fmtDate, fmtDateTime, fmtTime, fmtRelative, fmtHMS, fmtDuration, fmtMoney, clsx, copyText, stripLeadingEmoji } from "@/core/format";
import { postDesktopShellMessage, onDesktopMessage, isInDesktopShell, openDetachedTool, openStandaloneChat } from "@/core/desktop";
import { usePrefs } from "@/core/prefs";   // 外观/强调色/收藏等（一般模块无需使用）
```

旧版里的全局函数映射：`state.conn` → `useConn`；`state.health` → `useSession().health`；`state.membership` → `useSession().membership`；
`state.licenseStatus` → `useSession().license`；`toast()` → `toast` from `@/ui`；`navigateTo(id)` → `navigate(id)`；
`openLicenseModal()` → `useUi.getState().openLicense()`；`openConnModal(msg)` → `useUi.getState().openLogin(msg)`；
`openOrderPayModal(order)` → `useUi.getState().openPay(order)`；`escHtml` → 不需要（React 自动转义）。

---

### 1.3 窗口化工作区（重要）

新版工作区是「桌面 + 窗口」模型：用户在分类页点击工具卡片后，工具在工作区内以**可自由拖动、缩放、最小化、最大化的窗口**打开，可同时打开多个窗口。因此：

* 你的页面渲染在一个窗口容器里，尺寸可能小到 **560×380**、大到全屏。布局必须随容器自适应：不要依赖 `100vh` / `window.innerWidth`，用 `height: 100%`、flex/grid、`minmax()`；窄时多列自动折叠（可用 CSS 容器查询 `@container`，窗口主体已设置 `container-type: inline-size`）。
* **键盘快捷键只能在激活窗口生效**：`import { useIsActiveWindow } from "@/core/window"`，`const active = useIsActiveWindow();` 在 `useEffect` 中仅当 `active` 为 true 时注册 keydown 监听（Ctrl+Z、空格平移、游戏方向键等），依赖数组包含 `active`。
* 多个窗口会同时挂载：不要使用全局固定 DOM id（如 `document.getElementById("xxx")`），用 `useRef`；全局状态放在模块自己的 store。
* 窗口最小化时组件仍保持挂载（状态保留）；轮询类任务可以继续，但动画/游戏循环应在 `!active` 时暂停（可选）。
* `PageActions` 会把按钮渲染到**本窗口标题栏**右侧。
* 视觉基调：深色优先（默认深色外观，紫调炭黑底 + 金色强调，品牌是金渐层小猫「花花」），浅色外观同样要支持。

## 2. 页面设计规范（必须遵守）

1. **骨架**：`<Page>` → `<PageHeader icon title description actions />` → 内容（`Panel` / `Card` / `Table` / `Tabs`）。
   description 一句话说明用途，不写技术细节（"AES-GCM""SHA-256""WebSocket"等放到 `hint` / 详情 / 高级折叠区）。
2. **层级**：一个页面最多一个 `primary` 按钮（主操作）；次要操作用 `secondary/ghost`；危险操作用 `danger` 并 `confirm()`。
3. **图标**：只用 `lucide-react`。**禁止 emoji 当图标或状态**（旧版 "✅ 🎉 ⚠️ 💳 🖥" 等全部替换为图标或 `Badge`）。
   用户内容中的 emoji（聊天消息、表情包）保留。toast 文案不要以 emoji 开头。
4. **颜色**：只用 CSS 变量（`var(--accent)`、`var(--text-2)`、`var(--success)`…）。禁止硬编码 hex（数据可视化系列色可用 `--chart-1..8`）。
   必须在**深色外观**下同样好看（检查背景/文字/边框都来自变量）。
5. **样式**：优先 UI 组件 + 工具类；模块特有样式写在同目录 `Xxx.module.css`（CSS Modules，`import s from "./Xxx.module.css"`），
   只允许少量布局型内联 style（如 `style={{ gridTemplateColumns: "280px 1fr" }}`）。
6. **三态**：每个异步数据区都要有 加载（`LoadingBlock`/`Skeleton`）、空（`EmptyState`）、错误（`ErrorState` 带重试）。
7. **表单**：用 `Field` 包裹（标签在上、说明在下），必填加 `required`，提交按钮放右下或面板底部，长表单用分组 `Panel` / `Divider label`。
   提交中按钮 `loading`；成功 `toast.success`；失败 `toast.error(errMsg(e))`。
8. **列表 / 表格**：用 `Table`，数字列 `numeric`，可排序列提供 `sortValue`，长列表提供 `SearchInput` 过滤。
9. **布局密度**：正文 13px；卡片间距 16–20px；左右分栏用 CSS grid（如 `280px minmax(0,1fr)`）；超过 1 屏的设置页用 `Tabs` 分组。
10. **清理**：所有 `setInterval`/`setTimeout`/WebSocket/事件监听在 `useEffect` 返回函数中清理（离开页面即释放，与旧版 `cleanupM5ActiveTimers` 语义一致）。
11. **文案**：中文，简短、友好、具体。按钮用动词（"保存""导出 CSV""开始分析"）。

### 推荐页面模板

```tsx
import { Plus, RefreshCw } from "lucide-react";
import type { ToolPageProps } from "@/registry/tools";
import { api, errMsg } from "@/core/api";
import { useAsync } from "@/core/hooks";
import { Page, PageHeader, Panel, Button, Table, EmptyState, ErrorState, LoadingBlock, toast, confirm } from "@/ui";

export default function Example({ tool }: ToolPageProps) {
  const { data, error, loading, reload } = useAsync(() => api.get("/api/v1/example/items"), []);
  const items = data?.items || [];
  return (
    <Page>
      <PageHeader
        icon={<tool.Icon />}
        title={tool.name}
        description="一句话说明这个工具帮用户做什么"
        actions={<>
          <Button icon={<RefreshCw />} onClick={() => reload()}>刷新</Button>
          <Button variant="primary" icon={<Plus />}>新建</Button>
        </>}
      />
      <Panel title="全部记录" flush>
        {loading ? <div style={{ padding: 16 }}><LoadingBlock /></div>
          : error ? <div style={{ padding: 16 }}><ErrorState error={error} onRetry={reload} /></div>
          : items.length === 0 ? <EmptyState cat title="还没有记录" description="点击右上角「新建」开始" />
          : <Table flush columns={[{ key: "name", title: "名称" }]} data={items} />}
      </Panel>
    </Page>
  );
}
```

---

## 3. 迁移方法

1. 在旧版代码中找到你负责的 `render*` 函数及其所有辅助函数、`window.*` 回调、状态对象字段（`state.*`、`m5State.*`、`m8State.*`、`editState.*`）。
2. 列出全部功能点与接口调用（方法、路径、参数、返回字段使用方式）。必要时去后端 `*_routes.go` 核对。
3. 重新设计信息架构：哪些是主任务（突出）、哪些是设置（折叠/抽屉）、哪些是状态（Badge/Stat）。不要照搬旧布局。
4. 用 React 状态替代 DOM 读写；用组件替代 innerHTML 拼接；用 `useEffect` 管理轮询与连接。
5. 完成后 `npx tsc --noEmit -p .` 自检（你的文件零错误），并在最终报告中列出：文件清单、已迁移功能点、与旧版的差异或未完成项。
