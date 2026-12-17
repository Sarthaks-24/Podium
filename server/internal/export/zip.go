package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, ErrTooLarge
	}
	return l.buf.Write(p)
}

func langExt(lang string) string {
	switch lang {
	case "cpp17":
		return "cpp"
	case "java21":
		return "java"
	case "python3":
		return "py"
	case "node22":
		return "js"
	default:
		return "txt"
	}
}

func safeSeg(s, fallback string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "..", "_")
	if s == "" || s == "." {
		return fallback
	}
	return s
}

func csvNeutralize(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

func csvCell(v any) string {
	if s, ok := v.(string); ok {
		return csvNeutralize(s)
	}
	return cell(v)
}

func cell(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func writeCSVEntry(zw *zip.Writer, name string, header []string, rows [][]string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		if err := cw.Write(r); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func writeTextEntry(zw *zip.Writer, name, body string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(body))
	return err
}

func buildZip(ordered []string, sections map[string]any, limit int) ([]byte, error) {
	lb := &limitedBuffer{max: limit}
	zw := zip.NewWriter(lb)

	for _, sec := range ordered {
		val := sections[sec]
		if err := writeSectionZip(zw, sec, val); err != nil {
			zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if lb.buf.Len() > limit {
		return nil, ErrTooLarge
	}
	return lb.buf.Bytes(), nil
}

func writeSectionZip(zw *zip.Writer, sec string, val any) error {
	switch sec {
	case SectionProfile:
		m := val.(map[string]any)
		acct := m["account"].(map[string]any)
		sessions := m["sessions"].([]map[string]any)
		header := []string{"kind", "id", "email", "name", "role", "disabled", "created_at", "last_login_at", "theme", "verdicts", "leaderboards_hidden", "expires_at", "remember", "last_seen_at"}
		rows := [][]string{{
			"account", csvCell(acct["id"]), csvCell(acct["email"]), csvCell(acct["name"]), csvCell(acct["role"]),
			csvCell(acct["disabled"]), csvCell(acct["created_at"]), csvCell(acct["last_login_at"]),
			csvCell(acct["theme"]), csvCell(acct["verdicts"]), csvCell(acct["leaderboards_hidden"]),
			"", "", "",
		}}
		for _, s := range sessions {
			rows = append(rows, []string{
				"session", "", "", "", "", "", csvCell(s["created_at"]), "", "", "", "",
				csvCell(s["expires_at"]), csvCell(s["remember"]), csvCell(s["last_seen_at"]),
			})
		}
		return writeCSVEntry(zw, "profile.csv", header, rows)

	case SectionContests:
		m := val.(map[string]any)
		header := []string{
			"kind", "contest_id", "contest_slug", "contest_title",
			"started_at", "honour_accepted_at", "minutes",
			"problem_id", "problem_slug", "problem_label", "best_score", "max_score", "submissions",
			"place", "field", "points", "removed_at", "updated_at",
			"adjustment_id", "delta", "at",
		}
		var rows [][]string
		for _, r := range m["starts"].([]map[string]any) {
			rows = append(rows, []string{
				"start", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), csvCell(r["contest_title"]),
				csvCell(r["started_at"]), csvCell(r["honour_accepted_at"]), "",
				"", "", "", "", "", "", "", "", "", "", "", "", "", "",
			})
		}
		for _, r := range m["extensions"].([]map[string]any) {
			rows = append(rows, []string{
				"extension", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), csvCell(r["contest_title"]),
				"", "", csvCell(r["minutes"]),
				"", "", "", "", "", "", "", "", "", "", "", "", "", "",
			})
		}
		for _, r := range m["results"].([]map[string]any) {
			rows = append(rows, []string{
				"result", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), csvCell(r["contest_title"]),
				"", "", "",
				csvCell(r["problem_id"]), csvCell(r["problem_slug"]), csvCell(r["problem_label"]),
				csvCell(r["best_score"]), csvCell(r["max_score"]), csvCell(r["submissions"]),
				"", "", "", "", "", "", "", "",
			})
		}
		for _, r := range m["points_awards"].([]map[string]any) {
			rows = append(rows, []string{
				"points_award", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), csvCell(r["contest_title"]),
				"", "", "", "", "", "", "", "", "",
				csvCell(r["place"]), csvCell(r["field"]), csvCell(r["points"]), csvCell(r["removed_at"]), csvCell(r["updated_at"]),
				"", "", "",
			})
		}
		for _, r := range m["points_adjustments"].([]map[string]any) {
			rows = append(rows, []string{
				"points_adjustment", "", "", "", "", "", "", "", "", "", "", "", "",
				"", "", "", "", "",
				csvCell(r["id"]), csvCell(r["delta"]), csvCell(r["at"]),
			})
		}
		return writeCSVEntry(zw, "contests.csv", header, rows)

	case SectionBans:
		return writeFlatCSV(zw, "bans.csv", qBans.columns, val.([]map[string]any))

	case SectionDrafts:
		return writeFlatCSV(zw, "drafts.csv", qDrafts.columns, val.([]map[string]any))

	case SectionQuestions:
		return writeFlatCSV(zw, "questions.csv", qQuestions.columns, val.([]map[string]any))

	case SectionSubmissions:
		subs := val.([]map[string]any)
		header := []string{
			"id", "contest_id", "contest_slug", "problem_label", "problem_id", "problem_slug",
			"kind", "language", "state", "verdict", "score", "max_score",
			"max_time_ms", "max_memory_kb", "practice", "created_at", "judged_at",
			"sample_tests", "code_path",
		}
		rows := make([][]string, 0, len(subs))
		for _, sub := range subs {
			codePath := submissionCodePath(sub)
			var sampleParts []string
			if st, ok := sub["sample_tests"].([]map[string]any); ok {
				for _, t := range st {
					sampleParts = append(sampleParts, fmt.Sprintf("%s:%s", cell(t["idx"]), cell(t["verdict"])))
				}
			}
			rows = append(rows, []string{
				csvCell(sub["id"]), csvCell(sub["contest_id"]), csvCell(sub["contest_slug"]), csvCell(sub["problem_label"]),
				csvCell(sub["problem_id"]), csvCell(sub["problem_slug"]), csvCell(sub["kind"]), csvCell(sub["language"]),
				csvCell(sub["state"]), csvCell(sub["verdict"]), csvCell(sub["score"]), csvCell(sub["max_score"]),
				csvCell(sub["max_time_ms"]), csvCell(sub["max_memory_kb"]), csvCell(sub["practice"]),
				csvCell(sub["created_at"]), csvCell(sub["judged_at"]),
				csvNeutralize(strings.Join(sampleParts, ";")), csvNeutralize(codePath),
			})
			if err := writeTextEntry(zw, codePath, cell(sub["source"])); err != nil {
				return err
			}
		}
		return writeCSVEntry(zw, "submissions.csv", header, rows)

	case SectionBattles:
		m := val.(map[string]any)
		header := []string{
			"kind", "name", "rating", "battles", "streak", "best_streak",
			"room_id", "state", "topics", "difficulty", "problem_count", "minutes", "rated",
			"created_at", "started_at", "ended_at", "joined_at", "left_at", "gave_up_at", "player_count",
			"before", "after", "place", "weight_note",
			"id", "position", "problem_id", "problem_slug", "submission_kind", "language", "judged_at", "verdict", "solved",
			"at", "updated_at", "code_path",
		}
		var rows [][]string
		if n, ok := m["name"].(map[string]any); ok && n != nil {
			rows = append(rows, []string{
				"name", csvCell(n["name"]), "", "", "", "",
				"", "", "", "", "", "", "", "", "", "", "", "", "", "",
				"", "", "", "", "", "", "", "", "", "", "", "", "", "", csvCell(n["updated_at"]), "",
			})
		}
		if r, ok := m["rating"].(map[string]any); ok && r != nil {
			rows = append(rows, []string{
				"rating", "", csvCell(r["rating"]), csvCell(r["battles"]), csvCell(r["streak"]), csvCell(r["best_streak"]),
				"", "", "", "", "", "", "", "", "", "", "", "", "", "",
				"", "", "", "", "", "", "", "", "", "", "", "", "", "", csvCell(r["updated_at"]), "",
			})
		}
		for _, r := range m["rooms"].([]map[string]any) {
			rows = append(rows, []string{
				"room", "", "", "", "", "",
				csvCell(r["room_id"]), csvCell(r["state"]), csvCell(r["topics"]), csvCell(r["difficulty"]),
				csvCell(r["problem_count"]), csvCell(r["minutes"]), csvCell(r["rated"]),
				csvCell(r["created_at"]), csvCell(r["started_at"]), csvCell(r["ended_at"]),
				csvCell(r["joined_at"]), csvCell(r["left_at"]), csvCell(r["gave_up_at"]), csvCell(r["player_count"]),
				"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "",
			})
		}
		for _, r := range m["rating_changes"].([]map[string]any) {
			rows = append(rows, []string{
				"rating_change", "", "", "", "", "",
				csvCell(r["room_id"]), "", "", "", "", "", "", "", csvCell(r["room_started_at"]), "", "", "", "", "",
				csvCell(r["before"]), csvCell(r["after"]), csvCell(r["place"]), csvCell(r["weight_note"]),
				"", "", "", "", "", "", "", "", "", "", "", "",
			})
		}
		for _, r := range m["rating_adjustments"].([]map[string]any) {
			rows = append(rows, []string{
				"rating_adjustment", "", "", "", "", "",
				"", "", "", "", "", "", "", "", "", "", "", "", "", "",
				csvCell(r["before"]), csvCell(r["after"]), "", "",
				csvCell(r["id"]), "", "", "", "", "", "", "", "", csvCell(r["at"]), "", "",
			})
		}
		for _, sub := range m["submissions"].([]map[string]any) {
			codePath := fmt.Sprintf("code/battle-%s/%s/%s.%s",
				safeSeg(cell(sub["room_id"]), "0"),
				safeSeg(cell(sub["position"]), "0"),
				safeSeg(cell(sub["id"]), "0"),
				langExt(cell(sub["language"])),
			)
			rows = append(rows, []string{
				"submission", "", "", "", "", "",
				csvCell(sub["room_id"]), "", "", "", "", "", "",
				csvCell(sub["created_at"]), "", "", "", "", "", "",
				"", "", "", "",
				csvCell(sub["id"]), csvCell(sub["position"]), csvCell(sub["problem_id"]), csvCell(sub["problem_slug"]),
				csvCell(sub["kind"]), csvCell(sub["language"]), csvCell(sub["judged_at"]), csvCell(sub["verdict"]), csvCell(sub["solved"]),
				"", "", csvNeutralize(codePath),
			})
			if err := writeTextEntry(zw, codePath, cell(sub["source"])); err != nil {
				return err
			}
		}
		return writeCSVEntry(zw, "battles.csv", header, rows)

	case SectionIntegrity:
		m := val.(map[string]any)
		header := []string{"kind", "id", "contest_id", "contest_slug", "contest_title", "problem_id", "problem_slug", "event_kind", "size", "created_at", "decision", "decided_at", "page_w", "page_h", "screen_w", "screen_h", "state"}
		var rows [][]string
		for _, r := range m["events"].([]map[string]any) {
			rows = append(rows, []string{
				"event", csvCell(r["id"]), csvCell(r["contest_id"]), csvCell(r["contest_slug"]), "",
				csvCell(r["problem_id"]), csvCell(r["problem_slug"]), csvCell(r["kind"]), csvCell(r["size"]), csvCell(r["created_at"]),
				"", "", "", "", "", "", "",
			})
		}
		for _, r := range m["cases"].([]map[string]any) {
			rows = append(rows, []string{
				"case", csvCell(r["id"]), csvCell(r["contest_id"]), csvCell(r["contest_slug"]), csvCell(r["contest_title"]),
				"", "", "", "", "",
				csvCell(r["decision"]), csvCell(r["decided_at"]), "", "", "", "", "",
			})
		}
		for _, r := range m["exam_exits"].([]map[string]any) {
			rows = append(rows, []string{
				"exam_exit", "", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), "",
				"", "", "exam_exit", "", csvCell(r["at"]),
				"", "", "", "", "", "", "",
			})
		}
		for _, r := range m["exam_signals"].([]map[string]any) {
			rows = append(rows, []string{
				"exam_signal", csvCell(r["id"]), csvCell(r["contest_id"]), csvCell(r["contest_slug"]), "",
				"", "", csvCell(r["kind"]), "", csvCell(r["at"]),
				"", "", "", "", "", "", "",
			})
		}
		for _, r := range m["exam_flags"].([]map[string]any) {
			rows = append(rows, []string{
				"exam_flag", "", csvCell(r["contest_id"]), csvCell(r["contest_slug"]), "",
				"", "", csvCell(r["kind"]), "", csvCell(r["at"]),
				"", "", csvCell(r["page_w"]), csvCell(r["page_h"]), csvCell(r["screen_w"]), csvCell(r["screen_h"]), csvCell(r["state"]),
			})
		}
		return writeCSVEntry(zw, "integrity.csv", header, rows)

	default:
		return fmt.Errorf("%w: %q", ErrInvalidSection, sec)
	}
}

func writeFlatCSV(zw *zip.Writer, name string, cols []string, items []map[string]any) error {
	rows := make([][]string, 0, len(items))
	for _, it := range items {
		row := make([]string, len(cols))
		for i, c := range cols {
			row[i] = csvCell(it[c])
		}
		rows = append(rows, row)
	}
	return writeCSVEntry(zw, name, cols, rows)
}

func submissionCodePath(sub map[string]any) string {
	id := safeSeg(cell(sub["id"]), "0")
	ext := langExt(cell(sub["language"]))
	cSlug := cell(sub["contest_slug"])
	practice, _ := sub["practice"].(int64)
	if sub["contest_id"] != nil && cSlug != "" && practice == 0 {
		label := safeSeg(cell(sub["problem_label"]), safeSeg(cell(sub["problem_slug"]), "problem"))
		return fmt.Sprintf("code/contest-%s/%s/%s.%s", safeSeg(cSlug, "contest"), label, id, ext)
	}
	return fmt.Sprintf("code/practice/%s/%s.%s", safeSeg(cell(sub["problem_slug"]), "problem"), id, ext)
}
