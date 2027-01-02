package services

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccessPolicy(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	defer backend.Close()
	for _, key := range []string{
		"RUNLOOM_AUTH_URL",
		"RUNLOOM_WORKFLOWS_URL",
		"RUNLOOM_MANAGEMENT_URL",
		"RUNLOOM_ASSISTANT_URL",
	} {
		t.Setenv(key, backend.URL)
	}
	gateway, err := NewGateway()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, token, team string
		want                      int
	}{
		{"GET", "auth/config", "", "", 204},
		{"POST", "auth/config", "ok", "t", 405},
		{"GET", "unknown", "ok", "t", 404},
		// A new service-owned route inherits the default team policy without
		// a second method/path registration in the gateway.
		{"GET", "studio/new-resource", "", "t", 401},
		{"GET", "studio/new-resource", "ok", "", 403},
		{"GET", "studio/new-resource", "ok", "t", 204},
		{"GET", "studio/orgs/o/teams/t/new-resource", "ok", "other", 403},
		{"GET", "studio/orgs/o/teams/t/new-resource", "ok", "", 204},
		{"POST", "studio/orgs/o/teams", "ok", "", 204},
		{"PATCH", "studio/orgs/o/teams/t", "ok", "other", 403},
		{"GET", "studio/definitions", "", "t", 401},
		{"GET", "studio/definitions", "ok", "", 403},
		{"GET", "studio/definitions", "ok", "t", 204},
		{"GET", "studio/definitions", "ok", "t,other", 403},
		{"GET", "studio/orgs/o/teams/t/connections", "ok", "", 204},
		{"GET", "studio/orgs/o/teams/t/connections", "", "", 401},
		{"GET", "studio/orgs/o/teams/t/connections", "ok", "other", 403},
		{"GET", "studio/assistant/config?org_id=o&team_id=t", "ok", "t", 204},
		{"GET", "studio/assistant/config?org_id=o&team_id=t", "ok", "other", 403},
		{"GET", "studio/prompts", "", "t", 401},
		{"GET", "review/teams/t/tasks", "", "", 401},
		{"GET", "platform/organizations", "", "", 401},
		{"GET", "studio/me", "ok", "", 204},
		{"GET", "studio/me", "duplicate", "", 401},
		{"DELETE", "studio/orgs/o/members/%2Fsales%40example.test", "ok", "", 204},
		{"DELETE", "review/teams/t/members/a%2F%2Fb@example.test", "ok", "t", 204},
		{"DELETE", "review/teams/t/members/a%2F.%2Fb@example.test", "ok", "t", 404},
		{"DELETE", "review/teams/../members/a%2Fb@example.test", "ok", "", 404},
		{"DELETE", "studio/orgs/o/members/sales%2Feu%40example.test", "ok", "", 204},
		{"DELETE", "studio/orgs/o/teams/t/members/sales%2feu@example.test", "ok", "t", 204},
		{"DELETE", "studio/orgs/o/teams/t/review-members/a%2Fb@example.test", "ok", "t", 204},
		{"DELETE", "review/teams/t/members/a%2Fb@example.test", "ok", "t", 204},
		{"DELETE", "review/teams/t/members/a%2Fb@example.test", "", "t", 401},
		{"DELETE", "review/teams/t/members/a%2Fb@example.test", "ok", "other", 403},
		{"DELETE", "review/teams/t%2Fx/members/u@example.test", "ok", "", 404},
		{"DELETE", "review/teams/t/members/a%2Fb", "ok", "t", 404},
		{"GET", "review/teams/t/members/a%2Fb@example.test", "ok", "t", 404},
		{"GET", "studio/definitions/x%2Fy", "ok", "t", 404},
		{"GET", "studio/definitions/../me", "ok", "t", 404},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tc.method, "/api/v1/"+tc.path, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		if tc.token == "duplicate" {
			r.Header.Add("Authorization", "Bearer extra")
		}
		if tc.team != "" {
			r.Header.Set("X-Runloom-Team", tc.team)
		}
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s got %d want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}
