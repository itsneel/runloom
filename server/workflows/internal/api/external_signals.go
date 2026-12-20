package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type signalTarget struct {
	Name   string `json:"signal_name"`
	Kind   string `json:"kind"`
	StepID string `json:"step_id"`
}

// Report runtime names (including scoped iteration IDs), never prompts,
// payloads, schemas or prior handler output.
func externalSignalTargets(state model.RunState) []signalTarget {
	var targets []signalTarget
	for name, h := range state.SignalHandlers {
		if h.ExternalOnly && h.Accepting {
			targets = append(targets, signalTarget{name, "handler", h.ID})
		}
	}
	for name, g := range state.WaitingSignals {
		if g.ExternalOnly {
			targets = append(targets, signalTarget{name, "wait", g.StepID})
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	return targets
}

func consumerSignal(
	w http.ResponseWriter,
	r *http.Request,
	s *Server,
	run consumer.Run,
	name, clientID string,
) error {
	var body struct {
		EventID string          `json:"event_id"`
		Payload json.RawMessage `json:"payload"`
	}
	var payload any
	if decodeStrictJSON(w, r, &body) != nil || json.Unmarshal(body.Payload, &payload) != nil {
		return cerror(422, "invalid_request", "Provide event_id and payload.")
	}
	id, err := uuid.Parse(body.EventID)
	if err != nil || id.String() != body.EventID {
		return cerror(422, "invalid_event_id", "Use a lowercase UUID for event_id.")
	}
	raw, err := definition.CanonicalDataJSON(payload)
	if err != nil || len(raw) > 64*1024 {
		return cerror(422, "invalid_payload", "Signal payload must be JSON up to 64 KiB.")
	}
	inactive := cerror(409, "signal_not_active", "No active external signal with this name.")
	if run.TemporalRunID == "" || consumer.Terminal(run.Status) {
		return inactive
	}
	ctx := r.Context()
	encoded, err := s.temporal.QueryWorkflow(ctx, run.ID, run.TemporalRunID, "status")
	if err != nil {
		return err
	}
	var state model.RunState
	if err := encoded.Get(&state); err != nil {
		return err
	}
	h := state.SignalHandlers[name]
	if h.ExternalOnly && h.Accepting {
		if len(h.InputSchema) > 0 && definition.ValidateInput(h.InputSchema, payload) != nil {
			return cerror(422, "invalid_payload", "Payload does not match the signal schema.")
		}
	} else if !state.WaitingSignals[name].ExternalOnly {
		return inactive
	}
	event := model.WorkflowEvent{
		Actor:      "service-account:" + clientID,
		SignalName: name,
		EventID:    body.EventID,
		Payload:    payload,
	}
	handle, err := s.temporal.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
		WorkflowID: run.ID, RunID: run.TemporalRunID, UpdateName: model.ExternalSignalUpdate,
		Args: []any{event}, WaitForStage: client.WorkflowUpdateStageCompleted,
	})
	var outcome string
	if err == nil {
		err = handle.Get(ctx, &outcome)
	}
	if err != nil {
		var missing *serviceerror.NotFound
		if errors.As(err, &missing) {
			return inactive
		}
		return err
	}
	switch outcome {
	case "accepted", "duplicate":
		if outcome == "accepted" {
			s.audit(
				store.AuditEvent{
					WorkflowID:   run.ID,
					DefinitionID: run.DefinitionID,
					EventType:    "signal.received",
					StepID:       name,
					Actor:        event.Actor,
					Payload:      map[string]any{"event_id": event.EventID},
				},
			)
		}
		writeJSON(w, 202, map[string]bool{"accepted": true, "duplicate": outcome == "duplicate"})
		return nil
	case "forbidden":
		return cerror(403, "forbidden", "Signal sender does not own this execution.")
	case "conflict":
		return cerror(
			409,
			"event_id_conflict",
			"Event ID already used with a different signal or payload.",
		)
	case "limit":
		return cerror(429, "signal_limit", "Run signal or pending handler limit reached.")
	case "invalid":
		return cerror(422, "invalid_payload", "Invalid signal delivery.")
	default:
		return inactive
	}
}
