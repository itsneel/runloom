package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type reviewRun struct {
	Workflow   string   `json:"workflow"`
	Run        string   `json:"run"`
	Definition string   `json:"definition"`
	Version    int      `json:"version"`
	Status     string   `json:"status"`
	StartedAt  string   `json:"started_at"`
	Tags       []string `json:"tags,omitempty"`
}

func canReviewRun(row store.RunRecord, group string) bool {
	if row.State == nil || row.TemporalRunID == "" || group == "" {
		return false
	}
	if row.State.ReviewGroups[group] {
		return true
	}
	for _, g := range row.State.WaitingApprovals {
		if g.Group == group && g.TaskID != "" {
			return true
		}
	}
	return false
}

func reviewSummary(row store.RunRecord) reviewRun {
	status := row.TemporalStatus
	if status == "running" && row.State.Status != "" {
		status = row.State.Status
	}
	return reviewRun{
		row.WorkflowID,
		row.TemporalRunID,
		row.DefinitionID,
		row.DefinitionVersion,
		status,
		row.CreatedAt,
		row.Tags,
	}
}

func (s *Server) reviewRuns(w http.ResponseWriter, r *http.Request, group string, path []string) {
	if len(path) == 1 {
		row, err := s.modules.Runs.GetRun(path[0])
		if err != nil || row.TemporalRunID != r.URL.Query().Get("run") ||
			!canReviewRun(row, group) {
			writeError(w, 404, fmt.Errorf("review run unavailable"))
			return
		}
		activity := []model.ReviewActivity{}
		for _, event := range row.State.ReviewActivity {
			if event.Group == group {
				activity = append(activity, event)
			}
		}
		decisions := []model.ReviewEvent{}
		for _, event := range row.State.ReviewDecisions {
			if event.Group == group || event.FromGroup == group {
				decisions = append(decisions, event)
			}
		}
		tasks := []reviewTask{}
		for _, gate := range row.State.WaitingApprovals {
			if row.TemporalStatus == "running" && gate.Group == group && gate.TaskID != "" {
				tasks = append(
					tasks,
					reviewTask{
						DraftRun:     row.DefinitionVersion == 0,
						ApprovalGate: gate,
						Tags:         row.Tags,
						Workflow:     row.WorkflowID,
						Run:          row.TemporalRunID,
						Definition:   row.DefinitionID,
					},
				)
			}
		}
		var upcoming []model.CurrentStep
		if row.DefinitionVersion > 0 {
			if d, err := s.modules.Catalog.Get(
				row.DefinitionID,
				&row.DefinitionVersion,
			); err == nil {
				upcoming = unreachedReviewSteps(d, row.State.ReviewNodes)
			}
		}
		writeJSON(
			w,
			200,
			map[string]any{
				"activity":           activity,
				"activity_truncated": row.State.ReviewLogFull,
				"unreached":          upcoming,
				"summary":            reviewSummary(row),
				"nodes":              row.State.ReviewNodes,
				"omitted":            row.State.ReviewOmitted,
				"tasks":              tasks,
				"decisions":          decisions,
			},
		)
		return
	}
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
	result := []reviewRun{}
	for _, row := range rows {
		if canReviewRun(row, group) {
			result = append(result, reviewSummary(row))
		}
	}
	next := 0
	if len(rows) == 50 {
		next = offset + 50
	}
	writeJSON(w, 200, map[string]any{"runs": result, "next": next})
}

// Publish only node labels from the immutable definition pinned to this run.
func unreachedReviewSteps(d model.Definition, nodes []model.ReviewNode) []model.CurrentStep {
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[n.StepID] = true
	}
	var result []model.CurrentStep
	var visit func([]model.Step)
	visit = func(steps []model.Step) {
		for _, s := range steps {
			if !seen[s.ID] {
				result = append(result, model.CurrentStep{ID: s.ID, Name: s.Name, Type: s.Type})
			}
			visit(s.Then)
			visit(s.Else)
			for _, b := range s.Branches {
				visit(b.Steps)
			}
		}
	}
	visit(model.ExecutionSteps(d))
	return result
}
