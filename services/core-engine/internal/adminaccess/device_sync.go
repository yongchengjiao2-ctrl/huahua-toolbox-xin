package adminaccess

const SyncDevices = "/api/v1/webmaster/sync-devices"

func init() { rules[SyncDevices] = rule{"ai release", "GET"} }
