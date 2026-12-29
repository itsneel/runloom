package access

import (
	"context"
	"strings"
	"time"

	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/mcpaccess"
)

// ResolveMCP rechecks the connection, current membership or account generation on every request.
func (d *Directory) ResolveMCP(ctx context.Context, token string) (mcpaccess.Identity, error) {
	var id mcpaccess.Identity
	if !strings.HasPrefix(token, "rlmcp_") || len(token) != 49 {
		return id, ErrForbidden
	}
	s, _, err := d.Repo.Module("mcp").ReadOwned(ctx)
	if err != nil {
		return id, err
	}
	key, ok := s.MCPCredentials[mcpaccess.Hash(token)]
	c, found := s.MCPConnections[key.Connection]
	now := time.Now()
	if !ok || !found || !key.Expires.After(now) || !c.Expires.After(now) {
		return id, ErrForbidden
	}
	var state State
	if c.Client != "" {
		state, _, err = d.Repo.Module("consumers").Read(ctx)
	} else {
		state, _, err = d.Repo.Module("identity").ReadOwned(ctx)
	}
	if err != nil {
		return id, err
	}
	id.Connection = c
	if c.Client != "" {
		a := state.ServiceAccounts[c.Client]
		if a.Status != "active" || a.Generation != key.Generation || a.TeamID != c.Team ||
			!a.MCPOnly() || !consumer.IsMCPToken(key.Scopes) {
			return id, ErrForbidden
		}
		id.Org, id.Role, id.Actor, id.Generation, id.Scopes = a.OrgID, "admin", "service-account:"+
			a.ClientID, a.Generation, key.Scopes
	} else {
		if !s.MCPEnabled[c.Team+"/"+c.User] {
			return id, ErrForbidden
		}
		id.Org, id.Role = TeamRole(state, c.Team, c.User)
		id.Actor = c.User
		if id.Role != "admin" && id.Role != "editor" {
			return id, ErrForbidden
		}
	}
	return id, nil
}

func (d *Directory) ChangeMCP(ctx context.Context, change func(*State) error) error {
	return d.UpdateModule(ctx, "mcp", func(s *State) error {
		if s.MCPEnabled == nil {
			s.MCPEnabled = map[string]bool{}
		}
		if s.MCPConnections == nil {
			s.MCPConnections = map[string]mcpaccess.Connection{}
		}
		if s.MCPCredentials == nil {
			s.MCPCredentials = map[string]mcpaccess.Credential{}
		}
		now := time.Now()
		for id, c := range s.MCPConnections {
			if !c.Expires.After(now) {
				delete(s.MCPConnections, id)
			}
		}
		for hash, key := range s.MCPCredentials {
			if _, ok := s.MCPConnections[key.Connection]; !ok || !key.Expires.After(now) {
				delete(s.MCPCredentials, hash)
			}
		}
		return change(s)
	})
}

func AppendMCPEvent(s *State, org, team, actor, action, target string) {
	s.Events = append(
		s.Events,
		Event{
			OrgID:     org,
			TeamID:    team,
			Actor:     actor,
			Action:    "mcp." + action,
			Target:    target,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	)
}

func (d *Directory) MCPState(ctx context.Context) (State, error) {
	s, _, err := d.Repo.Module("mcp").ReadOwned(ctx)
	return s, err
}
