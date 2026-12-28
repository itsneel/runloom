package access

import (
	"context"
	"errors"
	"time"

	"github.com/itsneel/runloom/workflows/internal/config"
)

type unavailablePlatformVerifier struct{}

func (unavailablePlatformVerifier) Verify(context.Context, string) (User, error) {
	return User{}, errors.New("platform MFA not configured")
}

// PlatformACR is the context requested by Studio and required on signed access tokens.
func PlatformACR() string {
	if acr := config.Value("RUNLOOM_PLATFORM_REQUIRED_ACR"); acr != "" {
		return acr
	}
	return "2"
}

// NewPlatformOIDC verifies a recent multi-factor sign-in for privileged platform operations.
func NewPlatformOIDC(ctx context.Context, c Config) Verifier {
	return recentMFA(ctx, c, "RUNLOOM_PLATFORM_MAX_AUTH_AGE", 15*time.Minute)
}

// NewStepUpOIDC keeps the Studio write window independent of platform sessions.
func NewStepUpOIDC(ctx context.Context, c Config) Verifier {
	return recentMFA(ctx, c, "RUNLOOM_STEP_UP_MAX_AGE", 5*time.Minute)
}

func recentMFA(ctx context.Context, c Config, ageKey string, age time.Duration) Verifier {
	acr := PlatformACR()
	// Keycloak reserves zero for SSO and one for ordinary authentication.
	if acr == "0" || acr == "1" {
		return unavailablePlatformVerifier{}
	}
	if text := config.Value(ageKey); text != "" {
		var err error
		age, err = time.ParseDuration(text)
		if err != nil || age <= 0 {
			return unavailablePlatformVerifier{}
		}
	}
	return newOIDC(ctx, c, acr, age)
}
