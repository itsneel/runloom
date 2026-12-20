package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/dbnode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
)

type OAuthManager struct {
	Vault  *SecretVault
	client *http.Client
}
type oauthSession struct {
	Access, Refresh                  string
	Expiry                           int64
	State, Verifier, Redirect, Actor string
	Deadline                         int64
}

var (
	errReconnect = errors.New("reconnect the OAuth account in Connections")
	errProvider  = errors.New("OAuth provider unavailable or returned an invalid token")
	errBusy      = errors.New("OAuth connection changed or refresh in progress")
)

func randomOAuth() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (m OAuthManager) encode(key string, t oauthSession) string {
	plain, _ := json.Marshal(t)
	a := m.Vault.cipher
	nonce := make([]byte, a.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(a.Seal(nonce, nonce, plain, []byte("oauth:"+key)))
}

func (m OAuthManager) decode(key, raw string) (oauthSession, error) {
	var t oauthSession
	if raw == "" {
		return t, nil
	}
	a := m.Vault.cipher
	data, err := base64.StdEncoding.DecodeString(raw)
	n := a.NonceSize()
	if err != nil || len(data) < n {
		return t, errReconnect
	}
	plain, err := a.Open(nil, data[:n], data[n:], []byte("oauth:"+key))
	if err != nil || json.Unmarshal(plain, &t) != nil {
		return t, errReconnect
	}
	return t, nil
}

func (m OAuthManager) Authorize(
	ctx context.Context,
	team, id, actor, redirect string,
) (string, error) {
	key := team + "/" + id
	t := oauthSession{
		State:    randomOAuth(),
		Verifier: randomOAuth(),
		Deadline: time.Now().Add(10 * time.Minute).Unix(),
		Actor:    actor,
		Redirect: redirect,
	}
	digest := sha256.Sum256([]byte(t.Verifier))
	var location string
	err := m.Vault.Directory.UpdateModule(ctx, "secrets", func(s *State) error {
		org, role := TeamRole(*s, team, actor)
		if role != "admin" {
			return ErrForbidden
		}
		item := s.Connections[key]
		o := item.Connection.OAuth
		if item.TeamID != team || !item.Connection.Enabled || o == nil ||
			o.Grant != "authorization_code" ||
			item.LeaseUntil > time.Now().Unix() {
			return errBusy
		}
		q := url.Values{
			"client_id":             {o.ClientID},
			"response_type":         {"code"},
			"redirect_uri":          {redirect},
			"state":                 {t.State},
			"code_challenge_method": {"S256"},
			"code_challenge":        {base64.RawURLEncoding.EncodeToString(digest[:])},
		}
		if o.Scope != "" {
			q.Set("scope", o.Scope)
		}
		location = o.AuthorizeURL + "?" + q.Encode()
		item.Session = m.encode(key, t)
		o.Reconnect = true
		s.Connections[key] = item
		s.Events = append(
			s.Events,
			Event{
				OrgID:     org,
				Actor:     actor,
				Action:    "oauth.authorization.started",
				Target:    key,
				CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			},
		)
		return nil
	})
	return location, err
}

type OAuthCode struct {
	State    string `json:"state"`
	Code     string `json:"code"`
	Actor    string `json:"-"`
	Redirect string `json:"-"`
}

func (m OAuthManager) Complete(ctx context.Context, team, id, origin string, code OAuthCode) error {
	_, err := m.obtain(ctx, team, id, origin, &code)
	return err
}

func (m OAuthManager) Token(ctx context.Context, team, id, origin string) (string, error) {
	return m.obtain(ctx, team, id, origin, nil)
}

func (m OAuthManager) obtain(
	ctx context.Context,
	team, id, origin string,
	code *OAuthCode,
) (string, error) {
	if m.Vault == nil || team == "" || !dbnode.ID.MatchString(id) {
		return "", errReconnect
	}
	key := team + "/" + id
	for attempt := 0; attempt < 45; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		s, _, err := m.Vault.Directory.Repo.Module("secrets").ReadOwned(ctx)
		if err != nil {
			return "", errProvider
		}
		item := s.Connections[key]
		o := item.Connection.OAuth
		if item.TeamID != team || o == nil || o.Origin != origin || !item.Connection.Enabled {
			return "", errReconnect
		}
		t, err := m.decode(key, item.Session)
		if err != nil {
			return "", err
		}
		now := time.Now().Unix()
		if code != nil {
			if o.Grant != "authorization_code" || code.Code == "" || len(code.Code) > 8192 ||
				t.State == "" ||
				t.State != code.State ||
				t.Actor != code.Actor ||
				t.Deadline <= now ||
				code.Redirect != t.Redirect {
				return "", errReconnect
			}
		} else {
			if o.Reconnect {
				return "", errReconnect
			}
			if t.Access != "" && t.Expiry > now {
				return t.Access, nil
			}
			if o.Grant == "authorization_code" && t.Refresh == "" {
				m.Rejected(ctx, team, id, t.Access)
				return "", errReconnect
			}
		}
		if item.LeaseUntil > now {
			continue
		}
		lease := randomOAuth()
		// Compare the snapshot before acquiring a short cross-worker lease. Never
		// exchange a single-use code or rotating refresh token in a retryable swap.
		err = m.Vault.Directory.UpdateModule(ctx, "secrets", func(state *State) error {
			current := state.Connections[key]
			if current.Session != item.Session ||
				current.Connection.UpdatedAt != item.Connection.UpdatedAt ||
				current.LeaseUntil > time.Now().Unix() {
				return errBusy
			}
			if code != nil {
				_, role := TeamRole(*state, team, code.Actor)
				if role != "admin" {
					return ErrForbidden
				}
				current.Session = "" // consume the authorization state exactly once
			}
			current.Lease = lease
			current.LeaseUntil = time.Now().Unix() + 25
			state.Connections[key] = current
			return nil
		})
		if errors.Is(err, errBusy) {
			continue
		}
		if err != nil {
			return "", errProvider
		}
		c, err := m.Vault.decryptConnection(key, item)
		var next oauthSession
		if err == nil {
			next, err = m.exchange(ctx, c, t, code)
		}
		finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		saved := m.Vault.Directory.UpdateModule(finish, "secrets", func(state *State) error {
			current := state.Connections[key]
			if current.Lease != lease {
				return errBusy
			}
			current.Lease = ""
			current.LeaseUntil = 0
			if err == nil {
				current.Session = m.encode(key, next)
				current.Connection.OAuth.Reconnect = false
				if code != nil {
					org, _ := TeamRole(*state, team, code.Actor)
					state.Events = append(
						state.Events,
						Event{
							OrgID:     org,
							Actor:     code.Actor,
							Action:    "oauth.connected",
							Target:    key,
							CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
						},
					)
				}
			} else if code != nil || errors.Is(err, errReconnect) {
				current.Session = ""
				current.Connection.OAuth.Reconnect = true
			}
			state.Connections[key] = current
			return nil
		})
		cancel()
		if saved != nil {
			return "", errBusy
		}
		if err != nil {
			return "", err
		}
		return next.Access, nil
	}
	return "", errBusy
}

