package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	enum "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

const ReconcileName = "RunloomWebhookReconciliation"

func ScheduleID(team string) string { return "webhook-reconciliation-" + team }

func EnsureSchedule(ctx context.Context, c client.Client, team string) error {
	o := Settings()
	name := ScheduleID(team)
	_, err := c.ScheduleClient().
		Create(
			ctx,
			client.ScheduleOptions{
				ID: name,
				Spec: client.ScheduleSpec{
					Intervals: []client.ScheduleIntervalSpec{
						{Every: time.Duration(o.IntervalSeconds) * time.Second},
					},
				},
				Overlap: enum.SCHEDULE_OVERLAP_POLICY_SKIP,
				Action: &client.ScheduleWorkflowAction{
					ID:        name,
					Workflow:  ReconcileName,
					TaskQueue: o.TaskQueue,
					Args:      []any{team, time.Now().UTC()},
				},
			},
		)
	if err != nil && !errors.Is(err, temporal.ErrScheduleAlreadyRunning) {
		return errors.New("cannot provision the Temporal webhook reconciliation schedule")
	}
	return nil
}

func Reconcile(ctx workflow.Context, team string, start time.Time) error {
	ctx = workflow.WithActivityOptions(
		ctx,
		workflow.ActivityOptions{
			StartToCloseTimeout: 10 * time.Minute,
			RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
		},
	)
	return workflow.ExecuteActivity(ctx, "hooks.sweep", team, start, workflow.Now(ctx)).
		Get(ctx, nil)
}

// SweepCounts describes closed workflow executions examined by the successful
// activity attempt. A duplicate delivery is not a new reconciliation.
type SweepCounts struct {
	Scanned    int `json:"scanned"`
	Reconciled int `json:"reconciled"`
	Skipped    int `json:"skipped"`
}

// Existing workflows wait for hooks.sweep without decoding its result.
// Returning only aggregate counts keeps the workflow command sequence unchanged.
func (a *Activities) Sweep(
	ctx context.Context,
	team string,
	start, end time.Time,
) (SweepCounts, error) {
	var counts SweepCounts
	err := a.sweep(ctx, team, start, end, &counts)
	counts.Skipped = counts.Scanned - counts.Reconciled
	return counts, err
}

func (a *Activities) sweep(
	ctx context.Context,
	team string,
	start, end time.Time,
	counts *SweepCounts,
) error {
	if !Settings().Enabled {
		return nil
	}
	b, err := a.Open(ctx, team)
	if err != nil {
		return err
	}
	defer b.Close(ctx)
	repo := b.HookRecords("cursor")
	rows, v, err := repo.Read(ctx)
	if err != nil {
		return err
	}
	last := start
	if raw := rows["through"]; raw != nil {
		if err = json.Unmarshal(raw, &last); err != nil {
			return err
		}
	}
	if !end.After(last) {
		return nil
	}
	// Overlap the visibility index. IDs and protected rows absorb duplicates.
	q := fmt.Sprintf(
		"CloseTime >= '%s' AND CloseTime < '%s' AND (WorkflowType STARTS_WITH "+
			"'RunloomWorkflow' OR WorkflowType STARTS_WITH 'RunloomDraftTestWorkflow')",
		last.Add(-2*time.Minute).UTC().Format(time.RFC3339Nano),
		end.UTC().Format(time.RFC3339Nano),
	)
	if strings.ContainsAny(team, "'\\") {
		return errors.New("invalid webhook team")
	}
	if team != "" {
		q += " AND RunloomTeamId = '" + team + "'"
	}
	req := &workflowservice.ListWorkflowExecutionsRequest{Query: q, PageSize: 100}
	for {
		page, err := a.Client.ListWorkflow(ctx, req)
		if err != nil {
			return err
		}
		for _, x := range page.Executions {
			counts.Scanned++
			if err = a.recoverRun(
				ctx,
				team,
				x.Execution.GetWorkflowId(),
				x.Execution.GetRunId(),
				counts,
			); err != nil {
				return err
			}
		}
		if len(page.NextPageToken) == 0 {
			break
		}
		req.NextPageToken = page.NextPageToken
	}
	if last.UTC().YearDay() != end.UTC().YearDay() || rows["through"] == nil {
		if _, err = Rows(ctx, b, true); err != nil {
			return err
		}
	}
	rows["through"], _ = json.Marshal(end)
	_, err = repo.Swap(ctx, v, rows)
	return err
}

