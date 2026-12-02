package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/db"
	"github.com/Sarthaks-24/podium/internal/problems"
)

const acceptLockRefusal = "something has the database open (podium-server, Litestream, the nightly backup or a sqlite3 shell); stop it and run this again"

type battleDraftStatus struct {
	ID          int64
	Slug        string
	Title       string
	Allowed     bool
	Validated   bool
	Archived    bool
	Deleted     bool
	Topics      []string
	AIDraft     bool
	Accepted    bool
	ContentHash string
}

func battleAIDraftsCmd(args []string, out io.Writer) int {
	fs := flag.NewFlagSet("battle-ai-drafts", flag.ContinueOnError)
	fs.SetOutput(out)
	dbPath := fs.String("db", envOr("PODIUM_DB_PATH", "data/podium.db"), "SQLite database of the server")
	idsPath := fs.String("ids", "", "check one problem id per line")
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: podium-server battle-ai-drafts -db PATH [-ids FILE]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 2
	}
	if _, err := os.Stat(*dbPath); err != nil {
		fmt.Fprintf(out, "battle-ai-drafts: %v\n", err)
		return 2
	}
	var ids []int64
	if *idsPath != "" {
		var err error
		ids, err = readProblemIDs(*idsPath)
		if err != nil {
			fmt.Fprintf(out, "battle-ai-drafts: read ids: %v\n", err)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	readPath := "file:" + filepath.ToSlash(*dbPath) + "?mode=ro&_pragma=busy_timeout(5000)"
	d, err := sql.Open("sqlite", readPath)
	if err != nil {
		fmt.Fprintf(out, "battle-ai-drafts: open database: %v\n", err)
		return 2
	}
	d.SetMaxOpenConns(1)
	defer d.Close()
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fmt.Fprintf(out, "battle-ai-drafts: read database: %v\n", err)
		return 2
	}
	defer tx.Rollback()
	problems, err := readBattleDraftStatus(ctx, tx)
	if err != nil {
		fmt.Fprintf(out, "battle-ai-drafts: read problems: %v\n", err)
		return 2
	}
	if err := tx.Commit(); err != nil {
		fmt.Fprintf(out, "battle-ai-drafts: finish read: %v\n", err)
		return 2
	}
	byID := make(map[int64]battleDraftStatus, len(problems))
	var unaccepted []battleDraftStatus
	for _, p := range problems {
		byID[p.ID] = p
		if p.Allowed && p.AIDraft && !p.Accepted {
			unaccepted = append(unaccepted, p)
		}
	}
	if *idsPath == "" {
		fmt.Fprintln(out, "ID\tSlug\tTitle\tValidated")
		for _, p := range unaccepted {
			validated := "no"
			if p.Validated {
				validated = "yes"
			}
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", p.ID, p.Slug, p.Title, validated)
		}
		return 0
	}
	var stay, leave []int64
	for _, id := range ids {
		p, ok := byID[id]
		if ok && p.eligible() {
			stay = append(stay, id)
		} else {
			leave = append(leave, id)
		}
	}
	fmt.Fprintf(out, "%d stay in battles (accepted from your list), %d leave\n", len(stay), len(leave))
	fmt.Fprintf(out, "stay: %s\nleave: %s\n", formatProblemIDs(stay), formatProblemIDs(leave))
	for _, p := range unaccepted {
		validated := "no"
		if p.Validated {
			validated = "yes"
		}
		fmt.Fprintf(out, "unaccepted: %d\t%s\t%s\tvalidated %s\n", p.ID, p.Slug, p.Title, validated)
	}
	if len(leave) > 0 {
		return 1
	}
	return 0
}

func (p battleDraftStatus) eligible() bool {
	return p.Allowed && len(p.Topics) > 0 && p.Validated && !p.Archived && !p.Deleted && (!p.AIDraft || p.Accepted)
}

func readBattleDraftStatus(ctx context.Context, d *sql.Tx) ([]battleDraftStatus, error) {
	var hasAcceptances bool
	if err := d.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'problem_acceptances')`).Scan(&hasAcceptances); err != nil {
		return nil, err
	}
	rows, err := d.QueryContext(ctx, `SELECT id, slug, title, battle_allowed,
		coalesce(validated_hash = content_hash, 0), archived, deleted, battle_topics,
		tags, origin, solution_by_person, content_hash
		FROM problems ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var all []battleDraftStatus
	for rows.Next() {
		var p battleDraftStatus
		var topicsJSON, tagsJSON, origin string
		var solutionByPerson bool
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Allowed, &p.Validated, &p.Archived, &p.Deleted,
			&topicsJSON, &tagsJSON, &origin, &solutionByPerson, &p.ContentHash); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(topicsJSON), &p.Topics); err != nil {
			p.Topics = nil
		}
		p.AIDraft, err = problems.IsAIDraft(tagsJSON, origin, solutionByPerson)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("problem %d has invalid tags: %w", p.ID, err)
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if hasAcceptances {
		for i := range all {
			if !all[i].AIDraft {
				continue
			}
			accepted, err := problems.Accepted(ctx, d, all[i].ID, all[i].ContentHash)
			if err != nil {
				return nil, err
			}
			all[i].Accepted = accepted
		}
	}
	return all, nil
}

