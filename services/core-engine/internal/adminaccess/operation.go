package adminaccess

import (
	"log"
	"time"
)

// RecordOperation 记一条不经过 Middleware 的站长写操作（HC-18：画布运维走独立地址，见 cmd/core-engine/yingce_canvas_ops_routes.go）。
// action 里不能带编号等动态内容。
func (s *Store) RecordOperation(actor, action string, status int) {
	e := Entry{At: time.Now().UTC(), Actor: actor, Role: "super", Action: action, Reason: "maintenance", Status: status}
	if status >= 200 && status < 300 {
		e.Diff.Redacted = true
	}
	if _, err := record(s.db, e); err != nil {
		log.Printf("admin audit operation not recorded: %v", err)
	}
}
