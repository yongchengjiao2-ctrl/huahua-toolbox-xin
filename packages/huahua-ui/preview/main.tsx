import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@hh/ui/fonts.css";
import "@hh/ui/tokens.css";
import "./preview.css";
import { App } from "./App";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
