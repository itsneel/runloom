package engine

import (
	"context"
	"testing"
	"time"

	"github.com/example/runloom/workflows/internal/definition"
	"github.com/example/runloom/workflows/internal/model"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func TestGuardNotifiesAfterRetriesAndPreservesFailure(t *testing.T) {
	suite := testsuite.WorkflowTestSuite{}
	env := suite.NewTestWorkflowEnvironment()
	var calls []string
	env.RegisterActivityWithOptions(func(_ context.Context, input model.HTTPActivityInput) (map[string]any, error) {
		calls = append(calls, input.Request.URL)
		if input.Request.Method == "GET" {
			return nil, temporal.NewApplicationError("original failure", "UpstreamUnavailable")
		}
		require.Equal(t, "UpstreamUnavailable", input.Request.Headers["X-Failure"])
		require.Equal(t, "order-one", input.Request.Headers["Idempotency-Key"])
		return nil, temporal.NewNonRetryableApplicationError("notification failed", "SecondaryFailure", nil)
	}, activity.RegisterOptions{Name: "runloom.internal.http"})
	primary := model.Step{ID: "fetch", Type: "http", HTTP: &model.HTTPRequest{URL: "https://example.com/fetch", Method: "GET"}, Retry: &model.RetryPolicy{MaximumAttempts: 2}}
	notify := model.Step{ID: "notify", Type: "http", HTTP: &model.HTTPRequest{URL: "https://example.com/notify", Method: "POST", Headers: map[string]string{"X-Failure": "${failure.type}", "Idempotency-Key": "order-${input.id}"}}}
	d, err := definition.Normalize(model.Definition{SchemaVersion: "1.0", ID: "test", Name: "Recovery", Steps: []model.Step{{ID: "protect", Type: "guard", Branches: []model.Branch{{ID: "body", Steps: []model.Step{primary}}, {ID: "on_error", Steps: []model.Step{notify}}}}}})
	require.NoError(t, err)
	env.ExecuteWorkflow(RunloomWorkflow, model.RunInput{Definition: d, Input: map[string]any{"id": "one"}})
	require.ErrorContains(t, env.GetWorkflowError(), "original failure")
	require.Equal(t, []string{primary.HTTP.URL, primary.HTTP.URL, notify.HTTP.URL}, calls)
}

func TestGuardSkipsHandlerOnCancellation(t *testing.T) {
	suite := testsuite.WorkflowTestSuite{}
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterDelayedCallback(env.CancelWorkflow, time.Second)
	d := model.Definition{Steps: []model.Step{{ID: "protect", Type: "guard", Branches: []model.Branch{
		{ID: "body", Steps: []model.Step{{ID: "delay", Type: "wait", Seconds: 60}}},
		{ID: "on_error", Steps: []model.Step{{ID: "notify", Type: "activity", Activity: "must-never-run"}}},
	}}}}
	env.ExecuteWorkflow(RunloomWorkflow, model.RunInput{Definition: d})
	require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
}

func TestRepeatUntilMatchAndExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int
		fail  bool
	}{{"match", 4, false}, {"limit", 1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			suite := testsuite.WorkflowTestSuite{}
			env := suite.NewTestWorkflowEnvironment()
			d, err := definition.Normalize(model.Definition{SchemaVersion: "1.0", ID: "test", Name: "Repeat", Steps: []model.Step{{ID: "poll", Type: "repeat", Repeat: &model.Repeat{
				Until: &model.ConditionExpression{Left: "${loop.index}", Operator: "equals", Right: 1}, MaxIterations: tc.limit, WaitSeconds: 4, Output: "${steps.pause.output.waited_seconds}",
			}, Branches: []model.Branch{{ID: "body", Steps: []model.Step{{ID: "pause", Type: "wait", Seconds: 1}}}}}}, Output: "${steps.poll.output}"})
			require.NoError(t, err)
			start := env.Now()
			env.ExecuteWorkflow(RunloomWorkflow, model.RunInput{Definition: d})
			if tc.fail {
				require.ErrorContains(t, env.GetWorkflowError(), "IterationLimit")
				require.Equal(t, time.Second, env.Now().Sub(start))
				return
			}
			require.NoError(t, env.GetWorkflowError())
			var result model.RunResult
			require.NoError(t, env.GetWorkflowResult(&result))
			require.Equal(t, map[string]any{"iterations": float64(2), "result": float64(1)}, result.Output)
			require.Equal(t, 6*time.Second, env.Now().Sub(start))
		})
	}
}
