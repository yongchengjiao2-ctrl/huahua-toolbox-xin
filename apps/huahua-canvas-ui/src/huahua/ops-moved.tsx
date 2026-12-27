// HC-18：画布里的「画布运维」已迁到花花站长后台。旧收藏、旧链接打开时给一页说明，不再有入口。
import { Button } from "antd";
import { Link } from "react-router";

import { WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceState } from "@/components/layout/workspace-state";

export default function HuahuaOpsMovedPage() {
    return (
        <WorkspacePage>
            <WorkspaceState
                kind="forbidden"
                icon="settings"
                title="画布运维已移到花花站长后台"
                description="公告、素材、技能、功能开关等都在花花站长后台的「花花画布」分组里管理，只有站长可以打开。"
                action={
                    <Link to="/">
                        <Button type="primary">返回创作台</Button>
                    </Link>
                }
            />
        </WorkspacePage>
    );
}
