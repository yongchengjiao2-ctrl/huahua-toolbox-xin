# 花花工具箱 · 新版工作台前端 (`apps/workspace-ui`)

采用 **React 19 + TypeScript + Vite 8 + Zustand + lucide-react** 全面重构的桌面级生产力前端，践行 **「暖焦 Warm Focus v2」** 设计语言（金渐层小猫「花花」品牌全线统一、深色紫调炭黑 + 花花金、极简五大分类启动台、60–120fps 自由拖动多窗口工作区）。

## 目录结构

- `src/styles/`：设计 Token（`tokens.css` 深/浅外观 + 4 套强调色）与基础样式
- `src/core/`：API 客户端（401/402/403 全局拦截）、连接/鉴权、偏好设置、桌面壳 WebView2 桥、窗口管理器（`window.ts`）、路由与 WebSocket Hook
- `src/ui/`：设计系统基础组件库与金渐层小猫「花花」品牌插画（`brand.tsx`）
- `src/shell/`：极简分类侧栏、顶栏、命令面板（`Ctrl+K`）、桌面与分类启动台、自由拖动缩放窗口帧（`WindowFrame.tsx`）与底部任务坞（Dock）
- `src/registry/tools.ts`：全部 45 项工具的五大分类映射与按需懒加载注册表
- `src/features/`：全局功能（账户/授权/支付弹窗、系统公告与通知中心、即时聊天工作台与抽屉、桌面宠物伴侣）
- `src/modules/`：全部 45 项业务工具（首页与办公、剪辑与成片 12 项、无限画布、831 助手与剧本 6 项、AI 创作与音频 8 项、海外剧榜单 BI、技能库、桌宠与娱乐、会员充值、管理后台）
- `public/brand/`：金渐层小猫「花花」多尺寸透明 PNG 与 `.ico` 图标

## 开发与构建

```powershell
# 1. 开发模式（热更新，自动代理 /api 到本机内核）
cd apps/workspace-ui
npm install
npm run dev

# 2. 生产构建（输出到 apps/workspace-web/，供 core-engine 与桌面壳直接托管）
powershell -ExecutionPolicy Bypass -File scripts\build-ui.ps1
```

## 设计与回退

- 完整设计理念与视觉规范见 [`docs/ui-redesign/DESIGN.md`](../../docs/ui-redesign/DESIGN.md)。
- 旧版原生 JS 前端完整保留在 `apps/workspace-web-legacy/`，如需回退可将 `core-engine.exe --web-dir` 指向该目录。
