package contests

// Run passwords and the SEB exam login (v3.0.0 stage C, V300-17, V300-63,
// V300-75). A run password is made by a Google-signed-in student in the normal
// browser, stored in plain text so staff can read it back by a logged reveal,
// and nulled on use. The login mints a session limited to one contest.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// AuditSEBRunReveal records staff reading a student's run password:
// {"user_id"}. The password itself is never written to the audit log.
const AuditSEBRunReveal = "seb_run_password_reveal"

// ErrNoRunPassword means the student has no unused run password to reveal.
var ErrNoRunPassword = errors.New("This student has no unused run password.")

// ErrRunGone means the run password was used or replaced while a login ran.
var ErrRunGone = errors.New("The run password is no longer valid.")

// RunPasswordRateError refuses a sixth run password in an hour.
type RunPasswordRateError struct{ RetryAfter time.Duration }

func (e *RunPasswordRateError) Error() string {
	return "You made too many run passwords this hour. Use the last one, or wait and try again."
}

// SEBRunMade is the answer to making a run password.
type SEBRunMade struct {
	MadeAt             int64  `json:"made_at"`
	FileToken          string `json:"file_token"`
	FileTokenExpiresAt int64  `json:"file_token_expires_at"`
	FileUsed           bool   `json:"file_used,omitempty"`
	FileExpired        bool   `json:"file_expired,omitempty"`
}

// SEBStudentRunState is the answer to GET /api/contests/{slug}/seb/run: the
// student's unused run (if any), whether they have signed in to SEB before,
// and their reconnect counts (V300-94, F2, F4). It never carries the password.
type SEBStudentRunState struct {
	Run            *SEBRunMade `json:"run"`
	ReconnectsUsed int         `json:"reconnects_used"`
	ReconnectLimit int         `json:"reconnect_limit"`
	SignedIn       bool        `json:"signed_in"`
}

