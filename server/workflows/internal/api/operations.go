package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	enum "go.temporal.io/api/enums/v1"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type (
	operationMembersKey struct{}
	failureItem         struct {
		CanCorrect bool          `json:"can_correct,omitempty"`
		Changes    *inputChanges `json:"input_changes,omitempty"`
		ID         string        `json:"workflow_id"`
		Run        string        `json:"run_id"`
		Definition string        `json:"definition_id"`
		Name       string        `json:"name"`
		Version    int           `json:"version"`
		Step       string        `json:"step"`
		Error      string        `json:"error"`
		FailedAt   string        `json:"failed_at"`
		Status     string        `json:"status"`
		Block      string        `json:"blocked,omitempty"`
		First      string        `json:"first,omitempty"`
		Effects    []string      `json:"effects"`
		RetryBlock string        `json:"retry_blocked,omitempty"`
		Reused     []string      `json:"reused,omitempty"`
		EmailRetry bool          `json:"email_retry,omitempty"`
		checkpoint *model.RetryCheckpoint
		Count      int `json:"attempt_count"`
	}
)

type failureDetail struct {
	failureItem
	History    []recoveryAttempt `json:"history"`
	Children   map[string]string `json:"children,omitempty"`
	Policy     *recoveryPolicy   `json:"policy,omitempty"`
	Viewers    []access.Member   `json:"viewers,omitempty"`
	CanResolve bool              `json:"can_resolve"`
}

func operationsRole(r *http.Request) string {
	role, _ := r.Context().Value(teamRoleKey{}).(string)
	return role
}

func operationsStaff(r *http.Request) bool {
	return operationsRole(r) == "admin" || operationsRole(r) == "editor"
}

func operationsAccess(r *http.Request, p recoveryPolicy) bool {
	return operationsStaff(r) ||
		operationsRole(r) == "viewer" && slices.Contains(p.Operators, principal(r).ID)
}

func originalFailure(run store.RunRecord) bool {
	return run.TemporalStatus == "failed" && run.DefinitionVersion > 0 &&
		run.TriggerType != "recovery" &&
		run.TriggerType != "child" &&
		!store.RunIsTest(run) &&
		(run.State == nil || run.State.ParentWorkflowID == "") &&
		(run.Metadata == nil || run.Metadata.RootExecutionID == "" ||
			run.Metadata.RootExecutionID == run.WorkflowID)
}

func failureTime(run store.RunRecord) string {
	if run.CompletedAt != nil && *run.CompletedAt != "" {
		return *run.CompletedAt
	}
	return run.UpdatedAt
}

// Only local, bounded computation may be restarted. Unknown and future node
// kinds fail closed. A policy never overrides the effect or history checks.
func recoveryEffects(d model.Definition) []string {
	reasons := []string{}
	if len(d.Webhooks) > 0 {
		reasons = append(reasons, "Outgoing webhooks")
	}
	if len(d.SignalHandlers) > 0 {
		reasons = append(reasons, "Signal handlers")
	}
	for _, step := range d.Steps {
		if len(step.Then)+len(step.Else)+len(step.Branches) > 0 || step.ForEach != nil ||
			step.Repeat != nil {
			reasons = append(reasons, step.ID+" · nested steps")
			continue
		}
		switch step.Type {
		case "transform", "collection", "merge", "end", "fail", "wait", "code":
			continue
		case "activity":
			if step.Activity == "runloom.echo" {
				continue
			}
		}
		reasons = append(reasons, step.ID+" · "+step.Type)
	}
	return reasons
}

