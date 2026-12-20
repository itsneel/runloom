package engine

import (
	"slices"
	"strings"
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// Keep status queries bounded even when a reviewer saves frequently.
// Claims include their expiry so no new timers are needed.
func (r *interpreter) recordReview(g model.ApprovalGate, action, actor string, now time.Time) {
	if r.state.ReviewActivity == nil {
		return
	}
	if len(r.state.ReviewActivity) >= 512 {
		r.state.ReviewLogFull = true
		return
	}
	e := model.ReviewActivity{
		Task:   g.TaskID,
		Group:  g.Group,
		Action: action,
		Actor:  actor,
		At:     now.Format(time.RFC3339Nano),
	}
	if action == "open" {
		e.DueAt = g.DueAt
	}
	if action == "claim" {
		e.ClaimUntil = g.ClaimUntil
	}
	r.state.ReviewActivity = append(r.state.ReviewActivity, e)
}

type claimedFile struct {
	file     model.ReviewFile
	location string
	ready    bool
}

func (r *interpreter) review(
	ctx workflow.Context,
	cmd model.ReviewCommand,
) (model.ReviewResult, error) {
	r.escalateReview(cmd.TaskID, workflow.Now(ctx))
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
	case "claim", "route":
		// A sweep may have observed a previous lease or raced a manual claim.
		if cmd.Operation == "route" && (active || cmd.Lease != g.ClaimUntil) {
			return model.ReviewResult{}, nil
		}
		if active && g.ClaimedBy != cmd.Actor {
			return model.ReviewResult{}, nil
		}
		if g.ClaimedBy != cmd.Actor {
			delete(r.reviewDrafts, g.TaskID)
			g.HasDraft = false
		}
		delete(r.reviewFiles, g.TaskID)
		g.ClaimedBy = cmd.Actor
		g.ClaimUntil = now.Add(15 * time.Minute).Format(time.RFC3339Nano)
		r.recordReview(g, "claim", cmd.Actor, now)
		r.state.WaitingApprovals[g.TaskID] = g
		if r.state.WaitingApproval != nil && r.state.WaitingApproval.TaskID == g.TaskID {
			r.state.WaitingApproval = &g
		}
	case "open-draft", "save-draft":
		if g.Form == nil || !active || g.ClaimedBy != cmd.Actor || cmd.Lease != g.ClaimUntil {
			return model.ReviewResult{}, nil
		}
		if cmd.Operation == "save-draft" {
			answers, _, err := g.Answers(cmd.Values, true)
			if err != nil {
				return model.ReviewResult{Invalid: err.Error()}, nil
			}
			if len(cmd.Reason) > 2000 {
				return model.ReviewResult{Invalid: "reason is too long"}, nil
			}
			r.reviewDrafts[g.TaskID] = model.ReviewDraft{Values: answers, Reason: cmd.Reason}
			g.HasDraft = true
			r.recordReview(g, cmd.Operation, cmd.Actor, now)
			r.state.WaitingApprovals[g.TaskID] = g
			if r.state.WaitingApproval != nil && r.state.WaitingApproval.TaskID == g.TaskID {
				r.state.WaitingApproval = &g
			}
		}
		result := model.ReviewResult{
			Fingerprint: cmd.Fingerprint,
			Applied:     true,
			ClaimUntil:  g.ClaimUntil,
		}
		if draft, ok := r.reviewDrafts[g.TaskID]; ok {
			result.Draft = &draft
		}
		return result, nil
	case "reserve-upload", "finish-upload":
		if !active || g.ClaimedBy != cmd.Actor || cmd.Lease != g.ClaimUntil || g.Upload == nil ||
			g.Upload.ConnectionID == "" ||
			cmd.File == nil ||
			cmd.File.ConnectionID != g.Upload.ConnectionID ||
			cmd.StorageLocation == "" ||
			!validReviewFile(g, cmd) {
			return model.ReviewResult{}, nil
		}
		file, found := r.reviewFiles[g.TaskID]
		if found && (file.file != *cmd.File || file.location != cmd.StorageLocation) ||
			!found && cmd.Operation == "finish-upload" {
			return model.ReviewResult{}, nil
		}
		file.file, file.location = *cmd.File, cmd.StorageLocation
		if cmd.Operation == "finish-upload" && !file.ready {
			file.ready = true
			ref := filenode.Reference{
				ConnectionID: file.file.ConnectionID,
				Location:     file.location,
				Path:         file.file.Path,
				Extension:    g.Upload.Extension(file.file.Name),
				MaxBytes:     g.Upload.MaxBytes,
			}
			r.state.Files = append(r.state.Files, ref)
			r.fileRefs[ref] = true
		}
		r.reviewFiles[g.TaskID] = file
		return model.ReviewResult{
			Applied:     true,
			Fingerprint: cmd.Fingerprint,
			FileReady:   file.ready,
		}, nil
	case "approve", "reject", "submit", "confirm", "submit_file":
		action := g.Form.Action()
		if cmd.Operation != action && !(action == "approve" && cmd.Operation == "reject") {
			return model.ReviewResult{}, nil
		}
		reasonRequired := g.Form == nil || slices.Contains(g.Form.ReasonOn, cmd.Operation)
		if g.Form != nil && cmd.Lease != g.ClaimUntil {
			return model.ReviewResult{}, nil
		}
		if !active || g.ClaimedBy != cmd.Actor ||
			reasonRequired && strings.TrimSpace(cmd.Reason) == "" ||
			len(cmd.Reason) > 2000 {
			return model.ReviewResult{}, nil
		}
		var changed []string
		if g.Form != nil && cmd.Operation != "reject" {
			values, keys, err := g.Answers(cmd.Values, false)
			if err != nil {
				return model.ReviewResult{Invalid: err.Error()}, nil
			}
			cmd.Values, changed = values, keys
			if !g.Visible(g.Form.UploadWhen, values) {
				g.Upload = nil
			}
		}
		if cmd.Operation != "reject" && g.Upload != nil && g.Upload.ConnectionID != "" {
			file := r.reviewFiles[g.TaskID]
			if !file.ready || cmd.Lease != g.ClaimUntil {
				return model.ReviewResult{}, nil
			}
			cmd.File = &file.file
		}
		if !validReviewSubmission(g, cmd) {
			return model.ReviewResult{}, nil
		}
		r.recordReview(g, cmd.Operation, cmd.Actor, now)
		if len(r.state.ReviewDecisions) < 1000 {
			r.state.ReviewDecisions = append(
				r.state.ReviewDecisions,
				model.ReviewEvent{
					Changed:   changed,
					Task:      g.TaskID,
					Group:     g.Group,
					Actor:     cmd.Actor,
					Operation: cmd.Operation,
					At:        now.Format(time.RFC3339Nano),
					Sequence:  g.Sequence,
				},
			)
		}
		decision := model.ApprovalDecision{
			File:     cmd.File,
			Values:   cmd.Values,
			StepID:   g.StepID,
			Actor:    cmd.Actor,
			Approved: cmd.Operation == "approve",
			Comment:  cmd.Reason,
		}
		if g.Form != nil {
			decision.Action = cmd.Operation
			decision.Changed = changed
		}
		r.approvals[g.TaskID] = decision
	default:
		return model.ReviewResult{}, nil
	}
	return model.ReviewResult{
		Fingerprint: cmd.Fingerprint,
		Applied:     true,
		ClaimUntil:  g.ClaimUntil,
	}, nil
}

func validReviewSubmission(g model.ApprovalGate, cmd model.ReviewCommand) bool {
	if cmd.Operation == "reject" {
		return len(cmd.Values) == 0 && cmd.File == nil
	}
	if g.Form == nil && !model.ValidReviewValues(g.Fields, cmd.Values) {
		return false
	}
	if g.Upload == nil {
		return cmd.File == nil && (g.Form != nil || cmd.Lease == "")
	}
	return validReviewFile(g, cmd)
}

func validReviewFile(g model.ApprovalGate, cmd model.ReviewCommand) bool {
	file := cmd.File
	return file != nil && cmd.Lease == g.ClaimUntil && g.Upload.Extension(file.Name) != "" &&
		file.Size > 0 &&
		(g.Upload.MaxBytes == 0 || file.Size <= g.Upload.MaxBytes)
}
