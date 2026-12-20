package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/itsneel/runloom/auth/internal/store"
)

type SystemQuery struct {
	Org     string
	Team    string
	History bool
	Before  *time.Time
	Since   *time.Time
}

// Keep this boundary explicit. Never forward a Temporal response, payload,
// failure, worker identity or user-supplied schedule note to the console.
type systemSchedule struct {
	ID       string     `json:"id"`
	Org      string     `json:"organization"`
	Team     string     `json:"team"`
	TeamID   string     `json:"team_id"`
	Interval int64      `json:"interval_seconds"`
	Paused   bool       `json:"paused"`
	Last     *time.Time `json:"last_at,omitempty"`
	Status   string     `json:"last_status,omitempty"`
	Next     *time.Time `json:"next_at,omitempty"`
}

type systemRun struct {
	Execution string     `json:"execution_id"`
	Run       string     `json:"run_id"`
	Started   time.Time  `json:"started_at"`
	Closed    *time.Time `json:"closed_at,omitempty"`
	Status    string     `json:"status"`
	Attempts  int32      `json:"attempts,omitempty"`
	Error     string     `json:"error_code,omitempty"`
	Counts    *struct {
		Scanned    int `json:"scanned"`
		Reconciled int `json:"reconciled"`
		Skipped    int `json:"skipped"`
	} `json:"counts,omitempty"`
}
type systemHistory struct {
	Items []systemRun `json:"items"`
	Next  *time.Time  `json:"next_before,omitempty"`
}

func (g *Gateway) systemWorkflows(w http.ResponseWriter, r *http.Request) {
	s, ok := g.platformState(w, r, "platform.system-workflows.read")
	if !ok {
		return
	}
	if g.SystemWorkflows == nil {
		writeError(w, 503, fmt.Errorf("system workflows unavailable"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	if team := r.PathValue("team"); team != "" {
		var before, since *time.Time
		window := r.URL.Query().Get("window")
		if window != "all" {
			duration, valid := map[string]time.Duration{
				"":    time.Hour,
				"1h":  time.Hour,
				"6h":  6 * time.Hour,
				"24h": 24 * time.Hour,
				"7d":  7 * 24 * time.Hour,
			}[window]
			if !valid {
				writeError(w, 400, fmt.Errorf("invalid history window"))
				return
			}
			cutoff := time.Now().UTC().Add(-duration)
			since = &cutoff
		}
		if raw := r.URL.Query().Get("before"); raw != "" {
			t, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				writeError(w, 400, fmt.Errorf("invalid history cursor"))
				return
			}
			before = &t
		}
		for id, org := range s.Orgs {
			if _, ok := org.Teams[team]; !ok {
				continue
			}
			var history systemHistory
			err := g.SystemWorkflows(
				ctx,
				SystemQuery{Org: id, Team: team, History: true, Before: before, Since: since},
				&history,
			)
			if errors.Is(err, store.ErrNotFound) {
				break
			}
			if err != nil {
				writeError(w, 503, fmt.Errorf("system workflow history unavailable"))
				return
			}
			writeJSON(w, 200, history)
			return
		}
		writeError(w, 404, fmt.Errorf("system workflow not found"))
		return
	}

	// Bound the number of Temporal lookups even on installations with many
	// teams and few schedules. The offset is over teams, not matching schedules.
	const limit = 20
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeError(w, 400, fmt.Errorf("invalid team offset"))
			return
		}
		offset = v
	}
	var teams []SystemQuery
	for id, org := range s.Orgs {
		for team := range org.Teams {
			teams = append(teams, SystemQuery{Org: id, Team: team})
		}
	}
	sort.Slice(teams, func(i, j int) bool {
		if teams[i].Org == teams[j].Org {
			return teams[i].Team < teams[j].Team
		}
		return teams[i].Org < teams[j].Org
	})
	total := len(teams)
	offset = min(offset, total)
	teams = teams[offset : offset+min(limit, total-offset)]
	items := make([]systemSchedule, len(teams))
	failed := make([]bool, len(teams))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 5)
	for i, q := range teams {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var row systemSchedule
			err := g.SystemWorkflows(ctx, q, &row)
			if errors.Is(err, store.ErrNotFound) {
				return
			}
			if err != nil || row.ID == "" {
				failed[i] = true
				return
			}
			org := s.Orgs[q.Org]
			row.TeamID, row.Team, row.Org = q.Team, org.Teams[q.Team].Name, org.Name
			items[i] = row
		})
	}
	wg.Wait()
	unavailable := 0
	result := items[:0]
	for i, row := range items {
		if failed[i] {
			unavailable++
		}
		if row.ID != "" {
			result = append(result, row)
		}
	}
	if unavailable > 0 && unavailable == len(teams) {
		writeError(w, 503, fmt.Errorf("system workflows unavailable"))
		return
	}
	writeJSON(
		w,
		200,
		map[string]any{
			"items":       result,
			"offset":      offset,
			"limit":       limit,
			"total_teams": total,
			"unavailable": unavailable,
		},
	)
}
