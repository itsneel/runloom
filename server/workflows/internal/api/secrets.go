package api

import (
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/definition"
)

func (g *Gateway) secrets(w http.ResponseWriter, r *http.Request) {
	u := principal(r)
	org, team := r.PathValue("org"), r.PathValue("team")
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	actualOrg, role := access.ConfigurationRole(r.Context(), s, team, u.ID)
	canWrite := role == "admin" || (role == "editor" && r.Method == http.MethodPut)
	if org != actualOrg || role == "" || (r.Method != http.MethodGet && !canWrite) {
		accessError(w, access.ErrForbidden)
		return
	}
	if r.Method == "GET" {
		items := []map[string]string{}
		for _, secret := range s.Secrets {
			if secret.TeamID == team {
				items = append(
					items,
					map[string]string{"name": secret.Name, "updated_at": secret.UpdatedAt},
				)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["name"] < items[j]["name"] })
		usage, err := teamCredentialUsage("RUNLOOM_MAX_SECRETS_PER_TEAM", len(items))
		if err != nil {
			accessError(w, err)
			return
		}
		writeJSON(
			w,
			200,
			map[string]any{"configured": g.Secrets != nil, "items": items, "usage": usage},
		)
		return
	}
	if r.Method == "DELETE" {
		name := r.PathValue("name")
		if _, ok := s.Secrets[team+"/"+name]; !ok {
			accessError(w, access.ErrNotFound)
			return
		}
		tenant, openErr := g.tenant(r.Context(), team)
		if openErr != nil {
			writeError(w, http.StatusServiceUnavailable, openErr)
			return
		}
		release, ok := tenant.server.guardConfigurationDelete(
			w,
			r,
			"secret",
			name,
			definition.UsesSecret,
		)
		if !ok {
			return
		}
		defer release()
		err = g.Directory.UpdateModule(r.Context(), "secrets", func(s *access.State) error {
			actualOrg, role := access.ConfigurationRole(r.Context(), *s, team, u.ID)
			if actualOrg != org || role != "admin" {
				return access.ErrForbidden
			}
			key := team + "/" + r.PathValue("name")
			if _, exists := s.Secrets[key]; !exists {
				return access.ErrNotFound
			}
			for _, conn := range s.StorageConnections {
				if conn.TeamID == team && conn.Connection.Secret == name {
					return fmt.Errorf("secret used by storage connection %s", conn.Connection.ID)
				}
			}
			delete(s.Secrets, key)
			s.Events = append(
				s.Events,
				access.Event{
					OrgID:     org,
					Actor:     u.ID,
					Action:    "secret.deleted",
					Target:    key,
					CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
				},
			)
			return nil
		})
	} else {
		if g.Secrets == nil {
			writeError(
				w,
				503,
				fmt.Errorf("workflow secrets require RUNLOOM_SECRETS_KEY_FILE on API and worker"),
			)
			return
		}
		var body struct {
			Value string `json:"value"`
		}
		if decodeJSON(w, r, &body) != nil {
			writeError(w, 400, fmt.Errorf("invalid secret request"))
			return
		}
		err = g.Secrets.Put(r.Context(), u, org, team, r.PathValue("name"), body.Value)
	}
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}
