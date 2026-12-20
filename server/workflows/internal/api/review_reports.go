package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/itsneel/runloom/workflows/internal/protection"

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
	Resolution *int64 `json:"resolution_ms,omitempty"`
	Queue      *int64 `json:"queue_ms,omitempty"`
	OnTime     *bool  `json:"on_time,omitempty"`
	Overdue    bool   `json:"overdue,omitempty"`
	claimUntil string
}

func reviewVisits(row store.RunRecord, now time.Time) []*reviewVisit {
	if row.State == nil || row.TemporalRunID == "" || row.State.ReviewLogFull {
		return nil
	}
	byTask := map[string]*reviewVisit{}
	var visits []*reviewVisit
	for _, e := range row.State.ReviewActivity {
		when, err := time.Parse(time.RFC3339Nano, e.At)
		if err != nil || when.After(now) {
			continue
		}
		if e.Action == "open" {
			v := &reviewVisit{
				Workflow:   row.WorkflowID,
				Run:        row.TemporalRunID,
				Definition: row.DefinitionID,
				Task:       e.Task,
				Group:      e.Group,
				Opened:     e.At,
				Due:        e.DueAt,
				Test:       row.DefinitionVersion == 0 || row.State.IsTest,
			}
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
		if v.Outcome == "" && row.TemporalStatus != "running" && row.CompletedAt != nil {
			if end, err := time.Parse(
				time.RFC3339Nano,
				*row.CompletedAt,
			); err == nil &&
				!end.After(now) {
				v.Outcome, v.Ended = "closed", *row.CompletedAt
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
		start, _ := time.Parse(time.RFC3339Nano, v.Opened)
		if v.Outcome != "" {
			ms := at.Sub(start).Milliseconds()
			v.Resolution = &ms
		}
		if claim, err := time.Parse(time.RFC3339Nano, v.FirstClaim); err == nil {
			ms := claim.Sub(start).Milliseconds()
			v.Queue = &ms
		}
		if due, err := time.Parse(time.RFC3339Nano, v.Due); err == nil {
			if v.Outcome == "" {
				v.Overdue = !now.Before(due)
			} else {
				onTime := !at.After(due)
				v.OnTime = &onTime
			}
		}
	}
	return visits
}

func (s *Server) reviewReport(
	w http.ResponseWriter,
	r *http.Request,
	member access.ReviewMember,
	teamID string,
) {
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
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > maxVisits || n%reportPageSize != 0 {
			writeError(w, 422, fmt.Errorf("invalid offset"))
			return
		}
		offset = n
	}
	// Only read the published page. Requests never enumerate runs or schedule work.
	records, _, err := s.modules.ReviewReports().Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("report unavailable"))
		return
	}
	var info reportInfo
	if raw := records["published"]; raw != nil {
		if err = json.Unmarshal(raw, &info); err != nil {
			writeError(w, 503, fmt.Errorf("invalid report"))
			return
		}
	}
	key := reportKey(member.Group, member.Subject)
	if team {
		key = "team"
	}
	page := reportPage{Rows: []reviewVisit{}}
	name := fmt.Sprintf("%s/%d", key, offset)
	if raw := records[name]; raw != nil {
		if err = protection.Unmarshal(reportContext(teamID, info, name), raw, &page); err != nil {
			writeError(w, 503, fmt.Errorf("report unavailable"))
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(
		w,
		200,
		map[string]any{
			"ready":        !info.AsOf.IsZero(),
			"as_of":        info.AsOf,
			"generated_at": info.Generated,
			"stale":        info.AsOf.Before(reportCutoff(time.Now())),
			"partial":      info.Partial,
			"rows":         page.Rows,
			"next":         page.Next,
		},
	)
}
