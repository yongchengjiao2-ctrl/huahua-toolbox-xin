package catalog

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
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
	VoiceID     string       `json:"voiceId,omitempty"`
	SkillID     string       `json:"skillId,omitempty"`
	Category    string       `json:"category,omitempty"`
	Description string       `json:"description,omitempty"`
	Selected    *bool        `json:"selected,omitempty"`
	Inputs      *PlanInputs  `json:"inputs,omitempty"`
	Pricing     *PlanPricing `json:"pricing,omitempty"`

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
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = swap(tx, app, expected, hashes); err != nil {
		return err
	}
	if err = markReleased(tx, hashes); err != nil {
		return err
	}
	return tx.Commit()
}

func markReleased(tx *sql.Tx, hashes []string) error {
	for _, h := range hashes {
		if _, err := tx.Exec("INSERT OR IGNORE INTO released_hashes(hash) VALUES(?)", h); err != nil {
			return err
		}
	}
	return nil
}

// WasReleased 这个版本是否真的给用户用过（灰度或全量）。之后换了新版、撤回或恢复都仍为真：
// 新报价看 PublishedFor，已经确认的任务看这里，按自己的快照做完。
func (r *Registry) WasReleased(hash string) (bool, error) {
	var n int
	err := r.db.QueryRow("SELECT COUNT(*) FROM released_hashes WHERE hash=?", hash).Scan(&n)
	return n > 0, err
}

func swap(db interface {
	Exec(string, ...any) (sql.Result, error)
}, app string, expected int64, hashes []string) error {
	body, err := json.Marshal(hashes)
	if err != nil {
		return err
	}
	var res sql.Result
	if expected == 0 {
		res, err = db.Exec("INSERT INTO client_releases VALUES(?,1,?) ON CONFLICT DO NOTHING", app, string(body))
	} else {
		res, err = db.Exec("UPDATE client_releases SET revision=revision+1,hashes=? WHERE app_id=? AND revision=?", string(body), app, expected)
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

// ReleaseEvent records the stable manifest even while a test account is on a pilot.
type PilotDevice struct {
	Device   string    `json:"device"`
	Client   string    `json:"client"`
	Version  string    `json:"version"`
	Revision int64     `json:"revision"`
	Seen     time.Time `json:"seen"`
	Online   bool      `json:"online"`
	Failure  string    `json:"failure,omitempty"`
	Matched  bool      `json:"matched"`
}

type ReleaseEvent struct {
	RequireReceipt                     bool   `json:",omitempty"`
	FeatureID                          string `json:",omitempty"`
	Seq, Revision                      int64
	Action, Actor, Tester              string
	At                                 time.Time
	Stable, Candidate, Previous        []string
	Legacy, PreviousLegacy, CanRestore bool
}

func (r *Registry) ReleaseState() (ReleaseEvent, error) {
	var e ReleaseEvent
	var body, raw string
	var rev int64
	err := r.db.QueryRow(`SELECT revision,hashes,COALESCE((SELECT body FROM release_log WHERE release_log.revision=client_releases.revision ORDER BY seq DESC LIMIT 1),'')
 FROM client_releases WHERE app_id='cut'`).Scan(&rev, &raw, &body)
	if err == sql.ErrNoRows {
		return ReleaseEvent{Legacy: true}, nil
	}
	if err != nil {
		return e, err
	}
	if body != "" {
		if err = json.Unmarshal([]byte(body), &e); err != nil {
			return e, err
		}
	} else {
		e.Revision = rev
		if err = json.Unmarshal([]byte(raw), &e.Stable); err != nil {
			return e, err
		}
	}
	return e, nil
}

func (r *Registry) ReleaseHistory() ([]ReleaseEvent, error) {
	rows, err := r.db.Query("SELECT body FROM release_log ORDER BY seq DESC LIMIT 50")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ReleaseEvent{}
	for rows.Next() {
		var body string
		var e ReleaseEvent
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &e); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

func (e ReleaseEvent) Pilot() bool { return e.Action == "pilot" || e.Action == "pass" }

func (r *Registry) PublishedFor(uid string) (int64, []string, error) {
	e, err := r.ReleaseState()
	if err != nil {
		return 0, nil, err
	}
	if e.Pilot() && uid == e.Tester {
		return e.Revision, e.Candidate, nil
	}
	if e.Legacy {
		return 0, nil, nil
	}
	return e.Revision, e.Stable, nil
}

// AppendRelease serializes review and activation against wallet confirmation.
// Preview events use a sentinel index and never move the client pointer.
func (r *Registry) AppendRelease(e ReleaseEvent) error {
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var seq, rev int64
	if err = tx.QueryRow("SELECT COALESCE(MAX(seq),0),COALESCE((SELECT revision FROM client_releases WHERE app_id='cut'),0) FROM release_log").Scan(&seq, &rev); err != nil {
		return err
	}
	if seq != e.Seq || rev != e.Revision {
		return ErrConflict
	}
	e.Seq++
	e.At = time.Now().UTC()
	idx := int64(-1)
	if e.Action != "preview" {
		if err = swap(tx, "cut", rev, e.Stable); err != nil {
			return err
		}
		if err = markReleased(tx, append(append([]string{}, e.Stable...), e.Candidate...)); err != nil {
			return err
		}
		e.Revision++
		idx = e.Revision
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO release_log(seq,revision,body) VALUES(?,?,?)", e.Seq, idx, string(b)); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Registry) RecordPilot(revision int64, uid, digest string) {
	e, err := r.ReleaseState()
	if err == nil && e.Action == "pilot" && e.Revision == revision && e.Tester == uid {
		_, _ = r.db.Exec("INSERT OR IGNORE INTO release_checks VALUES(?,?,?)", revision, uid, digest)
	}
}
func (r *Registry) PilotChecked(revision int64, uid, digest string) bool {
	var n int
	return r.db.QueryRow("SELECT 1 FROM release_checks WHERE revision=? AND tester=? AND digest=?", revision, uid, digest).Scan(&n) == nil
}
