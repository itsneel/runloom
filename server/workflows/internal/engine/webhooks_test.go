package engine

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func TestWebhookMapping(t *testing.T) {
	in := model.RunInput{
		TeamID: "a",
		Input:  map[string]any{"date": "today"},
		Definition: model.Definition{
			Version: 1,
			Webhooks: []model.Subscription{
				{
					Enabled: true,
					Events:  []string{"node.completed"},
					Payload: model.HookPayload{Include: []string{"node_output"}},
				},
			},
		},
	}
	e := webhooks.Event{
		Input:  in,
		Kind:   "node.completed",
		Run:    "real",
		Output: map[string]any{"password": "hidden", "approved": true},
	}
	jobs := e.Jobs()
	require.Len(t, jobs, 1)
	require.NotContains(t, string(jobs[0].Body), "hidden")
	require.Contains(t, string(jobs[0].Body), "approved")
	e.Input.IsTest = true
	require.Empty(t, e.Jobs())
}

func TestWebhookLiveTemporal(t *testing.T) {
	addr := os.Getenv("RUNLOOM_WEBHOOK_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires isolated Temporal with Runloom search attributes")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	queue := "test-" + uuid.NewString()
	t.Setenv("RUNLOOM_WEBHOOK_OPTIONS", `{"taskQueue":"`+queue+`","intervalSeconds":2}`)
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	team := "team-" + uuid.NewString()
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	a := &webhooks.Activities{
		Client: c,
		Open:   func(context.Context, string) (store.Backend, error) { return b, nil },
	}
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(RunloomWorkflow)
	var mu sync.Mutex
	seen := map[string]int{}
	w.RegisterWorkflowWithOptions(func(ctx workflow.Context, j webhooks.Job) error {
		var payload map[string]any
		if err := json.Unmarshal(j.Body, &payload); err != nil {
			return err
		}
		if !workflow.IsReplaying(ctx) {
			mu.Lock()
			seen[j.Event]++
			mu.Unlock()
		}
		return nil
	}, workflow.RegisterOptions{Name: webhooks.DeliveryName})
	w.RegisterWorkflowWithOptions(
		webhooks.Reconcile,
		workflow.RegisterOptions{Name: webhooks.ReconcileName},
	)
	w.RegisterActivityWithOptions(a.Sweep, activity.RegisterOptions{Name: "hooks.sweep"})
	require.NoError(t, w.Start())
	defer w.Stop()
	require.NoError(t, webhooks.EnsureSchedule(ctx, c, team))
	defer c.ScheduleClient().GetHandle(ctx, "webhook-reconciliation-"+team).Delete(ctx)
	in := model.RunInput{
		TeamID:   team,
		Metadata: &model.ExecutionMetadata{TeamID: team, OrgID: "org"},
		Definition: model.Definition{
			ID:      "invoice",
			Kind:    "main",
			Version: 1,
			Steps:   []model.Step{{ID: "finish", Type: "end"}},
			Webhooks: []model.Subscription{
				{
					ID:          "notify",
					Destination: "wh_demo",
					Enabled:     true,
					Events: []string{
						"node.scheduled",
						"node.completed",
						"run.completed",
						"run.terminated",
					},
				},
			},
		},
	}
	run, err := c.ExecuteWorkflow(
		ctx,
		client.StartWorkflowOptions{ID: queue + "-a", TaskQueue: queue},
		RunloomWorkflow,
		in,
	)
	require.NoError(t, err)
	require.NoError(t, run.Get(ctx, nil))
	history := &historypb.History{}
	it := c.GetWorkflowHistory(
		ctx,
		run.GetID(),
		run.GetRunID(),
		false,
		enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT,
	)
	for it.HasNext() {
		h, err := it.Next()
		require.NoError(t, err)
		history.Events = append(history.Events, h)
	}
	replay := worker.NewWorkflowReplayer()
	replay.RegisterWorkflow(RunloomWorkflow)
	require.NoError(t, replay.ReplayWorkflowHistory(nil, history))
	in.Definition.Steps = []model.Step{{ID: "stop", Type: "pause", Message: "wait"}}
	other, err := c.ExecuteWorkflow(
		ctx,
		client.StartWorkflowOptions{ID: queue + "-b", TaskQueue: queue},
		RunloomWorkflow,
		in,
	)
	require.NoError(t, err)
	require.Eventually(
		t,
		func() bool { mu.Lock(); defer mu.Unlock(); return seen["node.scheduled"] == 2 },
		10*time.Second,
		100*time.Millisecond,
	)
	require.NoError(t, c.TerminateWorkflow(ctx, other.GetID(), other.GetRunID(), "test"))
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return seen["run.terminated"] == 1 && seen["run.completed"] == 1 &&
			seen["node.completed"] == 1
	}, 20*time.Second, 200*time.Millisecond)
}

func TestWebhookCustomMappingCannotRenameSensitiveFields(t *testing.T) {
	in := model.RunInput{
		Input: map[string]any{"password": "secret", "invoice": int64(9007199254740993)},
		Definition: model.Definition{
			Version: 1,
			Webhooks: []model.Subscription{
				{
					Enabled: true,
					Events:  []string{"run.completed"},
					Payload: model.HookPayload{
						Mode: "custom",
						Body: map[string]any{
							"renamed": "${input.password}",
							"invoice": "${input.invoice}",
						},
					},
				},
			},
		},
	}
	jobs := (webhooks.Event{Input: in, Kind: "run.completed"}).Jobs()
	require.Len(t, jobs, 1)
	require.Empty(t, jobs[0].Problem)
	require.NotContains(t, string(jobs[0].Body), "secret")
	require.Contains(t, string(jobs[0].Body), "9007199254740993")
}
