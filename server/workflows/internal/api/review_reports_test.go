package api

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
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
			team.Reviewers = map[string]access.ReviewMember{
				user.Email: {Subject: user.ID, Email: user.Email, Role: role, Group: "claims"},
			}
			org.Teams[f.team] = team
			s.Orgs[f.org] = org
			return nil
		}))
	}
	setRole("reviewer")
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	runs := tenant.server.modules.Runs
	cutoff := reportCutoff(time.Now().Add(24 * time.Hour))
	at := func(minutes int) string {
		return cutoff.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339Nano)
	}
	for _, id := range []string{"old", "new"} {
		_, err = runs.RecordRunStart(
			store.RunRecord{
				WorkflowID:        id,
				TemporalRunID:     "run-" + id,
				DefinitionVersion: 1,
				TemporalStatus:    "running",
			},
		)
		require.NoError(t, err)
		state := &model.RunState{
			ReviewGroups: map[string]bool{"claims": true, "legal": true},
			WaitingApprovals: map[string]model.ApprovalGate{
				"p": {TaskID: "p", Group: "claims", Evidence: "secret evidence"},
			},
		}
		if id == "new" {
			for _, actor := range []string{"sam", "other", "legal"} {
				group := "claims"
				if actor == "legal" {
					group = "legal"
				}
				state.ReviewActivity = append(
					state.ReviewActivity,
					model.ReviewActivity{Action: "open", Task: actor, Group: group, At: at(-30)},
					model.ReviewActivity{
						Action:     "claim",
						Task:       actor,
						Group:      group,
						Actor:      actor,
						At:         at(-29),
						ClaimUntil: at(-14),
					},
					model.ReviewActivity{
						Action: "approve",
						Task:   actor,
						Group:  group,
						Actor:  actor,
						At:     at(-28),
					},
				)
			}
		}
		_, err = runs.UpdateRun(id, "running", state)
		require.NoError(t, err)
	}
	detail := f.call(
		"GET",
		"/api/v1/review/teams/"+f.team+"/runs/new?run=run-new",
		"review-only",
		"",
		nil,
	)
	require.Equal(t, 200, detail.Code)
	require.Contains(t, detail.Body.String(), `"action":"claim"`)
	require.NotContains(t, detail.Body.String(), "legal")
	require.Equal(
		t,
		404,
		f.call(
			"GET",
			"/api/v1/review/teams/"+f.team+"/runs/new?run=run-old",
			"review-only",
			"",
			nil,
		).Code,
	)
	endpoint := "/api/v1/review/teams/" + f.team + "/reports?scope="
	get := func(scope string) string {
		res := f.call("GET", endpoint+scope, "review-only", "", nil)
		require.Equal(t, 200, res.Code, res.Body.String())
		require.NotContains(t, res.Body.String(), "secret evidence")
		require.NotContains(t, res.Body.String(), "run-old")
		return res.Body.String()
	}
	require.Contains(t, get("mine"), `"ready":false`)
	// The API cannot generate data even when the underlying run is available.
	require.NotContains(t, get("mine"), "run-new")
	roster := map[string]access.ReviewMember{user.Email: {Subject: user.ID}}
	require.NoError(t, tenant.server.buildReviewReport(ctx, f.team, roster, cutoff))
	mine := get("mine&actor=other")
	require.Contains(t, mine, `"resolution_ms":120000`)
	require.Contains(t, mine, `"queue_ms":60000`)
	require.Contains(t, mine, "run-new")
	require.NotContains(t, mine, "other")
	require.NotContains(t, mine, "legal")
	require.Contains(t, mine, "first_claim")
	// The underlying state can change without changing either report until the next publication.
	_, err = runs.UpdateRun("new", "completed", &model.RunState{Status: "completed"})
	require.NoError(t, err)
	require.NoError(t, tenant.server.buildReviewReport(ctx, f.team, roster, cutoff))
	require.JSONEq(t, mine, get("mine"))
	require.Equal(t, 403, f.call("GET", endpoint+"team", "review-only", "", nil).Code)
	require.Equal(t, 403, f.call("GET", endpoint+"mine", "admin", "", nil).Code)
	require.Equal(
		t,
		422,
		f.call("GET", endpoint+"mine&offset=invalid", "review-only", "", nil).Code,
	)
	require.Equal(
		t,
		403,
		f.call("GET", "/api/v1/review/teams/other/reports?scope=mine", "review-only", "", nil).Code,
	)
	setRole("review_manager")
	team := get("team")
	require.Contains(t, team, user.Email)
	require.Contains(t, team, "legal")
	require.Contains(t, team, "other")
	require.NotContains(t, get("mine"), "other")
}

