package adminaccess

const CutDialog = "/api/v1/cut/admin/dialog"

func init() {
	rules[CutDialog] = rule{"super", "GET PUT"}
	rules["/api/v1/cut/admin/runtime-mode"] = rule{"super", "GET PUT"}
	rules["/api/v1/cut/admin/runtime-users"] = rule{"super", "GET"}
}
