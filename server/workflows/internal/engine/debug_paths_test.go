package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestDebugNestedBreakpointAndJoin(t *testing.T) {
	in := debugInput("loop", "finish")
	in.Input = map[string]any{}
	in.Breakpoints = []string{"charge"}
	child := debugInput("fork").Definition
	child.ID, child.Version, child.Kind = "child", 3, "child"
	child.Steps[0] = model.Step{ID: "fork", Type: "parallel", Branches: []model.Branch{
		{ID: "left", Steps: debugInput("charge").Definition.Steps},
		{ID: "right", Steps: debugInput("check").Definition.Steps},
	}}
	child.Output = map[string]any{
		"charged": "${steps.charge.output.value}",
		"checked": "${steps.check.output.value}",
	}
	in.Children = map[string]model.Definition{"child@3": child}
	in.Definition.Steps[0] = model.Step{
		ID:   "loop",
		Type: "foreach",
		ForEach: &model.ForEach{
			Items:       []any{"A", "B"},
			Concurrency: 1,
			Output:      "${steps.call.output}",
		},
		Branches: []model.Branch{
			{
				ID: "body",
				Steps: []model.Step{
					{
						ID:           "call",
						Type:         "subworkflow",
						DefinitionID: "child",
						Version:      3,
						With:         map[string]any{"item": "${loop.item}"},
					},
				},
			},
		},
	}
	var joined any
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		if e.Step.ID == "finish" {
			var err error
			joined, err = definition.Lookup("steps.loop.output", e.Values)
			return DebugEvaluation{}, err
		}
		item, err := definition.Lookup("input.item", e.Values)
		return DebugEvaluation{Result: map[string]any{"value": item}}, err
	})
	s.action("over", "step_over", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "paused", state.Status)
		require.Equal(t, "charge", state.CurrentNode)
		require.Contains(t, state.Current, "iteration/0")
		require.Contains(t, state.Current, "child@3")
		require.Contains(t, state.Current, "branch/left")
		require.Len(t, state.Ready, 2)
		s.send(
			DebugCommand{
				Action:           "step_into",
				CommandID:        "sibling",
				Occurrence:       state.Ready[1].ID,
				ExpectedRevision: state.Revision,
			},
			"",
			nil,
		)
	})
	s.at(func(state DebugState) {
		require.Len(t, state.Ready, 1)
		require.Equal(t, "charge", state.CurrentNode)
	})
	s.action("resume", "continue", nil)
	s.at(func(state DebugState) {
		require.Contains(t, state.Current, "iteration/1")
		require.Equal(t, "charge", state.CurrentNode)
	})
	s.action("resume-2", "continue", nil)
	state := s.run(in)
	require.Equal(t, "completed", state.Status)
	require.Equal(
		t,
		[]any{
			map[string]any{"checked": "A", "charged": "A"},
			map[string]any{"checked": "B", "charged": "B"},
		},
		joined,
	)
	counts := map[string]int{}
	for _, h := range state.History {
		require.Equal(t, "completed", h.Status)
		counts[h.NodeID]++
	}
	require.Equal(
		t,
		map[string]int{"fork": 2, "loop": 1, "charge": 2, "call": 2, "check": 2, "finish": 1},
		counts,
	)
}

func TestDebugStepIntoAndOverCondition(t *testing.T) {
	in := debugInput("choose", "next")
	in.Definition.Steps[0] = model.Step{
		ID:   "choose",
		Type: "condition",
		If:   &model.ConditionExpression{Left: 1, Operator: "equals", Right: 1},
		Then: debugInput("yes").Definition.Steps,
		Else: debugInput("no").Definition.Steps,
	}
	for _, action := range []string{"step_into", "step_over"} {
		t.Run(action, func(t *testing.T) {
			s := newSessionTest(
				t,
				func(e DebugEval) (DebugEvaluation, error) {
					return DebugEvaluation{Result: map[string]any{}}, nil
				},
			)
			s.action("step", action, nil)
			s.at(func(state DebugState) {
				if action == "step_into" {
					require.Equal(t, "yes", state.CurrentNode)
				} else {
					require.Equal(t, "next", state.CurrentNode)
				}
			})
			s.action("finish", "continue", nil)
			state := s.run(in)
			require.Len(t, state.History, 3)
			require.Equal(t, "then", state.History[0].Result["branch"])
			require.Equal(t, "yes", state.History[1].NodeID)
		})
	}
}

