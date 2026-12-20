package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestDeadlineReassignsOnceAndInvalidatesOldClaim(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	e := suite.NewTestWorkflowEnvironment()
	input := reviewInput()
	input.Definition.Steps[0].ReviewDeadline = &model.ReviewDeadline{
		DueSeconds:          60,
		RemindBeforeSeconds: 10,
		EscalateTo:          "leads",
	}
	updates := 0
	send := func(at time.Duration, group, op string, want bool) {
		e.RegisterDelayedCallback(func() {
			e.UpdateWorkflow(
				"review-task",
				group+op+at.String(),
				&testsuite.TestUpdateCallback{
					OnReject: func(err error) { t.Error(err) },
					OnComplete: func(v any, err error) {
						require.NoError(t, err)
						require.Equal(t, want, v.(model.ReviewResult).Applied)
						updates++
					},
				},
				model.ReviewCommand{
					TaskID:    "check:1",
					Actor:     group,
					Group:     group,
					Operation: op,
					Reason:    "Checked",
				},
			)
		}, at)
	}
	send(time.Second, "claims", "claim", true)
	send(2*time.Second, "leads", "claim", false)
	e.RegisterDelayedCallback(func() {
		result, err := e.QueryWorkflow("status")
		require.NoError(t, err)
		var st model.RunState
		require.NoError(t, result.Get(&st))
		g := st.WaitingApprovals["check:1"]
		require.Equal(t, "leads", g.Group)
		require.Equal(t, "claims", g.EscalatedFrom)
		require.Empty(t, g.ClaimedBy)
		require.Len(t, st.ReviewDecisions, 1)
		require.Equal(t, "escalate", st.ReviewDecisions[0].Operation)
		require.Equal(t, "group", g.RemindWho)
		require.NotEmpty(t, g.RemindAt)
	}, 61*time.Second)
	send(62*time.Second, "claims", "approve", false)
	send(63*time.Second, "leads", "claim", true)
	send(64*time.Second, "leads", "approve", true)
	e.ExecuteWorkflow(RunloomWorkflow, input)
	require.NoError(t, e.GetWorkflowError())
	require.Equal(t, 5, updates)
}
