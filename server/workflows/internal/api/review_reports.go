package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// One visit per task and group. A handoff closes one visit and opens another.
// Keep this projection independent of the task/decision payload.
type reviewVisit struct {
	Workflow   string `json:"workflow"`
	Run        string `json:"run"`
	Definition string `json:"definition"`
	Task       string `json:"task"`
	Group      string `json:"group"`
	Reviewer   string `json:"reviewer,omitempty"`
	Opened     string `json:"opened"`
	Due        string `json:"due,omitempty"`
	FirstClaim string `json:"first_claim,omitempty"`
	Ended      string `json:"ended,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	Draft      bool   `json:"draft,omitempty"`
	Test       bool   `json:"test,omitempty"`
	claimUntil string
}

func reviewVisits(row store.RunRecord, now time.Time) []*reviewVisit {
	if row.State == nil || row.TemporalRunID == "" || row.State.ReviewLogFull {
		return nil
	}
	byTask := map[string]*reviewVisit{}
	var visits []*reviewVisit
	for _, e := range row.State.ReviewActivity {
		if e.Action == "open" {
			v := &reviewVisit{Workflow: row.WorkflowID, Run: row.TemporalRunID, Definition: row.DefinitionID, Task: e.Task, Group: e.Group, Opened: e.At, Due: e.DueAt, Test: row.DefinitionVersion == 0 || row.State.IsTest}
			byTask[e.Task] = v
			visits = append(visits, v)
			continue
		}
		v := byTask[e.Task]
		if v == nil || v.Group != e.Group || v.Outcome != "" {
			continue
		}
		switch e.Action {
		case "claim":
			if v.FirstClaim == "" {
				v.FirstClaim = e.At
			}
			if v.Reviewer != e.Actor {
				v.Draft = false
			}
			v.Reviewer, v.claimUntil = e.Actor, e.ClaimUntil
		case "save-draft":
			v.Draft = true
		case "approve", "reject", "confirm", "submit", "submit_file":
			v.Outcome, v.Ended, v.Reviewer = e.Action, e.At, e.Actor
		case "escalate", "cancel", "timeout":
			v.Outcome, v.Ended = e.Action, e.At
		}
	}
	for _, v := range visits {
		// Hard termination can leave the last observed gate in the snapshot.
		if v.Outcome == "" && row.TemporalStatus != "running" {
			v.Outcome = "closed"
			if row.CompletedAt != nil {
				v.Ended = *row.CompletedAt
			}
		}
		at := now
		if end, err := time.Parse(time.RFC3339Nano, v.Ended); err == nil {
			at = end
		}
		until, _ := time.Parse(time.RFC3339Nano, v.claimUntil)
		if !at.Before(until) {
			v.Reviewer = ""
		}
		v.Draft = v.Draft && v.Outcome == "" && v.Reviewer != ""
	}
	return visits
}

func (s *Server) reviewReport(w http.ResponseWriter, r *http.Request, member access.ReviewMember, roster map[string]access.ReviewMember) {
	q := r.URL.Query()
	team := q.Get("scope") == "team"
	if team && member.Role != "review_manager" {
		accessError(w, access.ErrForbidden)
		return
	}
	if !team && q.Get("scope") != "mine" {
		writeError(w, 422, fmt.Errorf("scope must be mine or team"))
		return
	}
	// Do not expose the identifier of an unrelated run in a paging token.
	f := store.RunFilter{Limit: 50}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > store.MaxRunOffset {
			writeError(w, 422, fmt.Errorf("invalid offset"))
			return
		}
		f.Offset = n
	}
	page, err := s.modules.Runs.SearchRuns(r.Context(), f)
	if err != nil {
		writeError(w, 503, fmt.Errorf("review report unavailable"))
		return
	}
	labels := map[string]string{}
	if team {
		for email, m := range roster {
			if m.Subject != "" {
				labels[m.Subject] = email
			}
		}
	}
	now := time.Now().UTC()
	rows := []*reviewVisit{}
	partial := false
	for _, row := range page {
		if row.State == nil || (!team && !canReviewRun(row, member.Group)) {
			continue
		}
		if row.State.ReviewLogFull {
			partial = true
			continue
		}
		for _, v := range reviewVisits(row, now) {
			if !team {
				if v.Group != member.Group || v.Reviewer != member.Subject {
					continue
				}
				v.Reviewer = "You"
			} else if name := labels[v.Reviewer]; name != "" {
				v.Reviewer = name
			}
			rows = append(rows, v)
		}
	}
	next := 0
	if len(page) == f.Limit {
		next = f.Offset + f.Limit
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"rows": rows, "next": next, "partial": partial, "as_of": now})
}
