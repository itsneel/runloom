package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

func TestDeletionUsesOwnerCredentialsAndSendsOnlyIDs(t *testing.T) {
	token := strings.Repeat("x", 40)
	assistantToken := strings.Repeat("a", 40)
	var calls atomic.Int32
	receiver := func(secret string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/internal/v1/organization-purge" ||
				r.Header.Get(
					"Authorization",
				) != "Bearer "+secret || r.Header.Get("X-Runloom-Service") != "auth" {
				t.Error("incorrect purge authentication or path")
				w.WriteHeader(403)
				return
			}
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 3 ||
				payload["org_id"] != "org" || payload["team_ids"] == nil ||
				payload["account_ids"] == nil {
				t.Error("unexpected cleanup request")
			}
			calls.Add(1)
			if _, err := w.Write([]byte("{}")); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		return server
	}
	t.Setenv("RUNLOOM_MANAGEMENT_URL", receiver(token).URL)
	t.Setenv("RUNLOOM_ASSISTANT_URL", receiver(assistantToken).URL)
	workflows, err := newClient(receiver(token).URL, "auth", func() string { return token })
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "credential")
	t.Setenv("RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE", file)
	_, err = organizationPurger(workflows)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(file, []byte(assistantToken), 0o600))
	purge, err := organizationPurger(workflows)
	require.NoError(t, err)
	target := access.OrganizationTarget{
		ID:         "org",
		Name:       "example",
		ProviderID: "private",
		TeamIDs:    []string{"team"},
		AccountIDs: []string{"account"},
	}
	require.NoError(t, purge(t.Context(), target))
	require.EqualValues(t, 3, calls.Load())
	t.Setenv("RUNLOOM_ASSISTANT_URL", "")
	purge, err = organizationPurger(workflows)
	require.NoError(t, err)
	require.NoError(t, purge(t.Context(), target))
	require.EqualValues(t, 5, calls.Load())
}
