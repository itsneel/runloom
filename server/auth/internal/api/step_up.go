package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/config"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
)

// The regular human verifier has already authenticated the caller. Recheck
// the same bearer against the stricter context and age before any mutation.
func (g *Gateway) requireStepUp(w http.ResponseWriter, r *http.Request, action string) bool {
	actions := config.Value("RUNLOOM_STEP_UP_ACTIONS")
	if actions == "" || !slices.Contains(strings.Split(actions, ","), action) {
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
