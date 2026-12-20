package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

func publicFailure(t *testing.T, err error) runfailure.Summary {
	t.Helper()
	var app *temporal.ApplicationError
	require.ErrorAs(t, err, &app)
	require.Equal(t, runfailure.Type, app.Type())
	return runfailure.Read(
		temporal.GetDefaultFailureConverter().ErrorToFailure(app),
		converter.GetDefaultDataConverter(),
	)
}

func TestHTTPFailureKeepsLeafThroughCondition(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(
		func(context.Context, model.HTTPActivityInput) (map[string]any, error) {
			return nil, temporal.NewApplicationError(
				"private provider detail",
				"HTTP_RESPONSE_TIMEOUT",
			)
		},
		activity.RegisterOptions{Name: "runloom.internal.http"},
	)
	d, err := definition.Normalize(
		model.Definition{SchemaVersion: "1.0", ID: "example", Name: "Nested", Steps: []model.Step{
			{
				ID:   "choose",
				Type: "condition",
				If:   &model.ConditionExpression{Left: true, Operator: "equals", Right: true},
				Then: []model.Step{
					{
						ID:   "fetch",
						Type: "http",
						HTTP: &model.HTTPRequest{URL: "https://api.example.com", Method: "GET"},
					},
				},
			},
		}},
	)
	require.NoError(t, err)
	env.ExecuteWorkflow(RunloomWorkflow, model.RunInput{Definition: d})
	summary := publicFailure(t, env.GetWorkflowError())
	require.Equal(t, "fetch", summary.StepID)
	require.Equal(t, "HTTP_RESPONSE_TIMEOUT", summary.ErrorCode)
	require.NotContains(t, summary.Message, "private")
}

func TestChildEnvelopePreservesHandledErrorType(t *testing.T) {
	err := runfailure.Close(
		"child-step",
		"approval",
		temporal.NewNonRetryableApplicationError("private", "ApprovalTimeout", nil),
	)
	require.Equal(t, "ApprovalTimeout", classifyStepError(err)["type"])
}