func TestDebugWaitIsolation(t *testing.T) {
	signal := model.Step{
		ID:         "event",
		Type:       "signal",
		SignalName: "documents.ready",
		Prompt:     "Ready?",
	}
	in := debugInput("waits")
	in.Definition.Steps = []model.Step{
		{ID: "review", Type: "approval", Prompt: "Approve?"},
		{ID: "time", Type: "wait", Seconds: 3600},
		{ID: "reply", Type: "callback", CallbackKey: "documents.ready"},
		signal,
	}
	var suite testsuite.WorkflowTestSuite
	prod := suite.NewTestWorkflowEnvironment()
	prod.RegisterDelayedCallback(func() {
		s := newSessionTest(t, nil)
		s.action("start", "continue", nil)
		s.at(func(state DebugState) {
			require.Equal(t, "waiting", state.Status)
			require.Equal(t, "approval", state.WaitingFor)
			s.send(
				DebugCommand{
					CommandID:        "bad",
					Occurrence:       state.Current,
					ExpectedRevision: state.Revision,
					Action:           "provide",
					Value:            map[string]any{"approved": "true"},
				},
				"invalid_command",
				nil,
			)
		})
		s.action("approve", "provide", map[string]any{"approved": true})
		s.action("next", "continue", nil)
		s.action("tick", "provide", map[string]any{})
		s.action("advance", "continue", nil)
		s.action("callback", "provide", map[string]any{"number": 2})
		s.action("advance-again", "continue", nil)
		s.action("signal", "provide", map[string]any{"ready": true})
		state := s.run(in)
		require.Equal(t, "completed", state.Status)
		require.Len(t, state.History, 4)
		require.Equal(t, true, state.History[0].Result["approved"])
		require.Equal(t, float64(3600), state.History[1].Result["waited_seconds"])
		require.Equal(t, map[string]any{"number": float64(2)}, state.History[2].Result["payload"])
		require.Equal(t, "documents.ready", state.History[3].Result["signal_name"])
	}, time.Second)
	prod.RegisterDelayedCallback(func() {
		query, err := prod.QueryWorkflow("status")
		require.NoError(t, err)
		var state model.RunState
		require.NoError(t, query.Get(&state))
		require.Contains(t, state.WaitingSignals, "documents.ready")
		prod.SignalWorkflow(
			"signal",
			model.WorkflowEvent{SignalName: "documents.ready", Payload: "real"},
		)
	}, 2*time.Second)
	prod.ExecuteWorkflow(
		RunloomWorkflow,
		model.RunInput{
			Definition: model.Definition{
				ID:      "production",
				Version: 1,
				Steps:   []model.Step{signal},
				Output:  "${steps.event.output.payload}",
			},
		},
	)
	require.NoError(t, prod.GetWorkflowError())
	var out model.RunResult
	require.NoError(t, prod.GetWorkflowResult(&out))
	require.Equal(t, "real", out.Output)
}

func TestDebugMissingChildBlocksBeforeDispatch(t *testing.T) {
	s := newSessionTest(t, nil)
	in := debugInput("call", "later")
	in.Definition.Steps[0] = model.Step{
		ID:           "call",
		Type:         "subworkflow",
		DefinitionID: "child",
		Version:      2,
	}
	s.action("enter", "step_into", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "blocked", state.Status)
		require.Equal(t, "missing_pinned_child", state.Error)
	})
	s.action("stop", "stop", nil)
	state := s.run(in)
	require.Len(t, state.History, 1)
	require.Equal(t, "stopped", state.Status)
}

func TestDebugNeverDispatchSecondMarkedBranch(t *testing.T) {
	in := debugFork()
	in.Breakpoints = []string{"one", "two"}
	s := newSessionTest(
		t,
		func(e DebugEval) (DebugEvaluation, error) { return DebugEvaluation{}, nil },
	)
	s.action("start", "continue", nil)
	s.action("resume", "continue", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "two", state.CurrentNode)
		require.Len(t, state.History, 2)
		require.Equal(t, "one", state.History[1].NodeID)
	})
	s.action("done", "stop", nil)
	state := s.run(in)
	require.Equal(t, "stopped", state.Status)
	require.Len(t, state.History, 2)
}

