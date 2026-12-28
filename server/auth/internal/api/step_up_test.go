package api

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

func TestSensitiveStudioWritesRequireStepUp(t *testing.T) {
	g := membershipGateway(t)
	t.Setenv("RUNLOOM_STEP_UP_ACTIONS", "mcp,serviceAccounts,roleManagement")
	const team = "/api/v1/studio/orgs/org/teams/team/"
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", accessPath + "enabled", `{"enabled":true}`},
		{"POST", accessPath + "connections", "{}"},
		{"POST", team + "service-accounts", "{}"},
		{"PUT", team + "service-accounts/id", "{}"},
		{"POST", team + "service-accounts/id/rotate", "{}"},
		{"POST", team + "members", "{}"},
		{"POST", team + "members/bulk", "{}"},
		{"POST", "/api/v1/studio/orgs/org/members", "{}"},
		{"POST", team + "review-members/add", "{}"},
		{"POST", team + "review-groups", "{}"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			raw := mcpControl(t, g, "team-admin", "team", tc.method, tc.path, tc.body, 403)
			require.Contains(t, string(raw), `"code":"mfa_required"`)
			require.Contains(t, string(raw), `"step_up_acr":"2"`)
		})
	}
	mcpControl(t, g, "team-admin", "team", "GET", accessPath+"status", "", 200)
	mcpControl(t, g, "team-admin", "team", "PUT", accessPath+"enabled", `{"enabled":false}`, 200)
	const enable = `{"enabled":true}`
	g.StepUpVerifier = rosterVerifier{"editor": access.User{ID: "owner"}}
	mcpControl(t, g, "editor", "team", "PUT", accessPath+"enabled", enable, 403)
	g.StepUpVerifier = g.Verifier
	mcpControl(t, g, "viewer", "team", "PUT", accessPath+"enabled", enable, 403)
	mcpControl(t, g, "editor", "team", "PUT", accessPath+"enabled", enable, 200)
	mcpControl(t, g, "editor", "team", "POST", accessPath+"connections",
		`{"name":"Verified","permissions":["drafts:read"],"days":7}`, 201)
}
