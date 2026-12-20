package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	common "go.temporal.io/api/common/v1"
	enum "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflow "go.temporal.io/api/workflow/v1"
	ws "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/converter"

	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

const systemPageSize = 20

type systemQuery struct {
	Org     string
	Team    string
	History bool
	Before  *time.Time
	Since   *time.Time
}
type systemRun struct {
	Execution string                `json:"execution_id"`
	Run       string                `json:"run_id"`
	Started   time.Time             `json:"started_at"`
	Closed    *time.Time            `json:"closed_at,omitempty"`
	Status    string                `json:"status"`
	Attempts  int32                 `json:"attempts,omitempty"`
	Error     string                `json:"error_code,omitempty"`
	Counts    *webhooks.SweepCounts `json:"counts,omitempty"`
}

func (h *Internal) systemWorkflows(ctx context.Context, q systemQuery) (any, error) {
	team, err := uuid.Parse(q.Team)
	if err != nil || team.String() != q.Team {
		return nil, store.ErrNotFound
	}
	if h.Namespaces == nil {
		return nil, ErrUnavailable
	}
	ns, err := h.Namespaces.Existing(ctx, q.Org)
	if err != nil {
		return nil, err
	}
	return readSystemWorkflow(
		ctx,
		h.Namespaces.Cluster.WorkflowService(),
		ns,
		webhooks.ScheduleID(q.Team),
		q,
	)
}

// Only accept a server-derived schedule ID in its owned organization namespace.
// Neither a caller-selected query nor an arbitrary workflow ID crosses this API.
func readSystemWorkflow(
	ctx context.Context,
	c ws.WorkflowServiceClient,
	ns, id string,
	q systemQuery,
) (any, error) {
	d, err := c.DescribeSchedule(ctx, &ws.DescribeScheduleRequest{Namespace: ns, ScheduleId: id})
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	schedule := d.GetSchedule()
	action := schedule.GetAction().GetStartWorkflow()
	if action.GetWorkflowType().GetName() != webhooks.ReconcileName ||
		action.GetWorkflowId() != id {
		return nil, store.ErrNotFound
	}

	query := fmt.Sprintf(
		"WorkflowType = '%s' AND TemporalScheduledById = '%s'",
		webhooks.ReconcileName,
		id,
	)
	size := 1
	if q.History {
		size = systemPageSize + 1
		if q.Since != nil {
			if q.Before != nil && !q.Since.Before(*q.Before) {
				return map[string]any{"items": []systemRun{}}, nil
			}
			query += " AND StartTime >= '" + q.Since.UTC().Format(time.RFC3339Nano) + "'"
		}
		if q.Before != nil {
			query += " AND StartTime < '" + q.Before.UTC().Format(time.RFC3339Nano) + "'"
		}
	}
	page, err := c.ListWorkflowExecutions(
		ctx,
		&ws.ListWorkflowExecutionsRequest{Namespace: ns, Query: query, PageSize: int32(size)},
	)
	if err != nil {
		return nil, err
	}
	runs := make([]systemRun, 0, size)
	for _, v := range page.GetExecutions() {
		row, ok := systemExecution(id, v)
		if !ok {
			return nil, ErrUnavailable
		}
		runs = append(runs, row)
	}
	if !q.History {
		out := map[string]any{"id": id, "paused": schedule.GetState().GetPaused()}
		if intervals := schedule.GetSpec().GetInterval(); len(intervals) == 1 {
			out["interval_seconds"] = int64(intervals[0].GetInterval().AsDuration() / time.Second)
		}
		if times := d.GetInfo().
			GetFutureActionTimes(); len(times) > 0 &&
			!schedule.GetState().GetPaused() {
			out["next_at"] = times[0].AsTime()
		}
		if len(runs) > 0 {
			out["last_at"] = runs[0].Started
			out["last_status"] = runs[0].Status
		}
		return out, nil
	}

	out := map[string]any{}
	if len(runs) > systemPageSize {
		runs = runs[:systemPageSize]
		out["next_before"] = runs[len(runs)-1].Started
	}
	// Activity details are best effort. Retention or an older worker may leave
	// timing and outcome available without the counters.
	dc, err := protection.DataConverter()
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range runs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			runs[i].details(ctx, c, ns, dc)
		})
	}
	wg.Wait()
	out["items"] = runs
	return out, nil
}

