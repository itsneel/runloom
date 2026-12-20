package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

type Auth struct {
	Type     string `json:"type"`
	Secret   string `json:"secret,omitempty"`
	Username string `json:"username_secret,omitempty"`
	Header   string `json:"header,omitempty"`
	TokenURL string `json:"token_url,omitempty"`
	Scopes   string `json:"scopes,omitempty"`
}
type Destination struct {
	Private       bool                          `json:"private,omitempty"`
	ID            string                        `json:"id"`
	Name          string                        `json:"name"`
	Description   string                        `json:"description,omitempty"`
	URL           string                        `json:"url"`
	Auth          Auth                          `json:"authentication"`
	Headers       map[string]string             `json:"headers,omitempty"`
	SecretHeaders map[string]model.SecretHeader `json:"secret_headers,omitempty"`
	Unsigned      bool                          `json:"unsigned,omitempty"`
	Signing       *Signing                      `json:"signing,omitempty"`
	Status        string                        `json:"status"`
	Policy        model.HookPolicy              `json:"delivery"`
	Revision      int                           `json:"revision"`
	RotatingUntil int64                         `json:"rotating_until,omitempty"`
}
type Target struct {
	Destination
	Key      string `json:"key,omitempty"`
	Previous string `json:"previous,omitempty"`
}

func (t *Target) Rotate(
	v *access.SecretVault,
	team, imported string,
	grace time.Duration,
) (string, error) {
	raw := make([]byte, 32)
	if imported != "" {
		b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(imported, "whsec_"))
		if err != nil || !strings.HasPrefix(imported, "whsec_") || len(b) != 32 {
			return "", fmt.Errorf("expected a whsec_ signing key with 32 bytes")
		}
		raw = b
	} else if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	sealed, err := v.SealWebhook(team, t.ID, raw)
	if err != nil {
		return "", err
	}
	t.Previous = ""
	t.RotatingUntil = 0
	// Only Standard Webhooks supports a list of signatures during key rotation.
	if t.Signing == nil && grace > 0 && t.Key != "" {
		t.Previous = t.Key
		t.RotatingUntil = time.Now().Add(grace).Unix()
	}
	t.Key = sealed
	t.Unsigned = false
	return signingSecret(raw), nil
}

func signingSecret(key []byte) string {
	return "whsec_" + base64.StdEncoding.EncodeToString(key)
}

