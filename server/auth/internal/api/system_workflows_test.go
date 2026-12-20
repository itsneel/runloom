package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/store"
)

func TestSystemWorkflowsOnlyPlatformAdmins(t *testing.T) {
	const path = "/api/v1/platform/system-workflows"
	g := membershipGateway(t)
	grant := func(role string) {
		require.NoError(t, g.Directory.Update(t.Context(), func(s *access.State) error {
			s.PlatformRoles = map[string]string{"outsider": role, "viewer": access.PlatformStaff}
			return nil
		}))
	}
	grant(access.PlatformAdmin)
	get := func(actor, p string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path+p, nil)
		req.Header.Set("Authorization", "Bearer "+actor)
		req.Header.Set("X-Runloom-Team", "private")
		req.Header.Set("X-Runloom-Role", "platform_admin")
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		return w
	}
	for _, p := range []string{"", "/team/runs"} {
		for _, actor := range []string{"viewer", "team-admin", "org-admin", "owner", "editor"} {
			require.Equal(t, 403, get(actor, p).Code, actor)
		}
		require.Equal(t, 401, get("machine", p).Code)
		require.Equal(t, 503, get("outsider", p).Code)
	}
	g.SystemWorkflows = func(_ context.Context, q SystemQuery, out any) error {
		if q.Org != "org" {
			return errors.New("wrong organization")
		}
		if q.Team == "private" {
			return store.ErrNotFound
		}
		if q.History {
			if q.Since == nil || time.Since(*q.Since) < time.Hour ||
				time.Since(*q.Since) > time.Hour+time.Minute {
				return errors.New("unexpected default window")
			}
			if q.Before == nil {
				return errors.New("sensitive upstream failure")
			}
			return json.Unmarshal(
				[]byte(
					`{"items":[{"run_id":"one","status":"failed","payload":"secret",`+
						`"failure":"raw detail"}]}`,
				),
				out,
			)
		}
		return json.Unmarshal(
			[]byte(`{"id":"one","team":"forged","notes":"secret","paused":true}`),
			out,
		)
	}
	response := get("outsider", "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(
		t,
		`{"items":[{"id":"one","team":"Engineering","organization":"Example",`+
			`"team_id":"team","paused":true,"interval_seconds":0}],"total_teams":2,`+
			`"limit":20,"offset":0,"unavailable":0}`,
		response.Body.String(),
	)
	require.Equal(t, 400, get("outsider", "?offset=-1").Code)
	require.Equal(t, 400, get("outsider", "/team/runs?before=bad").Code)
	require.Equal(t, 400, get("outsider", "/team/runs?window=1m").Code)
	require.Equal(t, 404, get("outsider", "/missing/runs").Code)
	require.Equal(t, 404, get("outsider", "/private/runs").Code)
	require.Equal(t, 405, rosterRequest(g, "outsider", "POST", path, "").Code)
	result := get("outsider", "/team/runs")
	require.Equal(t, 503, result.Code)
	require.NotContains(t, result.Body.String(), "sensitive")
	result = get("outsider", "/team/runs?before=2026-12-15T15:40:00Z")
	require.Equal(t, 200, result.Code)
	require.Contains(t, result.Body.String(), "one")
	require.NotContains(t, result.Body.String(), "secret")
	require.NotContains(t, result.Body.String(), "raw detail")
	g.PlatformVerifier = rosterVerifier{}
	require.Equal(t, 403, get("outsider", "").Code)
	g.PlatformVerifier = nil
	grant(access.PlatformStaff)
	require.Equal(t, 403, get("outsider", "").Code)
	require.Equal(t, 403, get("outsider", "/team/runs").Code)
}
