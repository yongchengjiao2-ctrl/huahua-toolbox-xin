import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource-variable/inter/wght.css";
import "@fontsource-variable/noto-sans-sc/wght.css";
import "@fontsource/smiley-sans/chinese-simplified-400-italic.css";
import "./styles/tokens.css";
import "./styles/base.css";
import "./ui";
import "./core/prefs";
import { App } from "./App";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>
);
