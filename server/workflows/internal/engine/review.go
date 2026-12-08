package engine

import (
	"github.com/itsneel/runloom/workflows/internal/model"
	"go.temporal.io/sdk/workflow"
	"strings"
	"time"
)

func (r *interpreter) review(ctx workflow.Context, cmd model.ReviewCommand) (model.ReviewResult, error) {
	g, ok := r.state.WaitingApprovals[cmd.TaskID]
	if !ok || g.Group == "" || g.Group != cmd.Group || g.TaskID != cmd.TaskID || cmd.Actor == "" {
		return model.ReviewResult{}, nil
	}
	if _, decided := r.approvals[g.TaskID]; decided {
		return model.ReviewResult{}, nil
	}
	now := workflow.Now(ctx)
	expires, _ := time.Parse(time.RFC3339Nano, g.ExpiresAt)
	if !expires.IsZero() && !now.Before(expires) {
		return model.ReviewResult{}, nil
	}
	until, _ := time.Parse(time.RFC3339Nano, g.ClaimUntil)
	active := now.Before(until)
	switch cmd.Operation {
	case "claim":
		if active && g.ClaimedBy != cmd.Actor {
			return model.ReviewResult{}, nil
		}
		g.ClaimedBy = cmd.Actor
		g.ClaimUntil = now.Add(15 * time.Minute).Format(time.RFC3339Nano)
		r.state.WaitingApprovals[g.TaskID] = g
		if r.state.WaitingApproval != nil && r.state.WaitingApproval.TaskID == g.TaskID {
			r.state.WaitingApproval = &g
		}
	case "approve", "reject":
		if !active || g.ClaimedBy != cmd.Actor || strings.TrimSpace(cmd.Reason) == "" || len(cmd.Reason) > 2000 {
			return model.ReviewResult{}, nil
		}
		r.approvals[g.TaskID] = model.ApprovalDecision{StepID: g.StepID, Actor: cmd.Actor, Approved: cmd.Operation == "approve", Comment: cmd.Reason}
	default:
		return model.ReviewResult{}, nil
	}
	return model.ReviewResult{Applied: true, ClaimUntil: g.ClaimUntil}, nil
}
