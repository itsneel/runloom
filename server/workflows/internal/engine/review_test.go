package engine

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func reviewInput() model.RunInput {
	return model.RunInput{
		Definition: model.Definition{
			ID:      "claims",
			Name:    "Claims",
			Version: 1,
			Steps: []model.Step{
				{
					ID:             "check",
					Type:           "approval",
					ReviewGroup:    "claims",
					ReviewEvidence: "Receipt",
					Prompt:         "Approve?",
				},
			},
		},
	}
}

func TestReviewClaimsAndExpiry(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	e := suite.NewTestWorkflowEnvironment()
	completed := 0
	send := func(delay time.Duration, actor, group, task, op string, want bool) {
		e.RegisterDelayedCallback(func() {
			cmd := model.ReviewCommand{
				Actor:     actor,
				Group:     group,
				TaskID:    task,
				Operation: op,
				Reason:    "Verified receipt",
			}
			e.UpdateWorkflow(
				"review-task",
				uuid.NewString(),
				&testsuite.TestUpdateCallback{
					OnReject: func(err error) { t.Error(err) },
					OnComplete: func(v any, err error) {
						require.NoError(t, err)
						require.Equal(t, want, v.(model.ReviewResult).Applied)
						completed++
					},
				},
				cmd,
			)
		}, delay)
	}
	send(time.Second, "a", "different", "check:1", "claim", false)
	send(2*time.Second, "a", "claims", "check:1", "claim", true)
	send(2500*time.Millisecond, "a", "claims", "check:1", "route", false)
	send(16500*time.Millisecond*60, "b", "claims", "check:1", "route", false)
	send(3*time.Second, "b", "claims", "check:1", "claim", false)
	send(4*time.Second, "b", "claims", "check:1", "approve", false)
	send(16*time.Minute, "a", "claims", "check:1", "approve", false)
	send(17*time.Minute, "b", "claims", "check:1", "claim", true)
	send(18*time.Minute, "a", "claims", "check:0", "approve", false)
	send(19*time.Minute, "b", "claims", "check:1", "approve", true)
	e.ExecuteWorkflow(RunloomWorkflow, reviewInput())
	require.NoError(t, e.GetWorkflowError())
	require.Equal(t, 10, completed)
	state := reviewSnapshot(t, e)
	require.Len(t, state.ReviewActivity, 4)
	require.Equal(t, "open", state.ReviewActivity[0].Action)
	require.Equal(t, "a", state.ReviewActivity[1].Actor)
	require.NotEmpty(t, state.ReviewActivity[1].ClaimUntil)
	require.Equal(t, "b", state.ReviewActivity[2].Actor)
	require.Equal(t, "approve", state.ReviewActivity[3].Action)
}

func reviewSnapshot(t *testing.T, e *testsuite.TestWorkflowEnvironment) model.RunState {
	t.Helper()
	result, err := e.QueryWorkflow("status")
	require.NoError(t, err)
	var state model.RunState
	require.NoError(t, result.Get(&state))
	return state
}

func TestReviewLogTimeoutAndLegacy(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		var suite testsuite.WorkflowTestSuite
		e := suite.NewTestWorkflowEnvironment()
		if legacy {
			e.OnGetVersion("review-activity-v1", workflow.DefaultVersion, 1).
				Return(workflow.DefaultVersion)
		}
		input := reviewInput()
		seconds := 10
		input.Definition.Steps[0].TimeoutSeconds = &seconds
		e.ExecuteWorkflow(RunloomWorkflow, input)
		require.NoError(t, e.GetWorkflowError())
		events := reviewSnapshot(t, e).ReviewActivity
		if legacy {
			require.Empty(t, events)
			continue
		}
		require.Len(t, events, 2)
		require.Equal(t, "timeout", events[1].Action)
	}
}

// Opt-in integration against a disposable local Temporal development server.
func TestReviewLiveWorker(t *testing.T)         { testReviewLiveWorker(t, false) }
func TestReviewDeadlineLiveReplay(t *testing.T) { testReviewLiveWorker(t, true) }

