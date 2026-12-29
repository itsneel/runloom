package access

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/mcpaccess"
)

type interruptedConsumerStore struct{ Repository }

func (r interruptedConsumerStore) Module(scope string) Repository {
	if scope == "consumers" {
		return interruptedConsumerStore{r.Repository.Module(scope)}
	}
	return r.Repository.Module(scope)
}

func (r interruptedConsumerStore) Swap(context.Context, int64, State) (bool, error) {
	return false, errors.New("store unavailable")
}

func TestOrganizationDeletionRevokesBeforePurgeAndSurvivesRetry(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	repo, err := Open(ctx, "file", "", "", dir)
	require.NoError(t, err)
	d := &Directory{Repo: repo}
	require.NoError(t, d.Update(ctx, func(s *State) error {
		s.Users["owner"] = User{ID: "owner"}
		s.PlatformRoles["staff"] = PlatformStaff
		s.PlatformRoles["admin"] = PlatformAdmin
		s.ChildOrganizationOverrides = map[string]int{"root": 2, "keep": 3}
		s.TeamInvitations = map[string]TeamInvitation{"invite": {Org: "child", Team: "child"}}
		for _, id := range []string{"root", "child", "keep"} {
			o := Organization{ID: id, Name: id, Teams: map[string]Team{id: {ID: id}}}
			if id == "child" {
				o.ParentID = "root"
				o.Members = map[string]Member{"member": {UserID: "owner", Role: "owner"}}
			}
			s.Orgs[id] = o
			audit(s, id, "owner", "created", id)
		}
		return nil
	}))
	require.NoError(t, d.UpdateModule(ctx, "consumers", func(s *State) error {
		for _, id := range []string{"child", "keep"} {
			s.ServiceAccounts[id] = consumer.Account{
				OrgID:      id,
				TeamID:     id,
				ClientID:   id,
				Status:     "active",
				ProviderID: id + "-native",
			}
			audit(s, id, "owner", "consumer", id)
		}
		return nil
	}))
	require.NoError(t, d.UpdateModule(ctx, "secrets", func(s *State) error {
		s.Secrets = map[string]StoredSecret{"root/a": {TeamID: "root"}, "keep/a": {TeamID: "keep"}}
		audit(s, "root", "owner", "secret", "a")
		return nil
	}))
	require.NoError(t, d.ChangeMCP(ctx, func(s *State) error {
		for _, id := range []string{"child", "keep"} {
			exp := time.Now().Add(time.Hour)
			s.MCPEnabled[id+"/owner"] = true
			s.MCPConnections[id] = mcpaccess.Connection{ID: id, Team: id, Expires: exp}
			s.MCPCredentials[id] = mcpaccess.Credential{Connection: id, Expires: exp}
			AppendMCPEvent(s, id, id, "owner", "created", id)
		}
		return nil
	}))
	for _, id := range []string{"owner", "staff"} {
		_, err = d.BeginOrganizationDeletion(ctx, id, "root", "purge")
		require.ErrorIs(t, err, ErrForbidden)
	}
	_, err = d.BeginOrganizationDeletion(ctx, "admin", "root", " ")
	require.Error(t, err)
	snapshot, err := d.BeginOrganizationDeletion(ctx, "admin", "root", "purge")
	require.NoError(t, err)
	require.Len(t, snapshot.Organizations, 2)
	require.Equal(t, []string{"child"}, snapshot.Organizations[1].TeamIDs)
	require.Equal(t, []string{"child"}, snapshot.Organizations[1].AccountIDs)
	state, _, err := repo.Read(ctx)
	require.NoError(t, err)
	require.NotContains(t, state.Orgs, "root")
	require.NotContains(t, state.Orgs, "child")
	require.Empty(t, OrgRole(state, "child", "owner"))
	require.Empty(t, state.TeamInvitations)
	require.NotEqual(t, "active", state.ServiceAccounts["child"].Status)
	require.Equal(t, "active", state.ServiceAccounts["keep"].Status)
	require.Len(t, state.Secrets, 1)
	require.Contains(t, state.Secrets, "keep/a")
	mcp, err := d.MCPState(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"keep/owner": true}, mcp.MCPEnabled)
	require.Len(t, mcp.MCPConnections, 1)
	require.Contains(t, mcp.MCPConnections, "keep")
	require.Len(t, mcp.MCPCredentials, 1)
	require.Contains(t, mcp.MCPCredentials, "keep")
	require.Len(t, mcp.Events, 1)
	require.ErrorIs(t, d.FinishOrganizationDeletion(ctx, "staff", "root"), ErrForbidden)
	d.DeleteClient = func(context.Context, consumer.Account) error { return errors.New("offline") }
	require.Error(t, d.FinishOrganizationDeletion(ctx, "admin", "root"))
	repo, err = Open(ctx, "file", "", "", dir)
	require.NoError(t, err)
	d = &Directory{Repo: repo, DeleteClient: func(_ context.Context, a consumer.Account) error {
		require.Equal(t, "child-native", a.ProviderID)
		return nil
	}}
	retry, err := d.BeginOrganizationDeletion(ctx, "admin", "root", "retry")
	require.NoError(t, err)
	require.Equal(t, snapshot, retry)
	require.NoError(t, d.FinishOrganizationDeletion(ctx, "admin", "root"))
	state, _, err = repo.Read(ctx)
	require.NoError(t, err)
	require.Empty(t, state.Deletions)
	require.Len(t, state.PlatformEvents, 2)
	require.Equal(t, "admin", state.PlatformEvents[0].Actor)
	require.Equal(t, "purge", state.PlatformEvents[0].Reason)
	require.Equal(t, map[string]int{"keep": 3}, state.ChildOrganizationOverrides)
	require.Contains(t, state.Users, "owner")
	require.Contains(t, state.Orgs, "keep")
	require.Len(t, state.ServiceAccounts, 1)
	require.Contains(t, state.ServiceAccounts, "keep")
	for _, event := range state.Events {
		require.Equal(t, "keep", event.OrgID)
	}
}

