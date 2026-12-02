package battles

import (
	"context"
	"database/sql"
	"errors"
)

// maxReason is the longest reason kept, in bytes.
const maxReason = 200

// studentEmail returns the email of the student, or ErrNoStudent.
func studentEmail(ctx context.Context, tx *sql.Tx, userID int64) (string, error) {
	var email string
	err := tx.QueryRowContext(ctx, "SELECT email FROM users WHERE id = ? AND role = 'student'", userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoStudent
	}
	return email, err
}
