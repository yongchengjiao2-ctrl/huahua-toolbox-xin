package skills

import (
	"testing"

	"yingce/backend/internal/model"
)

// HC-14：内置技能包内容变化后，升级后的第一次启动就要显示新的名称、简介、作者，不能被旧值覆盖。
func TestBuiltinSkillUpgradeKeepsNewInfoOnFirstBoot(t *testing.T) {
	svc, db := newCatalogTest(t)
	const workflowID = "yingce-short-drama-workflow"
	const oldBody = "# 旧技能\n\n旧正文。\n"
	old, err := archiveFromZip(skillZip(t, map[string]string{"SKILL.md": oldBody}), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.createSeedSkill(builtinSkillPackage{skill: model.Skill{ID: workflowID, OwnerID: "yingce-system", SourceType: "builtin", Source: 3, Status: model.SkillStatusEnabled, Name: "旧名称", Description: "旧简介", AuthorName: "旧作者", Instruction: oldBody}, archive: old}); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	var skill model.Skill
	if err := db.First(&skill, "id = ?", workflowID).Error; err != nil {
		t.Fatal(err)
	}
	if skill.Name != "花花画布短剧制作工作流" || skill.AuthorName != "花花画布" || skill.Description == "旧简介" || skill.ContentHash == old.ContentHash {
		t.Fatalf("升级后第一次启动仍是旧信息：%s / %s / %s", skill.Name, skill.AuthorName, skill.Description)
	}
}
