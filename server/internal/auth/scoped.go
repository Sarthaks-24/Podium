package auth

// Contest-scoped sessions for Safe Exam Browser logins (V300-19, V300-63).
// A scoped session is a normal row in sessions with scope_contest_id set. It
// is never remembered, ends like any ordinary session, and the server accepts
// it only on routes that opt in.

import (
	"context"
	"database/sql"
	"time"
)

// SessionID is the sessions.id of the session behind a cookie token.
func SessionID(token string) string { return hashToken(token) }

// StartScopedSession inserts an ordinary-length session for userID limited to
// contestID, inside tx, and returns the cookie token.
func StartScopedSession(ctx context.Context, tx *sql.Tx, userID, contestID int64, now time.Time, ip, userAgent string) (string, error) {
	token := randomToken(32)
	_, err := tx.ExecContext(ctx, `INSERT INTO sessions (id, user_id, created_at, expires_at, ip, user_agent, remember, last_seen_at, scope_contest_id)
		VALUES (?, ?, ?, ?, ?, ?, 0, NULL, ?)`,
		hashToken(token), userID, now.UnixMilli(), now.Add(SessionTTL).UnixMilli(), limit(ip, 64), limit(userAgent, 300), contestID)
	return token, err
}

// EndScopedSessions deletes every contest-scoped session of userID for
// contestID inside tx and returns their ids.
func EndScopedSessions(ctx context.Context, tx *sql.Tx, userID, contestID int64) ([]string, error) {
	return deleteSessions(ctx, tx, "user_id = ? AND scope_contest_id = ?", userID, contestID)
}
