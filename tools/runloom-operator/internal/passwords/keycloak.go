package passwords

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type client struct {
	base, token string
	http        *http.Client
}

type user struct {
	ID                     string `json:"id"`
	Email                  string `json:"email"`
	Enabled                bool   `json:"enabled"`
	EmailVerified          bool   `json:"emailVerified"`
	ServiceAccountClientID string `json:"serviceAccountClientId"`
	FederationLink         string `json:"federationLink"`
}

type password struct {
	Type      string `json:"type"`
	Value     string `json:"value"`
	Temporary bool   `json:"temporary"`
}

type account struct {
	ID       string `json:"id"`
	Identity string `json:"identity"`
	Action   string `json:"action"`
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.ForceQuery {
		return false
	}
	return u.Scheme == "https" ||
		u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}

// Re-read the operator credential for every request so short-lived tokens can be
// renewed externally. Never include credentials, provider bodies or URLs in errors.
func (c client) call(ctx context.Context, method, path string, body, result any) (callErr error) {
	token, err := os.ReadFile(c.token) // #nosec G304 -- private file chosen by the operator
	if err != nil || len(bytes.TrimSpace(token)) == 0 {
		return errors.New("missing admin credential")
	}
	defer clear(token)
	var data []byte
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return errors.New("invalid request")
		}
		defer clear(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid Keycloak request")
	}
	req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(token)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("identity provider request failed")
	}
	defer func() {
		if resp.Body.Close() != nil && callErr == nil {
			callErr = errors.New("provider response interrupted")
		}
	}()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	if result != nil && json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(result) != nil {
		return errors.New("invalid Keycloak response")
	}
	return nil
}

func fingerprint(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func identity(u user) string {
	data, err := json.Marshal(u)
	if err != nil {
		return ""
	}
	return fingerprint(data)
}

func (c client) inspect(ctx context.Context, u user) (account, error) {
	a := account{ID: u.ID, Identity: identity(u), Action: "external-or-passwordless"}
	if u.ServiceAccountClientID != "" {
		a.Action = "service-account"
		return a, nil
	}
	if u.FederationLink != "" || strings.HasPrefix(u.ID, "f:") {
		return a, nil
	}
	var credentials []struct {
		Type string `json:"type"`
	}
	if err := c.call(
		ctx,
		"GET",
		"/users/"+url.PathEscape(u.ID)+"/credentials",
		nil,
		&credentials,
	); err != nil {
		return a, err
	}
	for _, cred := range credentials {
		if cred.Type == "password" {
			a.Action = "manual"
			if u.EmailVerified && u.Enabled && u.Email != "" {
				a.Action = "email"
			}
			break
		}
	}
	return a, nil
}

func (c client) list(ctx context.Context) ([]account, error) {
	var out []account
	seen := map[string]bool{}
	for first := 0; ; {
		var page []user
		path := fmt.Sprintf("/users?first=%d&max=100&briefRepresentation=false", first)
		if err := c.call(ctx, "GET", path, nil, &page); err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		for _, u := range page {
			if u.ID == "" || seen[u.ID] || u.ID == "." || u.ID == ".." ||
				strings.ContainsAny(u.ID, "/\\%") {
				return nil, errors.New("invalid user page, repeat inventory")
			}
			seen[u.ID] = true
			a, err := c.inspect(ctx, u)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
		first += len(page)
	}
	if len(out) == 0 {
		return nil, errors.New("empty realm")
	}
	return out, nil
}

func (c client) logout(ctx context.Context) error {
	var response struct {
		Failed []string `json:"failedRequests"`
	}
	if err := c.call(ctx, "POST", "/logout-all", nil, &response); err != nil {
		return err
	}
	if len(response.Failed) > 0 {
		return errors.New("some clients failed logout")
	}
	return nil
}

func (c client) change(ctx context.Context, a account, mode string) error {
	path := "/users/" + url.PathEscape(a.ID)
	var current user
	if err := c.call(ctx, "GET", path, nil, &current); err != nil {
		return err
	}
	if a.Identity == "" || current.ID != a.ID || identity(current) != a.Identity ||
		current.ServiceAccountClientID != "" ||
		current.FederationLink != "" {
		return errors.New("identity changed, inspect manually")
	}
	if mode == "email" {
		if !current.EmailVerified || !current.Enabled || current.Email == "" {
			return errors.New("unsafe mailbox")
		}
		return c.call(
			ctx,
			"PUT",
			path+"/execute-actions-email?lifespan=900",
			[]string{"UPDATE_PASSWORD"},
			nil,
		)
	}
	// Discard a unique temporary password. Delivery is a separate phase and never includes it.
	credential := password{
		Type:      "password",
		Temporary: true,
		Value:     rand.Text() + "!8aA" + rand.Text(),
	}
	return c.call(ctx, "PUT", path+"/reset-password", credential, nil)
}
