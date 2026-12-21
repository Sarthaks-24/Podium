package contests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// ErrNotSEB refuses SEB actions on a contest that does not require SEB.
var ErrNotSEB = errors.New("Safe Exam Browser is not required for this contest.")

// ErrSEBSettingsLocked refuses SEB settings edits after the contest starts.
var ErrSEBSettingsLocked = errors.New("Safe Exam Browser settings cannot change after the contest starts.")

// ErrSEBFileExpired refuses .seb downloads after end time plus seb.FileEndGrace.
var ErrSEBFileExpired = errors.New("This contest has ended, so its Safe Exam Browser file is no longer available. Extend the contest to download it again.")

// ErrSEBSecretCleared refuses master code or file operations after secrets were cleared.
var ErrSEBSecretCleared = errors.New("Safe Exam Browser secrets are no longer available for this contest.")

// ErrSEBMasterFrozen refuses changing the master code after the first contest file download.
var ErrSEBMasterFrozen = errors.New("The master code is fixed after the first contest file download.")

// ErrBadSEBFlag refuses an unregistered SEB flag kind or invalid user id.
var ErrBadSEBFlag = errors.New("Unknown Safe Exam Browser flag kind.")

// SEBWaiver is one open row in seb_waivers, for the organiser view.
type SEBWaiver struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	GrantedBy *int64 `json:"granted_by"`
	GrantedAt int64  `json:"granted_at"`
	Reason    string `json:"reason"`
}

// SEBOverview is the organiser summary of Safe Exam Browser state for a contest.
type SEBOverview struct {
	SEBRequired     bool        `json:"seb_required"`
	TurnedOff       bool        `json:"turned_off"`
	TurnedOffReason string      `json:"turned_off_reason"`
	TurnedOffAt     *int64      `json:"turned_off_at"`
	SettingsVersion int         `json:"settings_version"`
	Waivers         []SEBWaiver `json:"waivers"`
	// Runs is each student's latest run password state; KeyUnverified counts
	// logins whose Config Key did not match (V300-55). No run secret is here.
	Runs          []SEBRunRow `json:"runs"`
	KeyUnverified int         `json:"key_unverified"`
	// Flags are the SEB flags about one student, newest first; OutsideSEB
	// counts sign-in page requests from a browser that is not SEB.
	Flags      []SEBFlag `json:"flags"`
	OutsideSEB int       `json:"outside_seb"`
	// MasterConfirmedAt and MasterConfirmedBy record the latest pre-start
	// master code checklist confirmation from contest_audit (stage H7).
	MasterConfirmedAt *int64 `json:"master_confirmed_at"`
	MasterConfirmedBy string `json:"master_confirmed_by"`
}

// SEBLiveState answers what only the HTTP layer holds in memory for the staff
// SEB page: when an exam session last had a live event stream, and how long
// an email must wait before its next SEB sign-in (V300-56, V300-60).
type SEBLiveState interface {
	LastSeen(sessionID string) (time.Time, bool)
	LoginWait(email string) time.Duration
}

// SEBFlagInput is one SEB event recorded in seb_flags (V300-58).
type SEBFlagInput struct {
	UserID     *int64
	Kind       string
	Detail     string
	ClientHash string
}

// SEBFlag is one row read back from seb_flags.
type SEBFlag struct {
	ID         int64  `json:"id"`
	ContestID  int64  `json:"contest_id"`
	UserID     *int64 `json:"user_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	ClientHash string `json:"client_hash"`
	CreatedAt  int64  `json:"created_at"`
	State      string `json:"state"`
	Auto       bool   `json:"auto"`
	ReviewedBy *int64 `json:"reviewed_by"`
	ReviewedAt *int64 `json:"reviewed_at"`
	Reason     string `json:"reason"`
}

// SEBWaived reports whether userID is allowed to sit contestID in a normal
// browser because either SEB is turned off for everyone (user_id IS NULL) or
// this student is in browser mode (user_id = userID).
func (s *Service) SEBWaived(ctx context.Context, contestID, userID int64) (bool, error) {
	var waived bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM seb_waivers
		WHERE contest_id = ? AND ended_at IS NULL AND (user_id IS NULL OR user_id = ?)
	)`, contestID, userID).Scan(&waived)
	return waived, err
}

