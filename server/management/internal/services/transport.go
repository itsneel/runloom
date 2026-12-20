// Package services contains deployment composition and versioned internal API
// adapters. Domain packages never import it or connect to another owner's DB.
package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/itsneel/runloom/management/internal/config"
	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"

	"github.com/itsneel/runloom/management/internal/access"
	"github.com/itsneel/runloom/management/internal/store"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
	observability "github.com/itsneel/runloom/sdk/go-observability"
)

var ErrUnavailable = errors.New("dependent service unavailable")

type Client struct {
	URL, Role string
	token     func() string
	HTTP      *http.Client
}

func NewClient(endpoint, role, tokenFile string) (*Client, error) {
	token, err := servicetoken.StaticToken(tokenFile)
	if err != nil {
		return nil, err
	}
	return newClient(endpoint, role, func() string { return token })
}

func newClient(endpoint, role string, token func() string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.RawQuery != "" ||
		u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("invalid service endpoint")
	}
	return &Client{
		URL:   strings.TrimRight(endpoint, "/"),
		Role:  role,
		token: token,
		HTTP: &http.Client{
			Transport: observability.InternalTransport(
				servicetls.Mounted(config.Value("RUNLOOM_INTERNAL_MTLS_NAME")).Transport(nil),
				endpoint,
			),
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) call(ctx context.Context, path string, input, output any) error {
	b, err := json.Marshal(input)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.URL+"/internal/v1/"+path,
		bytes.NewReader(b),
	)
	if err != nil {
		return ErrUnavailable
	}
	r.Header.Set("Authorization", "Bearer "+c.token())
	r.Header.Set("X-Runloom-Service", c.Role)
	r.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		switch resp.StatusCode {
		case 404:
			return store.ErrNotFound
		case 403:
			return access.ErrForbidden
		default:
			return ErrUnavailable
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(output); err != nil {
		return ErrUnavailable
	}
	return nil
}

type Trust = servicetoken.Trust

func caller(t servicetoken.Verifier, r *http.Request) string {
	role := r.Header.Get("X-Runloom-Service")
	token, err := runloomauth.Bearer(r)
	if err != nil || t == nil || !t.Accepts(role, token) {
		return ""
	}
	return role
}

func reply(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code := 503
		if errors.Is(err, store.ErrNotFound) {
			code = 404
		}
		if errors.Is(err, access.ErrForbidden) {
			code = 403
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": http.StatusText(code)})
		return
	}
	_ = json.NewEncoder(w).Encode(value)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid request", 400)
		return false
	}
	return true
}
