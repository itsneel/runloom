package webhooks

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	enum "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

type reconciliationHistory struct {
	client.Client
	events []*history.HistoryEvent
	jobs   []Job
}

func (h *reconciliationHistory) GetWorkflowHistory(
	context.Context,
	string,
	string,
	bool,
	enum.HistoryEventFilterType,
) client.HistoryEventIterator {
	return h
}
func (h *reconciliationHistory) HasNext() bool { return len(h.events) > 0 }
func (h *reconciliationHistory) Next() (*history.HistoryEvent, error) {
	e := h.events[0]
	h.events = h.events[1:]
	return e, nil
}

func (h *reconciliationHistory) ExecuteWorkflow(
	_ context.Context,
	_ client.StartWorkflowOptions,
	_ any,
	args ...any,
) (client.WorkflowRun, error) {
	h.jobs = append(h.jobs, args[0].(Job))
	return nil, nil
}

func TestReconcileFailedRunUsesSafeCloseDetails(t *testing.T) {
	dc, err := protection.DataConverter()
	require.NoError(t, err)
	in := model.RunInput{
		TeamID: "team",
		Definition: model.Definition{Version: 1, Webhooks: []model.Subscription{
			{
				ID:      "standard",
				Enabled: true,
				Events:  []string{"run.failed"},
				Filters: model.HookFilters{Errors: []string{"WorkflowFailure"}},
			},
			{
				ID:      "custom",
				Enabled: true,
				Events:  []string{"run.failed"},
				Payload: model.HookPayload{
					Mode: "custom",
					Body: Fields{"problem": "${event.data.failure}"},
				},
			},
		}},
	}
	input, err := dc.ToPayloads(in)
	require.NoError(t, err)
	fc := temporal.NewDefaultFailureConverter(
		temporal.DefaultFailureConverterOptions{DataConverter: dc, EncodeCommonAttributes: true},
	)
	failure := fc.ErrorToFailure(
		runfailure.Close(
			"fetch",
			"http",
			temporal.NewApplicationError("private provider detail", "HTTP_RESPONSE_TIMEOUT"),
		),
	)
	c := &reconciliationHistory{events: []*history.HistoryEvent{
		{
			EventTime: timestamppb.Now(),
			EventType: enum.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED,
			Attributes: &history.HistoryEvent_WorkflowExecutionStartedEventAttributes{
				WorkflowExecutionStartedEventAttributes: &history.
					WorkflowExecutionStartedEventAttributes{
					Input: input,
				},
			},
		},
		{
			EventTime: timestamppb.Now(),
			EventType: enum.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED,
			Attributes: &history.HistoryEvent_WorkflowExecutionFailedEventAttributes{
				WorkflowExecutionFailedEventAttributes: &history.
					WorkflowExecutionFailedEventAttributes{
					Failure: failure,
				},
			},
		},
	}}
	a := Activities{Client: c}
	require.NoError(t, a.recoverRun(t.Context(), "team", "workflow", "execution", &SweepCounts{}))
	require.Len(t, c.jobs, 2)
	for _, job := range c.jobs {
		require.Empty(t, job.Problem)
		require.NotContains(t, string(job.Body), "private provider detail")
		var payload struct {
			Data    struct{ Failure runfailure.Summary }
			Problem runfailure.Summary
		}
		require.NoError(t, json.Unmarshal(job.Body, &payload))
		got := payload.Data.Failure
		if job.Subscription == "custom" {
			got = payload.Problem
		}
		require.Equal(t, "fetch", got.StepID)
		require.Equal(t, "HTTP_RESPONSE_TIMEOUT", got.ErrorCode)
		require.NotEmpty(t, got.Message)
	}
}