// SEBState loads the contest's current Safe Exam Browser waiver state.
func (s *Service) SEBState(ctx context.Context, c *Contest) (SEBOverview, error) {
	out := SEBOverview{
		SEBRequired:     c.SEBRequired,
		SettingsVersion: c.SEBSettingsVersion,
		Waivers:         []SEBWaiver{},
		Runs:            []SEBRunRow{},
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT w.id, w.user_id, coalesce(u.name, ''), coalesce(u.email, ''), w.granted_by, w.granted_at, w.reason
		FROM seb_waivers w
		LEFT JOIN users u ON u.id = w.user_id
		WHERE w.contest_id = ? AND w.ended_at IS NULL
		ORDER BY w.user_id IS NOT NULL, w.granted_at DESC, w.id DESC`, c.ID)
	if err != nil {
		return SEBOverview{}, fmt.Errorf("seb state: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var w SEBWaiver
		var uid, by sql.NullInt64
		if err := rows.Scan(&w.ID, &uid, &w.Name, &w.Email, &by, &w.GrantedAt, &w.Reason); err != nil {
			return SEBOverview{}, fmt.Errorf("seb state: %w", err)
		}
		if uid.Valid {
			v := uid.Int64
			w.UserID = &v
		}
		if by.Valid {
			v := by.Int64
			w.GrantedBy = &v
		}
		if w.UserID == nil {
			out.TurnedOff = true
			out.TurnedOffReason = w.Reason
			at := w.GrantedAt
			out.TurnedOffAt = &at
		} else {
			out.Waivers = append(out.Waivers, w)
		}
	}
	if err := rows.Err(); err != nil {
		return SEBOverview{}, err
	}
	rows.Close()
	out.Runs, out.KeyUnverified, err = s.SEBRuns(ctx, c.ID)
	if err != nil {
		return SEBOverview{}, err
	}
	if confirmed, err := s.SEBMasterConfirmed(ctx, c.ID); err != nil {
		return SEBOverview{}, err
	} else if confirmed != nil {
		at := confirmed.ConfirmedAt
		out.MasterConfirmedAt = &at
		out.MasterConfirmedBy = confirmed.ConfirmedBy
	}
	return out, nil
}

// SetSEBTurnOff turns Safe Exam Browser off for everyone in c (off = true)
// or turns it back on (off = false), writing seb_waivers and AuditSEBTurnOff
// through examAction. Turning SEB back on bumps seb_settings_version.
func (s *Service) SetSEBTurnOff(ctx context.Context, c *Contest, off bool, reason string, by Actor) error {
	nowMS := s.now().UnixMilli()
	err := s.examAction(ctx, c, 0, false, reason, AuditSEBTurnOff, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
		var req int
		if err := tx.QueryRowContext(ctx, `SELECT seb_required FROM contests WHERE id = ?`, c.ID).Scan(&req); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if req == 0 {
			return nil, ErrNotSEB
		}
		trimmed := strings.TrimSpace(reason)
		if off {
			if _, err := tx.ExecContext(ctx, `UPDATE seb_waivers SET ended_at = ?, ended_by = ?, end_reason = 'replaced'
				WHERE contest_id = ? AND user_id IS NULL AND ended_at IS NULL`, nowMS, nullID(by.ID), c.ID); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason)
				VALUES (?, NULL, ?, ?, ?)`, c.ID, nullID(by.ID), nowMS, trimmed); err != nil {
				return nil, err
			}
		} else {
			res, err := tx.ExecContext(ctx, `UPDATE seb_waivers SET ended_at = ?, ended_by = ?, end_reason = ?
				WHERE contest_id = ? AND user_id IS NULL AND ended_at IS NULL`, nowMS, nullID(by.ID), trimmed, c.ID)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE contests SET seb_settings_version = seb_settings_version + 1, updated_at = ? WHERE id = ?`,
					nowMS, c.ID); err != nil {
					return nil, err
				}
			}
		}
		return map[string]any{"off": off}, nil
	})
	if err == nil {
		s.publish(ctx, c, false, EventSEBWaiver, map[string]any{
			"contest":    c.Slug,
			"contest_id": c.ID,
			"scope":      "contest",
			"turned_off": off,
		})
	}
	return err
}

// SetSEBBrowserMode switches one student into normal browser mode (enabled = true)
// or requires Safe Exam Browser for them again (enabled = false), writing
// seb_waivers and AuditSEBBrowserMode through examAction. It publishes to the
// student via Hub.Publish and to organisers via Hub.PublishMany.
func (s *Service) SetSEBBrowserMode(ctx context.Context, c *Contest, userID int64, enabled bool, reason string, by Actor) error {
	nowMS := s.now().UnixMilli()
	err := s.examAction(ctx, c, userID, false, reason, AuditSEBBrowserMode, by, func(tx *sql.Tx, _ bool) (map[string]any, error) {
		var req int
		if err := tx.QueryRowContext(ctx, `SELECT seb_required FROM contests WHERE id = ?`, c.ID).Scan(&req); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if req == 0 {
			return nil, ErrNotSEB
		}
		trimmed := strings.TrimSpace(reason)
		if enabled {
			if _, err := tx.ExecContext(ctx, `UPDATE seb_waivers SET ended_at = ?, ended_by = ?, end_reason = 'replaced'
				WHERE contest_id = ? AND user_id = ? AND ended_at IS NULL`, nowMS, nullID(by.ID), c.ID, userID); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason)
				VALUES (?, ?, ?, ?, ?)`, c.ID, userID, nullID(by.ID), nowMS, trimmed); err != nil {
				return nil, err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE seb_waivers SET ended_at = ?, ended_by = ?, end_reason = ?
				WHERE contest_id = ? AND user_id = ? AND ended_at IS NULL`, nowMS, nullID(by.ID), trimmed, c.ID, userID); err != nil {
				return nil, err
			}
		}
		return map[string]any{"browser_mode": enabled}, nil
	})
	if err == nil {
		// Notify the student via Hub.Publish (no reason text) and organisers via Hub.PublishMany.
		s.publishStudent(ctx, c, userID, EventSEBWaiver, map[string]any{
			"contest":      c.Slug,
			"contest_id":   c.ID,
			"scope":        "student",
			"browser_mode": enabled,
		})
		s.publish(ctx, c, true, EventSEBWaiver, map[string]any{
			"contest":      c.Slug,
			"contest_id":   c.ID,
			"scope":        "student",
			"user_id":      userID,
			"browser_mode": enabled,
		})
	}
	return err
}

// ValidSEBFlagInput reports whether in carries one of the four registered SEB
// flag kinds and a valid optional user id.
func ValidSEBFlagInput(in SEBFlagInput) bool {
	if !seb.ValidFlagKind(in.Kind) {
		return false
	}
	if in.UserID != nil && *in.UserID <= 0 {
		return false
	}
	return true
}

const (
	sebNotInSEBRecentQuery = `SELECT EXISTS (
		SELECT 1 FROM seb_flags
		WHERE contest_id = ? AND user_id IS NULL AND kind = ? AND client_hash = ? AND created_at > ?
	)`
	sebNotInSEBCountQuery = `SELECT count(*) FROM seb_flags WHERE contest_id = ? AND user_id IS NULL AND kind = ?`
)

// RecordSEBFlag stores one Safe Exam Browser flag in seb_flags using the
// contest's flag_policy (review, approve, decline) and SEB-specific caps
// (V300-58). exam_flags and RecordFlag are untouched. On insert it notifies
// organisers via Hub.PublishMany.
func (s *Service) RecordSEBFlag(ctx context.Context, c *Contest, in SEBFlagInput) error {
	if !ValidSEBFlagInput(in) {
		return ErrBadSEBFlag
	}
	if !c.SEBRequired {
		return nil
	}
	nowMS := s.now().UnixMilli()
	detail := limitStr(strings.TrimSpace(in.Detail), 500)
	clientHash := limitStr(strings.TrimSpace(in.ClientHash), 128)

	userID := in.UserID
	if in.Kind == seb.FlagNotInSEB {
		// Contest-level row: never tied to a user (V300-58).
		userID = nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var sebReq int
	var policy string
	if err := tx.QueryRowContext(ctx, `SELECT seb_required, flag_policy FROM contests WHERE id = ?`, c.ID).
		Scan(&sebReq, &policy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if sebReq == 0 {
		return nil
	}

	switch {
	case in.Kind == seb.FlagNotInSEB:
		var recent int
		if err := tx.QueryRowContext(ctx, sebNotInSEBRecentQuery,
			c.ID, seb.FlagNotInSEB, clientHash, nowMS-seb.NotInSEBQuietWindow.Milliseconds()).Scan(&recent); err != nil {
			return err
		}
		if recent != 0 {
			return nil
		}
		var count int
		if err := tx.QueryRowContext(ctx, sebNotInSEBCountQuery,
			c.ID, seb.FlagNotInSEB).Scan(&count); err != nil {
			return err
		}
		if count >= seb.MaxNotInSEBFlags {
			return nil
		}
	case userID != nil:
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM seb_flags WHERE contest_id = ? AND user_id = ?`,
			c.ID, *userID).Scan(&count); err != nil {
			return err
		}
		if count >= seb.MaxFlagsPerUser {
			return nil
		}
	default:
		if in.Kind == seb.FlagEnvironment {
			// Unattributed environment flags come from the public login page:
			// one per client in the quiet window, so forged loads cannot fill the cap.
			var recent int
			if err := tx.QueryRowContext(ctx, sebNotInSEBRecentQuery,
				c.ID, in.Kind, clientHash, nowMS-seb.NotInSEBQuietWindow.Milliseconds()).Scan(&recent); err != nil {
				return err
			}
			if recent != 0 {
				return nil
			}
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM seb_flags WHERE contest_id = ? AND user_id IS NULL AND kind <> ?`,
			c.ID, seb.FlagNotInSEB).Scan(&count); err != nil {
			return err
		}
		if count >= seb.MaxFlagsPerContest {
			return nil
		}
	}

	state := "pending"
	auto := 0
	var reviewedAt any
	switch policy {
	case FlagPolicyApprove:
		state, auto, reviewedAt = "approved", 1, nowMS
	case FlagPolicyDecline:
		state, auto, reviewedAt = "declined", 1, nowMS
	}

	var uidArg any
	if userID != nil {
		uidArg = *userID
	}
	var flagID int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO seb_flags
		(contest_id, user_id, kind, detail, client_hash, created_at, state, auto, reviewed_at, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '') RETURNING id`,
		c.ID, uidArg, in.Kind, detail, clientHash, nowMS, state, auto, reviewedAt).Scan(&flagID); err != nil {
		return fmt.Errorf("record seb flag: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("record seb flag: %w", err)
	}

	ev := map[string]any{
		"contest":    c.Slug,
		"contest_id": c.ID,
		"flag_id":    flagID,
		"kind":       in.Kind,
		"state":      state,
	}
	if userID != nil {
		ev["user_id"] = *userID
	}
	s.publish(ctx, c, true, EventSEBFlag, ev)
	return nil
}

