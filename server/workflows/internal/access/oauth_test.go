package access

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

type tokenTransport func(*http.Request) (*http.Response, error)

func (f tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOAuthConsentAndRenewal(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	defer repo.Close(ctx)
	d := &Directory{Repo: repo}
	u := User{ID: "owner", Email: "owner@example.test"}
	_, err = d.Bind(ctx, u)
	require.NoError(t, err)
	org, err := d.CreateOrg(ctx, u, "Example")
	require.NoError(t, err)
	state, _, err := repo.Read(ctx)
	require.NoError(t, err)
	var team string
	for id := range state.Orgs[org].Teams {
		team = id
	}
	file := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(file, []byte(strings.Repeat("k", 32)), 0o600))
	v, err := NewSecretVault(d, file)
	require.NoError(t, err)
	c := dbnode.Connection{
		ID:       "crm",
		Name:     "CRM",
		Enabled:  true,
		Provider: "oauth2",
		Password: "synthetic-secret",
		OAuth: &dbnode.OAuthConfig{
			ClientID:     "client",
			Grant:        "authorization_code",
			Origin:       "https://crm.example",
			TokenURL:     "https://auth.example/token",
			AuthorizeURL: "https://auth.example/consent",
		},
	}
	require.NoError(t, v.PutConnection(ctx, u, org, team, c))
	m := OAuthManager{Vault: v}
	callback := "https://studio.example/oauth-callback.html"
	location, err := m.Authorize(ctx, team, c.ID, u.ID, callback)
	require.NoError(t, err)
	require.NotContains(t, location, c.Password)
	link, err := url.Parse(location)
	require.NoError(t, err)
	require.Equal(t, "S256", link.Query().Get("code_challenge_method"))
	code := OAuthCode{Code: "example", Actor: u.ID, State: "wrong", Redirect: callback}
	require.Error(t, m.Complete(ctx, team, c.ID, c.OAuth.Origin, code))
	code.State = link.Query().Get("state")
	var n atomic.Int32
	m.client = &http.Client{
		Transport: tokenTransport(func(r *http.Request) (*http.Response, error) {
			if r.ParseForm() != nil {
				t.Error("bad form")
			}
			name, password, _ := r.BasicAuth()
			if name != "client" || password != "synthetic-secret" {
				t.Error("incorrect client")
			}
			result := `{"access_token":"synthetic-access","refresh_token":"synthetic-refresh",` +
				`"token_type":"Bearer","expires_in":3600}`
			switch n.Add(1) {
			case 1:
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if base64.RawURLEncoding.EncodeToString(
					digest[:],
				) != link.Query().
					Get("code_challenge") ||
					r.Form.Get("redirect_uri") != callback {
					t.Error("PKCE")
				}
			case 2:
				if r.Form.Get("refresh_token") != "synthetic-refresh" {
					t.Error("refresh")
				}
				result = `{"access_token":"new-access","refresh_token":"rotated-refresh",` +
					`"token_type":"Bearer","expires_in":3600}`
			case 3:
				if r.Form.Get("refresh_token") != "rotated-refresh" {
					t.Error("rotation")
				}
				result = `{"error":"invalid_grant"}`
			case 4:
				if r.Form.Get("grant_type") != "client_credentials" {
					t.Error("client credentials")
				}
			default:
				t.Error("unexpected token request")
			}
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(result)),
			}, nil
		}),
	}
	require.NoError(t, m.Complete(ctx, team, c.ID, c.OAuth.Origin, code))
	require.Error(t, m.Complete(ctx, team, c.ID, c.OAuth.Origin, code))
	state, _, err = repo.Read(ctx)
	require.NoError(t, err)
	b, _ := json.Marshal(state.Connections)
	require.NotContains(t, string(b), "synthetic-")
	_, err = m.Token(ctx, team, c.ID, "https://other.example")
	require.Error(t, err)
	_, err = m.Token(ctx, "other", c.ID, c.OAuth.Origin)
	require.Error(t, err)
	m.Rejected(ctx, team, c.ID, "synthetic-access")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, e := m.Token(ctx, team, c.ID, c.OAuth.Origin)
			if e != nil || token != "new-access" {
				t.Error("concurrent request failed", e)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(2), n.Load())
	m.Rejected(ctx, team, c.ID, "synthetic-access")
	token, err := m.Token(ctx, team, c.ID, c.OAuth.Origin)
	require.NoError(t, err)
	require.Equal(t, "new-access", token)
	m.Rejected(ctx, team, c.ID, "new-access")
	_, err = m.Token(ctx, team, c.ID, c.OAuth.Origin)
	require.ErrorIs(t, err, errReconnect)
	state, _, err = repo.Read(ctx)
	require.NoError(t, err)
	require.True(t, state.Connections[team+"/"+c.ID].Connection.OAuth.Reconnect)
	c.ID = "machine"
	c.OAuth.Grant = "client_credentials"
	c.OAuth.AuthorizeURL = ""
	require.NoError(t, v.PutConnection(ctx, u, org, team, c))
	_, err = m.Token(ctx, team, c.ID, c.OAuth.Origin)
	require.NoError(t, err)
	require.Equal(t, int32(4), n.Load())
}
