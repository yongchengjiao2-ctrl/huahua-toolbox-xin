package adminaccess

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Diff is an allowlist. Never store raw request/response bodies or error text.
type Diff struct {
	LedgerID    string `json:"ledgerId,omitempty"`
	Micros      int64  `json:"deltaMicros,omitempty"`
	RefundFen   int64  `json:"refundFen,omitempty"`
	Replay      bool   `json:"replay,omitempty"`
	OrderID     string `json:"orderId,omitempty"`
	ReceivedFen int64  `json:"receivedFen,omitempty"`
	TargetID    string `json:"targetId,omitempty"`
	Before      string `json:"before,omitempty"`
	After       string `json:"after,omitempty"`
	Points      int64  `json:"pointsDelta,omitempty"`
	BonusFen    int64  `json:"bonusFenDelta,omitempty"`
	Month       bool   `json:"monthGranted,omitempty"`
	Redacted    bool   `json:"redacted,omitempty"`
}

type Entry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"occurredAt"`
	Actor  string    `json:"actorId"`
	Role   string    `json:"role"`
	Action string    `json:"action"`
	Reason string    `json:"reason"`
	Status int       `json:"httpStatus"`
	Diff   Diff      `json:"diff"`
}

type Store struct {
	db *sql.DB
	// CutReadOnly 告诉后台界面剪辑云端已锁定。只用于显示，接口各自拒绝。
	CutReadOnly bool
}

func Open(root string) (*Store, error) {
	dir := filepath.Join(root, "admin-access")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "access.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS roles (user_id TEXT PRIMARY KEY,role TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY, entry TEXT NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

type reader interface{ QueryRow(string, ...any) *sql.Row }

func roleFor(db reader, id string) (string, error) {
	var role string
	err := db.QueryRow("SELECT role FROM roles WHERE user_id=?", id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "none", nil
	}
	if err == nil && !contains(rules[Self].roles, role) {
		return "", errors.New("invalid stored role")
	}
	return role, err
}

type writer interface {
	Exec(string, ...any) (sql.Result, error)
}

func record(db writer, e Entry) (int64, error) {
	raw, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	result, err := db.Exec("INSERT INTO audit(entry) VALUES(?)", string(raw))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// Persist the assignment and its audit difference in the same transaction.
func (s *Store) assign(e Entry, id, role string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, err := roleFor(tx, id)
	if err != nil {
		return err
	}
	if role == "none" {
		_, err = tx.Exec("DELETE FROM roles WHERE user_id=?", id)
	} else {
		_, err = tx.Exec("INSERT OR REPLACE INTO roles(user_id,role) VALUES(?,?)", id, role)
	}
	if err != nil {
		return err
	}
	e.Diff = Diff{TargetID: id, Before: old, After: role}
	e.Status = 200
	if _, err = record(tx, e); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) list(page, size int) ([]Entry, int, error) {
	var total int
	if err := s.db.QueryRow("SELECT count(*) FROM audit").Scan(&total); err != nil {
		return nil, 0, err
	}
	items := []Entry{}
	if page-1 > total/size {
		return items, total, nil
	}
	rows, err := s.db.Query("SELECT id,entry FROM audit ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var raw string
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, 0, err
		}
		var e Entry
		if err = json.Unmarshal([]byte(raw), &e); err != nil {
			return nil, 0, err
		}
		e.ID = id
		items = append(items, e)
	}
	return items, total, rows.Err()
}
