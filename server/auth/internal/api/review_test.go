package api

import (
	"testing"

	"github.com/itsneel/runloom/auth/internal/access"

	"github.com/stretchr/testify/require"
)

func TestSingleReviewMemberAndAccount(t *testing.T) {
	g := membershipGateway(t)
	require.Equal(
		t,
		200,
		rosterRequest(g, "team-admin", "POST", groupsPath, `{"name":"Claims"}`).Code,
	)
	const add = "/api/v1/review/teams/team/members/add"
	const member = `{"email":"NEW-USER@example.test","role":"reviewer","group":"claims"}`
	const manager = `{"email":"viewer@example.test","role":"review_manager","group":"claims"}`

	require.Equal(t, 403, rosterRequest(g, "editor", "POST", add, member).Code)
	require.Equal(
		t,
		400,
		rosterRequest(
			g,
			"team-admin",
			"POST",
			add,
			`{"email":"new-user@example.test","role":"reviewer","group":"bad group"}`,
		).Code,
	)
	require.Equal(t, 200, rosterRequest(g, "team-admin", "POST", rosterPath+"/add", manager).Code)
	profile := rosterRequest(g, "viewer", "GET", "/api/v1/review/me", "")
	require.Equal(t, 200, profile.Code)
	require.Contains(t, profile.Body.String(), `"email":"viewer@example.test"`)
	require.Contains(t, profile.Body.String(), `"role":"review_manager"`)
	require.Equal(t, 403, rosterRequest(g, "viewer", "POST", add, manager).Code)
	require.Equal(
		t,
		403,
		rosterRequest(g, "viewer", "POST", "/api/v1/review/teams/private/members/add", member).Code,
	)

	for _, action := range []string{"added", "unchanged"} {
		response := rosterRequest(g, "viewer", "POST", add, member)
		require.Equal(t, 200, response.Code)
		require.Contains(t, response.Body.String(), `"action":"`+action+`"`)
	}
	require.Equal(
		t,
		400,
		rosterRequest(
			g,
			"viewer",
			"POST",
			add,
			`{"email":"new-user@example.test","role":"reviewer","group":"finance"}`,
		).Code,
	)
	profile = rosterRequest(g, "new-user", "GET", "/api/v1/review/me", "")
	require.Contains(t, profile.Body.String(), `"group":"claims"`)
	require.Equal(t, 403, rosterRequest(g, "new-user", "POST", add, member).Code)
}

func TestReviewEnrollmentUsesTeamOrganizationDomains(t *testing.T) {
	g := membershipGateway(t)
	require.Equal(
		t,
		200,
		rosterRequest(g, "team-admin", "POST", groupsPath, `{"name":"Claims"}`).Code,
	)
	require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
		org := s.Orgs["org"]
		org.Domains = []string{"company.test", "Partner.Test"}
		s.Orgs["org"] = org
		other := s.Orgs["other-org"]
		other.Domains = []string{"external.test"}
		s.Orgs["other-org"] = other
		return nil
	}))
	const path = "/api/v1/review/teams/team/members"
	for _, email := range []string{
		"person@external.test",
		"person@sub.company.test",
		"person@notcompany.test",
		"person@example.test",
	} {
		res := rosterRequest(
			g,
			"team-admin",
			"POST",
			path+"/add",
			`{"email":"`+email+`","role":"reviewer","group":"claims"}`,
		)
		require.Equal(t, 400, res.Code)
		require.Contains(t, res.Body.String(), "allowed domains")
	}
	for _, op := range []string{"preview", "import"} {
		res := rosterRequest(
			g,
			"team-admin",
			"POST",
			path+"/"+op,
			`{"csv":"email,role,group\nfirst@company.test,reviewer,`+
				`claims\nsecond@external.test,reviewer,claims"}`,
		)
		require.Equal(t, 400, res.Code)
		require.NotContains(
			t,
			rosterRequest(g, "team-admin", "GET", path, "").Body.String(),
			"first@company.test",
		)
	}
	require.Equal(
		t,
		200,
		rosterRequest(
			g,
			"team-admin",
			"POST",
			path+"/add",
			`{"email":"person@PARTNER.TEST","role":"reviewer","group":"claims"}`,
		).Code,
	)
}

func TestAuthoringReviewGroupNames(t *testing.T) {
	g := membershipGateway(t)
	require.Equal(
		t,
		200,
		rosterRequest(g, "team-admin", "POST", groupsPath, `{"name":"Finance"}`).Code,
	)
	res := rosterRequest(
		g,
		"team-admin",
		"POST",
		"/api/v1/review/teams/team/members/add",
		`{"email":"new-user@example.test","role":"reviewer","group":"finance"}`,
	)
	require.Equal(t, 200, res.Code, res.Body.String())
	path := "/api/v1/studio/orgs/org/teams/team/review-groups"
	for _, actor := range []string{"editor", "team-admin"} {
		response := rosterRequest(g, actor, "GET", path, "")
		require.Equal(t, 200, response.Code, response.Body.String())
		require.JSONEq(t, `["finance"]`, response.Body.String())
	}
	for _, actor := range []string{"viewer", "other-team"} {
		require.Equal(t, 403, rosterRequest(g, actor, "GET", path, "").Code)
	}
	require.Equal(
		t,
		403,
		rosterRequest(
			g,
			"editor",
			"GET",
			"/api/v1/studio/orgs/other/teams/team/review-groups",
			"",
		).Code,
	)
}

