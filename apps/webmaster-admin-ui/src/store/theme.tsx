import { useLayoutEffect, type ReactNode } from "react";
import { create } from "zustand";
import { Theme, type Appearance } from "@hh/ui";

const KEY = "hh-admin-theme";

/** 后台外观：默认深色（与花花剪辑同一套配色），左下角账号菜单里可切浅色，按浏览器记住 */
export const useAdminTheme = create<{ appearance: Appearance; toggle: () => void }>((set, get) => ({
  appearance: localStorage.getItem(KEY) === "light" ? "light" : "dark",
  toggle: () => {
    const appearance = get().appearance === "dark" ? "light" : "dark";
    localStorage.setItem(KEY, appearance);
    set({ appearance });
  },
}));

export function AdminTheme({ children }: { children: ReactNode }) {
  const appearance = useAdminTheme((s) => s.appearance);
  // <html> 也挂上：滚动条、原生下拉和 portal 之外的 dialog 跟着变
  useLayoutEffect(() => {
    document.documentElement.classList.toggle("hh-dark", appearance === "dark");
    document.documentElement.classList.toggle("hh-light", appearance === "light");
  }, [appearance]);
  return (
    <Theme appearance={appearance} className="adm-root">
      {children}
    </Theme>
  );
}
