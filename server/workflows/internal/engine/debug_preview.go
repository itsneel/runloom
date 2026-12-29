package engine

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/activities"
)

// RunloomDebugPreviewWorkflow can schedule only the read-only worker preview.
func RunloomDebugPreviewWorkflow(
	ctx workflow.Context, input activities.DebugPreviewInput,
) (activities.DebugPreviewResult, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		ScheduleToCloseTimeout: 10 * time.Second,
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	var result activities.DebugPreviewResult
	err := workflow.ExecuteActivity(ctx, activities.DebugPreviewName, input).Get(ctx, &result)
	return result, err
}
