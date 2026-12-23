import { createRoot } from "react-dom/client";
// 花花 UI：字体与设计令牌（组件样式随 import { … } from "@hh/ui" 自动带入）
import "@hh/ui/fonts.css";
import "@hh/ui/tokens.css";
import { Theme, ToastProvider } from "@hh/ui";
import "./styles.css";
import "./adaptive.css";
import "./ai.css";
import "./shell.css";
import { App } from "./App";

// 图标大小（设置 → 通用），在首帧前就生效
document.documentElement.dataset.icons = localStorage.getItem("cut-icons") || "m";
// 深色外观挂到 <html>：剪辑台之外 portal 到 body 的旧浮层（菜单、提示）也能取到 hh 令牌
document.documentElement.classList.add("hh-dark");

createRoot(document.getElementById("root")!).render(
  <Theme appearance="dark" style={{ height: "100%" }}>
    <ToastProvider>
      <App />
    </ToastProvider>
  </Theme>,
);
