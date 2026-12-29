package services

import (
	"context"
	"net"
	"net/http"
	"strings"
)

type studioListenerKey struct{}

func mcpPath(p string) bool {
	return p == "/api/v1/mcp" || strings.HasPrefix(p, "/api/v1/mcp/") ||
		p == "/api/v1/studio/mcp" || strings.HasPrefix(p, "/api/v1/studio/mcp/")
}

// Only the private listener can mark a request. HTTP headers never select the listener.
func privateStudio(next http.Handler, host string) http.Handler {
	studio := hostname(host)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !mcpPath(r.URL.Path) || studio == "" || !strings.EqualFold(hostname(r.Host), studio) {
			http.NotFound(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), studioListenerKey{}, true)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Local Studio can be opened through its loopback aliases on different ports.
func hostname(value string) string {
	if h, _, err := net.SplitHostPort(value); err == nil {
		value = h
	}
	switch value {
	case "127.0.0.1", "::1", "[::1]":
		return "localhost"
	}
	return value
}
