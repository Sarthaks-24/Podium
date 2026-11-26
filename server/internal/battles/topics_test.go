package battles

import "testing"

func TestValidTopic(t *testing.T) {
	for id, want := range map[string]bool{
		"arrays": true, "binary-search": true, "dynamic-programming": true, "stacks-queues": true,
		"dp": false, "Arrays": false, "": false, "graph": false,
	} {
		if got := ValidTopic(id); got != want {
			t.Errorf("ValidTopic(%q) = %v, want %v", id, got, want)
		}
	}
	if len(Topics) != 14 {
		t.Errorf("%d topics, want 14", len(Topics))
	}
	seen := map[string]bool{}
	for _, tp := range Topics {
		if seen[tp.ID] || tp.Name == "" {
			t.Errorf("duplicate id or empty name: %+v", tp)
		}
		seen[tp.ID] = true
	}
}
