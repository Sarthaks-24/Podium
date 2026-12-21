package events

import "testing"

func TestPublishReachesOnlyTheUser(t *testing.T) {
	var h Hub
	a1, _ := h.SubscribeTagged(1, "")
	a2, _ := h.SubscribeTagged(1, "")
	b, _ := h.SubscribeTagged(2, "")
	h.Publish(1, "submission", map[string]int{"id": 7})
	for _, c := range []*Client{a1, a2} {
		select {
		case ev := <-c.C:
			if ev.Type != "submission" || string(ev.Data) != `{"id":7}` {
				t.Errorf("event %+v", ev)
			}
		default:
			t.Error("a tab of user 1 got nothing")
		}
	}
	select {
	case ev := <-b.C:
		t.Errorf("user 2 got %+v", ev)
	default:
	}
	if h.Connections() != 3 {
		t.Errorf("connections %d", h.Connections())
	}
	h.Unsubscribe(a1)
	h.Unsubscribe(a1) // twice is harmless
	if h.Connections() != 2 {
		t.Errorf("after unsubscribe: %d", h.Connections())
	}
}

func TestSlowClientIsDropped(t *testing.T) {
	var h Hub
	slow, _ := h.SubscribeTagged(1, "")
	for i := 0; i < buffer+1; i++ {
		h.Publish(1, "tick", i)
	}
	select {
	case <-slow.Done:
	default:
		t.Fatal("a client that stopped reading was not dropped")
	}
	if h.Connections() != 0 {
		t.Errorf("connections %d", h.Connections())
	}
	h.Publish(1, "tick", 0) // publishing to nobody is fine
}

func TestStreamLimits(t *testing.T) {
	var h Hub
	var first *Client
	for i := 0; i < MaxPerUser+1; i++ {
		c, err := h.SubscribeTagged(1, "")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = c
		}
	}
	select {
	case <-first.Done:
	default:
		t.Error("the oldest tab was not replaced")
	}
	if h.Connections() != MaxPerUser {
		t.Errorf("connections %d", h.Connections())
	}
}

func TestScopedStreamsNotEvictedByUnscoped(t *testing.T) {
	var h Hub
	sebStream, err := h.SubscribeScoped(1, "seb:device-a")
	if err != nil {
		t.Fatal(err)
	}
	var firstNormal *Client
	for i := 0; i < MaxPerUser+1; i++ {
		c, err := h.SubscribeTagged(1, "browser")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstNormal = c
		}
	}
	select {
	case <-sebStream.Done:
		t.Fatal("unscoped streams evicted the scoped SEB stream")
	default:
	}
	select {
	case <-firstNormal.Done:
		if !firstNormal.Replaced() {
			t.Error("evicted unscoped stream not marked replaced")
		}
	default:
		t.Error("oldest unscoped stream was not evicted past MaxPerUser")
	}
	if h.Connections() != MaxPerUser+1 {
		t.Errorf("connections = %d, want %d", h.Connections(), MaxPerUser+1)
	}
	// Opening MaxPerUser more scoped streams evicts the oldest scoped stream only.
	for i := 0; i < MaxPerUser; i++ {
		if _, err := h.SubscribeScoped(1, "seb:device-b"); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-sebStream.Done:
		if !sebStream.Replaced() {
			t.Error("evicted scoped stream not marked replaced")
		}
	default:
		t.Error("oldest scoped stream was not evicted past MaxPerUser scoped streams")
	}
	if h.Connections() != 2*MaxPerUser {
		t.Errorf("connections = %d, want %d", h.Connections(), 2*MaxPerUser)
	}
}
