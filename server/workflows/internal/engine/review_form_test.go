package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestHumanFormDraftAndSubmit(t *testing.T) {
	env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
	input := reviewInput()
	s := &input.Definition.Steps[0]
	s.ReviewForm = &model.ReviewForm{Mode: "verify"}
	s.ReviewFields = []model.ReviewField{
		{Key: "amount", Label: "Amount", Type: "number", Source: "${input.amount}"},
		{
			Key:  "reason",
			Type: "text",
			When: &model.ReviewCondition{Field: "amount", Test: "changed"},
		},
	}
	input.Input = map[string]any{"amount": 30.0}
	input.Definition.Output = "${steps.check.output}"
	var lease string
	for i, op := range []string{"claim", "save-draft", "open-draft", "confirm", "confirm"} {
		env.RegisterDelayedCallback(func() {
			cmd := model.ReviewCommand{
				Actor:     "person",
				Group:     "claims",
				TaskID:    "check:1",
				Operation: op,
				Lease:     lease,
			}
			if op == "save-draft" || op == "confirm" {
				cmd.Values = map[string]any{"amount": 25.0}
			}
			if i == 4 {
				cmd.Values["reason"] = "Verified receipt"
			}
			env.UpdateWorkflow(
				"review-task",
				"",
				&testsuite.TestUpdateCallback{
					OnReject: func(err error) { t.Error(err) },
					OnComplete: func(value any, err error) {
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
					},
				},
				cmd,
			)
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

func TestCollectInputsAndFiles(t *testing.T) {
	for _, mode := range []string{"input", "file"} {
		t.Run(mode, func(t *testing.T) {
			env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
			input := reviewInput()
			step := &input.Definition.Steps[0]
			step.ReviewForm = &model.ReviewForm{Mode: mode}
			step.ReviewFields = []model.ReviewField{
				{Key: "attach", Label: "Attach evidence", Type: "boolean"},
			}
			step.ReviewUpload = &model.ReviewUpload{Extensions: []string{".pdf"}, MaxBytes: 1024}
			if mode == "input" {
				step.ReviewForm.UploadWhen = &model.ReviewCondition{
					Field: "attach",
					Test:  "checked",
				}
			}
			input.Definition.Output = "${steps.check.output}"
			var lease string
			update := func(cmd model.ReviewCommand, want bool) {
				env.UpdateWorkflow(
					"review-task",
					"",
					&testsuite.TestUpdateCallback{
						OnReject: func(err error) { t.Error(err) },
						OnComplete: func(value any, err error) {
							require.NoError(t, err)
							result := value.(model.ReviewResult)
							require.Equal(t, want, result.Applied)
							if cmd.Operation == "claim" && result.Applied {
								lease = result.ClaimUntil
							}
						},
					},
					cmd,
				)
			}
			cmd := model.ReviewCommand{
				TaskID:    "check:1",
				Group:     "claims",
				Actor:     "reviewer",
				Operation: "claim",
			}
			env.RegisterDelayedCallback(func() { update(cmd, true) }, time.Second)
			env.RegisterDelayedCallback(func() {
				cmd.Lease = lease
				cmd.Values = map[string]any{"attach": true}
				cmd.Operation = step.ReviewForm.Action()
				update(cmd, false)
			}, 2*time.Second)
			env.RegisterDelayedCallback(func() {
				if mode == "file" {
					cmd.File = &model.ReviewFile{Name: "receipt.pdf", Size: 12, Path: "file.pdf"}
				} else {
					cmd.Values = map[string]any{"attach": false}
				}
				update(cmd, true)
			}, 3*time.Second)
			env.ExecuteWorkflow(RunloomWorkflow, input)
			require.NoError(t, env.GetWorkflowError())
			var result model.RunResult
			require.NoError(t, env.GetWorkflowResult(&result))
			out := result.Output.(map[string]any)
			require.Equal(t, step.ReviewForm.Action(), out["action"])
			require.NotContains(t, out, "approved")
			if mode == "file" {
				require.Contains(t, out, "file")
			} else {
				require.NotContains(t, out, "file")
			}
		})
	}
}
