package webhooks

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestEffectiveDelivery(t *testing.T) {
	opts := Options{
		DefaultMaximumAttempts: 5, DefaultTimeoutSeconds: 8, DefaultDeliveryAgeHours: 48,
		MaxAttempts: 6, MaxTimeoutSeconds: 20, MaxDeliveryAgeHours: 36,
	}
	require.Equal(
		t,
		model.HookPolicy{Attempts: 5, Timeout: 8, Age: 36},
		opts.EffectiveDelivery(model.HookPolicy{}),
	)
	custom := model.HookPolicy{Attempts: 9, Timeout: 30, Age: 12, RetryConflict: true}
	require.Equal(
		t,
		model.HookPolicy{Attempts: 6, Timeout: 20, Age: 12, RetryConflict: true},
		opts.EffectiveDelivery(custom),
	)
}

func TestDeliveryRetriesThreeTimes(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	e := suite.NewTestWorkflowEnvironment()
	attempts := 0
	e.RegisterWorkflowWithOptions(Delivery, workflow.RegisterOptions{Name: DeliveryName})
	e.RegisterActivityWithOptions(func(context.Context, Job) (Plan, error) {
		return Plan{
			Attempts:    Settings().DefaultMaximumAttempts,
			Timeout:     15,
			Initial:     30,
			Maximum:     7200,
			Coefficient: 2,
			Deadline:    e.Now().Add(time.Hour),
		}, nil
	}, activity.RegisterOptions{Name: "hooks.prepare"})
	e.RegisterActivityWithOptions(func(context.Context, Ref) (string, error) {
		attempts++
		if attempts < 3 {
			return "", temporal.NewApplicationError("retry", "temporary")
		}
		return "delivered", nil
	}, activity.RegisterOptions{Name: "hooks.post"})
	e.ExecuteWorkflow(DeliveryName, Job{Team: "test"})
	require.NoError(t, e.GetWorkflowError())
	require.Equal(t, 3, attempts)
}
