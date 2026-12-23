import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
// 字体：与 @hh/ui/fonts.css 相同的三份。那个文件里的 @import 会从包目录解析（包目录没装依赖时找不到），所以在这里直接引入
import "@fontsource-variable/inter/wght.css";
import "@fontsource-variable/noto-sans-sc/wght.css";
import "@fontsource/smiley-sans/chinese-simplified-400-italic.css";
import "@hh/ui/tokens.css";
import { ToastProvider } from "@hh/ui";
import { AdminTheme } from "@/store/theme";
import { adoptTokenFromUrl } from "@/api/client";
import { App } from "@/App";
import "@/app.css";

adoptTokenFromUrl();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <AdminTheme>
      <ToastProvider>
        <App />
      </ToastProvider>
    </AdminTheme>
  </StrictMode>,
);
