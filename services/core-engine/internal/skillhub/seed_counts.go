package skillhub

// legacySkillSeedCounts 是旧版本给内置技能预置的虚构计数（下载、导入、点赞）。
// 升级时从已有数据里减掉这部分，只保留用户真实操作累计的次数。
var legacySkillSeedCounts = map[string][3]int{
	"builtin_skill_celebrity_face_screening":  {435, 585, 260},
	"builtin_skill_finesse_ui":                {418, 562, 249},
	"builtin_skill_knowledge_card_generator":  {384, 516, 227},
	"builtin_skill_product_demo_prd":          {401, 539, 238},
	"builtin_skill_short_drama_assets":        {248, 332, 139},
	"builtin_skill_short_drama_breakdown":     {333, 447, 194},
	"builtin_skill_short_drama_develop":       {214, 286, 117},
	"builtin_skill_short_drama_edit":          {350, 470, 205},
	"builtin_skill_short_drama_image_prompts": {282, 378, 161},
	"builtin_skill_short_drama_master":        {180, 240, 95},
	"builtin_skill_short_drama_novel_analyze": {197, 263, 106},
	"builtin_skill_short_drama_review":        {316, 424, 183},
	"builtin_skill_short_drama_storyboard":    {265, 355, 150},
	"builtin_skill_short_drama_video_prompts": {299, 401, 172},
	"builtin_skill_short_drama_write":         {231, 309, 128},
	"builtin_skill_weapon_visual_director":    {367, 493, 216},
	"seed-skill-character-3view-lock":         {310, 445, 164},
	"seed-skill-collab-pipeline-template":     {339, 478, 185},
	"seed-skill-seedance2-action-15s":         {386, 512, 198},
	"seed-skill-tts-bgm-sync":                 {219, 287, 128},
	"seed-sop-831-v72-batch-qa":               {502, 620, 243},
	"seed-sop-ctr-cover-first3s":              {274, 318, 142},
	"seed-sop-episode-split-bilingual":        {245, 264, 137},
	"seed-sop-overseas-comic-916":             {428, 389, 215},
}

// resetLegacySeedCounts 只执行一次：内置技能的下载/导入数减去预置值，点赞数按真实点赞人数重算。
func (s *Service) resetLegacySeedCounts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.countsReset {
		return
	}
	for id, item := range s.skills {
		if item == nil || !item.BuiltIn {
			continue
		}
		if b, ok := legacySkillSeedCounts[id]; ok {
			item.Downloads = clampNonNegative(item.Downloads - b[0])
			item.ImportsCount = clampNonNegative(item.ImportsCount - b[1])
		}
		likes := 0
		for _, on := range s.likesBySkill[id] {
			if on {
				likes++
			}
		}
		item.Likes = likes
	}
	s.countsReset = true
	_ = s.persistLocked()
}

func clampNonNegative(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
