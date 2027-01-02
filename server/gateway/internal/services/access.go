package services

import (
	"net/http"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/itsneel/runloom/gateway/internal/api"
)

const (
	identity scope = iota + 1
	teamHeader
	teamPath
	assistant
)

var memberCollection = regexp.MustCompile(
	`^/api/v1/(studio/orgs/[^/%]+/(members|teams/[^/%]+/(review-)?members)` +
		`|review/teams/[^/%]+/members)$`,
)

type scope uint8

// consumerBoundary handles the execution API before this allowlist. Only
// bootstrap, probes and static documentation are accessible without a token.
func studioBoundary(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, p := range []string{
		"/healthz", "/readyz", "/api/v1/health", "/api/v1/auth/config",
		"/api/v1/openapi.json", "/api/v1/studio/openapi.json", "/api/v1/platform/openapi.json",
		"/api/docs", "/api/docs/{$}",
	} {
		mux.Handle("GET "+p, next)
	}
	for _, name := range []string{"studio", "consumer", "platform"} {
		mux.Handle("GET /api/docs/"+name, next)
		mux.Handle("GET /api/docs/"+name+"/{$}", next)
	}
	for _, name := range []string{
		"swagger-ui-bundle.js", "docs.js", "swagger-ui.css", "docs.css",
		"LICENSE", "NOTICE", "swagger-ui-bundle.js.LICENSE.txt",
	} {
		mux.Handle("GET /api/docs/assets/"+name, next)
	}

	// Apply policy by scope. The owning service registers individual methods
	// and paths and verifies the token, membership and operation permissions.
	register(mux, next, teamHeader, "/api/v1/studio/")
	register(mux, next, identity,
		"/api/v1/studio/me", "/api/v1/studio/orgs", "/api/v1/studio/orgs/",
		"/api/v1/studio/platform-storage", "/api/v1/studio/platform-storage/",
		"/api/v1/platform/", "/api/v1/review/me", "/api/v1/mcp", "/api/v1/mcp/token",
	)
	register(mux, next, teamPath,
		"/api/v1/studio/orgs/{org}/teams/{team}",
		"/api/v1/studio/orgs/{org}/teams/{team}/",
		"/api/v1/review/teams/{team}/",
	)
	register(mux, next, assistant, "/api/v1/studio/assistant/")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		clean := path.Clean(p)
		docSlash := strings.HasPrefix(p, "/api/docs/") && clean+"/" == p
		escapedSlash := strings.Contains(strings.ToLower(r.URL.RawPath), "%2f")
		invalidPath := clean != p && !docSlash
		if escapedSlash {
			invalidPath = !memberEmailPath(r)
		}
		if (mcpPath(p) && r.Context().Value(studioListenerKey{}) != true) ||
			strings.Contains(p, "\\") || invalidPath {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// A slash is legal in an email local part. Only the final escaped segment of
// an Auth member deletion may contain one. Scope and token checks still apply.
func memberEmailPath(r *http.Request) bool {
	if r.Method != http.MethodDelete || api.RouteOwner(r.URL.Path) != "auth" {
		return false
	}
	raw := r.URL.EscapedPath()
	i := strings.LastIndexByte(raw, '/')
	if i < 0 || path.Clean(raw[:i]) != raw[:i] || !memberCollection.MatchString(raw[:i]) {
		return false
	}
	email, err := url.PathUnescape(raw[i+1:])
	if err != nil || len(email) > 254 {
		return false
	}
	for segment := range strings.SplitSeq(email, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email
}

func register(mux *http.ServeMux, next http.Handler, policy scope, patterns ...string) {
	for _, pattern := range patterns {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodHead {
				http.NotFound(w, r)
				return
			}
			if !hasBearer(r) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeResponse(w, 401, map[string]string{"detail": "Sign in required."})
				return
			}
			if !validScope(r, policy) {
				writeResponse(w, 403, map[string]string{"detail": "Invalid team context."})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func hasBearer(r *http.Request) bool {
	fields := strings.Fields(r.Header.Get("Authorization"))
	return len(r.Header.Values("Authorization")) == 1 && len(fields) == 2 &&
		strings.EqualFold(fields[0], "Bearer") && len(fields[1]) <= 16384 &&
		!strings.Contains(fields[1], ",")
}

func validScope(r *http.Request, policy scope) bool {
	team := r.Header.Get("X-Runloom-Team")
	if len(r.Header.Values("X-Runloom-Team")) > 1 || strings.ContainsAny(team, ", \t\r\n") {
		return false
	}
	switch policy {
	case identity:
		return true
	case teamHeader:
		return team != ""
	case teamPath:
		target := r.PathValue("team")
		return target != "" && (team == "" || team == target)
	case assistant:
		values, err := url.ParseQuery(r.URL.RawQuery)
		target := values.Get("team_id")
		return err == nil && len(values["org_id"]) == 1 && values.Get("org_id") != "" &&
			len(values["team_id"]) == 1 && target != "" && (team == "" || team == target)
	default:
		return false
	}
}
