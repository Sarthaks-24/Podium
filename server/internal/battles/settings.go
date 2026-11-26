package battles

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/Sarthaks-24/podium/internal/auth"
)

// Site audit actions written by this package.
const (
	AuditSettingsChanged = "battles_settings_changed"
	AuditBlocked         = "battle_blocked"
	AuditUnblocked       = "battle_unblocked"
	AuditNameReset       = "battle_name_reset"
)

// Setting keys, all owned by this package.
const (
	keyPlayersMax       = "battles_players_max"
	keyDuringContest    = "battles_during_contest"
	keyLeaderboardShown = "battles_leaderboard_shown"
)

// Players per room: the default and the allowed range.
const (
	PlayersMaxDefault = 15
	PlayersMaxLow     = 2
	PlayersMaxHigh    = 15
)

// ErrPlayersMax is a players limit outside 2 to 15.
var ErrPlayersMax = errors.New("Players per room must be a whole number from 2 to 15.")

// Settings are the battle switches. Defaults: off, 15 players, allowed
// during a contest, leaderboard hidden.
type Settings struct {
	On               bool `json:"on"`
	PlayersMax       int  `json:"players_max"`
	DuringContest    bool `json:"during_contest"`
	LeaderboardShown bool `json:"leaderboard_shown"`
}

// SettingsPatch changes the settings the owner route may change. A nil
// field keeps its value.
type SettingsPatch struct {
	On            *bool `json:"on"`
	PlayersMax    *int  `json:"players_max"`
	DuringContest *bool `json:"during_contest"`
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readSettings(ctx context.Context, q queryer) (Settings, error) {
	out := Settings{PlayersMax: PlayersMaxDefault, DuringContest: true}
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM settings WHERE key IN (?, ?, ?, ?)",
		onKey, keyPlayersMax, keyDuringContest, keyLeaderboardShown)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		switch k {
		case onKey:
			out.On = v == "1"
		case keyDuringContest:
			out.DuringContest = v != "0"
		case keyLeaderboardShown:
			out.LeaderboardShown = v == "1"
		case keyPlayersMax:
			// A stored value outside the range is ignored.
			if n, err := strconv.Atoi(v); err == nil && n >= PlayersMaxLow && n <= PlayersMaxHigh {
				out.PlayersMax = n
			}
		}
	}
	return out, rows.Err()
}

// Settings reads the battle settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return readSettings(ctx, s.DB)
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// SetSettings applies a partial update and writes one site audit row naming
// the keys that changed. A patch that changes nothing writes nothing.
func (s *Service) SetSettings(ctx context.Context, p SettingsPatch) (Settings, error) {
	if p.PlayersMax != nil && (*p.PlayersMax < PlayersMaxLow || *p.PlayersMax > PlayersMaxHigh) {
		return Settings{}, ErrPlayersMax
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	cur, err := readSettings(ctx, tx)
	if err != nil {
		return Settings{}, err
	}
	next := cur
	changed := map[string]any{}
	put := func(key, value string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, s.now().UnixMilli())
		return err
	}
	if p.On != nil && *p.On != cur.On {
		next.On = *p.On
		changed[onKey] = next.On
		if err := put(onKey, flag(next.On)); err != nil {
			return Settings{}, err
		}
	}
	if p.PlayersMax != nil && *p.PlayersMax != cur.PlayersMax {
		next.PlayersMax = *p.PlayersMax
		changed[keyPlayersMax] = next.PlayersMax
		if err := put(keyPlayersMax, strconv.Itoa(next.PlayersMax)); err != nil {
			return Settings{}, err
		}
	}
	if p.DuringContest != nil && *p.DuringContest != cur.DuringContest {
		next.DuringContest = *p.DuringContest
		changed[keyDuringContest] = next.DuringContest
		if err := put(keyDuringContest, flag(next.DuringContest)); err != nil {
			return Settings{}, err
		}
	}
	if len(changed) == 0 {
		return cur, nil
	}
	if err := auth.RecordSite(ctx, tx, s.now(), AuditSettingsChanged, "", changed); err != nil {
		return Settings{}, err
	}
	return next, tx.Commit()
}
