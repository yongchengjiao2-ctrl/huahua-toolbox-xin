import { Link } from "react-router";

import { useUserStore } from "@/stores/use-user-store";
import { AdminProvider } from "./admin-context";
import { AdminShell } from "./components/admin-shell";
import "./theme/admin-tokens.css";
import "./theme/admin-chrome.css";

export default function AdminPage() {
    const actor = useUserStore((state) => state.user);
    const hydrated = useUserStore((state) => state.hydrated);

    if (!hydrated) return null;
    if (actor?.role !== "admin") {
        return (
            <main data-admin-root className="admin-unauthorized">
                <div className="admin-unauthorized-card">
                    <h1>无权限</h1>
                    <p>画布运维仅对花花站长开放，当前账号无法访问。</p>
                    <Link to="/">返回创作台</Link>
                </div>
            </main>
        );
    }

    return (
        <AdminProvider>
            <AdminShell />
        </AdminProvider>
    );
}
