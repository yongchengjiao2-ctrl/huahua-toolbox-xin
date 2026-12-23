package adminaccess

const (
	AgentSkills = "/api/v1/webmaster/agent-skills"
	AgentStop   = AgentSkills + "/stop"
)

// Skill statistics are read-only and share the edit-skills audience.
func init() {
	rules["/api/v1/cut/admin/skill-usage"] = rule{"ai", "GET"}
	rules[AgentSkills] = rule{"ai release", "GET"}
	rules[AgentStop] = rule{"ai", "POST"}
}
