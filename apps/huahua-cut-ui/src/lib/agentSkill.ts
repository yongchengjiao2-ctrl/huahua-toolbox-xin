import { create } from "zustand";
import { useCut } from "./store";
import type { AICatalog, ClientPlan } from "./types";

/** 后台发布给「对话」用的全部 Skill。后台取消勾选（selected: false）的不列 */
export function agentPlans(catalog?: AICatalog): ClientPlan[] {
  return (catalog?.release?.plans || [])
    .filter((p) => p.featureId === "cut.agent" && p.hash && p.planId && !("selected" in p && (p as { selected?: boolean }).selected === false))
    .sort((a, b) => (a.planSort || 0) - (b.planSort || 0)); // 后台排的顺序；没排过保持发布清单的顺序
}
/** 用户看到的名字：方案名，其次功能名。不显示编号 */
export const skillName = (p?: ClientPlan) => p?.planName || p?.name || "";

const KEY = "cut-agent-skill";
const read = (): Record<string, string> => {
  try { return JSON.parse(localStorage.getItem(KEY) || "{}") || {}; } catch { return {}; }
};
const usePicks = create<{ picks: Record<string, string> }>(() => ({ picks: read() }));

/** 当前账号选中的 Skill。按账号分别记住；选过的下架了就回到第一个 */
export function useAgentSkill() {
  const catalog = useCut((s) => s.catalog);
  const account = useCut((s) => (s.cloud.loggedIn && s.cloud.user?.id ? `${s.cloud.url}|${s.cloud.user.id}` : ""));
  const picked = usePicks((s) => s.picks[account]);
  const plans = agentPlans(catalog);
  const plan = plans.find((p) => p.planId === picked) || plans[0];
  const pick = (planId: string) => {
    const picks = { ...usePicks.getState().picks, [account]: planId };
    localStorage.setItem(KEY, JSON.stringify(picks));
    usePicks.setState({ picks });
  };
  return { plans, plan, pick };
}