func (m OAuthManager) exchange(
	ctx context.Context,
	c dbnode.Connection,
	old oauthSession,
	code *OAuthCode,
) (oauthSession, error) {
	o := c.OAuth
	params := url.Values{}
	var next oauthSession
	switch {
	case code != nil:
		params.Set("grant_type", "authorization_code")
		params.Set("code", code.Code)
		params.Set("code_verifier", old.Verifier)
		params.Set("redirect_uri", old.Redirect)
	case o.Grant == "client_credentials":
		params.Set("grant_type", o.Grant)
		if o.Scope != "" {
			params.Set("scope", o.Scope)
		}
	default:
		params.Set("grant_type", "refresh_token")
		params.Set("refresh_token", old.Refresh)
		next.Refresh = old.Refresh
	}
	req, err := http.NewRequestWithContext(
		ctx,
		"POST",
		o.TokenURL,
		strings.NewReader(params.Encode()),
	)
	if err != nil {
		return oauthSession{}, errProvider
	}
	req.SetBasicAuth(url.QueryEscape(o.ClientID), url.QueryEscape(c.Password))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := m.client
	if client == nil {
		client = outboundhttp.Policy{}.Client(model.HTTPActivityInput{TimeoutSeconds: 10})
		defer client.CloseIdleConnections()
	}
	res, err := client.Do(req)
	if err != nil {
		return oauthSession{}, errProvider
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(b) > 65536 {
		return oauthSession{}, errProvider
	}
	var token struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Type    string `json:"token_type"`
		Seconds int64  `json:"expires_in"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(b, &token) != nil {
		return oauthSession{}, errProvider
	}
	if token.Error == "invalid_grant" || token.Error == "invalid_client" || res.StatusCode == 401 {
		return oauthSession{}, errReconnect
	}
	if res.StatusCode != 200 || token.Error != "" || !strings.EqualFold(token.Type, "bearer") ||
		token.Access == "" ||
		len(token.Access) > 8192 ||
		strings.ContainsAny(token.Access, " \t\r\n\x00") ||
		len(token.Refresh) > 8192 ||
		token.Seconds < 1 ||
		token.Seconds > 31536000 {
		return oauthSession{}, errProvider
	}
	next.Access = token.Access
	if token.Refresh != "" {
		next.Refresh = token.Refresh
	}
	next.Expiry = time.Now().Unix() + token.Seconds - min(int64(60), token.Seconds/5)
	return next, nil
}

// A late 401 must not discard a newer token or replay a side-effecting request.
func (m OAuthManager) Rejected(ctx context.Context, team, id, token string) {
	key := team + "/" + id
	_ = m.Vault.Directory.UpdateModule(ctx, "secrets", func(s *State) error {
		item := s.Connections[key]
		t, err := m.decode(key, item.Session)
		if err != nil || token == "" || item.Connection.OAuth == nil || t.Access != token ||
			item.Lease != "" {
			return errBusy
		}
		t.Access = ""
		item.Session = m.encode(key, t)
		item.Connection.OAuth.Reconnect = t.Refresh == "" &&
			item.Connection.OAuth.Grant == "authorization_code"
		s.Connections[key] = item
		return nil
	})
}
