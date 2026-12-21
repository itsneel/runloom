package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type sessionTest struct {
	t              *testing.T
	env            *testsuite.TestWorkflowEnvironment
	delay          time.Duration
	sent, answered int
}

func (s *sessionTest) at(fn func(DebugState)) {
	s.t.Helper()
	s.delay += time.Second
	s.env.RegisterDelayedCallback(func() {
		q, err := s.env.QueryWorkflow(DebugQuery)
		require.NoError(s.t, err)
		var state DebugState
		require.NoError(s.t, q.Get(&state))
		fn(state)
	}, s.delay)
}

func (s *sessionTest) send(c DebugCommand, wantError string, save *DebugReceipt) {
	s.t.Helper()
	s.sent++
	s.env.UpdateWorkflow(DebugUpdate, "", &testsuite.TestUpdateCallback{
		OnReject: func(err error) { s.t.Error(err) },
		OnComplete: func(v any, err error) {
			require.NoError(s.t, err)
			receipt, ok := v.(DebugReceipt)
			require.True(s.t, ok)
			require.Equal(s.t, wantError, receipt.Error)
			require.Equal(s.t, c.CommandID, receipt.CommandID)
			if save != nil {
				*save = receipt
			}
			s.answered++
		},
	}, c)
}

func (s *sessionTest) action(id, action string, value any) {
	s.at(func(state DebugState) {
		s.send(
			DebugCommand{
				CommandID:        id,
				Action:           action,
				ExpectedRevision: state.Revision,
				Occurrence:       state.Current,
				Value:            value,
			},
			"",
			nil,
		)
	})
}

func (s *sessionTest) run(in DebugInput) DebugState {
	s.t.Helper()
	s.env.ExecuteWorkflow(RunloomDebugWorkflow, in)
	require.NoError(s.t, s.env.GetWorkflowError())
	require.Equal(s.t, s.sent, s.answered)
	var result DebugState
	require.NoError(s.t, s.env.GetWorkflowResult(&result))
	return result
}

func TestDebugDuplicateCommandAfterReconnect(t *testing.T) {
	calls := 0
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		calls++
		return DebugEvaluation{Origin: "mock", Result: map[string]any{"ok": true}}, nil
	})
	var step DebugCommand
	var original, duplicate DebugReceipt
	s.at(func(state DebugState) {
		require.Equal(t, "paused", state.Status)
		require.Equal(t, "first", state.CurrentNode)
		step = DebugCommand{
			CommandID:        "step",
			ExpectedRevision: state.Revision,
			Occurrence:       state.Current,
			Action:           "step_over",
		}
		s.send(step, "", &original)
	})
	s.at(func(state DebugState) {
		require.Equal(t, "second", state.CurrentNode)
		require.Len(t, state.History, 1)
		require.Equal(t, true, state.History[0].Result["ok"])
		s.send(step, "", &duplicate)
		stale := step
		stale.CommandID = "other"
		s.send(stale, "conflict", nil)
	})
	s.action("stop", "stop", nil)
	state := s.run(debugInput("first", "second"))
	require.Equal(t, original, duplicate)
	require.Equal(t, 1, calls)
	require.Equal(t, "stopped", state.Status)
	require.Len(t, state.History, 1)
}

func TestDebugBreakpointsOverrideAndRetry(t *testing.T) {
	in := debugInput("first", "middle", "last")
	in.Breakpoints = []string{"middle"}
	var observed []any
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		if e.Step.ID == "middle" {
			v, err := definition.Lookup("steps.first.output", e.Values)
			if err != nil {
				return DebugEvaluation{}, err
			}
			observed = append(observed, v)
			if len(observed) == 1 {
				return DebugEvaluation{Status: "failed", Error: "unavailable", Retryable: true}, nil
			}
		}
		return DebugEvaluation{Origin: "mock", Result: map[string]any{"item": "original"}}, nil
	})
	s.action("start", "continue", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "middle", state.CurrentNode)
		require.Equal(t, "paused", state.Status)
		require.Len(t, state.History, 1)
	})
	s.action("resume", "continue", nil)
	s.action("retry", "retry", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "last", state.CurrentNode)
		require.Len(t, state.History, 3)
		require.Equal(t, 2, state.History[2].Attempt)
		s.send(
			DebugCommand{
				CommandID:        "edit",
				Action:           "override",
				ExpectedRevision: state.Revision,
				Occurrence:       state.History[0].ID,
				Value:            map[string]any{"item": "edited"},
			},
			"",
			nil,
		)
	})
	s.action("finish", "continue", nil)
	state := s.run(in)
	require.Equal(t, "completed", state.Status)
	require.Equal(t, "original", state.History[0].Result["item"])
	require.True(t, state.History[2].Stale)
	require.Equal(t, map[string]any{"item": "edited"}, observed[2])
}

func TestDebugUncertainEffectCannotRetry(t *testing.T) {
	calls := 0
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		calls++
		return DebugEvaluation{Status: "uncertain", Error: "unknown", Retryable: true}, nil
	})
	s.action("start", "continue", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "uncertain", state.Status)
		require.False(t, state.History[0].Retryable)
		for _, action := range []string{"retry", "step_into", "continue", "mock", "authorize"} {
			s.send(
				DebugCommand{
					CommandID:        action,
					Action:           action,
					Occurrence:       state.Current,
					ExpectedRevision: state.Revision,
				},
				"invalid_command",
				nil,
			)
		}
	})
	s.action("stop", "stop", nil)
	state := s.run(debugInput("charge", "ship"))
	require.Equal(t, 1, calls)
	require.Equal(t, "uncertain", state.History[0].Status)
}

func TestDebugIdleExpiry(t *testing.T) {
	s := newSessionTest(t, nil)
	state := s.run(debugInput("one"))
	require.Equal(t, "expired", state.Status)
	require.Empty(t, state.History)
}

func TestDebugBlockedRequiresExplicitMock(t *testing.T) {
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		if e.Mock == nil {
			return DebugEvaluation{Status: "blocked", Error: "missing_mock"}, nil
		}
		return DebugEvaluation{Result: e.Mock, Origin: "mock"}, nil
	})
	s.action("start", "continue", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "blocked", state.Status)
		s.send(
			DebugCommand{
				CommandID:        "again",
				ExpectedRevision: state.Revision,
				Occurrence:       state.Current,
				Action:           "continue",
			},
			"invalid_command",
			nil,
		)
	})
	s.action("replace", "mock", map[string]any{"ok": true})
	state := s.run(debugInput("charge"))
	require.Equal(t, "completed", state.Status)
	require.Len(t, state.History, 1)
	require.Equal(t, true, state.History[0].Result["ok"])
}

func debugInput(ids ...string) DebugInput {
	in := DebugInput{ID: "session", Mode: "mocked", Definition: model.Definition{ID: "draft"}}
	for _, id := range ids {
		in.Definition.Steps = append(in.Definition.Steps, model.Step{ID: id, Type: "activity"})
	}
	return in
}

func newSessionTest(t *testing.T, evaluate func(DebugEval) (DebugEvaluation, error)) *sessionTest {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	if evaluate != nil {
		env.RegisterActivityWithOptions(
			evaluate,
			activity.RegisterOptions{Name: "runloom.debug.evaluate"},
		)
	}
	return &sessionTest{t: t, env: env}
}
