package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

func TestTeamCredentialLimits(t *testing.T) {
	for _, kind := range []string{
		"SECRETS",
		"DATABASE_CONNECTIONS",
		"SLACK_CONNECTIONS",
		"STORAGE_CONNECTIONS",
		"SERVICE_ACCOUNTS",
	} {
		t.Setenv("RUNLOOM_MAX_"+kind+"_PER_TEAM", "1")
	}
	f := newConsumerFixture(t)
	ctx := t.Context()
	admin := access.User{ID: "admin", Email: "admin@example.test"}
	otherTeam, err := f.directory.CreateTeam(ctx, admin, f.org, "Second team")
	require.NoError(t, err)
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	vault, err := access.NewSecretVault(f.directory, key)
	require.NoError(t, err)
	f.g.Secrets = vault
	for _, team := range []string{f.team, otherTeam} {
		require.NoError(t, vault.Put(ctx, admin, f.org, team, "first", "value"))
		require.ErrorContains(
			t,
			vault.Put(ctx, admin, f.org, team, "second", "value"),
			"secrets (1)",
		)
		require.NoError(t, vault.Put(ctx, admin, f.org, team, "first", "replacement"))
		for _, c := range []dbnode.Connection{
			{
				ID:       "database",
				Name:     "Database",
				Provider: "postgres",
				Host:     "db.example.test",
				Port:     5432,
				Database: "example",
				Username: "reader",
				Password: "synthetic",
				Access:   "read",
				TLS:      true,
				Enabled:  true,
			},
			{ID: "slack", Name: "Slack", Provider: "slack", Password: "xoxb-synthetic"},
		} {
			require.NoError(t, vault.PutConnection(ctx, admin, f.org, team, c))
			require.NoError(t, vault.PutConnection(ctx, admin, f.org, team, c))
			c.ID += "-extra"
			require.ErrorContains(
				t,
				vault.PutConnection(ctx, admin, f.org, team, c),
				"connections (1)",
			)
		}
		path := "/api/v1/studio/orgs/" + f.org + "/teams/" + team + "/storage-connections/"
		storage := map[string]any{"provider": "nfs", "container": "volume"}
		call := func(id string) int { return f.call("PUT", path+id, "admin", "", storage).Code }
		require.Equal(t, 200, call("one"))
		require.Equal(t, 200, call("one"))
		require.Equal(t, 400, call("two"))
		require.Equal(t, 200, f.call("DELETE", path+"one", "admin", "", nil).Code)
		require.Equal(t, 200, call("two"))
	}
	a := f.account()
	denied := f.call("POST", f.adminPath(), "admin", "", a.Policy)
	require.Equal(t, 400, denied.Code)
	require.Contains(t, denied.Body.String(), "service accounts (1)")
	revoked := f.call("POST", f.adminPath()+"/"+a.ClientID+"/revoke", "admin", "", nil)
	require.Equal(t, 200, revoked.Code, revoked.Body.String())
	require.NotEqual(t, a.ClientID, f.account().ClientID)
	t.Setenv("RUNLOOM_MAX_SLACK_CONNECTIONS_PER_TEAM", "7")
	t.Setenv("RUNLOOM_MAX_SERVICE_ACCOUNTS_PER_TEAM", "9")
	teamPath := strings.TrimSuffix(f.adminPath(), "/service-accounts")
	for _, tc := range []struct{ path, usage string }{
		{teamPath + "/secrets", `{"used":1,"limit":1}`},
		{teamPath + "/storage-connections", `{"used":1,"limit":1}`},
		{
			teamPath + "/connections",
			`{"databases":{"used":1,"limit":1},"slack":{"used":1,"limit":7}}`,
		},
		{f.adminPath() + "?include_usage=true", `{"used":1,"limit":9}`},
	} {
		res := f.call("GET", tc.path, "admin", "", nil)
		require.Equal(t, 200, res.Code)
		var data struct {
			Usage json.RawMessage `json:"usage"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &data))
		require.JSONEq(t, tc.usage, string(data.Usage))
	}
	var accounts []map[string]any
	res := f.call("GET", f.adminPath(), "admin", "", nil)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &accounts))
	require.Len(t, accounts, 2)
}

func TestRacingSecretCreatesShareLastSlot(t *testing.T) {
	t.Setenv("RUNLOOM_MAX_SECRETS_PER_TEAM", "1")
	f := newConsumerFixture(t)
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	vault, err := access.NewSecretVault(f.directory, key)
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 4)
	for i := range 4 {
		go func() {
			<-start
			results <- vault.Put(
				t.Context(),
				access.User{ID: "admin"},
				f.org,
				f.team,
				fmt.Sprintf("secret-%d", i),
				"synthetic",
			)
		}()
	}
	close(start)
	successes := 0
	for range 4 {
		err := <-results
		if err == nil {
			successes++
		} else {
			require.True(t, strings.Contains(err.Error(), "secrets (1)"), err)
		}
	}
	require.Equal(t, 1, successes)
}
