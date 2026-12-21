// File seb_file.go serves the student's one-use Safe Exam Browser file from
// the link in the web UI (V300-77, V300-80, V300-81, V300-84).

package contests

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// ErrSEBFileGone answers a file token that is used or expired (HTTP 410).
var ErrSEBFileGone = errors.New("This Safe Exam Browser link was already used or has expired. Make a new run password to get a new link.")

// SEBFileFetch is the outcome of one student file request, kept in
// seb_file_fetches with the user agent and no token.
type SEBFileFetch struct {
	ID        int64
	Method    string
	Outcome   string
	UserAgent string
}

// ExpectedSEBConfigKey is the only place the contest's expected Config Key is
// computed: the SEB login check and the file token row both read it, so a
// later per-student key (v3.1.0) changes one function (V300-84). ok is false
// while the master code or quit path does not exist.
func (s *Service) ExpectedSEBConfigKey(ctx context.Context, c *Contest, baseURL string) (key string, ok bool, err error) {
	cfg, ok, err := s.SEBConfig(ctx, c, baseURL)
	if err != nil || !ok {
		return "", false, err
	}
	key, err = expectedSEBConfigKey(cfg)
	if err != nil {
		return "", false, err
	}
	return key, true, nil
}

func expectedSEBConfigKey(cfg seb.Config) (string, error) {
	return seb.ConfigKey(cfg)
}

