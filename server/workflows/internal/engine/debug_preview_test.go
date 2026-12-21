package engine

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
)

func TestDebugPreviewWorkflowStopsAtPolicy(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	preview := activities.DebugPreview{Policy: outboundhttp.Policy{
		LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	}}
	env.RegisterActivityWithOptions(
		preview.Run,
		activity.RegisterOptions{Name: activities.DebugPreviewName},
	)
	env.ExecuteWorkflow(RunloomDebugPreviewWorkflow, activities.DebugPreviewInput{
		TeamID: "shop",
		Step: model.Step{
			Type: "http",
			HTTP: &model.HTTPRequest{Method: "GET", URL: "https://payments.test"},
		},
	})
	require.NoError(t, env.GetWorkflowError())
	var result activities.DebugPreviewResult
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "blocked", result.Status)
	require.Equal(t, "private_destination", result.Code)
	require.Equal(t, false, result.Preview["sent"])
}