// SEBRunRow is one student's latest run, for the staff SEB page. It carries
// no secret: HasPassword says only that one waits to be revealed.
type SEBRunRow struct {
	UserID        int64  `json:"user_id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	MadeAt        int64  `json:"made_at"`
	UsedAt        *int64 `json:"used_at"`
	EndedAt       *int64 `json:"ended_at"`
	HasPassword   bool   `json:"has_password"`
	KeyUnverified bool   `json:"key_unverified"`
	SEBVersion    string `json:"seb_version"`
	// ReconnectsUsed and ReconnectLimit count relaunches during the exam (V300-85).
	ReconnectsUsed int `json:"reconnects_used"`
	ReconnectLimit int `json:"reconnect_limit"`
	// Live, LastSeenAt and LoginWaitS come from server memory (SEBLiveState)
	// and are filled by the SEB page handler. LastSeenAt is when the exam
	// session last had an event stream, nil when unknown (V300-43, V300-56).
	Live       bool   `json:"live"`
	LastSeenAt *int64 `json:"last_seen_at"`
	LoginWaitS int    `json:"login_wait_s"`
	sessionID  string
}

// SEBLoginIn is what the login handler knows about the request.
type SEBLoginIn struct {
	ClientHash     string
	ConfigKey      string
	BrowserExamKey string
	KeyUnverified  bool
	SEBVersion     string
	UserAgent      string
	IP             string
	// LastSeen answers when a session last had a SEB event stream, from
	// server memory. ProcessStart is when this server process started: a
	// session last seen before it ended in an outage, which costs no
	// reconnect (V300-85).
	LastSeen     func(sessionID string) (time.Time, bool)
	ProcessStart time.Time
}

// SEB relaunch kinds in SEBLoginOut.Relaunch.
const (
	SEBRelaunchNone   = ""
	SEBRelaunchNormal = "relaunch"
	SEBRelaunchOutage = "outage"
)

// ErrSEBReconnectsUsed refuses a relaunch when the student has no reconnects left.
var ErrSEBReconnectsUsed = errors.New("You have used all your reconnects. Ask room staff.")

// SEBPrevious is a session a new login replaced, with the client hash of the
// run that held it.
type SEBPrevious struct {
	SessionID  string
	ClientHash string
}

// SEBLoginOut is a successful login: the cookie token and what it replaced.
type SEBLoginOut struct {
	Token    string
	Previous []SEBPrevious
	// Relaunch says what kind of relaunch this was (SEBRelaunch*). A normal
	// relaunch used one reconnect; ReconnectsLeft is what remains.
	Relaunch       string
	ReconnectsLeft int
	// LastSeen is when the replaced session last had a stream, when known.
	LastSeen *time.Time
}

func randomURLToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateSEBRunPassword stores a new run password for userID, replacing any
// unused one, and makes its file token. A student may make
// seb.RunPasswordMaxPerHour of them per hour per contest.
func (s *Service) CreateSEBRunPassword(ctx context.Context, c *Contest, userID int64, password string) (SEBRunMade, error) {
	if !c.SEBRequired {
		return SEBRunMade{}, ErrNotSEB
	}
	if n := utf8.RuneCountInString(password); n < seb.RunPasswordMinLen || n > seb.RunPasswordMaxLen {
		return SEBRunMade{}, FieldErrors{"password": fmt.Sprintf("Use %d to %d characters.", seb.RunPasswordMinLen, seb.RunPasswordMaxLen)}
	}
	token, err := randomURLToken(32)
	if err != nil {
		return SEBRunMade{}, err
	}
	now := s.now()
	nowMS := now.UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SEBRunMade{}, err
	}
	defer tx.Rollback()
	var count int
	var oldest sql.NullInt64
	hourAgo := now.Add(-time.Hour).UnixMilli()
	if err := tx.QueryRowContext(ctx, `SELECT count(*), min(made_at) FROM seb_runs WHERE contest_id = ? AND user_id = ? AND made_at > ?`,
		c.ID, userID, hourAgo).Scan(&count, &oldest); err != nil {
		return SEBRunMade{}, err
	}
	if count >= seb.RunPasswordMaxPerHour {
		wait := time.UnixMilli(oldest.Int64).Add(time.Hour).Sub(now)
		return SEBRunMade{}, &RunPasswordRateError{RetryAfter: max(wait, time.Second)}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE seb_runs SET password = NULL, file_token = NULL, file_token_expires_at = NULL, ended_at = ?, end_reason = 'replaced'
		WHERE contest_id = ? AND user_id = ? AND used_at IS NULL AND ended_at IS NULL`, nowMS, c.ID, userID); err != nil {
		return SEBRunMade{}, err
	}
	expires := now.Add(seb.FileTokenTTL).UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at)
		VALUES (?, ?, ?, ?, ?, ?)`, c.ID, userID, password, token, expires, nowMS); err != nil {
		return SEBRunMade{}, err
	}
	if err := tx.Commit(); err != nil {
		return SEBRunMade{}, err
	}
	return SEBRunMade{MadeAt: nowMS, FileToken: token, FileTokenExpiresAt: expires}, nil
}

// SEBRunFor returns userID's unused run password state, or nil. The file
// token is included only while it is valid; when it has already been fetched
// or expired, FileUsed or FileExpired reports why it is gone (F4).
func (s *Service) SEBRunFor(ctx context.Context, c *Contest, userID int64) (*SEBRunMade, error) {
	var out SEBRunMade
	var tok sql.NullString
	var exp sql.NullInt64
	var fetched int
	err := s.DB.QueryRowContext(ctx, `SELECT made_at, file_token, file_token_expires_at, file_fetched_at IS NOT NULL FROM seb_runs
		WHERE contest_id = ? AND user_id = ? AND used_at IS NULL AND ended_at IS NULL AND password IS NOT NULL`, c.ID, userID).
		Scan(&out.MadeAt, &tok, &exp, &fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case fetched != 0:
		out.FileUsed = true
	case tok.Valid && exp.Valid && exp.Int64 > s.now().UnixMilli():
		out.FileToken, out.FileTokenExpiresAt = tok.String, exp.Int64
	case exp.Valid:
		out.FileExpired = true
	}
	return &out, nil
}

// SEBStudentRun returns the student's unused run state along with their
// reconnect counts and whether they have signed in to SEB before.
func (s *Service) SEBStudentRun(ctx context.Context, c *Contest, userID int64) (SEBStudentRunState, error) {
	run, err := s.SEBRunFor(ctx, c, userID)
	if err != nil {
		return SEBStudentRunState{}, err
	}
	out := SEBStudentRunState{
		Run:            run,
		ReconnectLimit: seb.DefaultReconnectLimit,
	}
	var used, limit int
	err = s.DB.QueryRowContext(ctx, `SELECT reconnects_used, reconnect_limit FROM seb_students WHERE contest_id = ? AND user_id = ?`,
		c.ID, userID).Scan(&used, &limit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SEBStudentRunState{}, err
	}
	if err == nil {
		out.ReconnectsUsed, out.ReconnectLimit = used, limit
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM seb_runs WHERE contest_id = ? AND user_id = ? AND used_at IS NOT NULL)`,
		c.ID, userID).Scan(&out.SignedIn); err != nil {
		return SEBStudentRunState{}, err
	}
	return out, nil
}

