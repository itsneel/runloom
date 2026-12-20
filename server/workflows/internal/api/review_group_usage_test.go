package api

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestReviewUsageDeduplicatesVersionsAndHandoffs(t *testing.T) {
	usage := reviewUsage{}
	step := model.Step{
		ReviewGroup:    "claims",
		ReviewDeadline: &model.ReviewDeadline{EscalateTo: "lead"},
	}
	d := model.Definition{
		ID: "a",
		SignalHandlers: []model.SignalHandler{
			{
				Steps: []model.Step{
					{Branches: []model.Branch{{Steps: []model.Step{{Then: []model.Step{step}}}}}},
				},
			},
		},
	}
	usage.record(d)
	d.Version = 2
	usage.record(d)
	usage.record(model.Definition{ID: "b", Steps: []model.Step{{ReviewGroup: "claims"}}})
	if len(usage["claims"]) != 2 || len(usage["lead"]) != 1 || len(usage) != 2 {
		t.Fatalf("unexpected usage: %v", usage)
	}
}

func TestReviewGroupUsageRequiresRosterAccess(t *testing.T) {
	f := newConsumerFixture(t)
	url := "/api/v1/review/teams/" + f.team + "/review-group-usage"
	require.Equal(t, 401, f.call("GET", url, "", "", nil).Code)
	require.Equal(t, 404, f.call("POST", url, "admin", "", nil).Code)
	require.JSONEq(t, "{}", f.call("GET", url, "admin", "", nil).Body.String())

	user := access.User{ID: "lead", Email: "lead@example.test"}
	f.g.Verifier.(testVerifier)["lead"] = user
	member := access.ReviewMember{
		Email:   user.Email,
		Subject: user.ID,
		Role:    "review_manager",
		Group:   "claims",
	}
	save := func() {
		require.NoError(t, f.directory.Update(t.Context(), func(s *access.State) error {
			org := s.Orgs[f.org]
			team := org.Teams[f.team]
			team.ReviewGroups = map[string]access.ReviewGroup{
				"archived": {Archived: true},
				"empty":    {ID: "empty"},
			}
			team.Reviewers = map[string]access.ReviewMember{user.Email: member}
			org.Teams[f.team] = team
			return nil
		}))
	}
	save()
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	d, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	d.Version = 0
	d.Steps = []model.Step{
		{ID: "check", Type: "approval", Prompt: "Check", ReviewGroup: "claims"},
		{ID: "again", Type: "approval", Prompt: "Check", ReviewGroup: "claims"},
		{ID: "old", Type: "approval", Prompt: "Check", ReviewGroup: "archived"},
		{ID: "other", Type: "approval", Prompt: "Check", ReviewGroup: "unknown"},
	}
	_, err = tenant.backend.SaveDraft(d)
	require.NoError(t, err)
	for _, actor := range []string{"admin", "lead"} {
		res := f.call("GET", url, actor, "", nil)
		require.Equal(t, 200, res.Code, res.Body.String())
		require.JSONEq(t, `{"claims":1, "empty":0}`, res.Body.String())
		require.Equal(
			t,
			403,
			f.call("GET", "/api/v1/review/teams/other/review-group-usage", actor, "", nil).Code,
		)
	}
	member.Disabled = true
	save()
	require.Equal(t, 403, f.call("GET", url, "lead", "", nil).Code)
	member.Disabled = false
	member.Subject = "other"
	save()
	require.Equal(t, 403, f.call("GET", url, "lead", "", nil).Code)
	member.Subject = user.ID
	member.Role = "reviewer"
	save()
	require.Equal(t, 403, f.call("GET", url, "lead", "", nil).Code)
}
