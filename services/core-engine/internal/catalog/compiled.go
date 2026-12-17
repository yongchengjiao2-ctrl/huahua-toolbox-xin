package catalog

import (
	"crypto/sha256"
	"errors"
	"fmt"
)

// Append-only archive. Active publication pointers belong to the release service.
func (r *Registry) StoreCompiled(app, feature, plan, hash string, raw []byte) error {
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != hash {
		return errors.New("配置摘要不匹配")
	}
	_, err := r.db.Exec("INSERT INTO compiled_drafts(hash,app_id,feature_id,plan_id,body) VALUES(?,?,?,?,?) ON CONFLICT(hash) DO NOTHING", hash, app, feature, plan, raw)
	return err
}
func (r *Registry) Compiled(hash string) ([]byte, error) {
	var raw []byte
	err := r.db.QueryRow("SELECT body FROM compiled_drafts WHERE hash=?", hash).Scan(&raw)
	return raw, err
}
func (r *Registry) LastCompiled(app, feature, plan string) (string, error) {
	var hash string
	err := r.db.QueryRow("SELECT hash FROM compiled_drafts WHERE app_id=? AND feature_id=? AND plan_id=? ORDER BY rowid DESC LIMIT 1", app, feature, plan).Scan(&hash)
	return hash, err
}
