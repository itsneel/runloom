package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

func TestOrganizationPurge(t *testing.T) {
	dir := t.TempDir()
	auth, worker := uuid.NewString(), uuid.NewString()
	trust, err := json.Marshal(Trust{
		"auth":   servicetoken.Hash(auth),
		"worker": servicetoken.Hash(worker),
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "trust"), trust, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "token"), []byte(uuid.NewString()), 0o600))
	t.Setenv("RUNLOOM_SERVICE_TOKEN_FILE", filepath.Join(dir, "token"))
	t.Setenv("RUNLOOM_SERVICE_TRUST_FILE", filepath.Join(dir, "trust"))
	t.Setenv("RUNLOOM_SERVICE_RELOAD_SECONDS", "")
	t.Setenv("RUNLOOM_DATA_DIR", dir)
	t.Setenv("RUNLOOM_DATABASE_DRIVER", "file")
	team, second, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	liveOrg := uuid.NewString()
	directory := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/identity/view" {
			http.NotFound(w, r)
			return
		}
		state := `{"organizations":{"` + liveOrg + `":{"teams":{"` + other + `":{}}}}}`
		if _, err := w.Write([]byte(state)); err != nil {
			t.Error(err)
		}
	}))
	defer directory.Close()
	t.Setenv("RUNLOOM_AUTH_URL", directory.URL)
	t.Setenv("RUNLOOM_WORKFLOWS_URL", "http://workflows.invalid")
	runtime, err := NewRuntime(t.Context(), "management")
	require.NoError(t, err)
	defer runtime.Close()

	data := func(id string) string {
		return filepath.Join(dir, "teams", id, "_prompts", "library.json")
	}
	for _, id := range []string{team, second, other} {
		require.NoError(t, os.MkdirAll(filepath.Dir(data(id)), 0o700))
		require.NoError(t, os.WriteFile(data(id), []byte("{}"), 0o600))
	}
	org := uuid.NewString()
	body := `{"org_id":"` + org + `","team_ids":["` + team + `","` + second +
		`"],"account_ids":["runloom-sa-` + uuid.NewString() + `"]}`
	purge := func(role, token, payload string) int {
		r := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/internal/v1/organization-purge",
			strings.NewReader(payload),
		)
		r.Header.Set("X-Runloom-Service", role)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		runtime.Handler.ServeHTTP(w, r)
		return w.Code
	}
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "false")
	require.Equal(t, 403, purge("auth", auth, body))
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "true")
	require.Equal(t, 401, purge("auth", worker, body))
	require.Equal(t, 403, purge("worker", worker, body))
	require.Equal(t, 400, purge("auth", auth, strings.Replace(body, second, "../", 1)))
	require.Equal(t, 400, purge("auth", auth, `{"org_id":""}`))
	require.Equal(t, 400, purge("auth", auth, strings.Replace(body, "runloom-sa-", "", 1)))
	require.Equal(t, 403, purge("auth", auth, strings.Replace(body, org, liveOrg, 1)))
	require.Equal(t, 403, purge("auth", auth, strings.Replace(body, second, other, 1)))
	require.FileExists(t, data(team))
	for range 2 {
		require.Equal(t, 200, purge("auth", auth, body))
		require.NoFileExists(t, data(team))
		require.NoFileExists(t, data(second))
		require.FileExists(t, data(other))
	}

	// A worker finishing an old activity cannot recreate the erased team.
	r := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/internal/v1/teams/"+team+"/usage/begin",
		strings.NewReader("{}"),
	)
	r.Header.Set("X-Runloom-Service", "worker")
	r.Header.Set("Authorization", "Bearer "+worker)
	out := httptest.NewRecorder()
	runtime.Handler.ServeHTTP(out, r)
	require.Equal(t, 403, out.Code)
	require.NoDirExists(t, filepath.Join(dir, "teams", team))
}
