package cutgw

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/sfxseed"
	_ "modernc.org/sqlite"
)

type stableBilling interface {
	Billing
	ReserveOnce(user, team, scene, key string, micros int64) (string, int64, error)
}
type sfxOutput struct {
	Name string `json:"name"`
	MIME string `json:"mime"`
	Data string `json:"dataBase64"`
}
type sfxJob struct {
	Usage     sfxUsageSnapshot
	ReceiptID string
	sfxQuote
	Mock                                                 bool
	Reviewer, Evidence                                   string
	ID, User, Team, Hash, Phase, Reservation, ProviderID string
	Input                                                sfxRequest
	Reserved, Due, DurationMs                            int64
	Outputs                                              []sfxOutput
}
type sfxQueue struct {
	life    sync.Mutex
	closed  bool
	cancel  context.CancelFunc
	workers sync.WaitGroup
	mu      sync.Mutex
	once    sync.Once
	db      *sql.DB
	err     error
	active  sync.Map
	slots   chan struct{}
	submit  func(context.Context, sfxseed.Input) (sfxseed.Result, error)
	query   func(context.Context, sfxseed.Input, string) (sfxseed.Result, error)
}

var errUsed = errors.New("quote used")

func (g *Gateway) initQueue() error {
	q := &g.sfx
	q.once.Do(func() {
		q.slots = make(chan struct{}, 4)
		q.db, q.err = sql.Open("sqlite", filepath.Join(filepath.Dir(g.store.path), "sfx.sqlite"))
		if q.err != nil {
			return
		}
		q.db.SetMaxOpenConns(1)
		_, q.err = q.db.Exec(`CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY, quote TEXT UNIQUE NOT NULL, phase TEXT NOT NULL, payload TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS jobs_phase ON jobs(phase);
 CREATE TABLE IF NOT EXISTS sfx_usage(job TEXT PRIMARY KEY, payload TEXT NOT NULL)`)
	})
	return q.err
}
func (g *Gateway) readJob(id string) (*sfxJob, error) {
	if err := g.initQueue(); err != nil {
		return nil, err
	}
	var data, phase string
	if err := g.sfx.db.QueryRow("SELECT payload,phase FROM jobs WHERE id=?", id).Scan(&data, &phase); err != nil {
		return nil, err
	}
	b, e := g.store.open(data)
	var j sfxJob
	if e != nil || !strings.HasPrefix(data, "enc:") || json.Unmarshal([]byte(b), &j) != nil || j.ID != id || j.Phase != phase {
		return nil, errors.New("invalid SFX record")
	}
	return &j, nil
}
func (g *Gateway) insertJob(j *sfxJob) error {
	b, e := json.Marshal(j)
	if e != nil {
		return e
	}
	res, e := g.sfx.db.Exec("INSERT INTO jobs VALUES(?,?,?,?) ON CONFLICT DO NOTHING", j.ID, digest(j.Input.QuoteID), j.Phase, g.store.seal(string(b)))
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errUsed
	}
	return nil
}
func (g *Gateway) move(j *sfxJob, phase string) error {
	old := j.Phase
	j.Phase = phase
	terminal := phase == "ready" || phase == "failed"
	if terminal {
		j.ReceiptID = "sfx:" + j.ID
	}
	if phase == "unknown" {
		j.Usage.Attempted = true
	}
	if phase != "frozen" {
		j.Input.MediaBase64 = ""
		j.Input.Prompt = ""
	}
	b, e := json.Marshal(j)
	if e != nil {
		return e
	}
	tx, e := g.sfx.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	res, e := tx.Exec("UPDATE jobs SET phase=?,payload=? WHERE id=? AND phase=?", phase, g.store.seal(string(b)), j.ID, old)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("SFX state changed")
	}
	if terminal {
		raw, err := j.usageRecord()
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO sfx_usage(job,payload) VALUES(?,?)", j.ID, g.store.seal(string(raw))); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (g *Gateway) freeze(j *sfxJob) error {
	b, ok := g.opt.Billing.(stableBilling)
	if !ok {
		return errors.New("billing unavailable")
	}
	id, m, e := b.ReserveOnce(j.User, j.PayerTeam, "cutgw.sfx."+j.Input.Mode, "cutgw_sfx_"+j.ID, j.Max)
	if errors.Is(e, errChargeDenied) {
		return g.move(j, "denied")
	}
	if e != nil && !errors.Is(e, errPayerChanged) {
		return e
	}
	j.Reservation, j.Reserved = id, m
	if e != nil || m > j.Max || m < 0 {
		return g.move(j, "refund")
	}
	return g.move(j, "frozen")
}
func (g *Gateway) replyJob(w http.ResponseWriter, j *sfxJob) {
	if j.Phase == "denied" {
		writeJSON(w, 402, map[string]any{"jobId": j.ID, "status": "failed", "billingStatus": "denied", "settledMicros": 0, "error": "预占未通过，请检查余额和团队权限"})
		return
	}
	out := map[string]any{"jobId": j.ID, "status": "pending", "billingStatus": j.Phase, "settledMicros": 0, "outputs": []sfxOutput{}}
	if j.ReceiptID != "" {
		out["receiptId"] = j.ReceiptID
		w.Header().Set("X-Huahua-Receipt", j.ReceiptID)
	}
	switch j.Phase {
	case "ready":
		out["status"] = "ready"
		out["outputs"] = j.Outputs
		out["settledMicros"] = j.Due
		out["usageDurationMs"] = j.DurationMs
	case "failed":
		out["status"] = "failed"
		out["error"] = "生成失败，预占已退回"
	case "unknown":
		out["error"] = "供应商结果待核实"
	}
	g.setBalance(w, j.User)
	writeJSON(w, 200, out)
}