// CheckSEBRunPassword finds the unused run of the student with this email and
// compares the password in constant time. It does the same work whether or
// not the email is known, so the caller can answer both alike (V300-60).
func (s *Service) CheckSEBRunPassword(ctx context.Context, c *Contest, email, password string) (runID, userID int64, ok bool, err error) {
	var stored sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT r.id, u.id, r.password FROM users u JOIN seb_runs r ON r.user_id = u.id
		WHERE u.email = ? AND r.contest_id = ? AND r.used_at IS NULL AND r.ended_at IS NULL AND r.password IS NOT NULL AND u.disabled = 0`,
		strings.TrimSpace(email), c.ID).Scan(&runID, &userID, &stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, err
	}
	known := err == nil
	err = nil
	want := sha256.Sum256([]byte(stored.String))
	got := sha256.Sum256([]byte(password))
	match := subtle.ConstantTimeCompare(want[:], got[:]) == 1
	if !known || !match {
		return 0, 0, false, nil
	}
	ban, err := auth.ActiveBan(ctx, s.DB, userID, auth.BanContest, c.ID, s.now())
	if err != nil {
		return 0, 0, false, err
	}
	if ban != nil {
		return 0, 0, false, nil
	}
	return runID, userID, true, nil
}

// SEBLogin spends run runID: it nulls the password and file token, ends the
// student's earlier run and scoped sessions, and mints a session limited to
// this contest. The caller records flags and notifies the old window after
// this commits.
func (s *Service) SEBLogin(ctx context.Context, c *Contest, runID, userID int64, in SEBLoginIn) (SEBLoginOut, error) {
	out, err := s.sebLogin(ctx, c, runID, userID, in)
	switch {
	case errors.Is(err, ErrSEBReconnectsUsed):
		s.notifySEBReconnect(ctx, c, userID, 0, true)
	case err == nil && out.Relaunch == SEBRelaunchNormal && out.ReconnectsLeft <= 0:
		s.notifySEBReconnect(ctx, c, userID, 0, false)
	}
	return out, err
}

// notifySEBReconnect tells organisers a student used the last reconnect, or
// tried to relaunch with none left. It carries no secret.
func (s *Service) notifySEBReconnect(ctx context.Context, c *Contest, userID int64, left int, blocked bool) {
	s.publish(ctx, c, true, EventSEBReconnect, map[string]any{
		"contest": c.Slug, "contest_id": c.ID, "user_id": userID, "left": left, "blocked": blocked,
	})
}

func (s *Service) sebLogin(ctx context.Context, c *Contest, runID, userID int64, in SEBLoginIn) (SEBLoginOut, error) {
	now := s.now()
	nowMS := now.UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SEBLoginOut{}, err
	}
	defer tx.Rollback()
	over, err := s.sebExitPlain(ctx, c, userID)
	if err != nil {
		return SEBLoginOut{}, err
	}
	var out SEBLoginOut
	var prior []sebPriorRun
	rows, err := tx.QueryContext(ctx, `SELECT coalesce(session_id, ''), client_hash, used_at FROM seb_runs
		WHERE contest_id = ? AND user_id = ? AND used_at IS NOT NULL AND ended_at IS NULL ORDER BY used_at DESC`, c.ID, userID)
	if err != nil {
		return SEBLoginOut{}, err
	}
	for rows.Next() {
		var p SEBPrevious
		var usedAt int64
		if err := rows.Scan(&p.SessionID, &p.ClientHash, &usedAt); err != nil {
			rows.Close()
			return SEBLoginOut{}, err
		}
		prior = append(prior, sebPriorRun{sessionID: p.SessionID, usedAt: usedAt})
		if p.SessionID != "" {
			out.Previous = append(out.Previous, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SEBLoginOut{}, err
	}
	if len(prior) > 0 && !over {
		if err := s.sebClassifyRelaunch(ctx, tx, c, userID, now, in, &out, prior); err != nil {
			return SEBLoginOut{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE seb_runs SET ended_at = ?, end_reason = 'replaced'
		WHERE contest_id = ? AND user_id = ? AND used_at IS NOT NULL AND ended_at IS NULL`, nowMS, c.ID, userID); err != nil {
		return SEBLoginOut{}, err
	}
	if _, err := auth.EndScopedSessions(ctx, tx, userID, c.ID); err != nil {
		return SEBLoginOut{}, err
	}
	out.Token, err = auth.StartScopedSession(ctx, tx, userID, c.ID, now, in.IP, in.UserAgent)
	if err != nil {
		return SEBLoginOut{}, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE seb_runs SET password = NULL, file_token = NULL, file_token_expires_at = NULL, used_at = ?, session_id = ?,
		client_hash = ?, config_key = ?, browser_exam_key = ?, key_unverified = ?, seb_version = ?, user_agent = ?
		WHERE id = ? AND used_at IS NULL AND ended_at IS NULL AND password IS NOT NULL`,
		nowMS, auth.SessionID(out.Token), limitStr(in.ClientHash, 128), limitStr(in.ConfigKey, 128), limitStr(in.BrowserExamKey, 128),
		in.KeyUnverified, limitStr(in.SEBVersion, 32), limitStr(in.UserAgent, 300), runID)
	if err != nil {
		return SEBLoginOut{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return SEBLoginOut{}, ErrRunGone
	}
	if err := sebStudentLoginTx(ctx, tx, c, userID, out.Relaunch == SEBRelaunchNormal); err != nil {
		return SEBLoginOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return SEBLoginOut{}, err
	}
	return out, nil
}

// sebClassifyRelaunch decides what a sign-in over an unended run means and
// whether it costs a reconnect (V300-85, V300-90). A session whose stream
// stopped past the grace costs one; a second login while the old session is
// live, or a session last seen before this server process started, costs
// nothing. At no reconnects left it refuses with ErrSEBReconnectsUsed and the
// run password stays unused.
// sebPriorRun is one open, used run seen at login. The session id is empty
// when the session row was deleted (expired or signed out); such a run still
// counts for the relaunch rule and is treated as never seen on a stream.
type sebPriorRun struct {
	sessionID string
	usedAt    int64
}

func (s *Service) sebClassifyRelaunch(ctx context.Context, tx *sql.Tx, c *Contest, userID int64, now time.Time, in SEBLoginIn, out *SEBLoginOut, prior []sebPriorRun) error {
	var used, limit int
	err := tx.QueryRowContext(ctx, `SELECT reconnects_used, reconnect_limit FROM seb_students WHERE contest_id = ? AND user_id = ?`, c.ID, userID).
		Scan(&used, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		limit = seb.DefaultReconnectLimit
	} else if err != nil {
		return err
	}
	kind := SEBRelaunchNone
	for _, p := range prior {
		last, seen := time.Time{}, false
		if in.LastSeen != nil && p.sessionID != "" {
			last, seen = in.LastSeen(p.sessionID)
		}
		if seen {
			t := last
			out.LastSeen = &t
		}
		if kind != SEBRelaunchNone {
			break
		}
		usedAt := time.UnixMilli(p.usedAt)
		switch {
		case seen && last.Before(in.ProcessStart), !seen && usedAt.Before(in.ProcessStart):
			kind = SEBRelaunchOutage
		case seen && now.Sub(last) > seb.StreamGrace, !seen && now.Sub(usedAt) > seb.StreamGrace:
			kind = SEBRelaunchNormal
		}
	}
	out.Relaunch = kind
	out.ReconnectsLeft = limit - used
	if kind != SEBRelaunchNormal {
		return nil
	}
	if used >= limit {
		return ErrSEBReconnectsUsed
	}
	out.ReconnectsLeft--
	return nil
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func sebConfigFrom(ctx context.Context, q rowQuerier, c *Contest, baseURL string) (cfg seb.Config, ok bool, err error) {
	var raw string
	var version int
	var master, quit sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT seb_settings, seb_settings_version, seb_master_code, seb_quit_path FROM contests WHERE id = ?`, c.ID).
		Scan(&raw, &version, &master, &quit); err != nil {
		return seb.Config{}, false, err
	}
	if !master.Valid || !quit.Valid || master.String == "" || quit.String == "" {
		return seb.Config{}, false, nil
	}
	settings := seb.DefaultSettings()
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return seb.Config{}, false, fmt.Errorf("seb settings of contest %d: %w", c.ID, err)
	}
	return seb.Config{BaseURL: baseURL, ContestSlug: c.Slug, SettingsVersion: version, MasterCode: master.String, QuitPath: quit.String, Settings: settings}, true, nil
}

