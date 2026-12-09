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
		if !validReviewSubmission(g, cmd) {
			return model.ReviewResult{}, nil
		}
		if len(r.state.ReviewDecisions) < 1000 {
			r.state.ReviewDecisions = append(r.state.ReviewDecisions, model.ReviewEvent{Task: g.TaskID, Group: g.Group, Actor: cmd.Actor, Operation: cmd.Operation, At: now.Format(time.RFC3339Nano), Sequence: g.Sequence})
		}
		r.approvals[g.TaskID] = model.ApprovalDecision{File: cmd.File, Values: cmd.Values, StepID: g.StepID, Actor: cmd.Actor, Approved: cmd.Operation == "approve", Comment: cmd.Reason}
	default:
		return model.ReviewResult{}, nil
	}
	return model.ReviewResult{Fingerprint: cmd.Fingerprint, Applied: true, ClaimUntil: g.ClaimUntil}, nil
}

func validReviewSubmission(g model.ApprovalGate, cmd model.ReviewCommand) bool {
	if cmd.Operation == "reject" {
		return len(cmd.Values) == 0 && cmd.File == nil
	}
	if !model.ValidReviewValues(g.Fields, cmd.Values) {
		return false
	}
	if g.Upload == nil {
		return cmd.File == nil
	}
	file := cmd.File
	return file != nil && cmd.Lease == g.ClaimUntil && g.Upload.Extension(file.Name) != "" && file.Size > 0 && (g.Upload.MaxBytes == 0 || file.Size <= g.Upload.MaxBytes)
}
