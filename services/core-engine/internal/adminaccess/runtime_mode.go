package adminaccess

const CutDialog = "/api/v1/cut/admin/dialog"

const ArchivedChannel = "/api/v1/cut/admin/archived-channel"

func init() {
	rules[ArchivedChannel] = rule{"super", "POST"}
	rules[CutDialog] = rule{"super", "GET PUT"}
	rules["/api/v1/cut/admin/runtime-mode"] = rule{"super", "GET PUT"}
	rules["/api/v1/cut/admin/runtime-users"] = rule{"super", "GET"}
}
