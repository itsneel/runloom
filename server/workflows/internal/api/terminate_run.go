package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.temporal.io/api/serviceerror"

	"github.com/itsneel/runloom/workflows/internal/store"
)

func (s *Server) terminateRun(w http.ResponseWriter, r *http.Request) {
	role, _ := r.Context().Value(teamRoleKey{}).(string)
	if role != "editor" && role != "admin" {
		writeError(
			w,
			http.StatusForbidden,
			fmt.Errorf("terminating a run requires team editor or admin access"),
		)
		return
	}
	var body struct {
		RunID  string `json:"temporal_run_id"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.RunID == "" || body.Reason == "" || utf8.RuneCountInString(body.Reason) > 500 {
		writeError(
			w,
			http.StatusUnprocessableEntity,
			fmt.Errorf("provide the Temporal run ID and a reason of 1 to 500 characters"),
		)
		return
	}
	id := r.PathValue("id")
	run, err := s.modules.Runs.GetRun(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if run.TemporalStatus != "running" || run.TemporalRunID != body.RunID {
		writeError(
			w,
			http.StatusConflict,
			fmt.Errorf("this run is no longer open or the execution has changed"),
		)
		return
	}
	actor := requestActor(r, "studio-user")
	if err := s.temporal.TerminateWorkflow(
		r.Context(),
		id,
		body.RunID,
		body.Reason,
		actor,
	); err != nil {
		var closed *serviceerror.NotFound
		if errors.As(err, &closed) {
			writeError(w, http.StatusConflict, fmt.Errorf("this execution is no longer open"))
			return
		}
		writeTemporalError(w, err)
		return
	}
	// The background reconciler also observes the close if this request disconnects.
	_, _ = s.modules.Runs.ObserveRun(r.Context(), id, "terminated", nil, time.Now().UTC())
	_, err = s.modules.Audits.AppendAudit(store.AuditEvent{
		WorkflowID:   id,
		DefinitionID: run.DefinitionID,
		EventType:    "workflow.terminated",
		Actor:        actor,
		Payload:      map[string]any{"reason": body.Reason, "temporal_run_id": body.RunID},
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("termination audit unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"terminated": true})
}