// SEBFlags returns every seb_flags row for contestID, newest first.
func (s *Service) SEBFlags(ctx context.Context, contestID int64) ([]SEBFlag, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.id, f.contest_id, f.user_id, coalesce(u.name, ''), coalesce(u.email, ''), f.kind, f.detail, f.client_hash,
		f.created_at, f.state, f.auto, f.reviewed_by, f.reviewed_at, f.reason
		FROM seb_flags f LEFT JOIN users u ON u.id = f.user_id
		WHERE f.contest_id = ? ORDER BY f.created_at DESC, f.id DESC`, contestID)
	if err != nil {
		return nil, fmt.Errorf("seb flags: %w", err)
	}
	defer rows.Close()
	out := []SEBFlag{}
	for rows.Next() {
		var f SEBFlag
		var uid, revBy, revAt sql.NullInt64
		var auto int
		if err := rows.Scan(&f.ID, &f.ContestID, &uid, &f.Name, &f.Email, &f.Kind, &f.Detail, &f.ClientHash, &f.CreatedAt, &f.State, &auto, &revBy, &revAt, &f.Reason); err != nil {
			return nil, fmt.Errorf("seb flags: %w", err)
		}
		f.Auto = auto != 0
		if uid.Valid {
			v := uid.Int64
			f.UserID = &v
		}
		if revBy.Valid {
			v := revBy.Int64
			f.ReviewedBy = &v
		}
		if revAt.Valid {
			v := revAt.Int64
			f.ReviewedAt = &v
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SEBPage is GET /api/admin/contests/{id}/seb.
func (d *Handlers) SEBPage(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	st, err := d.Contests.SEBState(r.Context(), c)
	if err == nil {
		err = d.addSEBFlags(r, c, &st)
	}
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	if d.SEBLive != nil {
		now := d.Contests.now()
		for i := range st.Runs {
			run := &st.Runs[i]
			if run.UsedAt == nil && run.EndedAt == nil {
				run.LoginWaitS = int((d.SEBLive.LoginWait(run.Email) + time.Second - 1) / time.Second)
			}
			if run.sessionID == "" || run.EndedAt != nil {
				continue
			}
			if at, ok := d.SEBLive.LastSeen(run.sessionID); ok {
				ms := at.UnixMilli()
				run.LastSeenAt = &ms
				run.Live = now.Sub(at) <= seb.StreamGrace
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, st)
}

// addSEBFlags splits the contest's SEB flags into the per-student list and
// the count of sign-in page requests from outside SEB.
func (d *Handlers) addSEBFlags(r *http.Request, c *Contest, st *SEBOverview) error {
	flags, err := d.Contests.SEBFlags(r.Context(), c.ID)
	if err != nil {
		return err
	}
	st.Flags = []SEBFlag{}
	for _, f := range flags {
		if f.UserID == nil {
			if f.Kind == seb.FlagNotInSEB {
				st.OutsideSEB++
			}
			continue
		}
		st.Flags = append(st.Flags, f)
	}
	return nil
}

// SetSEBTurnOff is PUT /api/admin/contests/{id}/seb/turn-off.
func (d *Handlers) SetSEBTurnOff(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	var req struct {
		Off    bool   `json:"off"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.SetSEBTurnOff(r.Context(), c, req.Off, req.Reason, actor(r))
	d.examDone(w, r, c, 0, AuditSEBTurnOff, err)
}