func TestDebugDelayedSiblingSettlesOnceOnReconnect(t *testing.T) {
	in := debugFork()
	in.Breakpoints = []string{"join"}
	s := newSessionTest(
		t,
		func(e DebugEval) (DebugEvaluation, error) { return DebugEvaluation{}, nil },
	)
	for id, delay := range map[string]time.Duration{"one": 0, "two": 3 * time.Second} {
		match := mock.MatchedBy(func(e DebugEval) bool { return e.Step.ID == id })
		s.env.OnActivity(DebugActivity, match).
			After(delay).
			Return(DebugEvaluation{Origin: "mock"}, nil).
			Once()
	}
	var command DebugCommand
	var first, duplicate DebugReceipt
	s.at(func(state DebugState) {
		command = DebugCommand{
			CommandID:        "start",
			Action:           "continue",
			Occurrence:       state.Current,
			ExpectedRevision: state.Revision,
		}
		s.send(command, "", &first)
	})
	s.at(func(state DebugState) {
		require.Equal(t, "running", state.Status)
		require.Len(t, state.History, 3)
		require.Equal(t, "completed", state.History[1].Status)
		require.Equal(t, "running", state.History[2].Status)
		s.send(command, "", &duplicate)
	})
	s.delay += 3 * time.Second
	s.at(func(state DebugState) {
		require.Equal(t, "join", state.CurrentNode)
		require.Len(t, state.History, 3)
		require.Equal(t, "completed", state.History[0].Status)
		require.Equal(t, first, duplicate)
	})
	s.action("stop", "stop", nil)
	state := s.run(in)
	require.Equal(t, "stopped", state.Status)
	s.env.AssertExpectations(t)
}

func TestDebugStopDuringAuthorizedActivity(t *testing.T) {
	s := newSessionTest(
		t,
		func(e DebugEval) (DebugEvaluation, error) { return DebugEvaluation{}, nil },
	)
	s.env.OnActivity(DebugActivity, mock.Anything).
		After(5*time.Second).
		Return(DebugEvaluation{Origin: "live"}, nil).
		Once()
	s.action("send", "authorize", "opaque")
	s.action("stop", "stop", nil)
	state := s.run(debugInput("charge", "ship"))
	require.Equal(t, "stopped", state.Status)
	require.Len(t, state.History, 1)
	require.Equal(t, "uncertain", state.History[0].Status)
	require.False(t, state.History[0].Retryable)
}

func TestDebugGuardAndRepeat(t *testing.T) {
	in := debugInput("watch", "guard", "tail")
	in.Definition.Steps[0] = model.Step{
		ID: "watch", Type: "repeat", Repeat: &model.Repeat{
			MaxIterations: 3, WaitSeconds: 60,
			Until:  &model.ConditionExpression{Left: "${loop.index}", Operator: "equals", Right: 1},
			Output: "${steps.read.output}",
		}, Branches: []model.Branch{{ID: "body", Steps: debugInput("read").Definition.Steps}},
	}
	in.Definition.Steps[1] = model.Step{
		ID: "guard", Type: "guard", Branches: []model.Branch{
			{ID: "body", Steps: debugInput("pay").Definition.Steps},
			{ID: "on_error", Steps: debugInput("remedy").Definition.Steps},
		},
	}
	var failure any
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		switch e.Step.ID {
		case "pay":
			return DebugEvaluation{Status: "failed", Error: "declined"}, nil
		case "remedy":
			failure = e.Values["failure"]
		}
		return DebugEvaluation{Result: map[string]any{"ok": true}}, nil
	})
	s.action("begin", "continue", nil)
	s.action("timer", "provide", map[string]any{})
	s.action("run", "continue", nil)
	s.at(func(state DebugState) {
		require.Equal(t, "failed", state.Status)
		require.Equal(t, "declined", state.Error)
		require.Equal(t, float64(2), state.History[0].Result["iterations"])
	})
	s.action("stop", "stop", nil)
	state := s.run(in)
	require.Equal(t, "stopped", state.Status)
	require.Equal(t, map[string]any{"type": "StepFailed"}, failure)
	require.Equal(t, "remedy", state.History[len(state.History)-1].NodeID)
}

func TestDebugQueryAfterCompletion(t *testing.T) {
	s := newSessionTest(t, func(e DebugEval) (DebugEvaluation, error) {
		return DebugEvaluation{Result: map[string]any{"ok": true}}, nil
	})
	s.action("start", "continue", nil)
	state := s.run(debugInput("finish"))
	q, err := s.env.QueryWorkflow(DebugQuery)
	require.NoError(t, err)
	var restored DebugState
	require.NoError(t, q.Get(&restored))
	require.Equal(t, "completed", restored.Status)
	require.Equal(t, state, restored)
}

func debugFork() DebugInput {
	in := debugInput("fork", "join")
	in.Definition.Steps[0] = model.Step{ID: "fork", Type: "parallel", Branches: []model.Branch{
		{ID: "left", Steps: debugInput("one").Definition.Steps},
		{ID: "right", Steps: debugInput("two").Definition.Steps},
	}}
	return in
}
