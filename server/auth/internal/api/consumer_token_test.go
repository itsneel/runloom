package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/consumer"
)

func TestConsumerTokenEndpoint(t *testing.T) {
	const path = "/api/v1/oauth/token"
	const client = "runloom-sa-33a5999a-0706-478f-99ce-b80ccc188415"
	const grant = "grant_type=client_credentials"
	const form = grant + "&client_id=" + client + "&client_secret=example%2Bvalue"
	call := func(g *Gateway, body string, basic bool, status int) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), "POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if basic {
			r.SetBasicAuth(client, "example%2Bvalue")
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		require.NotContains(t, w.Body.String(), "example")
		require.NotContains(t, w.Body.String(), "refresh_token")
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	t.Setenv("RUNLOOM_CONSUMER_TOKEN_URL", "")
	call(membershipGateway(t), form, false, 404)
	var attempts atomic.Int32
	kc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		assert.Equal(t, "POST", r.Method)
		assert.Equal(t, "/token", r.URL.Path)
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, url.Values{
			"grant_type": {"client_credentials"}, "client_id": {client},
			"client_secret": {"example+value"},
		}, r.PostForm)
		_, err := w.Write(
			[]byte(`{"access_token":"issued","token_type":"Bearer","expires_in":300,` +
				`"refresh_token":"never-return","id_token":"private"}`),
		)
		assert.NoError(t, err)
	}))
	defer kc.Close()
	t.Setenv("RUNLOOM_CONSUMER_TOKEN_URL", kc.URL+"/token")
	g := membershipGateway(t)
	id := consumer.Identity{
		ClientID: client, Subject: "subject",
		Generation: "one", Scopes: []string{"runs:read"},
	}
	g.ConsumerVerifier = mcpMachineVerifier{id}
	register := func(status string) {
		tokenAccount(t, g, client, status, id.Scopes)
	}
	call(g, form, false, 401)
	for _, scopes := range [][]string{{"mcp:access"}, {"mcp:access", "runs:read"}} {
		tokenAccount(t, g, client, "active", scopes)
		call(g, form, false, 401)
	}
	require.Zero(t, attempts.Load())
	register("active")
	g.ConsumerVerifier = consumer.NewVerifier(t.Context(), kc.URL, kc.URL+"/keys", "execution")
	call(g, form, false, 503)
	g.ConsumerVerifier = mcpMachineVerifier{id}
	for _, basic := range []bool{false, true} {
		body := form
		if basic {
			body = grant
		}
		w := call(g, body, basic, 200)
		const expected = `{"access_token":"issued","token_type":"Bearer","expires_in":300}`
		require.JSONEq(t, expected, w.Body.String())
	}
	for _, scopes := range [][]string{{"mcp:access"}, {"runs:read", "mcp:access"}} {
		other := id
		other.Scopes = scopes
		g.ConsumerVerifier = mcpMachineVerifier{other}
		call(g, form, false, 401)
	}
	g.ConsumerVerifier = mcpMachineVerifier{id}
	call(g, form, true, 400)
	call(g, form+"&client_id=duplicate", false, 400)
	call(g, form+"&scope=offline_access", false, 400)
	call(g, "grant_type=refresh_token", false, 400)
	call(g, strings.Repeat("a", 20000), false, 413)
	call(g, strings.Replace(form, client, "runloom-provisioner", 1), false, 401)
	for _, other := range []consumer.Identity{
		{ClientID: "another", Subject: "subject", Generation: "one"},
		{ClientID: client, Subject: "other", Generation: "one"},
		{ClientID: client, Subject: "subject", Generation: "previous"},
	} {
		g.ConsumerVerifier = mcpMachineVerifier{other}
		call(g, form, false, 401)
	}
	g.ConsumerVerifier = mcpMachineVerifier{id}
	for range cap(g.tokenSlots) {
		g.tokenSlots <- struct{}{}
	}
	require.Equal(t, "1", call(g, form, false, 429).Header().Get("Retry-After"))
	<-g.tokenSlots
	register("revoked")
	call(g, form, false, 401)
}

func TestConsumerTokenProviderFailures(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/invalid":
			w.WriteHeader(401)
		case "/redirect":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
			return
		case "/unavailable":
			w.WriteHeader(500)
		case "/malformed":
			w.WriteHeader(200)
		default:
			t.Error("followed a provider redirect")
		}
		_, err := w.Write([]byte("private provider detail"))
		assert.NoError(t, err)
	}))
	defer provider.Close()
	const path = "/api/v1/oauth/token"
	const client = "runloom-sa-33a5999a-0706-478f-99ce-b80ccc188415"
	const form = "grant_type=client_credentials&client_secret=example&client_id=" + client
	for route, status := range map[string]int{
		"/invalid": 401, "/redirect": 503, "/unavailable": 503, "/malformed": 503,
	} {
		t.Setenv("RUNLOOM_CONSUMER_TOKEN_URL", provider.URL+route)
		g := membershipGateway(t)
		tokenAccount(t, g, client, "active", []string{"runs:read"})
		r := httptest.NewRequestWithContext(t.Context(), "POST", path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		require.NotContains(t, w.Body.String(), "private provider detail")
	}
}

func tokenAccount(t *testing.T, g *Gateway, client, status string, scopes []string) {
	t.Helper()
	err := g.Directory.UpdateModule(t.Context(), "consumers", func(s *access.State) error {
		s.ServiceAccounts[client] = consumer.Account{
			ClientID: client, Subject: "subject", Policy: consumer.Policy{Scopes: scopes},
			Generation: "one", OrgID: "org", TeamID: "team", Status: status,
		}
		return nil
	})
	require.NoError(t, err)
}
