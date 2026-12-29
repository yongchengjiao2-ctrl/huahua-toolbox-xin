import { useEffect } from "react";

// The canvas, membership and recharge views can be independent windows.
export function useBalanceRefresh(reload: (silent: boolean) => Promise<void>) {
  useEffect(() => {
    let last = 0;
    const refresh = () => {
      if (document.hidden || Date.now() - last < 1000) return;
      last = Date.now();
      void reload(true);
    };
    window.addEventListener("focus", refresh);
    window.addEventListener("online", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.removeEventListener("focus", refresh);
      window.removeEventListener("online", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [reload]);
}
