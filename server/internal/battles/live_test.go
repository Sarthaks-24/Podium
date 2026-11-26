package battles

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sarthaks-24/podium/internal/events"
)

// tap reads one user's stream and keeps what arrived.
type tap struct {
	mu   sync.Mutex
	got  []LiveRoom
	raw  []string
	slow bool
}

func (p *tap) n() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.got)
}

func (p *tap) last() LiveRoom {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.got) == 0 {
		return LiveRoom{}
	}
	return p.got[len(p.got)-1]
}

func listen(t *testing.T, h *events.Hub, id int64, slow bool) *tap {
	t.Helper()
	c, err := h.SubscribeTagged(id, "t")
	if err != nil {
		t.Fatal(err)
	}
	p := &tap{slow: slow}
	t.Cleanup(func() { h.Unsubscribe(c) })
	if slow {
		return p
	}
	go func() {
		for {
			select {
			case ev := <-c.C:
				if ev.Type != EventRoom {
					continue
				}
				var lr LiveRoom
				if json.Unmarshal(ev.Data, &lr) == nil {
					p.mu.Lock()
					p.got = append(p.got, lr)
					p.raw = append(p.raw, string(ev.Data))
					p.mu.Unlock()
				}
			case <-c.Done:
				return
			}
		}
	}()
	return p
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestHubLimitsUnchanged(t *testing.T) {
	if events.MaxPerUser != 4 || events.MaxTotal != 5000 {
		t.Fatalf("hub limits changed: %d per user, %d total", events.MaxPerUser, events.MaxTotal)
	}
}

func TestEveryStateChangeSendsAnEvent(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	hub := &events.Hub{}
	r.svc.Hub = hub
	room := r.create(t, 1)
	host := listen(t, hub, 1, false)
	cy := listen(t, hub, 3, false)
	step := func(what string, do func() error) {
		t.Helper()
		before := host.n()
		if err := do(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		waitFor(t, what, func() bool { return host.n() > before })
	}
	step("join", func() error { _, err := r.svc.Join(ctx, room.Code, 2); return err })
	step("join cy", func() error { _, err := r.svc.Join(ctx, room.Code, 3); return err })
	waitFor(t, "cy sees itself", func() bool { return cy.n() > 0 })
	if got := len(host.last().Room.Players); got != 3 {
		t.Fatalf("snapshot has %d players", got)
	}
	// A left player gets nothing until they rejoin.
	step("leave", func() error { _, err := r.svc.Leave(ctx, room.Code, 3); return err })
	time.Sleep(1200 * time.Millisecond)
	left := cy.n()
	step("start", func() error { _, err := r.svc.Start(ctx, room.Code, 1); return err })
	time.Sleep(200 * time.Millisecond)
	if cy.n() != left {
		t.Fatalf("a left player received %d events", cy.n()-left)
	}
	if host.last().Room.State != "running" || len(host.last().Table[0].Problems) != 2 {
		t.Fatalf("start snapshot: %+v", host.last().Room)
	}
	step("give up", func() error { _, err := r.svc.GiveUp(ctx, room.Code, 2); return err })
	if !host.last().Table[1].GaveUp {
		t.Fatal("give up not in the table")
	}
}

func TestRejoinedPlayerReceivesEventsAgain(t *testing.T) {
	ctx := context.Background()
	r := newRoomRig(t)
	hub := &events.Hub{}
	r.svc.Hub = hub
	room := r.create(t, 1)
	r.joinAll(t, room.Code, 2)
	ben := listen(t, hub, 2, false)
	if _, err := r.svc.Leave(ctx, room.Code, 2); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if ben.n() != 0 {
		t.Fatalf("left player got %d events", ben.n())
	}
	if _, err := r.svc.Join(ctx, room.Code, 2); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "rejoin event", func() bool { return ben.n() > 0 })
	if !ben.last().Room.You.Player || ben.last().Room.You.Left {
		t.Fatalf("rejoined player's view: %+v", ben.last().Room.You)
	}
}

func TestSnapshotsAreCoalescedAndNeverBlockFinish(t *testing.T) {
	ctx := context.Background()
	r := newJudgeRig(t)
	hub := &events.Hub{}
	r.svc.Hub = hub
	r.jobs.Notify(r.svc.OnJobChange)
	var roomID int64
	if err := r.svc.DB.QueryRow("SELECT id FROM battle_rooms WHERE code = ?", r.code).Scan(&roomID); err != nil {
		t.Fatal(err)
	}
	// Fifteen players: users 1 and 2 are in the room, 13 more join.
	for i := int64(10); i < 23; i++ {
		r.user(t, i, fmt.Sprintf("p%d@college.edu", i), fmt.Sprintf("P%d", i), "student")
		if _, err := r.svc.DB.Exec("INSERT INTO battle_players (room_id, user_id, joined_at) VALUES (?, ?, 0)", roomID, i); err != nil {
			t.Fatal(err)
		}
	}
	taps := map[int64]*tap{}
	for _, id := range append([]int64{1, 2}, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22) {
		taps[id] = listen(t, hub, id, id == 22)
	}
	// One real verdict through the queue, with a slow reader attached.
	sub, err := r.svc.Submit(ctx, r.code, 1, 2, cpp)
	if err != nil {
		t.Fatal(err)
	}
	claim := r.claim(t)
	t0 := time.Now()
	r.finishSubmit(t, claim, nil)
	took := time.Since(t0)
	t.Logf("verdict reported and judged in %v", took.Round(time.Millisecond))
	if took > 50*time.Millisecond {
		t.Fatalf("Finish path took %v", took)
	}
	if v, _, solved := r.row(t, sub.ID); v == "" || !solved {
		t.Fatalf("verdict %q solved %v", v, solved)
	}
	waitFor(t, "first snapshot", func() bool { return taps[1].n() >= 1 })
	time.Sleep(1300 * time.Millisecond)
	base := taps[1].n()

	// 100 verdicts inside one second: each notification returns at once.
	if _, err := r.svc.DB.Exec("UPDATE battle_players SET gave_up_at = 1 WHERE room_id = ? AND user_id = 10", roomID); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var worst time.Duration
	for i := 0; i < 100; i++ {
		t0 := time.Now()
		r.svc.Touch(roomID)
		if d := time.Since(t0); d > worst {
			worst = d
		}
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * 9 * time.Millisecond)))
	}
	spread := time.Since(start)
	time.Sleep(1300 * time.Millisecond)
	got := taps[1].n() - base
	t.Logf("100 touches over %v: %d snapshots per subscriber, slowest Touch %v", spread.Round(time.Millisecond), got, worst)
	if got > 2 || got < 1 {
		t.Fatalf("got %d snapshots, want at most 2", got)
	}
	if worst > 50*time.Millisecond {
		t.Fatalf("Touch took %v", worst)
	}
	for _, row := range taps[1].last().Table {
		if row.Name == "" {
			t.Fatal("empty name in the table")
		}
	}
	// The last change is in the last snapshot.
	var gave int
	for _, row := range taps[1].last().Table {
		if row.GaveUp {
			gave++
		}
	}
	if gave != 1 {
		t.Fatalf("last snapshot shows %d players given up, want 1", gave)
	}
	// Nothing in the payload carries code or an email.
	taps[1].mu.Lock()
	raw := strings.Join(taps[1].raw, "")
	taps[1].mu.Unlock()
	for _, bad := range []string{"int main", "source", "college.edu"} {
		if strings.Contains(raw, bad) {
			i := strings.Index(raw, bad)
			t.Fatalf("payload contains %q: %s", bad, raw[max(0, i-40):i+40])
		}
	}
}
