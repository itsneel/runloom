package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

const platformMePath = "/api/v1/platform/me"

func TestKeycloakBootstrapOnlyAtVerifiedPlatformDiscovery(t *testing.T) {
	g := membershipGateway(t)
	lookupCount := 0
	g.HasBootstrapRole = func(_ context.Context, id, client string) (bool, error) {
		lookupCount++
		require.Equal(t, "org-admin", id)
		require.Equal(t, "studio", client)
		return true, nil
	}
	discover := func() string {
		res := rosterRequest(g, "org-admin", "GET", platformMePath, "")
		require.Equal(t, 200, res.Code)
		var result struct{ Role string }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		return result.Role
	}
	g.PlatformVerifier = nil
	require.Empty(t, discover(), "missing platform verifier")
	g.PlatformVerifier = rosterVerifier{}
	require.Empty(t, discover(), "missing or stale MFA")
	g.PlatformVerifier = rosterVerifier{"org-admin": {ID: "other"}}
	require.Empty(t, discover(), "inconsistent subject")
	g.PlatformVerifier = g.Verifier
	require.Equal(t, 401, rosterRequest(g, "machine", "GET", platformMePath, "").Code)
	require.Equal(t, 200, rosterRequest(g, "org-admin", "GET", "/api/v1/studio/me", "").Code)
	require.Equal(t, 403, rosterRequest(g, "org-admin", "GET", "/api/v1/platform/staff", "").Code)
	require.Equal(t, 2, lookupCount, "discover mapped candidates before enrollment")

	before, _, err := g.Directory.Repo.ReadOwned(t.Context())
	require.NoError(t, err)
	require.Equal(t, access.PlatformAdmin, discover(), "same response must reflect the grant")
	require.Equal(t, access.PlatformAdmin, discover())
	require.Equal(t, 200, rosterRequest(g, "org-admin", "GET", "/api/v1/platform/staff", "").Code)
	state, _, err := g.Directory.Repo.ReadOwned(t.Context())
	require.NoError(t, err)
	require.Equal(t, before.Orgs, state.Orgs)
	require.Len(t, state.PlatformEvents, 1)
	event := state.PlatformEvents[0]
	require.Equal(t, "platform.admin.bootstrapped", event.Action)
	require.Equal(t, "org-admin", event.Actor)
	require.Equal(t, "org-admin", event.Target)
	require.Contains(t, event.Reason, "runloom-bootstrap-platform-admin")

	require.NoError(
		t,
		g.Directory.SetPlatformRole(
			t.Context(),
			state.Users["org-admin"],
			"owner@example.test",
			access.PlatformAdmin,
			"Add successor",
		),
	)
	require.NoError(
		t,
		g.Directory.SetPlatformRole(
			t.Context(),
			state.Users["owner"],
			"org-admin@example.test",
			"",
			"Revoke first admin",
		),
	)
	require.Empty(t, discover(), "continued Keycloak mapping must not restore access")
	require.Equal(t, 3, lookupCount)
}

func TestKeycloakBootstrapDeniesSpoofingAndLookupErrors(t *testing.T) {
	g := membershipGateway(t)
	g.PlatformVerifier = g.Verifier
	g.HasBootstrapRole = func(_ context.Context, id, client string) (bool, error) {
		require.Equal(t, "viewer", id)
		return false, nil
	}
	r := httptest.NewRequest(
		http.MethodGet,
		platformMePath+"?subject=owner&role=runloom-bootstrap-platform-admin",
		nil,
	)
	r.Header.Set("Authorization", "Bearer viewer")
	r.Header.Set("X-Runloom-Actor", "owner")
	r.Header.Set("X-Runloom-Role", "runloom-bootstrap-platform-admin")
	res := httptest.NewRecorder()
	g.ServeHTTP(res, r)
	require.Equal(t, 200, res.Code)
	require.JSONEq(t, `{"role":"","permissions":[]}`, res.Body.String())
	g.HasBootstrapRole = func(context.Context, string, string) (bool, error) {
		return false, errors.New("private provider detail")
	}
	res = rosterRequest(g, "viewer", "GET", platformMePath, "")
	require.Equal(t, 503, res.Code)
	require.NotContains(t, res.Body.String(), "private provider detail")
	state, _, err := g.Directory.Repo.ReadOwned(t.Context())
	require.NoError(t, err)
	require.Empty(t, state.PlatformRoles)
	require.Empty(t, state.PlatformEvents)
}

