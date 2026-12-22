# @hh/ui · 花花 UI

花花剪辑、站长后台以及以后的工具箱共用的设计令牌和 React 组件。这是纯源码包，不单独发布。使用方通过 Vite alias 和 tsconfig paths 引用 `@hh/ui`。

- 令牌：`src/tokens.css`，前缀 `--hh-`，外观类 `.hh-dark` / `.hh-light`
- 字体：`src/fonts.css`（@fontsource 的 Inter、Noto Sans SC、Smiley Sans）
- 组件：`src/components/*.tsx`；样式在 `src/styles/*.css`，类名前缀 `hh-`，由 `src/index.ts` 自动引入
- 预览：`npm ci && npm run dev`，打开 http://127.0.0.1:5190/（`?theme=dark` 只看深色，`?theme=light` 只看浅色）
- 类型检查：`npm run build`（即 `tsc --noEmit`）

## 接入（三处配置）

**1. vite.config.ts**

```ts
resolve: {
  alias: { "@hh/ui": path.resolve(here, "../../packages/huahua-ui/src") },
  dedupe: ["react", "react-dom", "lucide-react"],
},
```

**2. tsconfig.json → compilerOptions.paths**

```json
"@hh/ui": ["../../packages/huahua-ui/src/index.ts"],
"@hh/ui/*": ["../../packages/huahua-ui/src/*"],
"react": ["./node_modules/@types/react"],
"react/*": ["./node_modules/@types/react/*"],
"react-dom": ["./node_modules/@types/react-dom"],
"react-dom/*": ["./node_modules/@types/react-dom/*"],
"lucide-react": ["./node_modules/lucide-react"]
```

后五行让包里的源码使用「使用方自己的」React 和 lucide 类型。这样不用在 `packages/huahua-ui` 里安装依赖，也不会出现两份 React 类型。

**3. 入口 main.tsx**

```ts
import "@hh/ui/fonts.css"; // 可选；使用方需要安装三个 @fontsource 包
import "@hh/ui/tokens.css";
```

然后在根节点套上外观（浮层会通过 portal 继承外观）：

```tsx
import { Theme, ToastProvider, Button } from "@hh/ui";

<Theme appearance="dark" style={{ minHeight: "100vh" }}>
  <ToastProvider>…</ToastProvider>
</Theme>
```

## 规则

- 一屏只放一个 `variant="primary"`（花花金）按钮，其余用 secondary 或 ghost。
- 状态色：success 绿＝成功 / 已到账；warning 黄＝待处理；danger 红＝失败 / 退款；info 蓝＝信息。
- `EmptyState` 必须给出 `reason` 和 `actions`，不允许只显示「暂无」。
- 品牌位用 `<Logo />`（「花」字标），不用花花造型图。
