# 花花站长后台 · 新版（webmaster-admin-ui）

React 19 + Vite + TypeScript + zustand + lucide + `@hh/ui`（浅色）。任务卡：`docs/ui-refactor/tasks/UI-04.md`。

```bash
npm ci
npm run build   # tsc + vite build → ../webmaster-admin/next/（已加入 .gitignore）
npm run dev     # http://127.0.0.1:5190，/api 代理到 HUAHUA_CORE_ENGINE（默认 http://127.0.0.1:18661）
```

- 发布位置：core-engine `--admin-dir apps/webmaster-admin` 直接提供 `/admin/next/`，Go 不用改。
- 登录与 token 与旧版共用 localStorage（`hh-webmaster-admin-token`、`hh-admin-api-base`），新旧切换不用重新登录。
- 路由用 hash：`#/overview`、`#/users`、`#/users/<用户ID>`（直接打开用户抽屉）。
- 接口：`src/api/endpoints.ts` 登记了旧版用到的全部 58 个 `/api/v1` 接口；类型按本机实测响应写在 `src/api/types.ts`。
- 未迁移的页面显示占位卡并直达旧版（`/admin/#<旧版 tab>`）。