const (
	groupsPath = "/api/v1/studio/orgs/org/teams/team/review-groups"
	rosterPath = "/api/v1/studio/orgs/org/teams/team/review-members"
)

func TestReviewGroupLifecycleAndScope(t *testing.T) {
	g := membershipGateway(t)
	request := func(actor, method, path, body string, status int) string {
		t.Helper()
		res := rosterRequest(g, actor, method, path, body)
		require.Equal(t, status, res.Code, "%s %s %s %s", actor, method, path, res.Body.String())
		return res.Body.String()
	}
	for _, name := range []string{
		"",
		"---",
		"  ",
		"Bad_name",
		"Bad/name",
		"Bad!",
		"12345678901234567",
		"Bad.name",
		"Bad+name",
	} {
		request("editor", "POST", groupsPath, `{"name":"`+name+`"}`, 400)
	}
	request("viewer", "POST", groupsPath, `{"name":"Claims"}`, 403)
	request(
		"editor",
		"POST",
		"/api/v1/studio/orgs/other/teams/team/review-groups",
		`{"name":"Claims"}`,
		403,
	)
	request("other-team", "GET", rosterPath, "", 403)
	require.Contains(
		t,
		request("editor", "POST", groupsPath, `{"name":"2026 Claims-A123"}`, 200),
		`"id":"g-2026-claims-a123"`,
	)
	request("editor", "POST", groupsPath, `{"name":"Claims"}`, 200)
	request("editor", "POST", groupsPath, `{"name":"CLAIMS"}`, 400)
	const manager = `{"email":"new-user@example.test","group":"claims","role":"review_manager",` +
		`"additional_groups":["g-2026-claims-a123"]}`
	request("viewer", "POST", rosterPath+"/add", manager, 403)
	request("editor", "POST", rosterPath+"/add", manager, 200)
	request("viewer", "PATCH", groupsPath, `{"id":"claims","archived":true}`, 403)
	request("viewer", "DELETE", rosterPath+"/new-user@example.test", "", 403)
	require.Contains(t, request("viewer", "GET", rosterPath, "", 200), "new-user@example.test")
	require.Contains(t, request("new-user", "GET", "/api/v1/review/me", "", 200), "review_manager")
	request("new-user", "GET", rosterPath, "", 403)
	const desk = "/api/v1/review/teams/team/members"
	request("new-user", "POST", desk+"/add", manager, 403)
	request("new-user", "DELETE", desk+"/new-user@example.test", "", 403)
	for _, op := range []string{"import", "preview"} {
		request(
			"new-user",
			"POST",
			desk+"/"+op,
			`{"csv":"email,role,group\nvalid@example.test,reviewer,`+
				`claims\nbad@example.test,reviewer,unknown"}`,
			400,
		)
		request(
			"new-user",
			"POST",
			desk+"/"+op,
			`{"csv":"email,role,group\nbad@example.test,review_manager,claims"}`,
			403,
		)
	}
	require.NotContains(t, request("new-user", "GET", desk, "", 200), "valid@example.test")
	const reviewer = `{"email":"member@example.test","group":"claims","role":"reviewer"}`
	request("new-user", "POST", desk+"/add", reviewer, 200)
	request(
		"new-user",
		"POST",
		desk+"/update",
		`{"email":"member@example.test","group":"claims","role":"reviewer",`+
			`"additional_groups":["unknown"]}`,
		400,
	)
	request(
		"new-user",
		"POST",
		desk+"/update",
		`{"email":"member@example.test","group":"g-2026-claims-a123","role":"reviewer"}`,
		200,
	)
	require.Contains(
		t,
		request("editor", "PATCH", groupsPath, `{"id":"claims","name":"Intake"}`, 200),
		`"id":"claims"`,
	)
	request("editor", "PATCH", groupsPath, `{"id":"claims","archived":true}`, 200)
	require.JSONEq(t, `["g-2026-claims-a123"]`, request("editor", "GET", groupsPath, "", 200))
	require.Contains(
		t,
		request("new-user", "GET", "/api/v1/review/me", "", 200),
		`"group":"claims"`,
	)
	request("new-user", "POST", desk+"/update", reviewer, 400)
	request("editor", "PATCH", groupsPath, `{"id":"claims","archived":false}`, 200)
	request("new-user", "POST", desk+"/update", reviewer, 200)
	request("editor", "DELETE", rosterPath+"/new-user@example.test", "", 200)
	request("new-user", "GET", desk, "", 403)
}
