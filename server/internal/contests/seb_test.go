package contests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/events"
	"github.com/Sarthaks-24/podium/internal/seb"
)

func sebRig(t *testing.T, mutate func(*Edit)) (*svcRig, *Contest) {
	t.Helper()
	r := newSvc(t)
	c := r.contest(t, func(e *Edit) {
		e.Exam.ExamMode = true
		e.SEBRequired = true
		if mutate != nil {
			mutate(e)
		}
	})
	return r, c
}

func TestSEBRequiredNeedsExamMode(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()

	// Create refuses seb_required with exam_mode off.
	_, err := r.svc.Create(ctx, Edit{
		Title: "Bad SEB", StartsAt: at(0), EndsAt: at(120), PracticeAfterEnd: true,
		MinGapS: 30, MaxPerProblem: 15, Languages: []string{"cpp17"}, SEBRequired: true,
	}, 1, "")
	if fe, ok := err.(FieldErrors); !ok || fe["seb_required"] == "" {
		t.Fatalf("create seb_required without exam_mode: %v", err)
	}

	// Update refuses turning seb_required on while exam_mode is off.
	c := r.contest(t, nil)
	_, err = r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) { e.SEBRequired = true }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["seb_required"] == "" {
		t.Fatalf("update seb_required without exam_mode: %v", err)
	}

	// Saving SEB with exam_mode on succeeds and forces the exam options on.
	u, err := r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) {
		e.SEBRequired = true
		e.Exam.ExamMode = true
	}), owner)
	if err != nil || !u.SEBRequired || !u.Exam.ExamMode || !u.Exam.FullScreen || !u.Exam.BlockPaste || !u.Exam.BlockCopy {
		t.Fatalf("update seb_required with exam_mode: err=%v c=%+v", err, u)
	}

	// Turning exam_mode off while seb_required stays on is refused.
	_, err = r.svc.Update(ctx, c.ID, examEdit(u, func(e *Edit) { e.Exam.ExamMode = false }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["seb_required"] == "" {
		t.Fatalf("turning exam_mode off while seb_required is on: %v", err)
	}

	// Turning both off before start is allowed.
	off, err := r.svc.Update(ctx, c.ID, examEdit(u, func(e *Edit) {
		e.Exam.ExamMode = false
		e.SEBRequired = false
	}), owner)
	if err != nil || off.SEBRequired || off.Exam.ExamMode {
		t.Fatalf("turning both off before start: err=%v seb=%v exam=%v", err, off != nil && off.SEBRequired, off != nil && off.Exam.ExamMode)
	}
}

func TestSEBRequiredSwitchAndLock(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	c := r.contest(t, nil)
	if c.SEBRequired {
		t.Fatal("seb_required default should be false")
	}
	u, err := r.svc.Update(ctx, c.ID, examEdit(c, func(e *Edit) { e.Exam.ExamMode = true; e.SEBRequired = true }), owner)
	if err != nil || !u.SEBRequired || !u.Exam.ExamMode {
		t.Fatalf("turn on before start: err=%v seb_required=%v exam_mode=%v", err, u != nil && u.SEBRequired, u != nil && u.Exam.ExamMode)
	}
	// Cloned contest keeps seb_required and exam_mode.
	dup, err := r.svc.Clone(ctx, c.ID, "", "SEB Copy", at(48*60), at(50*60), owner)
	if err != nil || !dup.SEBRequired || !dup.Exam.ExamMode {
		t.Fatalf("clone: err=%v seb_required=%v", err, dup != nil && dup.SEBRequired)
	}
	// After start, seb_required is locked.
	*r.now = at(1)
	_, err = r.svc.Update(ctx, c.ID, examEdit(u, func(e *Edit) { e.SEBRequired = false }), owner)
	if fe, ok := err.(FieldErrors); !ok || fe["seb_required"] == "" {
		t.Fatalf("turning seb_required off after start: %v", err)
	}
	// Keeping the stored value after start is allowed.
	if _, err := r.svc.Update(ctx, c.ID, examEdit(u, func(e *Edit) { e.SEBRequired = true }), owner); err != nil {
		t.Fatalf("keeping seb_required after start: %v", err)
	}
}

func TestSEBWaiversThroughExamActionAndSSE(t *testing.T) {
	r, c := sebRig(t, nil)
	ctx := context.Background()
	hub := &events.Hub{}
	r.svc.Hub = hub
	if _, err := r.svc.DB.Exec(`UPDATE contests SET published = 1 WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	c, _ = r.svc.Get(ctx, c.ID)

	stuSub, err := hub.SubscribeTagged(2, "stu")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Unsubscribe(stuSub)
	orgSub, err := hub.SubscribeTagged(1, "org")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Unsubscribe(orgSub)

	// Non-SEB contest refuses waivers with ErrNotSEB.
	plain := r.contest(t, func(e *Edit) { e.Title = "Plain" })
	if err := r.svc.SetSEBTurnOff(ctx, plain, true, goodReason, staff); !errors.Is(err, ErrNotSEB) {
		t.Fatalf("turn off plain contest: %v, want ErrNotSEB", err)
	}
	if err := r.svc.SetSEBBrowserMode(ctx, plain, 2, true, goodReason, staff); !errors.Is(err, ErrNotSEB) {
		t.Fatalf("browser mode plain contest: %v, want ErrNotSEB", err)
	}

	// Short reason and unknown user are refused.
	if err := r.svc.SetSEBBrowserMode(ctx, c, 2, true, "short", staff); err == nil {
		t.Error("short reason accepted")
	}
	if err := r.svc.SetSEBBrowserMode(ctx, c, 9999, true, goodReason, staff); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: %v, want ErrNotFound", err)
	}

	// Per-student browser mode works before the student starts the contest.
	if err := r.svc.SetSEBBrowserMode(ctx, c, 2, true, goodReason, staff); err != nil {
		t.Fatalf("browser mode on: %v", err)
	}
	waived, err := r.svc.SEBWaived(ctx, c.ID, 2)
	if err != nil || !waived {
		t.Fatalf("SEBWaived(2) = %v, %v", waived, err)
	}
	// Student gets seb_waiver via Hub.Publish without reason text; organiser gets it via PublishMany.
	evStu := <-stuSub.C
	if evStu.Type != EventSEBWaiver {
		t.Fatalf("student event = %q, want %q", evStu.Type, EventSEBWaiver)
	}
	var stuBody map[string]any
	_ = json.Unmarshal(evStu.Data, &stuBody)
	if stuBody["browser_mode"] != true || stuBody["scope"] != "student" {
		t.Errorf("student event body = %v", stuBody)
	}
	if _, leaked := stuBody["reason"]; leaked {
		t.Errorf("student SSE leaked reason: %v", stuBody)
	}
	evOrg := <-orgSub.C
	if evOrg.Type != EventSEBWaiver {
		t.Fatalf("organiser event = %q, want %q", evOrg.Type, EventSEBWaiver)
	}

	// Student appears in ExamRows with SEBBrowserMode = true even without contest_starts.
	rows, err := r.svc.ExamRows(ctx, c)
	if err != nil || len(rows) != 1 || !rows[0].SEBBrowserMode {
		t.Fatalf("ExamRows = %+v, err=%v", rows, err)
	}

	// Remove browser mode.
	if err := r.svc.SetSEBBrowserMode(ctx, c, 2, false, "SEB now opens on their laptop", staff); err != nil {
		t.Fatalf("browser mode off: %v", err)
	}
	<-stuSub.C
	<-orgSub.C
	if waived, _ := r.svc.SEBWaived(ctx, c.ID, 2); waived {
		t.Error("student still waived after turning browser mode off")
	}

	// Turn off SEB for everyone.
	if err := r.svc.SetSEBTurnOff(ctx, c, true, "SEB failed on room 204 laptops", staff); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	if waived, _ := r.svc.SEBWaived(ctx, c.ID, 2); !waived {
		t.Error("student not waived after Turn off SEB")
	}
	evAll := <-stuSub.C
	if evAll.Type != EventSEBWaiver {
		t.Errorf("turn off event = %q", evAll.Type)
	}
	<-orgSub.C

	// Turning SEB back on ends the waiver and increments seb_settings_version.
	if err := r.svc.SetSEBTurnOff(ctx, c, false, "Room 204 laptops fixed and ready", staff); err != nil {
		t.Fatalf("turn back on: %v", err)
	}
	<-stuSub.C
	<-orgSub.C
	if waived, _ := r.svc.SEBWaived(ctx, c.ID, 2); waived {
		t.Error("student still waived after turning SEB back on")
	}
	got, err := r.svc.Get(ctx, c.ID)
	if err != nil || got.SEBSettingsVersion != 2 {
		t.Fatalf("seb_settings_version = %d, err=%v, want 2", got.SEBSettingsVersion, err)
	}
	if n := r.auditN(t, c, AuditSEBBrowserMode); n != 2 {
		t.Errorf("seb_browser_mode audit rows = %d, want 2", n)
	}
	if n := r.auditN(t, c, AuditSEBTurnOff); n != 2 {
		t.Errorf("seb_turn_off audit rows = %d, want 2", n)
	}
}

func TestSetSEBBrowserModeDoesNotLeakOverSSE(t *testing.T) {
	ctx := context.Background()
	assertNoEvent := func(t *testing.T, label string, ch <-chan events.Event) {
		t.Helper()
		select {
		case ev := <-ch:
			t.Errorf("%s: student unexpectedly received SSE event %q (%s)", label, ev.Type, string(ev.Data))
		default:
		}
	}

	// 1. Draft (unpublished) contest must not emit SSE to the student.
	r, draft := sebRig(t, nil)
	hub := &events.Hub{}
	r.svc.Hub = hub
	stuSub, err := hub.SubscribeTagged(2, "stu")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Unsubscribe(stuSub)
	orgSub, err := hub.SubscribeTagged(1, "org")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Unsubscribe(orgSub)

	if err := r.svc.SetSEBBrowserMode(ctx, draft, 2, true, goodReason, staff); err != nil {
		t.Fatalf("draft browser mode: %v", err)
	}
	assertNoEvent(t, "unpublished contest", stuSub.C)
	if ev := <-orgSub.C; ev.Type != EventSEBWaiver {
		t.Errorf("organiser event on draft = %q, want %q", ev.Type, EventSEBWaiver)
	}

	// 2. Archived published contest must not emit SSE to the student.
	arch := r.contest(t, func(e *Edit) { e.Title = "Archived SEB"; e.Exam.ExamMode = true; e.SEBRequired = true })
	if _, err := r.svc.DB.Exec(`UPDATE contests SET published = 1 WHERE id = ?`, arch.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Archive(ctx, arch.ID, owner); err != nil {
		t.Fatal(err)
	}
	arch, _ = r.svc.Get(ctx, arch.ID)
	if err := r.svc.SetSEBBrowserMode(ctx, arch, 2, true, goodReason, staff); err != nil {
		t.Fatalf("archived browser mode: %v", err)
	}
	assertNoEvent(t, "archived contest", stuSub.C)
	<-orgSub.C

	// 3. Invite-only published contest: uninvited student gets no SSE; invited student does.
	inv := r.contest(t, func(e *Edit) {
		e.Title = "Invited SEB"
		e.Exam.ExamMode = true
		e.SEBRequired = true
		e.Audience = AudienceInvited
	})
	if _, err := r.svc.DB.Exec(`UPDATE contests SET published = 1 WHERE id = ?`, inv.ID); err != nil {
		t.Fatal(err)
	}
	inv, _ = r.svc.Get(ctx, inv.ID)
	if err := r.svc.SetSEBBrowserMode(ctx, inv, 2, true, goodReason, staff); err != nil {
		t.Fatalf("uninvited browser mode: %v", err)
	}
	assertNoEvent(t, "uninvited student", stuSub.C)
	<-orgSub.C

	if _, err := r.svc.DB.Exec(`INSERT INTO contest_invites (contest_id, user_id, invited_by, invited_at) VALUES (?, 2, 1, 100)`, inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SetSEBBrowserMode(ctx, inv, 2, false, "SEB now opens after invite", staff); err != nil {
		t.Fatalf("invited browser mode: %v", err)
	}
	select {
	case ev := <-stuSub.C:
		if ev.Type != EventSEBWaiver {
			t.Errorf("invited student event = %q, want %q", ev.Type, EventSEBWaiver)
		}
	default:
		t.Error("invited student did not receive seb_waiver SSE")
	}
	<-orgSub.C

	// 4. Banned student gets no SSE.
	pub := r.contest(t, func(e *Edit) { e.Title = "Open SEB"; e.Exam.ExamMode = true; e.SEBRequired = true })
	if _, err := r.svc.DB.Exec(`UPDATE contests SET published = 1 WHERE id = ?`, pub.ID); err != nil {
		t.Fatal(err)
	}
	pub, _ = r.svc.Get(ctx, pub.ID)
	if _, err := r.svc.DB.Exec(`INSERT INTO bans (user_id, scope, contest_id, reason, by_user, at) VALUES (2, 'contest', ?, 'Rule breach', 1, 100)`, pub.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SetSEBBrowserMode(ctx, pub, 2, true, goodReason, staff); err != nil {
		t.Fatalf("banned browser mode: %v", err)
	}
	assertNoEvent(t, "banned student", stuSub.C)
	<-orgSub.C

	// 5. Disabled student gets no SSE.
	if _, err := r.svc.DB.Exec(`UPDATE bans SET lifted_at = 200 WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DB.Exec(`UPDATE users SET disabled = 1 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SetSEBBrowserMode(ctx, pub, 2, false, "Account disabled cleanup", staff); err != nil {
		t.Fatalf("disabled browser mode: %v", err)
	}
	assertNoEvent(t, "disabled student", stuSub.C)
	<-orgSub.C
}

func TestRecordSEBFlagPoliciesAndCaps(t *testing.T) {
	ctx := context.Background()
	uid := int64(2)

	// Unregistered flag kind is rejected.
	r0, c0 := sebRig(t, nil)
	if err := r0.svc.RecordSEBFlag(ctx, c0, SEBFlagInput{UserID: &uid, Kind: "seb_invigilator_code"}); !errors.Is(err, ErrBadSEBFlag) {
		t.Fatalf("unregistered kind: %v, want ErrBadSEBFlag", err)
	}

	// All three policies (review, approve, decline) match RecordFlag and work without exam_mode.
	for _, tc := range []struct {
		policy    string
		wantState string
		wantAuto  bool
	}{
		{FlagPolicyReview, "pending", false},
		{FlagPolicyApprove, "approved", true},
		{FlagPolicyDecline, "declined", true},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			r, c := sebRig(t, func(e *Edit) { e.FlagPolicy = tc.policy })
			hub := &events.Hub{}
			r.svc.Hub = hub
			stuSub, _ := hub.SubscribeTagged(2, "stu")
			defer hub.Unsubscribe(stuSub)
			orgSub, _ := hub.SubscribeTagged(1, "org")
			defer hub.Unsubscribe(orgSub)

			for _, kind := range []string{seb.FlagNotInSEB, seb.FlagEnvironment, seb.FlagSecondLogin, seb.FlagRelaunchNoPIN} {
				if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{
					UserID:     &uid,
					Kind:       kind,
					Detail:     "detail for " + kind,
					ClientHash: "hash-" + kind,
				}); err != nil {
					t.Fatalf("RecordSEBFlag(%s): %v", kind, err)
				}
				ev := <-orgSub.C
				if ev.Type != EventSEBFlag {
					t.Errorf("organiser event = %q, want %q", ev.Type, EventSEBFlag)
				}
			}
			// Students must never receive seb_flag SSE events.
			select {
			case ev := <-stuSub.C:
				t.Fatalf("student received seb_flag SSE: %+v", ev)
			default:
			}

			flags, err := r.svc.SEBFlags(ctx, c.ID)
			if err != nil || len(flags) != 4 {
				t.Fatalf("SEBFlags: len=%d err=%v, want 4", len(flags), err)
			}
			for _, f := range flags {
				if f.State != tc.wantState || f.Auto != tc.wantAuto {
					t.Errorf("flag %s: state=%q auto=%v, want %q/%v", f.Kind, f.State, f.Auto, tc.wantState, tc.wantAuto)
				}
				if f.Kind == seb.FlagNotInSEB && f.UserID != nil {
					t.Errorf("seb_not_in_seb stored user_id=%d, want NULL", *f.UserID)
				}
			}
			// exam_flags must remain completely untouched.
			var examFlags int
			if err := r.svc.DB.QueryRow(`SELECT count(*) FROM exam_flags`).Scan(&examFlags); err != nil {
				t.Fatal(err)
			}
			if examFlags != 0 {
				t.Errorf("exam_flags count = %d, want 0", examFlags)
			}
		})
	}

	// seb_not_in_seb quiet window: one per client_hash per 10 minutes.
	r, c := sebRig(t, nil)
	*r.now = at(10)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "h1", Detail: "chrome"}); err != nil {
		t.Fatal(err)
	}
	*r.now = at(15)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "h1", Detail: "chrome again"}); err != nil {
		t.Fatal(err)
	}
	*r.now = at(21)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "h1", Detail: "after window"}); err != nil {
		t.Fatal(err)
	}
	flags, _ := r.svc.SEBFlags(ctx, c.ID)
	if len(flags) != 2 {
		t.Fatalf("seb_not_in_seb count = %d, want 2", len(flags))
	}

	// Per-user cap: MaxFlagsPerUser.
	for i := 0; i < seb.MaxFlagsPerUser+5; i++ {
		if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{UserID: &uid, Kind: seb.FlagEnvironment, Detail: "mismatch"}); err != nil {
			t.Fatal(err)
		}
	}
	var userFlags int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM seb_flags WHERE contest_id = ? AND user_id = ?`, c.ID, uid).Scan(&userFlags); err != nil {
		t.Fatal(err)
	}
	if userFlags != seb.MaxFlagsPerUser {
		t.Errorf("user seb_flags = %d, want %d", userFlags, seb.MaxFlagsPerUser)
	}
}

func TestRecordSEBFlagAnonymousCapAndEmptyHashQuietWindow(t *testing.T) {
	ctx := context.Background()
	r, c := sebRig(t, nil)

	// Empty clientHash still obeys NotInSEBQuietWindow (treated as one bucket).
	*r.now = at(10)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "", Detail: "no hash 1"}); err != nil {
		t.Fatal(err)
	}
	*r.now = at(15)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "", Detail: "no hash 2"}); err != nil {
		t.Fatal(err)
	}
	*r.now = at(21)
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{Kind: seb.FlagNotInSEB, ClientHash: "", Detail: "no hash 3"}); err != nil {
		t.Fatal(err)
	}
	var emptyHashCount int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM seb_flags WHERE contest_id = ? AND kind = ? AND client_hash = ''`, c.ID, seb.FlagNotInSEB).Scan(&emptyHashCount); err != nil {
		t.Fatal(err)
	}
	if emptyHashCount != 2 {
		t.Errorf("empty client_hash seb_not_in_seb count = %d, want 2", emptyHashCount)
	}

	// Filling MaxNotInSEBFlags rows must not starve anonymous seb_environment flags.
	for i := 0; i < seb.MaxNotInSEBFlags; i++ {
		if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{
			Kind:       seb.FlagNotInSEB,
			ClientHash: "h-" + time.Duration(i).String(),
			Detail:     "normal browser",
		}); err != nil {
			t.Fatal(err)
		}
	}
	var notInSEBCount int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM seb_flags WHERE contest_id = ? AND kind = ?`, c.ID, seb.FlagNotInSEB).Scan(&notInSEBCount); err != nil {
		t.Fatal(err)
	}
	if notInSEBCount != seb.MaxNotInSEBFlags {
		t.Fatalf("seb_not_in_seb count = %d, want %d", notInSEBCount, seb.MaxNotInSEBFlags)
	}
	if err := r.svc.RecordSEBFlag(ctx, c, SEBFlagInput{
		UserID:     nil,
		Kind:       seb.FlagEnvironment,
		Detail:     "config key mismatch on login",
		ClientHash: "seb-client",
	}); err != nil {
		t.Fatal(err)
	}
	var anonEnvCount int
	if err := r.svc.DB.QueryRow(`SELECT count(*) FROM seb_flags WHERE contest_id = ? AND user_id IS NULL AND kind = ?`, c.ID, seb.FlagEnvironment).Scan(&anonEnvCount); err != nil {
		t.Fatal(err)
	}
	if anonEnvCount != 1 {
		t.Errorf("anonymous seb_environment count after full seb_not_in_seb = %d, want 1", anonEnvCount)
	}
}

