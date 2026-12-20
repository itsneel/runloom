package api

import (
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/itsneel/runloom/workflows/internal/model"
)

// Managers can monitor queues across their team. This projection deliberately
// excludes questions, evidence, answers, uploads and review actions.
type deadlineRow struct {
	Workflow string `json:"workflow"`
	Task     string `json:"task"`
	Group    string `json:"group"`
	DueAt    string `json:"due_at,omitempty"`
	From     string `json:"escalated_from,omitempty"`
	Assigned bool   `json:"assigned"`
}

func deadlineMatch(g model.ApprovalGate, view string, now time.Time) bool {
	if g.TaskID == "" || g.Group == "" {
		return false
	}
	expiry, _ := time.Parse(time.RFC3339Nano, g.ExpiresAt)
	if !expiry.IsZero() && !now.Before(expiry) {
		return false
	}
	until, _ := time.Parse(time.RFC3339Nano, g.ClaimUntil)
	due, err := time.Parse(time.RFC3339Nano, g.DueAt)
	switch view {
	case "unassigned":
		return g.ClaimedBy == "" || !now.Before(until)
	case "due-soon":
		return err == nil && now.Before(due) && !due.After(now.Add(24*time.Hour))
	case "overdue":
		return err == nil && !now.Before(due)
	}
	return false
}

func (s *Server) reviewDeadlines(w http.ResponseWriter, r *http.Request, view string) {
	runs, err := s.modules.Runs.PendingRuns(r.Context(), r.URL.Query().Get("after"), 50)
	if err != nil {
		writeError(w, 503, fmt.Errorf("deadline queue unavailable"))
		return
	}
	result := []deadlineRow{}
	now := time.Now()
	for _, run := range runs {
		if run.State == nil || run.TemporalRunID == "" {
			continue
		}
		for _, g := range run.State.WaitingApprovals {
			if deadlineMatch(g, view, now) {
				result = append(
					result,
					deadlineRow{
						Workflow: run.WorkflowID,
						Task:     g.TaskID,
						Group:    g.Group,
						DueAt:    g.DueAt,
						From:     g.EscalatedFrom,
						Assigned: !deadlineMatch(g, "unassigned", now),
					},
				)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Workflow != b.Workflow {
			return a.Workflow < b.Workflow
		}
		return a.Task < b.Task
	})
	next := ""
	if len(runs) == 50 {
		next = runs[len(runs)-1].WorkflowID
	}
	writeJSON(w, 200, map[string]any{"tasks": result, "next": next})
}
