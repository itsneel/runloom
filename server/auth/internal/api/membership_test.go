package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

type rosterVerifier map[string]access.User

func (v rosterVerifier) Verify(_ context.Context, token string) (access.User, error) {
	if user, ok := v[token]; ok {
		return user, nil
	}
	return access.User{}, errors.New("invalid test identity")
}

func membershipGateway(t *testing.T) *Gateway {
	t.Helper()
	repo, err := access.Open(t.Context(), "file", "", "", t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, repo.Close(context.Background())) })
	directory := &access.Directory{Repo: repo}
	users := rosterVerifier{}
	for _, id := range []string{
		"owner",
		"org-admin",
		"team-admin",
		"editor",
		"viewer",
		"other-team",
		"outsider",
		"new-user",
	} {
		users[id] = access.User{ID: id, Email: id + "@example.test"}
	}
	require.NoError(t, directory.Update(t.Context(), func(s *access.State) error {
		members := map[string]access.Member{}
		team := map[string]access.Member{}
		for id, user := range users {
			s.Users[id] = user
			if id == "outsider" || id == "new-user" {
				continue
			}
			role := "member"
			if id == "owner" {
				role = "owner"
			} else if id == "org-admin" {
				role = "admin"
			}
			members[user.Email] = access.Member{Email: user.Email, UserID: id, Role: role}
			if id == "editor" || id == "viewer" || id == "team-admin" {
				role = id
				if id == "team-admin" {
					role = "admin"
				}
				team[user.Email] = access.Member{Email: user.Email, UserID: id, Role: role}
			}
		}
		// Effective organization access overrides, without duplicating this row.
		team[users["owner"].Email] = access.Member{
			Email:  users["owner"].Email,
			UserID: "owner",
			Role:   "viewer",
		}
		s.Orgs["org"] = access.Organization{
			ID:      "org",
			Name:    "Example",
			Members: members,
			Teams: map[string]access.Team{
				"team": {ID: "team", Name: "Engineering", Members: team},
				"private": {
					ID:   "private",
					Name: "Private",
					Members: map[string]access.Member{
						users["other-team"].Email: {
							Email:  users["other-team"].Email,
							UserID: "other-team",
							Role:   "editor",
						},
					},
				},
			},
		}
		s.Orgs["other-org"] = access.Organization{
			ID:   "other-org",
			Name: "Other",
			Members: map[string]access.Member{
				users["outsider"].Email: {
					Email:  users["outsider"].Email,
					UserID: "outsider",
					Role:   "member",
				},
			},
			Teams: map[string]access.Team{},
		}
		return nil
	}))
	gateway := NewServiceGateway(directory, users, access.Config{ClientID: "studio"}, nil)
	t.Cleanup(gateway.Close)
	return gateway
}

func rosterRequest(g *Gateway, actor, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if actor != "" {
		request.Header.Set("Authorization", "Bearer "+actor)
	}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	g.ServeHTTP(response, request)
	return response
}