func TestRecordSEBFlagUsesNotInSEBPartialIndex(t *testing.T) {
	ctx := context.Background()
	r, c := sebRig(t, nil)
	for _, tc := range []struct {
		name  string
		query string
		args  []any
	}{
		{"recent", sebNotInSEBRecentQuery, []any{c.ID, seb.FlagNotInSEB, "h1", int64(0)}},
		{"count", sebNotInSEBCountQuery, []any{c.ID, seb.FlagNotInSEB}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := r.svc.DB.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.query, tc.args...)
			if err != nil {
				t.Fatalf("explain %s: %v", tc.name, err)
			}
			defer rows.Close()
			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					t.Fatal(err)
				}
				details = append(details, detail)
			}
			plan := strings.Join(details, "\n")
			if !strings.Contains(plan, "seb_flags_not_in_seb") {
				t.Errorf("%s query plan did not use partial index seb_flags_not_in_seb:\n%s", tc.name, plan)
			}
		})
	}
}

func TestRetentionCoversAllSEBTablesAndSecrets(t *testing.T) {
	r := newSvc(t)
	ctx := context.Background()
	endedRecently := r.contest(t, func(e *Edit) { e.Title = "Ended Recent"; e.Exam.ExamMode = true; e.SEBRequired = true })
	endedOld := r.contest(t, func(e *Edit) { e.Title = "Ended Old"; e.Exam.ExamMode = true; e.SEBRequired = true })
	live := r.contest(t, func(e *Edit) { e.Title = "Still Live"; e.Exam.ExamMode = true; e.SEBRequired = true })
	archivedFuture := r.contest(t, func(e *Edit) { e.Title = "Archived Future"; e.Exam.ExamMode = true; e.SEBRequired = true })

	// Set contest times relative to t0.
	setTimes := func(cid int64, end time.Time, tokenExp time.Time) {
		if _, err := r.svc.DB.Exec(`UPDATE contests SET starts_at = ?, ends_at = ?, seb_master_code = ?, seb_quit_path = ? WHERE id = ?`,
			end.Add(-time.Hour).UnixMilli(), end.UnixMilli(), "MASTER1234567890", "quit-"+string(rune('a'+cid)), cid); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.DB.Exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at) VALUES (?, 2, 'runpass123', ?, ?, 100)`,
			cid, "tok-"+string(rune('a'+cid)), tokenExp.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.DB.Exec(`INSERT INTO seb_students (contest_id, user_id) VALUES (?, 2)`, cid); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.DB.Exec(`INSERT INTO seb_waivers (contest_id, user_id, granted_by, granted_at, reason) VALUES (?, 2, 1, 100, 'Browser mode reason')`, cid); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.DB.Exec(`INSERT INTO seb_flags (contest_id, user_id, kind, detail, client_hash, created_at) VALUES (?, 2, 'seb_environment', 'mismatch', 'h1', 100)`, cid); err != nil {
			t.Fatal(err)
		}
	}

	setTimes(endedRecently.ID, t0.Add(-time.Hour), t0.Add(2*time.Hour))
	setTimes(endedOld.ID, t0.Add(-RetentionPeriod-time.Hour), t0.Add(-RetentionPeriod))
	setTimes(live.ID, t0.Add(4*time.Hour), t0.Add(2*time.Hour))
	setTimes(archivedFuture.ID, t0.Add(4*time.Hour), t0.Add(2*time.Hour))
	// Add an expired file token on the live contest (for another student) to verify per-token expiry.
	if _, err := r.svc.DB.Exec(`INSERT INTO seb_runs (contest_id, user_id, password, file_token, file_token_expires_at, made_at) VALUES (?, 3, 'livepass456', 'expired-tok', ?, 100)`,
		live.ID, t0.Add(-time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// Archive archivedFuture even though its scheduled end is still in the future.
	if err := r.svc.Archive(ctx, archivedFuture.ID, owner); err != nil {
		t.Fatal(err)
	}
	// Give endedRecently a 120-minute extension first to confirm contest_final is respected.
	if err := r.svc.SetExtension(ctx, endedRecently.ID, 2, 120, "", owner); err != nil {
		t.Fatal(err)
	}

	*r.now = t0
	events, _, err := r.svc.Retain(ctx)
	if err != nil {
		t.Fatalf("Retain 1: %v", err)
	}
	if events == 0 {
		t.Fatal("Retain 1 changed 0 rows")
	}

	// endedOld: every SEB table is deleted and contest secrets are nulled.
	for _, tbl := range []string{"seb_runs", "seb_students", "seb_waivers", "seb_flags"} {
		var n int
		if err := r.svc.DB.QueryRow("SELECT count(*) FROM "+tbl+" WHERE contest_id = ?", endedOld.ID).Scan(&n); err != nil {
			t.Fatalf("endedOld %s count: %v", tbl, err)
		}
		if n != 0 {
			t.Errorf("endedOld %s has %d rows left, want 0", tbl, n)
		}
	}
	var oldMaster, oldQuit sql.NullString
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, endedOld.ID).Scan(&oldMaster, &oldQuit); err != nil {
		t.Fatal(err)
	}
	if oldMaster.Valid || oldQuit.Valid {
		t.Errorf("endedOld secrets not nulled: master=%v quit=%v", oldMaster, oldQuit)
	}

	// archivedFuture: secrets are nulled even though ends_at is still in the future (V300-65).
	var archMaster, archQuit, archPass, archTok sql.NullString
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, archivedFuture.ID).Scan(&archMaster, &archQuit); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DB.QueryRow(`SELECT password, file_token FROM seb_runs WHERE contest_id = ?`, archivedFuture.ID).Scan(&archPass, &archTok); err != nil {
		t.Fatal(err)
	}
	if archMaster.Valid || archQuit.Valid || archPass.Valid || archTok.Valid {
		t.Errorf("archivedFuture secrets not cleared: master=%v quit=%v pass=%v tok=%v", archMaster, archQuit, archPass, archTok)
	}

	// live: expired file_token is nulled while its password stays; valid token stays.
	var expPass, expTok sql.NullString
	if err := r.svc.DB.QueryRow(`SELECT password, file_token FROM seb_runs WHERE contest_id = ? AND user_id = 3`, live.ID).Scan(&expPass, &expTok); err != nil {
		t.Fatal(err)
	}
	if !expPass.Valid || expTok.Valid {
		t.Errorf("live expired token row: pass=%v tok=%v, want pass valid and tok NULL", expPass, expTok)
	}

	// endedRecently (still inside student's extra time) and live keep secrets and rows.
	for _, cid := range []int64{endedRecently.ID, live.ID} {
		var master, quit, pass, tok sql.NullString
		if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, cid).Scan(&master, &quit); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.DB.QueryRow(`SELECT password, file_token FROM seb_runs WHERE contest_id = ? AND user_id = 2`, cid).Scan(&pass, &tok); err != nil {
			t.Fatal(err)
		}
		if !master.Valid || !quit.Valid || !pass.Valid || !tok.Valid {
			t.Errorf("contest %d secrets cleared too early: master=%v quit=%v pass=%v tok=%v", cid, master, quit, pass, tok)
		}
	}

	// Just past endedRecently's final end (t0+60m), still inside SecretClearGrace: secrets must stay.
	*r.now = t0.Add(time.Hour + seb.FileEndGrace)
	if _, _, err := r.svc.Retain(ctx); err != nil {
		t.Fatalf("Retain during grace: %v", err)
	}
	var graceMaster, graceQuit, gracePass, graceTok sql.NullString
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, endedRecently.ID).Scan(&graceMaster, &graceQuit); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DB.QueryRow(`SELECT password, file_token FROM seb_runs WHERE contest_id = ? AND user_id = 2`, endedRecently.ID).Scan(&gracePass, &graceTok); err != nil {
		t.Fatal(err)
	}
	if !graceMaster.Valid || !graceQuit.Valid || !gracePass.Valid || !graceTok.Valid {
		t.Errorf("endedRecently secrets cleared during grace: master=%v quit=%v pass=%v tok=%v", graceMaster, graceQuit, gracePass, graceTok)
	}

	// Advance past endedRecently's final end + SecretClearGrace (still well inside 180 days): secrets clear, rows stay.
	*r.now = t0.Add(time.Hour + seb.SecretClearGrace + time.Minute)
	if _, _, err := r.svc.Retain(ctx); err != nil {
		t.Fatalf("Retain 2: %v", err)
	}
	var recMaster, recQuit, recPass, recTok sql.NullString
	if err := r.svc.DB.QueryRow(`SELECT seb_master_code, seb_quit_path FROM contests WHERE id = ?`, endedRecently.ID).Scan(&recMaster, &recQuit); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DB.QueryRow(`SELECT password, file_token FROM seb_runs WHERE contest_id = ? AND user_id = 2`, endedRecently.ID).Scan(&recPass, &recTok); err != nil {
		t.Fatal(err)
	}
	if recMaster.Valid || recQuit.Valid || recPass.Valid || recTok.Valid {
		t.Errorf("endedRecently secrets not cleared after grace: master=%v quit=%v pass=%v tok=%v", recMaster, recQuit, recPass, recTok)
	}
	for _, tbl := range []string{"seb_runs", "seb_students", "seb_waivers", "seb_flags"} {
		var n int
		if err := r.svc.DB.QueryRow("SELECT count(*) FROM "+tbl+" WHERE contest_id = ?", endedRecently.ID).Scan(&n); err != nil {
			t.Fatalf("endedRecently %s count: %v", tbl, err)
		}
		if n != 1 {
			t.Errorf("endedRecently %s count = %d, want 1 before 180 days", tbl, n)
		}
	}

	// Second Retain at the same time is idempotent.
	if ev2, sub2, err := r.svc.Retain(ctx); err != nil || ev2 != 0 || sub2 != 0 {
		t.Errorf("second Retain changed events=%d subs=%d err=%v, want 0/0/nil", ev2, sub2, err)
	}
}
