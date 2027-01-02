package api

import (
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/mcpaccess"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
)

const accessPath = "/api/v1/studio/mcp/access/"

func (g *Gateway) mcpTeam(
	w http.ResponseWriter,
	r *http.Request,
) (team, org, role string, ok bool) {
	team = r.Header.Get("X-Runloom-Team")
	state, _, err := g.Directory.Repo.Module("identity").ReadOwned(r.Context())
	if err != nil {
		accessError(w, err)
		return team, org, role, ok
	}
	org, role = access.TeamRole(state, team, principal(r).ID)
	if role != "admin" && role != "editor" {
		accessError(w, access.ErrForbidden)
		return team, org, role, ok
	}
	return team, org, role, true
}

func (g *Gateway) mcpStatus(w http.ResponseWriter, r *http.Request) {
	team, _, role, ok := g.mcpTeam(w, r)
	if !ok {
		return
	}
	s, err := g.Directory.MCPState(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	user := principal(r).ID
	items := []mcpaccess.Connection{}
	events := []access.Event{}
	for _, c := range s.MCPConnections {
		if c.Team == team && (c.User == user || role == "admin" && c.Client != "") {
			items = append(items, c)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	for i := len(s.Events) - 1; i >= 0 && len(events) < 200; i-- {
		e := s.Events[i]
		if e.TeamID == team && (e.Actor == user || role == "admin") {
			events = append(events, e)
		}
	}
	permissions := []string{}
	for _, p := range mcpaccess.Permissions {
		if mcpaccess.Allowed(role, p) {
			permissions = append(permissions, p)
		}
	}
	writeJSON(
		w,
		200,
		map[string]any{
			"enabled":     s.MCPEnabled[team+"/"+user],
			"connections": items,
			"permissions": permissions,
			"events":      events,
		},
	)
}

func (g *Gateway) mcpEnable(w http.ResponseWriter, r *http.Request) {
	team, org, _, ok := g.mcpTeam(w, r)
	if !ok {
		return
	}
	var b struct {
		Enabled *bool `json:"enabled"`
	}
	if decodeJSON(w, r, &b) != nil || b.Enabled == nil {
		writeError(w, 400, &access.ValidationError{Message: "enabled is required"})
		return
	}
	if *b.Enabled && !g.requireStepUp(w, r, "mcp") {
		return
	}
	u := principal(r).ID
	err := g.Directory.ChangeMCP(r.Context(), func(s *access.State) error {
		key := team + "/" + u
		if s.MCPEnabled[key] == *b.Enabled {
			return nil
		}
		s.MCPEnabled[key] = *b.Enabled
		action := "enabled"
		if !*b.Enabled {
			action = "disabled"
			for id, c := range s.MCPConnections {
				if c.Team == team && c.User == u {
					delete(s.MCPConnections, id)
				}
			}
		}
		access.AppendMCPEvent(s, org, team, u, action, u)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, b)
}

func (g *Gateway) mcpCreate(w http.ResponseWriter, r *http.Request) {
	team, org, role, ok := g.mcpTeam(w, r)
	if !ok {
		return
	}
	if !g.requireStepUp(w, r, "mcp") {
		return
	}
	var b struct {
		Name, Project, Client string
		Permissions           []string
		Days                  int
	}
	if decodeJSON(w, r, &b) != nil || strings.TrimSpace(b.Name) == "" || len(b.Name) > 100 ||
		len(b.Project) > 128 ||
		b.Days < 1 ||
		b.Days > 365 ||
		len(b.Permissions) > len(mcpaccess.Permissions) {
		writeError(
			w,
			422,
			&access.ValidationError{
				Message: "provide a name, valid permissions and an expiry of 1–365 days",
			},
		)
		return
	}
	slices.Sort(b.Permissions)
	b.Permissions = slices.Compact(b.Permissions)
	if b.Permissions == nil {
		b.Permissions = []string{}
	}
	for _, p := range b.Permissions {
		if !mcpaccess.Allowed(role, p) {
			accessError(w, access.ErrForbidden)
			return
		}
	}
	user := principal(r).ID
	c := mcpaccess.Connection{
		ID:          uuid.NewString(),
		Name:        strings.TrimSpace(b.Name),
		Team:        team,
		User:        user,
		Project:     b.Project,
		Permissions: b.Permissions,
		Expires:     time.Now().UTC().Add(time.Duration(b.Days) * 24 * time.Hour),
	}
	token := ""
	if b.Client != "" {
		accounts, _, err := g.Directory.Repo.Module("consumers").ReadOwned(r.Context())
		if err != nil {
			accessError(w, err)
			return
		}
		a := accounts.ServiceAccounts[b.Client]
		if role != "admin" || a.Status != "active" || a.TeamID != team ||
			a.OrgID != org || !a.MCPOnly() ||
			b.Project == "" {
			accessError(w, access.ErrForbidden)
			return
		}
		c.Client, c.User, c.Dedicated = b.Client, "", true
	} else {
		token = mcpaccess.NewToken()
	}
	err := g.Directory.ChangeMCP(r.Context(), func(s *access.State) error {
		if c.Client == "" && !s.MCPEnabled[team+"/"+user] {
			return access.ErrForbidden
		}
		active := 0
		for _, existing := range s.MCPConnections {
			if existing.Team == c.Team && existing.User == c.User && existing.Client == c.Client &&
				existing.Expires.After(time.Now()) {
				active++
			}
		}
		if active >= 100 {
			return &access.ValidationError{Message: "up to 100 active connections per identity"}
		}
		s.MCPConnections[c.ID] = c
		if token != "" {
			s.MCPCredentials[mcpaccess.Hash(token)] = mcpaccess.Credential{
				Connection: c.ID,
				Expires:    c.Expires,
			}
		}
		access.AppendMCPEvent(s, org, team, user, "connection.created", c.ID)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"connection": c, "token": token})
}

func (g *Gateway) mcpRevoke(w http.ResponseWriter, r *http.Request) {
	team, org, role, ok := g.mcpTeam(w, r)
	if !ok {
		return
	}
	user := principal(r).ID
	err := g.Directory.ChangeMCP(r.Context(), func(s *access.State) error {
		id := r.PathValue("id")
		c, ok := s.MCPConnections[id]
		if !ok || c.Team != team || (c.User != user && !(role == "admin" && c.Client != "")) {
			return access.ErrNotFound
		}
		delete(s.MCPConnections, id)
		for k, t := range s.MCPCredentials {
			if t.Connection == id {
				delete(s.MCPCredentials, k)
			}
		}
		access.AppendMCPEvent(s, org, team, user, "connection.revoked", id)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	w.WriteHeader(204)
}

// Exchange a registered automation identity for a short-lived, MCP-only credential.
func (g *Gateway) exchangeMCP(w http.ResponseWriter, r *http.Request) {
	var b struct{ Connection string }
	token, err := runloomauth.Bearer(r)
	if err != nil || g.ConsumerVerifier == nil {
		writeError(w, 401, access.ErrForbidden)
		return
	}
	id, err := g.ConsumerVerifier.Verify(r.Context(), token)
	if err != nil || !consumer.IsMCPToken(id.Scopes) {
		writeError(w, 401, access.ErrForbidden)
		return
	}
	if decodeJSON(w, r, &b) != nil {
		writeError(w, 400, access.ErrForbidden)
		return
	}
	accounts, _, err := g.Directory.Repo.Module("consumers").Read(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	a := accounts.ServiceAccounts[id.ClientID]
	if a.Status != "active" || a.Subject != id.Subject || a.Generation != id.Generation ||
		!a.MCPOnly() {
		accessError(w, access.ErrForbidden)
		return
	}
	raw := mcpaccess.NewToken()
	expiry := time.Now().UTC().Add(5 * time.Minute)
	err = g.Directory.ChangeMCP(r.Context(), func(s *access.State) error {
		c, ok := s.MCPConnections[b.Connection]
		if !ok || c.Client != a.ClientID || c.Team != a.TeamID || !c.Expires.After(time.Now()) {
			return access.ErrForbidden
		}
		active := 0
		for _, key := range s.MCPCredentials {
			if key.Connection == c.ID {
				active++
			}
		}
		if active >= 100 {
			return &access.ValidationError{Message: "reuse a live MCP token or wait for expiry"}
		}
		s.MCPCredentials[mcpaccess.Hash(raw)] = mcpaccess.Credential{
			Connection: c.ID,
			Generation: a.Generation,
			Scopes:     id.Scopes,
			Expires:    expiry,
		}
		access.AppendMCPEvent(
			s,
			a.OrgID,
			a.TeamID,
			"service-account:"+a.ClientID,
			"token.issued",
			c.ID,
		)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(
		w,
		200,
		map[string]any{"access_token": raw, "token_type": "Bearer", "expires_in": 300},
	)
}
