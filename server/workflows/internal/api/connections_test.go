package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestConnectionPermissionsEncryptionAndRotation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	repo, err := access.Open(ctx, "file", "", "", root)
	require.NoError(t, err)
	defer repo.Close(ctx)
	d := &access.Directory{Repo: repo}
	users := testVerifier{}
	for _, role := range []string{"admin", "editor", "viewer", "outsider"} {
		users[role] = access.User{ID: role, Email: role + "@example.test"}
		_, err = d.Bind(ctx, users[role])
		require.NoError(t, err)
	}
	org, err := d.CreateOrg(ctx, users["admin"], "Connections test")
	require.NoError(t, err)
	s, _, err := repo.Read(ctx)
	require.NoError(t, err)
	team := ""
	for id := range s.Orgs[org].Teams {
		team = id
	}
	for _, role := range []string{"editor", "viewer"} {
		require.NoError(
			t,
			d.SetMember(ctx, users["admin"], org, "", users[role].Email, "member", false),
		)
		require.NoError(
			t,
			d.SetMember(ctx, users["admin"], org, team, users[role].Email, role, false),
		)
	}
	b, err := store.New(filepath.Join(root, "base"))
	require.NoError(t, err)
	g := NewGateway(
		New(b, nil, "test"),
		d,
		users,
		access.Config{},
		func(ctx context.Context, id string) (store.Backend, error) {
			return store.OpenTeam(ctx, "file", "", "", root, id)
		},
		nil,
		"test",
	)
	defer g.Close()
	key := filepath.Join(root, "key")
	require.NoError(t, os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600))
	g.Secrets, err = access.NewSecretVault(d, key)
	require.NoError(t, err)
	endpoint := "/api/v1/studio/orgs/" + org + "/teams/" + team + "/connections"
	call := func(method, path, user, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	t.Run(
		"OAuth authorization requires team admin and verified callback state",
		func(t *testing.T) {
			path := endpoint + "/crm"
			settings := `{"provider":"oauth2","name":"CRM","password":"synthetic-client-secret"` +
				`,"enabled":true,"oauth":{"client_id":"app","authorize_url":"https://` +
				`identity.example/authorize","token_url":"https://identity.example/token",` +
				`"origin":"https://crm.example","grant":"authorization_code"}}`
			require.Equal(t, 403, call("PUT", path, "editor", settings).Code)
			require.Equal(
				t,
				400,
				call(
					"PUT",
					path,
					"admin",
					strings.Replace(settings, "https://crm", "http://crm", 1),
				).Code,
			)
			require.Equal(t, 200, call("PUT", path, "admin", settings).Code)
			require.Equal(t, 403, call("POST", path+"/authorize", "editor", "{}").Code)
			require.Equal(t, 400, call("POST", path+"/authorize", "admin", "{}").Code)
			run := func(action string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(
					"POST",
					path+"/"+action,
					strings.NewReader(`{"state":"wrong","code":"example"}`),
				)
				r.Header.Set("Authorization", "Bearer admin")
				r.Header.Set("Origin", "https://studio.example")
				w := httptest.NewRecorder()
				g.ServeHTTP(w, r)
				return w
			}
			response := run("authorize")
			require.Equal(t, 200, response.Code)
			require.Contains(t, response.Body.String(), "oauth-callback.html")
			require.NotContains(t, response.Body.String(), "synthetic-client-secret")
			require.Equal(t, 400, run("complete").Code)
			saved := call("GET", endpoint, "editor", "")
			require.Contains(t, saved.Body.String(), `"reconnect":true`)
			require.NotContains(t, saved.Body.String(), "synthetic-client-secret")
			require.Equal(
				t,
				400,
				call(
					"PUT",
					path,
					"admin",
					strings.Replace(settings, "https://crm", "https://other", 1),
				).Code,
			)
			require.Equal(t, 200, call("DELETE", path, "admin", "").Code)
		},
	)
	t.Run("knowledge documents fail closed when embeddings are unavailable", func(t *testing.T) {
		path := endpoint + "/search"
		require.Equal(
			t,
			200,
			call(
				"PUT",
				path,
				"admin",
				`{"provider":"qdrant","database":"docs","host":"vectors.example.org",`+
					`"port":443,"tls":true,"access":"read","enabled":true,`+
					`"password":"synthetic","name":"Search"}`,
			).Code,
		)
		body := `{"name":"Guide","text":"Private example text"}`
		require.Equal(t, 403, call("POST", path+"/index", "editor", body).Code)
		require.Equal(t, 403, call("POST", path+"/documents", "outsider", "").Code)
		require.Equal(t, 502, call("POST", path+"/index", "admin", body).Code)
		items := call("POST", path+"/documents", "editor", "")
		require.Equal(t, 200, items.Code)
		require.Contains(t, items.Body.String(), "cleanup-required")
		require.NotContains(t, items.Body.String(), "Private example")
		require.Equal(t, 400, call("DELETE", path, "admin", "").Code)
		require.NoError(
			t,
			d.UpdateModule(
				ctx,
				"secrets",
				func(s *access.State) error { delete(s.Connections, team+"/search"); return nil },
			),
		)
	})
	t.Run("storage name is independent of the workflow reference", func(t *testing.T) {
		collection := strings.TrimSuffix(endpoint, "/connections") + "/storage-connections"
		path := collection + "/archive"
		const legacy = `{"provider":"nfs","container":"reports"}`
		const renamed = `{"name":"Finance reports","provider":"nfs","container":"reports"}`
		require.Equal(t, 200, call("PUT", path, "admin", legacy).Code)
		require.Equal(t, 403, call("PUT", path, "editor", renamed).Code)
		require.Equal(t, 200, call("PUT", path, "admin", renamed).Code)
		probe := path + "/test"
		require.Equal(t, 403, call("POST", probe, "viewer", "").Code)
		require.Equal(t, 404, call("POST", collection+"/absent/test", "admin", "").Code)
		tenant, err := g.tenant(ctx, team)
		require.NoError(t, err)
		tenant.server.fileStorage.root = t.TempDir()
		require.Equal(t, 422, call("POST", probe, "admin", "").Code)
		mount := filepath.Join(tenant.server.fileStorage.root, team, "reports")
		require.NoError(t, os.MkdirAll(mount, 0o700))
		require.Equal(t, 200, call("POST", probe, "admin", "").Code)
		entries, err := os.ReadDir(mount)
		require.NoError(t, err)
		require.Empty(t, entries)
		list := call("GET", collection, "viewer", "")
		require.Equal(t, 200, list.Code)
		require.JSONEq(
			t,
			`{"usage":{"used":1,"limit":512},"items":[{"id":"archive","name":"Finance `+
				`reports","provider":"nfs","container":"reports","writable":false}]}`,
			list.Body.String(),
		)
	})
	t.Run("Slack connection lifecycle", func(t *testing.T) {
		const token = "xoxb-synthetic-test-value"
		slack := `{"name":"Notifications","provider":"slack","enabled":true,"password":"` + token +
			`"}`
		path := endpoint + "/notify"
		require.Equal(t, 403, call("PUT", path, "viewer", slack).Code)
		require.Equal(t, 200, call("PUT", path, "editor", slack).Code)
		require.Equal(t, 403, call("PUT", path, "editor", slack).Code)
		for _, role := range []string{"admin", "editor", "viewer"} {
			list := call("GET", endpoint, role, "")
			require.Contains(t, list.Body.String(), "Notifications")
			require.NotContains(t, list.Body.String(), token)
		}
		raw, err := os.ReadFile(filepath.Join(root, "_secrets.json"))
		require.NoError(t, err)
		require.NotContains(t, string(raw), token)
		require.Equal(t, 400, call("GET", path+"/schema", "admin", "").Code)
		require.Equal(t, 403, call("POST", path+"/test", "viewer", "").Code)
		require.Equal(
			t,
			200,
			call(
				"PUT",
				path,
				"admin",
				`{"name":"Disabled","provider":"slack","enabled":false}`,
			).Code,
		)
		require.Equal(t, 400, call("POST", path+"/test", "admin", "").Code)
		creds := activities.SlackCredentials{Vault: g.Secrets}
		_, err = creds.Resolve(ctx, team, "notify")
		require.Error(t, err)
		require.Equal(
			t,
			200,
			call("PUT", path, "admin", `{"name":"Enabled","provider":"slack","enabled":true}`).Code,
		)
		value, err := creds.Resolve(ctx, team, "notify")
		require.NoError(t, err)
		require.Equal(t, token, value)
		_, err = creds.Resolve(ctx, "another-team", "notify")
		require.Error(t, err)
		require.Equal(
			t,
			400,
			call(
				"PUT",
				path,
				"admin",
				`{"name":"Changed","provider":"postgres","host":"db.example.test",`+
					`"port":5432,"database":"db","username":"user","access":"read","tls":true}`,
			).Code,
		)
		require.Equal(t, 403, call("DELETE", path, "editor", "").Code)
		require.Equal(t, 200, call("DELETE", path, "admin", "").Code)
	})
	body := `{"name":"Reporting","provider":"postgres","host":"db.example.test",` +
		`"port":5432,"database":"reporting","username":"reader",` +
		`"password":"synthetic-connection-password","tls":true,"access":"read",` +
		`"enabled":true}`
	require.Equal(t, 403, call("PUT", endpoint+"/reporting", "viewer", body).Code)
	require.Equal(t, 403, call("GET", endpoint, "outsider", "").Code)
	require.Equal(t, 401, call("GET", endpoint, "machine", "").Code)
	w := call("PUT", endpoint+"/reporting", "editor", body)
	require.Equal(
		t,
		403,
		call(
			"PUT",
			endpoint+"/reporting",
			"editor",
			strings.Replace(body, "db.example.test", "changed.example.test", 1),
		).Code,
	)
	require.Equal(t, 200, w.Code, w.Body.String())
	for _, role := range []string{"viewer", "editor", "admin"} {
		w = call("GET", endpoint, role, "")
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Body.String(), "Reporting")
		require.NotContains(t, w.Body.String(), "password")
		require.NotContains(t, w.Body.String(), "ciphertext")
	}
	require.Equal(t, 403, call("POST", endpoint+"/reporting/test", "viewer", "").Code)
	require.Equal(t, 403, call("GET", endpoint+"/reporting/schema", "viewer", "").Code)
	require.Equal(t, 403, call("DELETE", endpoint+"/reporting", "editor", "").Code)
	raw, err := os.ReadFile(filepath.Join(root, "_secrets.json"))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "synthetic-connection-password")
	w = call(
		"PUT",
		endpoint+"/reporting",
		"admin",
		strings.Replace(body, `"synthetic-connection-password"`, `""`, 1),
	)
	require.Equal(t, 200, w.Code)
	c, err := g.Secrets.ResolveConnection(ctx, team, "reporting")
	require.NoError(t, err)
	require.True(t, c.Password == "synthetic-connection-password")
	w = call(
		"PUT",
		endpoint+"/reporting",
		"admin",
		strings.Replace(body, "synthetic-connection-password", "synthetic-rotated", 1),
	)
	require.Equal(t, 200, w.Code)
	c, err = g.Secrets.ResolveConnection(ctx, team, "reporting")
	require.NoError(t, err)
	require.True(t, c.Password == "synthetic-rotated")
	_, err = g.Secrets.ResolveConnection(ctx, "other-team", "reporting")
	require.Error(t, err)
	s, _, err = repo.Read(ctx)
	require.NoError(t, err)
	audit, _ := json.Marshal(s.Events)
	require.NotContains(t, string(audit), "synthetic")
	require.Equal(t, 400, call("PUT", endpoint+"/bad%20name", "admin", body).Code)
	require.Equal(t, 200, call("DELETE", endpoint+"/reporting", "admin", "").Code)
	_, err = g.Secrets.ResolveConnection(ctx, team, "reporting")
	require.Error(t, err)
}
