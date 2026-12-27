package skills

import "testing"

// HC-14：仓库地址只能是 github.com 上的合法 owner/repo，不能借技能安装访问别的地址或拼出别的接口路径。
func TestParseGitHubSkillURLRejectsForeignTargets(t *testing.T) {
	for _, raw := range []string{
		"http://github.com/a/b", "https://127.0.0.1/a/b", "https://localhost/a/b", "https://github.com.evil.example/a/b",
		"https://github.com@169.254.169.254/a/b", "https://user@github.com/a/b", "https://github.com:8443/a/b",
		"https://github.com/../b", "https://github.com/a/..", "https://github.com/a/.", "https://github.com/a%2F..%2Fx/b",
		"https://github.com/a/b%3Fx=1", "https://github.com/a/b/blob/main/SKILL.md", "https://github.com/a", "file:///etc/passwd",
	} {
		if spec, err := parseGitHubSkillURL(raw, "", ""); err == nil {
			t.Errorf("parseGitHubSkillURL(%q) = %+v，应拒绝", raw, spec)
		}
	}
	if _, err := parseGitHubSkillURL("https://github.com/a/b", "../../user", ""); err == nil {
		t.Error("ref 含 .. 应拒绝")
	}
	for _, raw := range []string{"https://github.com/anthropics/skills", "https://github.com/a-b/c.d_e.git", "https://github.com/a/b/tree/main/skills/x"} {
		if _, err := parseGitHubSkillURL(raw, "", ""); err != nil {
			t.Errorf("parseGitHubSkillURL(%q) = %v", raw, err)
		}
	}
}
