package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// The active gate supplies the destination. Browsers can only send bytes and a display name.
func (s *Server) uploadToReviewConnection(
	ctx context.Context,
	w http.ResponseWriter,
	r *http.Request,
	team, id, run string,
	gate model.ApprovalGate,
	name, ext string,
	limit int64,
) {
	service := s.fileStorage
	if service == nil {
		writeError(w, 503, errors.New("workflow storage unavailable"))
		return
	}
	state, _, err := service.repo.Module("secrets").ReadOwned(ctx)
	if err != nil {
		writeError(w, 503, errors.New("workflow storage unavailable"))
		return
	}
	record, ok := state.ResolveStorage(team, gate.Upload.ConnectionID)
	if !ok || !record.Connection.Writable {
		writeError(
			w,
			409,
			errors.New("the approval node’s upload destination is unavailable or read-only"),
		)
		return
	}
	conn, err := record.Connection.ForRun(run)
	if err != nil || conn.AuthorizeIdentity(team) != nil {
		writeError(w, 503, errors.New("review upload storage is unavailable for this team"))
		return
	}
	var secret string
	if conn.Secret != "" {
		if service.vault == nil {
			writeError(w, 503, errors.New("storage credentials unavailable"))
			return
		}
		secret, err = service.vault.Resolve(ctx, team, conn.Secret)
		if err != nil {
			writeError(w, 503, errors.New("storage credentials unavailable"))
			return
		}
	}
	fileLimit, err := filenode.DeploymentLimit(config.Value("RUNLOOM_FILE_MAX_SIZE_MB"))
	if err != nil {
		writeError(w, 503, errors.New("invalid deployment file limit"))
		return
	}
	limit = min(limit, fileLimit)
	if r.ContentLength > limit {
		writeError(w, 413, errUploadSize)
		return
	}
	tmp, err := os.CreateTemp("", "review-upload-*")
	if err != nil {
		writeError(w, 503, errors.New("upload staging unavailable"))
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(r.Body, limit+1))
	if err != nil {
		writeError(w, 400, errors.New("could not receive the complete file"))
		return
	}
	if size == 0 || size > limit {
		writeError(w, 413, errUploadSize)
		return
	}
	slot := reviewSlot(id, run, gate.TaskID, gate.Group, gate.ClaimedBy, gate.ClaimUntil)
	filename := uuid.NewSHA1(uuid.NameSpaceURL, []byte(slot)).String() + ext
	file := model.ReviewFile{
		ConnectionID: conn.ID,
		Name:         name,
		Path:         path.Join(gate.Upload.Folder, filename),
		Size:         size,
		SHA256:       hex.EncodeToString(hash.Sum(nil)),
	}
	cmd := model.ReviewCommand{
		Operation:       "reserve-upload",
		Group:           gate.Group,
		TaskID:          gate.TaskID,
		Actor:           gate.ClaimedBy,
		Lease:           gate.ClaimUntil,
		File:            &file,
		StorageLocation: conn.Location(),
	}
	reserved, err := s.reviewFileUpdate(ctx, id, run, cmd)
	if err != nil {
		writeTemporalError(w, err)
		return
	}
	if !reserved.Applied {
		writeError(
			w,
			409,
			errors.New("claim expired or a different file is reserved for this claim"),
		)
		return
	}
	if !reserved.FileReady {
		op := filenode.Operation{
			Action:            "write",
			ConnectionID:      conn.ID,
			Path:              file.Path,
			AllowedExtensions: []string{ext},
		}
		if err := filenode.Upload(
			ctx,
			conn,
			team,
			secret,
			service.root,
			op,
			limit,
			tmp,
		); err != nil {
			writeError(
				w,
				503,
				errors.New("could not write to the approval node’s storage connection"),
			)
			return
		}
		cmd.Operation = "finish-upload"
		finished, err := s.reviewFileUpdate(ctx, id, run, cmd)
		if err != nil {
			writeTemporalError(w, err)
			return
		}
		if !finished.FileReady {
			writeError(w, 409, errors.New("the claim expired before the upload completed"))
			return
		}
	}
	writeJSON(w, 200, map[string]any{"file": file, "lease": gate.ClaimUntil})
}

func (s *Server) reviewFileUpdate(
	ctx context.Context,
	id, run string,
	cmd model.ReviewCommand,
) (model.ReviewResult, error) {
	var result model.ReviewResult
	h, err := s.temporal.UpdateWorkflow(
		ctx,
		client.UpdateWorkflowOptions{
			WorkflowID:   id,
			RunID:        run,
			UpdateName:   "review-task",
			Args:         []any{cmd},
			WaitForStage: client.WorkflowUpdateStageCompleted,
		},
	)
	if err == nil {
		err = h.Get(ctx, &result)
	}
	return result, err
}
