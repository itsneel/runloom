package access

import (
	"context"
	"net/http"
	"net/url"
)

// PrepareTeamInvite gives a new invitee a way to use Keycloak's email recovery
// flow when registration is closed. Never change an existing user or grant
// membership here. The directory still requires a verified email at sign-in.
func (k *KeycloakDirectory) PrepareTeamInvite(ctx context.Context, email string) error {
	var users []nativeMember
	path := "/users?exact=true&email=" + url.QueryEscape(email)
	if _, err := k.call(ctx, http.MethodGet, path, nil, &users); err != nil {
		return err
	}
	if len(users) != 0 {
		return nil
	}

	_, err := k.call(ctx, http.MethodPost, "/users", map[string]any{
		"email": email, "username": email, "enabled": true, "emailVerified": false,
		"requiredActions": []string{"VERIFY_EMAIL", "UPDATE_PASSWORD"},
	}, nil)
	// A concurrent invite may have created the user. The outbox retries
	// conflicts and confirms the exact address before sending.
	return err
}
