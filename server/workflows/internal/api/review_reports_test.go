package api

import (
	"context"
	"testing"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/stretchr/testify/require"
)

func TestReviewReportBoundaries(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := context.Background()
	user := access.User{ID: "sam", Email: "sam@example.test"}
	f.g.Verifier.(testVerifier)["review-only"] = user
	setRole := func(role string) {
		require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
			org := s.Orgs[f.org]
			team := org.Teams[f.team]
			team.Reviewers = map[string]access.ReviewMember{user.Email: {Subject: user.ID, Email: user.Email, Role: role, Group: "claims"}}
			org.Teams[f.team] = team
			s.Orgs[f.org] = org
			return nil
		}))
	}
	setRole("reviewer")
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	runs := tenant.server.modules.Runs
	for _, id := range []string{"old", "new"} {
		_, err = runs.RecordRunStart(store.RunRecord{WorkflowID: id, TemporalRunID: "run-" + id, DefinitionVersion: 1, TemporalStatus: "running"})
		require.NoError(t, err)
		state := &model.RunState{ReviewGroups: map[string]bool{"claims": true, "legal": true},
			WaitingApprovals: map[string]model.ApprovalGate{"p": {TaskID: "p", Group: "claims", Evidence: "secret evidence"}}}
		if id == "new" {
			for _, actor := range []string{"sam", "other", "legal"} {
				group := "claims"
				if actor == "legal" {
					group = "legal"
				}
				state.ReviewActivity = append(state.ReviewActivity,
					model.ReviewActivity{Action: "open", Task: actor, Group: group, At: "2026-12-10T10:00:00Z"},
					model.ReviewActivity{Action: "claim", Task: actor, Group: group, Actor: actor, At: "2026-12-10T10:01:00Z", ClaimUntil: "2026-12-10T10:16:00Z"},
					model.ReviewActivity{Action: "approve", Task: actor, Group: group, Actor: actor, At: "2026-12-10T10:02:00Z"})
			}
		}
		_, err = runs.UpdateRun(id, "running", state)
		require.NoError(t, err)
	}
	endpoint := "/api/v1/review/teams/" + f.team + "/reports?scope="
	get := func(scope string) string {
		res := f.call("GET", endpoint+scope, "review-only", "", nil)
		require.Equal(t, 200, res.Code, res.Body.String())
		require.NotContains(t, res.Body.String(), "secret evidence")
		require.NotContains(t, res.Body.String(), "run-old")
		return res.Body.String()
	}
	mine := get("mine&actor=other")
	require.Contains(t, mine, "run-new")
	require.NotContains(t, mine, "other")
	require.NotContains(t, mine, "legal")
	require.Contains(t, mine, "first_claim")
	require.Equal(t, 403, f.call("GET", endpoint+"team", "review-only", "", nil).Code)
	require.Equal(t, 403, f.call("GET", endpoint+"mine", "admin", "", nil).Code)
	require.Equal(t, 422, f.call("GET", endpoint+"mine&offset=invalid", "review-only", "", nil).Code)
	require.Equal(t, 403, f.call("GET", "/api/v1/review/teams/other/reports?scope=mine", "review-only", "", nil).Code)
	setRole("review_manager")
	team := get("team")
	require.Contains(t, team, user.Email)
	require.Contains(t, team, "legal")
	require.Contains(t, team, "other")
	require.NotContains(t, get("mine"), "other")
}

func TestReportHandoffExpiryAndClosedRuns(t *testing.T) {
	now := time.Now().UTC()
	at := func(min int) string { return now.Add(time.Duration(min) * time.Minute).Format(time.RFC3339Nano) }
	r := store.RunRecord{TemporalRunID: "r", TemporalStatus: "running", State: &model.RunState{ReviewActivity: []model.ReviewActivity{
		{Action: "open", Group: "a", Task: "1", At: at(-30)},
		{Action: "claim", Group: "a", Task: "1", Actor: "a", At: at(-24), ClaimUntil: at(-9)},
		{Action: "escalate", Group: "a", Task: "1", At: at(-19)},
		{Action: "open", Group: "b", Task: "1", At: at(-19)},
		{Action: "claim", Group: "b", Task: "1", Actor: "b", At: at(-16), ClaimUntil: at(-1)},
		{Action: "save-draft", Group: "b", Task: "1", Actor: "b", At: at(-15)},
	}}}
	rows := reviewVisits(r, now)
	require.Len(t, rows, 2)
	require.Equal(t, "escalate", rows[0].Outcome)
	require.Equal(t, "a", rows[0].Reviewer)
	require.Empty(t, rows[1].Reviewer)
	require.False(t, rows[1].Draft)
	require.True(t, reviewVisits(r, now.Add(-2*time.Minute))[1].Draft)
	r.TemporalStatus = "terminated"
	require.Equal(t, "closed", reviewVisits(r, now)[1].Outcome)
	r.State.ReviewLogFull = true
	require.Empty(t, reviewVisits(r, now))
}
