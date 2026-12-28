package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

func TestOrganizationDeletionRequiresEnabledAdministratorAndMFA(t *testing.T) {
	g := membershipGateway(t)
	ctx := t.Context()
	owner := access.User{ID: "owner", Email: "owner@example.test"}
	require.NoError(t, g.Directory.BootstrapPlatformAdmin(ctx, owner))
	const id = "09537a20-af35-4e20-a14e-9f8b13437275"
	require.NoError(t, g.Directory.Update(ctx, func(s *access.State) error {
		s.Orgs[id] = access.Organization{ID: id, Name: "Disposable"}
		s.PlatformRoles["outsider"] = access.PlatformStaff
		return nil
	}))
	const path = "/api/v1/platform/organizations/" + id + "/deletion"
	const body = `{"confirm_id":"` + id + `","reason":"Tenant offboarding"}`
	request := func(actor, input string) int {
		return rosterRequest(g, actor, "POST", path, input).Code
	}
	require.Equal(t, 403, request("owner", body))
	calls := 0
	g.PurgeOrganization = func(_ context.Context, target access.OrganizationTarget) error {
		calls++
		if target.ID != id || calls == 1 {
			return errors.New("storage unavailable")
		}
		return nil
	}
	for _, actor := range []string{"org-admin", "team-admin", "outsider", "viewer"} {
		require.Equal(t, 403, request(actor, body))
		require.NotContains(
			t,
			rosterRequest(g, actor, "GET", "/api/v1/platform/me", "").Body.String(),
			`"organization_deletion_enabled":true`,
		)
	}
	mfa := g.PlatformVerifier
	g.PlatformVerifier = nil
	require.Equal(t, 403, request("owner", body))
	g.PlatformVerifier = mfa
	require.Contains(t, rosterRequest(g, "owner", "GET", "/api/v1/platform/me", "").Body.String(),
		`"organization_deletion_enabled":true`)
	require.Equal(t, 400, request("owner", `{"confirm_id":"wrong","reason":"Remove tenant"}`))
	require.Equal(t, 400, request("owner", `{"confirm_id":"`+id+`","reason":" "}`))
	require.Zero(t, calls)
	require.Equal(t, 503, request("owner", body))
	list := rosterRequest(g, "owner", "GET", "/api/v1/platform/organizations", "").Body.String()
	require.Contains(t, list, `"deletion_pending":true`)
	g.DeletionSweepDelay = time.Millisecond
	require.Equal(t, 200, request("owner", body))
	require.Equal(t, 3, calls)
	s, _, err := g.Directory.Repo.ReadOwned(ctx)
	require.NoError(t, err)
	require.NotContains(t, s.Orgs, id)
	require.Contains(t, s.Orgs, "org")
	require.Empty(t, s.Deletions)
	require.Equal(t, 404, request("owner", body))
	require.Equal(t, 3, calls)
}
