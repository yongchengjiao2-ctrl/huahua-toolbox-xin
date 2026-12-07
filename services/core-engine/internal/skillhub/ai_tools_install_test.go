package skillhub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBGMSeedAndOneClickInstallToAllAITools(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Verify BGM Recommender is seeded as a built-in Agent Skill
	bgmSkill, err := svc.GetSkill(Actor{}, "builtin_skill_bgm_recommender")
	if err != nil || bgmSkill == nil {
		t.Fatalf("expected builtin_skill_bgm_recommender to be seeded: %v", err)
	}

	// Verify one-click install into Antigravity, Codex, Claude, DeepSeek, Cursor, Windsurf, OpenClaw
	res, err := svc.InstallSkillToAITools(Actor{UserID: "u1", Username: "tester", LoggedIn: true}, AIToolInstallRequest{
		SkillID: "builtin_skill_bgm_recommender",
		Targets: []string{"antigravity", "codex", "claude", "deepseek", "cursor", "windsurf", "openclaw"},
	})
	if err != nil {
		t.Fatalf("InstallSkillToAITools failed: %v", err)
	}
	if res.SucceededCount != 7 {
		t.Fatalf("expected 7 succeeded AI tool installs, got %d (%+v)", res.SucceededCount, res.Outcomes)
	}
	if !strings.Contains(res.PromptBundle, "script-bgm-recommender") {
		t.Fatalf("expected prompt bundle to contain skill slug")
	}

	for _, rel := range []string{
		".gemini/antigravity/skills/script-bgm-recommender/SKILL.md",
		".codex/skills/script-bgm-recommender/SKILL.md",
		".claude/skills/script-bgm-recommender/SKILL.md",
		".deepseek/skills/script-bgm-recommender/SKILL.md",
		".cursor/skills/script-bgm-recommender/SKILL.md",
		".codeium/windsurf/skills/script-bgm-recommender/SKILL.md",
		".openclaw/skills/script-bgm-recommender/SKILL.md",
	} {
		full := filepath.Join(tmpHome, filepath.FromSlash(rel))
		raw, err := os.ReadFile(full)
		if err != nil || !strings.Contains(string(raw), "剧本 BGM 智能配乐推荐") {
			t.Fatalf("expected installed SKILL.md at %s, err=%v", full, err)
		}
	}
}
