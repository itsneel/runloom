package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/definition"

	"github.com/google/uuid"
	enum "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type recoveryRequest struct {
	Input    map[string]any `json:"input,omitempty"`
	Batch    string         `json:"batch_id,omitempty"`
	Method   string         `json:"method"`
	Preview  string         `json:"preview"`
	Reason   string         `json:"reason"`
	Evidence string         `json:"evidence"`
}

func (s *Server) operationAction(w http.ResponseWriter, r *http.Request) {
	j, rev, err := s.readJournal(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	run, ok := s.original(w, r, j)
	if !ok {
		return
	}
	if run.WorkflowID != r.PathValue("id") {
		writeError(w, 409, errChanged)
		return
	}
	actor := principal(r).ID
	if actor == "" {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	action := r.PathValue("action")
	if action == "policy" {
		if operationsRole(r) != "admin" {
			writeError(w, 403, access.ErrForbidden)
			return
		}
		var p recoveryPolicy
		if decodeStrictJSON(w, r, &p) != nil || p.Max < 1 || p.Max > 10 || p.Days < 1 ||
			p.Days > 30 {
			writeError(w, 422, errors.New("choose 1–10 attempts and a 1–30 day window"))
			return
		}
		if p.Revision != j.policy(run).Revision {
			operationsError(w, errChanged)
			return
		}
		members, _ := r.Context().Value(operationMembersKey{}).(map[string]access.Member)
		valid := map[string]bool{}
		for _, m := range members {
			if m.Role == "viewer" && m.UserID != "" {
				valid[m.UserID] = true
			}
		}
		for _, id := range p.Operators {
			if !valid[id] {
				writeError(w, 422, errors.New("choose active viewers in this team"))
				return
			}
			delete(valid, id)
		}
		if p.Operators == nil {
			p.Operators = []string{}
		}
		p.Revision++
		j.Policies[policyKey(run)] = p
		if err = s.saveJournal(r.Context(), j, rev); err != nil {
			operationsError(w, err)
			return
		}
		s.audit(
			store.AuditEvent{
				Actor:        actor,
				DefinitionID: run.DefinitionID,
				WorkflowID:   run.WorkflowID,
				EventType:    "recovery.policy_changed",
				Payload:      map[string]any{"version": run.DefinitionVersion, "policy": p},
			},
		)
		writeJSON(w, 200, p)
		return
	}
	if action != "preview" && action != "confirm" {
		writeError(w, 404, errors.New("unknown recovery action"))
		return
	}
	var body recoveryRequest
	if decodeStrictJSON(w, r, &body) != nil ||
		body.Method != "correct" && body.Method != "restart" && body.Method != "retry" &&
			body.Method != "resolve" {
		writeError(
			w,
			422,
			errors.New(
				"choose original restart, corrected restart, failed-node retry or manual "+
					"resolution",
			),
		)
		return
	}
	if body.Batch != "" {
		if uid, e := uuid.Parse(
			body.Batch,
		); e != nil || uid.String() != body.Batch || uid == uuid.Nil ||
			(body.Method != "retry" && body.Method != "restart") {
			writeError(
				w,
				422,
				errors.New("a batch requires a valid ID and a retry or restart method"),
			)
			return
		}
	}
	if (body.Method == "correct") != (body.Input != nil) {
		writeError(
			w,
			422,
			errors.New("only a corrected restart accepts a replacement input object"),
		)
		return
	}
	if (body.Method == "correct" || body.Method == "resolve") && !operationsStaff(r) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	body.Evidence = strings.TrimSpace(body.Evidence)
	if action == "preview" && (body.Preview != "" || body.Reason != "" || body.Evidence != "") {
		writeError(w, 422, errors.New("confirmation fields are not allowed during preview"))
		return
	}
	if action == "confirm" {
		if body.Preview == "" || !cleanReason(body.Reason) ||
			body.Method == "resolve" && !cleanReason(body.Evidence) ||
			body.Method != "resolve" && body.Evidence != "" {
			writeError(
				w,
				422,
				errors.New(
					"a reason and, for manual resolution, an evidence reference are required",
				),
			)
			return
		}
		if replayRecovery(w, j, run, actor, body) {
			return
		}
		if body.Method != "resolve" {
			// Serialize admission against publication and retirement without granting
			// the operator access to a draft or an edit-lock token.
			release, e := s.modules.Projects.BeginDefinitionWrite(
				r.Context(),
				run.DefinitionID,
				actor,
				"",
			)
			if e != nil {
				s.recoveryConflict(w, r, run, actor, body)
				return
			}
			defer release()
			j, rev, err = s.readJournal(r.Context())
			if err != nil {
				operationsError(w, err)
				return
			}
			if replayRecovery(w, j, run, actor, body) {
				return
			}
			if !operationsAccess(r, j.policy(run)) {
				writeError(w, 403, access.ErrForbidden)
				return
			}
		}
	}
	// Every row is admitted separately under its current policy. Committed
	// confirmations above remain idempotent even after bulk is disabled.
	if body.Batch != "" && !j.policy(run).Bulk {
		writeError(w, 403, errors.New("bulk recovery is disabled for this version"))
		return
	}
	retired, err := s.modules.Catalog.Retirements(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	item, d := s.failure(r, j, run, retired, true)
	if body.Method == "retry" {
		if item.RetryBlock != "" || item.checkpoint == nil {
			writeError(w, 409, errChanged)
			return
		}
		item.First = item.Step
	}
	last := j.latest(run)
	if last.active() || last.closed() || body.Method == "restart" && item.Block != "" {
		writeError(w, 409, errors.New(item.Block))
		return
	}
	var input model.RunInput
	if body.Method != "resolve" {
		replacement := run.Input
		if body.Method == "correct" {
			if !item.CanCorrect {
				writeError(w, 409, errChanged)
				return
			}
			if definition.ValidateInput(d.InputSchema, body.Input) != nil ||
				recoveryHash(body.Input) == recoveryHash(run.Input) {
				writeError(
					w,
					422,
					errors.New("provide different input matching the published schema"),
				)
				return
			}
			replacement = body.Input
			item.Changes = compareInputs(run.Input, replacement)
		}
		input, err = s.prepareRun(r, d, replacement)
		if err != nil {
			writeError(w, 409, errors.New("original version is no longer executable"))
			return
		}
	}
	if body.Method == "retry" {
		raw, e := json.Marshal([]any{input, item.checkpoint})
		if e != nil || len(raw) > definition.MaxDefinitionBytes {
			writeError(w, 409, errors.New("combined input and checkpoint exceed the payload limit"))
			return
		}
	}
	fingerprint := recoveryHash(
		[]any{item, item.checkpoint, body.Method, body.Batch, input, j.policy(run), last.ID},
	)
	if fingerprint == "" {
		operationsError(w, errChanged)
		return
	}
	if action == "preview" {
		id := uuid.NewString()
		expiry := time.Now().UTC().Add(5 * time.Minute)
		j.Previews[id] = recoveryPreview{
			Actor:       actor,
			Original:    run.WorkflowID,
			Run:         run.TemporalRunID,
			Method:      body.Method,
			Fingerprint: fingerprint,
			Until:       expiry,
		}
		if err = s.saveJournal(r.Context(), j, rev); err != nil {
			operationsError(w, err)
			return
		}
		writeJSON(
			w,
			200,
			map[string]any{"preview": id, "expires": expiry, "plan": item, "method": body.Method},
		)
		return
	}
	preview, exists := j.Previews[body.Preview]
	if !exists || preview.Actor != actor || preview.Original != run.WorkflowID ||
		preview.Run != run.TemporalRunID ||
		preview.Method != body.Method ||
		preview.Fingerprint != fingerprint ||
		!time.Now().Before(preview.Until) {
		operationsError(w, errChanged)
		return
	}
	now := time.Now().UTC()
	a := recoveryAttempt{
		Batch:          body.Batch,
		ID:             body.Preview,
		Original:       run.WorkflowID,
		OriginalRun:    run.TemporalRunID,
		Definition:     run.DefinitionID,
		Version:        run.DefinitionVersion,
		Actor:          actor,
		Created:        now,
		Reason:         body.Reason,
		Evidence:       body.Evidence,
		Method:         body.Method,
		PolicyRevision: j.policy(run).Revision,
	}
	if body.Method == "resolve" {
		a.Status = "manual"
		a.Finished = &now
	} else {
		a.Status = "dispatching"
		a.Step = item.First
		if body.Method == "retry" {
			a.Reused = item.Reused
		}
		a.Workflow = "recovery-" + uuid.NewString()
		j.Links[a.Workflow] = a.ID
		tagRun(&input, a.Workflow, "recovery", false)
		input.Tags = run.Tags
	}
	if a.Method == "correct" {
		j.Digests[a.ID] = inputDigest(a.ID, body.Input)
	}
	j.Actions[a.ID] = a
	k := chainKey(run)
	j.Chains[k] = append(j.Chains[k], a.ID)
	delete(j.Previews, a.ID)
	if err = s.saveJournal(r.Context(), j, rev); err != nil {
		if errors.Is(err, errChanged) {
			s.recoveryConflict(w, r, run, actor, body)
		} else {
			operationsError(w, err)
		}
		return
	}
	s.recoveryAudit(a)
	if a.Status == "manual" {
		writeJSON(w, 200, a)
		return
	}
	// The committed ID is the only one ever dispatched. HTTP cancellation or
	// an ambiguous reply leaves a durable intent for describe-only reconciliation.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 12*time.Second)
	defer cancel()
	opts := client.StartWorkflowOptions{
		ID:                                       a.Workflow,
		TaskQueue:                                s.taskQueue,
		WorkflowIDReusePolicy:                    enum.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}
	if input.Metadata != nil {
		opts.TypedSearchAttributes = input.Metadata.SearchAttributes()
	}
	workflowType, args := "RunloomWorkflow", []any{input}
	if body.Method == "retry" {
		workflowType = "RunloomRetryWorkflow"
		args = append(args, *item.checkpoint)
	}
	started, startErr := s.temporal.ExecuteWorkflow(ctx, opts, workflowType, args...)
	if startErr == nil {
		a.Run = started.GetRunID()
	}
	s.syncRecovery(ctx, a)
	if fresh, _, e := s.readJournal(ctx); e == nil {
		a = fresh.Actions[a.ID]
	}
	writeJSON(w, 202, a)
}

func replayRecovery(
	w http.ResponseWriter,
	j recoveryJournal,
	r store.RunRecord,
	actor string,
	b recoveryRequest,
) bool {
	a, ok := j.Actions[b.Preview]
	if !ok {
		return false
	}
	if a.Method == "correct" && j.Digests[a.ID] != inputDigest(a.ID, b.Input) {
		operationsError(w, errChanged)
		return true
	}
	if a.Batch != b.Batch || a.Original != r.WorkflowID || a.OriginalRun != r.TemporalRunID ||
		a.Actor != actor ||
		a.Method != b.Method ||
		a.Reason != b.Reason ||
		a.Evidence != b.Evidence {
		operationsError(w, errChanged)
	} else {
		writeJSON(w, 200, a)
	}
	return true
}

func (s *Server) recoveryConflict(
	w http.ResponseWriter,
	r *http.Request,
	run store.RunRecord,
	actor string,
	b recoveryRequest,
) {
	j, _, err := s.readJournal(r.Context())
	if err != nil {
		operationsError(w, err)
		return
	}
	if !operationsAccess(r, j.policy(run)) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	if !replayRecovery(w, j, run, actor, b) {
		operationsError(w, errChanged)
	}
}

func (s *Server) recoveryAudit(a recoveryAttempt) {
	s.audit(
		store.AuditEvent{
			Actor:        a.Actor,
			WorkflowID:   a.Original,
			DefinitionID: a.Definition,
			EventType:    "recovery." + a.Status,
			Payload: map[string]any{
				"attempt":         a.ID,
				"batch_id":        a.Batch,
				"original_run_id": a.OriginalRun,
				"workflow_id":     a.Workflow,
				"run_id":          a.Run,
				"version":         a.Version,
				"method":          a.Method,
				"revision":        a.PolicyRevision,
			},
		},
	)
}

func (s *Server) reconcileOperations(ctx context.Context) {
	j, _, err := s.readJournal(ctx)
	if err != nil {
		return
	}
	for _, a := range j.Actions {
		if a.active() && ctx.Err() == nil {
			s.syncRecovery(ctx, a)
		}
	}
}

func (s *Server) syncRecovery(ctx context.Context, a recoveryAttempt) {
	if !a.active() || s.temporal == nil {
		return
	}
	next := a
	if a.Status == "dispatching" {
		if next.Run == "" {
			desc, err := s.temporal.DescribeWorkflowExecution(ctx, a.Workflow, "")
			if err != nil {
				var missing *serviceerror.NotFound
				if !errors.As(err, &missing) || time.Since(a.Created) < 2*time.Minute {
					return
				}
				next.Status = "not_started"
				next.Failure = "No execution found after the dispatch deadline."
			} else {
				next.Run = desc.GetWorkflowExecutionInfo().GetExecution().GetRunId()
				if next.Run == "" {
					return
				}
			}
		}
		if next.Run != "" {
			source, e := s.modules.Runs.GetRun(a.Original)
			if e != nil || source.TemporalRunID != a.OriginalRun {
				return
			}
			if source.Metadata != nil {
				m := *source.Metadata
				m.RootExecutionID = a.Workflow
				m.Source = "recovery"
				source.Metadata = &m
			}
			if existing, e := s.modules.Runs.GetRun(a.Workflow); e != nil {
				if a.Method == "correct" {
					// On ambiguous dispatch, recover the *accepted* input from Temporal,
					// never substitute the original or store a copy in the journal.
					j, _, e := s.readJournal(ctx)
					if e != nil {
						return
					}
					start, ok := s.recoveryStart(ctx, a.Workflow, next.Run)
					if !ok || start.Source != "recovery" || start.Definition.ID != a.Definition ||
						start.Definition.Version != a.Version ||
						j.Digests[a.ID] != inputDigest(a.ID, start.Input) {
						return
					}
					source.Input = start.Input
				}
				err := s.recordStarted(
					store.RunRecord{
						WorkflowID:        a.Workflow,
						TemporalRunID:     next.Run,
						TriggerType:       "recovery",
						DefinitionID:      a.Definition,
						DefinitionVersion: a.Version,
						Tags:              source.Tags,
						Metadata:          source.Metadata,
						Input:             source.Input,
						TemporalStatus:    "running",
						CreatedAt:         a.Created.Format(time.RFC3339Nano),
					},
					a.Actor,
				)
				if err != nil {
					return
				}
			} else if existing.TemporalRunID != next.Run {
				return
			}
			next.Status = "running"
		}
	}
	if next.Status == "running" {
		run, err := s.modules.Runs.GetRun(next.Workflow)
		if err != nil || run.TemporalRunID != next.Run {
			return
		}
		if runStatusFinished(run.TemporalStatus) {
			next.Status = run.TemporalStatus
			if next.Status != "completed" {
				next.Failure = "Recovery ended without completing."
				if next.Status == "failed" {
					next.Failure = s.failedRun(ctx, next.Workflow, next.Run).Message
				}
			}
		}
	}
	if !next.active() {
		now := time.Now().UTC()
		next.Finished = &now
	}
	if next.Status == a.Status {
		return
	}
	j, rev, err := s.readJournal(ctx)
	if err != nil || j.Actions[a.ID].Status != a.Status {
		return
	}
	j.Actions[a.ID] = next
	if s.saveJournal(ctx, j, rev) == nil {
		s.recoveryAudit(next)
	}
}
