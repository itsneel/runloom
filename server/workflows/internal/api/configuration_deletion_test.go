package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestTeamConfigurationDeletion(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := t.Context()
	keyFile := filepath.Join(t.TempDir(), "vault-key")
	require.NoError(t, os.WriteFile(keyFile, make([]byte, 32), 0o600))
	var err error
	f.g.Secrets, err = access.NewSecretVault(f.directory, keyFile)
	require.NoError(t, err)
	other, err := f.directory.CreateTeam(ctx, f.g.Verifier.(testVerifier)["admin"], f.org, "Other")
	require.NoError(t, err)
	team := f.team
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/studio/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("X-Runloom-Team", team)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	paths := func() []string {
		return []string{
			"environment/SETTINGS",
			"orgs/" + f.org + "/teams/" + team + "/secrets/billing-key",
		}
	}
	create := func() {
		t.Helper()
		for _, p := range paths() {
			call("PUT", p, `{"value":"private-test-value"}`, 200)
		}
	}
	blocked := func(version int) {
		t.Helper()
		for _, p := range paths() {
			body := call("DELETE", p, "", 409)
			var ref struct {
				WorkflowID string `json:"workflow_id"`
				Version    int    `json:"version"`
			}
			require.NoError(t, json.Unmarshal([]byte(body), &ref))
			require.Equal(t, "orders", ref.WorkflowID)
			require.Equal(t, version, ref.Version)
			require.NotContains(t, body, "private-test-value")
		}
	}
	save := func(d model.Definition) {
		t.Helper()
		raw, err := json.Marshal(d)
		require.NoError(t, err)
		call("POST", "definitions", string(raw), 200)
	}
	httpStep := model.Step{
		ID: "send", Type: "http",
		HTTP: &model.HTTPRequest{
			URL:    "https://example.com",
			Method: "POST",
			Body:   "${env.SETTINGS.url}",
			SecretHeaders: map[string]model.SecretHeader{
				"Authorization": {Secret: "billing-key", Prefix: "Bearer "},
			},
		},
	}
	d := model.Definition{
		SchemaVersion: "1.0",
		ID:            "orders",
		Name:          "Orders",
		Steps:         []model.Step{httpStep},
	}
	create()
	save(d)
	blocked(0)
	team = other
	create()
	for _, p := range paths() {
		call("DELETE", p, "", 200)
	}
	team = f.team
	without := d
	without.Steps = []model.Step{{ID: "done", Type: "end"}}
	save(without)
	for _, p := range paths() {
		call("DELETE", p, "", 200)
	}
	create()
	save(d)
	call("POST", "definitions/orders/publish", "{}", 200)
	save(without)
	call("POST", "definitions/orders/publish", "{}", 200)
	blocked(1)
	create() // rotations stay available
	require.Contains(t, call("GET", "environment", "", 200), "SETTINGS")
	val, err := f.g.Secrets.Resolve(ctx, team, "billing-key")
	require.NoError(t, err)
	require.Equal(t, "private-test-value", val)
}

// An unreadable snapshot can contain a reference. Both handlers must leave the
// stored value intact and release their reservation so a later request can retry.
func TestConfigurationDeleteFailsClosed(t *testing.T) {
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	root := t.TempDir()
	catalog, err := store.New(root)
	require.NoError(t, err)
	d := model.Definition{
		SchemaVersion: "1.0",
		ID:            "orders",
		Name:          "Orders",
		Steps:         []model.Step{{ID: "done", Type: "end"}},
	}
	_, err = catalog.SaveDraft(d)
	require.NoError(t, err)
	_, err = catalog.Publish(d.ID)
	require.NoError(t, err)
	file := filepath.Join(root, d.ID, "v1.json")
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(file, []byte("{"), 0o600))
	tenant.server.modules.Catalog = catalog
	keyFile := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(keyFile, make([]byte, 32), 0o600))
	f.g.Secrets, err = access.NewSecretVault(f.directory, keyFile)
	require.NoError(t, err)
	require.NoError(
		t,
		tenant.server.modules.Projects.SetEnvironmentVariable(t.Context(), "KEY", true, true),
	)
	require.NoError(
		t,
		f.g.Secrets.Put(
			t.Context(),
			f.g.Verifier.(testVerifier)["admin"],
			f.org,
			f.team,
			"key",
			"example",
		),
	)
	paths := []string{"/environment/KEY", "/orgs/" + f.org + "/teams/" + f.team + "/secrets/key"}
	remove := func(path string, want int) {
		t.Helper()
		r := httptest.NewRequest("DELETE", "/api/v1/studio"+path, nil)
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("X-Runloom-Team", f.team)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, want, w.Code, w.Body.String())
	}
	for _, path := range paths {
		remove(path, 503)
	}
	require.NoError(t, os.WriteFile(file, raw, 0o600))
	for _, path := range paths {
		remove(path, 200)
	}
}

func TestPrivateCredentialLifecycle(t *testing.T) {
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", `["orders.internal.example"]`)
	f := newConsumerFixture(t)
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	vault, err := access.NewSecretVault(f.directory, key)
	require.NoError(t, err)
	f.g.Secrets = vault
	// The fixture's original tenant was opened before configuring the vault.
	people, ok := f.g.Verifier.(testVerifier)
	require.True(t, ok)
	admin := people["admin"]
	team, err := f.directory.CreateTeam(t.Context(), admin, f.org, "Private API")
	require.NoError(t, err)
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequestWithContext(
			t.Context(), method, "/api/v1/studio/"+path, strings.NewReader(body),
		)
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("X-Runloom-Team", team)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	path := "orgs/" + f.org + "/teams/" + team + "/secrets/orders"
	call("PUT", path, `{"value":"example-credential"}`, 200)
	const ref = `{"value":"https://orders.internal.example",` +
		`"private_auth":{"method":"api_key","secret":"orders"}}`
	call("PUT", "environment/ORDERS", ref, 200)
	require.Contains(t, call("DELETE", path, "", 409), "ORDERS")
	call("DELETE", "environment/ORDERS", "", 200)
	call("DELETE", path, "", 200)
	call("PUT", path, `{"value":"example-credential"}`, 200)
	const hook = `{"name":"Orders","url":"https://orders.internal.example/events",` +
		`"authentication":{"type":"bearer","secret":"orders"}}`
	require.NotContains(t, call("POST", "webhook-destinations", hook, 200), "example-credential")
}
