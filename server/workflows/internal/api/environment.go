package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/example/runloom/workflows/internal/definition"
	"github.com/example/runloom/workflows/internal/store"
)

type teamRoleKey struct{}

func (s *Server) environment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodGet {
		values, err := s.modules.Projects.Environment(ctx)
		if err != nil {
			writeError(w, 500, err)
			return
		}
		writeJSON(w, 200, values)
		return
	}
	role := ctx.Value(teamRoleKey{})
	if role != "admin" && !(role == "editor" && r.Method == http.MethodPut) {
		writeError(w, 403, fmt.Errorf("team admin access required"))
		return
	}
	name := r.PathValue("name")
	var err error
	event := "environment.saved"
	if r.Method == http.MethodDelete {
		event = "environment.deleted"
		values, readErr := s.modules.Projects.Environment(ctx)
		if readErr != nil {
			writeError(w, http.StatusServiceUnavailable, readErr)
			return
		}
		if _, ok := values[name]; !ok {
			writeError(w, http.StatusNotFound, store.ErrNotFound)
			return
		}
		release, ok := s.guardConfigurationDelete(w, r, "variable", name, definition.UsesEnvironmentVariable)
		if !ok {
			return
		}
		defer release()
		err = s.modules.Projects.DeleteEnvironmentVariable(ctx, name)
	} else {
		var body struct {
			Value json.RawMessage `json:"value"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			writeError(w, 400, err)
			return
		}
		var value any
		if len(body.Value) == 0 || json.Unmarshal(body.Value, &value) != nil {
			writeError(w, 400, fmt.Errorf("a JSON value is required"))
			return
		}
		err = s.modules.Projects.SetEnvironmentVariable(ctx, name, value, role == "admin")
	}
	switch {
	case errors.Is(err, store.ErrEnvironmentExists):
		writeError(w, http.StatusForbidden, err)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, 404, err)
	case errors.Is(err, store.ErrEnvironmentName), errors.Is(err, store.ErrEnvironmentLimit):
		writeError(w, 422, err)
	case err != nil:
		writeError(w, 500, err)
	default:
		s.audit(store.AuditEvent{EventType: event, Actor: requestActor(r, "studio-user"), Payload: map[string]string{"name": name}})
		writeJSON(w, 200, map[string]string{"name": name})
	}
}
