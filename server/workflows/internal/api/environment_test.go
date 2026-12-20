package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestEnvironmentAPIAndRunSnapshot(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := t.Context()
	people := f.g.Verifier.(testVerifier)
	for _, role := range []string{"editor", "viewer"} {
		person := access.User{ID: role, Email: role + "@example.test"}
		people[role] = person
		_, err := f.directory.Bind(ctx, person)
		require.NoError(t, err)
		require.NoError(
			t,
			f.directory.SetMember(ctx, people["admin"], f.org, "", person.Email, "member", false),
		)
		require.NoError(
			t,
			f.directory.SetMember(ctx, people["admin"], f.org, f.team, person.Email, role, false),
		)
	}
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	s := tenant.server
	team := f.team
	call := func(method, path, body, role string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/studio/environment"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+role)
		r.Header.Set("X-Runloom-Team", team)
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	call("PUT", "/SIZE", `{"value":5}`, "viewer", 403)
	call("PUT", "/SIZE", `{"value":5}`, "editor", 200)
	call("PUT", "/SIZE", `{"value":6}`, "editor", 403)
	require.JSONEq(t, `{"SIZE":5}`, call("GET", "", "", "editor", 200))
	call("PUT", "/SIZE", `{}`, "admin", 400)
	call("PUT", "/SIZE", `{"value":5}`, "admin", 200)
	call("PUT", "/OTHER", `{"value":null}`, "admin", 200)
	require.JSONEq(t, `{"SIZE":5,"OTHER":null}`, call("GET", "", "", "viewer", 200))
	team, err = f.directory.CreateTeam(ctx, people["admin"], f.org, "Production")
	require.NoError(t, err)
	require.JSONEq(t, "{}", call("GET", "", "", "admin", 200))
	call("GET", "", "", "editor", 403)
	team = f.team
	call("PUT", "/SERVICE", `{"value":"https://orders.example.test/api"}`, "editor", 200)
	const toggle = "/SERVICE/private-access"
	const enable = `{"host":"orders.example.test","enabled":true}`
	call("PUT", toggle, enable, "viewer", 403)
	call("PUT", toggle, enable, "editor", 403)
	call("PUT", toggle, enable, "admin", 200)
	call("PUT", "/SERVICE", `{"value":"https://orders.example.test/new"}`, "admin", 200)
	require.Contains(
		t,
		call("GET", "?include_private_access=true", "", "editor", 200),
		`"private_http_hosts":{"SERVICE":"orders.example.test"}`,
	)
	require.NotContains(t, call("GET", "", "", "editor", 200), "private_http_hosts")
	call("PUT", toggle, `{"host":"orders.example.test","enabled":false}`, "admin", 200)
	require.Contains(
		t,
		call("GET", "?include_private_access=true", "", "admin", 200),
		`"private_http_hosts":{}`,
	)
	call("PUT", toggle, enable, "admin", 200)
	call("PUT", "/SERVICE", `{"value":"https://other.example.test"}`, "admin", 200)
	call("PUT", toggle, enable, "admin", 409)
	require.Contains(
		t,
		call("GET", "?include_private_access=true", "", "admin", 200),
		`"private_http_hosts":{}`,
	)
	call("DELETE", "/SERVICE", "", "admin", 200)
	request := httptest.NewRequest("POST", "/", nil)
	def := model.Definition{
		SchemaVersion: "1.0",
		ID:            "orders",
		Name:          "Orders",
		Steps:         []model.Step{{ID: "wait", Type: "wait", Seconds: 1}},
		Output:        "${env.SIZE}",
	}
	first, err := s.prepareRun(request, def, map[string]any{"env": map[string]any{"SIZE": 999}})
	require.NoError(t, err)
	schedule, err := s.prepareRunSnapshots(request, def, nil, true)
	require.NoError(t, err)
	require.Nil(t, schedule.Env)
	require.Equal(t, []string{"env.SIZE"}, schedule.ScheduledEnvironment.Paths)
	call("PUT", "/SIZE", `{"value":100}`, "admin", 200)
	second, err := s.prepareRun(request, def, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"SIZE": float64(5)}, first.Env)
	require.Equal(t, map[string]any{"SIZE": float64(100)}, second.Env)
	call("DELETE", "/SIZE", "", "editor", 403)
	call("DELETE", "/SIZE", "", "admin", 200)
	_, err = s.prepareRun(request, def, nil)
	require.ErrorContains(t, err, "env.SIZE")
}

func TestStudioOffersResolvableTeamObjectFields(t *testing.T) {
	f := newConsumerFixture(t)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	settings := map[string]any{
		"api":     map[string]any{"base-url": "https://example.test", "enabled": false},
		"retries": float64(3), "unset": nil, "regions": []any{"west"},
		"literal.key": true, "": false, "${nested}": true,
	}
	require.NoError(
		t,
		tenant.server.modules.Projects.SetEnvironmentVariable(
			t.Context(),
			"SETTINGS",
			settings,
			true,
		),
	)
	req := httptest.NewRequest(
		"POST",
		"/api/v1/studio/variables",
		strings.NewReader(`{"definition":{"steps":[{"id":"ask","type":"llm"}]},"step_id":"ask"}`),
	)
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("X-Runloom-Team", f.team)
	w := httptest.NewRecorder()
	f.g.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "example.test")
	var hints []definition.VariableHint
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &hints))
	got := map[string]string{}
	scope := map[string]any{"env": map[string]any{"SETTINGS": settings}}
	for _, h := range hints {
		if strings.HasPrefix(h.Path, "env.") {
			got[h.Path] = h.Type
			value, err := definition.Resolve("${"+h.Path+"}", scope)
			require.NoError(t, err)
			if h.Path == "env.SETTINGS" {
				require.Equal(t, settings, value)
			}
			if h.Path == "env.SETTINGS.api.enabled" {
				require.Equal(t, false, value)
			}
		}
	}
	require.Equal(t, map[string]string{
		"env.SETTINGS":              "object",
		"env.SETTINGS.api":          "object",
		"env.SETTINGS.api.base-url": "string",
		"env.SETTINGS.api.enabled":  "boolean",
		"env.SETTINGS.retries":      "number",
		"env.SETTINGS.unset":        "null",
		"env.SETTINGS.regions":      "array",
	}, got)
}