func systemExecution(id string, v *workflow.WorkflowExecutionInfo) (systemRun, bool) {
	e := v.GetExecution()
	row := systemRun{
		Execution: e.GetWorkflowId(),
		Run:       e.GetRunId(),
		Started:   v.GetStartTime().AsTime(),
	}
	if v.GetType().GetName() != webhooks.ReconcileName ||
		!strings.HasPrefix(row.Execution, id+"-") ||
		row.Run == "" ||
		v.GetStartTime() == nil {
		return systemRun{}, false
	}
	if end := v.GetCloseTime(); end != nil {
		t := end.AsTime()
		row.Closed = &t
	}
	switch v.GetStatus() {
	case enum.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		row.Status = "completed"
	case enum.WORKFLOW_EXECUTION_STATUS_RUNNING:
		row.Status = "running"
	case enum.WORKFLOW_EXECUTION_STATUS_FAILED:
		row.Status = "failed"
		row.Error = "workflow_failed"
	case enum.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		row.Status = "timed_out"
		row.Error = "workflow_timed_out"
	case enum.WORKFLOW_EXECUTION_STATUS_CANCELED:
		row.Status = "cancelled"
	case enum.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		row.Status = "terminated"
	default:
		row.Status = "unknown"
	}
	return row, true
}

func (r *systemRun) details(
	ctx context.Context,
	c ws.WorkflowServiceClient,
	ns string,
	dc converter.DataConverter,
) {
	execution := &common.WorkflowExecution{WorkflowId: r.Execution, RunId: r.Run}
	if r.Status == "running" {
		d, err := c.DescribeWorkflowExecution(
			ctx,
			&ws.DescribeWorkflowExecutionRequest{Namespace: ns, Execution: execution},
		)
		if err == nil {
			for _, a := range d.GetPendingActivities() {
				if a.GetActivityType().GetName() == "hooks.sweep" {
					r.Attempts = a.GetAttempt()
				}
			}
		}
		return
	}
	// A reconciliation is one activity. Read a bounded history page and only
	// decode that activity's numeric result. Never copy failure text or inputs.
	h, err := c.GetWorkflowExecutionHistory(
		ctx,
		&ws.GetWorkflowExecutionHistoryRequest{
			Namespace:       ns,
			Execution:       execution,
			MaximumPageSize: 64,
		},
	)
	if err != nil {
		return
	}
	var scheduled int64
	for _, e := range h.GetHistory().GetEvents() {
		if e.GetActivityTaskScheduledEventAttributes().
			GetActivityType().
			GetName() ==
			"hooks.sweep" {
			scheduled = e.GetEventId()
		}
		if scheduled == 0 {
			continue
		}
		if started := e.
			GetActivityTaskStartedEventAttributes(); started.GetScheduledEventId() == scheduled {
			r.Attempts = started.GetAttempt()
		}
		if completed := e.
			GetActivityTaskCompletedEventAttributes(); completed.
			GetScheduledEventId() == scheduled &&
			len(completed.GetResult().GetPayloads()) == 1 {
			var counts *webhooks.SweepCounts
			if dc.FromPayloads(completed.GetResult(), &counts) == nil {
				r.Counts = counts
			}
		}
		if e.GetActivityTaskFailedEventAttributes().GetScheduledEventId() == scheduled {
			r.Error = "sweep_failed"
		}
		if e.GetActivityTaskTimedOutEventAttributes().GetScheduledEventId() == scheduled {
			r.Error = "sweep_timed_out"
		}
	}
}
