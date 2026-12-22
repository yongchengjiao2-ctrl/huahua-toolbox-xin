import { hashOf } from "@/access";

/** 用户抽屉「客服记录」里的一条 → 新版客服与反馈对应分栏，并定位到这条记录 */
export function convHref(legacyTab: string, id: string) {
  const sub = legacyTab === "support" ? "chat" : legacyTab === "bugs" ? "bugs" : "contact";
  return hashOf({ page: "support", sub, args: [id] });
}
