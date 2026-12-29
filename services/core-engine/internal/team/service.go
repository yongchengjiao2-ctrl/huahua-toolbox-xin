package team

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

const tsLayout = "2006-01-02T15:04:05.000Z"

type recentOperator struct {
	info      OperatorInfo
	updatedAt time.Time
}

// Service manages Team Mode configuration, multi-seat membership, SQLite spend ledger,
// financial SQL analytics, and team shared resources.
type Service struct {
	db          *sql.DB
	dbPath      string
	journalMode string
	hmacKey     []byte
	now         func() time.Time

	cacheMu        sync.RWMutex
	boundToOwner   map[string]string
	recentOperator map[string]recentOperator // key: ownerUserID
	personalPrefs  map[string]bool           // key: userID -> personal_mode
}

// NewService opens (or creates) the pure-Go SQLite database and initializes the Team Mode service.
func NewService(cfg Config) (*Service, error) {
	dbPath, err := resolveDBPath(cfg)
	if err != nil {
		return nil, err
	}
	db, jmode, err := openTeamDB(dbPath)
	if err != nil {
		return nil, err
	}
	keyDir := strings.TrimSpace(cfg.DataDir)
	if keyDir == "" {
		keyDir = filepath.Dir(dbPath)
	}
	hmacKey, err := loadOrCreateSeatSecret(keyDir)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	s := &Service{
		db:             db,
		dbPath:         dbPath,
		journalMode:    jmode,
		hmacKey:        hmacKey,
		now:            nowFn,
		boundToOwner:   make(map[string]string),
		recentOperator: make(map[string]recentOperator),
		personalPrefs:  make(map[string]bool),
	}
	s.refreshOwnerCache()
	s.loadPersonalPrefs()
	return s, nil
}

// Close closes the underlying SQLite database cleanly.
func (s *Service) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DatabaseStatus returns live metadata about the SQLite database file and WAL journal mode.
func (s *Service) DatabaseStatus() DatabaseStatus {
	var size int64
	if info, err := os.Stat(s.dbPath); err == nil {
		size = info.Size()
	}
	return DatabaseStatus{
		Engine:      "sqlite3 (modernc pure-go)",
		JournalMode: s.journalMode,
		Path:        s.dbPath,
		FileName:    filepath.Base(s.dbPath),
		SizeBytes:   size,
		Ready:       s != nil && s.db != nil,
	}
}

func (s *Service) nowTS() string {
	return s.now().UTC().Format(tsLayout)
}

func (s *Service) refreshOwnerCache() {
	if s == nil || s.db == nil {
		return
	}
	rows, err := s.db.Query(`
		SELECT tm.bound_user_id, t.owner_user_id
		FROM team_members tm
		INNER JOIN teams t ON t.id = tm.team_id
		WHERE t.enabled = 1 AND tm.status = 'active' AND tm.bound_user_id != ''
	`)
	if err != nil {
		return
	}
	defer rows.Close()

	next := make(map[string]string)
	for rows.Next() {
		var boundUID, ownerUID string
		if scanErr := rows.Scan(&boundUID, &ownerUID); scanErr == nil {
			boundUID = strings.TrimSpace(boundUID)
			ownerUID = strings.TrimSpace(ownerUID)
			if boundUID != "" && ownerUID != "" {
				next[boundUID] = ownerUID
			}
		}
	}
	s.cacheMu.Lock()
	s.boundToOwner = next
	s.cacheMu.Unlock()
}

// ResolveWorkspaceOwner maps a bound teammate userID to the shared team owner's userID so
// studio dramas, cloud audio, skills, canvas rooms, and membership credits resolve seamlessly.
// When the user has switched to Personal Mode, their own personal userID is preserved.
func (s *Service) ResolveWorkspaceOwner(userID string) string {
	uid := strings.TrimSpace(userID)
	if uid == "" || s == nil {
		return uid
	}
	s.cacheMu.RLock()
	if s.personalPrefs[uid] {
		s.cacheMu.RUnlock()
		return uid
	}
	owner, ok := s.boundToOwner[uid]
	s.cacheMu.RUnlock()
	if ok && owner != "" {
		return owner
	}
	return uid
}

func (s *Service) loadPersonalPrefs() {
	if s == nil || s.db == nil {
		return
	}
	rows, err := s.db.Query(`SELECT user_id, personal_mode FROM team_user_prefs`)
	if err != nil {
		return
	}
	defer rows.Close()

	next := make(map[string]bool)
	for rows.Next() {
		var uid string
		var pm int
		if rows.Scan(&uid, &pm) == nil {
			uid = strings.TrimSpace(uid)
			if uid != "" {
				next[uid] = intToBool(pm)
			}
		}
	}
	s.cacheMu.Lock()
	s.personalPrefs = next
	s.cacheMu.Unlock()
}

// SetPersonalMode persists a user's workspace mode preference ("personal" vs "team") in SQLite
// and clears any cached recentOperator when switching into Personal Mode.
func (s *Service) SetPersonalMode(userID string, personal bool) error {
	if s == nil || s.db == nil {
		return nil
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return errors.New("userId 不能为空")
	}
	nowStr := s.nowTS()
	_, err := s.db.Exec(`
		INSERT INTO team_user_prefs (user_id, personal_mode, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			personal_mode = excluded.personal_mode,
			updated_at = excluded.updated_at
	`, uid, boolToInt(personal), nowStr)
	if err != nil {
		return fmt.Errorf("save team_user_prefs: %w", err)
	}

	var boundMemberIDs map[string]bool
	if personal {
		if mRows, qErr := s.db.Query(`SELECT id FROM team_members WHERE bound_user_id = ?`, uid); qErr == nil {
			boundMemberIDs = make(map[string]bool)
			for mRows.Next() {
				var mid string
				if mRows.Scan(&mid) == nil && mid != "" {
					boundMemberIDs[mid] = true
				}
			}
			_ = mRows.Close()
		}
	}

	s.cacheMu.Lock()
	if s.personalPrefs == nil {
		s.personalPrefs = make(map[string]bool)
	}
	s.personalPrefs[uid] = personal
	if personal {
		delete(s.recentOperator, uid)
		for k, rec := range s.recentOperator {
			if rec.info.OwnerUserID == uid || (len(boundMemberIDs) > 0 && boundMemberIDs[rec.info.MemberID]) {
				delete(s.recentOperator, k)
			}
		}
	}
	s.cacheMu.Unlock()
	return nil
}

// IsPersonalMode returns true when userID has explicitly switched into Personal Mode.
func (s *Service) IsPersonalMode(userID string) bool {
	if s == nil {
		return false
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return false
	}
	s.cacheMu.RLock()
	pm := s.personalPrefs[uid]
	s.cacheMu.RUnlock()
	return pm
}

