package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type completedReview struct {
	DraftRun bool `json:"draft_run,omitempty"`
	model.ReviewEvent
	Workflow   string   `json:"workflow"`
	Run        string   `json:"run"`
	Definition string   `json:"definition"`
	Status     string   `json:"status"`
	Tags       []string `json:"tags,omitempty"`
}

func (s *Server) completedReviews(w http.ResponseWriter, r *http.Request, group string) {
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 1000000 {
			writeError(w, 422, fmt.Errorf("invalid offset"))
			return
		}
		offset = n
	}
	rows, err := s.modules.Runs.SearchRuns(r.Context(), store.RunFilter{Offset: offset, Limit: 50})
	if err != nil {
		writeError(w, 503, fmt.Errorf("review history unavailable"))
		return
	}
	tasks := []completedReview{}
	for _, row := range rows {
		if !canReviewRun(row, group) {
			continue
		}
		for _, e := range row.State.ReviewDecisions {
			if e.Group == group && e.Operation != "escalate" {
				tasks = append(
					tasks,
					completedReview{
						DraftRun:    row.DefinitionVersion == 0,
						ReviewEvent: e,
						Workflow:    row.WorkflowID,
						Run:         row.TemporalRunID,
						Definition:  row.DefinitionID,
						Status:      reviewSummary(row).Status,
						Tags:        row.Tags,
					},
				)
			}
		}
	}
	next := 0
	if len(rows) == 50 {
		next = offset + 50
	}
	writeJSON(w, 200, map[string]any{"tasks": tasks, "next": next})
}
