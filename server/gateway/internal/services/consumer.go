package services

import (
	"net/http"
	"net/url"
	"path"
	"strings"
)

const exchangePath = "/api/v1/oauth/token"

// consumerBoundary applies the same policy on the shared and dedicated origins.
// The configured hostname only narrows routing. It never establishes identity.
func consumerBoundary(next http.Handler, dedicatedHost string) http.Handler {
	studio := studioBoundary(next)
	routes := http.NewServeMux()
	for _, pattern := range []string{
		"GET /api/v1/workflows",
		"GET /api/v1/workflows/{id}",
		"GET /api/v1/runs",
		"GET /api/v1/runs/{id}",
		"POST /api/v1/runs",
		"POST /api/v1/runs/{id}/cancel",
		"POST /api/v1/runs/{id}/signals/{signal}",
		"POST /api/v1/runs/{id}/callbacks/{step}",
		"POST /api/v1/runs/{id}/callbacks/{step}/uploads",
		"PUT /api/v1/runs/{id}/callbacks/{step}/uploads/{file}",
		"POST " + exchangePath,
	} {
		routes.Handle(pattern, next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		dedicated := consumerHost(r, dedicatedHost)
		if !dedicated && p != exchangePath && !strings.HasPrefix(p, exchangePath+"/") &&
			p != "/api/v1/runs" && !strings.HasPrefix(p, "/api/v1/runs/") &&
			p != "/api/v1/workflows" && !strings.HasPrefix(p, "/api/v1/workflows/") {
			studio.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if p == exchangePath && r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			replyTokenError(w, http.StatusMethodNotAllowed)
			return
		}
		_, pattern := routes.Handler(r)
		if pattern == "" || r.Method == "HEAD" || p != path.Clean(p) ||
			strings.Contains(strings.ToLower(r.URL.RawPath), "%2f") {
			rejectConsumer(w, 404, "not_found", "Consumer endpoint not found.")
			return
		}
		if !filterConsumerRequest(r, pattern) {
			if p == exchangePath {
				replyTokenError(w, http.StatusBadRequest)
				return
			}
			rejectConsumer(w, 400, "invalid_request", "Invalid consumer request.")
			return
		}
		if p != exchangePath {
			// Check only the envelope here. Workflows verifies the signed token and grants.
			if !hasBearer(r) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="runloom-execution"`)
				rejectConsumer(w, 401, "unauthorized", "Service account access token required.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func filterConsumerRequest(r *http.Request, pattern string) bool {
	if len(r.URL.RawQuery) > 8192 || len(r.Header.Values("Content-Encoding")) != 0 {
		return false
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	// Never treat credentials or OAuth form fields in a URL as harmless extensions.
	for _, key := range []string{
		"access_token", "client_id", "client_secret", "grant_type",
		"refresh_token",
	} {
		if query.Has(key) {
			return false
		}
	}
	keep := url.Values{}
	var keys []string
	switch pattern {
	case "GET /api/v1/workflows", "GET /api/v1/workflows/{id}":
		keys = []string{"limit", "after"}
	case "GET /api/v1/runs":
		keys = []string{"limit", "after", "definition_id"}
	}
	for _, key := range keys {
		if values := query[key]; len(values) > 1 {
			return false
		} else if len(values) == 1 {
			keep[key] = values
		}
	}

	headers := []string{"Authorization"}
	if r.URL.Path != exchangePath {
		headers = append(headers, "X-Runloom-Team")
	}
	if r.Method != "GET" && pattern != "POST /api/v1/runs/{id}/cancel" {
		headers = append(headers, "Content-Type")
	} else {
		// Some clients send {} on cancellation. Neither cancellation nor reads consume a body.
		r.Body, r.GetBody, r.ContentLength, r.TransferEncoding = http.NoBody, nil, 0, nil
	}
	if pattern == "POST /api/v1/runs" {
		headers = append(headers, "Idempotency-Key")
	}
	// A nil entry tells Go's reverse proxy to omit X-Forwarded-For.
	clean := http.Header{"X-Forwarded-For": nil}
	for _, key := range headers {
		if values := r.Header.Values(key); len(values) > 1 {
			return false
		} else if len(values) == 1 {
			clean.Set(key, values[0])
		}
	}
	r.Header = clean
	r.Host = ""
	r.Trailer = nil
	r.Form, r.PostForm = nil, nil
	r.URL.RawQuery, r.URL.ForceQuery = keep.Encode(), false
	r.RequestURI = r.URL.RequestURI()
	return true
}

func rejectConsumer(w http.ResponseWriter, status int, code, message string) {
	writeResponse(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

func replyTokenError(w http.ResponseWriter, status int) {
	writeResponse(w, status, map[string]string{"error": "invalid_request"})
}

// The public listener requires the configured host, even if an ingress controller
// rewrites Host. The shared consumer boundary enforces the method/path allowlist.
func consumerOnly(next http.Handler, host string, exchange bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !consumerHost(r, host) || (!exchange && r.URL.Path == exchangePath) {
			rejectConsumer(w, 404, "not_found", "Consumer endpoint not found.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func consumerHost(r *http.Request, host string) bool {
	actual, _, _ := strings.Cut(r.Host, ":")
	return host != "" && strings.EqualFold(strings.TrimSuffix(actual, "."), host)
}
