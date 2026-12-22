package adminaccess

// Skill statistics are read-only and share the edit-skills audience.
func init() {
	rules["/api/v1/cut/admin/skill-usage"] = rule{"ai", "GET"}
}
