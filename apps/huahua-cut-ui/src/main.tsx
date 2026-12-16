import { createRoot } from "react-dom/client";
import "./styles.css";
import "./adaptive.css";
import { App } from "./App";

// 图标大小（设置 → 通用），在首帧前就生效
document.documentElement.dataset.icons = localStorage.getItem("cut-icons") || "m";

createRoot(document.getElementById("root")!).render(<App />);