// LeaveTeam unbinds any non-owner teammate seat bound to userID (cleaning team_device_seats and
// deleting zero-ledger auto-joined seats or disabling seats with historical ledger entries),
// and switches the caller into Personal Mode. If the caller is the team owner, their team
// configuration is preserved and they are switched cleanly into Personal Mode.
func (s *Service) LeaveTeam(userID string) error {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return errors.New("userId 不能为空")
	}

	type boundRow struct {
		memberID string
		teamID   string
		role     string
	}
	var boundSeats []boundRow
	rows, err := s.db.Query(`
		SELECT id, team_id, role FROM team_members WHERE bound_user_id = ?
	`, uid)
	if err == nil {
		for rows.Next() {
			var r boundRow
			if rows.Scan(&r.memberID, &r.teamID, &r.role) == nil {
				boundSeats = append(boundSeats, r)
			}
		}
		_ = rows.Close()
	}

	for _, seat := range boundSeats {
		if seat.role == RoleOwner {
			continue
		}
		_, _ = s.db.Exec(`DELETE FROM team_device_seats WHERE team_id = ? AND member_id = ?`, seat.teamID, seat.memberID)
		var ledgerCount int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM team_spend_ledger WHERE team_id = ? AND member_id = ?`, seat.teamID, seat.memberID).Scan(&ledgerCount)
		if ledgerCount > 0 {
			_, _ = s.db.Exec(`
				UPDATE team_members SET bound_user_id = '', machine_id = '', status = 'disabled'
				WHERE team_id = ? AND id = ?
			`, seat.teamID, seat.memberID)
		} else {
			_, _ = s.db.Exec(`DELETE FROM team_members WHERE team_id = ? AND id = ?`, seat.teamID, seat.memberID)
		}
	}

	s.refreshOwnerCache()
	return s.SetPersonalMode(uid, true)
}

// TouchRequestOperator records the latest active seat for an owner account so non-context
// callbacks (such as legacy membership settle hooks) attribute to the exact operating teammate.
func (s *Service) TouchRequestOperator(ownerUserID string, op OperatorInfo) {
	owner := strings.TrimSpace(ownerUserID)
	if owner == "" || op.MemberID == "" {
		return
	}
	s.cacheMu.Lock()
	s.recentOperator[owner] = recentOperator{
		info:      op,
		updatedAt: s.now(),
	}
	s.cacheMu.Unlock()
}

func (s *Service) latestOperatorForOwner(ownerUserID string) (OperatorInfo, bool) {
	s.cacheMu.RLock()
	rec, ok := s.recentOperator[strings.TrimSpace(ownerUserID)]
	s.cacheMu.RUnlock()
	if !ok || rec.info.MemberID == "" {
		return OperatorInfo{}, false
	}
	if s.now().Sub(rec.updatedAt) > 10*time.Minute {
		return OperatorInfo{}, false
	}
	return rec.info, true
}

// =========================================================================
// Team Configuration & Lifecycle
// =========================================================================

// UpsertTeam creates or updates a team attached to ownerUserID, auto-provisioning invite code
// and the owner's S01 seat on first creation.
func (s *Service) UpsertTeam(ownerUserID, ownerDisplayName string, in UpsertTeamInput) (*Team, *TeamMember, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return nil, nil, errors.New("ownerUserId 不能为空")
	}

	existing, err := s.GetTeamByOwner(ownerUserID)
	if err != nil && !errors.Is(err, ErrTeamNotFound) {
		return nil, nil, err
	}

	nowStr := s.nowTS()
	if existing == nil {
		name := "花花创作团队"
		if strings.TrimSpace(ownerDisplayName) != "" {
			name = strings.TrimSpace(ownerDisplayName) + "的团队"
		}
		if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
			name = strings.TrimSpace(*in.Name)
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		maxSeats := 10
		if in.MaxSeats != nil {
			maxSeats = clampSeats(*in.MaxSeats)
		}
		pointsPerYuan := int64(100)
		if in.PointsPerYuan != nil && *in.PointsPerYuan > 0 {
			pointsPerYuan = *in.PointsPerYuan
		}
		monthlyBudgetFen := int64(0)
		if in.MonthlyBudgetFen != nil && *in.MonthlyBudgetFen >= 0 {
			monthlyBudgetFen = *in.MonthlyBudgetFen
		}
		shareDramas := true
		if in.ShareDramas != nil {
			shareDramas = *in.ShareDramas
		}
		shareAudio := true
		if in.ShareAudio != nil {
			shareAudio = *in.ShareAudio
		}
		shareSkills := true
		if in.ShareSkills != nil {
			shareSkills = *in.ShareSkills
		}
		shareCanvas := true
		if in.ShareCanvas != nil {
			shareCanvas = *in.ShareCanvas
		}
		shareScripts := true
		if in.ShareScripts != nil {
			shareScripts = *in.ShareScripts
		}

		teamID := newID("team")
		inviteCode := generateInviteCode()
		ownerMemberID := newID("mem")
		ownerSeatName := strings.TrimSpace(ownerDisplayName)
		if ownerSeatName == "" {
			ownerSeatName = "团队管理员"
		}

		tx, err := s.db.Begin()
		if err != nil {
			return nil, nil, err
		}
		defer func() { _ = tx.Rollback() }()

		_, err = tx.Exec(`
			INSERT INTO teams (
				id, owner_user_id, name, invite_code, enabled, max_seats,
				points_per_yuan, monthly_budget_fen,
				share_dramas, share_audio, share_skills, share_canvas, share_scripts,
				created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, teamID, ownerUserID, name, inviteCode, boolToInt(enabled), maxSeats,
			pointsPerYuan, monthlyBudgetFen,
			boolToInt(shareDramas), boolToInt(shareAudio), boolToInt(shareSkills),
			boolToInt(shareCanvas), boolToInt(shareScripts),
			nowStr, nowStr)
		if err != nil {
			return nil, nil, fmt.Errorf("create team: %w", err)
		}

		normMach := strings.ToUpper(strings.TrimSpace(in.MachineID))
		_, err = tx.Exec(`
			INSERT INTO team_members (
				id, team_id, display_name, role, seat_code, pin_hash, bound_user_id,
				machine_id, monthly_budget_fen, status, last_active_at, created_at
			) VALUES (?, ?, ?, ?, 'S01', '', ?, ?, 0, ?, ?, ?)
		`, ownerMemberID, teamID, ownerSeatName, RoleOwner, ownerUserID, normMach, MemberStatusActive, nowStr, nowStr)
		if err != nil {
			return nil, nil, fmt.Errorf("create owner seat: %w", err)
		}

		if normMach != "" {
			_, _ = tx.Exec(`
				INSERT OR REPLACE INTO team_device_seats (team_id, machine_id, member_id, device_label, last_ip, last_seen_at)
				VALUES (?, ?, ?, ?, ?, ?)
			`, teamID, normMach, ownerMemberID, strings.TrimSpace(in.DeviceLabel), strings.TrimSpace(in.ClientIP), nowStr)
		}

		if err := tx.Commit(); err != nil {
			return nil, nil, err
		}
		s.refreshOwnerCache()

		created, err := s.GetTeamByID(teamID)
		if err != nil {
			return nil, nil, err
		}
		ownerSeat, _ := s.GetMember(teamID, ownerMemberID)
		return created, ownerSeat, nil
	}

	// Update existing team
	t := *existing
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		t.Name = strings.TrimSpace(*in.Name)
	}
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	}
	if in.MaxSeats != nil {
		t.MaxSeats = clampSeats(*in.MaxSeats)
	}
	if in.PointsPerYuan != nil && *in.PointsPerYuan > 0 {
		t.PointsPerYuan = *in.PointsPerYuan
	}
	if in.MonthlyBudgetFen != nil && *in.MonthlyBudgetFen >= 0 {
		t.MonthlyBudgetFen = *in.MonthlyBudgetFen
	}
	if in.ShareDramas != nil {
		t.ShareDramas = *in.ShareDramas
	}
	if in.ShareAudio != nil {
		t.ShareAudio = *in.ShareAudio
	}
	if in.ShareSkills != nil {
		t.ShareSkills = *in.ShareSkills
	}
	if in.ShareCanvas != nil {
		t.ShareCanvas = *in.ShareCanvas
	}
	if in.ShareScripts != nil {
		t.ShareScripts = *in.ShareScripts
	}
	t.UpdatedAt = nowStr

	_, err = s.db.Exec(`
		UPDATE teams SET
			name = ?, enabled = ?, max_seats = ?, points_per_yuan = ?, monthly_budget_fen = ?,
			share_dramas = ?, share_audio = ?, share_skills = ?, share_canvas = ?, share_scripts = ?,
			updated_at = ?
		WHERE id = ?
	`, t.Name, boolToInt(t.Enabled), t.MaxSeats, t.PointsPerYuan, t.MonthlyBudgetFen,
		boolToInt(t.ShareDramas), boolToInt(t.ShareAudio), boolToInt(t.ShareSkills),
		boolToInt(t.ShareCanvas), boolToInt(t.ShareScripts),
		t.UpdatedAt, t.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("update team: %w", err)
	}

	s.refreshOwnerCache()
	ownerSeat, _ := s.getOwnerSeat(t.ID)
	return &t, ownerSeat, nil
}

// RotateInviteCode generates a fresh unique HHT-XXXX-XXXX invite code for the team.
func (s *Service) RotateInviteCode(teamID string) (string, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return "", ErrTeamNotFound
	}
	nowStr := s.nowTS()
	for i := 0; i < 6; i++ {
		code := generateInviteCode()
		res, err := s.db.Exec(`UPDATE teams SET invite_code = ?, updated_at = ? WHERE id = ?`, code, nowStr, teamID)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", ErrTeamNotFound
		}
		return code, nil
	}
	return "", errors.New("生成团队邀请码失败，请重试")
}

// GetTeamByID loads a team by primary key.
func (s *Service) GetTeamByID(teamID string) (*Team, error) {
	row := s.db.QueryRow(`
		SELECT id, owner_user_id, name, invite_code, enabled, max_seats, points_per_yuan,
		       monthly_budget_fen, share_dramas, share_audio, share_skills, share_canvas, share_scripts,
		       created_at, updated_at
		FROM teams WHERE id = ?
	`, strings.TrimSpace(teamID))
	return scanTeamRow(row)
}

// GetTeamByOwner loads a team owned by ownerUserID.
func (s *Service) GetTeamByOwner(ownerUserID string) (*Team, error) {
	row := s.db.QueryRow(`
		SELECT id, owner_user_id, name, invite_code, enabled, max_seats, points_per_yuan,
		       monthly_budget_fen, share_dramas, share_audio, share_skills, share_canvas, share_scripts,
		       created_at, updated_at
		FROM teams WHERE owner_user_id = ?
	`, strings.TrimSpace(ownerUserID))
	return scanTeamRow(row)
}

// ResolveTeamForUser finds either the team owned by userID or an active enabled team
// where userID is a bound member.
func (s *Service) ResolveTeamForUser(userID string) (*Team, bool, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, false, ErrTeamNotFound
	}
	if t, err := s.GetTeamByOwner(uid); err == nil {
		return t, true, nil
	} else if !errors.Is(err, ErrTeamNotFound) {
		return nil, false, err
	}

	row := s.db.QueryRow(`
		SELECT t.id, t.owner_user_id, t.name, t.invite_code, t.enabled, t.max_seats, t.points_per_yuan,
		       t.monthly_budget_fen, t.share_dramas, t.share_audio, t.share_skills, t.share_canvas, t.share_scripts,
		       t.created_at, t.updated_at
		FROM teams t
		INNER JOIN team_members tm ON tm.team_id = t.id
		WHERE tm.bound_user_id = ? AND tm.status = 'active' AND t.enabled = 1
		ORDER BY tm.created_at ASC
		LIMIT 1
	`, uid)
	t, err := scanTeamRow(row)
	if err != nil {
		return nil, false, err
	}
	return t, false, nil
}

