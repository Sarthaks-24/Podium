package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Ban scopes. site refuses everything, contests every contest, contest one
// contest, battles the battles feature.
const (
	BanSite     = "site"
	BanContests = "contests"
	BanContest  = "contest"
	BanBattles  = "battles"
)

// Site audit actions for bans.
const (
	AuditBanMade   = "ban_made"
	AuditBanLifted = "ban_lifted"
)

const (
	minBanReason = 10
	maxBanReason = 500
)

// Queryer is a database or a transaction.
type Queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Ban is one row of the bans table. At, Until and LiftedAt are Unix
// milliseconds; Until is nil for a ban with no end date.
type Ban struct {
	ID            int64  `json:"id"`
	UserID        int64  `json:"user_id"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	ContestID     *int64 `json:"contest_id"`
	ContestTitle  string `json:"contest_title"`
	Reason        string `json:"reason"`
	ByEmail       string `json:"by_email"`
	At            int64  `json:"at"`
	Until         *int64 `json:"until"`
	LiftedAt      *int64 `json:"lifted_at"`
	LiftedByEmail string `json:"lifted_by_email"`
	LiftReason    string `json:"lift_reason"`
	Active        bool   `json:"active"`
}

// BanInput is what a new ban needs. Until is Unix milliseconds, nil for no
// end date. ContestID is set for the contest scope and only then.
type BanInput struct {
	Email     string
	Scope     string
	ContestID int64
	Until     *int64
	Reason    string
}

// BanFilter narrows ListBans. A zero field does not filter.
type BanFilter struct {
	Scope      string
	ActiveOnly bool
	ContestID  int64
}

const banSelect = `SELECT b.id, b.user_id, u.email, u.name, b.scope, b.contest_id, coalesce(c.title, ''),
	b.reason, coalesce(ub.email, ''), b.at, b.until, b.lifted_at, coalesce(ul.email, ''), b.lift_reason
	FROM bans b
	JOIN users u ON u.id = b.user_id
	LEFT JOIN contests c ON c.id = b.contest_id
	LEFT JOIN users ub ON ub.id = b.by_user
	LEFT JOIN users ul ON ul.id = b.lifted_by`

// liveBan is the SQL that holds for a ban in force at the Unix ms ?.
const liveBan = `b.lifted_at IS NULL AND (b.until IS NULL OR b.until > ?)`

type rowScanner interface{ Scan(dest ...any) error }

func scanBan(r rowScanner, now time.Time) (*Ban, error) {
	var b Ban
	err := r.Scan(&b.ID, &b.UserID, &b.Email, &b.Name, &b.Scope, &b.ContestID, &b.ContestTitle,
		&b.Reason, &b.ByEmail, &b.At, &b.Until, &b.LiftedAt, &b.LiftedByEmail, &b.LiftReason)
	if err == nil {
		b.Active = b.Live(now)
	}
	return &b, err
}

// banAllowed reports whether actor may make or lift a ban of scope on a
// person of role target. The route checks that an organiser organises the
// contest of a contest ban before it calls in.
func (s *Service) banAllowed(actor Actor, scope string, targetEmail string, targetRole Role) error {
	switch {
	case actor.Role != Owner && actor.Role != Admin && actor.Role != Organiser:
		return forbidden("Only staff can ban someone.")
	case actor.Role == Organiser && scope != BanContest:
		return forbidden("An organiser can only ban someone from a contest.")
	case canonical(targetEmail) == canonical(actor.Email):
		return conflict("You cannot ban yourself.")
	case s.isConfiguredOwner(targetEmail) || targetRole == Owner:
		return conflict("The owner cannot be banned.")
	case actor.Role != Owner && targetRole != Student:
		return forbidden("Only the owner can ban staff.")
	}
	return nil
}

// Ban records a ban on the account of in.Email, made by by. A site ban
// also ends the person's sessions, as disabling the account does.
func (s *Service) Ban(ctx context.Context, in BanInput, by Actor) (*Ban, error) {
	reason := strings.TrimSpace(in.Reason)
	switch {
	case in.Scope != BanSite && in.Scope != BanContests && in.Scope != BanContest && in.Scope != BanBattles:
		return nil, invalid("The ban scope must be site, contests, contest or battles.")
	case (in.Scope == BanContest) != (in.ContestID != 0):
		return nil, invalid("A contest ban needs a contest, and no other ban takes one.")
	case utf8.RuneCountInString(reason) < minBanReason || utf8.RuneCountInString(reason) > maxBanReason:
		return nil, invalid("The reason must be between 10 and 500 characters.")
	}
	now := s.now().UnixMilli()
	if in.Until != nil && *in.Until <= now {
		return nil, invalid("The end date must be in the future.")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := accountByEmail(ctx, tx, in.Email)
	if err != nil {
		var ce *ChangeError
		if errors.As(err, &ce) && ce.Kind == "not_found" {
			return nil, &ChangeError{"no_account", ce.Message}
		}
		return nil, err
	}
	if err := s.banAllowed(by, in.Scope, a.Email, a.Role); err != nil {
		return nil, err
	}
	var contest any
	if in.Scope == BanContest {
		contest = in.ContestID
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM contests WHERE id = ?", in.ContestID).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, notFound("There is no such contest.")
		}
	}
	var live int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bans b WHERE b.user_id = ? AND b.scope = ? AND b.contest_id IS ? AND `+liveBan,
		a.ID, in.Scope, contest, now).Scan(&live); err != nil {
		return nil, err
	}
	if live > 0 {
		return nil, &ChangeError{"already_banned", "This person already has that ban. Lift it first to change it."}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO bans (user_id, scope, contest_id, reason, by_user, at, until) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, in.Scope, contest, reason, by.ID, now, in.Until)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	var ended []string
	if in.Scope == BanSite {
		if ended, err = deleteSessions(ctx, tx, "user_id = ?", a.ID); err != nil {
			return nil, err
		}
	}
	var afterBanned func()
	if s.OnBanned != nil {
		if afterBanned, err = s.OnBanned(ctx, tx, a.ID, in.Scope); err != nil {
			return nil, err
		}
	}
	details := map[string]any{"ban_id": id, "scope": in.Scope, "sessions_ended": len(ended), "reason": reason}
	if in.Scope == BanContest {
		details["contest_id"] = in.ContestID
	}
	if err := s.recordSite(WithActor(ctx, by), tx, AuditBanMade, a.Email, details); err != nil {
		return nil, err
	}
	b, err := scanBan(tx.QueryRowContext(ctx, banSelect+` WHERE b.id = ?`, id), time.UnixMilli(now))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.sessionsEnded(ended)
	if afterBanned != nil {
		afterBanned()
	}
	return b, nil
}