// Persist intent before each external action. An ambiguous submit is query-only.
func (g *Gateway) advance(id string) error {
	g.sfx.mu.Lock()
	j, e := g.readJob(id)
	if e == nil && j.Mock && !g.opt.AllowMockSFX && j.Phase != "refund" {
		g.sfx.mu.Unlock()
		return errors.New("mock job disabled")
	}
	if e == nil && j.Phase == "reserve" {
		e = g.freeze(j)
	}
	g.sfx.mu.Unlock()
	if e != nil {
		return e
	}
	if j.Phase == "frozen" || j.Phase == "unknown" || j.Phase == "poll" {
		a := j.Input
		rt, key, err := g.store.Resolve(KindSFX, a.ServiceID)
		if err != nil || key == "" || digest(rt) != j.Version || !g.availableSFX(rt) {
			if j.Phase != "frozen" {
				return errors.New("provider route changed")
			}
			if e = g.move(j, "refund"); e != nil {
				return e
			}
		} else {
			in := sfxseed.Input{BaseURL: rt.BaseURL, APIKey: key, Model: rt.Model, RequestID: id, Mode: a.Mode, Prompt: a.Prompt, MediaBase64: a.MediaBase64, MIME: a.MIME, DurationUs: a.DurationUs, Tracks: a.Tracks, StageVideo: sfxseed.StageVideo}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			var result sfxseed.Result
			if j.Phase == "frozen" {
				if e = g.move(j, "unknown"); e != nil {
					return e
				}
				switch {
				case g.sfx.submit != nil:
					result, e = g.sfx.submit(ctx, in)
				case rt.BaseURL == mockURL:
					result = mockAudio(in)
				default:
					result, e = sfxseed.Submit(ctx, in)
				}
			} else {
				query := g.sfx.query
				if query == nil {
					query = sfxseed.Query
				}
				result, e = query(ctx, in, j.ProviderID)
			}
			if result.JobID != "" {
				j.ProviderID = result.JobID
			}
			if e != nil || (result.Status != "ready" && result.Status != "failed") {
				if j.ProviderID != "" && j.Phase != "poll" {
					return g.move(j, "poll")
				}
				return e
			}
			phase := "refund"
			if result.Status == "ready" && j.accept(result) {
				phase = "settle"
			}
			if e = g.move(j, phase); e != nil {
				return e
			}
		}
	}
	switch j.Phase {
	case "settle":
		if e = g.opt.Billing.Settle(j.Reservation, j.Due); e != nil {
			return e
		}
		return g.move(j, "ready")
	case "refund":
		if e = g.opt.Billing.Refund(j.Reservation, "sfx_failed"); e != nil {
			return e
		}
		return g.move(j, "failed")
	}
	return nil
}

// Close after stopping the HTTP listener. Drain in-flight supplier calls
// before releasing the queue database.
func (g *Gateway) Close() error {
	if g.managedRuntime() {
		defer g.runtime.db.Close()
	}
	q := &g.sfx
	q.life.Lock()
	q.closed = true
	if q.cancel != nil {
		q.cancel()
	}
	q.life.Unlock()
	q.workers.Wait()
	q.once.Do(func() { q.err = sql.ErrConnDone })
	if q.db != nil {
		return q.db.Close()
	}
	return nil
}
func (g *Gateway) schedule(id string) {
	g.sfx.life.Lock()
	defer g.sfx.life.Unlock()
	if g.sfx.closed {
		return
	}
	if _, busy := g.sfx.active.LoadOrStore(id, true); busy {
		return
	}
	select {
	case g.sfx.slots <- struct{}{}:
		g.sfx.workers.Add(1)
		go func() {
			defer g.sfx.workers.Done()
			defer func() { <-g.sfx.slots; g.sfx.active.Delete(id) }()
			_ = g.advance(id)
		}()
	default:
		g.sfx.active.Delete(id)
	}
}
func (g *Gateway) reconcile() {
	rows, e := g.sfx.db.Query("SELECT id FROM jobs WHERE phase IN ('reserve','frozen','poll','refund','settle','unknown') ORDER BY phase='unknown', random()")
	if e != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			g.schedule(id)
		}
	}
}
func (g *Gateway) runQueue(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		g.reconcile()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