func acceptAIDraftsCmd(args []string, out io.Writer) int {
	fs := flag.NewFlagSet("accept-ai-drafts", flag.ContinueOnError)
	fs.SetOutput(out)
	dbPath := fs.String("db", envOr("PODIUM_DB_PATH", "data/podium.db"), "SQLite database of the server")
	idsPath := fs.String("ids", "", "file with one problem id per line")
	reason := fs.String("reason", "", "why these drafts are accepted")
	by := fs.String("by", "", "active owner or admin email recorded as the actor")
	migrate := fs.Bool("migrate", false, "migrate a stopped database before accepting")
	testsDir := fs.String("tests", defaultTestsDir(), "test files directory used by the check after migration")
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: podium-server accept-ai-drafts -db PATH -ids FILE -reason TEXT -by EMAIL [-migrate -tests DIR]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 2
	}
	if *idsPath == "" || strings.TrimSpace(*by) == "" {
		fs.Usage()
		return 2
	}
	if err := problems.ValidateAcceptanceReason(*reason); err != nil {
		fmt.Fprintf(out, "accept-ai-drafts: %v\n", err)
		return 2
	}
	ids, err := readProblemIDs(*idsPath)
	if err != nil {
		fmt.Fprintf(out, "accept-ai-drafts: read ids: %v\n", err)
		return 2
	}
	if _, err := os.Stat(*dbPath); err != nil {
		fmt.Fprintf(out, "accept-ai-drafts: %v\n", err)
		return 2
	}
	if *migrate {
		info, err := os.Stat(*testsDir)
		if err != nil {
			fmt.Fprintf(out, "accept-ai-drafts: tests directory %q: %v\n", *testsDir, err)
			return 2
		}
		if !info.IsDir() {
			fmt.Fprintf(out, "accept-ai-drafts: tests path %q is not a directory\n", *testsDir)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var d *sql.DB
	if *migrate {
		d, err = db.OpenExclusive(ctx, *dbPath)
	} else {
		d, err = db.Open(ctx, *dbPath)
	}
	if err != nil {
		if *migrate && errors.Is(err, db.ErrInUse) {
			fmt.Fprintln(out, acceptLockRefusal)
			return 2
		}
		fmt.Fprintf(out, "accept-ai-drafts: open database: %v\n", err)
		return 2
	}
	defer d.Close()
	actor, err := acceptanceActor(ctx, d, *by)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fmt.Fprintln(out, "accept-ai-drafts: -by must name an active owner or admin account")
		} else {
			fmt.Fprintf(out, "accept-ai-drafts: find actor: %v\n", err)
		}
		return 2
	}
	if *migrate {
		applied, err := db.Migrate(ctx, d)
		if err != nil {
			fmt.Fprintf(out, "accept-ai-drafts: migrate: %v\n", err)
			return 2
		}
		if len(applied) > 0 {
			fmt.Fprintf(out, "migrations applied: %s\n", strings.Join(applied, ", "))
		}
		if code := checkCmdWithDB([]string{"-db", *dbPath, "-tests", *testsDir}, out, d); code != 0 {
			fmt.Fprintf(out, "accept-ai-drafts: database check failed with exit %d\n", code)
			return 2
		}
	}
	accepted, refused, err := (&problems.Service{DB: d}).Accept(auth.WithActor(ctx, actor), ids, *reason, actor.ID)
	if err != nil {
		fmt.Fprintf(out, "accept-ai-drafts: %v\n", err)
		return 2
	}
	if len(accepted) == 0 {
		fmt.Fprintln(out, "accepted: none")
	}
	for _, id := range accepted {
		fmt.Fprintf(out, "accepted: %d\n", id)
	}
	code := 0
	for _, r := range refused {
		if r.Code == "already_accepted" {
			fmt.Fprintf(out, "already_accepted: %d\n", r.ID)
			continue
		}
		fmt.Fprintf(out, "refused: %d %s\n", r.ID, r.Code)
		code = 1
	}
	return code
}

func acceptanceActor(ctx context.Context, d *sql.DB, email string) (auth.Actor, error) {
	var actor auth.Actor
	err := d.QueryRowContext(ctx, `SELECT id, email, role FROM users
		WHERE email = ? COLLATE NOCASE AND disabled = 0 AND role IN ('owner', 'admin')
		ORDER BY id LIMIT 1`, strings.TrimSpace(email)).Scan(&actor.ID, &actor.Email, &actor.Role)
	return actor, err
}

func readProblemIDs(path string) ([]int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(string(b), "\uFEFF")))
	seen := make(map[int64]bool)
	var ids []int64
	for line := 1; scanner.Scan(); line++ {
		value := strings.TrimSpace(scanner.Text())
		if value == "" || strings.HasPrefix(value, "#") {
			continue
		}
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id < 1 {
			return nil, fmt.Errorf("line %d must contain a positive problem id", line)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no problem ids in %s", path)
	}
	return ids, nil
}

func formatProblemIDs(ids []int64) string {
	if len(ids) == 0 {
		return "none"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ", ")
}
