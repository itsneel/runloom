package engine

import (
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
)

// Only policy-bearing snapshots schedule a new timer. Existing histories keep
// their original command sequence. The same transition guards updates arriving
// in the workflow task that delivers the timer.
func (r *interpreter) escalateReview(key string, now time.Time) {
	g, ok := r.state.WaitingApprovals[key]
	if !ok || g.EscalateTo == "" || g.EscalatedFrom != "" {
		return
	}
	if _, decided := r.approvals[key]; decided {
		return
	}
	due, err := time.Parse(time.RFC3339Nano, g.DueAt)
	if err != nil || now.Before(due) {
		return
	}
	r.recordReview(g, "escalate", "", now)
	g.EscalatedFrom, g.Group = g.Group, g.EscalateTo
	r.recordReview(g, "open", "", now)
	g.ClaimedBy, g.ClaimUntil = "", ""
	g.HasDraft = false
	delete(r.reviewDrafts, key)
	delete(r.reviewFiles, key)
	r.state.ReviewGroups[g.Group] = true
	if len(r.state.ReviewDecisions) < 1000 {
		r.state.ReviewDecisions = append(
			r.state.ReviewDecisions,
			model.ReviewEvent{
				Task:      key,
				Group:     g.Group,
				FromGroup: g.EscalatedFrom,
				Sequence:  g.Sequence,
				Operation: "escalate",
				Actor:     "system",
				At:        now.Format(time.RFC3339Nano),
			},
		)
	}
	r.state.WaitingApprovals[key] = g
	if r.state.WaitingApproval != nil && r.state.WaitingApproval.TaskID == key {
		r.state.WaitingApproval = &g
	}
}

func (r *interpreter) scheduleReviewHandoff(
	ctx workflow.Context,
	key string,
	delay int,
) workflow.CancelFunc {
	ctx, cancel := workflow.WithCancel(ctx)
	timer := workflow.NewTimer(ctx, time.Duration(delay)*time.Second)
	workflow.Go(ctx, func(ctx workflow.Context) {
		if timer.Get(ctx, nil) == nil {
			r.escalateReview(key, workflow.Now(ctx))
		}
	})
	return cancel
}
