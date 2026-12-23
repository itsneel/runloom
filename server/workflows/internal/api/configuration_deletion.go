package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

// Hold the team reservation until the caller has finished deleting the value.
// Workflow saves, restores, Lumi edits and publishes use the same lease store.
func (s *Server) guardConfigurationDelete(
	w http.ResponseWriter,
	r *http.Request,
	kind, name string,
	uses func(model.Definition, string) bool,
) (func(), bool) {
	finish, err := s.modules.Projects.BeginConfigurationDelete(r.Context())
	if err != nil {
		if errors.Is(err, store.ErrConfigurationBusy) {
			writeError(w, http.StatusConflict, err)
		} else {
			writeError(w, http.StatusServiceUnavailable, err)
		}
		return nil, false
	}
	release := func() {
		if err := finish(); err != nil {
			log.Print(
				"configuration deletion reservation cleanup failed; operator inspection required",
			)
		}
	}
	if kind == "secret" {
		_, auth, e := s.modules.Projects.EnvironmentSettings(r.Context())
		if e != nil {
			release()
			writeStoreError(w, e)
			return nil, false
		}
		for variable, ref := range auth {
			if ref.Secret == name {
				release()
				writeError(w, 409, fmt.Errorf("referenced by variable %s", variable))
				return nil, false
			}
		}
	}
	if (kind == "secret" || kind == "variable") && s.modules.HookStorage != nil {
		targets, _, e := webhooks.Targets(r.Context(), s.modules)
		if e != nil {
			release()
			writeStoreError(w, e)
			return nil, false
		}
		for _, t := range targets {
			if t.Uses(kind, name) {
				release()
				writeError(w, 409, fmt.Errorf("referenced by webhook %s", t.Name))
				return nil, false
			}
		}
	}
	inUse := errors.New("configuration in use")
	var ref model.Definition
	err = s.modules.Catalog.VisitDefinitions(r.Context(), func(d model.Definition) error {
		if uses(d, name) {
			ref = d
			return inUse
		}
		return nil
	})
	if err == nil {
		return release, true
	}
	release()
	if errors.Is(err, inUse) {
		version := "draft"
		if ref.Version > 0 {
			version = fmt.Sprintf("published version %d", ref.Version)
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"detail": fmt.Sprintf(
				"Cannot delete %s %q. Workflow %q uses it in its %s.",
				kind,
				name,
				ref.ID,
				version,
			),
			"workflow_id": ref.ID,
			"version":     ref.Version,
		})
	} else {
		writeError(w, http.StatusServiceUnavailable, err)
	}
	return nil, false
}
