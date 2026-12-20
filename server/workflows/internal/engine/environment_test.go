package engine

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestScheduledEnvironmentCapturedOncePerFiring(t *testing.T) {
	suite := testsuite.WorkflowTestSuite{}
	input := model.RunInput{
		TeamID:               "test",
		Source:               "schedule",
		ScheduledEnvironment: &model.EnvironmentRequest{Paths: []string{"env.URL"}},
		Definition: model.Definition{
			Steps:  []model.Step{{ID: "wait", Type: "wait", Seconds: 60}},
			Output: "${env.URL}",
		},
	}
	setting := "first"
	for _, want := range []string{"first", "second"} {
		env := suite.NewTestWorkflowEnvironment()
		calls := 0
		env.RegisterActivityWithOptions(
			func(context.Context, string, model.EnvironmentRequest) (map[string]any, error) {
				calls++
				return map[string]any{"URL": setting}, nil
			},
			activity.RegisterOptions{Name: "runloom.internal.environment"},
		)
		env.RegisterActivityWithOptions(
			func(context.Context, model.RunInput) error { return nil },
			activity.RegisterOptions{Name: "runloom.internal.record_run"},
		)
		env.RegisterDelayedCallback(func() { setting = "second" }, time.Second*10)
		env.ExecuteWorkflow(RunloomWorkflow, input)
		require.NoError(t, env.GetWorkflowError())
		var result model.RunResult
		require.NoError(t, env.GetWorkflowResult(&result))
		require.Equal(t, want, result.Output)
		require.Equal(t, 1, calls)
	}
}
