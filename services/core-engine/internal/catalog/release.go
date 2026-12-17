package catalog

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
)

type PublicRate struct {
	FeatureID string `json:"featureId"`
	Unit      string `json:"unit"`
	Micros    int64  `json:"micros"`
}

// ClientRelease contains only display data. No route, prompt or credential references.
type ClientRelease struct {
	Restricted bool         `json:"restricted,omitempty"`
	Schema     int          `json:"schema"`
	AppID      string       `json:"appId"`
	Revision   int64        `json:"revision"`
	Version    string       `json:"version"`
	Plans      []ClientPlan `json:"plans"`
}

type ClientPlan struct {
	Hash      string       `json:"hash"`
	FeatureID string       `json:"featureId"`
	Name      string       `json:"name"`
	Sort      int          `json:"sort"`
	PlanID    string       `json:"planId"`
	PlanName  string       `json:"planName"`
	Summary   string       `json:"summary"`
	PlanSort  int          `json:"planSort"`
	Rates     []PublicRate `json:"rates"`
}

func (v ClientRelease) Digest() string {
	v.Version = ""
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (r *Registry) Published(app string) (int64, []string, error) {
	var rev int64
	var body string
	err := r.db.QueryRow("SELECT revision,hashes FROM client_releases WHERE app_id=?", app).Scan(&rev, &body)
	if err == sql.ErrNoRows {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	var hashes []string
	err = json.Unmarshal([]byte(body), &hashes)
	return rev, hashes, err
}

// SwapRelease atomically replaces the whole application manifest after review.
func (r *Registry) SwapRelease(app string, expected int64, hashes []string) error {
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	body, err := json.Marshal(hashes)
	if err != nil {
		return err
	}
	var res sql.Result
	if expected == 0 {
		res, err = r.db.Exec("INSERT INTO client_releases VALUES(?,1,?) ON CONFLICT DO NOTHING", app, string(body))
	} else {
		res, err = r.db.Exec("UPDATE client_releases SET revision=revision+1,hashes=? WHERE app_id=? AND revision=?", string(body), app, expected)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

// WithRelease pins the application and published manifest until the wallet commit.
func (r *Registry) WithRelease(fn func() error) error {
	r.releaseMu.RLock()
	defer r.releaseMu.RUnlock()
	return fn()
}
