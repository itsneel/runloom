package engine

import (
	"fmt"
	"strings"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

type hookState struct {
	sequence int64
	queue    string
}
type occurrence struct {
	node     webhooks.Fields
	id, kind string
	start    time.Time
	values   *definition.Context
}
type hookContextKey struct{}

func (r *interpreter) initHooks(ctx workflow.Context) {
	if len(webhooks.Subscriptions(r.input)) == 0 {
		return
	}
	if workflow.GetVersion(
		ctx,
		"outbound-webhooks-v1",
		workflow.DefaultVersion,
		1,
	) == workflow.DefaultVersion {
		return
	}
	var q string
	_ = workflow.SideEffect(ctx, func(workflow.Context) any {
		o := webhooks.Settings()
		if !o.Enabled {
			return ""
		}
		return o.TaskQueue
	}).Get(&q)
	if q != "" {
		r.hooks = &hookState{queue: q}
		r.notify(
			ctx,
			"run.started",
			webhooks.Event{Data: webhooks.Fields{"started_at": r.state.StartedAt}},
		)
	}
}

func (r *interpreter) notify(ctx workflow.Context, kind string, e webhooks.Event) {
	if r.hooks == nil {
		return
	}
	r.hooks.sequence++
	info := workflow.GetInfo(ctx)
	e.Input = r.input
	e.Workflow = info.WorkflowExecution.ID
	e.Run = info.WorkflowExecution.RunID
	e.Root = resolvedRootWorkflowID(ctx, r.input)
	e.Kind = kind
	e.Status = r.state.Status
	e.At = workflow.Now(ctx)
	e.Sequence = r.hooks.sequence
	if e.Data == nil {
		e.Data = webhooks.Fields{}
	}
	if n, ok := ctx.Value(hookContextKey{}).(*occurrence); ok &&
		!strings.HasPrefix(kind, "signal.handler") {
		e.Data["node"] = n.node
		e.Node = n.id
		e.NodeType = n.kind
		e.Steps = n.values.Steps
		e.Data["context"] = webhooks.Fields{"scope": r.scope, "iteration": n.values.Loop["index"]}
		if kind == "node.completed" || kind == "node.failed" {
			e.Data["duration_ms"] = e.At.Sub(n.start).Milliseconds()
			if trace := currentNode(ctx); trace != nil && trace.StepID == n.id {
				e.NodeInput = trace.Input
			}
		}
	}
	if e.Failure != "" {
		e.Data["error"] = webhooks.Fields{"type": e.Failure}
	}
	for _, j := range e.Jobs() {
		child := workflow.WithChildOptions(
			ctx,
			workflow.ChildWorkflowOptions{
				WorkflowID:            j.Key(),
				TaskQueue:             r.hooks.queue,
				ParentClosePolicy:     enumspb.PARENT_CLOSE_POLICY_ABANDON,
				WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
			},
		)
		f := workflow.ExecuteChildWorkflow(child, webhooks.DeliveryName, j)
		if err := f.GetChildWorkflowExecution().Get(child, nil); err != nil {
			workflow.GetLogger(ctx).
				Warn("webhook handoff needs reconciliation", "delivery", j.Key())
		}
	}
}

func (r *interpreter) hookNode(
	ctx workflow.Context,
	s model.Step,
	c *definition.Context,
	prev webhooks.Fields,
) (workflow.Context, webhooks.Fields) {
	if r.hooks == nil {
		return ctx, nil
	}
	node := webhooks.Fields{
		"id":   s.ID,
		"name": s.Name,
		"type": s.Type,
		"execution_id": fmt.Sprintf(
			"%s-%d",
			workflow.GetInfo(ctx).WorkflowExecution.RunID,
			r.hooks.sequence+1,
		),
	}
	n := &occurrence{node, s.ID, s.Type, workflow.Now(ctx), c}
	ctx = workflow.WithValue(ctx, hookContextKey{}, n)
	from := []webhooks.Fields{}
	if prev != nil {
		from = append(from, prev)
	} else if p := currentNode(ctx); p != nil {
		from = append(from, webhooks.Fields{"id": p.StepID, "type": p.Type})
	}
	r.notify(ctx, "node.scheduled", webhooks.Event{Data: webhooks.Fields{"previous_nodes": from}})
	n.start = workflow.Now(ctx)
	var input any
	if s.With != nil {
		input, _ = definition.Resolve(s.With, c.Value())
	}
	r.notify(ctx, "node.started", webhooks.Event{NodeInput: input})
	return ctx, node
}