func sign(key []byte, id, ts string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (d Destination) References() map[string]model.SecretHeader {
	m := map[string]model.SecretHeader{}
	for k, v := range d.SecretHeaders {
		m[k] = v
	}
	a := d.Auth
	switch a.Type {
	case "api_key":
		m[a.Header] = model.SecretHeader{Secret: a.Secret}
	case "basic", "oauth2", "bearer":
		m["Authorization"] = model.SecretHeader{Secret: a.Secret}
	}
	return m
}

func (d Destination) Validate() error {
	if err := d.Signing.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 120 || len(d.Description) > 2000 ||
		!d.Policy.Valid() {
		return errors.New("invalid name, description or delivery settings")
	}
	if d.Private && privatehttp.Host(d.URL) == "" {
		return errors.New(
			"private access requires a literal HTTPS hostname; for URL variables, manage " +
				"private access on the variable",
		)
	}
	switch d.Status {
	case "active", "suspended", "disabled":
	default:
		return errors.New("invalid destination status")
	}
	switch d.Auth.Type {
	case "", "none", "api_key", "bearer", "basic", "custom", "oauth2":
	default:
		return errors.New("unknown authentication type")
	}
	for k := range d.Headers {
		if d.reserved(k) {
			return errors.New("reserved webhook header")
		}
	}
	for k, v := range d.SecretHeaders {
		if d.Auth.Type == "api_key" && strings.EqualFold(k, d.Auth.Header) {
			return errors.New("API key header duplicates a secret header")
		}
		if d.reserved(k) || strings.EqualFold(k, "Authorization") || len(v.AllowedSecrets) > 0 {
			return errors.New("invalid webhook secret header")
		}
	}
	if d.Auth.Type == "api_key" && d.reserved(d.Auth.Header) {
		return errors.New("reserved API key header")
	}
	if d.Auth.Type == "oauth2" || d.Auth.Type == "basic" {
		if d.Auth.Username == "" {
			return errors.New("username or client ID secret is required")
		}
	}
	if d.Auth.Type == "oauth2" {
		if definition.HTTPBaseVariable(d.Auth.TokenURL) == "" &&
			!strings.HasPrefix(strings.ToLower(d.Auth.TokenURL), "https://") {
			return errors.New("OAuth token URL requires HTTPS")
		}
		if err := definition.ValidateHTTPTemplate(
			&model.HTTPRequest{URL: d.Auth.TokenURL, Method: "POST"},
		); err != nil {
			return err
		}
	}
	return definition.ValidateHTTPTemplate(
		&model.HTTPRequest{
			URL:           d.URL,
			Method:        "POST",
			Headers:       d.Headers,
			SecretHeaders: d.References(),
		},
	)
}

func (d Destination) reserved(k string) bool {
	if d.Signing != nil && strings.EqualFold(k, d.Signing.Header) {
		return true
	}
	k = strings.ToLower(k)
	return strings.HasPrefix(k, "webhook-") || strings.HasPrefix(k, "x-runloom-") ||
		k == "content-type" ||
		k == "idempotency-key" ||
		k == "user-agent"
}

type Message struct {
	ID, Event, Delivery, Team, URL, TokenURL, Variable, TokenVariable string
	Body                                                              []byte
	Attempt                                                           int
}
type Result struct {
	Status     int    `json:"status"`
	Error      string `json:"error,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
	Retry      bool   `json:"retry,omitempty"`
}
type Sender struct {
	Vault     *access.SecretVault
	Policy    outboundhttp.Policy
	tokens    sync.Map
	transport http.RoundTripper
}
type token struct {
	Value string
	Until time.Time
}

func (s *Sender) client(team, variable, endpoint string) *http.Client {
	if s.transport != nil {
		return &http.Client{
			Transport: s.transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return s.Policy.Client(
		model.HTTPActivityInput{
			TeamID:       team,
			BaseVariable: variable,
			Request:      model.HTTPRequest{URL: endpoint},
		},
	)
}

func (s *Sender) oauth(
	ctx context.Context,
	t Target,
	m Message,
	user, secret string,
	refresh bool,
) (string, error) {
	k := sha256.Sum256(
		[]byte(
			strings.Join([]string{m.Team, t.ID, m.TokenURL, user, secret, t.Auth.Scopes}, "\x00"),
		),
	)
	if cached, ok := s.tokens.Load(k); ok && !refresh && cached.(token).Until.After(time.Now()) {
		return cached.(token).Value, nil
	}
	failure := errors.New("OAuth token unavailable")
	values := url.Values{"grant_type": {"client_credentials"}}
	if t.Auth.Scopes != "" {
		values.Set("scope", t.Auth.Scopes)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		"POST",
		m.TokenURL,
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return "", failure
	}
	req.SetBasicAuth(user, secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := s.client(m.Team, m.TokenVariable, m.TokenURL)
	defer c.CloseIdleConnections()
	resp, err := c.Do(req)
	if err != nil {
		return "", failure
	}
	defer resp.Body.Close()
	var x struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if resp.StatusCode != 200 ||
		json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&x) != nil ||
		x.Token == "" {
		return "", failure
	}
	if x.Expires > 30 {
		s.tokens.Store(
			k,
			token{x.Token, time.Now().Add(time.Duration(min(x.Expires, 3600)-30) * time.Second)},
		)
	}
	return x.Token, nil
}

func (s *Sender) Send(ctx context.Context, t Target, m Message) Result {
	bad := Result{Error: "invalid destination or credentials"}
	if Settings().Required && t.Unsigned {
		return bad
	}
	origin, err := definition.HTTPOrigin(m.URL)
	if err != nil || t.Validate() != nil ||
		(strings.HasPrefix(origin, "http://") && len(t.References()) != 0) {
		return bad
	}
	if t.Auth.Type == "oauth2" {
		if tokenOrigin, err := definition.HTTPOrigin(
			m.TokenURL,
		); err != nil ||
			!strings.HasPrefix(tokenOrigin, "https://") {
			return bad
		}
	}
	h := http.Header{}
	for k, v := range t.Headers {
		h.Set(k, v)
	}
	for k, v := range t.References() {
		secret, err := s.Vault.Resolve(ctx, m.Team, v.Secret)
		if err != nil {
			return bad
		}
		h.Set(k, v.Prefix+secret)
	}
	secret := h.Get("Authorization")
	var user string
	if t.Auth.Type == "oauth2" || t.Auth.Type == "basic" {
		var err error
		user, err = s.Vault.Resolve(ctx, m.Team, t.Auth.Username)
		if err != nil {
			return bad
		}
	}
	var c *http.Client
	if t.Private {
		if privatehttp.Host(m.URL) != privatehttp.Host(t.URL) {
			return bad
		}
		policy := s.Policy
		policy.ApprovedWebhookHost = privatehttp.Host(t.URL)
		c = policy.Client(
			model.HTTPActivityInput{TeamID: m.Team, Request: model.HTTPRequest{URL: m.URL}},
		)
	} else {
		c = s.client(m.Team, m.Variable, m.URL)
	}
	defer c.CloseIdleConnections()
	for pass := 0; pass < 2; pass++ {
		req, err := http.NewRequestWithContext(ctx, "POST", m.URL, bytes.NewReader(m.Body))
		if err != nil {
			return bad
		}
		req.Header = h.Clone()
		switch t.Auth.Type {
		case "bearer":
			req.Header.Set("Authorization", "Bearer "+secret)
		case "basic":
			req.SetBasicAuth(user, secret)
		case "oauth2":
			tok, err := s.oauth(ctx, t, m, user, secret, pass == 1)
			if err != nil {
				return Result{Error: "OAuth token unavailable", Retry: true}
			}
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		for k, v := range map[string]string{
			"Content-Type":             "application/json",
			"User-Agent":               "Runloom-Webhooks/1.0",
			"Webhook-Id":               m.ID,
			"Webhook-Timestamp":        ts,
			"X-Runloom-Delivery-Id":    m.Delivery,
			"Idempotency-Key":          m.Delivery,
			"X-Runloom-Event":          m.Event,
			"X-Runloom-Attempt":        strconv.Itoa(m.Attempt),
			"X-Runloom-Schema-Version": "1.0",
		} {
			req.Header.Set(k, v)
		}
		if !t.Unsigned {
			key, err := s.Vault.OpenWebhook(m.Team, t.ID, t.Key)
			if err != nil {
				return bad
			}
			if t.Signing != nil {
				req.Header.Set(t.Signing.Header, t.Signing.signature(key, m.ID, ts, m.Body))
			} else {
				signature := sign(key, m.ID, ts, m.Body)
				if t.RotatingUntil > time.Now().Unix() {
					previous, err := s.Vault.OpenWebhook(m.Team, t.ID, t.Previous)
					if err != nil {
						return bad
					}
					signature += " " + sign(previous, m.ID, ts, m.Body)
				}
				req.Header.Set("Webhook-Signature", signature)
			}
		}
		resp, err := c.Do(req)
		if err != nil {
			var cert *tls.CertificateVerificationError
			if errors.Is(err, outboundhttp.ErrPrivateDestination) || errors.As(err, &cert) {
				return Result{Error: "destination policy or TLS verification failed"}
			}
			return Result{Error: "connection failed or timed out", Retry: true}
		}
		resp.Body.Close()
		code := resp.StatusCode
		if code == 401 && pass == 0 && t.Auth.Type == "oauth2" {
			continue
		}
		result := Result{Status: code}
		if code >= 200 && code < 300 {
			return result
		}
		result.Error = fmt.Sprintf("HTTP %d", code)
		result.Retry = code == 408 || code == 425 || code == 429 || code >= 500 ||
			code == 409 && t.Policy.RetryConflict
		if code == 429 || code == 503 {
			v := resp.Header.Get("Retry-After")
			n, _ := strconv.Atoi(v)
			if at, e := http.ParseTime(v); e == nil {
				n = int(time.Until(at).Seconds()) + 1
			}
			result.RetryAfter = min(max(n, 0), 86400)
		}
		return result
	}
	return bad
}
