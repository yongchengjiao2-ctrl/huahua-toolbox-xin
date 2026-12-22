import { Crown, ExternalLink, MessageCircle } from "lucide-react";
import { Button } from "@hh/ui";
import { useCut } from "@/lib/store";
import { requestRecharge } from "./TopBar";

/**
 * 不可用时的「下一步」：站长看到「去后台发布」，普通用户看到「联系站长」。
 * 身份读登录态里的 role（剪辑引擎从云端 /api/v1/auth/me 取得，只读）：admin＝站长。
 * 旧云端不带 role 时判断不出，两个都给，「联系站长」在前。
 */
export function useSiteAdmin(): boolean | undefined {
  const role = useCut((s) => (s.cloud.loggedIn ? s.cloud.user?.role : undefined));
  return role ? role === "admin" : undefined;
}

/** 打开本机云端后台（站长发布方案、配置价格的地方）。在宿主里由系统浏览器打开。 */
export function openAdmin() {
  const url = useCut.getState().cloud.url;
  if (!url) {
    useCut.getState().toast("还没有连接花花工具箱，无法打开后台", "info");
    return;
  }
  const a = document.createElement("a");
  a.href = url.replace(/\/+$/, "") + "/admin/";
  a.target = "_blank";
  a.rel = "noopener";
  a.click();
}

/** 「联系站长」：把要开通的功能写成一句话复制下来，方便发给站长 */
export function contactAdmin(what: string) {
  const user = useCut.getState().cloud.user;
  const text = `你好，我在花花剪辑里想用「${what}」，提示站长尚未开放，麻烦在后台发布方案并配好价格。${user ? `我的账号：${user.username}` : ""}`;
  const done = () => useCut.getState().toast("已复制留言，发给站长即可", "ok");
  navigator.clipboard?.writeText(text).then(done, () => useCut.getState().toast(text, "info"));
}

/** EmptyState 的下一步按钮组 */
export function NextSteps({ what, membership }: { what: string; membership?: boolean }) {
  const admin = useSiteAdmin();
  const loggedIn = useCut((s) => s.cloud.loggedIn);
  if (!loggedIn) {
    return (
      <Button size="sm" onClick={() => useCut.getState().setLoginOpen(true)}>
        登录花花工具箱
      </Button>
    );
  }
  const publish = (
    <Button key="publish" size="sm" variant={admin ? "secondary" : "ghost"} icon={<ExternalLink />} onClick={openAdmin}>
      {admin ? "去后台发布" : "我是站长 · 去后台发布"}
    </Button>
  );
  const contact = (
    <Button key="contact" size="sm" icon={<MessageCircle />} onClick={() => contactAdmin(what)}>
      联系站长
    </Button>
  );
  return (
    <>
      {membership && (
        <Button size="sm" icon={<Crown />} onClick={() => requestRecharge("membership")}>
          开通会员
        </Button>
      )}
      {admin ? publish : admin === false ? contact : [contact, publish]}
    </>
  );
}
