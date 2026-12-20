package engine

import (
	"crypto/sha256"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func RunloomWorkflowWithExternalSignals(
	ctx workflow.Context,
	input model.RunInput,
) (model.RunResult, error) {
	if input.SignalOwner == "" || input.Definition.Kind == "child" {
		return model.RunResult{}, temporal.NewNonRetryableApplicationError(
			"external signals require an owning service account",
			"InvalidSignalOwner",
			nil,
		)
	}
	return RunloomWorkflow(ctx, input)
}

// Only the consumer API dispatches this update after checking ownership, the
// pinned execution ID, token and current grant. Never trust a signal's actor
// string to turn a generic Temporal signal into a protected delivery.
func (r *interpreter) deliverExternalSignal(
	_ workflow.Context,
	e model.WorkflowEvent,
) (string, error) {
	if r.input.SignalOwner == "" || e.Actor != "service-account:"+r.input.SignalOwner {
		return "forbidden", nil
	}
	id, err := uuid.Parse(e.EventID)
	if err != nil || id.String() != e.EventID {
		return "invalid", nil
	}
	raw, err := definition.CanonicalDataJSON(e.Payload)
	if err != nil || len(raw) > maxHandlerPayloadBytes {
		return "invalid", nil
	}
	digest := sha256.Sum256(append([]byte(e.SignalName+"\n"), raw...))
	if old, seen := r.externalSeen[e.EventID]; seen {
		if old != digest {
			return "conflict", nil
		}
		return "duplicate", nil
	}
	// Only background deliveries consume handler capacity. Once the queue is
	// full a waiting path still needs to be able to receive its release event.
	if h, ok := r.state.SignalHandlers[e.SignalName]; ok && h.ExternalOnly {
		p := r.handlerProc
		if !h.Accepting || p.closed || p.failure != nil {
			return "inactive", nil
		}
		if p.received >= maxHandlerEvents || len(p.queue) >= maxPendingHandlerEvents {
			return "limit", nil
		}
		p.enqueueTrusted(e)
	} else {
		gate, ok := r.state.WaitingSignals[e.SignalName]
		if !ok || !gate.ExternalOnly {
			return "inactive", nil
		}
		if _, pending := r.externalEvents[e.SignalName]; pending {
			return "inactive", nil
		}
		r.externalEvents[e.SignalName] = e
	}
	r.externalSeen[e.EventID] = digest
	return "accepted", nil
}