func testReviewLiveWorker(t *testing.T, withDeadline bool) {
	t.Helper()
	addr := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("set RUNLOOM_REVIEW_TEST_TEMPORAL to a local development server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	queue := "review-test-" + uuid.NewString()
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(RunloomWorkflow)
	require.NoError(t, w.Start())
	defer w.Stop()
	input := reviewInput()
	if withDeadline {
		input.Definition.Steps[0].ReviewDeadline = &model.ReviewDeadline{
			DueSeconds: 3,
			EscalateTo: "leads",
		}
	}
	run, err := c.ExecuteWorkflow(
		ctx,
		client.StartWorkflowOptions{TaskQueue: queue},
		RunloomWorkflow,
		input,
	)
	require.NoError(t, err)
	var gate model.ApprovalGate
	require.Eventually(t, func() bool {
		res, err := c.QueryWorkflow(ctx, run.GetID(), run.GetRunID(), "status")
		if err != nil {
			return false
		}
		var st model.RunState
		if res.Get(&st) != nil || st.WaitingApproval == nil {
			return false
		}
		gate = *st.WaitingApproval
		return true
	}, 8*time.Second, 100*time.Millisecond)
	require.Equal(t, "Receipt", gate.Evidence)
	update := func(id, op, actor string, want bool) {
		h, err := c.UpdateWorkflow(
			ctx,
			client.UpdateWorkflowOptions{
				WorkflowID: run.GetID(),
				RunID:      run.GetRunID(),
				UpdateID:   id,
				UpdateName: "review-task",
				Args: []any{
					model.ReviewCommand{
						TaskID:    gate.TaskID,
						Group:     gate.Group,
						Actor:     actor,
						Operation: op,
						Reason:    "Verified receipt",
					},
				},
				WaitForStage: client.WorkflowUpdateStageCompleted,
			},
		)
		require.NoError(t, err)
		var result model.ReviewResult
		require.NoError(t, h.Get(ctx, &result))
		require.Equal(t, want, result.Applied)
	}
	update("first", "claim", "one", true)
	update("other", "claim", "two", false)
	if withDeadline {
		require.Eventually(t, func() bool {
			result, err := c.QueryWorkflow(ctx, run.GetID(), run.GetRunID(), "status")
			var state model.RunState
			return err == nil && result.Get(&state) == nil && state.WaitingApproval != nil &&
				state.WaitingApproval.Group == "leads"
		}, 8*time.Second, 100*time.Millisecond)
		update("stale", "approve", "one", false)
		gate.Group = "leads"
		update("new-group", "claim", "one", true)
	}
	update("decision", "approve", "one", true)
	update("decision", "approve", "one", true)
	var result model.RunResult
	require.NoError(t, run.Get(ctx, &result))
	require.Equal(t, "completed", result.Status)
	snapshot, err := c.QueryWorkflow(ctx, run.GetID(), run.GetRunID(), "status")
	require.NoError(t, err)
	var state model.RunState
	require.NoError(t, snapshot.Get(&state))
	actions := []string{}
	for _, event := range state.ReviewActivity {
		actions = append(actions, event.Action)
	}
	if withDeadline {
		require.Equal(t, []string{"open", "claim", "escalate", "open", "claim", "approve"}, actions)
	} else {
		require.Equal(t, []string{"open", "claim", "approve"}, actions)
	}
	history := &historypb.History{}
	events := c.GetWorkflowHistory(
		ctx,
		run.GetID(),
		run.GetRunID(),
		false,
		enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT,
	)
	for events.HasNext() {
		event, err := events.Next()
		require.NoError(t, err)
		history.Events = append(history.Events, event)
	}
	replayer := worker.NewWorkflowReplayer()
	replayer.RegisterWorkflow(RunloomWorkflow)
	require.NoError(t, replayer.ReplayWorkflowHistory(nil, history))
}
