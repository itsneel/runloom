package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/itsneel/runloom/gateway/internal/api"
	"github.com/itsneel/runloom/gateway/internal/config"
	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
	observability "github.com/itsneel/runloom/sdk/go-observability"
)

// NewGateway is a stateless router: no token, database or Temporal credentials.
// Services independently authenticate/authorize every public request.
func NewGateway() (http.Handler, error) {
	identity := servicetls.Mounted(config.Value("RUNLOOM_INTERNAL_MTLS_NAME"))
	proxies := map[string]*httputil.ReverseProxy{}
	probes := map[string]http.RoundTripper{}
	var filesProxy *httputil.ReverseProxy
	for role, key := range map[string]string{
		"auth":       "RUNLOOM_AUTH_URL",
		"workflows":  "RUNLOOM_WORKFLOWS_URL",
		"management": "RUNLOOM_MANAGEMENT_URL",
		"assistant":  "RUNLOOM_ASSISTANT_URL",
	} {
		raw := config.Value(key)
		if role == "assistant" && raw == "" {
			continue
		}
		u, e := url.Parse(raw)
		if e != nil || u.Host == "" || u.User != nil ||
			(u.Scheme != "http" && u.Scheme != "https") ||
			u.RawQuery != "" ||
			u.Fragment != "" ||
			u.Path != "" {
			return nil, fmt.Errorf("invalid gateway service endpoint")
		}
		probes[raw] = observability.InternalTransport(identity.Transport(nil), raw)
		proxy := httputil.NewSingleHostReverseProxy(u)
		proxy.Transport = observability.InternalTransport(
			identity.Transport(
				&http.Transport{
					ResponseHeaderTimeout: 25 * time.Second,
					IdleConnTimeout:       60 * time.Second,
				},
			),
			raw,
		)
		proxy.ModifyResponse = func(response *http.Response) error {
			// The outer middleware already set the canonical response ID.
			// ReverseProxy adds headers rather than replacing them: discard
			// the downstream copy to avoid duplicate or spoofed response IDs.
			response.Header.Del(observability.RequestIDHeader)
			return nil
		}
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) { reply(w, nil, ErrUnavailable) }
		proxies[role] = proxy
		if role == "workflows" {
			archive := *proxy
			archive.Transport = observability.InternalTransport(
				identity.Transport(
					&http.Transport{
						ResponseHeaderTimeout: 10 * time.Minute,
						IdleConnTimeout:       60 * time.Second,
					},
				),
				raw,
			)
			filesProxy = &archive
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/internal/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/healthz" {
			reply(w, map[string]string{"status": "ok", "service": "gateway"}, nil)
			return
		}
		if r.URL.Path == "/readyz" || r.URL.Path == "/api/v1/health" {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			for endpoint := range probes {
				client := &http.Client{
					Timeout:       2 * time.Second,
					Transport:     probes[endpoint],
					CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/readyz", nil)
				if err != nil {
					reply(w, nil, ErrUnavailable)
					return
				}
				resp, err := client.Do(req)
				if err != nil {
					reply(w, nil, ErrUnavailable)
					return
				}
				if err := resp.Body.Close(); err != nil || resp.StatusCode != http.StatusOK {
					reply(w, nil, ErrUnavailable)
					return
				}
			}
			reply(
				w,
				map[string]any{
					"status":   "ok",
					"services": len(probes),
					"database": true,
					"temporal": true,
				},
				nil,
			)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		// Never relay caller-supplied internal identity or trusted actor headers.
		r.Header.Del("X-Runloom-Service")
		r.Header.Del("X-Runloom-Actor")
		proxy := proxies[api.RouteOwner(r.URL.Path)]
		if proxy == nil {
			reply(w, nil, ErrUnavailable)
			return
		}
		if (r.Method == "PUT" || r.Method == "POST") &&
			strings.HasPrefix(r.URL.Path, "/api/v1/runs/") &&
			strings.Contains(r.URL.Path, "/callbacks/") {
			controller := http.NewResponseController(w)
			deadline := time.Now().Add(6 * time.Minute)
			checkDeadline(controller.SetReadDeadline(deadline))
			checkDeadline(controller.SetWriteDeadline(deadline))
			filesProxy.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/studio/runs/") &&
			strings.HasSuffix(r.URL.Path, "/files.zip") {
			checkDeadline(
				http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute)),
			)
			filesProxy.ServeHTTP(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

// Preserve streaming through wrappers that do not expose deadline controls.
func checkDeadline(err error) {
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Print("gateway could not extend transfer deadline")
	}
}
