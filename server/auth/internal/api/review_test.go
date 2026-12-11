package api

import (
	"testing"

	"github.com/itsneel/runloom/auth/internal/access"

	"github.com/stretchr/testify/require"
)

func TestSingleReviewMemberAndAccount(t *testing.T) {
	g := membershipGateway(t)
	const add = "/api/v1/review/teams/team/members/add"
	const member = `{"email":"NEW-USER@example.test","role":"reviewer","group":"claims"}`
	const manager = `{"email":"viewer@example.test","role":"review_manager","group":"claims"}`

	require.Equal(t, 403, rosterRequest(g, "editor", "POST", add, member).Code)
	require.Equal(t, 400, rosterRequest(g, "team-admin", "POST", add, `{"email":"new-user@example.test","role":"reviewer","group":"bad group"}`).Code)
	require.Equal(t, 200, rosterRequest(g, "team-admin", "POST", add, manager).Code)
	profile := rosterRequest(g, "viewer", "GET", "/api/v1/review/me", "")
	require.Equal(t, 200, profile.Code)
	require.Contains(t, profile.Body.String(), `"email":"viewer@example.test"`)
	require.Contains(t, profile.Body.String(), `"role":"review_manager"`)
	require.Equal(t, 403, rosterRequest(g, "viewer", "POST", add, manager).Code)
	require.Equal(t, 403, rosterRequest(g, "viewer", "POST", "/api/v1/review/teams/private/members/add", member).Code)

	for _, action := range []string{"added", "unchanged"} {
		response := rosterRequest(g, "viewer", "POST", add, member)
		require.Equal(t, 200, response.Code)
		require.Contains(t, response.Body.String(), `"action":"`+action+`"`)
	}
	require.Equal(t, 400, rosterRequest(g, "viewer", "POST", add, `{"email":"new-user@example.test","role":"reviewer","group":"finance"}`).Code)
	profile = rosterRequest(g, "new-user", "GET", "/api/v1/review/me", "")
	require.Contains(t, profile.Body.String(), `"group":"claims"`)
	require.Equal(t, 403, rosterRequest(g, "new-user", "POST", add, member).Code)
}

func TestReviewEnrollmentUsesTeamOrganizationDomains(t *testing.T) {
	g := membershipGateway(t)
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
	for _, email := range []string{"person@external.test", "person@sub.company.test", "person@notcompany.test", "person@example.test"} {
		res := rosterRequest(g, "team-admin", "POST", path+"/add", `{"email":"`+email+`","role":"reviewer","group":"claims"}`)
		require.Equal(t, 400, res.Code)
		require.Contains(t, res.Body.String(), "allowed domains")
	}
	for _, op := range []string{"preview", "import"} {
		res := rosterRequest(g, "team-admin", "POST", path+"/"+op, `{"csv":"email,role,group\nfirst@company.test,reviewer,claims\nsecond@external.test,reviewer,claims"}`)
		require.Equal(t, 400, res.Code)
		require.NotContains(t, rosterRequest(g, "team-admin", "GET", path, "").Body.String(), "first@company.test")
	}
	require.Equal(t, 200, rosterRequest(g, "team-admin", "POST", path+"/add", `{"email":"person@PARTNER.TEST","role":"reviewer","group":"claims"}`).Code)
}

func TestAuthoringReviewGroupNames(t *testing.T) {
	g := membershipGateway(t)
	res := rosterRequest(g, "team-admin", "POST", "/api/v1/review/teams/team/members/add", `{"email":"new-user@example.test","role":"reviewer","group":"finance"}`)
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
	require.Equal(t, 403, rosterRequest(g, "editor", "GET", "/api/v1/studio/orgs/other/teams/team/review-groups", "").Code)
}