func TestPendingDeletionDeniesCredentialsBeforeConsumerWrite(t *testing.T) {
	ctx := t.Context()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	d := &Directory{Repo: repo}
	require.NoError(t, d.Update(ctx, func(s *State) error {
		s.PlatformRoles["admin"] = PlatformAdmin
		s.Orgs["root"] = Organization{ID: "root", Teams: map[string]Team{"team": {ID: "team"}}}
		return nil
	}))
	require.NoError(t, d.UpdateModule(ctx, "consumers", func(s *State) error {
		s.ServiceAccounts["client"] = consumer.Account{
			ClientID: "client",
			OrgID:    "root",
			TeamID:   "team",
			Status:   "active",
			Policy:   consumer.Policy{Scopes: []string{"mcp:access"}},
		}
		return nil
	}))
	token := mcpaccess.NewToken()
	require.NoError(t, d.ChangeMCP(ctx, func(s *State) error {
		exp := time.Now().Add(time.Hour)
		s.MCPConnections["conn"] = mcpaccess.Connection{
			ID:      "conn",
			Client:  "client",
			Team:    "team",
			Expires: exp,
		}
		s.MCPCredentials[mcpaccess.Hash(token)] = mcpaccess.Credential{
			Connection: "conn", Scopes: []string{"mcp:access"},
			Expires: exp,
		}
		return nil
	}))
	_, err = d.ResolveMCP(ctx, token)
	require.NoError(t, err)
	d.Repo = interruptedConsumerStore{repo}
	_, err = d.BeginOrganizationDeletion(ctx, "admin", "root", "purge")
	require.ErrorContains(t, err, "store unavailable")
	d.Repo = repo
	s, _, err := repo.Module("consumers").Read(ctx)
	require.NoError(t, err)
	require.NotEqual(t, "active", s.ServiceAccounts["client"].Status)
	_, err = d.ResolveMCP(ctx, token)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = d.BeginOrganizationDeletion(ctx, "admin", "root", "retry")
	require.NoError(t, err)
}

func TestDeletionDoesNotRaceClientProvisioning(t *testing.T) {
	ctx := t.Context()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	d := &Directory{Repo: repo, DeleteClient: func(context.Context, consumer.Account) error {
		t.Fatal("client may still be provisioning")
		return nil
	}}
	require.NoError(t, d.Update(ctx, func(s *State) error {
		s.PlatformRoles["admin"] = PlatformAdmin
		s.Orgs["root"] = Organization{ID: "root", Teams: map[string]Team{"team": {ID: "team"}}}
		return nil
	}))
	require.NoError(t, d.UpdateModule(ctx, "consumers", func(s *State) error {
		s.ServiceAccounts["client"] = consumer.Account{
			ClientID:  "client",
			OrgID:     "root",
			TeamID:    "team",
			Status:    "provisioning",
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		return nil
	}))
	_, err = d.BeginOrganizationDeletion(ctx, "admin", "root", "purge")
	require.NoError(t, err)
	state, _, err := repo.Module("consumers").ReadOwned(ctx)
	require.NoError(t, err)
	require.Equal(t, "revoked", state.ServiceAccounts["client"].Status)
	require.ErrorContains(t, d.FinishOrganizationDeletion(ctx, "admin", "root"), "provisioning")
}
