package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

func TestPerOrganizationChildLimits(t *testing.T) {
	g := membershipGateway(t)
	owner := access.User{ID: "owner", Email: "owner@example.test"}
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		s.CreationPolicy = access.CreationOpen
		return nil
	}))
	other, err := g.Directory.CreateOrganization(
		t.Context(),
		access.User{ID: "new-user", Email: "new-user@example.test"},
		"Other parent",
		"",
	)
	require.NoError(t, err)
	child, err := g.Directory.CreateOrganization(t.Context(), owner, "Existing child", "org")
	require.NoError(t, err)
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		s.PlatformRoles["owner"] = access.PlatformAdmin
		s.PlatformRoles["viewer"] = access.PlatformStaff
		return nil
	}))
	path := "/api/v1/platform/organizations/org/child-limit"
	for _, actor := range []string{"viewer", "org-admin", "team-admin"} {
		for _, method := range []string{"PUT", "DELETE"} {
			require.Equal(t, 403, rosterRequest(g, actor, method, path, `{"max_children":3}`).Code)
		}
	}
	require.Equal(t, 200, rosterRequest(g, "viewer", "GET", path, "").Code)
	for _, body := range []string{
		`{}`,
		`{"max_children":null}`,
		`{"max_children":-1}`,
		`{"max_children":11}`,
		`{"max_children":1.5}`,
		`{"max_children":3,"id":"changed"}`,
	} {
		require.Equal(t, 400, rosterRequest(g, "owner", "PUT", path, body).Code)
	}
	require.Equal(
		t,
		404,
		rosterRequest(
			g,
			"owner",
			"PUT",
			"/api/v1/platform/organizations/missing/child-limit",
			`{"max_children":3}`,
		).Code,
	)
	require.Equal(
		t,
		400,
		rosterRequest(
			g,
			"owner",
			"PUT",
			"/api/v1/platform/organizations/"+child+"/child-limit",
			`{"max_children":3}`,
		).Code,
	)
	response := rosterRequest(g, "owner", "PUT", path, `{"max_children":0}`)
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"override":0`)
	require.Equal(
		t,
		400,
		rosterRequest(
			g,
			"owner",
			"POST",
			"/api/v1/studio/orgs",
			`{"name":"Blocked","parent_id":"org"}`,
		).Code,
	)
	require.Equal(
		t,
		200,
		rosterRequest(
			g,
			"owner",
			"PUT",
			"/api/v1/platform/organization-settings",
			`{"max_children":5}`,
		).Code,
	)
	state, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, 0, access.OrganizationChildLimit(state, "org"))
	require.Equal(t, 5, access.OrganizationChildLimit(state, other))
	hierarchy, err := access.Hierarchy(state, "owner", child)
	require.NoError(t, err)
	require.Equal(t, 0, hierarchy.MaxChildren)
	require.Len(t, hierarchy.Children, 1)
	options := rosterRequest(
		g,
		"owner",
		"GET",
		"/api/v1/studio/orgs/creation?organization_id="+child,
		"",
	)
	require.Contains(t, options.Body.String(), `"max_children":0`)
	listing := rosterRequest(g, "owner", "GET", "/api/v1/platform/organizations", "")
	var page struct {
		Items []struct {
			ID         string                          `json:"id"`
			ChildCount int                             `json:"child_count"`
			Policy     *access.OrganizationChildPolicy `json:"child_limit"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(listing.Body.Bytes(), &page))
	for _, item := range page.Items {
		if item.ID == "org" {
			require.Equal(t, 1, item.ChildCount)
			require.Equal(t, 0, item.Policy.MaxChildren)
			require.Equal(t, 0, *item.Policy.Override)
		}
		if item.ID == other {
			require.Equal(t, 5, item.Policy.MaxChildren)
			require.Nil(t, item.Policy.Override)
		}
		if item.ID == child {
			require.Nil(t, item.Policy)
		}
	}
	response = rosterRequest(g, "owner", "DELETE", path, "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"override":null`)
	require.Contains(t, response.Body.String(), `"max_children":5`)
	state, _, err = g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	require.NotContains(t, state.ChildOrganizationOverrides, "org")
	last := state.PlatformEvents[len(state.PlatformEvents)-1]
	require.Equal(t, "organization.child_limit.override.reset", last.Action)
	require.Equal(t, "org", last.Target)
	require.Equal(t, "owner", last.Actor)
	require.Contains(t, last.Reason, "0 (organization override) to 5 (platform default)")
	require.Equal(
		t,
		201,
		rosterRequest(
			g,
			"owner",
			"POST",
			"/api/v1/studio/orgs",
			`{"name":"Allowed after reset","parent_id":"org"}`,
		).Code,
	)
}