// SEBConfig loads the inputs of the contest's Config Key. ok is false while
// the master code or quit path has not been made yet, so no key can be
// computed.
func (s *Service) SEBConfig(ctx context.Context, c *Contest, baseURL string) (cfg seb.Config, ok bool, err error) {
	return sebConfigFrom(ctx, s.DB, c, baseURL)
}

// RevealSEBRunPassword returns the student's unused run password to staff and
// writes an audit row without the password in it (V300-75).
func (s *Service) RevealSEBRunPassword(ctx context.Context, c *Contest, userID int64, by Actor) (string, error) {
	var pw string
	err := s.audited(ctx, c.ID, by, AuditSEBRunReveal, func(tx *sql.Tx) (any, bool, error) {
		err := tx.QueryRowContext(ctx, `SELECT password FROM seb_runs WHERE contest_id = ? AND user_id = ? AND used_at IS NULL AND ended_at IS NULL AND password IS NOT NULL`,
			c.ID, userID).Scan(&pw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNoRunPassword
		}
		if err != nil {
			return nil, false, err
		}
		return map[string]any{"user_id": userID}, true, nil
	})
	if err != nil {
		return "", err
	}
	return pw, nil
}

// SEBRuns lists each student's latest run for the staff SEB page.
func (s *Service) SEBRuns(ctx context.Context, contestID int64) ([]SEBRunRow, int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.user_id, u.name, u.email, r.made_at, r.used_at, r.ended_at, r.password IS NOT NULL, r.key_unverified, r.seb_version, coalesce(r.session_id, ''), coalesce(ss.reconnects_used, 0), coalesce(ss.reconnect_limit, 2)
		FROM seb_runs r JOIN users u ON u.id = r.user_id LEFT JOIN seb_students ss ON ss.contest_id = r.contest_id AND ss.user_id = r.user_id
		WHERE r.contest_id = ? AND r.id = (SELECT max(id) FROM seb_runs WHERE contest_id = r.contest_id AND user_id = r.user_id)
		ORDER BY r.made_at DESC, r.id DESC LIMIT 2000`, contestID)
	if err != nil {
		return nil, 0, fmt.Errorf("seb runs: %w", err)
	}
	defer rows.Close()
	out := []SEBRunRow{}
	for rows.Next() {
		var r SEBRunRow
		var used, ended sql.NullInt64
		var unverified int
		if err := rows.Scan(&r.UserID, &r.Name, &r.Email, &r.MadeAt, &used, &ended, &r.HasPassword, &unverified, &r.SEBVersion, &r.sessionID, &r.ReconnectsUsed, &r.ReconnectLimit); err != nil {
			return nil, 0, fmt.Errorf("seb runs: %w", err)
		}
		if used.Valid {
			v := used.Int64
			r.UsedAt = &v
		}
		if ended.Valid {
			v := ended.Int64
			r.EndedAt = &v
		}
		r.KeyUnverified = unverified != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var n int
	err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM seb_runs WHERE contest_id = ? AND key_unverified = 1 AND used_at IS NOT NULL`, contestID).Scan(&n)
	return out, n, err
}

