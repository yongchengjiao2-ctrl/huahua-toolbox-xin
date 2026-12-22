import { useEffect } from "react";
import { useAuth, watchSharedToken } from "@/store/auth";
import { useApp } from "@/store/app";
import { Login } from "@/pages/Login";
import { Shell } from "@/components/Shell";

export function App() {
  const status = useAuth((s) => s.status);
  const bootstrap = useAuth((s) => s.bootstrap);
  const syncFromHash = useApp((s) => s.syncFromHash);

  useEffect(() => {
    bootstrap();
    const unwatch = watchSharedToken();
    const onPop = () => syncFromHash();
    window.addEventListener("popstate", onPop);
    window.addEventListener("hashchange", onPop);
    return () => {
      unwatch();
      window.removeEventListener("popstate", onPop);
      window.removeEventListener("hashchange", onPop);
    };
  }, [bootstrap, syncFromHash]);

  if (status === "ready") return <Shell />;
  return <Login />;
}