// Lift ends a live ban early. by needs the right to make that ban.
func (s *Service) Lift(ctx context.Context, id int64, reason string, by Actor) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < minBanReason || n > maxBanReason {
		return invalid("The reason must be between 10 and 500 characters.")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	var scope, email string
	var role Role
	var contest *int64
	err = tx.QueryRowContext(ctx, `SELECT b.scope, b.contest_id, u.email, u.role FROM bans b JOIN users u ON u.id = b.user_id WHERE b.id = ? AND `+liveBan, id, now).
		Scan(&scope, &contest, &email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound("There is no live ban with that id.")
	}
	if err != nil {
		return err
	}
	if err := s.banAllowed(by, scope, email, role); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bans SET lifted_at = ?, lifted_by = ?, lift_reason = ? WHERE id = ?`, now, by.ID, reason, id); err != nil {
		return err
	}
	details := map[string]any{"ban_id": id, "scope": scope, "reason": reason}
	if contest != nil {
		details["contest_id"] = *contest
	}
	if err := s.recordSite(WithActor(ctx, by), tx, AuditBanLifted, email, details); err != nil {
		return err
	}
	return tx.Commit()
}

// GetBan returns one ban by id, whether or not it is still in force, or a
// not_found ChangeError.
func (s *Service) GetBan(ctx context.Context, id int64) (*Ban, error) {
	b, err := scanBan(s.DB.QueryRowContext(ctx, banSelect+` WHERE b.id = ?`, id), s.now())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("There is no ban with that id.")
	}
	return b, err
}

// Live reports whether the ban is in force at now.
func (b *Ban) Live(now time.Time) bool {
	return b.LiftedAt == nil && (b.Until == nil || *b.Until > now.UnixMilli())
}

// ActiveBan returns a ban in force at now that refuses userID the thing
// scope names, or nil when there is none. scope is the question, not the
// ban: site asks about signing in, contests about any contest, contest
// about the one contestID, battles about battles. A site ban answers every
// question, and a contests ban answers contests and contest. A database
// error is returned as an error and never as nil, so a caller must treat
// it as refused.
func ActiveBan(ctx context.Context, q Queryer, userID int64, scope string, contestID int64, now time.Time) (*Ban, error) {
	var cond string
	args := []any{userID, now.UnixMilli()}
	switch scope {
	case BanSite:
		cond = `b.scope = 'site'`
	case BanContests:
		cond = `b.scope IN ('site', 'contests')`
	case BanContest:
		cond = `(b.scope IN ('site', 'contests') OR (b.scope = 'contest' AND b.contest_id = ?))`
		args = append(args, contestID)
	case BanBattles:
		cond = `b.scope IN ('site', 'battles')`
	default:
		return nil, errors.New("unknown ban scope " + scope)
	}
	b, err := scanBan(q.QueryRowContext(ctx, banSelect+`
		WHERE b.user_id = ? AND `+liveBan+` AND `+cond+` ORDER BY `+widestFirst+` LIMIT 1`, args...), now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// BlockedAmong reports which userIDs have a live ban at now in any of scopes.
// A database error is returned and never treated as unblocked.
func BlockedAmong(ctx context.Context, q Queryer, userIDs []int64, now time.Time, scopes ...string) (map[int64]bool, error) {
	out := make(map[int64]bool)
	if len(userIDs) == 0 || len(scopes) == 0 {
		return out, nil
	}
	scopePlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(scopes)), ",")
	nowMs := now.UnixMilli()
	const chunk = 500
	for start := 0; start < len(userIDs); start += chunk {
		end := start + chunk
		if end > len(userIDs) {
			end = len(userIDs)
		}
		part := userIDs[start:end]
		userPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, 0, len(part)+1+len(scopes))
		for _, id := range part {
			args = append(args, id)
		}
		args = append(args, nowMs)
		for _, sc := range scopes {
			args = append(args, sc)
		}
		rows, err := q.QueryContext(ctx, `SELECT DISTINCT b.user_id FROM bans b
			WHERE b.user_id IN (`+userPlaceholders+`) AND `+liveBan+` AND b.scope IN (`+scopePlaceholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var uid int64
			if err := rows.Scan(&uid); err != nil {
				rows.Close()
				return nil, err
			}
			out[uid] = true
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListBans returns bans, newest first, with the person's email. An
// organiser sees contest bans only; a student sees nothing.
func (s *Service) ListBans(ctx context.Context, f BanFilter, by Actor) ([]Ban, error) {
	if by.Role != Owner && by.Role != Admin && by.Role != Organiser {
		return nil, forbidden("Only staff can see bans.")
	}
	now := s.now()
	q := banSelect + ` WHERE 1 = 1`
	var args []any
	if by.Role == Organiser {
		q += ` AND b.scope = 'contest'`
	}
	if f.Scope != "" {
		q += ` AND b.scope = ?`
		args = append(args, f.Scope)
	}
	if f.ContestID != 0 {
		q += ` AND b.contest_id = ?`
		args = append(args, f.ContestID)
	}
	if f.ActiveOnly {
		q += ` AND ` + liveBan
		args = append(args, now.UnixMilli())
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY b.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ban{}
	for rows.Next() {
		b, err := scanBan(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// widestFirst orders live bans for ActiveBan: the widest scope first (site,
// contests, contest, battles), then the latest end, a ban with no end
// counting as the latest, then the oldest row.
const widestFirst = `CASE b.scope WHEN 'site' THEN 0 WHEN 'contests' THEN 1 WHEN 'contest' THEN 2 ELSE 3 END, b.until IS NULL DESC, b.until DESC, b.id`

// BanNote is what a banned student may be told: the scope and the end, never
// the reason. Until is Unix ms, nil for a ban with no end.
type BanNote struct {
	Scope string `json:"scope"`
	Until *int64 `json:"until"`
}

// Note returns the part of a ban a student may see.
func (b *Ban) Note() *BanNote { return &BanNote{Scope: b.Scope, Until: b.Until} }

// BannedError is a refused sign-in under a site ban. It counts as a disabled
// account (errors.Is ErrDisabled) and carries the end for the sign-in page.
type BannedError struct{ Until *int64 }

func (e *BannedError) Error() string        { return "account banned" }
func (e *BannedError) Is(target error) bool { return target == ErrDisabled }