func TestReportHandoffExpiryAndClosedRuns(t *testing.T) {
	now := time.Now().UTC()
	at := func(min int) string {
		return now.Add(time.Duration(min) * time.Minute).Format(time.RFC3339Nano)
	}
	r := store.RunRecord{
		TemporalRunID:  "r",
		TemporalStatus: "running",
		State: &model.RunState{ReviewActivity: []model.ReviewActivity{
			{Action: "open", Group: "a", Task: "1", At: at(-30)},
			{Action: "claim", Group: "a", Task: "1", Actor: "a", At: at(-24), ClaimUntil: at(-9)},
			{Action: "escalate", Group: "a", Task: "1", At: at(-19)},
			{Action: "open", Group: "b", Task: "1", At: at(-19)},
			{Action: "claim", Group: "b", Task: "1", Actor: "b", At: at(-16), ClaimUntil: at(-1)},
			{Action: "save-draft", Group: "b", Task: "1", Actor: "b", At: at(-15)},
		}},
	}
	rows := reviewVisits(r, now)
	require.Len(t, rows, 2)
	require.Equal(t, "escalate", rows[0].Outcome)
	require.Equal(t, "a", rows[0].Reviewer)
	require.Empty(t, rows[1].Reviewer)
	require.False(t, rows[1].Draft)
	require.True(t, reviewVisits(r, now.Add(-2*time.Minute))[1].Draft)
	r.TemporalStatus = "terminated"
	completed := at(0)
	r.CompletedAt = &completed
	require.Empty(t, reviewVisits(r, now.Add(-2*time.Minute))[1].Outcome)
	require.Equal(t, "closed", reviewVisits(r, now)[1].Outcome)
	r.State.ReviewLogFull = true
	require.Empty(t, reviewVisits(r, now))
}

func TestDailyReviewCutoff(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return v
	}
	midnight := at("2026-12-17T00:00:00+05:30")
	cutoff := reportCutoff(midnight.Add(14 * time.Hour))
	require.True(t, midnight.Add(-time.Nanosecond).Equal(cutoff))
	r := store.RunRecord{
		TemporalRunID:  "x",
		TemporalStatus: "completed",
		State: &model.RunState{ReviewActivity: []model.ReviewActivity{
			{Action: "open", Task: "a", Group: "g", At: "2026-12-16T23:59:00+05:30"},
			{
				Action:     "claim",
				Task:       "a",
				Group:      "g",
				At:         "2026-12-16T23:59:01+05:30",
				Actor:      "person",
				ClaimUntil: "2026-12-17T00:14:01+05:30",
			},
			{
				Action: "approve",
				Task:   "a",
				Group:  "g",
				At:     "2026-12-17T00:00:00+05:30",
				Actor:  "person",
			},
			{Action: "open", Task: "b", Group: "g", At: "2026-12-17T00:01:00+05:30"},
		}},
	}
	rows := reviewVisits(r, cutoff)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].Outcome)
	require.Equal(t, "person", rows[0].Reviewer)
	require.Equal(t, "approve", reviewVisits(r, cutoff.Add(24*time.Hour))[0].Outcome)
}
