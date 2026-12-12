package skillhub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacySeedCountsAreRemovedOnce(t *testing.T) {
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	const id = "builtin_skill_finesse_ui"
	for _, it := range s.skills {
		if it.BuiltIn && (it.Downloads != 0 || it.ImportsCount != 0 || it.Likes != 0) {
			t.Fatalf("fresh built-in %s should start at zero, got %d/%d/%d", it.ID, it.Downloads, it.ImportsCount, it.Likes)
		}
	}

	// 模拟旧版本数据：预置虚构计数 + 2 次真实下载 + 1 个真实点赞
	path := filepath.Join(dir, "skillhub", "skills_store.json")
	raw, _ := os.ReadFile(path)
	var snap persistedStore
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	b := legacySkillSeedCounts[id]
	for _, it := range snap.Skills {
		if it.ID == id {
			it.Downloads = b[0] + 2
			it.ImportsCount = b[1]
			it.Likes = b[2] + 1
		}
	}
	snap.LikesBySkill = map[string]map[string]bool{id: {"u1": true}}
	snap.CountsReset = false
	raw, _ = json.Marshal(snap)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	s2, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.skills[id]
	if got.Downloads != 2 || got.ImportsCount != 0 || got.Likes != 1 {
		t.Fatalf("want 2/0/1 real counts, got %d/%d/%d", got.Downloads, got.ImportsCount, got.Likes)
	}

	// 第二次启动不再重复扣减
	s3, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d := s3.skills[id].Downloads; d != 2 {
		t.Fatalf("reset must run only once, downloads=%d", d)
	}
}
