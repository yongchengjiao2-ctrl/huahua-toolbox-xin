import { AdminPageFrame } from "../components/admin-shell";
import { useAdminContext } from "../admin-context";
import UsersPanel from "./users-panel";

export default function UsersPage() {
    const { updateUserReference } = useAdminContext();
    return (
        <AdminPageFrame title="用户管理" description="打开过花花画布的账号；资料和角色按花花工具箱同步，这里可以查看明细、停用某人使用画布">
            <UsersPanel onUserChanged={updateUserReference} />
        </AdminPageFrame>
    );
}
