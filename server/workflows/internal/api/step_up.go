package api

import (
	"net/http"
	"slices"
	"strings"

	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/config"
)

func stepUpEnabled(action string) bool {
	actions := config.Value("RUNLOOM_STEP_UP_ACTIONS")
	return actions != "" && slices.Contains(strings.Split(actions, ","), action)
}

// The regular human verifier has already authenticated the caller. Recheck
// the same bearer against the stricter context and age before any mutation.
func (g *Gateway) requireStepUp(w http.ResponseWriter, r *http.Request, action string) bool {
	if !stepUpEnabled(action) {
		return true
	}
	token, err := runloomauth.Bearer(r)
	if err == nil && g.StepUpVerifier != nil {
		user, err := g.StepUpVerifier.Verify(r.Context(), token)
		if err == nil && user.ID != "" && user.ID == principal(r).ID {
			return true
		}
	}
	writeJSON(w, http.StatusForbidden, map[string]string{
		"code":        "mfa_required",
		"detail":      "Verify your identity with Keycloak to continue.",
		"step_up_acr": access.PlatformACR(),
	})
	return false
}

// Match the router's registered pattern so escaped resource IDs and aliases
// cannot change the policy. MCP and consumer credentials use separate handlers.
func (g *Gateway) allowStudioWrite(
	w http.ResponseWriter,
	r *http.Request,
	mux *http.ServeMux,
) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	_, pattern := mux.Handler(r)
	_, route, _ := strings.Cut(pattern, " /api/v1/studio/")
	const team = "orgs/{org}/teams/{team}/"
	switch {
	case pattern == "POST /api/v1/studio/webhook-destinations/{id}/{action}" &&
		strings.HasSuffix(r.URL.EscapedPath(), "/revoke"):
		// Revocation clears both keys and disables delivery immediately.
		return true
	case strings.HasPrefix(route, "webhook-destinations"), route == "webhook-deliveries":
		return g.requireStepUp(w, r, "webhooks")
	case route == "definitions/{id}/publish":
		return g.requireStepUp(w, r, "workflowPublishing")
	case strings.HasPrefix(route, team+"secrets/"):
		return g.requireStepUp(w, r, "secrets")
	case strings.HasPrefix(route, team+"connections/"),
		strings.HasPrefix(route, team+"storage-connections/"):
		return g.requireStepUp(w, r, "connections")
	default:
		return true
	}
}
