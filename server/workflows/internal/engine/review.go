package engine

import (
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"go.temporal.io/sdk/workflow"
	"strings"
	"time"
)

type claimedFile struct {
	file     model.ReviewFile
	location string
	ready    bool
}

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
		delete(r.reviewFiles, g.TaskID)
		g.ClaimedBy = cmd.Actor
		g.ClaimUntil = now.Add(15 * time.Minute).Format(time.RFC3339Nano)
		r.state.WaitingApprovals[g.TaskID] = g
		if r.state.WaitingApproval != nil && r.state.WaitingApproval.TaskID == g.TaskID {
			r.state.WaitingApproval = &g
		}
	case "reserve-upload", "finish-upload":
		if !active || g.ClaimedBy != cmd.Actor || cmd.Lease != g.ClaimUntil || g.Upload == nil || g.Upload.ConnectionID == "" || cmd.File == nil || cmd.File.ConnectionID != g.Upload.ConnectionID || cmd.StorageLocation == "" || !validReviewFile(g, cmd) {
			return model.ReviewResult{}, nil
		}
		file, found := r.reviewFiles[g.TaskID]
		if found && (file.file != *cmd.File || file.location != cmd.StorageLocation) || !found && cmd.Operation == "finish-upload" {
			return model.ReviewResult{}, nil
		}
		file.file, file.location = *cmd.File, cmd.StorageLocation
		if cmd.Operation == "finish-upload" && !file.ready {
			file.ready = true
			ref := filenode.Reference{ConnectionID: file.file.ConnectionID, Location: file.location, Path: file.file.Path, Extension: g.Upload.Extension(file.file.Name), MaxBytes: g.Upload.MaxBytes}
			r.state.Files = append(r.state.Files, ref)
			r.fileRefs[ref] = true
		}
		r.reviewFiles[g.TaskID] = file
		return model.ReviewResult{Applied: true, Fingerprint: cmd.Fingerprint, FileReady: file.ready}, nil
	case "approve", "reject":
		if !active || g.ClaimedBy != cmd.Actor || strings.TrimSpace(cmd.Reason) == "" || len(cmd.Reason) > 2000 {
			return model.ReviewResult{}, nil
		}
		if cmd.Operation == "approve" && g.Upload != nil && g.Upload.ConnectionID != "" {
			file := r.reviewFiles[g.TaskID]
			if !file.ready || cmd.Lease != g.ClaimUntil {
				return model.ReviewResult{}, nil
			}
			cmd.File = &file.file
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
		return cmd.File == nil && cmd.Lease == ""
	}
	return validReviewFile(g, cmd)
}

func validReviewFile(g model.ApprovalGate, cmd model.ReviewCommand) bool {
	file := cmd.File
	return file != nil && cmd.Lease == g.ClaimUntil && g.Upload.Extension(file.Name) != "" && file.Size > 0 && (g.Upload.MaxBytes == 0 || file.Size <= g.Upload.MaxBytes)
}
