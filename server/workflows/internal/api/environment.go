package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type teamRoleKey struct{}

func (s *Server) environment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodGet {
		values, auth, err := s.modules.Projects.EnvironmentSettings(ctx)
		if err != nil {
			writeError(w, 500, err)
			return
		}
		if r.URL.Query().Get("include_private_access") == "true" {
			hosts := map[string]string{}
			for name, value := range values {
				if privatehttp.Protected(value) {
					hosts[name] = privatehttp.Host(value)
				}
			}
			data := map[string]any{"$version": 1, "values": values, "private_http_hosts": hosts}
			if ctx.Value(teamRoleKey{}) == "admin" {
				data["private_auth"] = auth
			}
			writeJSON(w, 200, data)
		} else {
			writeJSON(w, 200, values)
		}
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
		release, ok := s.guardConfigurationDelete(
			w,
			r,
			"variable",
			name,
			definition.UsesEnvironmentVariable,
		)
		if !ok {
			return
		}
		defer release()
		err = s.modules.Projects.DeleteEnvironmentVariable(ctx, name)
	} else {
		var body struct {
			Auth  *privatehttp.Credential `json:"private_auth,omitempty"`
			Value json.RawMessage         `json:"value"`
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
		switch {
		case privatehttp.Protected(value):
			if role != "admin" {
				writeError(w, 403, errors.New("team admin access required for private URLs"))
				return
			}
			if body.Auth == nil || !body.Auth.Valid() {
				writeError(
					w,
					422,
					errors.New("a private URL requires a bearer token or API key secret"),
				)
				return
			}
			release, e := s.modules.Projects.BeginConfigurationDelete(ctx)
			if e != nil {
				writeStoreError(w, e)
				return
			}
			defer func() {
				if release() != nil {
					log.Print("failed to release private URL configuration reservation")
				}
			}()
			if s.fileStorage == nil || s.fileStorage.vault == nil {
				writeError(w, 503, errors.New("team secrets unavailable"))
				return
			}
			team := r.Header.Get("X-Runloom-Team")
			secret, e := s.fileStorage.vault.Resolve(ctx, team, body.Auth.Secret)
			if e != nil || !privatehttp.ValidToken(secret) {
				writeError(
					w,
					422,
					errors.New("select an available team secret without surrounding whitespace"),
				)
				return
			}
			err = s.modules.Projects.SetEnvironmentCredential(ctx, name, value, *body.Auth)
		case body.Auth != nil:
			writeError(
				w,
				422,
				errors.New("this URL is public-only and cannot use private authentication"),
			)
			return
		default:
			err = s.modules.Projects.SetEnvironmentVariable(ctx, name, value, role == "admin")
		}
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
		s.audit(
			store.AuditEvent{
				EventType: event,
				Actor:     requestActor(r, "studio-user"),
				Payload:   map[string]string{"name": name},
			},
		)
		writeJSON(w, 200, map[string]string{"name": name})
	}
}

// Report the policy for a single origin without exposing the installation host list.
func (s *Server) checkPrivateURL(w http.ResponseWriter, r *http.Request) {
	role := r.Context().Value(teamRoleKey{})
	if role != "admin" && role != "editor" {
		writeError(w, 403, errors.New("team editor access required"))
		return
	}
	var input struct {
		URL string `json:"url"`
	}
	if decodeJSON(w, r, &input) != nil {
		writeError(w, 400, errors.New("provide a URL"))
		return
	}
	var value any = input.URL
	if name := definition.HTTPBaseVariable(input.URL); name != "" {
		env, err := s.modules.Projects.Environment(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		value = env[name]
	}
	writeJSON(w, 200, map[string]bool{"requires_auth": privatehttp.Protected(value)})
}
