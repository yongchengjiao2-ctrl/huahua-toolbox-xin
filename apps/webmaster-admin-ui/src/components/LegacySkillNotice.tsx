/* 旧版 Skill 发布页的说明。剪辑端是否读取由客户端写死（只用内置技能），和后台的锁定状态无关，所以一直显示 */
import { ArrowRight, TriangleAlert } from "lucide-react";
import { canSee } from "@/access";
import { useApp } from "@/store/app";
import { useAuth } from "@/store/auth";

export function LegacySkillNotice({ link = true }: { link?: boolean }) {
  const goSub = useApp((s) => s.goSub);
  const role = useAuth((s) => s.role);
  const page = useApp((s) => s.page);
  return (
    <p className="u6-callout is-warning legacy-skill-notice" role="note">
      <TriangleAlert />
      <span>
        <b>当前版本的剪辑端不使用这里的内容。</b>
        在这里保存或发布 Skill，用户的花花剪辑不会有变化。{role === "super" ? "一键成片的上架和默认开关请到「Agent Skill → Skill」设置。" : "一键成片由站长在「Agent Skill」设置。"}
      </span>
      {link && page !== "agents" && canSee(role, "agents", "skills") && (
        <button type="button" className="adm-linkbtn" onClick={() => goSub("agents", "skills")}>
          去设置 <ArrowRight />
        </button>
      )}
    </p>
  );
}
