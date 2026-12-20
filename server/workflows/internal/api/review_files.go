package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func (s *Server) reviewMount(team string) string {
	root := s.reviewUploadsRoot
	if root == "" {
		root = "/var/run/runloom-review"
	}
	return filepath.Join(root, team)
}

func reviewSlot(workflow, run, task, group, actor, lease string) string {
	return "review-" + hashValue([]string{workflow, run, task, group, actor, lease})
}

func readReviewReceipt(root, slot string) (model.ReviewFile, error) {
	var receipt model.ReviewFile
	raw, err := os.ReadFile(filepath.Join(root, slot, "receipt.json"))
	if err != nil {
		return receipt, err
	}
	err = json.Unmarshal(raw, &receipt)
	return receipt, err
}

var (
	errUploadSize     = errors.New("file is empty or exceeds the size limit")
	errExistingUpload = errors.New("a different file was already uploaded for this claim")
)

// Publish the bytes and receipt together. Concurrent uploads cannot replace a nonempty slot.
func storeReviewUpload(
	root, slot, name, extension string,
	limit int64,
	body io.Reader,
) (model.ReviewFile, error) {
	var result model.ReviewFile
	temp, err := os.MkdirTemp(root, ".upload-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)
	basename := uuid.NewString() + extension
	f, err := os.OpenFile(filepath.Join(temp, basename), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return result, err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, limit+1))
	if err == nil && size > 0 && size <= limit {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return result, err
	}
	if closeErr != nil {
		return result, closeErr
	}
	if size == 0 || size > limit {
		return result, errUploadSize
	}
	result = model.ReviewFile{
		Name:   name,
		Size:   size,
		SHA256: hex.EncodeToString(hash.Sum(nil)),
		Path:   slot + "/" + basename,
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if err = os.WriteFile(filepath.Join(temp, "receipt.json"), raw, 0o600); err != nil {
		return result, err
	}
	if err = os.Rename(temp, filepath.Join(root, slot)); err == nil {
		return result, nil
	}
	existing, readErr := readReviewReceipt(root, slot)
	if readErr != nil {
		return result, err
	}
	if existing.Name != result.Name || existing.Size != result.Size ||
		existing.SHA256 != result.SHA256 {
		return result, errExistingUpload
	}
	return existing, nil
}

func (s *Server) uploadReviewFile(
	ctx context.Context,
	w http.ResponseWriter,
	r *http.Request,
	team, actor, group string,
) {
	q := r.URL.Query()
	id, run, task := q.Get("workflow"), q.Get("run"), q.Get("task")
	_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	name := params["filename"]
	if name == "" || len(name) > 200 || strings.ContainsAny(name, "/\\") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		id == "" ||
		run == "" ||
		task == "" {
		writeError(w, 422, fmt.Errorf("invalid file or review identity"))
		return
	}
	row, err := s.modules.Runs.GetRun(id)
	if err != nil || row.TemporalRunID != run {
		writeError(w, 404, fmt.Errorf("review unavailable"))
		return
	}
	snapshot, err := s.temporal.QueryWorkflow(ctx, id, run, "status")
	if err != nil {
		writeTemporalError(w, err)
		return
	}
	var state model.RunState
	if snapshot.Get(&state) != nil {
		writeError(w, 503, fmt.Errorf("review unavailable"))
		return
	}
	gate := state.WaitingApprovals[task]
	until, _ := time.Parse(time.RFC3339Nano, gate.ClaimUntil)
	expires, _ := time.Parse(time.RFC3339Nano, gate.ExpiresAt)
	now := time.Now()
	if !expires.IsZero() && !now.Before(expires) || gate.TaskID != task || gate.Group != group ||
		gate.ClaimedBy != actor ||
		!now.Before(until) ||
		gate.Upload == nil {
		writeError(w, 409, fmt.Errorf("claim the active file review before uploading"))
		return
	}
	ext := gate.Upload.Extension(name)
	if ext == "" {
		writeError(w, 422, fmt.Errorf("file extension is not allowed for this task"))
		return
	}
	limit := int64(100000000)
	if raw := config.Value("RUNLOOM_REVIEW_UPLOAD_MAX_MB"); raw != "" {
		mb, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || mb < 1 || mb > 2000 {
			writeError(w, 503, fmt.Errorf("invalid review upload limit"))
			return
		}
		limit = mb * 1000000
	}
	if gate.Upload.MaxBytes > 0 && gate.Upload.MaxBytes < limit {
		limit = gate.Upload.MaxBytes
	}
	if r.ContentLength > limit {
		writeError(w, 413, errUploadSize)
		return
	}
	if gate.Upload.ConnectionID != "" {
		s.uploadToReviewConnection(ctx, w, r, team, id, run, gate, name, ext, limit)
		return
	}
	root := s.reviewMount(team)
	slot := reviewSlot(id, run, task, group, actor, gate.ClaimUntil)
	if _, err := readReviewReceipt(root, slot); errors.Is(err, os.ErrNotExist) {
		parsed, err := uuid.Parse(run)
		if err != nil || parsed.String() != run {
			writeError(w, 422, fmt.Errorf("invalid run ID"))
			return
		}
		if err = os.Mkdir(
			filepath.Join(root, run),
			0o700,
		); err != nil &&
			!errors.Is(err, os.ErrExist) {
			writeError(w, 503, fmt.Errorf("review upload storage unavailable for this team"))
			return
		}
		slot = filepath.Join(run, slot)
	}
	receipt, err := storeReviewUpload(root, slot, name, ext, limit, r.Body)
	switch {
	case errors.Is(err, errUploadSize):
		writeError(w, 413, err)
	case errors.Is(err, errExistingUpload):
		writeError(w, 409, err)
	case err != nil:
		writeError(w, 503, fmt.Errorf("review upload storage unavailable for this team"))
	default:
		writeJSON(w, 200, map[string]any{"file": receipt, "lease": gate.ClaimUntil})
	}
}