func scanTeamRow(row *sql.Row) (*Team, error) {
	var t Team
	var enabled, sDramas, sAudio, sSkills, sCanvas, sScripts int
	err := row.Scan(
		&t.ID, &t.OwnerUserID, &t.Name, &t.InviteCode, &enabled, &t.MaxSeats, &t.PointsPerYuan,
		&t.MonthlyBudgetFen, &sDramas, &sAudio, &sSkills, &sCanvas, &sScripts,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Enabled = intToBool(enabled)
	t.ShareDramas = intToBool(sDramas)
	t.ShareAudio = intToBool(sAudio)
	t.ShareSkills = intToBool(sSkills)
	t.ShareCanvas = intToBool(sCanvas)
	t.ShareScripts = intToBool(sScripts)
	if t.PointsPerYuan <= 0 {
		t.PointsPerYuan = 100
	}
	return &t, nil
}

// =========================================================================
// Multi-Seat Member Management & Device Sharing
// =========================================================================

// ListMembers lists all seats in a team along with each seat's current-month RMB spend.
func (s *Service) ListMembers(teamID string) ([]TeamMember, error) {
	now := s.now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(tsLayout)

	rows, err := s.db.Query(`
		SELECT
			tm.id, tm.team_id, tm.display_name, tm.role, tm.seat_code, tm.pin_hash,
			tm.bound_user_id, tm.machine_id, tm.monthly_budget_fen, tm.status,
			tm.last_active_at, tm.created_at,
			COALESCE(SUM(CASE WHEN l.entry_type = 'spend' AND l.created_at >= ? THEN l.amount_fen ELSE 0 END), 0) AS month_spend_fen
		FROM team_members tm
		LEFT JOIN team_spend_ledger l ON l.team_id = tm.team_id AND l.member_id = tm.id
		WHERE tm.team_id = ?
		GROUP BY tm.id
		ORDER BY CASE tm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, tm.seat_code ASC
	`, monthStart, strings.TrimSpace(teamID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TeamMember, 0, 8)
	for rows.Next() {
		var m TeamMember
		var pinHash string
		if err := rows.Scan(
			&m.ID, &m.TeamID, &m.DisplayName, &m.Role, &m.SeatCode, &pinHash,
			&m.BoundUserID, &m.MachineID, &m.MonthlyBudgetFen, &m.Status,
			&m.LastActiveAt, &m.CreatedAt, &m.MonthSpendFen,
		); err != nil {
			return nil, err
		}
		m.HasPIN = pinHash != ""
		m.MonthSpendYuan = fenToYuan(m.MonthSpendFen)
		out = append(out, m)
	}
	return out, nil
}

// GetMember loads a single seat inside teamID.
func (s *Service) GetMember(teamID, memberID string) (*TeamMember, error) {
	now := s.now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(tsLayout)

	var m TeamMember
	var pinHash string
	err := s.db.QueryRow(`
		SELECT
			tm.id, tm.team_id, tm.display_name, tm.role, tm.seat_code, tm.pin_hash,
			tm.bound_user_id, tm.machine_id, tm.monthly_budget_fen, tm.status,
			tm.last_active_at, tm.created_at,
			COALESCE((
				SELECT SUM(amount_fen) FROM team_spend_ledger
				WHERE team_id = tm.team_id AND member_id = tm.id AND entry_type = 'spend' AND created_at >= ?
			), 0)
		FROM team_members tm
		WHERE tm.team_id = ? AND tm.id = ?
	`, monthStart, strings.TrimSpace(teamID), strings.TrimSpace(memberID)).Scan(
		&m.ID, &m.TeamID, &m.DisplayName, &m.Role, &m.SeatCode, &pinHash,
		&m.BoundUserID, &m.MachineID, &m.MonthlyBudgetFen, &m.Status,
		&m.LastActiveAt, &m.CreatedAt, &m.MonthSpendFen,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	m.HasPIN = pinHash != ""
	m.MonthSpendYuan = fenToYuan(m.MonthSpendFen)
	return &m, nil
}

func (s *Service) getOwnerSeat(teamID string) (*TeamMember, error) {
	var id string
	err := s.db.QueryRow(`
		SELECT id FROM team_members WHERE team_id = ? AND role = 'owner' ORDER BY created_at ASC LIMIT 1
	`, teamID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRow(`
			SELECT id FROM team_members WHERE team_id = ? AND status = 'active' ORDER BY seat_code ASC LIMIT 1
		`, teamID).Scan(&id)
	}
	if err != nil {
		return nil, ErrMemberNotFound
	}
	return s.GetMember(teamID, id)
}

func (s *Service) nextSeatCode(teamID string) string {
	rows, err := s.db.Query(`SELECT seat_code FROM team_members WHERE team_id = ?`, teamID)
	if err != nil {
		return "S02"
	}
	defer rows.Close()
	maxNum := 0
	for rows.Next() {
		var code string
		if rows.Scan(&code) == nil {
			code = strings.ToUpper(strings.TrimSpace(code))
			if strings.HasPrefix(code, "S") {
				if n, err := strconv.Atoi(code[1:]); err == nil && n > maxNum {
					maxNum = n
				}
			}
		}
	}
	return fmt.Sprintf("S%02d", maxNum+1)
}

// AddMember creates a new named team seat with optional salted SHA-256 PIN and monthly budget.
func (s *Service) AddMember(teamID string, in AddMemberInput) (*TeamMember, error) {
	t, err := s.GetTeamByID(teamID)
	if err != nil {
		return nil, err
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		return nil, errors.New("成员名称不能为空")
	}
	if len([]rune(displayName)) > 32 {
		return nil, errors.New("成员名称不能超过 32 个字符")
	}

	var activeCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM team_members WHERE team_id = ? AND status = 'active'`, t.ID).Scan(&activeCount); err != nil {
		return nil, err
	}
	if activeCount >= t.MaxSeats {
		return nil, fmt.Errorf("%w（当前上限 %d 席）", ErrSeatLimitReached, t.MaxSeats)
	}

	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role != RoleAdmin && role != RoleMember {
		role = RoleMember
	}
	var pinHash string
	if pin := strings.TrimSpace(in.PIN); pin != "" {
		if len(pin) < 4 || len(pin) > 8 {
			return nil, errors.New("席位 PIN 码长度需为 4 到 8 位字符")
		}
		pinHash = hashPIN(pin)
	}
	budgetFen := in.MonthlyBudgetFen
	if budgetFen < 0 {
		budgetFen = 0
	}

	memID := newID("mem")
	seatCode := s.nextSeatCode(t.ID)
	nowStr := s.nowTS()
	_, err = s.db.Exec(`
		INSERT INTO team_members (
			id, team_id, display_name, role, seat_code, pin_hash, bound_user_id,
			machine_id, monthly_budget_fen, status, last_active_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?, '', ?)
	`, memID, t.ID, displayName, role, seatCode, pinHash, strings.TrimSpace(in.BoundUserID), budgetFen, MemberStatusActive, nowStr)
	if err != nil {
		return nil, fmt.Errorf("insert team member: %w", err)
	}

	s.refreshOwnerCache()
	return s.GetMember(t.ID, memID)
}

// UpdateMember edits a seat's display name, role, monthly budget, PIN, or active/disabled status.
func (s *Service) UpdateMember(teamID, memberID string, in UpdateMemberInput) (*TeamMember, error) {
	t, err := s.GetTeamByID(teamID)
	if err != nil {
		return nil, err
	}
	var curName, curRole, curPinHash, curStatus string
	var curBudget int64
	err = s.db.QueryRow(`
		SELECT display_name, role, pin_hash, monthly_budget_fen, status
		FROM team_members WHERE team_id = ? AND id = ?
	`, t.ID, strings.TrimSpace(memberID)).Scan(&curName, &curRole, &curPinHash, &curBudget, &curStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrMemberNotFound
	}
	if err != nil {
		return nil, err
	}

	if in.DisplayName != nil {
		dn := strings.TrimSpace(*in.DisplayName)
		if dn == "" {
			return nil, errors.New("成员名称不能为空")
		}
		curName = dn
	}
	if in.Role != nil {
		r := strings.ToLower(strings.TrimSpace(*in.Role))
		if curRole == RoleOwner && r != RoleOwner {
			return nil, errors.New("不能更改团队所有者角色")
		}
		if curRole != RoleOwner && (r == RoleAdmin || r == RoleMember) {
			curRole = r
		}
	}
	if in.MonthlyBudgetFen != nil {
		b := *in.MonthlyBudgetFen
		if b < 0 {
			b = 0
		}
		curBudget = b
	}
	if in.ClearPIN {
		curPinHash = ""
	} else if in.PIN != nil {
		pin := strings.TrimSpace(*in.PIN)
		if pin != "" {
			if len(pin) < 4 || len(pin) > 8 {
				return nil, errors.New("席位 PIN 码长度需为 4 到 8 位字符")
			}
			curPinHash = hashPIN(pin)
		}
	}
	if in.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*in.Status))
		if curRole == RoleOwner && st != MemberStatusActive {
			return nil, errors.New("不能停用团队所有者席位")
		}
		if st == MemberStatusActive || st == MemberStatusDisabled {
			if st == MemberStatusActive && curStatus != MemberStatusActive {
				var activeCount int
				_ = s.db.QueryRow(`SELECT COUNT(*) FROM team_members WHERE team_id = ? AND status = 'active'`, t.ID).Scan(&activeCount)
				if activeCount >= t.MaxSeats {
					return nil, fmt.Errorf("%w（当前上限 %d 席）", ErrSeatLimitReached, t.MaxSeats)
				}
			}
			curStatus = st
		}
	}

	_, err = s.db.Exec(`
		UPDATE team_members
		SET display_name = ?, role = ?, pin_hash = ?, monthly_budget_fen = ?, status = ?
		WHERE team_id = ? AND id = ?
	`, curName, curRole, curPinHash, curBudget, curStatus, t.ID, strings.TrimSpace(memberID))
	if err != nil {
		return nil, err
	}
	if curStatus == MemberStatusDisabled {
		_, _ = s.db.Exec(`DELETE FROM team_device_seats WHERE team_id = ? AND member_id = ?`, t.ID, strings.TrimSpace(memberID))
	}
	s.refreshOwnerCache()
	return s.GetMember(t.ID, memberID)
}

// RemoveOrDisableMember hard-deletes a seat if it has zero ledger entries, or soft-disables it
// to preserve historical financial audit integrity.
func (s *Service) RemoveOrDisableMember(teamID, memberID string) (bool, error) {
	teamID = strings.TrimSpace(teamID)
	memberID = strings.TrimSpace(memberID)
	var role string
	err := s.db.QueryRow(`SELECT role FROM team_members WHERE team_id = ? AND id = ?`, teamID, memberID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrMemberNotFound
	}
	if err != nil {
		return false, err
	}
	if role == RoleOwner {
		return false, errors.New("不能删除或停用团队所有者席位")
	}

	var ledgerCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM team_spend_ledger WHERE team_id = ? AND member_id = ?`, teamID, memberID).Scan(&ledgerCount); err != nil {
		return false, err
	}

	if ledgerCount > 0 {
		_, err = s.db.Exec(`UPDATE team_members SET status = 'disabled' WHERE team_id = ? AND id = ?`, teamID, memberID)
		if err != nil {
			return false, err
		}
		_, _ = s.db.Exec(`DELETE FROM team_device_seats WHERE team_id = ? AND member_id = ?`, teamID, memberID)
		s.refreshOwnerCache()
		return false, nil
	}

	_, err = s.db.Exec(`DELETE FROM team_members WHERE team_id = ? AND id = ?`, teamID, memberID)
	if err != nil {
		return false, err
	}
	s.refreshOwnerCache()
	return true, nil
}

// JoinByInviteCode allows a teammate (either using their own account OR sharing the master login)
// to join an enabled team via invite code and immediately receive a signed seat token.
func (s *Service) JoinByInviteCode(callerUserID, inviteCode, displayName, machineID, deviceLabel, clientIP string) (*Team, *TeamMember, string, error) {
	code := strings.ToUpper(strings.TrimSpace(inviteCode))
	if code == "" {
		return nil, nil, "", ErrInviteNotFound
	}

	row := s.db.QueryRow(`
		SELECT id, owner_user_id, name, invite_code, enabled, max_seats, points_per_yuan,
		       monthly_budget_fen, share_dramas, share_audio, share_skills, share_canvas, share_scripts,
		       created_at, updated_at
		FROM teams WHERE UPPER(invite_code) = ? AND enabled = 1
	`, code)
	t, err := scanTeamRow(row)
	if err != nil {
		if errors.Is(err, ErrTeamNotFound) {
			return nil, nil, "", ErrInviteNotFound
		}
		return nil, nil, "", err
	}

	callerUserID = strings.TrimSpace(callerUserID)
	cleanName := strings.TrimSpace(displayName)
	normMach := strings.ToUpper(strings.TrimSpace(machineID))

	// 1. Check if caller already has a dedicated bound seat in this team (when using separate login).
	var existingMemberID string
	if callerUserID != "" && callerUserID != t.OwnerUserID {
		_ = s.db.QueryRow(`
			SELECT id FROM team_members WHERE team_id = ? AND bound_user_id = ? LIMIT 1
		`, t.ID, callerUserID).Scan(&existingMemberID)
	}

	// 2. If sharing master login and caller specified a displayName, try matching an existing active seat.
	if existingMemberID == "" && callerUserID == t.OwnerUserID && cleanName != "" {
		_ = s.db.QueryRow(`
			SELECT id FROM team_members WHERE team_id = ? AND display_name = ? AND status = 'active' LIMIT 1
		`, t.ID, cleanName).Scan(&existingMemberID)
	}

	var member *TeamMember
	if existingMemberID != "" {
		m, err := s.GetMember(t.ID, existingMemberID)
		if err != nil {
			return nil, nil, "", err
		}
		if m.Status != MemberStatusActive {
			return nil, nil, "", ErrMemberDisabled
		}
		member = m
	} else {
		if cleanName == "" {
			if callerUserID != "" && callerUserID != t.OwnerUserID {
				cleanName = callerUserID
			} else {
				cleanName = "团队成员-" + s.nextSeatCode(t.ID)
			}
		}
		boundUID := ""
		if callerUserID != "" && callerUserID != t.OwnerUserID {
			boundUID = callerUserID
		}
		member, err = s.AddMember(t.ID, AddMemberInput{
			DisplayName: cleanName,
			Role:        RoleMember,
			BoundUserID: boundUID,
		})
		if err != nil {
			return nil, nil, "", err
		}
	}

	if normMach != "" {
		if err := s.bindDeviceSeat(t, member.ID, normMach, deviceLabel, clientIP); err != nil {
			return nil, nil, "", err
		}
	}

	token := s.SignSeatToken(t.ID, member.ID, t.OwnerUserID)
	s.TouchRequestOperator(t.OwnerUserID, OperatorInfo{
		TeamID:      t.ID,
		OwnerUserID: t.OwnerUserID,
		MemberID:    member.ID,
		MemberName:  member.DisplayName,
		SeatCode:    member.SeatCode,
		Role:        member.Role,
		MachineID:   normMach,
		Verified:    true,
	})
	refreshed, _ := s.GetMember(t.ID, member.ID)
	if refreshed != nil {
		member = refreshed
	}
	return t, member, token, nil
}

// SelectSeat switches the caller/device to the target team seat after verifying PIN (if set),
// binds/updates team_device_seats, and returns an HMAC-SHA256 signed seat token.
func (s *Service) SelectSeat(teamID, memberID, pin, machineID, deviceLabel, clientIP string) (*TeamMember, string, error) {
	t, err := s.GetTeamByID(teamID)
	if err != nil {
		return nil, "", err
	}
	if !t.Enabled {
		return nil, "", ErrTeamDisabled
	}

	var pinHash, status string
	err = s.db.QueryRow(`
		SELECT pin_hash, status FROM team_members WHERE team_id = ? AND id = ?
	`, t.ID, strings.TrimSpace(memberID)).Scan(&pinHash, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrMemberNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if status != MemberStatusActive {
		return nil, "", ErrMemberDisabled
	}
	if pinHash != "" && !verifyPIN(strings.TrimSpace(pin), pinHash) {
		return nil, "", ErrInvalidPIN
	}

	normMach := strings.ToUpper(strings.TrimSpace(machineID))
	nowStr := s.nowTS()
	if normMach != "" {
		if err := s.bindDeviceSeat(t, strings.TrimSpace(memberID), normMach, deviceLabel, clientIP); err != nil {
			return nil, "", err
		}
	} else {
		_, _ = s.db.Exec(`UPDATE team_members SET last_active_at = ? WHERE id = ?`, nowStr, strings.TrimSpace(memberID))
	}

	member, err := s.GetMember(t.ID, memberID)
	if err != nil {
		return nil, "", err
	}
	token := s.SignSeatToken(t.ID, member.ID, t.OwnerUserID)
	s.TouchRequestOperator(t.OwnerUserID, OperatorInfo{
		TeamID:      t.ID,
		OwnerUserID: t.OwnerUserID,
		MemberID:    member.ID,
		MemberName:  member.DisplayName,
		SeatCode:    member.SeatCode,
		Role:        member.Role,
		MachineID:   normMach,
		Verified:    true,
	})
	return member, token, nil
}

func (s *Service) bindDeviceSeat(t *Team, memberID, normMach, deviceLabel, clientIP string) error {
	nowStr := s.nowTS()
	var existingMember string
	err := s.db.QueryRow(`SELECT member_id FROM team_device_seats WHERE team_id = ? AND machine_id = ?`, t.ID, normMach).Scan(&existingMember)
	if errors.Is(err, sql.ErrNoRows) {
		var devCount int
		if cErr := s.db.QueryRow(`SELECT COUNT(*) FROM team_device_seats WHERE team_id = ?`, t.ID).Scan(&devCount); cErr != nil {
			return cErr
		}
		if devCount >= t.MaxSeats {
			return fmt.Errorf("%w（当前设备数上限 %d 台）", ErrSeatLimitReached, t.MaxSeats)
		}
	} else if err != nil {
		return err
	}

	_, err = s.db.Exec(`
		INSERT INTO team_device_seats (team_id, machine_id, member_id, device_label, last_ip, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(team_id, machine_id) DO UPDATE SET
			member_id = excluded.member_id,
			device_label = CASE WHEN excluded.device_label != '' THEN excluded.device_label ELSE team_device_seats.device_label END,
			last_ip = CASE WHEN excluded.last_ip != '' THEN excluded.last_ip ELSE team_device_seats.last_ip END,
			last_seen_at = excluded.last_seen_at
	`, t.ID, normMach, memberID, strings.TrimSpace(deviceLabel), strings.TrimSpace(clientIP), nowStr)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`UPDATE team_members SET machine_id = ?, last_active_at = ? WHERE id = ?`, normMach, nowStr, memberID)
	return nil
}

// ListDeviceSeats returns all active machines bound to the team.
func (s *Service) ListDeviceSeats(teamID string) ([]DeviceSeat, error) {
	rows, err := s.db.Query(`
		SELECT d.team_id, d.machine_id, d.member_id, COALESCE(tm.display_name, ''), COALESCE(tm.seat_code, ''),
		       d.device_label, d.last_ip, d.last_seen_at
		FROM team_device_seats d
		LEFT JOIN team_members tm ON tm.id = d.member_id
		WHERE d.team_id = ?
		ORDER BY d.last_seen_at DESC
	`, strings.TrimSpace(teamID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DeviceSeat, 0, 8)
	for rows.Next() {
		var d DeviceSeat
		if err := rows.Scan(&d.TeamID, &d.MachineID, &d.MemberID, &d.MemberName, &d.SeatCode, &d.DeviceLabel, &d.LastIP, &d.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// CanShareAccountMachine authorizes multi-device login for a shared Huahua account when Team Mode
// is enabled and active bound devices are within max_seats. Wired into licensing.Engine.SetMultiSeatChecker.
func (s *Service) CanShareAccountMachine(ownerUserID, machineID string) bool {
	normMach := strings.ToUpper(strings.TrimSpace(machineID))
	if normMach == "" || strings.TrimSpace(ownerUserID) == "" {
		return false
	}
	t, _, err := s.ResolveTeamForUser(ownerUserID)
	if err != nil || t == nil || !t.Enabled {
		return false
	}

	nowStr := s.nowTS()
	var existingMember string
	err = s.db.QueryRow(`SELECT member_id FROM team_device_seats WHERE team_id = ? AND machine_id = ?`, t.ID, normMach).Scan(&existingMember)
	if err == nil {
		_, _ = s.db.Exec(`UPDATE team_device_seats SET last_seen_at = ? WHERE team_id = ? AND machine_id = ?`, nowStr, t.ID, normMach)
		return true
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false
	}

	var devCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM team_device_seats WHERE team_id = ?`, t.ID).Scan(&devCount); err != nil {
		return false
	}
	if devCount >= t.MaxSeats {
		return false
	}

	ownerSeat, err := s.getOwnerSeat(t.ID)
	if err != nil || ownerSeat == nil {
		return false
	}
	_, err = s.db.Exec(`
		INSERT OR IGNORE INTO team_device_seats (team_id, machine_id, member_id, device_label, last_ip, last_seen_at)
		VALUES (?, ?, ?, '', '', ?)
	`, t.ID, normMach, ownerSeat.ID, nowStr)
	return err == nil
}

// =========================================================================
// Seat Token Signing & Request Operator Resolution
// =========================================================================

// SignSeatToken issues an HMAC-SHA256 signed token proving the caller selected memberID in teamID.
func (s *Service) SignSeatToken(teamID, memberID, ownerUserID string) string {
	payload := fmt.Sprintf("%s|%s|%s|%d", teamID, memberID, ownerUserID, s.now().Unix())
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, s.hmacKey)
	_, _ = mac.Write([]byte(encoded))
	sig := hex.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig
}

// VerifySeatToken checks constant-time HMAC integrity and matches teamID & memberID.
func (s *Service) VerifySeatToken(token, expectedTeamID, expectedMemberID string) bool {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return false
	}
	encoded, sigHex := parts[0], parts[1]
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.hmacKey)
	_, _ = mac.Write([]byte(encoded))
	if !hmac.Equal(mac.Sum(nil), sigBytes) {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	fields := strings.Split(string(raw), "|")
	if len(fields) < 3 {
		return false
	}
	return fields[0] == expectedTeamID && fields[1] == expectedMemberID
}

// ResolveRequestOperator resolves which active team member seat is performing the current request.
func (s *Service) ResolveRequestOperator(t *Team, callerUserID, headerMemberID, headerSeatToken, machineID string) OperatorInfo {
	if t == nil {
		return OperatorInfo{}
	}
	normMach := strings.ToUpper(strings.TrimSpace(machineID))
	headerMemberID = strings.TrimSpace(headerMemberID)
	headerSeatToken = strings.TrimSpace(headerSeatToken)

	// 1. Explicit seat header verified with HMAC seat token (prevents forging another teammate's seat).
	if headerMemberID != "" && s.VerifySeatToken(headerSeatToken, t.ID, headerMemberID) {
		if m, err := s.GetMember(t.ID, headerMemberID); err == nil && m.Status == MemberStatusActive {
			return OperatorInfo{
				TeamID:      t.ID,
				OwnerUserID: t.OwnerUserID,
				MemberID:    m.ID,
				MemberName:  m.DisplayName,
				SeatCode:    m.SeatCode,
				Role:        m.Role,
				MachineID:   normMach,
				Verified:    true,
			}
		}
	}

	// 2. Teammate authenticated with their own bound Huahua account.
	if callerUserID != "" && callerUserID != t.OwnerUserID {
		var memID string
		if err := s.db.QueryRow(`
			SELECT id FROM team_members WHERE team_id = ? AND bound_user_id = ? AND status = 'active' LIMIT 1
		`, t.ID, callerUserID).Scan(&memID); err == nil && memID != "" {
			if m, err := s.GetMember(t.ID, memID); err == nil {
				return OperatorInfo{
					TeamID:      t.ID,
					OwnerUserID: t.OwnerUserID,
					MemberID:    m.ID,
					MemberName:  m.DisplayName,
					SeatCode:    m.SeatCode,
					Role:        m.Role,
					MachineID:   normMach,
					Verified:    true,
				}
			}
		}
	}

	// 3. Bound device seat mapping in team_device_seats.
	if normMach != "" {
		var memID string
		if err := s.db.QueryRow(`
			SELECT d.member_id FROM team_device_seats d
			INNER JOIN team_members tm ON tm.id = d.member_id
			WHERE d.team_id = ? AND d.machine_id = ? AND tm.status = 'active'
		`, t.ID, normMach).Scan(&memID); err == nil && memID != "" {
			if m, err := s.GetMember(t.ID, memID); err == nil {
				return OperatorInfo{
					TeamID:      t.ID,
					OwnerUserID: t.OwnerUserID,
					MemberID:    m.ID,
					MemberName:  m.DisplayName,
					SeatCode:    m.SeatCode,
					Role:        m.Role,
					MachineID:   normMach,
					Verified:    false,
				}
			}
		}
	}

	// 4. Fallback to owner seat so attribution is always populated.
	if ownerSeat, err := s.getOwnerSeat(t.ID); err == nil && ownerSeat != nil {
		return OperatorInfo{
			TeamID:      t.ID,
			OwnerUserID: t.OwnerUserID,
			MemberID:    ownerSeat.ID,
			MemberName:  ownerSeat.DisplayName,
			SeatCode:    ownerSeat.SeatCode,
			Role:        ownerSeat.Role,
			MachineID:   normMach,
			Verified:    false,
		}
	}
	return OperatorInfo{TeamID: t.ID, OwnerUserID: t.OwnerUserID, MachineID: normMach}
}

// =========================================================================
// Real RMB Expense Attribution & Idempotent Ledger Recording
// =========================================================================

// RecordExpense writes a spend/topup/refund/adjust record to SQLite `team_spend_ledger`,
// converting pointsMicros -> RMB fen via team.PointsPerYuan when explicit amountFen is not given,
// and enforcing 100% idempotency on (team_id, ref_id).
func (s *Service) RecordExpense(ctx context.Context, in RecordExpenseInput) (*SpendLedgerEntry, bool, error) {
	var t *Team
	var err error
	if strings.TrimSpace(in.TeamID) != "" {
		t, err = s.GetTeamByID(in.TeamID)
	} else if strings.TrimSpace(in.OwnerUserID) != "" {
		t, _, err = s.ResolveTeamForUser(in.OwnerUserID)
	} else if op, ok := OperatorFromContext(ctx); ok && op.TeamID != "" {
		t, err = s.GetTeamByID(op.TeamID)
	} else {
		return nil, false, ErrTeamNotFound
	}
	if err != nil {
		return nil, false, err
	}

	refID := strings.TrimSpace(in.RefID)
	if refID != "" {
		if existing, found := s.findLedgerByRef(t.ID, refID); found {
			return existing, true, nil
		}
	}

	// Resolve operating member seat.
	member, machineID, err := s.resolveExpenseMember(ctx, t, in.MemberID, in.MachineID)
	if err != nil {
		return nil, false, err
	}

	entryType := strings.ToLower(strings.TrimSpace(in.EntryType))
	switch entryType {
	case EntryTypeSpend, EntryTypeTopup, EntryTypeRefund, EntryTypeAdjust:
	default:
		entryType = EntryTypeSpend
	}

	pointsMicros := in.PointsMicros
	if pointsMicros == 0 && in.Points > 0 {
		pointsMicros = int64(math.Round(in.Points * float64(membership.MicrocreditScale)))
	}
	amountFen := in.AmountFen
	if amountFen == 0 && in.AmountYuan > 0 {
		amountFen = int64(math.Round(in.AmountYuan * 100.0))
	}
	if amountFen == 0 && pointsMicros > 0 {
		amountFen = PointsMicrosToFen(pointsMicros, t.PointsPerYuan)
	}
	if pointsMicros == 0 && amountFen > 0 && t.PointsPerYuan > 0 {
		// Derive approximate points display from RMB fen when manually recording pure RMB costs.
		pointsMicros = int64(math.Round(float64(amountFen) * float64(t.PointsPerYuan) * float64(membership.MicrocreditScale) / 100.0))
	}
	if amountFen == 0 && pointsMicros == 0 {
		return nil, false, errors.New("消费金额或积分必须大于 0")
	}

	toolID, toolName := resolveToolInfo(in.ToolID, in.ToolName, in.Scene)
	actionDesc := strings.TrimSpace(in.ActionDesc)
	if actionDesc == "" {
		actionDesc = fmt.Sprintf("%s（¥%.2f）", toolName, fenToYuan(amountFen))
	}
	createdAt := in.CreatedAt
	if createdAt.IsZero() {
		createdAt = s.now()
	}
	createdTS := createdAt.UTC().Format(tsLayout)
	id := newID("tled")

	_, err = s.db.Exec(`
		INSERT INTO team_spend_ledger (
			id, team_id, owner_user_id, member_id, member_name, machine_id,
			entry_type, tool_id, tool_name, scene, action_desc,
			points_micros, amount_fen, balance_after_micros, ref_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, t.ID, t.OwnerUserID, member.ID, member.DisplayName, machineID,
		entryType, toolID, toolName, strings.TrimSpace(in.Scene), actionDesc,
		pointsMicros, amountFen, in.BalanceAfterMicros, refID, createdTS)
	if err != nil {
		// Handle concurrent idempotent race cleanly.
		if refID != "" {
			if existing, found := s.findLedgerByRef(t.ID, refID); found {
				return existing, true, nil
			}
		}
		return nil, false, fmt.Errorf("insert team_spend_ledger: %w", err)
	}

	_, _ = s.db.Exec(`UPDATE team_members SET last_active_at = ? WHERE id = ?`, createdTS, member.ID)

	return &SpendLedgerEntry{
		ID:                 id,
		TeamID:             t.ID,
		OwnerUserID:        t.OwnerUserID,
		MemberID:           member.ID,
		MemberName:         member.DisplayName,
		SeatCode:           member.SeatCode,
		MachineID:          machineID,
		EntryType:          entryType,
		ToolID:             toolID,
		ToolName:           toolName,
		Scene:              strings.TrimSpace(in.Scene),
		ActionDesc:         actionDesc,
		PointsMicros:       pointsMicros,
		Points:             microsToPoints(pointsMicros),
		AmountFen:          amountFen,
		AmountYuan:         fenToYuan(amountFen),
		BalanceAfterMicros: in.BalanceAfterMicros,
		RefID:              refID,
		CreatedAt:          createdTS,
	}, false, nil
}

func (s *Service) resolveExpenseMember(ctx context.Context, t *Team, explicitMemberID, explicitMachineID string) (*TeamMember, string, error) {
	mach := strings.ToUpper(strings.TrimSpace(explicitMachineID))

	if mid := strings.TrimSpace(explicitMemberID); mid != "" {
		if m, err := s.GetMember(t.ID, mid); err == nil {
			if mach == "" {
				mach = m.MachineID
			}
			return m, mach, nil
		}
	}
	if op, ok := OperatorFromContext(ctx); ok && op.TeamID == t.ID && op.MemberID != "" {
		if m, err := s.GetMember(t.ID, op.MemberID); err == nil {
			if mach == "" {
				mach = op.MachineID
			}
			return m, mach, nil
		}
	}
	if mach != "" {
		var memID string
		if err := s.db.QueryRow(`SELECT member_id FROM team_device_seats WHERE team_id = ? AND machine_id = ?`, t.ID, mach).Scan(&memID); err == nil && memID != "" {
			if m, err := s.GetMember(t.ID, memID); err == nil {
				return m, mach, nil
			}
		}
	}
	if op, ok := s.latestOperatorForOwner(t.OwnerUserID); ok && op.TeamID == t.ID && op.MemberID != "" {
		if m, err := s.GetMember(t.ID, op.MemberID); err == nil {
			if mach == "" {
				mach = op.MachineID
			}
			return m, mach, nil
		}
	}
	ownerSeat, err := s.getOwnerSeat(t.ID)
	if err != nil {
		return nil, mach, err
	}
	return ownerSeat, mach, nil
}

func (s *Service) findLedgerByRef(teamID, refID string) (*SpendLedgerEntry, bool) {
	var e SpendLedgerEntry
	err := s.db.QueryRow(`
		SELECT l.id, l.team_id, l.owner_user_id, l.member_id, l.member_name, COALESCE(tm.seat_code, ''),
		       l.machine_id, l.entry_type, l.tool_id, `+ledgerToolNameSQL+`, l.scene, `+ledgerActionSQL+`,
		       l.points_micros, l.amount_fen, l.balance_after_micros, l.ref_id, l.created_at
		FROM team_spend_ledger l
		LEFT JOIN team_members tm ON tm.id = l.member_id
		WHERE l.team_id = ? AND l.ref_id = ?
	`, teamID, refID).Scan(
		&e.ID, &e.TeamID, &e.OwnerUserID, &e.MemberID, &e.MemberName, &e.SeatCode,
		&e.MachineID, &e.EntryType, &e.ToolID, &e.ToolName, &e.Scene, &e.ActionDesc,
		&e.PointsMicros, &e.AmountFen, &e.BalanceAfterMicros, &e.RefID, &e.CreatedAt,
	)
	if err != nil {
		return nil, false
	}
	e.Points = microsToPoints(e.PointsMicros)
	e.AmountYuan = fenToYuan(e.AmountFen)
	return &e, true
}

// ObserveMembershipEvent implements membership.SpendObserver to mirror settled/refunded/topup
// membership wallet mutations into the active team's SQLite ledger.
func (s *Service) ObserveMembershipEvent(ev membership.SpendEvent) {
	if s == nil || strings.TrimSpace(ev.UserID) == "" {
		return
	}
	ctx := ev.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasOp := OperatorFromContext(ctx); !hasOp && s.IsPersonalMode(ev.UserID) {
		return
	}
	t, _, err := s.ResolveTeamForUser(ev.UserID)
	if err != nil || t == nil || !t.Enabled {
		return
	}
	_, _, _ = s.RecordExpense(ctx, RecordExpenseInput{
		TeamID:             t.ID,
		OwnerUserID:        t.OwnerUserID,
		EntryType:          ev.EventType,
		Scene:              ev.Scene,
		ActionDesc:         ev.Note,
		PointsMicros:       ev.PointsMicros,
		AmountFen:          ev.AmountFen,
		BalanceAfterMicros: ev.BalanceAfterMicros,
		RefID:              ev.ReferenceID,
		CreatedAt:          ev.OccurredAt,
	})
}

// ObserveYingceUsage implements yingce.UsageObserver so Yingce Infinite Canvas AI generations
// attribute exact RMB spend to the operating team member even when preview mode is active.
func (s *Service) ObserveYingceUsage(r *http.Request, userID, action, model, taskID string, usedUnits int64) {
	if s == nil {
		return
	}
	var ctx context.Context
	var machineID string
	if r != nil {
		if strings.EqualFold(strings.TrimSpace(r.Header.Get(HeaderWorkspaceMode)), "personal") {
			return
		}
		ctx = r.Context()
		machineID = strings.TrimSpace(r.Header.Get(HeaderMachineID))
	} else {
		ctx = context.Background()
	}

	var t *Team
	if op, ok := OperatorFromContext(ctx); ok && op.TeamID != "" {
		t, _ = s.GetTeamByID(op.TeamID)
	} else if s.IsPersonalMode(userID) {
		return
	}
	if t == nil && strings.TrimSpace(userID) != "" {
		t, _, _ = s.ResolveTeamForUser(userID)
	}
	if t == nil || !t.Enabled {
		return
	}

	units := usedUnits
	if units <= 0 {
		switch strings.ToLower(strings.TrimSpace(action)) {
		case "video_gen":
			units = 25
		case "image_gen":
			units = 6
		case "storyboard":
			units = 8
		case "llm_chat":
			units = 2
		default:
			return
		}
	}

	desc := fmt.Sprintf("花花画布 [%s]", defaultNonEmpty(action, "canvas_ai"))
	if strings.TrimSpace(model) != "" {
		desc += " · 模型 " + strings.TrimSpace(model)
	}
	refID := ""
	if strings.TrimSpace(taskID) != "" {
		refID = "yingce_" + strings.TrimSpace(taskID)
	}

	_, _, _ = s.RecordExpense(ctx, RecordExpenseInput{
		TeamID:       t.ID,
		OwnerUserID:  t.OwnerUserID,
		MachineID:    machineID,
		EntryType:    EntryTypeSpend,
		ToolID:       "yingce-collab-canvas",
		ToolName:     "花花画布",
		Scene:        defaultNonEmpty(action, "canvas_ai_gen"),
		ActionDesc:   desc,
		PointsMicros: units * membership.MicrocreditScale,
		RefID:        refID,
	})
}

// =========================================================================
// SQL Analytics, Financial Summary, Paginated Ledger & CSV Export
// =========================================================================

// GetExpenseSummary runs real SQLite GROUP BY queries across team_spend_ledger to produce
// team totals, per-member RMB breakdown + budget flags, per-tool breakdown, and daily trend.
func (s *Service) GetExpenseSummary(teamID, rangeKey, fromStr, toStr string) (*ExpenseSummary, error) {
	t, err := s.GetTeamByID(teamID)
	if err != nil {
		return nil, err
	}

	normRange, startTS, endTS := s.resolveTimeRange(rangeKey, fromStr, toStr)
	timeCond, timeArgs := buildTimeClause("l.created_at", startTS, endTS)
	bareCond, bareArgs := buildTimeClause("created_at", startTS, endTS)

	summary := &ExpenseSummary{
		TeamID:           t.ID,
		Range:            normRange,
		From:             startTS,
		To:               endTS,
		PointsPerYuan:    t.PointsPerYuan,
		MonthlyBudgetFen: t.MonthlyBudgetFen,
		Members:          make([]MemberSpendSummary, 0, 8),
		Tools:            make([]ToolSpendSummary, 0, 8),
		DailyTrend:       make([]DailySpendPoint, 0, 14),
	}

	// 1. Overall totals
	var totalSpendMicros int64
	totalsQuery := `
		SELECT
			COALESCE(SUM(CASE WHEN entry_type = 'spend' THEN amount_fen ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN entry_type = 'spend' THEN points_micros ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN entry_type = 'topup' THEN amount_fen ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN entry_type = 'refund' THEN amount_fen ELSE 0 END), 0),
			COUNT(*),
			COUNT(DISTINCT CASE WHEN entry_type = 'spend' THEN member_id END)
		FROM team_spend_ledger
		WHERE team_id = ?` + bareCond
	if err := s.db.QueryRow(totalsQuery, append([]any{t.ID}, bareArgs...)...).Scan(
		&summary.TotalSpendFen,
		&totalSpendMicros,
		&summary.TotalTopupFen,
		&summary.TotalRefundFen,
		&summary.TxCount,
		&summary.ActiveMemberCount,
	); err != nil {
		return nil, err
	}

	summary.TotalSpendYuan = fenToYuan(summary.TotalSpendFen)
	summary.TotalSpendPoints = microsToPoints(totalSpendMicros)
	summary.TotalTopupYuan = fenToYuan(summary.TotalTopupFen)
	summary.TotalRefundYuan = fenToYuan(summary.TotalRefundFen)
	summary.NetSpendFen = summary.TotalSpendFen - summary.TotalRefundFen
	summary.NetSpendYuan = fenToYuan(summary.NetSpendFen)
	if summary.MonthlyBudgetFen > 0 {
		summary.BudgetUsedPct = round2(float64(summary.TotalSpendFen) * 100.0 / float64(summary.MonthlyBudgetFen))
		summary.OverBudget = summary.TotalSpendFen > summary.MonthlyBudgetFen
	}

	// 2. Top tool per member
	topToolByMember := make(map[string]string)
	topToolQuery := `
		SELECT member_id, ` + ledgerToolNameSQL + ` AS shown_tool, COALESCE(SUM(amount_fen), 0) AS s
		FROM team_spend_ledger
		WHERE team_id = ? AND entry_type = 'spend'` + bareCond + `
		GROUP BY member_id, shown_tool
		ORDER BY member_id ASC, s DESC, COUNT(*) DESC
	`
	if rows, qErr := s.db.Query(topToolQuery, append([]any{t.ID}, bareArgs...)...); qErr == nil {
		for rows.Next() {
			var mid, tname string
			var sfen int64
			if rows.Scan(&mid, &tname, &sfen) == nil {
				if _, exists := topToolByMember[mid]; !exists && tname != "" {
					topToolByMember[mid] = tname
				}
			}
		}
		rows.Close()
	}

	// 3. Per-member breakdown (LEFT JOIN so all team seats show up, sorted by spend DESC)
	memberQuery := `
		SELECT
			tm.id, tm.display_name, tm.role, tm.seat_code, tm.status, tm.monthly_budget_fen,
			COALESCE(SUM(CASE WHEN l.entry_type = 'spend' THEN l.amount_fen ELSE 0 END), 0) AS spend_fen,
			COALESCE(SUM(CASE WHEN l.entry_type = 'spend' THEN l.points_micros ELSE 0 END), 0) AS spend_micros,
			COALESCE(SUM(CASE WHEN l.entry_type = 'topup' THEN l.amount_fen ELSE 0 END), 0) AS topup_fen,
			COALESCE(SUM(CASE WHEN l.entry_type = 'refund' THEN l.amount_fen ELSE 0 END), 0) AS refund_fen,
			COUNT(CASE WHEN l.entry_type = 'spend' THEN 1 END) AS tx_count,
			COALESCE(MAX(CASE WHEN l.entry_type = 'spend' THEN l.created_at END), '') AS last_spend_at
		FROM team_members tm
		LEFT JOIN team_spend_ledger l
			ON l.team_id = tm.team_id AND l.member_id = tm.id` + timeCond + `
		WHERE tm.team_id = ?
		GROUP BY tm.id
		ORDER BY spend_fen DESC, tm.seat_code ASC
	`
	memberArgs := make([]any, 0, len(timeArgs)+1)
	memberArgs = append(memberArgs, timeArgs...)
	memberArgs = append(memberArgs, t.ID)
	mRows, err := s.db.Query(memberQuery, memberArgs...)
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var ms MemberSpendSummary
		var spendMicros int64
		if err := mRows.Scan(
			&ms.MemberID, &ms.DisplayName, &ms.Role, &ms.SeatCode, &ms.Status, &ms.MonthlyBudgetFen,
			&ms.SpendFen, &spendMicros, &ms.TopupFen, &ms.RefundFen, &ms.TxCount, &ms.LastSpendAt,
		); err != nil {
			mRows.Close()
			return nil, err
		}
		ms.SpendYuan = fenToYuan(ms.SpendFen)
		ms.SpendPoints = microsToPoints(spendMicros)
		if summary.TotalSpendFen > 0 {
			ms.SharePct = round2(float64(ms.SpendFen) * 100.0 / float64(summary.TotalSpendFen))
		}
		if ms.MonthlyBudgetFen > 0 {
			ms.BudgetUsedPct = round2(float64(ms.SpendFen) * 100.0 / float64(ms.MonthlyBudgetFen))
			ms.OverBudget = ms.SpendFen > ms.MonthlyBudgetFen
		}
		ms.TopTool = topToolByMember[ms.MemberID]
		summary.Members = append(summary.Members, ms)
	}
	mRows.Close()

	// 4. Per-tool breakdown
	toolQuery := `
		SELECT tool_id, ` + ledgerToolNameSQL + ` AS shown_tool,
			COALESCE(SUM(amount_fen), 0) AS spend_fen,
			COALESCE(SUM(points_micros), 0) AS spend_micros,
			COUNT(*) AS tx_count
		FROM team_spend_ledger
		WHERE team_id = ? AND entry_type = 'spend'` + bareCond + `
		GROUP BY tool_id, shown_tool
		ORDER BY spend_fen DESC, tx_count DESC
	`
	tRows, err := s.db.Query(toolQuery, append([]any{t.ID}, bareArgs...)...)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var ts ToolSpendSummary
		var spendMicros int64
		if err := tRows.Scan(&ts.ToolID, &ts.ToolName, &ts.SpendFen, &spendMicros, &ts.TxCount); err != nil {
			tRows.Close()
			return nil, err
		}
		ts.SpendYuan = fenToYuan(ts.SpendFen)
		ts.SpendPoints = microsToPoints(spendMicros)
		if summary.TotalSpendFen > 0 {
			ts.SharePct = round2(float64(ts.SpendFen) * 100.0 / float64(summary.TotalSpendFen))
		}
		summary.Tools = append(summary.Tools, ts)
	}
	tRows.Close()

	// 5. Daily trend curve
	dailyQuery := `
		SELECT substr(created_at, 1, 10) AS day,
			COALESCE(SUM(CASE WHEN entry_type = 'spend' THEN amount_fen ELSE 0 END), 0) AS spend_fen,
			COALESCE(SUM(CASE WHEN entry_type = 'topup' THEN amount_fen ELSE 0 END), 0) AS topup_fen,
			COALESCE(SUM(CASE WHEN entry_type = 'refund' THEN amount_fen ELSE 0 END), 0) AS refund_fen,
			COUNT(CASE WHEN entry_type = 'spend' THEN 1 END) AS tx_count
		FROM team_spend_ledger
		WHERE team_id = ?` + bareCond + `
		GROUP BY substr(created_at, 1, 10)
		ORDER BY day ASC
	`
	dRows, err := s.db.Query(dailyQuery, append([]any{t.ID}, bareArgs...)...)
	if err != nil {
		return nil, err
	}
	for dRows.Next() {
		var dp DailySpendPoint
		if err := dRows.Scan(&dp.Date, &dp.SpendFen, &dp.TopupFen, &dp.RefundFen, &dp.TxCount); err != nil {
			dRows.Close()
			return nil, err
		}
		dp.SpendYuan = fenToYuan(dp.SpendFen)
		summary.DailyTrend = append(summary.DailyTrend, dp)
	}
	dRows.Close()

	return summary, nil
}

// ListLedger executes a filtered, paginated SQL query over `team_spend_ledger`.
func (s *Service) ListLedger(teamID string, f LedgerFilter) ([]SpendLedgerEntry, int64, error) {
	where, args := buildLedgerWhere(teamID, f)

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM team_spend_ledger l WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	q := `
		SELECT l.id, l.team_id, l.owner_user_id, l.member_id, l.member_name, COALESCE(tm.seat_code, ''),
		       l.machine_id, l.entry_type, l.tool_id, ` + ledgerToolNameSQL + `, l.scene, ` + ledgerActionSQL + `,
		       l.points_micros, l.amount_fen, l.balance_after_micros, l.ref_id, l.created_at
		FROM team_spend_ledger l
		LEFT JOIN team_members tm ON tm.id = l.member_id
		WHERE ` + where + `
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT ? OFFSET ?
	`
	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(q, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]SpendLedgerEntry, 0, limit)
	for rows.Next() {
		var e SpendLedgerEntry
		if err := rows.Scan(
			&e.ID, &e.TeamID, &e.OwnerUserID, &e.MemberID, &e.MemberName, &e.SeatCode,
			&e.MachineID, &e.EntryType, &e.ToolID, &e.ToolName, &e.Scene, &e.ActionDesc,
			&e.PointsMicros, &e.AmountFen, &e.BalanceAfterMicros, &e.RefID, &e.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		e.Points = microsToPoints(e.PointsMicros)
		e.AmountYuan = fenToYuan(e.AmountFen)
		items = append(items, e)
	}
	return items, total, nil
}

// ExportLedgerCSV generates an Excel-compatible UTF-8 BOM CSV financial report.
func (s *Service) ExportLedgerCSV(teamID string, f LedgerFilter) ([]byte, error) {
	f.Limit = 10000
	f.Offset = 0
	where, args := buildLedgerWhere(teamID, f)

	rows, err := s.db.Query(`
		SELECT l.created_at, l.member_name, COALESCE(tm.seat_code, ''), l.entry_type,
		       `+ledgerToolNameSQL+`, `+ledgerActionSQL+`, l.points_micros, l.amount_fen, l.ref_id, l.machine_id
		FROM team_spend_ledger l
		LEFT JOIN team_members tm ON tm.id = l.member_id
		WHERE `+where+`
		ORDER BY l.created_at DESC
		LIMIT 10000
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var buf bytes.Buffer
	// UTF-8 BOM so Excel opens Chinese columns cleanly without mojibake.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"时间", "成员", "席位号", "类型", "使用工具", "操作明细", "消耗积分", "费用(元)", "关联单号", "设备码"})

	for rows.Next() {
		var createdAt, memberName, seatCode, entryType, toolName, actionDesc, refID, machineID string
		var pointsMicros, amountFen int64
		if err := rows.Scan(&createdAt, &memberName, &seatCode, &entryType, &toolName, &actionDesc, &pointsMicros, &amountFen, &refID, &machineID); err != nil {
			return nil, err
		}
		_ = w.Write([]string{
			createdAt,
			memberName,
			seatCode,
			entryTypeCN(entryType),
			toolName,
			actionDesc,
			fmt.Sprintf("%.2f", microsToPoints(pointsMicros)),
			fmt.Sprintf("%.2f", fenToYuan(amountFen)),
			refID,
			machineID,
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// =========================================================================
// Shared Resource Hub
// =========================================================================

// RegisterSharedResource inserts or updates a registered shared team resource.
func (s *Service) RegisterSharedResource(teamID string, in RegisterResourceInput) (*SharedResource, error) {
	if _, err := s.GetTeamByID(teamID); err != nil {
		return nil, err
	}
	resType := strings.ToLower(strings.TrimSpace(in.ResourceType))
	if resType == "" {
		resType = "asset"
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, errors.New("共享资源标题不能为空")
	}
	resID := strings.TrimSpace(in.ResourceID)
	if resID == "" {
		resID = newID("res")
	}
	metaJSON := strings.TrimSpace(in.MetaJSON)
	if metaJSON == "" {
		metaJSON = "{}"
	}
	nowStr := s.nowTS()
	rowID := newID("tres")

	_, err := s.db.Exec(`
		INSERT INTO team_shared_resources (
			id, team_id, resource_type, resource_id, title,
			owner_member_id, owner_member_name, meta_json, updated_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(team_id, resource_type, resource_id) DO UPDATE SET
			title = excluded.title,
			owner_member_id = CASE WHEN excluded.owner_member_id != '' THEN excluded.owner_member_id ELSE team_shared_resources.owner_member_id END,
			owner_member_name = CASE WHEN excluded.owner_member_name != '' THEN excluded.owner_member_name ELSE team_shared_resources.owner_member_name END,
			meta_json = excluded.meta_json,
			updated_at = excluded.updated_at
	`, rowID, teamID, resType, resID, title,
		strings.TrimSpace(in.OwnerMemberID), strings.TrimSpace(in.OwnerMemberName), metaJSON, nowStr, nowStr)
	if err != nil {
		return nil, err
	}

	var out SharedResource
	err = s.db.QueryRow(`
		SELECT id, team_id, resource_type, resource_id, title, owner_member_id, owner_member_name, meta_json, updated_at, created_at
		FROM team_shared_resources WHERE team_id = ? AND resource_type = ? AND resource_id = ?
	`, teamID, resType, resID).Scan(
		&out.ID, &out.TeamID, &out.ResourceType, &out.ResourceID, &out.Title,
		&out.OwnerMemberID, &out.OwnerMemberName, &out.MetaJSON, &out.UpdatedAt, &out.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSharedResources lists manually registered shared resources for a team.
func (s *Service) ListSharedResources(teamID, resourceType string) ([]SharedResource, error) {
	q := `
		SELECT id, team_id, resource_type, resource_id, title, owner_member_id, owner_member_name, meta_json, updated_at, created_at
		FROM team_shared_resources WHERE team_id = ?
	`
	args := []any{strings.TrimSpace(teamID)}
	if rt := strings.ToLower(strings.TrimSpace(resourceType)); rt != "" && rt != "all" {
		q += ` AND resource_type = ?`
		args = append(args, rt)
	}
	q += ` ORDER BY updated_at DESC`

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SharedResource, 0, 16)
	for rows.Next() {
		var r SharedResource
		if err := rows.Scan(
			&r.ID, &r.TeamID, &r.ResourceType, &r.ResourceID, &r.Title,
			&r.OwnerMemberID, &r.OwnerMemberName, &r.MetaJSON, &r.UpdatedAt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// DeleteSharedResource removes a registered resource by row ID or resource_id.
func (s *Service) DeleteSharedResource(teamID, id string) error {
	res, err := s.db.Exec(`
		DELETE FROM team_shared_resources WHERE team_id = ? AND (id = ? OR resource_id = ?)
	`, strings.TrimSpace(teamID), strings.TrimSpace(id), strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("共享资源记录不存在")
	}
	return nil
}

// =========================================================================
// Helpers
// =========================================================================

// PointsMicrosToFen converts microcredits to exact RMB fen given pointsPerYuan (default 100 pts = ¥1.00).
func PointsMicrosToFen(pointsMicros, pointsPerYuan int64) int64 {
	if pointsMicros <= 0 {
		return 0
	}
	if pointsPerYuan <= 0 {
		pointsPerYuan = 100
	}
	return int64(math.Round(float64(pointsMicros) * 100.0 / (float64(membership.MicrocreditScale) * float64(pointsPerYuan))))
}

func fenToYuan(fen int64) float64 {
	return round2(float64(fen) / 100.0)
}

func microsToPoints(micros int64) float64 {
	return round2(float64(micros) / float64(membership.MicrocreditScale))
}

func round2(v float64) float64 {
	return math.Round(v*100.0) / 100.0
}

func clampSeats(n int) int {
	if n < 1 {
		return 1
	}
	if n > 200 {
		return 200
	}
	return n
}

func (s *Service) resolveTimeRange(rangeKey, fromStr, toStr string) (string, string, string) {
	rk := strings.ToLower(strings.TrimSpace(rangeKey))
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)

	if fromStr != "" || toStr != "" {
		return defaultNonEmpty(rk, "custom"), normalizeBound(fromStr, false), normalizeBound(toStr, true)
	}
	now := s.now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	switch rk {
	case "today":
		return "today", todayStart.Format(tsLayout), ""
	case "7d":
		return "7d", todayStart.AddDate(0, 0, -6).Format(tsLayout), ""
	case "30d":
		return "30d", todayStart.AddDate(0, 0, -29).Format(tsLayout), ""
	case "all":
		return "all", "", ""
	default:
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return "month", monthStart.Format(tsLayout), ""
	}
}

func normalizeBound(raw string, isEnd bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) == 10 { // YYYY-MM-DD
		if isEnd {
			return raw + "T23:59:59.999Z"
		}
		return raw + "T00:00:00.000Z"
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().Format(tsLayout)
	}
	return raw
}

func buildTimeClause(col, startTS, endTS string) (string, []any) {
	var clause strings.Builder
	var args []any
	if startTS != "" {
		clause.WriteString(" AND " + col + " >= ?")
		args = append(args, startTS)
	}
	if endTS != "" {
		clause.WriteString(" AND " + col + " <= ?")
		args = append(args, endTS)
	}
	return clause.String(), args
}

func buildLedgerWhere(teamID string, f LedgerFilter) (string, []any) {
	clauses := []string{"l.team_id = ?"}
	args := []any{strings.TrimSpace(teamID)}
	if mid := strings.TrimSpace(f.MemberID); mid != "" && mid != "all" {
		clauses = append(clauses, "l.member_id = ?")
		args = append(args, mid)
	}
	if tid := strings.TrimSpace(f.ToolID); tid != "" && tid != "all" {
		clauses = append(clauses, "l.tool_id = ?")
		args = append(args, tid)
	}
	if et := strings.ToLower(strings.TrimSpace(f.EntryType)); et != "" && et != "all" {
		clauses = append(clauses, "l.entry_type = ?")
		args = append(args, et)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		clauses = append(clauses, "(l.member_name LIKE ? OR (l.tool_name || ' ' || "+ledgerToolNameSQL+") LIKE ? OR (l.action_desc || ' ' || "+ledgerActionSQL+") LIKE ? OR l.ref_id LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if from := normalizeBound(f.From, false); from != "" {
		clauses = append(clauses, "l.created_at >= ?")
		args = append(args, from)
	}
	if to := normalizeBound(f.To, true); to != "" {
		clauses = append(clauses, "l.created_at <= ?")
		args = append(args, to)
	}
	return strings.Join(clauses, " AND "), args
}

// 账本里花花画布的历史记录写的是旧工具名。读取时统一显示成新名并合并统计，库里的原始数据不改（HC-20）。
const (
	ledgerToolNameSQL = `CASE WHEN tool_id = 'yingce-collab-canvas' AND tool_name IN ('影策无限画布', '影策画布') THEN '花花画布' ELSE tool_name END`
	ledgerActionSQL   = `CASE WHEN tool_id = 'yingce-collab-canvas' THEN REPLACE(REPLACE(action_desc, '影策无限画布', '花花画布'), '影策画布', '花花画布') ELSE action_desc END`
)

func resolveToolInfo(toolID, toolName, scene string) (string, string) {
	tid := strings.TrimSpace(toolID)
	tname := strings.TrimSpace(toolName)
	if tname == "影策无限画布" || tname == "影策画布" { // 旧客户端仍会传旧名字
		tname = "花花画布"
	}
	sc := strings.ToLower(strings.TrimSpace(scene))
	// 场景名带秒数（如「声音设计 · 9.96 秒」），归到花花剪辑，免得每个秒数变成一个工具。
	if strings.HasPrefix(sc, "声音设计 · ") || strings.HasPrefix(sc, "拆分声音 · ") {
		sc = "ai_roughcut"
	}

	type pair struct{ id, name string }
	known := map[string]pair{
		"canvas_ai_gen":        {"yingce-collab-canvas", "花花画布"},
		"image_gen":            {"yingce-collab-canvas", "花花画布"},
		"video_gen":            {"yingce-collab-canvas", "花花画布"},
		"storyboard":           {"yingce-collab-canvas", "花花画布"},
		"llm_chat":             {"yingce-collab-canvas", "花花画布"},
		"yingce-collab-canvas": {"yingce-collab-canvas", "花花画布"},
		"831_video_gen":        {"831-episode-download", "831 助手工作台"},
		"831-episode-download": {"831-episode-download", "831 助手工作台"},
		"ai_roughcut":          {"huahua-edit", "花花剪辑"},
		"drama-roughcut":       {"huahua-edit", "花花剪辑"},
		"codex_mcp_edit":       {"codex-edit", "花花剪辑"},
		"codex-edit":           {"codex-edit", "花花剪辑"},
		"tts_synth":            {"tts-studio", "TTS 配音工坊"},
		"tts-studio":           {"tts-studio", "TTS 配音工坊"},
		"video_inpaint":        {"subtitle-removal", "去字幕修复"},
		"subtitle-removal":     {"subtitle-removal", "去字幕修复"},
		"manga_gen":            {"ai-manga-assistant", "AI 漫剧助手"},
		"ai-manga-assistant":   {"ai-manga-assistant", "AI 漫剧助手"},
		"llm_prompt":           {"copywriting", "文案与提示词"},
		"copywriting":          {"copywriting", "文案与提示词"},
		"series-workflow":      {"series-workflow", "智能分集"},
		"smart-mix":            {"smart-mix", "智能混剪"},
		"cover-generator":      {"cover-generator", "封面生成"},
		"points_recharge":      {"recharge-center", "账户充值"},
		"membership_purchase":  {"membership-center", "会员开通/续费"},
	}

	if tid != "" {
		if p, ok := known[strings.ToLower(tid)]; ok {
			if tname == "" {
				tname = p.name
			}
			return p.id, tname
		}
		if tname == "" {
			tname = tid
		}
		return tid, tname
	}
	if sc != "" {
		if p, ok := known[sc]; ok {
			if tname == "" {
				tname = p.name
			}
			return p.id, tname
		}
		if tname == "" {
			tname = sc
		}
		return sc, tname
	}
	if tname == "" {
		tname = "工具箱算力"
	}
	return "general", tname
}

func entryTypeCN(t string) string {
	switch t {
	case EntryTypeSpend:
		return "消费"
	case EntryTypeTopup:
		return "充值"
	case EntryTypeRefund:
		return "退款"
	case EntryTypeAdjust:
		return "调账"
	default:
		return t
	}
}

func defaultNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func loadOrCreateSeatSecret(dir string) ([]byte, error) {
	if env := strings.TrimSpace(os.Getenv("HUAHUA_TEAM_SEAT_SECRET")); env != "" {
		sum := sha256.Sum256([]byte(env))
		return sum[:], nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dir, "team_seat_hmac.key")
	if raw, err := os.ReadFile(keyFile); err == nil {
		if decoded, decErr := hex.DecodeString(strings.TrimSpace(string(raw))); decErr == nil && len(decoded) >= 16 {
			return decoded, nil
		}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	_ = os.WriteFile(keyFile, []byte(hex.EncodeToString(secret)), 0o600)
	return secret, nil
}

func hashPIN(pin string) string {
	salt := make([]byte, 8)
	_, _ = rand.Read(salt)
	saltHex := hex.EncodeToString(salt)
	sum := sha256.Sum256([]byte(saltHex + "|" + pin))
	return saltHex + ":" + hex.EncodeToString(sum[:])
}

func verifyPIN(pin, stored string) bool {
	parts := strings.SplitN(stored, ":", 2)
	if len(parts) != 2 || pin == "" {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + "|" + pin))
	expected := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(parts[1])) == 1
}

func generateInviteCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	out := make([]byte, 8)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return "HHT-" + string(out[:4]) + "-" + string(out[4:])
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	if prefix == "" {
		return hex.EncodeToString(b)
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// BoundSeatRole 只读查询：ownerUserID 名下（已开启的）团队里，绑定到 boundUserID 的启用席位角色
// （owner / admin / member）；没有时返回空串。花花画布（HC-09）用它把席位上的“管理员”带进画布团队。
func (s *Service) BoundSeatRole(ownerUserID, boundUserID string) string {
	owner, bound := strings.TrimSpace(ownerUserID), strings.TrimSpace(boundUserID)
	if s == nil || s.db == nil || owner == "" || bound == "" {
		return ""
	}
	var role string
	err := s.db.QueryRow(`
		SELECT tm.role FROM team_members tm
		INNER JOIN teams t ON t.id = tm.team_id
		WHERE t.owner_user_id = ? AND t.enabled = 1 AND tm.bound_user_id = ? AND tm.status = 'active'
		ORDER BY CASE tm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END
		LIMIT 1`, owner, bound).Scan(&role)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(role)
}