func (s *Server) failure(
	r *http.Request,
	j recoveryJournal,
	run store.RunRecord,
	retired map[string]time.Time,
	inspect bool,
) (failureItem, model.Definition) {
	item := failureItem{
		ID:         run.WorkflowID,
		Run:        run.TemporalRunID,
		Definition: run.DefinitionID,
		Version:    run.DefinitionVersion,
		Name:       run.DefinitionID,
		FailedAt:   failureTime(run),
		Error:      runfailure.Unknown().Message,
		Status:     "unresolved",
		Effects:    []string{},
		Count:      len(j.Chains[chainKey(run)]),
	}
	if run.State != nil && run.State.CurrentStep != nil {
		item.Step = run.State.CurrentStep.ID
		item.Error = "The workflow step failed."
	}
	code := ""
	if inspect && run.TemporalRunID != "" && s.temporal != nil {
		f := s.failedRun(r.Context(), run.WorkflowID, run.TemporalRunID)
		if f.StepID != "" {
			code = f.ErrorCode
			item.Step = f.StepID
			item.Error = f.Message
		}
	}
	p := j.policy(run)
	last := j.latest(run)
	d, err := s.modules.Catalog.Get(run.DefinitionID, &run.DefinitionVersion)
	if err == nil {
		item.Name = d.Name
		if len(d.Steps) > 0 {
			item.First = d.Steps[0].ID
		}
		item.Effects = recoveryEffects(d)
		if !inspect && item.Step != "" {
			for _, step := range d.Steps {
				if step.ID == item.Step {
					item.Error = step.Type + " step failed"
					break
				}
			}
		}
	}
	_, isRetired := retired[run.DefinitionID]
	end, e := time.Parse(time.RFC3339Nano, item.FailedAt)
	switch {
	case last.closed() || last.active():
		item.Status = last.Status
		item.Block = "This failure is resolved or already has an active attempt."
	case isRetired:
		item.Block = "This workflow is retired."
	case err != nil || d.Version != run.DefinitionVersion || d.Kind == "child" || item.First == "":
		item.Block = "The published main workflow is unavailable."
	case run.TriggerType != "manual":
		item.Block = "Only Studio manual runs can be restarted. The original trigger or " +
			"service grant cannot be reproduced."
	case run.TemporalRunID == "":
		item.Block = "The original execution ID is missing."
	case item.Count >= p.Max:
		item.Block = "The recovery attempt limit was reached."
	case e != nil || end.After(time.Now()) || time.Since(end) > time.Duration(p.Days)*24*time.Hour:
		item.Block = "Outside the recovery window."
	case definition.EnvironmentRequest(d, nil) != nil:
		item.Block = "The original variable snapshot cannot be guaranteed."
	case definition.ValidateInput(d.InputSchema, run.Input) != nil:
		item.Block = "The original input no longer validates."
	case inspect && (p.Enabled || p.Retry || p.Correct) && !s.verifiedHistory(r, run, d):
		item.Block = "Original Temporal history is unavailable, changed or incompatible."
	}
	item.CanCorrect = inspect && operationsStaff(r) && p.Correct && item.Block == "" &&
		len(item.Effects) == 0
	item.RetryBlock = item.Block
	if item.Block == "" {
		if len(item.Effects) > 0 {
			item.Status = "verification"
			item.Block = "Full restart could repeat external actions or control paths."
		} else if !p.Enabled {
			item.Block = "An admin must enable restart for this published version."
		}
		if !p.Retry {
			item.RetryBlock = "Failed-node retry is disabled for this version."
		} else if inspect {
			s.loadCheckpoint(r, &item, d, code)
		}
	}
	return item, d
}

func (s *Server) verifiedHistory(r *http.Request, run store.RunRecord, d model.Definition) bool {
	if s.temporal == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	desc, err := s.temporal.DescribeWorkflowExecution(ctx, run.WorkflowID, "")
	if err != nil {
		return false
	}
	info := desc.GetWorkflowExecutionInfo()
	if info.GetExecution().GetRunId() != run.TemporalRunID ||
		info.GetStatus() != enum.WORKFLOW_EXECUTION_STATUS_FAILED {
		return false
	}
	input, ok := s.recoveryStart(ctx, run.WorkflowID, run.TemporalRunID)
	if !ok {
		return false
	}
	return input.TeamID == r.Header.Get("X-Runloom-Team") && input.Source == "manual" &&
		!input.IsTest &&
		input.ParentWorkflowID == "" &&
		len(input.InheritedHooks) == 0 &&
		len(input.Definitions) == 0 &&
		recoveryHash(input.Input) == recoveryHash(run.Input) &&
		recoveryHash(input.Definition) == recoveryHash(d)
}

