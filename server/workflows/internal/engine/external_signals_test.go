package engine

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestExternalSignalsSeparateHandlersFromWaits(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	d := handlerDefinition()
	d.Steps[0] = model.Step{
		ID:           "payment",
		Type:         "signal",
		SignalName:   "payment.received",
		Prompt:       "Await payment",
		ExternalOnly: true,
	}
	d.SignalHandlers[0].ExternalOnly = true
	event := model.WorkflowEvent{
		Actor:      "service-account:sender",
		SignalName: "customer.updated",
		EventID:    uuid.NewString(),
		Payload:    map[string]any{"value": "first"},
	}
	payment := model.WorkflowEvent{
		Actor:      event.Actor,
		SignalName: "payment.received",
		EventID:    uuid.NewString(),
		Payload:    true,
	}
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow("signal", payment)
		env.SignalWorkflow("signal", event)
		env.SignalWorkflow(event.SignalName, event)
	}, time.Second)
	answered := 0
	send := func(delay time.Duration, e model.WorkflowEvent, expected string) {
		env.RegisterDelayedCallback(func() {
			env.UpdateWorkflow(
				model.ExternalSignalUpdate,
				uuid.NewString(),
				&testsuite.TestUpdateCallback{
					OnReject: func(err error) { t.Error(err) },
					OnComplete: func(v any, err error) {
						require.NoError(t, err)
						require.Equal(t, expected, v)
						answered++
					},
				},
				e,
			)
		}, delay)
	}
	wrong := payment
	wrong.Actor = "service-account:other"
	send(2*time.Second, wrong, "forbidden")
	send(3*time.Second, event, "accepted")
	send(4*time.Second, event, "duplicate")
	conflict := event
	conflict.Payload = map[string]any{"value": "second"}
	send(4500*time.Millisecond, conflict, "conflict")
	env.RegisterDelayedCallback(func() {
		q, err := env.QueryWorkflow("status")
		require.NoError(t, err)
		var state model.RunState
		require.NoError(t, q.Get(&state))
		require.True(t, state.WaitingSignals[payment.SignalName].ExternalOnly)
		h := state.SignalHandlers[event.SignalName]
		require.True(t, h.ExternalOnly)
		require.Equal(t, 1, h.Received)
		require.Equal(t, "running", h.Status)
	}, 5*time.Second)
	send(5500*time.Millisecond, payment, "accepted")
	env.ExecuteWorkflow(
		RunloomWorkflowWithExternalSignals,
		model.RunInput{Definition: d, SignalOwner: "sender"},
	)
	require.NoError(t, env.GetWorkflowError())
	var output model.RunResult
	require.NoError(t, env.GetWorkflowResult(&output))
	require.Equal(t, 5, answered)
	require.Equal(t, true, output.Output.(map[string]any)["main"])
	h := output.SignalHandlers[event.SignalName]
	require.Equal(t, 1, h.Completed)
	require.Equal(t, event.Actor, h.Output.(map[string]any)["actor"])
	require.Equal(t, "first", h.Output.(map[string]any)["value"])
}

func TestExternalSignalsRequireOwner(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.ExecuteWorkflow(
		RunloomWorkflowWithExternalSignals,
		model.RunInput{Definition: handlerDefinition()},
	)
	require.ErrorContains(t, env.GetWorkflowError(), "owning service account")
}

func TestExternalWaitStillReleasesAtHandlerLimit(t *testing.T) {
	r := interpreter{input: model.RunInput{SignalOwner: "owner"}, state: &model.RunState{
		WaitingSignals: map[string]model.SignalGate{"payment": {ExternalOnly: true}},
		SignalHandlers: map[string]model.SignalHandlerState{
			"update": {ExternalOnly: true, Accepting: true},
		},
	}, handlerProc: &signalHandlers{
		received: maxHandlerEvents,
	}, externalSeen: map[string][sha256.
		Size]byte{}, externalEvents: map[string]model.WorkflowEvent{}}
	for i := 0; i < maxHandlerEvents; i++ {
		r.externalSeen[uuid.NewString()] = sha256.Sum256(nil)
	}
	e := model.WorkflowEvent{
		EventID:    uuid.NewString(),
		Actor:      "service-account:owner",
		SignalName: "update",
	}
	outcome, err := r.deliverExternalSignal(nil, e)
	require.NoError(t, err)
	require.Equal(t, "limit", outcome)
	e.SignalName = "payment"
	outcome, err = r.deliverExternalSignal(nil, e)
	require.NoError(t, err)
	require.Equal(t, "accepted", outcome)
	require.Equal(t, e, r.externalEvents["payment"])
}