// SetSEBMasterCode replaces the contest's master quit code before the first
// contest file download (V300-95) and writes an AuditSEBMasterSet row in the
// same transaction. The code itself is never written to the audit log.
func (s *Service) SetSEBMasterCode(ctx context.Context, c *Contest, code string, by Actor) error {
	if err := seb.ValidateMasterCode(code); err != nil {
		return FieldErrors{"master_code": err.Error()}
	}
	nowMS := s.now().UnixMilli()
	return s.audited(ctx, c.ID, by, AuditSEBMasterSet, func(tx *sql.Tx) (any, bool, error) {
		var req int
		var cur sql.NullString
		var frozen sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT seb_required, seb_master_code, seb_master_frozen_at FROM contests WHERE id = ?`, c.ID).
			Scan(&req, &cur, &frozen); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if req == 0 {
			return nil, false, ErrNotSEB
		}
		if !cur.Valid || cur.String == "" {
			return nil, false, ErrSEBSecretCleared
		}
		if frozen.Valid {
			return nil, false, ErrSEBMasterFrozen
		}
		res, err := tx.ExecContext(ctx, `UPDATE contests SET seb_master_code = ?, updated_at = ? WHERE id = ? AND seb_master_frozen_at IS NULL`,
			code, nowMS, c.ID)
		if err != nil {
			return nil, false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, false, ErrSEBMasterFrozen
		}
		return map[string]any{}, true, nil
	})
}

// BuildOrganiserSEBFile builds the contest's .seb file for an organiser or
// admin, freezes seb_master_frozen_at on the first download, and writes an
// AuditSEBFileDownload row. It refuses the download after c.Final() plus
// seb.FileEndGrace, and works again if the contest is extended (V300-2, V300-8, V300-77).
func (s *Service) BuildOrganiserSEBFile(ctx context.Context, c *Contest, baseURL string, by Actor) ([]byte, error) {
	now := s.now()
	if now.After(c.Final().Add(seb.FileEndGrace)) {
		return nil, ErrSEBFileExpired
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var req, version int
	var settingsJSON string
	var masterCode, quitPath sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT seb_required, seb_settings, seb_settings_version, seb_master_code, seb_quit_path FROM contests WHERE id = ?`, c.ID).
		Scan(&req, &settingsJSON, &version, &masterCode, &quitPath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if req == 0 {
		return nil, ErrNotSEB
	}
	if !masterCode.Valid || masterCode.String == "" || !quitPath.Valid || quitPath.String == "" {
		return nil, ErrSEBSecretCleared
	}
	settings := seb.DefaultSettings()
	if strings.TrimSpace(settingsJSON) != "" {
		if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil {
			return nil, fmt.Errorf("contest %d: seb_settings: %w", c.ID, err)
		}
	}
	data, err := seb.Build(seb.Config{
		BaseURL:         baseURL,
		ContestSlug:     c.Slug,
		SettingsVersion: version,
		MasterCode:      masterCode.String,
		QuitPath:        quitPath.String,
		Settings:        settings,
	})
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE contests SET seb_master_frozen_at = ? WHERE id = ? AND seb_master_frozen_at IS NULL`,
		now.UnixMilli(), c.ID)
	if err != nil {
		return nil, err
	}
	frozeMaster := false
	if n, _ := res.RowsAffected(); n > 0 {
		frozeMaster = true
	}
	if err := s.recordTx(ctx, tx, c.ID, by, AuditSEBFileDownload, map[string]any{
		"settings_version": version,
		"froze_master":     frozeMaster,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return data, nil
}

// SetSEBMasterCode is PUT /api/admin/contests/{id}/seb/master-code.
func (d *Handlers) SetSEBMasterCode(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	var req struct {
		MasterCode string `json:"master_code"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if err := d.Contests.SetSEBMasterCode(r.Context(), c, req.MasterCode, actor(r)); err != nil {
		d.contestError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DownloadSEBFile is GET /api/admin/contests/{id}/seb/file.
func (d *Handlers) DownloadSEBFile(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	data, err := d.Contests.BuildOrganiserSEBFile(r.Context(), c, d.BaseURL, actor(r))
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.Attachment(w, "application/seb", c.Slug+".seb")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// SetSEBBrowserMode is PUT /api/admin/contests/{id}/seb/{user}/browser-mode.
func (d *Handlers) SetSEBBrowserMode(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	var req struct {
		BrowserMode bool   `json:"browser_mode"`
		Reason      string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	err := d.Contests.SetSEBBrowserMode(r.Context(), c, userID, req.BrowserMode, req.Reason, actor(r))
	d.examDone(w, r, c, userID, AuditSEBBrowserMode, err)
}

// ReviewSEBFlag records the first human review of a pending SEB flag. It uses
// the same audit action and states as exam flags, so the audit log reads the
// same (V300-58).
func (s *Service) ReviewSEBFlag(ctx context.Context, c *Contest, flagID int64, state, reason string, by Actor) error {
	reason, err := examReason(reason)
	if err != nil {
		return err
	}
	nowMS := s.now().UnixMilli()
	return s.audited(ctx, c.ID, by, AuditExamFlagReviewed, func(tx *sql.Tx) (any, bool, error) {
		var userID sql.NullInt64
		var kind string
		if err := tx.QueryRowContext(ctx, `SELECT user_id, kind FROM seb_flags WHERE id = ? AND contest_id = ?`, flagID, c.ID).
			Scan(&userID, &kind); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE seb_flags SET state = ?, auto = 0, reviewed_by = ?, reviewed_at = ?, reason = ?
			WHERE id = ? AND contest_id = ? AND state = 'pending'`, state, by.ID, nowMS, reason, flagID, c.ID)
		if err != nil {
			return nil, false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, false, ErrAlreadyReviewed
		}
		return map[string]any{"flag_id": flagID, "user_id": userID.Int64, "kind": kind, "state": state, "reason": reason}, true, nil
	})
}

// ReviewSEBFlag is POST /api/admin/contests/{id}/seb/flags/{flag}/review.
func (d *Handlers) ReviewSEBFlag(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	flagID, ok := httpx.ParseID(r.PathValue("flag"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such flag in this contest.")
		return
	}
	var req struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.State != "approved" && req.State != "declined" {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bad_flag", "Choose approved or declined.")
		return
	}
	err := d.Contests.ReviewSEBFlag(r.Context(), c, flagID, req.State, req.Reason, actor(r))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no such flag in this contest.")
	case errors.Is(err, ErrAlreadyReviewed):
		httpx.WriteError(w, http.StatusConflict, "already_reviewed", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