func (s *Service) recordSEBFetch(ctx context.Context, contestID int64, userID sql.NullInt64, method, outcome, ua string) {
	nowMS := s.now().UnixMilli()
	ua = limitStr(ua, 300)
	if outcome == "gone" || outcome == "refused" {
		// Cap failed-outcome rows per student and per contest so repeated
		// requests for a used, expired or refused token cannot grow the table.
		_, _ = s.DB.ExecContext(ctx, `INSERT INTO seb_file_fetches (contest_id, user_id, method, outcome, user_agent, at)
			SELECT ?, ?, ?, ?, ?, ?
			WHERE (SELECT count(*) FROM seb_file_fetches WHERE contest_id = ? AND outcome IN ('gone', 'refused')) < ?
			  AND (? IS NULL OR (SELECT count(*) FROM seb_file_fetches WHERE contest_id = ? AND user_id = ? AND outcome IN ('gone', 'refused')) < ?)`,
			contestID, userID, method, outcome, ua, nowMS,
			contestID, seb.MaxFailedFileFetchesPerContest,
			userID, contestID, userID, seb.MaxFailedFileFetchesPerUser)
		return
	}
	// A failed audit row must not turn a refusal into a different answer.
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO seb_file_fetches (contest_id, user_id, method, outcome, user_agent, at) VALUES (?, ?, ?, ?, ?, ?)`,
		contestID, userID, method, outcome, ua, nowMS)
}

// ServeSEBFile answers a student's file request for token. A HEAD (use false)
// checks the token and leaves it alone; only a GET that serves the file
// (use true) spends it, and a refused request never does (V300-80). The user
// agent is recorded for every request and raises no flag (V300-81). It
// returns ErrNotFound for an unknown token and ErrSEBFileGone for a used or
// expired one.
func (s *Service) ServeSEBFile(ctx context.Context, c *Contest, token, method string, use bool, baseURL, ua string) ([]byte, error) {
	var runID int64
	var userID sql.NullInt64
	var exp, fetched sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, file_token_expires_at, file_fetched_at FROM seb_runs
		WHERE contest_id = ? AND file_token = ? AND ended_at IS NULL`, c.ID, token).Scan(&runID, &userID, &exp, &fetched)
	if errors.Is(err, sql.ErrNoRows) || token == "" {
		// An unknown token writes no row: the route is public, so a row per
		// guess would let anyone grow the table.
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if userID.Valid {
		ban, err := auth.ActiveBan(ctx, s.DB, userID.Int64, auth.BanContest, c.ID, s.now())
		if err != nil {
			return nil, err
		}
		if ban != nil {
			s.recordSEBFetch(ctx, c.ID, userID, method, "refused", ua)
			return nil, ErrBanned
		}
	}
	now := s.now()
	nowMS := now.UnixMilli()
	if fetched.Valid || exp.Int64 <= nowMS || now.After(c.Final().Add(seb.FileEndGrace)) {
		s.recordSEBFetch(ctx, c.ID, userID, method, "gone", ua)
		return nil, ErrSEBFileGone
	}
	if !use {
		cfg, ok, err := s.SEBConfig(ctx, c, baseURL)
		if err != nil {
			return nil, err
		}
		if !ok {
			s.recordSEBFetch(ctx, c.ID, userID, method, "refused", ua)
			return nil, ErrSEBSecretCleared
		}
		data, err := seb.Build(cfg)
		if err != nil {
			return nil, err
		}
		s.recordSEBFetch(ctx, c.ID, userID, method, "head_ok", ua)
		return data, nil
	}
	if s.sebFileBeforeTx != nil {
		s.sebFileBeforeTx()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cfg, ok, err := sebConfigFrom(ctx, tx, c, baseURL)
	if err != nil {
		return nil, err
	}
	if !ok {
		_ = tx.Rollback()
		s.recordSEBFetch(ctx, c.ID, userID, method, "refused", ua)
		return nil, ErrSEBSecretCleared
	}
	key, err := expectedSEBConfigKey(cfg)
	if err != nil {
		return nil, err
	}
	data, err := seb.Build(cfg)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE seb_runs SET file_fetched_at = ?, file_fetch_user_agent = ?, file_config_key = ?
		WHERE id = ? AND file_fetched_at IS NULL AND file_token_expires_at > ? AND ended_at IS NULL`,
		nowMS, limitStr(ua, 300), key, runID, nowMS)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		_ = tx.Rollback()
		s.recordSEBFetch(ctx, c.ID, userID, method, "gone", ua)
		return nil, ErrSEBFileGone
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contests SET seb_master_frozen_at = ? WHERE id = ? AND seb_master_frozen_at IS NULL`,
		nowMS, c.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.recordSEBFetch(ctx, c.ID, userID, method, "served", ua)
	return data, nil
}

// SEBFileFetches lists every recorded file request of a contest, newest first.
func (s *Service) SEBFileFetches(ctx context.Context, contestID int64) ([]SEBFileFetch, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, method, outcome, user_agent FROM seb_file_fetches WHERE contest_id = ? ORDER BY id DESC`, contestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SEBFileFetch
	for rows.Next() {
		var f SEBFileFetch
		if err := rows.Scan(&f.ID, &f.Method, &f.Outcome, &f.UserAgent); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ServeSEBFile is GET and HEAD /seb/{slug}/file/{token}/contest.seb. The token
// in the link is the only credential; there is no user agent check (V300-81).
func (d *Handlers) ServeSEBFile(w http.ResponseWriter, r *http.Request) {
	c, err := d.Contests.GetBySlug(r.Context(), r.PathValue("slug"))
	if err != nil && !errors.Is(err, ErrNotFound) {
		d.internalError(w, r, err)
		return
	}
	if err != nil || !c.SEBRequired || !c.Published || c.Archived {
		http.NotFound(w, r)
		return
	}
	data, err := d.Contests.ServeSEBFile(r.Context(), c, r.PathValue("token"), r.Method, r.Method == http.MethodGet, strings.TrimRight(d.BaseURL, "/"), r.UserAgent())
	switch {
	case errors.Is(err, ErrBanned):
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, ErrBanned.Error(), http.StatusForbidden)
	case errors.Is(err, ErrSEBFileGone), errors.Is(err, ErrSEBSecretCleared):
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This link was already used or has expired. Make a new run password to get a new link.", http.StatusGone)
	case errors.Is(err, ErrNotFound):
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
	case err != nil:
		w.Header().Set("Cache-Control", "no-store")
		d.internalError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/seb")
		w.Header().Set("Content-Disposition", `attachment; filename="contest.seb"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	}
}