func (s *Server) recoveryStart(
	ctx context.Context,
	workflowID, runID string,
) (input model.RunInput, ok bool) {
	it := s.temporal.GetWorkflowHistory(
		ctx,
		workflowID,
		runID,
		false,
		enum.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT,
	)
	if !it.HasNext() {
		return input, false
	}
	event, err := it.Next()
	if err != nil {
		return input, false
	}
	start := event.GetWorkflowExecutionStartedEventAttributes()
	dc, err := protection.DataConverter()

	if err != nil || start.GetWorkflowType().GetName() != "RunloomWorkflow" ||
		dc.FromPayloads(start.GetInput(), &input) != nil {
		return input, false
	}
	return input, true
}

func operationsError(w http.ResponseWriter, err error) {
	if errors.Is(err, errChanged) {
		writeError(w, 409, errChanged)
		return
	}
	writeError(w, 503, errors.New("operations unavailable"))
}

func (s *Server) operationsList(w http.ResponseWriter, r *http.Request) {
	j, _, err := s.readJournal(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	if !operationsStaff(r) {
		granted := false
		for _, p := range j.Policies {
			if operationsAccess(r, p) {
				granted = true
				break
			}
		}
		if !granted {
			writeError(w, 403, access.ErrForbidden)
			return
		}
	}
	f := store.RunFilter{Limit: 80, Status: "failed", RunType: "other"}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		c, e := store.DecodeRunCursor(cursor)
		if e != nil {
			writeError(w, 400, e)
			return
		}
		f.Cursor = c
	}
	page, err := s.modules.Runs.SearchRunPage(r.Context(), f)
	if err != nil {
		operationsError(w, err)
		return
	}
	retired, err := s.modules.Catalog.Retirements(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	items := []failureItem{}
	for _, run := range page.Runs {
		if !originalFailure(run) || !operationsAccess(r, j.policy(run)) {
			continue
		}
		item, d := s.failure(r, j, run, retired, false)
		if d.Kind != "child" {
			items = append(items, item)
		}
	}
	next := ""
	if page.Next != nil {
		next = page.Next.Encode()
	}
	writeJSON(w, 200, map[string]any{"items": items, "next": next})
}

func (s *Server) original(
	w http.ResponseWriter,
	r *http.Request,
	j recoveryJournal,
) (store.RunRecord, bool) {
	id := r.PathValue("id")
	linked := j.Links[id]
	if linked != "" {
		id = j.Actions[linked].Original
	}
	run, err := s.modules.Runs.GetRun(id)
	if err != nil || !originalFailure(run) || !operationsAccess(r, j.policy(run)) ||
		linked != "" && j.Actions[linked].OriginalRun != run.TemporalRunID {
		writeError(w, 404, errors.New("failure unavailable"))
		return run, false
	}
	return run, true
}

func (s *Server) operationDetail(w http.ResponseWriter, r *http.Request) {
	j, _, err := s.readJournal(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	run, ok := s.original(w, r, j)
	if !ok {
		return
	}
	if last := j.latest(run); last.active() {
		s.syncRecovery(r.Context(), last)
		j, _, err = s.readJournal(r.Context())
		if err != nil {
			operationsError(w, err)
			return
		}
	}
	retired, err := s.modules.Catalog.Retirements(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	if !operationsAccess(r, j.policy(run)) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	item, _ := s.failure(r, j, run, retired, true)
	detail := failureDetail{
		failureItem: item,
		History:     []recoveryAttempt{},
		CanResolve:  operationsStaff(r) && !j.latest(run).closed() && !j.latest(run).active(),
	}
	if run.State != nil {
		detail.Children = run.State.ChildWorkflows
	}
	for _, id := range j.Chains[chainKey(run)] {
		detail.History = append(detail.History, j.Actions[id])
	}
	if operationsRole(r) == "admin" {
		p := j.policy(run)
		detail.Policy = &p
		members, _ := r.Context().Value(operationMembersKey{}).(map[string]access.Member)
		for _, m := range members {
			if m.Role == "viewer" && m.UserID != "" {
				detail.Viewers = append(detail.Viewers, m)
			}
		}
	}
	writeJSON(w, 200, detail)
}

func cleanReason(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 500 && !strings.ContainsAny(s, "\r\n\x00")
}
