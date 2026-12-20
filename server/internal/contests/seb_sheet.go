package contests

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/Sarthaks-24/podium/internal/httpx"
	"github.com/Sarthaks-24/podium/internal/seb"
)

// ErrNoSEBStudent means the student has never signed in to Safe Exam Browser
// for this contest, so there is no reconnect count to change.
var ErrNoSEBStudent = errors.New("This student has not signed in to Safe Exam Browser yet.")

// ErrReconnectLimitMax refuses raising the reconnect limit past seb.MaxReconnectLimit.
var ErrReconnectLimitMax = errors.New("This student already has the most reconnects allowed. Switch them to browser mode instead.")

// RaiseSEBReconnects gives one student one more reconnect and writes an
// AuditSEBReconnectRaise row with the old and new limit. It returns the new limit.
func (s *Service) RaiseSEBReconnects(ctx context.Context, c *Contest, userID int64, by Actor) (int, error) {
	var limit int
	err := s.audited(ctx, c.ID, by, AuditSEBReconnectRaise, func(tx *sql.Tx) (any, bool, error) {
		var old int
		err := tx.QueryRowContext(ctx, `SELECT reconnect_limit FROM seb_students WHERE contest_id = ? AND user_id = ?`, c.ID, userID).Scan(&old)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNoSEBStudent
		}
		if err != nil {
			return nil, false, err
		}
		if old >= seb.MaxReconnectLimit {
			return nil, false, ErrReconnectLimitMax
		}
		limit = old + 1
		if _, err := tx.ExecContext(ctx, `UPDATE seb_students SET reconnect_limit = ? WHERE contest_id = ? AND user_id = ?`, limit, c.ID, userID); err != nil {
			return nil, false, err
		}
		return map[string]any{"user_id": userID, "from": old, "to": limit}, true, nil
	})
	return limit, err
}

// SEBSheet is the data of the printable organiser sheet. It holds the master
// code, so it is secret: it is never logged and the audit row has no code.
type SEBSheet struct {
	Title          string `json:"title"`
	Slug           string `json:"slug"`
	MasterCode     string `json:"master_code"`
	StartsAt       int64  `json:"starts_at"`
	EndsAt         int64  `json:"ends_at"`
	ReconnectLimit int    `json:"reconnect_limit"`
}

// OpenSEBSheet returns the organiser sheet data and writes an AuditSEBSheetOpen
// row in the same transaction.
func (s *Service) OpenSEBSheet(ctx context.Context, c *Contest, by Actor) (SEBSheet, error) {
	out := SEBSheet{Title: c.Title, Slug: c.Slug, StartsAt: c.Schedule.StartsAt.UnixMilli(), EndsAt: c.Schedule.Close().UnixMilli(), ReconnectLimit: seb.DefaultReconnectLimit}
	err := s.audited(ctx, c.ID, by, AuditSEBSheetOpen, func(tx *sql.Tx) (any, bool, error) {
		var req int
		var code sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT seb_required, seb_master_code FROM contests WHERE id = ?`, c.ID).Scan(&req, &code); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if req == 0 {
			return nil, false, ErrNotSEB
		}
		if !code.Valid || code.String == "" {
			return nil, false, ErrSEBSecretCleared
		}
		out.MasterCode = code.String
		return map[string]any{}, true, nil
	})
	return out, err
}

// RaiseSEBReconnects is POST /api/admin/contests/{id}/seb/{user}/reconnects/raise.
func (d *Handlers) RaiseSEBReconnects(w http.ResponseWriter, r *http.Request) {
	c, userID, ok := d.examUser(w, r)
	if !ok {
		return
	}
	limit, err := d.Contests.RaiseSEBReconnects(r.Context(), c, userID, actor(r))
	switch {
	case errors.Is(err, ErrNoSEBStudent):
		httpx.WriteError(w, http.StatusNotFound, "no_seb_student", err.Error())
	case errors.Is(err, ErrReconnectLimitMax):
		httpx.WriteError(w, http.StatusConflict, "reconnect_limit_max", err.Error())
	case err != nil:
		d.contestError(w, r, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"reconnect_limit": limit})
	}
}

// OpenSEBSheet is POST /api/admin/contests/{id}/seb/sheet.
func (d *Handlers) OpenSEBSheet(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	sheet, err := d.Contests.OpenSEBSheet(r.Context(), c, actor(r))
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, sheet)
}
