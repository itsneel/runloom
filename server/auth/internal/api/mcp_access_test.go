package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/mcpaccess"
)

func mcpControl(
	t *testing.T,
	g *Gateway,
	user, team, method, path, body string,
	status int,
) []byte {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+user)
	r.Header.Set("X-Runloom-Team", team)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	require.Equal(t, status, w.Code, w.Body.String())
	return w.Body.Bytes()
}

func TestMCPPersonalTokenLifecycle(t *testing.T) {
	g := membershipGateway(t)
	call := func(user, method, path, body string, status int) []byte {
		t.Helper()
		return mcpControl(t, g, user, "team", method, accessPath+path, body, status)
	}
	const payload = `{"name":"Laptop","permissions":["drafts:write"],"days":7}`
	call("viewer", "GET", "status", "", 403)
	call("editor", "POST", "connections", payload, 403)
	call("editor", "PUT", "enabled", `{"enabled":true}`, 200)
	call(
		"editor",
		"POST",
		"connections",
		`{"name":"Bad scope","days":1,"permissions":["secrets:delete"]}`,
		403,
	)
	var c struct {
		Connection mcpaccess.Connection
		Token      string
	}
	require.NoError(t, json.Unmarshal(call("editor", "POST", "connections", payload, 201), &c))
	require.Len(t, c.Token, 49)
	me, err := g.Directory.ResolveMCP(t.Context(), c.Token)
	require.NoError(t, err)
	require.Equal(t, "editor", me.Actor)
	require.NotContains(t, string(call("editor", "GET", "status", "", 200)), c.Token)
	call("team-admin", "DELETE", "connections/"+c.Connection.ID, "", 404)
	state, err := g.Directory.MCPState(t.Context())
	require.NoError(t, err)
	require.Contains(t, state.MCPCredentials, mcpaccess.Hash(c.Token))
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NotContains(t, string(raw), c.Token)
	call("editor", "PUT", "enabled", `{"enabled":false}`, 200)
	_, err = g.Directory.ResolveMCP(t.Context(), c.Token)
	require.ErrorIs(t, err, access.ErrForbidden)
	call("editor", "PUT", "enabled", `{"enabled":true}`, 200)
	_, err = g.Directory.ResolveMCP(t.Context(), c.Token)
	require.ErrorIs(t, err, access.ErrForbidden)
}

type mcpMachineVerifier struct{ id consumer.Identity }

func (v mcpMachineVerifier) Verify(context.Context, string) (consumer.Identity, error) {
	return v.id, nil
}

func TestMCPMachineExchangeAndRotation(t *testing.T) {
	g := membershipGateway(t)
	a := consumer.Account{
		ClientID:   "machine",
		Generation: "one",
		Subject:    "subject",
		OrgID:      "org",
		TeamID:     "team",
		Status:     "active",
		Policy:     consumer.Policy{Scopes: []string{"mcp:access"}},
	}
	require.NoError(
		t,
		g.Directory.UpdateModule(
			t.Context(),
			"consumers",
			func(s *access.State) error { s.ServiceAccounts[a.ClientID] = a; return nil },
		),
	)
	g.ConsumerVerifier = mcpMachineVerifier{
		consumer.Identity{
			ClientID:   a.ClientID,
			Subject:    a.Subject,
			Generation: a.Generation,
			Scopes:     a.Scopes,
		},
	}
	body := `{"name":"Build","client":"machine","permissions":["drafts:write"],` +
		`"project":"default","days":1}`
	mcpControl(t, g, "editor", "team", "POST", accessPath+"connections", body, 403)
	var c struct {
		Connection mcpaccess.Connection
		Token      string
	}
	require.NoError(
		t,
		json.Unmarshal(
			mcpControl(t, g, "team-admin", "team", "POST", accessPath+"connections", body, 201),
			&c,
		),
	)
	require.Empty(t, c.Token)
	original := g.ConsumerVerifier
	for _, scopes := range [][]string{{"runs:read"}, {"mcp:access", "runs:read"}} {
		g.ConsumerVerifier = mcpMachineVerifier{consumer.Identity{
			ClientID: a.ClientID, Subject: a.Subject, Generation: a.Generation, Scopes: scopes,
		}}
		mcpControl(t, g, "oauth", "", "POST", "/api/v1/mcp/token",
			`{"connection":"`+c.Connection.ID+`"}`, 401)
	}
	g.ConsumerVerifier = original
	setOwner := func(org string) {
		t.Helper()
		require.NoError(
			t,
			g.Directory.UpdateModule(t.Context(), "consumers", func(s *access.State) error {
				account := a
				account.OrgID = org
				s.ServiceAccounts[a.ClientID] = account
				return nil
			}),
		)
	}
	setOwner("other")
	mcpControl(t, g, "team-admin", "team", "POST", accessPath+"connections", body, 403)
	mcpControl(t, g, "oauth", "", "POST", "/api/v1/mcp/token",
		`{"connection":"`+c.Connection.ID+`"}`, 403)
	setOwner(a.OrgID)
	raw := mcpControl(
		t,
		g,
		"oauth",
		"",
		"POST",
		"/api/v1/mcp/token",
		`{"connection":"`+c.Connection.ID+`"}`,
		200,
	)
	var credential struct {
		Token string `json:"access_token"`
	}
	require.NoError(t, json.Unmarshal(raw, &credential))
	id, err := g.Directory.ResolveMCP(t.Context(), credential.Token)
	require.NoError(t, err)
	require.Equal(t, "service-account:machine", id.Actor)
	require.True(t, id.Dedicated)
	require.NoError(
		t,
		g.Directory.UpdateModule(t.Context(), "consumers", func(s *access.State) error {
			legacy := a
			legacy.Scopes = []string{"mcp:access", "runs:read"}
			s.ServiceAccounts[a.ClientID] = legacy
			return nil
		}),
	)
	_, err = g.Directory.ResolveMCP(t.Context(), credential.Token)
	require.Error(t, err)
	require.NoError(
		t,
		g.Directory.UpdateModule(
			t.Context(),
			"consumers",
			func(s *access.State) error {
				a.Generation = "two"
				s.ServiceAccounts[a.ClientID] = a
				return nil
			},
		),
	)
	_, err = g.Directory.ResolveMCP(t.Context(), credential.Token)
	require.ErrorIs(t, err, access.ErrForbidden)
}
