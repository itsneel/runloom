package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/configaccess"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

func (g *Gateway) connections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := principal(r)
	org, team, id := r.PathValue("org"), r.PathValue("team"), r.PathValue("connection")
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	actual, role := access.ConfigurationRole(r.Context(), s, team, u.ID)
	if actual != org || role == "" {
		accessError(w, access.ErrForbidden)
		return
	}
	if role != "admin" &&
		(r.Method == http.MethodDelete || (r.Method == http.MethodPut && role != "editor")) {
		accessError(w, access.ErrForbidden)
		return
	}
	if r.Method == "GET" && id == "" {
		items := []dbnode.Connection{}
		slackCount := 0
		for _, item := range s.Connections {
			if item.TeamID == team {
				items = append(items, item.Connection.Public())
				if item.Connection.Provider == "slack" {
					slackCount++
				}
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		databases, err := teamCredentialUsage(
			"RUNLOOM_MAX_DATABASE_CONNECTIONS_PER_TEAM",
			len(items)-slackCount,
		)
		if err != nil {
			accessError(w, err)
			return
		}
		slack, err := teamCredentialUsage("RUNLOOM_MAX_SLACK_CONNECTIONS_PER_TEAM", slackCount)
		if err != nil {
			accessError(w, err)
			return
		}
		writeJSON(
			w,
			200,
			map[string]any{
				"configured": g.Secrets != nil,
				"items":      items,
				"usage":      map[string]credentialUsage{"databases": databases, "slack": slack},
			},
		)
		return
	}
	if g.Secrets == nil {
		writeError(w, 503, fmt.Errorf("connection vault is not configured"))
		return
	}
	switch r.Method {
	case "PUT":
		var c dbnode.Connection
		if decodeJSON(w, r, &c) != nil {
			writeError(w, 400, fmt.Errorf("invalid connection settings"))
			return
		}
		c.ID = id
		if c.Provider != "slack" && c.Provider != "oauth2" {
			if err := dbnode.Configured().Network.Check(c.Host, c.Port, c.TLS); err != nil {
				writeError(w, 400, err)
				return
			}
		}
		err = g.Secrets.PutConnection(r.Context(), u, org, team, c)
	case "DELETE":
		err = g.Directory.UpdateModule(r.Context(), "secrets", func(s *access.State) error {
			actual, role := access.ConfigurationRole(r.Context(), *s, team, u.ID)
			if actual != org || role != "admin" {
				return access.ErrForbidden
			}
			key := team + "/" + id
			if _, ok := s.Connections[key]; !ok {
				return access.ErrNotFound
			}
			if grant, ok := configaccess.Current(
				r.Context(),
			); ok && grant.Machine &&
				s.Connections[key].Connection.OAuth != nil {
				return access.ErrForbidden
			}
			if len(s.Connections[key].Documents) > 0 {
				return &access.ValidationError{
					Message: "remove knowledge documents before deleting this connection",
				}
			}
			delete(s.Connections, key)
			s.Events = append(
				s.Events,
				access.Event{
					OrgID:     org,
					Actor:     u.ID,
					Action:    "connection.deleted",
					Target:    key,
					CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
				},
			)
			return nil
		})
	default:
		if role != "admin" && role != "editor" {
			accessError(w, access.ErrForbidden)
			return
		}
		stored, ok := s.Connections[team+"/"+id]
		if !ok || stored.TeamID != team {
			writeError(w, 404, fmt.Errorf("connection is unavailable"))
			return
		}
		if stored.Connection.OAuth != nil {
			g.oauthAction(w, r, stored.Connection, role)
			return
		}
		if r.Method == "POST" && stored.Connection.Vector() && r.PathValue("action") != "test" {
			g.knowledge(w, r, stored, role)
			return
		}
		if stored.Connection.Provider == "slack" {
			if r.Method != "POST" || r.PathValue("action") != "test" {
				writeError(w, 400, fmt.Errorf("select a database connection for schema discovery"))
				return
			}
			if !stored.Connection.Enabled {
				writeError(w, 400, fmt.Errorf("connection is disabled"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			caller := activities.HTTP{
				SlackConnections: activities.SlackCredentials{Vault: g.Secrets},
			}
			err = caller.TestSlack(ctx, team, id)
			break
		}
		var c dbnode.Connection
		c, err = g.Secrets.ResolveConnection(r.Context(), team, id)
		if err != nil {
			writeError(w, 404, fmt.Errorf("connection is unavailable"))
			return
		}
		if c.Vector() {
			if r.Method != "POST" || r.PathValue("action") != "test" {
				http.NotFound(w, r)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			err = dbnode.Configured().TestVector(ctx, c)
		} else if r.PathValue("action") == "test" && r.Method == "POST" {
			err = dbnode.Configured().Test(r.Context(), c)
		} else if r.Method == "GET" {
			var tables []dbnode.Table
			tables, err = dbnode.Configured().Discover(r.Context(), c)
			if err == nil {
				writeJSON(w, 200, map[string]any{"tables": tables})
				return
			}
		} else {
			http.NotFound(w, r)
			return
		}
	}
	if err != nil {
		if r.Method == "PUT" || r.Method == "DELETE" {
			accessError(w, err)
		} else {
			writeError(w, 400, err)
		}
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