func (a *Activities) Launch(ctx context.Context, j Job) error {
	_, err := a.launch(ctx, j)
	return err
}

func (a *Activities) launch(ctx context.Context, j Job) (bool, error) {
	_, err := a.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: j.Key(), TaskQueue: Settings().TaskQueue,
		WorkflowIDReusePolicy: enum.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		// Otherwise the SDK returns an existing execution as a successful start.
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}, DeliveryName, j)
	if temporal.IsWorkflowExecutionAlreadyStartedError(err) {
		return false, nil
	}
	return err == nil, err
}

func (a *Activities) recoverRun(
	ctx context.Context,
	team, wid, rid string,
	counts *SweepCounts,
) error {
	reconciled := false
	launch := func(j Job) error {
		created, err := a.launch(ctx, j)
		if created && !reconciled {
			counts.Reconciled++
			reconciled = true
		}
		return err
	}
	dc, err := protection.DataConverter()
	if err != nil {
		return err
	}
	it := a.Client.GetWorkflowHistory(
		ctx,
		wid,
		rid,
		false,
		enum.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT,
	)
	event := Event{Workflow: wid, Run: rid, Sequence: 1 << 52, Data: Fields{}}
	var start time.Time
	pending := map[string]Job{}
	for it.HasNext() {
		h, err := it.Next()
		if err != nil {
			return err
		}
		if x := h.GetWorkflowExecutionStartedEventAttributes(); x != nil {
			if err = dc.FromPayloads(x.Input, &event.Input); err != nil {
				return err
			}
			in := event.Input
			if in.TeamID != team || len(Subscriptions(in)) == 0 {
				return nil
			}
			start = h.EventTime.AsTime()
			event.Root = in.RootWorkflowID
			if event.Root == "" {
				event.Root = wid
			}
			continue
		}
		if x := h.GetStartChildWorkflowExecutionInitiatedEventAttributes(); x != nil &&
			x.WorkflowType.GetName() == DeliveryName {
			var j Job
			if err = dc.FromPayloads(x.Input, &j); err != nil {
				return err
			}
			if j.Team == team && j.RunID == rid && j.Key() == x.WorkflowId {
				pending[x.WorkflowId] = j
			}
		}
		if x := h.GetChildWorkflowExecutionStartedEventAttributes(); x != nil {
			delete(pending, x.WorkflowExecution.GetWorkflowId())
		}
		event.At = h.EventTime.AsTime()
		switch h.EventType {
		case enum.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED:
			event.Status = "completed"
			var result model.RunResult
			if err = dc.FromPayloads(
				h.GetWorkflowExecutionCompletedEventAttributes().Result,
				&result,
			); err != nil {
				return err
			}
			event.Output = result.Output
			event.Steps = Fields{}
			for id, val := range result.Steps {
				event.Steps[id] = Fields{"output": val.Output}
			}
		case enum.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED:
			event.Status = "failed"
			event.Failure = "WorkflowFailure"
			event.Data["failure"] = runfailure.Read(
				h.GetWorkflowExecutionFailedEventAttributes().GetFailure(),
				dc,
			)
		case enum.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED:
			event.Status = "terminated"
		case enum.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT:
			event.Status = "timed_out"
		case enum.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED:
			event.Status = "cancelled"
		}
	}
	for _, j := range pending {
		if err = launch(j); err != nil {
			return err
		}
	}
	if event.Status == "" {
		return nil
	}
	event.Kind = "run." + event.Status
	event.Data["started_at"] = start
	event.Data["completed_at"] = event.At
	event.Data["duration_ms"] = event.At.Sub(start).Milliseconds()
	for _, j := range event.Jobs() {
		if err = launch(j); err != nil {
			return err
		}
	}
	return nil
}
