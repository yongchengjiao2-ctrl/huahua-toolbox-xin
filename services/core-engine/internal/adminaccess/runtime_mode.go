package adminaccess

func init() {
	rules["/api/v1/cut/admin/runtime-mode"] = rule{"super", "GET PUT"}
	rules["/api/v1/cut/admin/runtime-users"] = rule{"super", "GET"}
}
