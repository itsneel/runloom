package api

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/auth/internal/consumer"
)

func (g *Gateway) consumerToken(w http.ResponseWriter, r *http.Request) {
	if g.tokenURL == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Pragma", "no-cache")
	fail := func(status int, code string) {
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="Runloom"`)
		}
		writeJSON(w, status, map[string]string{"error": code})
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(405, "invalid_request")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" {
		fail(400, "invalid_request")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(413, "invalid_request")
		} else {
			fail(400, "invalid_request")
		}
		return
	}
	if len(r.PostForm["grant_type"]) != 1 {
		fail(400, "invalid_request")
		return
	}
	if r.PostForm.Get("grant_type") != "client_credentials" {
		fail(400, "unsupported_grant_type")
		return
	}
	id, secret, ok := clientCredentials(r)
	if !ok {
		fail(400, "invalid_request")
		return
	}
	suffix, valid := strings.CutPrefix(id, "runloom-sa-")
	parsed, err := uuid.Parse(suffix)
	if !valid || err != nil || parsed.String() != suffix {
		fail(401, "invalid_client")
		return
	}
	// Bound work per Auth replica independently of the execution API's run limits.
	select {
	case g.tokenSlots <- struct{}{}:
		defer func() { <-g.tokenSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		fail(429, "temporarily_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	// Unknown clients must not trigger a Keycloak organization lookup.
	local, _, err := g.Directory.Repo.Module("consumers").ReadOwned(ctx)
	if err != nil {
		fail(503, "temporarily_unavailable")
		return
	}
	candidate := local.ServiceAccounts[id]
	if candidate.Status != "active" || !candidate.ExecutionOnly() || candidate.ClientID != id {
		fail(401, "invalid_client")
		return
	}
	// Reject unrelated clients before sending credentials to the provider.
	if _, ok := g.activeConsumer(ctx, id, fail); !ok {
		return
	}
	token, err := consumer.Exchange(ctx, g.tokenURL, id, secret)
	if errors.Is(err, consumer.ErrInvalidClient) {
		fail(401, "invalid_client")
		return
	}
	if err != nil || g.ConsumerVerifier == nil {
		fail(503, "temporarily_unavailable")
		return
	}
	identity, err := g.ConsumerVerifier.Verify(ctx, token.AccessToken)
	if err != nil {
		// Keycloak accepted the credentials, but its response could not be verified.
		fail(503, "temporarily_unavailable")
		return
	}
	if identity.ClientID != id || slices.Contains(identity.Scopes, consumer.MCPScope) {
		fail(401, "invalid_client")
		return
	}
	// Read the current grant after issuance, including any organization deletion freeze.
	account, ok := g.activeConsumer(ctx, id, fail)
	if !ok {
		return
	}
	if account.Subject != identity.Subject || account.Generation != identity.Generation {
		fail(401, "invalid_client")
		return
	}
	writeJSON(w, 200, token)
}

func (g *Gateway) activeConsumer(
	ctx context.Context, id string, fail func(int, string),
) (consumer.Account, bool) {
	state, _, err := g.Directory.Repo.Module("consumers").Read(ctx)
	if err != nil {
		fail(503, "temporarily_unavailable")
		return consumer.Account{}, false
	}
	a := state.ServiceAccounts[id]
	if !a.ExecutionOnly() || a.Status != "active" || a.ClientID != id {
		fail(401, "invalid_client")
		return consumer.Account{}, false
	}
	return a, true
}

// OAuth permits one authentication method per request. Reject extra or ambiguous fields.
func clientCredentials(r *http.Request) (string, string, bool) {
	form := r.PostForm
	headers := r.Header.Values("Authorization")
	if len(headers) == 0 {
		id, secret := form.Get("client_id"), form.Get("client_secret")
		return id, secret, len(form) == 3 && len(form["client_id"]) == 1 &&
			len(form["client_secret"]) == 1 && id != "" && secret != ""
	}
	if len(headers) != 1 || len(headers[0]) > 16<<10 || len(form) != 1 {
		return "", "", false
	}
	user, password, ok := r.BasicAuth()
	id, idErr := url.QueryUnescape(user)
	secret, secretErr := url.QueryUnescape(password)
	return id, secret, ok && idErr == nil && secretErr == nil && id != "" && secret != ""
}
