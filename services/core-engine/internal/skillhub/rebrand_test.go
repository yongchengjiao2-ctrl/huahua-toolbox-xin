package skillhub

import (
	"encoding/json"
	"strings"
	"testing"
)

// HC-20：旧版本存下的内置技能换成新文案，用户自己的技能不动。
func TestRebrandBuiltInSkillsKeepsUserSkills(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	const seed = "seed-skill-seedance2-action-15s"
	s.mu.Lock()
	s.skills[seed].Purpose = "一键在影策无限画布串联"
	s.skills[seed].Downloads = 7
	s.skills["mine"] = &SkillItem{ID: "mine", Name: "我的影策笔记", Purpose: "影策画布用法"}
	err = s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	s2, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.skills[seed]; got.Purpose != "一键在花花画布串联" {
		t.Fatalf("purpose = %q", got.Purpose)
	}
	if got := s2.skills["mine"]; got == nil || got.Name != "我的影策笔记" || got.Purpose != "影策画布用法" {
		t.Fatalf("用户技能被改动：%+v", got)
	}
	for id, item := range s2.skills {
		raw, _ := json.Marshal(item)
		if item.BuiltIn && strings.Contains(string(raw), "影策") {
			t.Fatalf("%s 仍有旧文案", id)
		}
	}
}
