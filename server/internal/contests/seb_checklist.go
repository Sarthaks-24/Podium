package contests

// Pre-start Safe Exam Browser master code checklist (v3.0.0 stage H7, F9):
// records an organiser's one-click confirmation that they have the contest's
// master code before the exam starts, using the existing contest_audit table.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/Sarthaks-24/podium/internal/httpx"
)

// AuditSEBMasterConfirmed records an organiser confirming they hold the
// contest's master code before a Safe Exam Browser contest starts. Details
// never carry the master code itself.
const AuditSEBMasterConfirmed = "seb_master_confirmed"

// SEBChecklistConfirmation is the latest master-code confirmation recorded for
// a Safe Exam Browser contest.
type SEBChecklistConfirmation struct {
	ConfirmedAt int64  `json:"confirmed_at"`
	ConfirmedBy string `json:"confirmed_by"`
}

// ConfirmSEBMasterCode records an organiser's confirmation that they have the
// contest's master code and writes an AuditSEBMasterConfirmed audit row.
func (s *Service) ConfirmSEBMasterCode(ctx context.Context, c *Contest, by Actor) (SEBChecklistConfirmation, error) {
	nowMS := s.now().UnixMilli()
	err := s.audited(ctx, c.ID, by, AuditSEBMasterConfirmed, func(tx *sql.Tx) (any, bool, error) {
		var req int
		if err := tx.QueryRowContext(ctx, `SELECT seb_required FROM contests WHERE id = ?`, c.ID).Scan(&req); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, ErrNotFound
			}
			return nil, false, err
		}
		if req == 0 {
			return nil, false, ErrNotSEB
		}
		return map[string]any{}, true, nil
	})
	if err != nil {
		return SEBChecklistConfirmation{}, err
	}
	return SEBChecklistConfirmation{ConfirmedAt: nowMS, ConfirmedBy: by.Email}, nil
}

// SEBMasterConfirmed returns the most recent master-code checklist confirmation
// for contestID from contest_audit, or nil when none is recorded.
func (s *Service) SEBMasterConfirmed(ctx context.Context, contestID int64) (*SEBChecklistConfirmation, error) {
	var out SEBChecklistConfirmation
	err := s.DB.QueryRowContext(ctx, `SELECT created_at, actor_email FROM contest_audit
		WHERE contest_id = ? AND action = ? ORDER BY id DESC LIMIT 1`, contestID, AuditSEBMasterConfirmed).
		Scan(&out.ConfirmedAt, &out.ConfirmedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ConfirmSEBMasterCode is POST /api/admin/contests/{id}/seb/checklist.
func (d *Handlers) ConfirmSEBMasterCode(w http.ResponseWriter, r *http.Request) {
	c, ok := d.OrganisedContest(w, r)
	if !ok {
		return
	}
	res, err := d.Contests.ConfirmSEBMasterCode(r.Context(), c, actor(r))
	if err != nil {
		d.contestError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
