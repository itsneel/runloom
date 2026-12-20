package api

import (
	"testing"

	"github.com/itsneel/runloom/workflows/internal/access"
)

func TestAutomaticAssignments(t *testing.T) {
	roster := map[string]access.ReviewMember{}
	for _, s := range []string{"a", "b", "c", "d"} {
		roster[s] = access.ReviewMember{
			Subject:  s,
			Role:     "reviewer",
			Group:    "billing",
			Disabled: s == "d",
			Routing:  &access.ReviewRouting{Available: true, Capacity: 2, Skills: []string{s}},
		}
	}
	m := roster["c"]
	m.Group = "private"
	roster["c"] = m
	var task reviewTask
	task.Group = "billing"
	task.Tags = []string{"b", "c", "d"}
	load := map[string]int{"b": 1}
	check := func(want string) {
		t.Helper()
		if got := assignee(roster, task, load); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	check("b")
	load["b"] = 2
	check("a")
	load["a"] = 3
	check("b")
	roster["b"].Routing.Available = false
	check("a")
	roster["a"].Routing.Available = false
	check("")
}
