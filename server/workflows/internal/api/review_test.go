package api

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestReviewAccessFiltersTeamGroupAndEvidence(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := context.Background()
	u := access.User{ID: "reviewer", Email: "person@example.test"}
	f.g.Verifier.(testVerifier)["review-only"] = u
	require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
		org := s.Orgs[f.org]
		team := org.Teams[f.team]
		team.Reviewers = map[string]access.ReviewMember{
			u.Email: {Email: u.Email, Subject: u.ID, Role: "reviewer", Group: "claims"},
		}
		org.Teams[f.team] = team
		s.Orgs[f.org] = org
		return nil
	}))
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	runs := tenant.server.modules.Runs
	_, err = runs.RecordRunStart(
		store.RunRecord{
			WorkflowID:     "review-fixture",
			TemporalRunID:  "test-run",
			Input:          map[string]any{"private": "unpublished-value"},
			TemporalStatus: "running",
		},
	)
	require.NoError(t, err)
	_, err = runs.UpdateRun(
		"review-fixture",
		"running",
		&model.RunState{
			WaitingApprovals: map[string]model.ApprovalGate{
				"ok": {
					TaskID:   "one:1",
					Group:    "claims",
					Prompt:   "Release order?",
					Evidence: "Receipt supplied",
				},
				"unrelated": {TaskID: "two:2", Group: "finance", Prompt: "Different group secret"},
			},
		},
	)
	require.NoError(t, err)
	endpoint := "/api/v1/review/teams/" + f.team + "/tasks"
	res := f.call("GET", endpoint, "review-only", "", nil)
	require.Equal(t, 200, res.Code)
	require.Contains(t, res.Body.String(), "Receipt supplied")
	require.NotContains(t, res.Body.String(), "unpublished-value")
	require.NotContains(t, res.Body.String(), "Different group")
	require.Equal(
		t,
		403,
		f.call("GET", "/api/v1/review/teams/other/tasks", "review-only", "", nil).Code,
	)
	require.Equal(t, 403, f.call("GET", endpoint, "admin", "", nil).Code)
	require.Equal(t, 401, f.call("GET", endpoint, "", "", nil).Code)
	for _, view := range []string{"unassigned", "due-soon", "overdue"} {
		require.Equal(t, 403, f.call("GET", endpoint+"?view="+view, "review-only", "", nil).Code)
	}
	require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
		team := s.Orgs[f.org].Teams[f.team]
		m := team.Reviewers[u.Email]
		m.Role = "review_manager"
		team.Reviewers[u.Email] = m
		return nil
	}))
	res = f.call("GET", endpoint+"?view=unassigned", "review-only", "", nil)
	require.Equal(t, 200, res.Code)
	require.Contains(t, res.Body.String(), "finance")
	require.NotContains(t, res.Body.String(), "Different group secret")
	require.NotContains(t, res.Body.String(), "Receipt supplied")
	req := httptest.NewRequest("POST", "/api/v1/studio/definitions", nil)
	req.Header.Set("Authorization", "Bearer review-only")
	req.Header.Set("X-Runloom-Team", f.team)
	res = httptest.NewRecorder()
	f.g.ServeHTTP(res, req)
	require.Equal(t, 403, res.Code)
}