// CreateRunPassword is POST /api/contests/{slug}/seb/run-password.
func (d *Handlers) CreateRunPassword(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	made, err := d.Contests.CreateSEBRunPassword(r.Context(), c, auth.UserFrom(r.Context()).ID, req.Password)
	var rate *RunPasswordRateError
	switch {
	case errors.As(err, &rate):
		w.Header().Set("Retry-After", strconv.Itoa(int(rate.RetryAfter/time.Second)+1))
		httpx.WriteError(w, http.StatusTooManyRequests, "run_password_limit", rate.Error())
	case errors.Is(err, ErrNotSEB):
		httpx.WriteError(w, http.StatusConflict, "not_seb", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteJSON(w, http.StatusCreated, made)
	}
}

// GetRunPassword is GET /api/contests/{slug}/seb/run: the student's own
// unused run and reconnect counts, so the page can show "Open in Safe Exam
// Browser", "Link used" or "N of M reconnects left" after a reload. It never
// returns the password.
func (d *Handlers) GetRunPassword(w http.ResponseWriter, r *http.Request) {
	c, access, ok := d.studentContest(w, r)
	if !ok {
		return
	}
	if access != AccessParticipate {
		d.contestError(w, r, ErrNotFound)
		return
	}
	state, err := d.Contests.SEBStudentRun(r.Context(), c, auth.UserFrom(r.Context()).ID)
	if err != nil {
		d.internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, state)
}

// RevealRunPassword is POST /api/admin/contests/{id}/seb/{user}/run-password/reveal.
func (d *Handlers) RevealRunPassword(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	pw, err := d.Contests.RevealSEBRunPassword(r.Context(), c, userID, actor(r))
	switch {
	case errors.Is(err, ErrNoRunPassword):
		httpx.WriteError(w, http.StatusNotFound, "no_run_password", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"password": pw, "visible_for_s": int(seb.RevealWindow / time.Second)})
	}
}