func TestTeamRosterReadPermissions(t *testing.T) {
	g := membershipGateway(t)
	path := "/api/v1/studio/orgs/org/teams/team/members"
	for _, actor := range []string{"owner", "org-admin", "team-admin", "editor", "viewer"} {
		t.Run(actor, func(t *testing.T) {
			response := rosterRequest(g, actor, "GET", path, "")
			require.Equal(t, 200, response.Code, response.Body.String())
			var members []struct {
				access.Member
				Inherited bool `json:"inherited"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &members))
			require.Len(t, members, 5)
			emails := []string{}
			for _, member := range members {
				emails = append(emails, member.Email)
				inherited := member.UserID == "owner" || member.UserID == "org-admin"
				require.Equal(t, inherited, member.Inherited)
				if inherited {
					require.Equal(t, "admin", member.Role)
				}
			}
			require.IsIncreasing(t, emails)
		})
	}
	for _, actor := range []string{"other-team", "outsider", "new-user"} {
		require.Equal(t, 403, rosterRequest(g, actor, "GET", path, "").Code)
	}
	require.Equal(t, 401, rosterRequest(g, "", "GET", path, "").Code)
	require.Equal(
		t,
		403,
		rosterRequest(g, "editor", "GET", "/api/v1/studio/orgs/org/teams/private/members", "").Code,
	)
	require.Equal(
		t,
		403,
		rosterRequest(
			g,
			"editor",
			"GET",
			"/api/v1/studio/orgs/other-org/teams/team/members",
			"",
		).Code,
	)
	require.Equal(
		t,
		403,
		rosterRequest(g, "editor", "GET", "/api/v1/studio/orgs/org/members", "").Code,
	)
}

func TestRosterVisibilityDoesNotGrantWritePermissions(t *testing.T) {
	g := membershipGateway(t)
	for _, actor := range []string{"editor", "viewer"} {
		path := "/api/v1/studio/orgs/org/teams/team/members"
		require.Equal(
			t,
			403,
			rosterRequest(
				g,
				actor,
				"POST",
				path,
				`{"email":"viewer@example.test","role":"admin"}`,
			).Code,
		)
		require.Equal(
			t,
			403,
			rosterRequest(g, actor, "DELETE", path+"/viewer@example.test", "").Code,
		)
		require.Equal(
			t,
			403,
			rosterRequest(
				g,
				actor,
				"POST",
				"/api/v1/studio/orgs/org/teams",
				`{"name":"Unauthorized team"}`,
			).Code,
		)
	}
	require.Equal(
		t,
		200,
		rosterRequest(
			g,
			"team-admin",
			"POST",
			"/api/v1/studio/orgs/org/teams/team/members",
			`{"email":"viewer@example.test","role":"editor"}`,
		).Code,
	)
}

func TestOrganizationCreationPermissions(t *testing.T) {
	for _, tc := range []struct {
		actor  string
		status int
	}{
		{"owner", 400},
		{"org-admin", 400},
		{"new-user", 201},
		{"team-admin", 403},
		{"editor", 403},
		{"viewer", 403},
		{"outsider", 403},
		{"", 401},
	} {
		t.Run(tc.actor, func(t *testing.T) {
			g := membershipGateway(t)
			response := rosterRequest(
				g,
				tc.actor,
				"POST",
				"/api/v1/studio/orgs",
				`{"name":"Separate organization"}`,
			)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			state, _, err := g.Directory.Repo.Read(t.Context())
			require.NoError(t, err)
			count := 2
			if tc.status == 201 {
				count++
			}
			require.Len(t, state.Orgs, count)
		})
	}
}

func TestRenameTeam(t *testing.T) {
	g := membershipGateway(t)
	path := "/api/v1/studio/orgs/org/teams/team"
	for _, actor := range []string{"editor", "viewer", "other-team", "outsider"} {
		require.Equal(t, 403, rosterRequest(g, actor, "PATCH", path, `{"name":"Wrong"}`).Code)
	}
	require.Equal(t, 401, rosterRequest(g, "", "PATCH", path, `{"name":"Wrong"}`).Code)
	require.Equal(
		t,
		403,
		rosterRequest(
			g,
			"team-admin",
			"PATCH",
			"/api/v1/studio/orgs/org/teams/private",
			`{"name":"Wrong"}`,
		).Code,
	)
	require.Equal(
		t,
		403,
		rosterRequest(
			g,
			"owner",
			"PATCH",
			"/api/v1/studio/orgs/other-org/teams/team",
			`{"name":"Wrong"}`,
		).Code,
	)
	for _, name := range []string{"  ", strings.Repeat("a", 121)} {
		require.Equal(
			t,
			400,
			rosterRequest(g, "team-admin", "PATCH", path, `{"name":"`+name+`"}`).Code,
		)
	}
	before, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	for _, actor := range []string{"team-admin", "org-admin", "owner"} {
		payload := `{"name":"  Team ` + actor + ` "}`
		for i := 0; i < 2; i++ {
			res := rosterRequest(g, actor, "PATCH", path, payload)
			require.Equal(t, 200, res.Code, res.Body.String())
		}
	}
	after, _, err := g.Directory.Repo.Read(t.Context())
	require.NoError(t, err)
	expected := before.Orgs["org"].Teams["team"]
	expected.Name = "Team owner"
	require.Equal(t, expected, after.Orgs["org"].Teams["team"])
	require.Equal(t, before.Orgs["org"].Teams["private"], after.Orgs["org"].Teams["private"])
	events := after.Events[len(before.Events):]
	require.Len(t, events, 3)
	require.Equal(t, "team.renamed", events[0].Action)
	require.Equal(t, "team-admin", events[0].Actor)
	require.Equal(t, "team", events[0].Target)
	require.Equal(t, "Engineering", events[0].OldName)
	require.Equal(t, "Team team-admin", events[0].NewName)
}

func TestBulkTeamInvitations(t *testing.T) {
	g := membershipGateway(t)
	ctx := t.Context()
	path := "/api/v1/studio/orgs/org/teams/team"
	candidates := path + "/member-candidates"
	bulk := path + "/members/bulk"
	for _, actor := range []string{"editor", "viewer", "other-team", "outsider"} {
		require.Equal(t, 403, rosterRequest(g, actor, "GET", candidates, "").Code)
		require.Equal(
			t,
			403,
			rosterRequest(
				g,
				actor,
				"POST",
				bulk,
				`{"emails":["other-team@example.test"],"role":"editor"}`,
			).Code,
		)
	}
	require.Equal(
		t,
		403,
		rosterRequest(
			g,
			"team-admin",
			"GET",
			"/api/v1/studio/orgs/other-org/teams/team/member-candidates",
			"",
		).Code,
	)
	require.Equal(t, 401, rosterRequest(g, "", "GET", candidates, "").Code)
	require.JSONEq(
		t,
		`{"emails":["other-team@example.test"]}`,
		rosterRequest(g, "team-admin", "GET", candidates, "").Body.String(),
	)
	for _, body := range []string{
		`{"emails":["other-team@example.test","outside@example.test"],"role":"editor"}`,
		`{"emails":[],"role":"editor"}`,
		`{"emails":["other-team@example.test"],"role":"owner"}`,
	} {
		require.Equal(t, 400, rosterRequest(g, "team-admin", "POST", bulk, body).Code)
	}
	state, _, err := g.Directory.Repo.Read(ctx)
	require.NoError(t, err)
	require.Empty(t, state.TeamInvitations)
	body := `{"emails":["other-team@example.test","OTHER-TEAM@example.test",` +
		`"viewer@example.test","owner@example.test"],"role":"editor"}`
	require.JSONEq(
		t,
		`{"added":1}`,
		rosterRequest(g, "team-admin", "POST", bulk, body).Body.String(),
	)
	require.JSONEq(
		t,
		`{"added":0}`,
		rosterRequest(g, "team-admin", "POST", bulk, body).Body.String(),
	)
	require.JSONEq(
		t,
		`{"emails":[]}`,
		rosterRequest(g, "team-admin", "GET", candidates, "").Body.String(),
	)
	state, _, err = g.Directory.Repo.Read(ctx)
	require.NoError(t, err)
	require.Len(t, state.TeamInvitations, 1)
	require.Equal(t, "viewer", state.Orgs["org"].Teams["team"].Members["viewer@example.test"].Role)
	require.Equal(
		t,
		200,
		rosterRequest(
			g,
			"team-admin",
			"POST",
			path+"/members",
			`{"email":"other-team@example.test","role":"admin"}`,
		).Code,
	)
	state, _, err = g.Directory.Repo.Read(ctx)
	require.NoError(t, err)
	require.Len(t, state.TeamInvitations, 1)
	require.Equal(
		t,
		200,
		rosterRequest(g, "team-admin", "DELETE", path+"/members/other-team@example.test", "").Code,
	)
	state, _, err = g.Directory.Repo.Read(ctx)
	require.NoError(t, err)
	require.Empty(t, state.TeamInvitations)
	require.Equal(
		t,
		200,
		rosterRequest(
			g,
			"team-admin",
			"POST",
			path+"/members",
			`{"email":"other-team@example.test","role":"viewer"}`,
		).Code,
	)
	state, _, err = g.Directory.Repo.Read(ctx)
	require.NoError(t, err)
	require.Len(t, state.TeamInvitations, 1)
}

func TestOrganizationTeamLimitResponse(t *testing.T) {
	g := membershipGateway(t)
	t.Setenv("RUNLOOM_MAX_TEAMS_PER_ORGANIZATION", "3")
	const path = "/api/v1/studio/orgs/org/teams"
	const body = `{"name":"Support"}`
	require.Equal(t, 201, rosterRequest(g, "org-admin", "POST", path, body).Code)
	require.Equal(t, 403, rosterRequest(g, "team-admin", "POST", path, body).Code)
	response := rosterRequest(g, "owner", "POST", path, body)
	require.Equal(t, 400, response.Code)
	require.Contains(t, response.Body.String(), "maximum 3")
}
