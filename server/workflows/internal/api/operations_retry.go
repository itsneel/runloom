package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// Accept only an unambiguous top-level boundary. A prior successful HTTP
// response may be reused, never re-issued. No nested paths or cleanup handlers.
func checkpoint(
	item *failureItem,
	d model.Definition,
	state model.RunState,
	code string,
) *model.RetryCheckpoint {
	if state.Status != "failed" || state.DefinitionID != d.ID ||
		state.DefinitionVersion != d.Version ||
		state.CurrentStep == nil || state.CurrentStep.ID != item.Step ||
		len(d.SignalHandlers) > 0 ||
		len(d.Webhooks) > 0 {
		return nil
	}
	n := len(state.CompletedSteps)
	if n >= len(d.Steps) || d.Steps[n].ID != item.Step {
		return nil
	}
	cp := &model.RetryCheckpoint{
		RunID:     item.Run,
		Step:      item.Step,
		Completed: map[string]model.StepOutput{},
	}
	for i, step := range d.Steps {
		if len(step.Then)+len(step.Else)+len(step.Branches) > 0 || step.ForEach != nil ||
			step.Repeat != nil ||
			step.ContinueOnError {
			return nil
		}
		if i < n {
			out, ok := state.Steps[step.ID]
			if !ok || out.Status != "completed" || state.CompletedSteps[i] != step.ID ||
				step.Type == "end" ||
				step.Type == "fail" {
				return nil
			}
			cp.Completed[step.ID] = model.StepOutput{Output: out.Output}
			if step.Type == "http" {
				result, _ := out.Output.(map[string]any)
				status, _ := result["status_code"].(float64)
				if status < 200 || status >= 300 {
					return nil
				}
				continue
			}
		}
		if i == n && step.Type == "email" && code == "EMAIL_BEFORE_DATA" && item.Count == 0 {
			continue
		}
		if len(recoveryEffects(model.Definition{Steps: []model.Step{step}})) != 0 {
			return nil
		}
	}
	return cp
}

func (s *Server) loadCheckpoint(
	r *http.Request,
	item *failureItem,
	d model.Definition,
	code string,
) {
	item.RetryBlock = "A compatible worker and an unambiguous failed step with retained " +
		"outputs are required."
	if code == "" || item.Step == "" {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	data, err := s.temporal.QueryWorkflow(ctx, item.ID, item.Run, "retry_checkpoint_v1")
	var state model.RunState
	if err != nil || data == nil || data.Get(&state) != nil {
		return
	}
	cp := checkpoint(item, d, state, code)
	if cp == nil {
		item.RetryBlock = "Unsafe or incomplete checkpoint. External delivery, nested paths " +
			"and approvals cannot be assumed safe."
		return
	}
	raw, err := json.Marshal(cp)
	if err != nil || len(raw) > definition.MaxDefinitionBytes {
		item.RetryBlock = "Checkpoint exceeds the workflow payload limit."
		return
	}
	item.checkpoint = cp
	item.Reused = state.CompletedSteps
	item.EmailRetry = d.Steps[len(state.CompletedSteps)].Type == "email"
	item.RetryBlock = ""
}
