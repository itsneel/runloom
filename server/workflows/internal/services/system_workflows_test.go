package services

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	common "go.temporal.io/api/common/v1"
	enum "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	workflowpb "go.temporal.io/api/workflow/v1"
	ws "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func TestSystemWorkflowServiceBoundary(t *testing.T) {
	h := Internal{
		Role: "workflows",
		Trust: Trust{
			"auth":       fmt.Sprintf("%x", sha256.Sum256([]byte("test-auth"))),
			"management": fmt.Sprintf("%x", sha256.Sum256([]byte("test-management"))),
		},
	}
	for caller, status := range map[string]int{"unknown": 401, "management": 403, "auth": 404} {
		r := httptest.NewRequest(
			"POST",
			"/internal/v1/system-workflows",
			strings.NewReader(`{"Team":"bad' OR 1=1"}`),
		)
		r.Header.Set("X-Runloom-Service", caller)
		r.Header.Set("Authorization", "Bearer test-"+caller)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
	}
}

type sweepHistory struct {
	ws.WorkflowServiceClient
	result *common.Payloads
}

func (h sweepHistory) GetWorkflowExecutionHistory(
	context.Context,
	*ws.GetWorkflowExecutionHistoryRequest,
	...grpc.CallOption,
) (*ws.GetWorkflowExecutionHistoryResponse, error) {
	return &ws.GetWorkflowExecutionHistoryResponse{
		History: &history.History{Events: []*history.HistoryEvent{
			{
				EventId: 4,
				Attributes: &history.HistoryEvent_ActivityTaskScheduledEventAttributes{
					ActivityTaskScheduledEventAttributes: &history.
						ActivityTaskScheduledEventAttributes{
						ActivityType: &common.ActivityType{Name: "hooks.sweep"},
					},
				},
			},
			{
				Attributes: &history.HistoryEvent_ActivityTaskStartedEventAttributes{
					ActivityTaskStartedEventAttributes: &history.ActivityTaskStartedEventAttributes{
						ScheduledEventId: 4,
						Attempt:          3,
						Identity:         "private worker",
					},
				},
			},
			{
				Attributes: &history.HistoryEvent_ActivityTaskCompletedEventAttributes{
					ActivityTaskCompletedEventAttributes: &history.
						ActivityTaskCompletedEventAttributes{
						ScheduledEventId: 4,
						Result:           h.result,
					},
				},
			},
		}},
	}, nil
}

func TestOnlyReconciliationMetadataIsExposed(t *testing.T) {
	id := webhooks.ScheduleID(uuid.NewString())
	v := &workflowpb.WorkflowExecutionInfo{
		Type: &common.WorkflowType{Name: webhooks.ReconcileName},
		Execution: &common.WorkflowExecution{
			WorkflowId: id + "-2026-12-17T10:00:00Z",
			RunId:      uuid.NewString(),
		},
		StartTime: timestamppb.Now(),
		Status:    enum.WORKFLOW_EXECUTION_STATUS_COMPLETED,
	}
	_, ok := systemExecution("other", v)
	require.False(t, ok)
	row, ok := systemExecution(id, v)
	require.True(t, ok)
	v.Type.Name = "RunloomWorkflow"
	_, ok = systemExecution(id, v)
	require.False(t, ok)
	dc := converter.GetDefaultDataConverter()
	row.details(t.Context(), sweepHistory{}, "ns", dc)
	require.Nil(t, row.Counts, "legacy activities have no result")
	results, err := dc.ToPayloads(
		map[string]any{"scanned": 12, "reconciled": 3, "skipped": 9, "secret": "private data"},
	)
	require.NoError(t, err)
	row.details(t.Context(), sweepHistory{result: results}, "ns", dc)
	require.Equal(t, &webhooks.SweepCounts{Scanned: 12, Reconciled: 3, Skipped: 9}, row.Counts)
	require.Equal(t, int32(3), row.Attempts)
	encoded, err := json.Marshal(row)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private")
}

func TestLiveReconciliationHistory(t *testing.T) {
	addr := os.Getenv("RUNLOOM_WEBHOOK_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires isolated Temporal with Runloom search attributes")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	team, queue := uuid.NewString(), uuid.NewString()
	t.Setenv("RUNLOOM_WEBHOOK_OPTIONS", `{"taskQueue":"`+queue+`","intervalSeconds":1}`)
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	acts := &webhooks.Activities{
		Client: c,
		Open:   func(context.Context, string) (store.Backend, error) { return b, nil },
	}
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflowWithOptions(
		webhooks.Reconcile,
		workflow.RegisterOptions{Name: webhooks.ReconcileName},
	)
	w.RegisterActivityWithOptions(acts.Sweep, activity.RegisterOptions{Name: "hooks.sweep"})
	require.NoError(t, w.Start())
	defer w.Stop()
	require.NoError(t, webhooks.EnsureSchedule(ctx, c, team))
	id := webhooks.ScheduleID(team)
	defer c.ScheduleClient().GetHandle(ctx, id).Delete(ctx)
	read := func(q systemQuery) map[string]any {
		result, err := readSystemWorkflow(ctx, c.WorkflowService(), "default", id, q)
		require.NoError(t, err)
		return result.(map[string]any)
	}
	require.Equal(t, int64(1), read(systemQuery{})["interval_seconds"])
	var runs []systemRun
	for deadline := time.Now().Add(25 * time.Second); time.Now().Before(deadline); {
		runs = read(systemQuery{History: true})["items"].([]systemRun)
		if len(runs) >= 2 && runs[0].Status == "completed" {
			break
		}
		time.Sleep(350 * time.Millisecond)
	}
	require.GreaterOrEqual(t, len(runs), 2)
	require.Equal(t, "completed", runs[0].Status)
	require.Equal(t, &webhooks.SweepCounts{}, runs[0].Counts)
	older := read(systemQuery{History: true, Before: &runs[0].Started})["items"].([]systemRun)
	require.NotEmpty(t, older)
	require.Equal(t, runs[1].Run, older[0].Run)
	recent := read(systemQuery{History: true, Since: &runs[0].Started})["items"].([]systemRun)
	require.NotEmpty(t, recent)
	for _, run := range recent {
		require.False(t, run.Started.Before(runs[0].Started))
	}
}