func TestOrganizationCreationModes(t *testing.T) {
	g := membershipGateway(t)
	path := "/api/v1/platform/organization-settings"
	orgs := "/api/v1/studio/orgs"
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		s.PlatformRoles["owner"] = access.PlatformAdmin
		previousLimit := 3
		s.MaxChildOrganizations = &previousLimit
		return nil
	}))
	read := func() string {
		return rosterRequest(g, "owner", "GET", path, "").Body.String()
	}
	options := func(actor, query string) string {
		return rosterRequest(g, actor, "GET", orgs+"/creation"+query, "").Body.String()
	}
	write := func(body string) int {
		return rosterRequest(g, "owner", "PUT", path, body).Code
	}
	create := func(actor, body string) int {
		return rosterRequest(g, actor, "POST", orgs, body).Code
	}
	require.Contains(t, read(), `"creation_policy":"restricted"`)
	require.Contains(t, read(), `"max_children":3`)
	require.Contains(t, options("new-user", ""), `"can_create_root":false`)
	require.Equal(t, 403, create("new-user", `{"name":"Independent"}`))
	require.Equal(t, 403, create("new-user", `{"name":"Foreign","parent_id":"org"}`))
	require.Equal(t, 201, create("org-admin", `{"name":"Allowed","parent_id":"org"}`))
	for _, mode := range []string{`null`, `""`, `"invalid"`, `42`} {
		require.Equal(t, 400, write(`{"max_children":7,"creation_policy":`+mode+`}`))
	}
	require.Contains(t, read(), `"max_children":3`)
	require.Equal(t, 200, write(`{"max_children":4,"creation_policy":"locked"}`))
	require.Equal(t, 200, write(`{"max_children":5}`))
	require.Contains(t, read(), `"creation_policy":"locked"`)
	provision := rosterRequest(
		g, "owner", "POST", "/api/v1/platform/organizations",
		`{"name":"Locked","owner_email":"new-user@example.test"}`,
	)
	require.Equal(t, 403, provision.Code)
	require.Contains(t, options("org-admin", "?organization_id=org"), `"can_create":false`)
	require.Equal(t, 403, create("owner", `{"name":"Blocked","parent_id":"org"}`))
	require.Equal(t, 403, create("new-user", `{"name":"Independent"}`))
	require.Equal(t, 200, write(`{"max_children":1,"creation_policy":"open"}`))
	require.Contains(t, options("org-admin", "?organization_id=org"), `"can_create":false`)
	require.Contains(t, options("new-user", ""), `"can_create_root":true`)
	require.Equal(t, 201, create("new-user", `{"name":"Independent"}`))
	require.Equal(t, 400, create("new-user", `{"name":"Duplicate"}`))
	state, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	require.Len(t, state.Orgs, 4)
	last := state.PlatformEvents[len(state.PlatformEvents)-1]
	require.Equal(t, "owner", last.Actor)
	require.Contains(t, last.Reason, "locked to open")
}

func TestPlatformProvisioningSeparatesActorFromOwner(t *testing.T) {
	g := membershipGateway(t)
	path := "/api/v1/platform/organizations"
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		s.PlatformRoles["owner"] = access.PlatformAdmin
		s.PlatformRoles["viewer"] = access.PlatformStaff
		return nil
	}))
	body := `{"name":"Independent","owner_email":"new-user@example.test"}`
	for _, actor := range []string{"org-admin", "viewer", "new-user"} {
		require.Equal(t, 403, rosterRequest(g, actor, "POST", path, body).Code)
	}
	for _, email := range []string{"missing@example.test", "viewer@example.test", ""} {
		request := `{"name":"Independent","owner_email":"` + email + `"}`
		require.Equal(t, 400, rosterRequest(g, "owner", "POST", path, request).Code)
	}
	response := rosterRequest(g, "owner", "POST", path, body)
	require.Equal(t, 201, response.Code)
	var created struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	require.Equal(t, 400, rosterRequest(g, "owner", "POST", path, body).Code)
	before, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	require.Empty(t, access.OrgRole(before, created.ID, "new-user"))
	require.Equal(t, 200, rosterRequest(g, "new-user", "GET", "/api/v1/studio/me", "").Code)
	state, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, "owner", access.OrgRole(state, created.ID, "new-user"))
	require.Empty(t, access.OrgRole(state, created.ID, "owner"))
	require.Len(t, state.Orgs[created.ID].Teams, 1)
	require.Equal(t, "owner", state.Orgs[created.ID].CreatedBy)
	require.Equal(t, created.ID, state.PlatformEvents[0].Target)
}

func TestRestrictedRootNeedsPlatformAssurance(t *testing.T) {
	g := membershipGateway(t)
	user := access.User{ID: "new-user", Email: "new-user@example.test"}
	require.NoError(t, g.Directory.BootstrapPlatformAdmin(t.Context(), user))
	path := "/api/v1/studio/orgs"
	create := func() int {
		return rosterRequest(g, "new-user", "POST", path, `{"name":"Root"}`).Code
	}
	g.PlatformVerifier = nil
	require.Equal(t, 403, create())
	g.PlatformVerifier = rosterVerifier{}
	denied := rosterRequest(g, "new-user", "GET", path+"/creation", "")
	require.Contains(t, denied.Body.String(), `"can_create_root":false`)
	require.Equal(t, 403, create())
	g.PlatformVerifier = rosterVerifier{"new-user": user}
	options := rosterRequest(g, "new-user", "GET", path+"/creation", "")
	require.Contains(t, options.Body.String(), `"can_create_root":true`)
	require.Equal(t, 201, create())
	require.Equal(t, 400, create())
}