func TestKeycloakBootstrapStaysClosedAfterOperatorSetup(t *testing.T) {
	g := membershipGateway(t)
	g.PlatformVerifier = g.Verifier
	g.HasBootstrapRole = func(context.Context, string, string) (bool, error) {
		t.Fatal("setup is complete, role mappings should no longer be queried")
		return false, nil
	}
	owner := access.User{ID: "owner"}
	require.NoError(t, g.Directory.BootstrapPlatformAdmin(t.Context(), owner))
	checkClosed := func() {
		res := rosterRequest(g, "org-admin", "GET", platformMePath, "")
		require.Equal(t, 200, res.Code)
		require.JSONEq(t, `{"role":"","permissions":[]}`, res.Body.String())
	}
	checkClosed()
	// Even if assignments are lost, retained audit history must close the path.
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		s.PlatformRoles = nil
		return nil
	}))
	checkClosed()
}

func TestConcurrentKeycloakBootstrapGrantsOneAdministrator(t *testing.T) {
	g := membershipGateway(t)
	g.PlatformVerifier = g.Verifier
	// Hold both lookups until each request has observed an empty directory.
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	g.HasBootstrapRole = func(ctx context.Context, _, _ string) (bool, error) {
		arrived <- struct{}{}
		select {
		case <-release:
			return true, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	responses := make(chan *httptest.ResponseRecorder, 2)
	for _, user := range []string{"owner", "org-admin"} {
		go func() { responses <- rosterRequest(g, user, "GET", platformMePath, "") }()
	}
	for range 2 {
		select {
		case <-arrived:
		case res := <-responses:
			close(release)
			t.Fatalf("discovery returned before both checks with status %d", res.Code)
		}
	}
	close(release)
	var roles []string
	for range 2 {
		res := <-responses
		require.Equal(t, 200, res.Code)
		var result struct{ Role string }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		roles = append(roles, result.Role)
	}
	require.ElementsMatch(t, []string{"", access.PlatformAdmin}, roles)
	state, _, err := g.Directory.Repo.ReadOwned(t.Context())
	require.NoError(t, err)
	require.Len(t, state.PlatformRoles, 1)
	require.Len(t, state.PlatformEvents, 1)
	require.Equal(t, access.PlatformAdmin, state.PlatformRoles[state.PlatformEvents[0].Target])
}

func TestPlatformRequiresSameSubjectAndMFAForExistingAssignments(t *testing.T) {
	g := membershipGateway(t)
	require.NoError(t, g.Directory.BootstrapPlatformAdmin(t.Context(), access.User{ID: "owner"}))
	for _, verifier := range []access.Verifier{
		nil, rosterVerifier{}, rosterVerifier{"owner": {ID: "viewer"}},
	} {
		g.PlatformVerifier = verifier
		discovery := rosterRequest(g, "owner", "GET", platformMePath, "")
		require.Equal(t, 200, discovery.Code)
		require.JSONEq(
			t,
			`{"role":"platform_admin","permissions":[],"step_up_acr":"2"}`,
			discovery.Body.String(),
		)
		require.Equal(t, 403, rosterRequest(g, "owner", "GET", "/api/v1/platform/staff", "").Code)
		require.Equal(t, 200, rosterRequest(g, "owner", "GET", "/api/v1/studio/me", "").Code)
	}
	g.PlatformVerifier = g.Verifier
	require.Equal(t, 200, rosterRequest(g, "owner", "GET", "/api/v1/platform/staff", "").Code)
}

func TestPlatformBootstrapOffersStepUpWithoutGrant(t *testing.T) {
	t.Setenv("RUNLOOM_PLATFORM_REQUIRED_ACR", "external-mfa")
	g := membershipGateway(t)
	g.PlatformVerifier = rosterVerifier{}
	g.HasBootstrapRole = func(_ context.Context, id, _ string) (bool, error) {
		return id == "owner", nil
	}
	discovery := rosterRequest(g, "owner", "GET", platformMePath, "")
	require.JSONEq(
		t,
		`{"role":"","permissions":[],"step_up_acr":"external-mfa"}`,
		discovery.Body.String(),
	)
	other := rosterRequest(g, "viewer", "GET", platformMePath, "")
	require.JSONEq(t, `{"role":"","permissions":[]}`, other.Body.String())
	state, _, err := g.Directory.Repo.ReadOwned(t.Context())
	require.NoError(t, err)
	require.Empty(t, state.PlatformRoles)
	require.Empty(t, state.PlatformEvents)
}
