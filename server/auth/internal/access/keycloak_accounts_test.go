package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/consumer"
)

func TestKeycloakAccountOwnership(t *testing.T) {
	var disabled atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin/realms/test/organizations":
			assert.NoError(t, json.NewEncoder(w).Encode([]nativeOrganization{{
				ID: "native-org", Alias: "runloom-org", Name: "Org", Enabled: !disabled.Load(),
				Attributes: map[string][]string{"runloom.id": {"org"}},
			}}))
		case "/admin/realms/test/organizations/native-org/members":
			assert.NoError(t, json.NewEncoder(w).Encode([]nativeMember{}))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx := t.Context()
	base, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	d := &Directory{Repo: base}
	require.NoError(t, d.Update(ctx, func(s *State) error {
		s.OrganizationBindings = map[string]OrganizationBinding{
			"org": {Teams: map[string]Team{"team": {ID: "team"}}},
		}
		return nil
	}))
	require.NoError(t, d.UpdateModule(ctx, "consumers", func(s *State) error {
		for _, id := range []string{"org", "other"} {
			s.ServiceAccounts[id] = consumer.Account{
				ClientID: id, OrgID: id, TeamID: "team", Status: "active",
			}
		}
		return nil
	}))
	repo := WithKeycloakOrganizations(base, &KeycloakDirectory{
		BaseURL: server.URL, Realm: "test", token: "fake", expires: time.Now().Add(time.Minute),
	})
	for _, view := range []Repository{repo, repo.Module("consumers")} {
		for _, want := range []string{"active", "revoked", "active"} {
			disabled.Store(want == "revoked")
			s, _, err := view.Read(ctx)
			require.NoError(t, err)
			require.Equal(t, want, s.ServiceAccounts["org"].Status)
			require.Equal(t, "revoked", s.ServiceAccounts["other"].Status)
		}
	}
}
