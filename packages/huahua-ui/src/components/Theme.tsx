import { createContext, useContext, type HTMLAttributes, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { cx } from "../lib";

export type Appearance = "dark" | "light";

const ThemeCtx = createContext<Appearance>("dark");

/** 当前外观。浮层（抽屉、弹窗、菜单、提示）用它把外观类带进 portal。 */
export function useAppearance(): Appearance {
  return useContext(ThemeCtx);
}

export interface ThemeProps extends HTMLAttributes<HTMLDivElement> {
  appearance: Appearance;
  children?: ReactNode;
}

/** 外观容器：输出 .hh-dark / .hh-light，并把外观告诉内部的浮层。 */
export function Theme({ appearance, className, children, ...rest }: ThemeProps) {
  return (
    <ThemeCtx.Provider value={appearance}>
      <div className={cx(appearance === "dark" ? "hh-dark" : "hh-light", className)} {...rest}>
        {children}
      </div>
    </ThemeCtx.Provider>
  );
}

/** 渲染到 body，并保留外观类 */
export function Portal({ children }: { children: ReactNode }) {
  const appearance = useAppearance();
  if (typeof document === "undefined") return null;
  return createPortal(
    <div className={cx(appearance === "dark" ? "hh-dark" : "hh-light", "hh-portal")}>{children}</div>,
    document.body,
  );
}
