package engine

import (
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"testing"
	"time"
)

func TestHumanFormDraftAndSubmit(t *testing.T) {
	env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
	input := reviewInput()
	s := &input.Definition.Steps[0]
	s.ReviewForm = &model.ReviewForm{Mode: "verify"}
	s.ReviewFields = []model.ReviewField{{Key: "amount", Label: "Amount", Type: "number", Source: "${input.amount}"}, {Key: "reason", Type: "text", When: &model.ReviewCondition{Field: "amount", Test: "changed"}}}
	input.Input = map[string]any{"amount": 30.0}
	input.Definition.Output = "${steps.check.output}"
	var lease string
	for i, op := range []string{"claim", "save-draft", "open-draft", "confirm", "confirm"} {
		env.RegisterDelayedCallback(func() {
			cmd := model.ReviewCommand{Actor: "person", Group: "claims", TaskID: "check:1", Operation: op, Lease: lease}
			if op == "save-draft" || op == "confirm" {
				cmd.Values = map[string]any{"amount": 25.0}
			}
			if i == 4 {
				cmd.Values["reason"] = "Verified receipt"
			}
			env.UpdateWorkflow("review-task", "", &testsuite.TestUpdateCallback{OnReject: func(err error) { t.Error(err) }, OnComplete: func(value any, err error) {
				require.NoError(t, err)
				r := value.(model.ReviewResult)
				if i == 3 {
					require.Equal(t, "reason is required", r.Invalid)
					return
				}
				require.True(t, r.Applied)
				if op == "claim" {
					lease = r.ClaimUntil
				}
				if op == "open-draft" {
					require.EqualValues(t, 25, r.Draft.Values["amount"])
				}
			}}, cmd)
		}, time.Duration(i+1)*time.Second)
	}
	env.ExecuteWorkflow(RunloomWorkflow, input)
	require.NoError(t, env.GetWorkflowError())
	var out model.RunResult
	require.NoError(t, env.GetWorkflowResult(&out))
	result := out.Output.(map[string]any)
	require.Equal(t, "confirm", result["action"])
	require.NotContains(t, result, "approved")
	require.Equal(t, []any{"amount"}, result["changed_fields"])
}
