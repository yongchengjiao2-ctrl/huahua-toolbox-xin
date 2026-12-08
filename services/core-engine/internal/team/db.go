package team

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const defaultDBFileName = "huahua_team_v6.db"

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS teams (
		id TEXT PRIMARY KEY,
		owner_user_id TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		invite_code TEXT NOT NULL UNIQUE,
		enabled INTEGER NOT NULL DEFAULT 1,
		max_seats INTEGER NOT NULL DEFAULT 10,
		points_per_yuan INTEGER NOT NULL DEFAULT 100,
		monthly_budget_fen INTEGER NOT NULL DEFAULT 0,
		share_dramas INTEGER NOT NULL DEFAULT 1,
		share_audio INTEGER NOT NULL DEFAULT 1,
		share_skills INTEGER NOT NULL DEFAULT 1,
		share_canvas INTEGER NOT NULL DEFAULT 1,
		share_scripts INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);`,

	`CREATE TABLE IF NOT EXISTS team_members (
		id TEXT PRIMARY KEY,
		team_id TEXT NOT NULL,
		display_name TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'member',
		seat_code TEXT NOT NULL,
		pin_hash TEXT NOT NULL DEFAULT '',
		bound_user_id TEXT NOT NULL DEFAULT '',
		machine_id TEXT NOT NULL DEFAULT '',
		monthly_budget_fen INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL DEFAULT 'active',
		last_active_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
		UNIQUE (team_id, seat_code)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_team_members_team ON team_members(team_id, status);`,
	`CREATE INDEX IF NOT EXISTS idx_team_members_bound_user ON team_members(bound_user_id);`,

	`CREATE TABLE IF NOT EXISTS team_spend_ledger (
		id TEXT PRIMARY KEY,
		team_id TEXT NOT NULL,
		owner_user_id TEXT NOT NULL,
		member_id TEXT NOT NULL,
		member_name TEXT NOT NULL,
		machine_id TEXT NOT NULL DEFAULT '',
		entry_type TEXT NOT NULL,
		tool_id TEXT NOT NULL DEFAULT '',
		tool_name TEXT NOT NULL DEFAULT '',
		scene TEXT NOT NULL DEFAULT '',
		action_desc TEXT NOT NULL DEFAULT '',
		points_micros INTEGER NOT NULL DEFAULT 0,
		amount_fen INTEGER NOT NULL DEFAULT 0,
		balance_after_micros INTEGER NOT NULL DEFAULT 0,
		ref_id TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
		FOREIGN KEY (member_id) REFERENCES team_members(id) ON DELETE RESTRICT
	);`,
	`CREATE INDEX IF NOT EXISTS idx_team_spend_team_time ON team_spend_ledger(team_id, created_at);`,
	`CREATE INDEX IF NOT EXISTS idx_team_spend_team_member_time ON team_spend_ledger(team_id, member_id, created_at);`,
	`CREATE UNIQUE INDEX IF NOT EXISTS idx_team_spend_team_ref ON team_spend_ledger(team_id, ref_id) WHERE ref_id != '';`,

	`CREATE TABLE IF NOT EXISTS team_shared_resources (
		id TEXT PRIMARY KEY,
		team_id TEXT NOT NULL,
		resource_type TEXT NOT NULL,
		resource_id TEXT NOT NULL,
		title TEXT NOT NULL,
		owner_member_id TEXT NOT NULL DEFAULT '',
		owner_member_name TEXT NOT NULL DEFAULT '',
		meta_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL,
		created_at TEXT NOT NULL,
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
		UNIQUE (team_id, resource_type, resource_id)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_team_shared_res_team_type ON team_shared_resources(team_id, resource_type, updated_at);`,

	`CREATE TABLE IF NOT EXISTS team_device_seats (
		team_id TEXT NOT NULL,
		machine_id TEXT NOT NULL,
		member_id TEXT NOT NULL,
		device_label TEXT NOT NULL DEFAULT '',
		last_ip TEXT NOT NULL DEFAULT '',
		last_seen_at TEXT NOT NULL,
		PRIMARY KEY (team_id, machine_id),
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
		FOREIGN KEY (member_id) REFERENCES team_members(id) ON DELETE CASCADE
	);`,

	`CREATE TABLE IF NOT EXISTS team_user_prefs (
		user_id TEXT PRIMARY KEY,
		personal_mode INTEGER NOT NULL DEFAULT 0,
		updated_at TEXT NOT NULL DEFAULT ''
	);`,
}

func resolveDBPath(cfg Config) (string, error) {
	p := strings.TrimSpace(cfg.DBPath)
	if p == "" {
		p = strings.TrimSpace(os.Getenv("HUAHUA_TEAM_DB_PATH"))
	}
	if p == "" {
		dir := strings.TrimSpace(cfg.DataDir)
		if dir == "" {
			dir = "."
		}
		p = filepath.Join(dir, defaultDBFileName)
	}
	parent := filepath.Dir(p)
	if parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", fmt.Errorf("create team db dir: %w", err)
		}
	}
	return p, nil
}

func openTeamDB(dbPath string) (*sql.DB, string, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, "", fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// Single-connection pool prevents SQLITE_BUSY under concurrent Go goroutines while keeping WAL readers fast.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
	}
	for _, stmt := range pragmas {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, "", fmt.Errorf("exec %s: %w", stmt, err)
		}
	}

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		journalMode = "wal"
	}

	for _, ddl := range schemaStatements {
		if _, err := db.Exec(ddl); err != nil {
			_ = db.Close()
			return nil, "", fmt.Errorf("init team schema: %w", err)
		}
	}
	return db, strings.ToLower(strings.TrimSpace(journalMode)), nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func intToBool(v int) bool {
	return v != 0
}
